package discovery

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ReadARPTable returns a best-effort map of normalized IP -> canonical MAC
// from the host OS neighbor/ARP caches. Never returns an error if a source
// is unavailable (e.g., containers or restricted sandboxes).
func ReadARPTable(ctx context.Context) map[string]string {
	out := make(map[string]string)

	// Linux: /proc/net/arp is instantaneous and requires zero external binaries.
	if f, err := os.Open("/proc/net/arp"); err == nil {
		parseProcNetARP(f, out)
		_ = f.Close()
	}

	// Linux IPv4+IPv6 neighbor table (adds IPv6 link-local / ULA / GUA mappings).
	if runtime.GOOS == "linux" {
		if b, err := runShortCmd(ctx, 2*time.Second, "ip", "neigh", "show"); err == nil {
			parseIPNeigh(bytes.NewReader(b), out)
		}
	}

	// macOS / BSD: arp -an for IPv4, ndp -an for IPv6.
	if runtime.GOOS == "darwin" || strings.HasSuffix(runtime.GOOS, "bsd") {
		if b, err := runShortCmd(ctx, 2*time.Second, "arp", "-an"); err == nil {
			parseArpAN(bytes.NewReader(b), out)
		}
		if b, err := runShortCmd(ctx, 2*time.Second, "ndp", "-an"); err == nil {
			parseNdpAN(bytes.NewReader(b), out)
		}
	}

	// Windows fallback: arp -a.
	if runtime.GOOS == "windows" {
		if b, err := runShortCmd(ctx, 2*time.Second, "arp", "-a"); err == nil {
			parseWindowsARP(bytes.NewReader(b), out)
		}
	}

	return out
}

func runShortCmd(parent context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.Output()
}

// parseProcNetARP parses Linux /proc/net/arp lines:
// IP address       HW type     Flags       HW address            Mask     Device
// 10.0.2.253       0x1         0x2         a4:83:e7:12:34:56     *        eth0
func parseProcNetARP(r io.Reader, dst map[string]string) {
	sc := bufio.NewScanner(r)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first && strings.HasPrefix(line, "IP ") {
			first = false
			continue
		}
		first = false
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		ip := normalizeIP(fields[0])
		mac := NormalizeMAC(fields[3])
		if ip != "" && mac != "" {
			dst[ip] = mac
		}
	}
}

// parseArpAN parses macOS/BSD `arp -an` output:
// ? (10.0.2.253) at a4:83:e7:1:2:3 on en0 ifscope [ethernet]
func parseArpAN(r io.Reader, dst map[string]string) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		l := strings.IndexByte(line, '(')
		ri := strings.IndexByte(line, ')')
		if l < 0 || ri <= l+1 {
			continue
		}
		ip := normalizeIP(line[l+1 : ri])
		if ip == "" {
			continue
		}
		rest := line[ri+1:]
		idx := strings.Index(rest, " at ")
		if idx < 0 {
			continue
		}
		after := strings.Fields(rest[idx+4:])
		if len(after) == 0 {
			continue
		}
		if mac := NormalizeMAC(after[0]); mac != "" {
			dst[ip] = mac
		}
	}
}

// parseIPNeigh parses Linux `ip neigh show` output:
// 10.0.2.10 dev eth0 lladdr dc:a6:32:11:22:33 REACHABLE
// fe80::1 dev eth0 lladdr a4:83:e7:aa:bb:cc STALE
func parseIPNeigh(r io.Reader, dst map[string]string) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 {
			continue
		}
		ip := normalizeIP(fields[0])
		if ip == "" {
			continue
		}
		for i := 1; i+1 < len(fields); i++ {
			if fields[i] == "lladdr" {
				if mac := NormalizeMAC(fields[i+1]); mac != "" {
					dst[ip] = mac
				}
				break
			}
		}
	}
}

// parseNdpAN parses macOS/BSD `ndp -an` output:
// Neighbor                        Linklayer Address  Netif Expire    S Flags
// fe80::1%en0                     a4:83:e7:1:2:3     en0   23h59m59s S R
func parseNdpAN(r io.Reader, dst map[string]string) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || fields[0] == "Neighbor" {
			continue
		}
		ip := normalizeIP(fields[0])
		mac := NormalizeMAC(fields[1])
		if ip != "" && mac != "" {
			dst[ip] = mac
		}
	}
}

// parseWindowsARP parses Windows `arp -a` lines:
// 192.168.1.1           a4-83-e7-12-34-56     dynamic
func parseWindowsARP(r io.Reader, dst map[string]string) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		ip := normalizeIP(fields[0])
		mac := NormalizeMAC(fields[1])
		if ip != "" && mac != "" {
			dst[ip] = mac
		}
	}
}

// ReadEtcHosts parses /etc/hosts (or the given path) into a map of IP -> first non-localhost hostname.
func ReadEtcHosts(path string) map[string]string {
	out := make(map[string]string)
	if path == "" {
		path = "/etc/hosts"
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	parseEtcHosts(f, out)
	return out
}

func parseEtcHosts(r io.Reader, dst map[string]string) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		ip := normalizeIP(fields[0])
		if ip == "" {
			continue
		}
		if _, exists := dst[ip]; exists {
			continue
		}
		for _, host := range fields[1:] {
			if clean := cleanHostname(host, ip); clean != "" {
				dst[ip] = clean
				break
			}
		}
	}
}

func normalizeIP(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.IndexByte(s, '%'); i >= 0 {
		s = s[:i]
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return ""
	}
	return ip.String()
}
