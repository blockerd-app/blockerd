package localdns

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// ---------- persistence ----------

func TestNewStartsWithDefaults(t *testing.T) {
	l, err := New(newMem())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(l.Config(), DefaultConfig()) {
		t.Errorf("config = %+v", l.Config())
	}
	if len(l.Records()) != 0 {
		t.Error("no records expected")
	}
}

func TestRecordsAndConfigSurviveARestart(t *testing.T) {
	st := newMem()
	l1, _ := New(st, "127.0.0.1:53")
	a := mustAdd(t, l1, "nas.lan", "A", "192.168.0.10")
	if err := l1.SetConfig(Config{Upstream: "192.168.0.1", Domains: []string{"lan"}, MDNS: true}); err != nil {
		t.Fatal(err)
	}

	l2, err := New(st, "127.0.0.1:53")
	if err != nil {
		t.Fatal(err)
	}
	recs := l2.Records()
	if len(recs) != 1 || recs[0].ID != a.ID || recs[0].Value != "192.168.0.10" {
		t.Errorf("records after restart = %+v", recs)
	}
	if c := l2.Config(); c.Upstream != "192.168.0.1:53" || !c.MDNS || c.Reverse {
		t.Errorf("config after restart = %+v", c)
	}
}

func TestDamagedSavedDataStillGivesAUsableResolver(t *testing.T) {
	st := newMem()
	st.m[settingsKey] = "{not json"
	l, err := New(st)
	if err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("err = %v, want a damaged-data error", err)
	}
	if l == nil {
		t.Fatal("must still return a usable Local")
	}
	mustAdd(t, l, "x.lan", "A", "10.0.0.1") // and it works
}

func TestSavedInvalidRecordsAreSkippedAndReported(t *testing.T) {
	st := newMem()
	b, _ := json.Marshal(stored{Version: 1, Config: DefaultConfig(), Records: []Record{
		{ID: "ok", Name: "ok.lan", Type: "A", Value: "10.0.0.1"},
		{ID: "bad", Name: "bad name", Type: "A", Value: "10.0.0.2"},
	}})
	st.m[settingsKey] = string(b)
	l, err := New(st)
	if err == nil || !strings.Contains(err.Error(), "1 saved") {
		t.Errorf("err = %v", err)
	}
	if len(l.Records()) != 1 {
		t.Errorf("records = %+v", l.Records())
	}
}

func TestStoreReadErrorIsReported(t *testing.T) {
	st := newMem()
	st.getErr = errBoom
	if l, err := New(st); !errors.Is(err, errBoom) || l == nil {
		t.Errorf("err = %v, l = %v", err, l)
	}
}

func TestFailedSaveRollsEverythingBack(t *testing.T) {
	l, st := newLocal(t, nil)
	keep := mustAdd(t, l, "keep.lan", "A", "10.0.0.1")
	before := l.Config()

	st.fail(errBoom)
	if _, err := l.AddRecord(Record{Name: "new.lan", Type: "A", Value: "10.0.0.2"}); !errors.Is(err, errBoom) {
		t.Errorf("add err = %v", err)
	}
	if err := l.SetConfig(Config{Upstream: "10.0.0.1"}); !errors.Is(err, errBoom) {
		t.Errorf("config err = %v", err)
	}
	if err := l.DeleteRecord(keep.ID); !errors.Is(err, errBoom) {
		t.Errorf("delete err = %v", err)
	}
	if recs := l.Records(); len(recs) != 1 || recs[0].ID != keep.ID {
		t.Errorf("records after failed saves = %+v", recs)
	}
	if !reflect.DeepEqual(l.Config(), before) {
		t.Errorf("config changed despite a failed save: %+v", l.Config())
	}
}

func TestDeleteUnknownRecord(t *testing.T) {
	l, _ := newLocal(t, nil)
	if err := l.DeleteRecord("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestConfigIsReturnedAsACopy(t *testing.T) {
	l, _ := newLocal(t, nil)
	c := l.Config()
	c.Domains[0] = "hacked"
	if l.Config().Domains[0] == "hacked" {
		t.Error("Config() must not expose internal state")
	}
}

func TestSetConfigRejectsALoop(t *testing.T) {
	l, _ := newLocal(t, nil)
	if err := l.SetConfig(Config{Upstream: "127.0.0.1:53"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v", err)
	}
}

// ---------- answering real queries over UDP ----------

// fakeRouter answers like a home router's DNS: a few LAN names, everything else NXDOMAIN.
func fakeRouter(t *testing.T) (addr string, asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	addr = startUDP(t, dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		q := r.Question[0]
		mu.Lock()
		seen = append(seen, strings.ToLower(q.Name))
		mu.Unlock()
		m := new(dns.Msg)
		m.SetReply(r)
		answers := map[string]string{"macbook.lan.": "192.168.0.50", "nas.": "192.168.0.60"}
		switch ip, ok := answers[strings.ToLower(q.Name)]; {
		case ok && q.Qtype == dns.TypeA:
			rr, _ := dns.NewRR(q.Name + " 120 IN A " + ip)
			m.Answer = append(m.Answer, rr)
		case strings.ToLower(q.Name) == "50.0.168.192.in-addr.arpa." && q.Qtype == dns.TypePTR:
			rr, _ := dns.NewRR(q.Name + " 120 IN PTR macbook.lan.")
			m.Answer = append(m.Answer, rr)
		case ok:
		default:
			m.Rcode = dns.RcodeNameError
		}
		_ = w.WriteMsg(m)
	}))
	return addr, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

func TestAdminRecordsAreAnsweredAuthoritatively(t *testing.T) {
	l, _ := newLocal(t, nil)
	mustAdd(t, l, "nas.lan", "A", "192.168.0.10")
	mustAdd(t, l, "nas.lan", "AAAA", "fd00::10")
	mustAdd(t, l, "only4.lan", "A", "192.168.0.11")
	addr := startUDP(t, front(l))

	r := ask(t, addr, "NAS.lan", dns.TypeA)
	if r.Rcode != dns.RcodeSuccess || !r.Authoritative || !reflect.DeepEqual(ips(r), []string{"192.168.0.10"}) {
		t.Fatalf("A: rcode %d aa=%v answers %v", r.Rcode, r.Authoritative, ips(r))
	}
	if ttl := r.Answer[0].Header().Ttl; ttl != defaultTTL {
		t.Errorf("ttl = %d", ttl)
	}
	if got := ips(ask(t, addr, "nas.lan", dns.TypeAAAA)); !reflect.DeepEqual(got, []string{"fd00::10"}) {
		t.Errorf("AAAA = %v", got)
	}

	// An AAAA question for a name that only has an A record is NODATA, not NXDOMAIN
	// and not "ask the public resolver": otherwise browsers would stall.
	r = ask(t, addr, "only4.lan", dns.TypeAAAA)
	if r.Rcode != dns.RcodeSuccess || len(r.Answer) != 0 || !r.Authoritative {
		t.Errorf("NODATA expected, got rcode %d answers %d aa=%v", r.Rcode, len(r.Answer), r.Authoritative)
	}
}

func TestCNAMEChainsAndOutsideTargets(t *testing.T) {
	l, _ := newLocal(t, nil)
	mustAdd(t, l, "nas.lan", "A", "192.168.0.10")
	mustAdd(t, l, "web.lan", "CNAME", "nas.lan")
	mustAdd(t, l, "ext.lan", "CNAME", "example.com")
	addr := startUDP(t, front(l))

	r := ask(t, addr, "web.lan", dns.TypeA)
	if len(r.Answer) != 2 || r.Answer[0].Header().Rrtype != dns.TypeCNAME || !reflect.DeepEqual(ips(r), []string{"192.168.0.10"}) {
		t.Errorf("chain answer = %v", r.Answer)
	}

	// without a resolver callback the CNAME alone is returned
	if r := ask(t, addr, "ext.lan", dns.TypeA); len(r.Answer) != 1 {
		t.Errorf("answers = %v", r.Answer)
	}
	// with one, the outside target is resolved and appended
	l.SetResolver(func(name string, qt uint16) ([]dns.RR, error) {
		if name != "example.com" || qt != dns.TypeA {
			t.Errorf("Resolve(%q, %d)", name, qt)
		}
		rr, _ := dns.NewRR("example.com. 60 IN A 93.184.216.34")
		return []dns.RR{rr}, nil
	})
	if r := ask(t, addr, "ext.lan", dns.TypeA); len(r.Answer) != 2 || !reflect.DeepEqual(ips(r), []string{"93.184.216.34"}) {
		t.Errorf("answers = %v", r.Answer)
	}
	l.SetResolver(func(string, uint16) ([]dns.RR, error) { return nil, errBoom })
	if r := ask(t, addr, "ext.lan", dns.TypeA); r.Rcode != dns.RcodeSuccess || len(r.Answer) != 1 {
		t.Errorf("a failing Resolve must still return the CNAME: %v", r.Answer)
	}
}

func TestPTRForLocalRecords(t *testing.T) {
	l, _ := newLocal(t, nil)
	mustAdd(t, l, "nas.lan", "A", "192.168.0.10")
	addr := startUDP(t, front(l))

	r := ask(t, addr, "10.0.168.192.in-addr.arpa", dns.TypePTR)
	if len(r.Answer) != 1 || r.Answer[0].(*dns.PTR).Ptr != "nas.lan." || !r.Authoritative {
		t.Errorf("PTR answer = %v", r.Answer)
	}
	if r := ask(t, addr, "77.0.168.192.in-addr.arpa", dns.TypePTR); r.Rcode != dns.RcodeRefused {
		t.Error("an unknown address must fall through (no router configured)")
	}
}

func TestLocalhostIsBuiltIn(t *testing.T) {
	l, _ := newLocal(t, nil)
	addr := startUDP(t, front(l))
	for _, name := range []string{"localhost", "app.localhost"} {
		if got := ips(ask(t, addr, name, dns.TypeA)); !reflect.DeepEqual(got, []string{"127.0.0.1"}) {
			t.Errorf("%s A = %v", name, got)
		}
		if got := ips(ask(t, addr, name, dns.TypeAAAA)); !reflect.DeepEqual(got, []string{"::1"}) {
			t.Errorf("%s AAAA = %v", name, got)
		}
	}
	if r := ask(t, addr, "localhost", dns.TypeTXT); r.Rcode != dns.RcodeSuccess || len(r.Answer) != 0 {
		t.Errorf("TXT = %v", r)
	}
}

func TestAnAdminRecordBeatsTheBuiltinAndTheRouter(t *testing.T) {
	router, asked := fakeRouter(t)
	l, _ := newLocal(t, func(c *Config) { c.Upstream = router })
	mustAdd(t, l, "macbook.lan", "A", "10.9.9.9") // router says 192.168.0.50
	addr := startUDP(t, front(l))

	if got := ips(ask(t, addr, "macbook.lan", dns.TypeA)); !reflect.DeepEqual(got, []string{"10.9.9.9"}) {
		t.Errorf("A = %v, the admin record must win", got)
	}
	if len(asked()) != 0 {
		t.Errorf("the router was asked: %v", asked())
	}
}

func TestPublicNamesFallThrough(t *testing.T) {
	router, asked := fakeRouter(t)
	l, _ := newLocal(t, func(c *Config) { c.Upstream = router })
	addr := startUDP(t, front(l))

	for _, name := range []string{"example.com", "www.google.com", "1.1.1.1.in-addr.arpa", "notlan.example.net"} {
		if r := ask(t, addr, name, dns.TypeA); r.Rcode != dns.RcodeRefused {
			t.Errorf("%s: rcode %d, want it to fall through", name, r.Rcode)
		}
	}
	if len(asked()) != 0 {
		t.Errorf("public names leaked to the router: %v", asked())
	}
}

func TestLANNamesGoToTheRouter(t *testing.T) {
	router, asked := fakeRouter(t)
	l, _ := newLocal(t, func(c *Config) { c.Upstream = router })
	addr := startUDP(t, front(l))

	if got := ips(ask(t, addr, "macbook.lan", dns.TypeA)); !reflect.DeepEqual(got, []string{"192.168.0.50"}) {
		t.Errorf("macbook.lan = %v", got)
	}
	// a bare name, as typed in a browser or ssh
	if got := ips(ask(t, addr, "nas", dns.TypeA)); !reflect.DeepEqual(got, []string{"192.168.0.60"}) {
		t.Errorf("nas = %v", got)
	}
	// reverse lookup of a private address
	r := ask(t, addr, "50.0.168.192.in-addr.arpa", dns.TypePTR)
	if len(r.Answer) != 1 || r.Answer[0].(*dns.PTR).Ptr != "macbook.lan." {
		t.Errorf("PTR = %v", r.Answer)
	}
	// the router's NXDOMAIN is passed on as is, not retried publicly
	if r := ask(t, addr, "missing.lan", dns.TypeA); r.Rcode != dns.RcodeNameError {
		t.Errorf("rcode = %d, want NXDOMAIN", r.Rcode)
	}
	if got := asked(); len(got) != 4 {
		t.Errorf("router saw %v", got)
	}
}

func TestForwardingSwitchesTurnOff(t *testing.T) {
	router, _ := fakeRouter(t)
	l, _ := newLocal(t, func(c *Config) { c.Upstream = router; c.Reverse = false; c.SingleLabel = false })
	addr := startUDP(t, front(l))
	if r := ask(t, addr, "nas", dns.TypeA); r.Rcode != dns.RcodeRefused {
		t.Errorf("single label with the switch off: rcode %d", r.Rcode)
	}
	if r := ask(t, addr, "50.0.168.192.in-addr.arpa", dns.TypePTR); r.Rcode != dns.RcodeRefused {
		t.Errorf("reverse with the switch off: rcode %d", r.Rcode)
	}
	if got := ips(ask(t, addr, "macbook.lan", dns.TypeA)); len(got) != 1 {
		t.Errorf("domains must still forward, got %v", got)
	}
}

func TestWithoutARouterLANNamesFallThroughButBareNamesStayLocal(t *testing.T) {
	l, _ := newLocal(t, nil) // no upstream
	addr := startUDP(t, front(l))

	if r := ask(t, addr, "macbook.lan", dns.TypeA); r.Rcode != dns.RcodeRefused {
		t.Errorf("macbook.lan: rcode %d, nothing to forward to", r.Rcode)
	}
	// "nas" must never be sent to the public resolvers
	if r := ask(t, addr, "nas", dns.TypeA); r.Rcode != dns.RcodeNameError {
		t.Errorf("nas: rcode %d, want NXDOMAIN", r.Rcode)
	}
	if r := ask(t, addr, ".", dns.TypeNS); r.Rcode != dns.RcodeRefused {
		t.Errorf("the root must fall through, rcode %d", r.Rcode)
	}
}

func TestRouterDownGivesSERVFAILNotALeak(t *testing.T) {
	dead := startUDP(t, dns.HandlerFunc(func(dns.ResponseWriter, *dns.Msg) {})) // never answers
	l, _ := newLocal(t, func(c *Config) { c.Upstream = dead })
	l.ForwardTimeout = 150 * time.Millisecond
	addr := startUDP(t, front(l))

	start := time.Now()
	r := ask(t, addr, "macbook.lan", dns.TypeA)
	if r.Rcode != dns.RcodeServerFailure {
		t.Errorf("rcode = %d, want SERVFAIL", r.Rcode)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestTruncatedRouterAnswersAreRetriedOverTCP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", pc.LocalAddr().String()) // same port number for TCP
	if err != nil {
		pc.Close()
		t.Skip("cannot bind the same TCP port")
	}
	full := func(r *dns.Msg) *dns.Msg {
		m := new(dns.Msg)
		m.SetReply(r)
		rr, _ := dns.NewRR("big.lan. 60 IN A 192.168.0.77")
		m.Answer = []dns.RR{rr}
		return m
	}
	var tcpHits int
	var mu sync.Mutex
	started := make(chan struct{}, 2)
	udp := &dns.Server{PacketConn: pc, NotifyStartedFunc: func() { started <- struct{}{} }, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Truncated = true
		_ = w.WriteMsg(m)
	})}
	tcp := &dns.Server{Listener: ln, NotifyStartedFunc: func() { started <- struct{}{} }, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		mu.Lock()
		tcpHits++
		mu.Unlock()
		_ = w.WriteMsg(full(r))
	})}
	go udp.ActivateAndServe()
	go tcp.ActivateAndServe()
	<-started
	<-started
	t.Cleanup(func() { udp.Shutdown(); tcp.Shutdown() })

	l, _ := newLocal(t, func(c *Config) { c.Upstream = pc.LocalAddr().String() })
	addr := startUDP(t, front(l))
	if got := ips(ask(t, addr, "big.lan", dns.TypeA)); !reflect.DeepEqual(got, []string{"192.168.0.77"}) {
		t.Errorf("answer = %v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if tcpHits != 1 {
		t.Errorf("tcp hits = %d", tcpHits)
	}
}

func TestLargeAnswersAreTruncatedForPlainUDPClients(t *testing.T) {
	l, _ := newLocal(t, nil)
	for i := 1; i <= 60; i++ {
		mustAdd(t, l, "big.lan", "A", "10.0.0."+itoa(i))
	}
	addr := startUDP(t, front(l))

	r := ask(t, addr, "big.lan", dns.TypeA)
	if !r.Truncated || len(r.Answer) == 0 || len(r.Answer) >= 60 {
		t.Errorf("truncated=%v answers=%d, want a TC reply that fits 512 bytes", r.Truncated, len(r.Answer))
	}
	// a client that announces a larger buffer gets everything
	m := new(dns.Msg)
	m.SetQuestion("big.lan.", dns.TypeA)
	m.SetEdns0(4096, false)
	c := &dns.Client{Net: "udp", Timeout: 2 * time.Second}
	r2, _, err := c.Exchange(m, addr)
	if err != nil || r2.Truncated || len(r2.Answer) != 60 || r2.IsEdns0() == nil {
		t.Errorf("EDNS reply: err=%v truncated=%v answers=%d edns=%v", err, r2 != nil && r2.Truncated, len(r2.Answer), r2 != nil && r2.IsEdns0() != nil)
	}
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

func TestOnlyPlainQueriesAreHandled(t *testing.T) {
	l, _ := newLocal(t, nil)
	mustAdd(t, l, "nas.lan", "A", "10.0.0.1")
	w := &nopWriter{}

	for why, m := range map[string]*dns.Msg{
		"no question":   {},
		"two questions": {Question: []dns.Question{{Name: "nas.lan.", Qtype: dns.TypeA, Qclass: dns.ClassINET}, {Name: "nas.lan.", Qtype: dns.TypeA, Qclass: dns.ClassINET}}},
		"chaos class":   {Question: []dns.Question{{Name: "nas.lan.", Qtype: dns.TypeA, Qclass: dns.ClassCHAOS}}},
		"update opcode": {MsgHdr: dns.MsgHdr{Opcode: dns.OpcodeUpdate}, Question: []dns.Question{{Name: "nas.lan.", Qtype: dns.TypeA, Qclass: dns.ClassINET}}},
		"notify opcode": {MsgHdr: dns.MsgHdr{Opcode: dns.OpcodeNotify}, Question: []dns.Question{{Name: "nas.lan.", Qtype: dns.TypeA, Qclass: dns.ClassINET}}},
	} {
		if _, ok := l.Serve(w, m); ok {
			t.Errorf("%s must not be handled", why)
		}
	}
	if w.n != 0 {
		t.Errorf("wrote %d messages", w.n)
	}
}

type nopWriter struct{ n int }

func (w *nopWriter) LocalAddr() net.Addr       { return &net.UDPAddr{} }
func (w *nopWriter) RemoteAddr() net.Addr      { return &net.UDPAddr{} }
func (w *nopWriter) WriteMsg(*dns.Msg) error   { w.n++; return nil }
func (w *nopWriter) Write([]byte) (int, error) { w.n++; return 0, nil }
func (w *nopWriter) Close() error              { return nil }
func (w *nopWriter) TsigStatus() error         { return nil }
func (w *nopWriter) TsigTimersOnly(bool)       {}
func (w *nopWriter) Hijack()                   {}

func TestServeReportsHowItAnswered(t *testing.T) {
	router, _ := fakeRouter(t)
	l, _ := newLocal(t, func(c *Config) { c.Upstream = router })
	mustAdd(t, l, "nas.lan", "A", "10.0.0.1")
	w := &nopWriter{}
	q := func(name string, qt uint16) *dns.Msg {
		m := new(dns.Msg)
		m.SetQuestion(name, qt)
		return m
	}
	for _, c := range []struct {
		name string
		qt   uint16
		kind Kind
		ok   bool
	}{
		{"nas.lan.", dns.TypeA, KindRecord, true},
		{"localhost.", dns.TypeA, KindBuiltin, true},
		{"macbook.lan.", dns.TypeA, KindForward, true},
		{"example.com.", dns.TypeA, "", false},
	} {
		kind, ok := l.Serve(w, q(c.name, c.qt))
		if kind != c.kind || ok != c.ok {
			t.Errorf("%s: kind %q ok %v, want %q %v", c.name, kind, ok, c.kind, c.ok)
		}
	}
}

func TestConcurrentChangesAndQueries(t *testing.T) {
	l, _ := newLocal(t, nil)
	mustAdd(t, l, "base.lan", "A", "10.0.0.1")
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				name := "h" + itoa(i) + "x" + itoa(j) + ".lan"
				if r, err := l.AddRecord(Record{Name: name, Type: "A", Value: "10.0.1." + itoa(j+1)}); err == nil && j%2 == 0 {
					_ = l.DeleteRecord(r.ID)
				}
				l.table.Lookup(name, dns.TypeA)
				_ = l.Config()
				_ = l.SetConfig(Config{Domains: []string{"lan"}, Reverse: j%2 == 0})
				l.Serve(&nopWriter{}, func() *dns.Msg { m := new(dns.Msg); m.SetQuestion("base.lan.", dns.TypeA); return m }())
			}
		}(i)
	}
	wg.Wait()
	if _, _, ex := l.table.Lookup("base.lan", dns.TypeA); !ex {
		t.Error("base record lost")
	}
}

func TestMDNSLive(t *testing.T) {
	h, err := os.Hostname()
	if err != nil {
		t.Skip("no hostname")
	}
	name := strings.ToLower(h) + ".local"
	t.Logf("Testing .local resolution for: %s", name)

	ips, err := net.LookupIP(name)
	t.Logf("net.LookupIP(%s): %v, err=%v", name, ips, err)

	res := mdnsLookup(context.Background(), name, dns.TypeA, 500*time.Millisecond)
	t.Logf("mdnsLookup(%s, A): rrs=%v, nodata=%v", name, res.rrs, res.nodata)
}
