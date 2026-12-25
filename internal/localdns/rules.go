package localdns

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

const (
	maxRules          = 64
	maxZonesPerRule   = 32
	maxServersPerRule = 4
	maxExpandedZones  = 256
)

// ForwardRule sends queries for one or more zones (domains or CIDR subnets for
// reverse PTR lookups) to a dedicated set of DNS servers, e.g. corp.example.com
// -> 10.10.0.53 over a VPN, or 192.168.50.0/24 -> the homelab DNS server.
type ForwardRule struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Enabled bool     `json:"enabled"`
	Zones   []string `json:"zones"`   // "corp.example.com", "lab.lan", "192.168.50.0/24", "fd00:1::/48"
	Servers []string `json:"servers"` // "10.10.0.53" or "10.10.0.53:5353", tried in order

	match []string // normalized match zones (CIDRs expanded to in-addr.arpa / ip6.arpa)
}

// Route describes where a query is conditionally forwarded.
type Route struct {
	RuleID   string
	RuleName string
	Zone     string
	Servers  []string
}

func newRuleID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (r ForwardRule) clone() ForwardRule {
	r.Zones = append([]string{}, r.Zones...)
	r.Servers = append([]string{}, r.Servers...)
	r.match = append([]string{}, r.match...)
	return r
}

// normalizeRules validates rules, assigns IDs, and precomputes match zones.
func normalizeRules(in []ForwardRule, self []string) ([]ForwardRule, error) {
	if len(in) > maxRules {
		return nil, invalidf("at most %d forwarding rules are allowed", maxRules)
	}
	out := make([]ForwardRule, 0, len(in))
	ids := map[string]bool{}
	for i, r := range in {
		label := r.Name
		if label == "" {
			label = fmt.Sprintf("rule %d", i+1)
		}
		r.Name = strings.TrimSpace(r.Name)
		if len(r.Name) > 80 {
			return nil, invalidf("%s: name is too long", label)
		}
		r.ID = strings.TrimSpace(r.ID)
		if r.ID == "" || ids[r.ID] {
			r.ID = newRuleID()
		}
		ids[r.ID] = true

		if len(r.Zones) == 0 {
			return nil, invalidf("%s: add at least one domain or subnet", label)
		}
		if len(r.Zones) > maxZonesPerRule {
			return nil, invalidf("%s: at most %d zones per rule", label, maxZonesPerRule)
		}
		zones, match := []string{}, []string{}
		seen := map[string]bool{}
		for _, z := range r.Zones {
			disp, mz, err := normalizeZone(z)
			if err != nil {
				return nil, invalidf("%s: %v", label, err)
			}
			if disp == "" || seen[disp] {
				continue
			}
			seen[disp] = true
			zones = append(zones, disp)
			match = append(match, mz...)
		}
		if len(zones) == 0 {
			return nil, invalidf("%s: add at least one domain or subnet", label)
		}
		r.Zones, r.match = zones, match

		if len(r.Servers) == 0 {
			return nil, invalidf("%s: add at least one DNS server", label)
		}
		if len(r.Servers) > maxServersPerRule {
			return nil, invalidf("%s: at most %d servers per rule", label, maxServersPerRule)
		}
		servers := []string{}
		seenSrv := map[string]bool{}
		for _, s := range r.Servers {
			n, err := normalizeUpstream(s)
			if err != nil {
				return nil, invalidf("%s: %v", label, err)
			}
			if n == "" || seenSrv[n] {
				continue
			}
			for _, me := range self {
				if m, err := normalizeUpstream(me); err == nil && m != "" && m == n {
					return nil, invalidf("%s: server %s is this resolver itself, which would loop", label, n)
				}
			}
			seenSrv[n] = true
			servers = append(servers, n)
		}
		if len(servers) == 0 {
			return nil, invalidf("%s: add at least one DNS server", label)
		}
		r.Servers = servers
		out = append(out, r)
	}
	return out, nil
}

// normalizeZone accepts a domain ("corp.example.com", "*.corp.example.com") or a
// CIDR ("192.168.50.0/24", "fd00:1::/48") and returns its display form plus the
// DNS zones to match (CIDRs become reverse in-addr.arpa / ip6.arpa zones).
func normalizeZone(raw string) (string, []string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "*.")
	s = strings.Trim(s, ".")
	if s == "" {
		return "", nil, nil
	}
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return "", nil, fmt.Errorf("invalid subnet %q", raw)
		}
		p = p.Masked()
		zones, err := reverseZones(p)
		if err != nil {
			return "", nil, err
		}
		return p.String(), zones, nil
	}
	if !validHostname(s, false) {
		return "", nil, fmt.Errorf("invalid domain %q", raw)
	}
	return s, []string{s}, nil
}

// reverseZones converts a prefix to the reverse DNS zones covering it. IPv4
// prefixes are rounded to octet boundaries and IPv6 to nibble boundaries; a
// non-aligned prefix (e.g. /20) expands to every child zone it covers.
func reverseZones(p netip.Prefix) ([]string, error) {
	addr := p.Addr()
	bits := p.Bits()
	if addr.Is4() {
		if bits < 8 {
			return nil, fmt.Errorf("subnet %s is too broad (use /8 or longer)", p)
		}
		b := addr.As4()
		labels := (bits + 7) / 8 // octets kept in the zone
		span := 1 << (labels*8 - bits)
		if span > maxExpandedZones {
			return nil, fmt.Errorf("subnet %s expands to too many reverse zones", p)
		}
		zones := make([]string, 0, span)
		for i := 0; i < span; i++ {
			oct := b
			oct[labels-1] += byte(i)
			parts := make([]string, 0, labels+2)
			for j := labels - 1; j >= 0; j-- {
				parts = append(parts, strconv.Itoa(int(oct[j])))
			}
			parts = append(parts, "in-addr", "arpa")
			zones = append(zones, strings.Join(parts, "."))
		}
		return zones, nil
	}
	if bits < 16 {
		return nil, fmt.Errorf("subnet %s is too broad (use /16 or longer)", p)
	}
	b := addr.As16()
	nibbles := (bits + 3) / 4
	span := 1 << (nibbles*4 - bits)
	nib := make([]byte, 32)
	for i := 0; i < 16; i++ {
		nib[2*i] = b[i] >> 4
		nib[2*i+1] = b[i] & 0x0f
	}
	zones := make([]string, 0, span)
	for i := 0; i < span; i++ {
		n := append([]byte{}, nib[:nibbles]...)
		n[nibbles-1] += byte(i)
		parts := make([]string, 0, nibbles+2)
		for j := nibbles - 1; j >= 0; j-- {
			parts = append(parts, strconv.FormatInt(int64(n[j]), 16))
		}
		parts = append(parts, "ip6", "arpa")
		zones = append(zones, strings.Join(parts, "."))
	}
	return zones, nil
}

// route returns where name should be conditionally forwarded. Explicit rules
// win by longest matching zone; the legacy LAN router upstream (Upstream +
// Domains / private reverse / single-label) is the fallback.
func (c Config) route(name string) (Route, bool) {
	if name == "" {
		return Route{}, false
	}
	best, bestLen := -1, -1
	bestZone := ""
	for i, r := range c.Rules {
		if !r.Enabled {
			continue
		}
		for _, z := range r.match {
			if len(z) > bestLen && inZone(name, z) {
				best, bestLen, bestZone = i, len(z), z
			}
		}
	}
	if best >= 0 {
		r := c.Rules[best]
		return Route{RuleID: r.ID, RuleName: r.Name, Zone: bestZone, Servers: r.Servers}, true
	}
	if c.forwards(name) {
		return Route{RuleName: "LAN router", Servers: []string{c.Upstream}}, true
	}
	return Route{}, false
}

// hasRule reports whether an explicit, enabled forwarding rule covers name.
func (c Config) hasRule(name string) bool {
	for _, r := range c.Rules {
		if !r.Enabled {
			continue
		}
		for _, z := range r.match {
			if inZone(name, z) {
				return true
			}
		}
	}
	return false
}
