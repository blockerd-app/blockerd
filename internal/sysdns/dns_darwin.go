//go:build darwin

package sysdns

import (
	"bufio"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// resolverDir is macOS's per-domain resolver directory (resolver(5)).
// Overridden in tests.
var resolverDir = "/etc/resolver"

// GetSystemUpstreamDNS returns the DNS servers macOS is currently configured to
// use (DHCP, manual, or non-127.0.0.1 VPN loopback stubs like 127.0.0.5), in
// priority order, excluding 127.0.0.1 and ::1 to prevent self-loops.
func GetSystemUpstreamDNS() []string {
	o, err := out("scutil", "--dns")
	if err != nil {
		return nil
	}
	return parseScutilDNS(o)
}

// GetDomainResolvers returns per-domain DNS servers ("host:port") configured on
// macOS via /etc/resolver/* files and domain-scoped resolvers in `scutil --dns`
// (such as WireGuard and VPN split-tunnel DNS).
func GetDomainResolvers() map[string][]string {
	merged := parseResolverDir(resolverDir)
	if o, err := out("scutil", "--dns"); err == nil {
		for dom, servers := range parseScutilDomainDNS(o) {
			for _, s := range servers {
				addDomainServer(merged, dom, s)
			}
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

// parseResolverDir reads macOS /etc/resolver/* files per resolver(5).
func parseResolverDir(dir string) map[string][]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return map[string][]string{}
	}
	out := map[string][]string{}
	for _, e := range entries {
		name := e.Name()
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Stat(path) // follow symlinks to regular files
		if err != nil || info.IsDir() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		dom, servers := parseResolverFile(name, string(data))
		for _, s := range servers {
			addDomainServer(out, dom, s)
		}
	}
	return out
}

// parseResolverFile parses a single /etc/resolver/<filename> file.
// The filename is the default domain unless overridden by a `domain` directive.
func parseResolverFile(filename, content string) (string, []string) {
	dom := normDomain(filename)
	port := "53"
	var rawServers []string

	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "domain":
			if d := normDomain(fields[1]); d != "" {
				dom = d
			}
		case "port":
			if p, err := strconv.Atoi(fields[1]); err == nil && p >= 1 && p <= 65535 {
				port = strconv.Itoa(p)
			}
		case "nameserver":
			rawServers = append(rawServers, fields[1])
		}
	}
	if dom == "" || len(rawServers) == 0 {
		return "", nil
	}
	var servers []string
	seen := map[string]bool{}
	for _, raw := range rawServers {
		addr, ok := formatResolverAddr(raw, port)
		if !ok || seen[addr] {
			continue
		}
		seen[addr] = true
		servers = append(servers, addr)
	}
	return dom, servers
}

// parseScutilDomainDNS reads the first section of `scutil --dns` and extracts
// domain-scoped resolvers (e.g. WireGuard / VPN split-DNS and /etc/resolver/*).
func parseScutilDomainDNS(out string) map[string][]string {
	domains := map[string][]string{}
	var cur []string
	dom := ""
	port := "53"
	isMDNS := false

	flush := func() {
		if dom != "" && !isMDNS && len(cur) > 0 {
			for _, ip := range cur {
				if addr, ok := formatResolverAddr(ip, port); ok {
					addDomainServer(domains, dom, addr)
				}
			}
		}
		cur = nil
		dom = ""
		port = "53"
		isMDNS = false
	}

	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "DNS configuration (for scoped queries)"):
			flush()
			return domains
		case strings.HasPrefix(line, "resolver #"):
			flush()
		case strings.HasPrefix(line, "domain") && strings.Contains(line, ":"):
			if _, d, ok := strings.Cut(line, ":"); ok {
				dom = normDomain(d)
			}
		case strings.HasPrefix(line, "port") && strings.Contains(line, ":"):
			if _, p, ok := strings.Cut(line, ":"); ok {
				p = strings.TrimSpace(p)
				if n, err := strconv.Atoi(p); err == nil && n >= 1 && n <= 65535 {
					port = strconv.Itoa(n)
				}
			}
		case strings.HasPrefix(line, "options") && strings.Contains(line, ":"):
			if _, opt, ok := strings.Cut(line, ":"); ok {
				for _, f := range strings.Fields(strings.ToLower(opt)) {
					if f == "mdns" {
						isMDNS = true
					}
				}
			}
		case strings.HasPrefix(line, "nameserver["):
			if _, ip, ok := strings.Cut(line, ":"); ok {
				if ip = strings.TrimSpace(ip); ip != "" {
					cur = append(cur, ip)
				}
			}
		}
	}
	flush()
	return domains
}

func formatResolverAddr(raw, defaultPort string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	host, port := raw, defaultPort
	if h, p, err := net.SplitHostPort(raw); err == nil {
		if n, err := strconv.Atoi(p); err == nil && n >= 1 && n <= 65535 {
			host, port = h, strconv.Itoa(n)
		}
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return "", false
	}
	// 127.0.0.1 / ::1 on port 53 would loop right back into blockerd (via PF or :53).
	// Other loopback aliases (e.g. 127.0.0.5:53 VPN/split-DNS stubs) and non-53
	// loopback ports (e.g. Consul 127.0.0.1:8600) are valid.
	if isSelfLoopback(addr) && port == "53" {
		return "", false
	}
	return net.JoinHostPort(addr.String(), port), true
}

func addDomainServer(m map[string][]string, dom, addr string) {
	if dom == "" || addr == "" {
		return
	}
	for _, existing := range m[dom] {
		if existing == addr {
			return
		}
	}
	m[dom] = append(m[dom], addr)
}

func normDomain(s string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(s), "."))
}

// parseScutilDNS reads the first section of `scutil --dns` and returns the
// nameservers of resolvers that are not tied to a domain. Domain resolvers are
// mDNS or VPN split-DNS entries that must not answer unrelated queries.
func parseScutilDNS(out string) []string {
	var servers []string
	seen := map[string]bool{}
	var cur []string
	hasDomain := false
	flush := func() {
		if !hasDomain {
			for _, s := range cur {
				if !seen[s] {
					seen[s] = true
					servers = append(servers, s)
				}
			}
		}
		cur, hasDomain = nil, false
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "DNS configuration (for scoped queries)"):
			flush()
			return servers
		case strings.HasPrefix(line, "resolver #"):
			flush()
		case strings.HasPrefix(line, "domain") && strings.Contains(line, ":"):
			hasDomain = true
		case strings.HasPrefix(line, "nameserver["):
			if _, ip, ok := strings.Cut(line, ":"); ok {
				if ip = strings.TrimSpace(ip); ip != "" && !isSelfLoopbackStr(ip) {
					cur = append(cur, ip)
				}
			}
		}
	}
	flush()
	return servers
}

func isSelfLoopbackStr(ip string) bool {
	if addr, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil {
		return isSelfLoopback(addr)
	}
	return ip == "::1" || ip == "127.0.0.1"
}
