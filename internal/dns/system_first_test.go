package dns

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

type fakeMode int

const (
	fakeAnswer fakeMode = iota
	fakeNXDomain
	fakeNoData
	fakeDrop
)

// fakeResolver answers every A query according to mode.
func fakeResolver(t *testing.T, ip string, mode fakeMode) (addr string, hits *atomic.Int32) {
	t.Helper()
	hits = new(atomic.Int32)
	started := make(chan struct{})
	srv := &mdns.Server{
		Addr: "127.0.0.1:0", Net: "udp",
		NotifyStartedFunc: func() { close(started) },
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			hits.Add(1)
			if mode == fakeDrop {
				return
			}
			m := new(mdns.Msg)
			m.SetReply(r)
			switch mode {
			case fakeAnswer:
				m.Answer = []mdns.RR{&mdns.A{
					Hdr: mdns.RR_Header{Name: r.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60},
					A:   net.ParseIP(ip),
				}}
			case fakeNXDomain:
				m.SetRcode(r, mdns.RcodeNameError)
			case fakeNoData:
				// NOERROR with empty Answer section
			}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = srv.ListenAndServe() }()
	<-started
	t.Cleanup(func() { _ = srv.Shutdown() })
	return srv.PacketConn.LocalAddr().String(), hits
}

func query() *mdns.Msg {
	r := new(mdns.Msg)
	r.SetQuestion("example.com.", mdns.TypeA)
	return r
}

func TestResolveAsksUpstreamsBeforeSystemResolver(t *testing.T) {
	up, upHits := fakeResolver(t, "9.9.9.9", fakeAnswer)
	sys, sysHits := fakeResolver(t, "10.0.0.1", fakeAnswer)
	h := &Handler{Upstreams: []string{up}, SystemDNS: func() []string { return []string{sys} }}

	resp, via := h.resolve(query())
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "9.9.9.9" {
		t.Fatalf("want the upstream answer, got %v", resp)
	}
	if via != up {
		t.Errorf("via = %q, want %q", via, up)
	}
	if upHits.Load() != 1 || sysHits.Load() != 0 {
		t.Errorf("hits up=%d sys=%d, system fallback must stay unused", upHits.Load(), sysHits.Load())
	}
}

func TestResolveFallsBackToSystemOnNXDomain(t *testing.T) {
	up, upHits := fakeResolver(t, "", fakeNXDomain)
	sys, sysHits := fakeResolver(t, "10.0.0.42", fakeAnswer)
	h := &Handler{Upstreams: []string{up}, SystemDNS: func() []string { return []string{sys} }}

	resp, via := h.resolve(query())
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "10.0.0.42" {
		t.Fatalf("want internal system DNS answer on upstream NXDOMAIN, got %v", resp)
	}
	if via != sys+" (system)" {
		t.Errorf("via = %q, want %q", via, sys+" (system)")
	}
	if upHits.Load() != 1 || sysHits.Load() != 1 {
		t.Errorf("hits up=%d sys=%d, want 1 and 1", upHits.Load(), sysHits.Load())
	}
}

func TestResolveFallsBackToSystemOnNoData(t *testing.T) {
	up, upHits := fakeResolver(t, "", fakeNoData)
	sys, sysHits := fakeResolver(t, "10.0.0.43", fakeAnswer)
	h := &Handler{Upstreams: []string{up}, SystemDNS: func() []string { return []string{sys} }}

	resp, via := h.resolve(query())
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "10.0.0.43" {
		t.Fatalf("want internal system DNS answer on upstream empty NOERROR, got %v", resp)
	}
	if via != sys+" (system)" {
		t.Errorf("via = %q, want %q", via, sys+" (system)")
	}
	if upHits.Load() != 1 || sysHits.Load() != 1 {
		t.Errorf("hits up=%d sys=%d, want 1 and 1", upHits.Load(), sysHits.Load())
	}
}

func TestResolveFallsBackToSystemWhenUpstreamsFail(t *testing.T) {
	deadUp, _ := fakeResolver(t, "", fakeDrop)
	sys, sysHits := fakeResolver(t, "10.0.0.44", fakeAnswer)
	h := &Handler{Upstreams: []string{deadUp}, SystemDNS: func() []string { return []string{sys} }}

	resp, via := h.resolve(query())
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "10.0.0.44" {
		t.Fatalf("want system DNS answer when upstream drops, got %v", resp)
	}
	if via != sys+" (system)" {
		t.Errorf("via = %q", via)
	}
	if sysHits.Load() != 1 {
		t.Errorf("sysHits = %d, want 1", sysHits.Load())
	}
}

func TestResolvePreservesUpstreamNXDomainAndSkipsDeadSystem(t *testing.T) {
	up, _ := fakeResolver(t, "", fakeNXDomain)
	deadSys, deadHits := fakeResolver(t, "", fakeDrop)
	h := &Handler{Upstreams: []string{up}, SystemDNS: func() []string { return []string{deadSys} }}

	resp, via := h.resolve(query())
	if resp == nil || resp.Rcode != mdns.RcodeNameError {
		t.Fatalf("want upstream NXDOMAIN preserved when system DNS is dead, got %v", resp)
	}
	if via != up {
		t.Errorf("via = %q, want %q", via, up)
	}

	// Dead system resolver is backed off: second NXDOMAIN does not wait on another timeout.
	start := time.Now()
	resp, _ = h.resolve(query())
	if resp == nil || resp.Rcode != mdns.RcodeNameError {
		t.Fatalf("second query: want NXDOMAIN, got %v", resp)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("second query waited %v on the dead system resolver", d)
	}
	if deadHits.Load() != 1 {
		t.Errorf("dead system resolver asked %d times, want 1", deadHits.Load())
	}
}

func TestResolveWithoutSystemResolversUsesUpstreams(t *testing.T) {
	up, _ := fakeResolver(t, "9.9.9.9", fakeAnswer)
	h := &Handler{Upstreams: []string{up}, SystemDNS: func() []string { return nil }}
	if resp, _ := h.resolve(query()); resp == nil {
		t.Fatal("want an upstream answer")
	}
}

func queryFor(name string) *mdns.Msg {
	r := new(mdns.Msg)
	r.SetQuestion(mdns.Fqdn(name), mdns.TypeA)
	return r
}

func TestResolveDomainDNSBeatsPublicUpstreamSplitHorizon(t *testing.T) {
	pub, pubHits := fakeResolver(t, "1.2.3.4", fakeAnswer)
	wg, wgHits := fakeResolver(t, "10.9.1.50", fakeAnswer)

	h := &Handler{
		Upstreams: []string{pub},
		DomainDNS: func(name string) []string {
			if name == "corp.example.com" || name == "jira.corp.example.com" {
				return []string{wg}
			}
			return nil
		},
	}

	// Matching domain goes straight to WireGuard / /etc/resolver nameserver, never touches public upstream
	resp, via := h.resolve(queryFor("jira.corp.example.com"))
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "10.9.1.50" {
		t.Fatalf("want split-horizon internal IP 10.9.1.50, got %v", resp)
	}
	if via != wg+" (domain)" {
		t.Errorf("via = %q, want %q", via, wg+" (domain)")
	}
	if wgHits.Load() != 1 || pubHits.Load() != 0 {
		t.Errorf("hits wg=%d pub=%d, want 1 and 0 (no public leak)", wgHits.Load(), pubHits.Load())
	}

	// Unrelated domain still uses public upstream
	resp, via = h.resolve(queryFor("example.org"))
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "1.2.3.4" {
		t.Fatalf("want public IP 1.2.3.4, got %v", resp)
	}
	if via != pub || pubHits.Load() != 1 {
		t.Errorf("unrelated domain: via=%q pubHits=%d", via, pubHits.Load())
	}
}

func TestResolveDomainDNSDoesNotLeakNXDomainToPublic(t *testing.T) {
	pub, pubHits := fakeResolver(t, "1.2.3.4", fakeAnswer)
	wg, wgHits := fakeResolver(t, "", fakeNXDomain)

	h := &Handler{
		Upstreams: []string{pub},
		DomainDNS: func(string) []string { return []string{wg} },
	}

	resp, via := h.resolve(queryFor("missing.corp.internal"))
	if resp == nil || resp.Rcode != mdns.RcodeNameError {
		t.Fatalf("want NXDOMAIN from domain resolver, got %v", resp)
	}
	if via != wg+" (domain)" {
		t.Errorf("via = %q, want %q", via, wg+" (domain)")
	}
	if wgHits.Load() != 1 || pubHits.Load() != 0 {
		t.Errorf("hits wg=%d pub=%d, want 1 and 0 (NXDOMAIN must not leak to public)", wgHits.Load(), pubHits.Load())
	}
}

func TestResolveDomainDNSFallsBackWhenUnreachable(t *testing.T) {
	pub, pubHits := fakeResolver(t, "1.2.3.4", fakeAnswer)
	deadWG, wgHits := fakeResolver(t, "", fakeDrop)

	h := &Handler{
		Upstreams: []string{pub},
		DomainDNS: func(string) []string { return []string{deadWG} },
	}

	resp, via := h.resolve(queryFor("www.corp.example.com"))
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "1.2.3.4" {
		t.Fatalf("want fallback to public upstream when domain resolver is unreachable, got %v", resp)
	}
	if via != pub || wgHits.Load() != 1 || pubHits.Load() != 1 {
		t.Errorf("via=%q wgHits=%d pubHits=%d", via, wgHits.Load(), pubHits.Load())
	}

	// Second query skips backed-off dead WG server immediately
	start := time.Now()
	resp, _ = h.resolve(queryFor("www.corp.example.com"))
	if resp == nil || time.Since(start) > time.Second || wgHits.Load() != 1 {
		t.Errorf("dead domain resolver was not backed off: wgHits=%d elapsed=%v", wgHits.Load(), time.Since(start))
	}

	// Clearing backoff allows immediate retry once VPN reconnects
	h.ClearSystemDown()
	if h.systemSkipped(deadWG) {
		t.Error("ClearSystemDown should clear backoff")
	}
}

func TestServeDNSEvictsCacheWhenDomainResolverChanges(t *testing.T) {
	pool := NewWorkerPool(2, 50)
	defer pool.Close()

	pub, _ := fakeResolver(t, "1.2.3.4", fakeAnswer)
	wg, _ := fakeResolver(t, "10.9.1.50", fakeAnswer)
	cache := NewCache(100)

	var vpnUp atomic.Bool
	var evicted atomic.Bool
	h := &Handler{
		Matcher:    &mockMatcher{blocked: map[string]bool{}},
		Upstreams:  []string{pub},
		Cache:      cache,
		WorkerPool: pool,
		DomainDNS: func(name string) []string {
			if vpnUp.Load() {
				if evicted.CompareAndSwap(false, true) {
					cache.Delete("corp.example.com", 0, true)
				}
				return []string{wg}
			}
			return nil
		},
	}

	// Before VPN connects: gets public IP and caches it
	w1 := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 50000}}
	h.ServeDNS(w1, queryFor("jira.corp.example.com"))
	if w1.msg == nil || len(w1.msg.Answer) == 0 || w1.msg.Answer[0].(*mdns.A).A.String() != "1.2.3.4" {
		t.Fatalf("before VPN: want 1.2.3.4, got %v", w1.msg)
	}
	// Give worker pool a moment to populate cache
	time.Sleep(30 * time.Millisecond)

	// VPN connects: DomainDNS hook evicts corp.example.com before Cache.Get,
	// so the very next query returns the internal VPN IP immediately.
	vpnUp.Store(true)
	w2 := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 50001}}
	h.ServeDNS(w2, queryFor("jira.corp.example.com"))
	if w2.msg == nil || len(w2.msg.Answer) == 0 || w2.msg.Answer[0].(*mdns.A).A.String() != "10.9.1.50" {
		t.Fatalf("after VPN connect: want 10.9.1.50, got %v", w2.msg)
	}
}

func TestResolveSkipsSystemFallbackOnHTTPSAndSVCBNoData(t *testing.T) {
	up, upHits := fakeResolver(t, "", fakeNoData)
	deadSys, sysHits := fakeResolver(t, "", fakeDrop)
	h := &Handler{Upstreams: []string{up}, SystemDNS: func() []string { return []string{deadSys} }}

	for _, qt := range []uint16{mdns.TypeHTTPS, mdns.TypeSVCB} {
		req := new(mdns.Msg)
		req.SetQuestion("ocsp2.g.aaplimg.com.", qt)
		start := time.Now()
		resp, via := h.resolve(req)
		if resp == nil || resp.Rcode != mdns.RcodeSuccess || len(resp.Answer) != 0 {
			t.Fatalf("qtype %d: want empty NOERROR, got %v", qt, resp)
		}
		if via != up {
			t.Errorf("qtype %d: via = %q, want %q", qt, via, up)
		}
		if d := time.Since(start); d > 200*time.Millisecond {
			t.Errorf("qtype %d: took %v, should not stall on system fallback", qt, d)
		}
	}
	if upHits.Load() != 2 || sysHits.Load() != 0 {
		t.Errorf("hits up=%d sys=%d, want 2 and 0", upHits.Load(), sysHits.Load())
	}
}

func TestResolveSystemHedgesWhenFirstServerDrops(t *testing.T) {
	up, _ := fakeResolver(t, "", fakeNXDomain)
	deadSys, _ := fakeResolver(t, "", fakeDrop)
	goodSys, goodHits := fakeResolver(t, "10.0.0.55", fakeAnswer)
	h := &Handler{
		Upstreams: []string{up},
		SystemDNS: func() []string { return []string{deadSys, goodSys} },
	}

	start := time.Now()
	resp, via := h.resolve(queryFor("nas.local.lan"))
	elapsed := time.Since(start)
	if resp == nil || len(resp.Answer) == 0 || resp.Answer[0].(*mdns.A).A.String() != "10.0.0.55" {
		t.Fatalf("want answer 10.0.0.55 from hedged secondary, got %v", resp)
	}
	if via != goodSys+" (system)" {
		t.Errorf("via = %q, want %q", via, goodSys+" (system)")
	}
	if goodHits.Load() != 1 {
		t.Errorf("goodHits = %d, want 1", goodHits.Load())
	}
	// Should succeed shortly after the 100ms hedge delay, well before the 400ms timeout.
	if elapsed >= systemTimeout {
		t.Errorf("hedged fallback took %v, want < %v", elapsed, systemTimeout)
	}
}
