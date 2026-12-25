package localdns

import (
	"errors"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestReverseZonesForSubnets(t *testing.T) {
	cases := []struct {
		cidr string
		want []string
	}{
		{"10.0.0.0/8", []string{"10.in-addr.arpa"}},
		{"192.168.50.0/24", []string{"50.168.192.in-addr.arpa"}},
		{"172.16.0.0/16", []string{"16.172.in-addr.arpa"}},
		{"192.168.50.7/32", []string{"7.50.168.192.in-addr.arpa"}},
		{"fd00:1::/48", []string{"0.0.0.0.1.0.0.0.0.0.d.f.ip6.arpa"}},
	}
	for _, c := range cases {
		disp, got, err := normalizeZone(c.cidr)
		if err != nil {
			t.Fatalf("%s: %v", c.cidr, err)
		}
		if disp == "" || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v (display %q), want %v", c.cidr, got, disp, c.want)
		}
	}

	// A /20 is not octet-aligned: it covers 16 /24 reverse zones.
	_, z20, err := normalizeZone("10.20.16.0/20")
	if err != nil {
		t.Fatal(err)
	}
	if len(z20) != 16 || z20[0] != "16.20.10.in-addr.arpa" || z20[15] != "31.20.10.in-addr.arpa" {
		t.Errorf("/20 zones = %v", z20)
	}

	// Host bits are masked off and shown canonically.
	disp, _, _ := normalizeZone("192.168.50.99/24")
	if disp != "192.168.50.0/24" {
		t.Errorf("display = %q", disp)
	}

	for _, bad := range []string{"10.0.0.0/4", "fd00::/8", "not a subnet/24", "bad_domain!"} {
		if _, _, err := normalizeZone(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestRuleValidation(t *testing.T) {
	l, _ := New(newMem(), "127.0.0.1:53")
	bad := []ForwardRule{
		{Name: "no zones", Enabled: true, Servers: []string{"10.0.0.53"}},
		{Name: "no servers", Enabled: true, Zones: []string{"corp.example.com"}},
		{Name: "hostname server", Enabled: true, Zones: []string{"corp"}, Servers: []string{"dns.corp"}},
		{Name: "loop", Enabled: true, Zones: []string{"corp"}, Servers: []string{"127.0.0.1"}},
	}
	for _, r := range bad {
		if err := l.SetConfig(Config{Rules: []ForwardRule{r}}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", r.Name, err)
		}
	}

	l.SetIsSelf(func(s string) bool { return s == "10.0.2.140:53" })
	if err := l.SetConfig(Config{Rules: []ForwardRule{{Name: "self", Enabled: true, Zones: []string{"x"}, Servers: []string{"10.0.2.140"}}}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("self server: err = %v", err)
	}

	ok := ForwardRule{Name: "Corp", Enabled: true, Zones: []string{"*.Corp.Example.com.", "corp.example.com"}, Servers: []string{"10.10.0.53", "10.10.0.53:53", "10.10.0.54:5353"}}
	if err := l.SetConfig(Config{Rules: []ForwardRule{ok}}); err != nil {
		t.Fatal(err)
	}
	got := l.Config().Rules
	if len(got) != 1 || got[0].ID == "" {
		t.Fatalf("rules = %+v", got)
	}
	if !reflect.DeepEqual(got[0].Zones, []string{"corp.example.com"}) {
		t.Errorf("zones = %v", got[0].Zones)
	}
	if !reflect.DeepEqual(got[0].Servers, []string{"10.10.0.53:53", "10.10.0.54:5353"}) {
		t.Errorf("servers = %v", got[0].Servers)
	}
}

func TestRulesSurviveARestartWithStableIDs(t *testing.T) {
	st := newMem()
	l1, _ := New(st)
	if err := l1.SetConfig(Config{Rules: []ForwardRule{{Name: "Lab", Enabled: true, Zones: []string{"lab.lan", "192.168.50.0/24"}, Servers: []string{"192.168.50.1"}}}}); err != nil {
		t.Fatal(err)
	}
	id := l1.Config().Rules[0].ID
	l2, err := New(st)
	if err != nil {
		t.Fatal(err)
	}
	r := l2.Config().Rules
	if len(r) != 1 || r[0].ID != id || !l2.HasRule("50.168.192.in-addr.arpa.") || !l2.HasRule("nas.lab.lan") {
		t.Fatalf("after restart rules = %+v", r)
	}
}

func TestRouteLongestMatchAndPriority(t *testing.T) {
	l, _ := New(newMem())
	err := l.SetConfig(Config{
		Upstream: "192.168.0.1",
		Domains:  []string{"lan", "example.com"},
		Reverse:  true,
		Rules: []ForwardRule{
			{Name: "Corp", Enabled: true, Zones: []string{"example.com"}, Servers: []string{"10.10.0.53"}},
			{Name: "Corp EU", Enabled: true, Zones: []string{"eu.example.com"}, Servers: []string{"10.20.0.53"}},
			{Name: "Lab", Enabled: true, Zones: []string{"192.168.50.0/24"}, Servers: []string{"192.168.50.1"}},
			{Name: "Off", Enabled: false, Zones: []string{"off.lan"}, Servers: []string{"10.99.0.1"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := l.Config()
	cases := map[string]string{
		"git.example.com":            "Corp",
		"example.com":                "Corp",
		"api.eu.example.com":         "Corp EU",
		"10.50.168.192.in-addr.arpa": "Lab",        // explicit subnet rule beats generic private reverse
		"10.0.168.192.in-addr.arpa":  "LAN router", // other private reverse -> legacy router
		"nas.lan":                    "LAN router",
		"x.off.lan":                  "LAN router", // disabled rule ignored, legacy .lan applies
	}
	for name, want := range cases {
		rt, ok := cfg.route(name)
		if !ok || rt.RuleName != want {
			t.Errorf("%s: route = %+v ok=%v, want %s", name, rt, ok, want)
		}
	}
	if _, ok := cfg.route("www.google.com"); ok {
		t.Error("public names must not be forwarded")
	}
	if l.HasRule("nas.lan") {
		t.Error("legacy router domains are not explicit rules")
	}
	if !l.HasRule("Git.Example.COM.") {
		t.Error("explicit rule should match case-insensitively with trailing dot")
	}
}

type fakeForwarder struct {
	mu    sync.Mutex
	asked []string
	reply map[string]func(*dns.Msg) (*dns.Msg, error)
}

func (f *fakeForwarder) fn(req *dns.Msg, server string, _ time.Duration) (*dns.Msg, error) {
	f.mu.Lock()
	f.asked = append(f.asked, server)
	h := f.reply[server]
	f.mu.Unlock()
	if h == nil {
		return nil, errors.New("timeout")
	}
	return h(req)
}

func answerA(ip string) func(*dns.Msg) (*dns.Msg, error) {
	return func(req *dns.Msg) (*dns.Msg, error) {
		m := new(dns.Msg)
		m.SetReply(req)
		m.Answer = []dns.RR{&dns.A{
			Hdr: dns.RR_Header{Name: req.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
			A:   net.ParseIP(ip).To4(),
		}}
		return m, nil
	}
}

func rcode(code int) func(*dns.Msg) (*dns.Msg, error) {
	return func(req *dns.Msg) (*dns.Msg, error) {
		m := new(dns.Msg)
		m.SetRcode(req, code)
		return m, nil
	}
}

func TestRuleForwardingFailsOverBetweenServers(t *testing.T) {
	l, _ := New(newMem())
	f := &fakeForwarder{reply: map[string]func(*dns.Msg) (*dns.Msg, error){
		// 10.10.0.53 is down (nil handler = timeout)
		"10.10.0.54:53": rcode(dns.RcodeServerFailure),
		"10.10.0.55:53": answerA("10.10.5.5"),
	}}
	l.SetForwarder(f.fn)
	if err := l.SetConfig(Config{Rules: []ForwardRule{{Name: "Corp", Enabled: true, Zones: []string{"corp.example.com"}, Servers: []string{"10.10.0.53", "10.10.0.54", "10.10.0.55"}}}}); err != nil {
		t.Fatal(err)
	}

	req := new(dns.Msg)
	req.SetQuestion("git.corp.example.com.", dns.TypeA)
	kind, resp, ok := l.ServeDynamicMsg(&nopWriter{}, req, true)
	if !ok || kind != KindForward || resp == nil || len(resp.Answer) != 1 {
		t.Fatalf("kind=%v ok=%v resp=%v", kind, ok, resp)
	}
	if got := resp.Answer[0].(*dns.A).A.String(); got != "10.10.5.5" {
		t.Errorf("answer = %s", got)
	}
	if want := []string{"10.10.0.53:53", "10.10.0.54:53", "10.10.0.55:53"}; !reflect.DeepEqual(f.asked, want) {
		t.Errorf("asked = %v, want %v", f.asked, want)
	}
}

func TestRuleForwardingAllDownGivesSERVFAIL(t *testing.T) {
	l, _ := New(newMem())
	l.SetForwarder((&fakeForwarder{}).fn)
	_ = l.SetConfig(Config{Rules: []ForwardRule{{Enabled: true, Zones: []string{"corp"}, Servers: []string{"10.10.0.53"}}}})
	req := new(dns.Msg)
	req.SetQuestion("db.corp.", dns.TypeA)
	_, resp, ok := l.ServeDynamicMsg(&nopWriter{}, req, true)
	if !ok || resp == nil || resp.Rcode != dns.RcodeServerFailure {
		t.Fatalf("resp = %v ok=%v (must never leak corp names to public DNS)", resp, ok)
	}
}

func TestTestAndInspectReportTheRule(t *testing.T) {
	l, _ := New(newMem())
	l.SetForwarder((&fakeForwarder{reply: map[string]func(*dns.Msg) (*dns.Msg, error){
		"10.10.0.53:53": answerA("10.10.1.1"),
	}}).fn)
	_ = l.SetConfig(Config{Rules: []ForwardRule{{Name: "Corp VPN", Enabled: true, Zones: []string{"corp.example.com"}, Servers: []string{"10.10.0.53"}}}})

	res := l.Test("wiki.corp.example.com", dns.TypeA)
	if !res.Matched || res.Rule != "Corp VPN" || res.Server != "10.10.0.53:53" || res.Rcode != "NOERROR" || len(res.Answers) != 1 || !strings.Contains(res.Answers[0], "10.10.1.1") {
		t.Fatalf("test result = %+v", res)
	}
	if miss := l.Test("www.google.com", dns.TypeA); miss.Matched || miss.Error == "" {
		t.Errorf("unmatched test = %+v", miss)
	}

	insp := l.Inspect("wiki.corp.example.com", dns.TypeA)
	if !insp.Matched || insp.Kind != KindForward || insp.Rule != "Corp VPN" || !insp.Dynamic || !strings.Contains(insp.Detail, "Corp VPN") {
		t.Errorf("inspect = %+v", insp)
	}
}
