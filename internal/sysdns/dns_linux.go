//go:build linux

package sysdns

import (
	"bufio"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// GetDomainResolvers returns per-domain DNS servers ("host:port") from
// systemd-resolved (`resolvectl dns` + `resolvectl domain`), which is how
// WireGuard, NetworkManager, and Tailscale configure split-DNS on Linux.
func GetDomainResolvers() map[string][]string {
	dnsOut, err := out("resolvectl", "dns")
	if err != nil {
		return nil
	}
	domOut, err := out("resolvectl", "domain")
	if err != nil {
		return nil
	}
	return parseResolvectl(dnsOut, domOut)
}

func parseResolvectl(dnsOut, domOut string) map[string][]string {
	linkDNS := map[string][]string{}
	for _, line := range strings.Split(dnsOut, "\n") {
		link, rest, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || strings.EqualFold(strings.TrimSpace(link), "Global") {
			continue
		}
		var servers []string
		for _, tok := range strings.Fields(rest) {
			// resolvectl formats servers as ip, ip:port, ip%iface, or ip#sni
			if i := strings.IndexByte(tok, '#'); i >= 0 {
				tok = tok[:i]
			}
			host, port := tok, "53"
			if h, p, err := net.SplitHostPort(tok); err == nil {
				if n, err := strconv.Atoi(p); err == nil && n >= 1 && n <= 65535 {
					host, port = h, strconv.Itoa(n)
				}
			}
			addr, err := netip.ParseAddr(host)
			if err != nil || (isSelfLoopback(addr) && port == "53") {
				continue
			}
			servers = append(servers, net.JoinHostPort(addr.String(), port))
		}
		if len(servers) > 0 {
			linkDNS[strings.TrimSpace(link)] = servers
		}
	}

	domains := map[string][]string{}
	for _, line := range strings.Split(domOut, "\n") {
		link, rest, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		servers := linkDNS[strings.TrimSpace(link)]
		if len(servers) == 0 {
			continue
		}
		for _, tok := range strings.Fields(rest) {
			dom := strings.ToLower(strings.Trim(strings.TrimPrefix(tok, "~"), "."))
			if dom == "" {
				continue // skip "~." default-route marker
			}
			for _, s := range servers {
				exists := false
				for _, cur := range domains[dom] {
					if cur == s {
						exists = true
						break
					}
				}
				if !exists {
					domains[dom] = append(domains[dom], s)
				}
			}
		}
	}
	if len(domains) == 0 {
		return nil
	}
	return domains
}

func GetSystemUpstreamDNS() []string {
	file, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	defer file.Close()

	var servers []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "nameserver") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				ip := fields[1]
				// Skip local loopbacks and systemd-resolved stub listeners
				if ip != "127.0.0.1" && ip != "127.0.0.53" && ip != "::1" && !strings.HasPrefix(ip, "127.") {
					exists := false
					for _, s := range servers {
						if s == ip {
							exists = true
							break
						}
					}
					if !exists {
						servers = append(servers, ip)
					}
				}
			}
		}
	}
	return servers
}
