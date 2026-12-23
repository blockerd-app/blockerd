package localdns

import (
	"errors"
	"reflect"
	"testing"
)

func TestNormalizeUpstream(t *testing.T) {
	good := map[string]string{
		"":                  "",
		"  ":                "",
		"192.168.0.1":       "192.168.0.1:53",
		" 192.168.0.1 ":     "192.168.0.1:53",
		"192.168.0.1:5353":  "192.168.0.1:5353",
		"fd00::1":           "[fd00::1]:53",
		"[fd00::1]":         "[fd00::1]:53",
		"[fd00::1]:5353":    "[fd00::1]:5353",
		"2001:DB8:0:0:0::1": "[2001:db8::1]:53",
	}
	for in, want := range good {
		if got, err := normalizeUpstream(in); err != nil || got != want {
			t.Errorf("normalizeUpstream(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"router.lan", "router.lan:53", "192.168.0.1:0", "192.168.0.1:99999", "192.168.0.1:abc", "300.1.1.1", "not an ip"} {
		if _, err := normalizeUpstream(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("normalizeUpstream(%q) err = %v, want ErrInvalid", in, err)
		}
	}
}

func TestConfigNormalize(t *testing.T) {
	c, err := Config{Upstream: "192.168.0.1", Domains: []string{" LAN ", ".home.arpa.", "lan", "", "Corp.Example.com"}}.normalize(nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"lan", "home.arpa", "corp.example.com"}; !reflect.DeepEqual(c.Domains, want) {
		t.Errorf("domains = %v, want %v", c.Domains, want)
	}
	if c.Upstream != "192.168.0.1:53" {
		t.Errorf("upstream = %q", c.Upstream)
	}
	if c, _ := (Config{}).normalize(nil); c.Domains == nil {
		t.Error("Domains must be an empty slice, not nil (JSON [] not null)")
	}
	if _, err := (Config{Domains: []string{"bad domain"}}).normalize(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad domain: %v", err)
	}
	if _, err := (Config{Upstream: "nonsense"}).normalize(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad upstream: %v", err)
	}
}

func TestUpstreamThatIsThisResolverIsRefused(t *testing.T) {
	self := []string{"127.0.0.1:53", "127.0.0.1:5300", "garbage"}
	for _, up := range []string{"127.0.0.1", "127.0.0.1:53", "127.0.0.1:5300"} {
		if _, err := (Config{Upstream: up}).normalize(self); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want a loop refusal", up, err)
		}
	}
	if _, err := (Config{Upstream: "127.0.0.1:5353"}).normalize(self); err != nil {
		t.Errorf("another local port is fine: %v", err)
	}
	if _, err := (Config{Upstream: ""}).normalize(self); err != nil {
		t.Errorf("empty upstream is fine: %v", err)
	}
}

func TestForwardsDecision(t *testing.T) {
	c, _ := Config{
		Upstream: "192.168.0.1", Domains: []string{"lan", "corp.example.com"}, Reverse: true, SingleLabel: true,
	}.normalize(nil)
	yes := []string{
		"macbook.lan", "lan", "a.b.lan", "x.corp.example.com",
		"nas", "printer", // single label
		"5.0.168.192.in-addr.arpa", "1.0.0.10.in-addr.arpa", "9.20.172.in-addr.arpa", "1.0.0.0.d.f.ip6.arpa",
	}
	no := []string{
		"example.com", "x.notlan", "lan.example.org", "corp.example.com.evil.net", "example.com.lan.net",
		"", // the root
		"8.8.8.8.in-addr.arpa", "1.0.0.15.172.in-addr.arpa", "1.0.0.32.172.in-addr.arpa",
	}
	for _, n := range yes {
		if !c.forwards(n) {
			t.Errorf("%q should be forwarded", n)
		}
	}
	for _, n := range no {
		if c.forwards(n) {
			t.Errorf("%q must not be forwarded", n)
		}
	}

	off := c
	off.Reverse, off.SingleLabel = false, false
	if off.forwards("nas") || off.forwards("5.0.168.192.in-addr.arpa") {
		t.Error("Reverse / SingleLabel switches are ignored")
	}
	if !off.forwards("x.lan") {
		t.Error("domains must still forward")
	}
	none := c
	none.Upstream = ""
	for _, n := range append(yes, no...) {
		if none.forwards(n) {
			t.Errorf("%q forwarded without an upstream", n)
		}
	}
}

func TestValidHostname(t *testing.T) {
	for _, s := range []string{"a", "a.b", "a-b.c1", "x_y.lan", "1.2.lan", "*.lan"} {
		if !validHostname(s, true) {
			t.Errorf("%q should be valid", s)
		}
	}
	if validHostname("*.lan", false) {
		t.Error("wildcard needs allowWildcard")
	}
	for _, s := range []string{"", ".", "a.", "-a", "a-", "a b", "a/b", "ä.lan", "*"} {
		if validHostname(s, true) {
			t.Errorf("%q should be invalid", s)
		}
	}
}
