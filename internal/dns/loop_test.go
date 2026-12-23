package dns

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/model"
)

func startRealHandlerUDP(t *testing.T, h *Handler) (string, func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	srv := &mdns.Server{
		PacketConn: pc,
		Handler:    h,
	}
	ready := make(chan struct{})
	srv.NotifyStartedFunc = func() { close(ready) }
	go srv.ActivateAndServe()
	<-ready
	var once atomic.Bool
	shutdown := func() {
		if once.CompareAndSwap(false, true) {
			_ = srv.Shutdown()
		}
	}
	t.Cleanup(shutdown)
	return pc.LocalAddr().String(), shutdown
}

func TestCaptivePortalSelfLoopPrevented(t *testing.T) {
	var upstreamHits atomic.Int32
	publicAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		upstreamHits.Add(1)
		return makeAReply(r, "17.253.144.10")
	})

	var loggedCount atomic.Int32
	var selfAddrVal atomic.Value
	h := &Handler{
		Matcher: allowAllMatcher{},
		Upstreams: []string{publicAddr},
		SystemDNS: func() []string {
			if s, _ := selfAddrVal.Load().(string); s != "" {
				return []string{s}
			}
			return nil
		},
		Cache: NewCache(100),
		OnQuery: func(q model.Query) {
			loggedCount.Add(1)
		},
	}
	defer h.Close()

	selfAddr, shutdown := startRealHandlerUDP(t, h)
	selfAddrVal.Store(selfAddr)

	c := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}
	q := new(mdns.Msg)
	q.SetQuestion("captive.apple.com.", mdns.TypeA)

	// Query 1: SystemDNS loops to self -> detected on first bounce, falls back immediately to publicAddr!
	resp, _, err := c.Exchange(q.Copy(), selfAddr)
	if err != nil {
		t.Fatalf("query 1 failed: %v", err)
	}
	if resp == nil || len(resp.Answer) != 1 || resp.Answer[0].(*mdns.A).A.String() != "17.253.144.10" {
		t.Fatalf("query 1 got %v, want fallback 17.253.144.10", resp)
	}
	if !h.loopSkipped(selfAddr) {
		t.Fatalf("expected selfAddr %s to be marked in loopDown", selfAddr)
	}

	// Query 2: selfAddr is skipped immediately without even bouncing once.
	resp2, _, err := c.Exchange(q.Copy(), selfAddr)
	if err != nil {
		t.Fatalf("query 2 failed: %v", err)
	}
	if resp2 == nil || len(resp2.Answer) != 1 || resp2.Answer[0].(*mdns.A).A.String() != "17.253.144.10" {
		t.Fatalf("query 2 got %v, want fallback 17.253.144.10", resp2)
	}

	shutdown()
	time.Sleep(20 * time.Millisecond) // let deferred ServeDNS LogWriteJob enqueue before draining
	h.Close()
	if got := loggedCount.Load(); got != 2 {
		t.Fatalf("expected exactly 2 logged queries (zero loop spam), got %d", got)
	}
	if upstreamHits.Load() != 2 {
		t.Fatalf("expected 2 public upstream hits, got %d", upstreamHits.Load())
	}
}

func TestTwoHopRouterLoopBrokenOnFirstBounce(t *testing.T) {
	var publicHits atomic.Int32
	publicAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		publicHits.Add(1)
		m := new(mdns.Msg)
		m.SetRcode(r, mdns.RcodeNameError) // NXDOMAIN triggers SystemDNS fallback
		return m
	})

	var selfAddrVal atomic.Value
	var routerHits atomic.Int32
	// Simulate a home router whose upstream DNS points back to BlockerD (selfAddr).
	routerAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		routerHits.Add(1)
		target, _ := selfAddrVal.Load().(string)
		if target == "" {
			return nil
		}
		c := &mdns.Client{Net: "udp", Timeout: time.Second}
		resp, _, err := c.Exchange(r.Copy(), target)
		if err != nil {
			return nil
		}
		return resp
	})

	var loggedCount atomic.Int32
	h := &Handler{
		Matcher:   allowAllMatcher{},
		Upstreams: []string{publicAddr},
		SystemDNS: func() []string { return []string{routerAddr} },
		Cache:     NewCache(100),
		OnQuery: func(q model.Query) {
			loggedCount.Add(1)
		},
	}
	defer h.Close()

	selfAddr, shutdown := startRealHandlerUDP(t, h)
	selfAddrVal.Store(selfAddr)

	c := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}
	q := new(mdns.Msg)
	q.SetQuestion("nonexistent-lan-host.localdomain.", mdns.TypeA)

	start := time.Now()
	resp, _, err := c.Exchange(q.Copy(), selfAddr)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("exchange failed: %v", err)
	}
	if resp == nil || resp.Rcode != mdns.RcodeNameError {
		t.Fatalf("got %v, want NXDOMAIN from public upstream", resp)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("expected fast loop break (<300ms), took %v", elapsed)
	}
	if got := routerHits.Load(); got != 1 {
		t.Fatalf("expected router to be hit exactly once before loop suppression, got %d", got)
	}
	if !h.loopSkipped(routerAddr) {
		t.Fatalf("expected routerAddr %s to be marked in loopDown", routerAddr)
	}

	// Second distinct NXDOMAIN query must skip the looping router completely.
	q2 := new(mdns.Msg)
	q2.SetQuestion("another-nonexistent.localdomain.", mdns.TypeA)
	resp2, _, err := c.Exchange(q2, selfAddr)
	if err != nil || resp2 == nil || resp2.Rcode != mdns.RcodeNameError {
		t.Fatalf("query 2 got (%v, %v), want NXDOMAIN", resp2, err)
	}
	if got := routerHits.Load(); got != 1 {
		t.Fatalf("expected looping router to remain skipped (hits=1), got %d", got)
	}

	shutdown()
	time.Sleep(20 * time.Millisecond) // let deferred ServeDNS LogWriteJob enqueue before draining
	h.Close()
	if got := loggedCount.Load(); got != 2 {
		t.Fatalf("expected exactly 2 logged queries (zero bounced loop entries), got %d", got)
	}
}

func TestDisableCaptivePortalServerModeCachesNormally(t *testing.T) {
	var publicHits atomic.Int32
	var sysHits atomic.Int32
	publicAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		publicHits.Add(1)
		return makeAReply(r, "17.253.144.10")
	})
	sysAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		sysHits.Add(1)
		return makeAReply(r, "192.168.50.1")
	})

	h := &Handler{
		Matcher:              allowAllMatcher{},
		Upstreams:            []string{publicAddr},
		SystemDNS:            func() []string { return []string{sysAddr} },
		DisableCaptivePortal: true,
		Cache:                NewCache(100),
	}
	defer h.Close()

	q := new(mdns.Msg)
	q.SetQuestion("captive.apple.com.", mdns.TypeA)

	rw1 := &captureRW{}
	h.ServeDNS(rw1, q.Copy())
	if rw1.msg == nil || len(rw1.msg.Answer) != 1 || rw1.msg.Answer[0].(*mdns.A).A.String() != "17.253.144.10" {
		t.Fatalf("query 1 got %v, want 17.253.144.10 from public upstream", rw1.msg)
	}
	if sysHits.Load() != 0 {
		t.Fatalf("expected 0 SystemDNS hits when DisableCaptivePortal=true, got %d", sysHits.Load())
	}

	// Wait briefly for async cache write worker, then verify cache hit.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if c, _ := h.Cache.Get("captive.apple.com|1|1"); c != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	rw2 := &captureRW{}
	h.ServeDNS(rw2, q.Copy())
	if publicHits.Load() != 1 {
		t.Fatalf("expected query 2 to hit cache (publicHits=1), got %d", publicHits.Load())
	}
}

func TestIsSelfUpstreamBlocksBeforeDial(t *testing.T) {
	var hits atomic.Int32
	upAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		hits.Add(1)
		return makeAReply(r, "1.2.3.4")
	})

	h := &Handler{
		Matcher:        allowAllMatcher{},
		Upstreams:      []string{upAddr},
		IsSelfUpstream: func(addr string) bool { return addr == upAddr },
		Cache:          NewCache(100),
	}
	defer h.Close()

	q := new(mdns.Msg)
	q.SetQuestion("example.com.", mdns.TypeA)
	rw := &captureRW{}
	h.ServeDNS(rw, q)
	if rw.msg == nil || rw.msg.Rcode != mdns.RcodeServerFailure {
		t.Fatalf("expected SERVFAIL when sole upstream is self, got %v", rw.msg)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 network hits to self upstream, got %d", hits.Load())
	}
}
