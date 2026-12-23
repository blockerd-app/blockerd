package dns

import (
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

func TestCacheShardsConcurrent(t *testing.T) {
	c := NewCache(4096)
	c.StaleFor = time.Minute

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				dom := fmt.Sprintf("host%d-%d.example.com", id, i%32)
				k := dom + "|1|1"
				c.Put(k, positive(60))
				if m, st := c.Get(k); m != nil && st == Miss {
					t.Errorf("got non-nil msg with Miss state")
				}
				if i%50 == 0 {
					c.Delete(dom, 1, false)
				}
			}
		}(g)
	}
	wg.Wait()
	c.Flush()
	if got := c.Len(); got != 0 {
		t.Fatalf("expected empty cache after Flush, got %d", got)
	}
}

func TestSingleflightCoalescesColdMiss(t *testing.T) {
	var upstreamHits atomic.Int32
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	upSrv := &mdns.Server{
		PacketConn:        pc,
		NotifyStartedFunc: func() { close(ready) },
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			upstreamHits.Add(1)
			time.Sleep(40 * time.Millisecond)
			m := new(mdns.Msg)
			m.SetReply(r)
			m.Answer = []mdns.RR{&mdns.A{
				Hdr: mdns.RR_Header{Name: r.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 120},
				A:   net.IPv4(203, 0, 113, 42),
			}}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = upSrv.ActivateAndServe() }()
	<-ready
	t.Cleanup(func() { _ = upSrv.Shutdown() })

	pool := NewWorkerPool(2, 128)
	h := &Handler{
		Matcher:    &mockMatcher{},
		Upstreams:  []string{pc.LocalAddr().String()},
		Cache:      NewCache(100),
		WorkerPool: pool,
	}
	t.Cleanup(func() { _ = h.Close() })

	const waiters = 32
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(waiters)
	for i := 0; i < waiters; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			req := new(mdns.Msg)
			req.SetQuestion("thundering.example.org.", mdns.TypeA)
			req.Id = uint16(1000 + idx)
			w := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.0.1"), Port: 40000 + idx}}
			h.ServeDNS(w, req)
			if w.msg == nil {
				t.Errorf("caller %d got nil response", idx)
				return
			}
			if w.msg.Id != req.Id {
				t.Errorf("caller %d got mismatched ID %d, want %d", idx, w.msg.Id, req.Id)
			}
			if len(w.msg.Answer) == 0 || w.msg.Answer[0].(*mdns.A).A.String() != "203.0.113.42" {
				t.Errorf("caller %d got unexpected answer: %v", idx, w.msg.Answer)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("expected 1 coalesced upstream query for %d concurrent cold misses, got %d", waiters, hits)
	}
}

func TestUpstreamUDPPoolReuse(t *testing.T) {
	var (
		mu    sync.Mutex
		ports = map[string]int{}
	)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	upSrv := &mdns.Server{
		PacketConn:        pc,
		NotifyStartedFunc: func() { close(ready) },
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			mu.Lock()
			ports[w.RemoteAddr().String()]++
			mu.Unlock()
			m := new(mdns.Msg)
			m.SetReply(r)
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = upSrv.ActivateAndServe() }()
	<-ready
	t.Cleanup(func() { _ = upSrv.Shutdown() })

	var p udpPool
	t.Cleanup(p.Close)

	addr := pc.LocalAddr().String()
	for i := 0; i < 5; i++ {
		q := new(mdns.Msg)
		q.SetQuestion("reuse.example.com.", mdns.TypeA)
		resp, err := p.exchange(q, addr, time.Second)
		if err != nil || resp == nil {
			t.Fatalf("exchange %d failed: %v", i, err)
		}
	}

	mu.Lock()
	uniqueClients := len(ports)
	mu.Unlock()
	if uniqueClients != 1 {
		t.Fatalf("expected pooled UDP socket reuse (1 source addr), saw %d: %v", uniqueClients, ports)
	}
}

func TestReusePortMultiListener(t *testing.T) {
	// Reserve an ephemeral port, release it, and bind multiple SO_REUSEPORT listeners on it.
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	_ = pc.Close()

	h := mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
		m := new(mdns.Msg)
		m.SetReply(r)
		m.Answer = []mdns.RR{&mdns.A{
			Hdr: mdns.RR_Header{Name: r.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60},
			A:   net.IPv4(127, 0, 0, 1),
		}}
		_ = w.WriteMsg(m)
	})

	srv, err := StartWithOptions(addr, h, ServerOptions{UDPListeners: 4})
	if err != nil {
		t.Fatalf("StartWithOptions: %v", err)
	}
	t.Cleanup(srv.Shutdown)

	wantListeners := 1
	if reusePortSupported {
		wantListeners = 4
	}
	if got := srv.Listeners(); got != wantListeners {
		t.Fatalf("Listeners() = %d, want %d", got, wantListeners)
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			c := &mdns.Client{Net: "udp", Timeout: time.Second}
			q := new(mdns.Msg)
			q.SetQuestion(fmt.Sprintf("w%d.reuse.test.", id), mdns.TypeA)
			resp, _, err := c.Exchange(q, addr)
			if err != nil || resp == nil || len(resp.Answer) == 0 {
				t.Errorf("worker %d exchange failed: err=%v resp=%v", id, err, resp)
			}
		}(i)
	}
	wg.Wait()
}

func TestRateLimiterTokenBucketAndHandler(t *testing.T) {
	rl := NewRateLimiter(10, 3)
	now := time.Now()
	rl.now = func() time.Time { return now }

	// First 3 burst queries for client A succeed; 4th is throttled
	for i := 0; i < 3; i++ {
		if !rl.Allow("10.0.0.1") {
			t.Fatalf("burst query %d should be allowed", i)
		}
	}
	if rl.Allow("10.0.0.1") {
		t.Fatal("4th query exceeding burst should be throttled")
	}
	// Independent client B still has full burst
	if !rl.Allow("10.0.0.2") {
		t.Fatal("other client IP should not be affected by client A's bucket")
	}
	// Advance clock by 200ms -> 2 tokens refilled at 10 QPS
	now = now.Add(200 * time.Millisecond)
	if !rl.Allow("10.0.0.1") || !rl.Allow("10.0.0.1") {
		t.Fatal("expected 2 refilled tokens after 200ms")
	}
	if rl.Allow("10.0.0.1") {
		t.Fatal("expected 3rd query after 200ms refill to be throttled")
	}
	if rl.Dropped() != 2 {
		t.Fatalf("Dropped() = %d, want 2", rl.Dropped())
	}

	// Verify ServeDNS replies REFUSED when throttled
	h := &Handler{
		Matcher:     &mockMatcher{},
		Cache:       NewCache(16),
		RateLimiter: rl,
		WorkerPool:  NewWorkerPool(1, 16),
	}
	t.Cleanup(func() { _ = h.Close() })

	req := new(mdns.Msg)
	req.SetQuestion("example.com.", mdns.TypeA)
	w := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.0.1"), Port: 12345}}
	h.ServeDNS(w, req)
	if w.msg == nil || w.msg.Rcode != mdns.RcodeRefused {
		t.Fatalf("expected REFUSED on rate-limited client, got %v", w.msg)
	}
}

func TestMaxUpstreamInflightSaturation(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	upSrv := &mdns.Server{
		PacketConn:        pc,
		NotifyStartedFunc: func() { close(ready) },
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			time.Sleep(400 * time.Millisecond)
			m := new(mdns.Msg)
			m.SetReply(r)
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = upSrv.ActivateAndServe() }()
	<-ready
	t.Cleanup(func() { _ = upSrv.Shutdown() })

	h := &Handler{
		Matcher:             &mockMatcher{},
		Upstreams:           []string{pc.LocalAddr().String()},
		Cache:               NewCache(16),
		MaxUpstreamInflight: 1,
		WorkerPool:          NewWorkerPool(1, 16),
	}
	t.Cleanup(func() { _ = h.Close() })

	var wg sync.WaitGroup
	wg.Add(2)
	var servfails atomic.Int32
	for i := 0; i < 2; i++ {
		go func(idx int) {
			defer wg.Done()
			req := new(mdns.Msg)
			req.SetQuestion(fmt.Sprintf("slow-%d.example.org.", idx), mdns.TypeA)
			w := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.0.5"), Port: 50000 + idx}}
			h.ServeDNS(w, req)
			if w.msg != nil && w.msg.Rcode == mdns.RcodeServerFailure {
				servfails.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if h.UpstreamRejected() != 1 || servfails.Load() != 1 {
		t.Fatalf("expected 1 upstream rejection & 1 SERVFAIL, got rejected=%d servfails=%d",
			h.UpstreamRejected(), servfails.Load())
	}
}
