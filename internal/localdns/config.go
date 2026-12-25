package localdns

import (
	"net"
	"strconv"
	"strings"
)

// Config controls how names that are not ordinary internet names are answered.
type Config struct {
	// Upstream is the DNS server that knows your LAN names, usually the router
	// ("192.168.0.1" or "192.168.0.1:53"). Empty turns conditional forwarding off.
	Upstream string `json:"upstream"`
	// Domains are forwarded to Upstream, e.g. lan, home, home.arpa, corp.example.com.
	Domains []string `json:"domains"`
	// Reverse forwards PTR lookups for private address ranges to Upstream.
	Reverse bool `json:"reverse"`
	// SingleLabel handles names without a dot ("nas"): forwarded to Upstream, or
	// answered NXDOMAIN when there is none, so they never leak to public DNS.
	SingleLabel bool `json:"single_label"`
	// MDNS resolves *.local with multicast DNS.
	MDNS bool `json:"mdns"`
	// Rules are explicit conditional forwarding rules (domain or subnet -> DNS
	// servers). The most specific matching zone wins over the LAN router upstream.
	Rules []ForwardRule `json:"rules"`
}

func DefaultConfig() Config {
	return Config{
		Domains:     []string{"lan", "home", "home.arpa", "localdomain"},
		Reverse:     true,
		SingleLabel: true,
		MDNS:        true,
		Rules:       []ForwardRule{},
	}
}

// normalize validates a config and returns it in canonical form. self lists this
// resolver's own addresses: pointing Upstream at one of them would loop forever.
func (c Config) normalize(self []string) (Config, error) {
	up, err := normalizeUpstream(c.Upstream)
	if err != nil {
		return c, err
	}
	for _, s := range self {
		if n, err := normalizeUpstream(s); err == nil && n != "" && n == up {
			return c, invalidf("upstream %s is this resolver itself, which would loop", up)
		}
	}
	c.Upstream = up

	seen := map[string]bool{}
	domains := []string{}
	for _, d := range c.Domains {
		d = strings.ToLower(strings.Trim(strings.TrimSpace(d), "."))
		if d == "" {
			continue
		}
		if !validHostname(d, false) {
			return c, invalidf("invalid domain %q", d)
		}
		if !seen[d] {
			seen[d] = true
			domains = append(domains, d)
		}
	}
	c.Domains = domains
	rules, err := normalizeRules(c.Rules, self)
	if err != nil {
		return c, err
	}
	c.Rules = rules
	return c, nil
}

// normalizeUpstream accepts "", "ip" or "ip:port" ("[v6]:port") and returns "ip:port".
// Host names are refused on purpose: resolving one would need the resolver we are configuring.
func normalizeUpstream(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	host, port := s, "53"
	if h, p, err := net.SplitHostPort(s); err == nil {
		host, port = h, p
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return "", invalidf("upstream must be an IP address, got %q", s)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", invalidf("invalid upstream port %q", port)
	}
	return net.JoinHostPort(ip.String(), port), nil
}

// inZone reports whether name is zone or lies below it.
func inZone(name, zone string) bool {
	return name == zone || strings.HasSuffix(name, "."+zone)
}

var privateReverse = func() []string {
	z := []string{"10.in-addr.arpa", "168.192.in-addr.arpa", "254.169.in-addr.arpa",
		// fe80::/10 link-local and fc00::/7 unique local
		"8.e.f.ip6.arpa", "9.e.f.ip6.arpa", "a.e.f.ip6.arpa", "b.e.f.ip6.arpa",
		"c.f.ip6.arpa", "d.f.ip6.arpa"}
	for i := 16; i <= 31; i++ { // 172.16.0.0/12
		z = append(z, strconv.Itoa(i)+".172.in-addr.arpa")
	}
	return z
}()

func isPrivateReverse(name string) bool {
	for _, z := range privateReverse {
		if inZone(name, z) {
			return true
		}
	}
	return false
}

// forwards reports whether a query for name belongs to the local upstream.
func (c Config) forwards(name string) bool {
	if c.Upstream == "" {
		return false
	}
	for _, d := range c.Domains {
		if inZone(name, d) {
			return true
		}
	}
	if c.Reverse && isPrivateReverse(name) {
		return true
	}
	return c.SingleLabel && name != "" && !strings.Contains(name, ".")
}

// validHostname checks RFC 1123 style labels (underscores allowed, as in real LANs).
// With allowWildcard a leading "*." label is accepted.
func validHostname(s string, allowWildcard bool) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	labels := strings.Split(s, ".")
	for i, l := range labels {
		if l == "*" && i == 0 && allowWildcard && len(labels) > 1 {
			continue
		}
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, r := range l {
			ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
			if !ok {
				return false
			}
		}
	}
	return true
}
