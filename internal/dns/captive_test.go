package dns

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

type blockAllMatcher struct{}

func (blockAllMatcher) Check(string, string) bool { return true }

func startMockDNS(t *testing.T, fn func(*mdns.Msg) *mdns.Msg) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	srv := &mdns.Server{
		PacketConn: pc,
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			if resp := fn(r); resp != nil {
				_ = w.WriteMsg(resp)
			}
		}),
	}
	ready := make(chan struct{})
	srv.NotifyStartedFunc = func() { close(ready) }
	go srv.ActivateAndServe()
	<-ready
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func makeAReply(r *mdns.Msg, ip string) *mdns.Msg {
	m := new(mdns.Msg)
	m.SetReply(r)
	m.Answer = []mdns.RR{&mdns.A{
		Hdr: mdns.RR_Header{Name: r.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 300},
		A:   net.ParseIP(ip),
	}}
	return m
}

func TestCaptivePortalProbeBypassesBlockCacheAndPrefersSystemDNS(t *testing.T) {
	var publicHits atomic.Int32
	var sysHits atomic.Int32
	var currentIP atomic.Value
	currentIP.Store("192.168.50.1")

	publicAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		publicHits.Add(1)
		return makeAReply(r, "17.253.144.10")
	})
	sysAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		sysHits.Add(1)
		return makeAReply(r, currentIP.Load().(string))
	})

	h := &Handler{
		Matcher:         blockAllMatcher{}, // even if blocklist matches everything
		SyncThreatCheck: func(string, string, string) bool { return true },
		Upstreams:       []string{publicAddr},
		SystemDNS:       func() []string { return []string{sysAddr} },
		Cache:           NewCache(100),
	}
	h.SetRemoteDNS(publicAddr) // even in Remote Forward mode!
	defer h.Close()

	// Pre-populate stale cache entry for captive.apple.com from previous Wi-Fi.
	q := new(mdns.Msg)
	q.SetQuestion("captive.apple.com.", mdns.TypeA)
	h.Cache.Put("captive.apple.com|1|1", makeAReply(q, "17.253.144.10"))

	// Query 1: must bypass blocklist, AI, remote DNS, and cache -> hit SystemDNS.
	rw1 := &captureRW{}
	h.ServeDNS(rw1, q.Copy())
	if rw1.msg == nil || len(rw1.msg.Answer) != 1 || rw1.msg.Answer[0].(*mdns.A).A.String() != "192.168.50.1" {
		t.Fatalf("query 1 got %v, want 192.168.50.1 from SystemDNS", rw1.msg)
	}
	if publicHits.Load() != 0 {
		t.Fatalf("expected 0 public/remote hits for captive.apple.com, got %d", publicHits.Load())
	}

	// Simulate switching to a new Wi-Fi whose gateway returns a different IP.
	currentIP.Store("10.20.30.1")
	rw2 := &captureRW{}
	h.ServeDNS(rw2, q.Copy())
	if rw2.msg == nil || len(rw2.msg.Answer) != 1 || rw2.msg.Answer[0].(*mdns.A).A.String() != "10.20.30.1" {
		t.Fatalf("query 2 got %v, want fresh 10.20.30.1 (must not be cached)", rw2.msg)
	}
	if sysHits.Load() != 2 {
		t.Fatalf("expected 2 live SystemDNS hits, got %d", sysHits.Load())
	}
}

func TestCaptiveFallbackFastPathWhenPublicUpstreamsBlocked(t *testing.T) {
	// Blackhole upstream simulates a captive Wi-Fi firewall silently dropping UDP/53 to 1.1.1.1.
	var blackholeHits atomic.Int32
	blackholeAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		blackholeHits.Add(1)
		return nil // drop packet
	})
	var sysHits atomic.Int32
	sysAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		sysHits.Add(1)
		return makeAReply(r, "10.99.0.1")
	})

	h := &Handler{
		Matcher:   allowAllMatcher{},
		Upstreams: []string{blackholeAddr},
		SystemDNS: func() []string { return []string{sysAddr} },
		Cache:     NewCache(100),
	}
	defer h.Close()

	// 1. First portal domain query: blackhole times out, falls back to SystemDNS, enters captive fallback.
	q1 := new(mdns.Msg)
	q1.SetQuestion("login.hotel-guest.example.", mdns.TypeA)
	rw1 := &captureRW{}
	h.ServeDNS(rw1, q1)
	if rw1.msg == nil || len(rw1.msg.Answer) != 1 || rw1.msg.Answer[0].(*mdns.A).A.String() != "10.99.0.1" {
		t.Fatalf("q1 got %v, want 10.99.0.1", rw1.msg)
	}
	if !h.inCaptiveFallback() {
		t.Fatal("expected Handler to enter captive fallback mode after public upstream drop + SystemDNS success")
	}
	// Captive-hijacked IP must NOT be cached so it doesn't linger after sign-in.
	if cached, _ := h.Cache.Get("login.hotel-guest.example|1|1"); cached != nil {
		t.Fatal("expected captive-fallback answer not to be cached")
	}

	// 2. Second query for another login page asset must go straight to SystemDNS without waiting on blackhole!
	hitsBefore := blackholeHits.Load()
	start := time.Now()
	q2 := new(mdns.Msg)
	q2.SetQuestion("assets.hotel-guest.example.", mdns.TypeA)
	rw2 := &captureRW{}
	h.ServeDNS(rw2, q2)
	elapsed := time.Since(start)
	if rw2.msg == nil || len(rw2.msg.Answer) != 1 || rw2.msg.Answer[0].(*mdns.A).A.String() != "10.99.0.1" {
		t.Fatalf("q2 got %v, want 10.99.0.1", rw2.msg)
	}
	if blackholeHits.Load() != hitsBefore {
		t.Fatalf("expected q2 to bypass dead public upstream during captive fallback, blackhole hits grew from %d to %d", hitsBefore, blackholeHits.Load())
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected fast captive fallback (<500ms), took %v", elapsed)
	}

	// 3. ClearSystemDown (fired on Wi-Fi switch) exits captive fallback immediately.
	h.ClearSystemDown()
	if h.inCaptiveFallback() {
		t.Fatal("expected ClearSystemDown to reset captive fallback")
	}
}

type allowAllMatcher struct{}

func (allowAllMatcher) Check(string, string) bool { return false }

type captureRW struct {
	msg *mdns.Msg
}

func (c *captureRW) LocalAddr() net.Addr       { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5300} }
func (c *captureRW) RemoteAddr() net.Addr      { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 54321} }
func (c *captureRW) WriteMsg(m *mdns.Msg) error { c.msg = m.Copy(); return nil }
func (c *captureRW) Write(b []byte) (int, error) { return len(b), nil }
func (c *captureRW) Close() error              { return nil }
func (c *captureRW) TsigStatus() error         { return nil }
func (c *captureRW) TsigTimersOnly(bool)       {}
func (c *captureRW) Hijack()                   {}
