package dns

import (
	"net"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/model"
)

type mockWriter struct {
	msg    *mdns.Msg
	remote net.Addr
}

func (m *mockWriter) LocalAddr() net.Addr         { return &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 53} }
func (m *mockWriter) RemoteAddr() net.Addr        { return m.remote }
func (m *mockWriter) WriteMsg(msg *mdns.Msg) error { m.msg = msg; return nil }
func (m *mockWriter) Write(b []byte) (int, error) { return len(b), nil }
func (m *mockWriter) Close() error                { return nil }
func (m *mockWriter) TsigStatus() error           { return nil }
func (m *mockWriter) TsigTimersOnly(bool)         {}
func (m *mockWriter) Hijack()                     {}

type mockMatcher struct {
	blocked map[string]bool
}

func (m *mockMatcher) Check(domain, client string) bool {
	return m.blocked[domain]
}

func TestHandlerServeDNSBlocked(t *testing.T) {
	pool := NewWorkerPool(2, 50)
	defer pool.Close()

	matcher := &mockMatcher{blocked: map[string]bool{"ads.example.com": true}}
	cache := NewCache(100)

	queryLogged := make(chan model.Query, 1)
	h := &Handler{
		Matcher:    matcher,
		Cache:      cache,
		WorkerPool: pool,
		OnQuery: func(q model.Query) {
			queryLogged <- q
		},
	}

	req := new(mdns.Msg)
	req.SetQuestion("ads.example.com.", mdns.TypeA)
	w := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("192.168.1.50"), Port: 12345}}

	h.ServeDNS(w, req)

	// Response must be sent immediately
	if w.msg == nil {
		t.Fatal("expected DNS response to be sent")
	}
	if len(w.msg.Answer) == 0 {
		t.Fatal("expected sinkhole answer for blocked domain")
	}
	a, ok := w.msg.Answer[0].(*mdns.A)
	if !ok || !a.A.Equal(net.IPv4zero) {
		t.Fatalf("expected 0.0.0.0 sinkhole IP, got %v", w.msg.Answer[0])
	}

	// Logging must be processed asynchronously via the worker pool
	select {
	case q := <-queryLogged:
		if q.Domain != "ads.example.com" || !q.Blocked {
			t.Fatalf("unexpected query logged: %+v", q)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for async query logging")
	}
}

func TestHandlerServeDNSCacheHit(t *testing.T) {
	pool := NewWorkerPool(2, 50)
	defer pool.Close()

	cache := NewCache(100)
	cache.Put("cached.example.com|1|1", positive(300))

	queryLogged := make(chan model.Query, 1)
	h := &Handler{
		Matcher:    &mockMatcher{blocked: map[string]bool{}},
		Cache:      cache,
		WorkerPool: pool,
		OnQuery: func(q model.Query) {
			queryLogged <- q
		},
	}

	req := new(mdns.Msg)
	req.SetQuestion("cached.example.com.", mdns.TypeA)
	req.Id = 0xbeef
	w := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("192.168.1.50"), Port: 12345}}

	h.ServeDNS(w, req)

	// Response must be sent immediately from cache
	if w.msg == nil {
		t.Fatal("expected response to be sent")
	}
	if w.msg.Id != 0xbeef {
		t.Fatalf("expected response ID 0xbeef, got 0x%x", w.msg.Id)
	}
	if len(w.msg.Answer) == 0 {
		t.Fatal("expected answer from cache")
	}

	// Log job processed by worker
	select {
	case q := <-queryLogged:
		if q.Domain != "cached.example.com" || !q.Cached {
			t.Fatalf("unexpected query logged: %+v", q)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for async query logging")
	}
}

func TestHandlerServeDNSUpstreamAsyncWrites(t *testing.T) {
	// Spin up a mock upstream DNS server on an ephemeral port
	upstreamStarted := make(chan struct{})
	upstreamSrv := &mdns.Server{
		Addr: "127.0.0.1:0",
		Net:  "udp",
		NotifyStartedFunc: func() { close(upstreamStarted) },
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			m := new(mdns.Msg)
			m.SetReply(r)
			m.Answer = []mdns.RR{&mdns.A{
				Hdr: mdns.RR_Header{Name: r.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60},
				A:   net.ParseIP("93.184.216.34"),
			}}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = upstreamSrv.ListenAndServe() }()
	<-upstreamStarted
	defer upstreamSrv.Shutdown()

	pool := NewWorkerPool(2, 50)
	defer pool.Close()

	cache := NewCache(100)
	queryLogged := make(chan model.Query, 1)

	h := &Handler{
		Matcher:    &mockMatcher{blocked: map[string]bool{}},
		Upstreams:  []string{upstreamSrv.PacketConn.LocalAddr().String()},
		Cache:      cache,
		WorkerPool: pool,
		OnQuery: func(q model.Query) {
			queryLogged <- q
		},
	}

	req := new(mdns.Msg)
	req.SetQuestion("upstream.example.com.", mdns.TypeA)
	req.Id = 0x1234
	w := &mockWriter{remote: &net.UDPAddr{IP: net.ParseIP("192.168.1.50"), Port: 12345}}

	h.ServeDNS(w, req)

	// 1. Response must have been returned immediately to the client
	if w.msg == nil {
		t.Fatal("expected DNS response to be sent to client")
	}
	if w.msg.Id != 0x1234 {
		t.Fatalf("expected response ID 0x1234, got 0x%x", w.msg.Id)
	}
	if len(w.msg.Answer) == 0 {
		t.Fatal("expected answer from upstream")
	}

	// 2. Cache write must be performed asynchronously by worker
	key := "upstream.example.com|1|1"
	deadline := time.Now().Add(time.Second)
	var cached *mdns.Msg
	for time.Now().Before(deadline) {
		cached, _ = cache.Get(key)
		if cached != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if cached == nil {
		t.Fatal("expected upstream response to be cached asynchronously by worker")
	}

	// 3. Log write must be processed asynchronously by worker
	wantUp := upstreamSrv.PacketConn.LocalAddr().String()
	select {
	case q := <-queryLogged:
		if q.Domain != "upstream.example.com" || q.Blocked || q.Cached || q.Upstream != wantUp {
			t.Fatalf("unexpected query logged: %+v (want upstream %q)", q, wantUp)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for async query logging")
	}
}
