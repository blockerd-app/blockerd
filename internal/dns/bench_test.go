package dns_test

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/model"
	"github.com/blockerd-app/blockerd/internal/store"
)

// memGravity simulates a 100k-domain gravity blocklist table in memory.
type memGravity struct {
	domains map[string]struct{}
}

func newMemGravity(n int) *memGravity {
	m := make(map[string]struct{}, n)
	for i := 0; i < n; i++ {
		m[fmt.Sprintf("ad%d.tracker-net.example", i)] = struct{}{}
	}
	return &memGravity{domains: m}
}

func (g *memGravity) Has(names []string) bool {
	for _, n := range names {
		if _, ok := g.domains[n]; ok {
			return true
		}
	}
	return false
}

func (g *memGravity) HasIn(names []string, _ []int64) bool {
	return g.Has(names)
}

type benchWriter struct {
	remote net.Addr
}

func (w *benchWriter) LocalAddr() net.Addr       { return &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 53} }
func (w *benchWriter) RemoteAddr() net.Addr      { return w.remote }
func (w *benchWriter) WriteMsg(*mdns.Msg) error  { return nil }
func (w *benchWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *benchWriter) Close() error              { return nil }
func (w *benchWriter) TsigStatus() error         { return nil }
func (w *benchWriter) TsigTimersOnly(bool)       {}
func (w *benchWriter) Hijack()                   {}

func startFastMockUpstream(b *testing.B) string {
	b.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	ready := make(chan struct{})
	srv := &mdns.Server{
		PacketConn:        pc,
		NotifyStartedFunc: func() { close(ready) },
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			m := new(mdns.Msg)
			m.SetReply(r)
			if len(r.Question) > 0 && r.Question[0].Qtype == mdns.TypeA {
				m.Answer = []mdns.RR{&mdns.A{
					Hdr: mdns.RR_Header{Name: r.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 300},
					A:   net.IPv4(93, 184, 216, 34),
				}}
			}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = srv.ActivateAndServe() }()
	<-ready
	b.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func buildBenchMatcher(nGravity int) *blocklist.Matcher {
	g := newMemGravity(nGravity)
	m := blocklist.NewMatcher(g)
	m.Swap(blocklist.Rules{
		Block: map[string]struct{}{
			"ads.doubleclick.net":   {},
			"telemetry.example.com": {},
		},
		Allow: map[string]struct{}{
			"safe.example.com": {},
		},
		BlockRe: []*regexp.Regexp{
			regexp.MustCompile(`^ad[0-9]+\.banner\.`),
		},
		GravitySize: nGravity,
	})
	return m
}

func prewarmCache(c *dns.Cache, domains []string) {
	for _, d := range domains {
		name := strings.TrimSuffix(strings.ToLower(d), ".")
		fqdn := mdns.Fqdn(name)
		m := new(mdns.Msg)
		m.SetQuestion(fqdn, mdns.TypeA)
		m.Response = true
		m.Answer = []mdns.RR{&mdns.A{
			Hdr: mdns.RR_Header{Name: fqdn, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 600},
			A:   net.IPv4(93, 184, 216, 34),
		}}
		c.Put(name+"|1|1", m)
	}
}

// BenchmarkServeDNS_Blocked measures raw in-process blocklist sinkhole throughput (100k gravity domains).
func BenchmarkServeDNS_Blocked(b *testing.B) {
	pool := dns.NewWorkerPool(4, 8192)
	defer pool.Close()

	h := &dns.Handler{
		Matcher:    buildBenchMatcher(100_000),
		Cache:      dns.NewCache(50_000),
		WorkerPool: pool,
	}
	w := &benchWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.0.5"), Port: 54321}}
	reqs := make([]*mdns.Msg, 64)
	for i := range reqs {
		r := new(mdns.Msg)
		r.SetQuestion(fmt.Sprintf("ad%d.tracker-net.example.", i), mdns.TypeA)
		reqs[i] = r
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			h.ServeDNS(w, reqs[i&63])
			i++
		}
	})
	sec := b.Elapsed().Seconds()
	if sec > 0 {
		b.ReportMetric(float64(b.N)/sec, "qps")
	}
}

// BenchmarkServeDNS_Cached measures raw in-process DNS cache hit throughput.
func BenchmarkServeDNS_Cached(b *testing.B) {
	pool := dns.NewWorkerPool(4, 8192)
	defer pool.Close()

	cache := dns.NewCache(50_000)
	domains := make([]string, 256)
	reqs := make([]*mdns.Msg, 256)
	for i := range domains {
		domains[i] = fmt.Sprintf("app%d.example.org", i)
		r := new(mdns.Msg)
		r.SetQuestion(mdns.Fqdn(domains[i]), mdns.TypeA)
		reqs[i] = r
	}
	prewarmCache(cache, domains)

	h := &dns.Handler{
		Matcher:    buildBenchMatcher(100_000),
		Cache:      cache,
		WorkerPool: pool,
	}
	w := &benchWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.0.6"), Port: 54321}}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			h.ServeDNS(w, reqs[i&255])
			i++
		}
	})
	sec := b.Elapsed().Seconds()
	if sec > 0 {
		b.ReportMetric(float64(b.N)/sec, "qps")
	}
}

// BenchmarkServeDNS_FullPipeline simulates realistic blockerd traffic (70% cached, 25% blocked,
// 5% upstream miss) with SQLite query logging + WorkerPool active.
func BenchmarkServeDNS_FullPipeline(b *testing.B) {
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	qch := make(chan model.Query, 32768)
	loggerDone := make(chan struct{})
	go func() {
		defer close(loggerDone)
		st.RunLogger(ctx, qch)
	}()

	pool := dns.NewWorkerPool(4, 8192)
	b.Cleanup(func() {
		pool.Close()
		cancel()
		<-loggerDone
		_ = st.Close()
	})

	upAddr := startFastMockUpstream(b)
	cache := dns.NewCache(50_000)

	cachedDomains := make([]string, 100)
	for i := range cachedDomains {
		cachedDomains[i] = fmt.Sprintf("cdn%d.example.org", i)
	}
	prewarmCache(cache, cachedDomains)

	var droppedLogs atomic.Uint64
	h := &dns.Handler{
		Matcher:    buildBenchMatcher(100_000),
		Upstreams:  []string{upAddr},
		Cache:      cache,
		WorkerPool: pool,
		OnQuery: func(q model.Query) {
			select {
			case qch <- q:
			default:
				droppedLogs.Add(1)
			}
		},
	}

	// Build a 100-slot traffic ring: 70 cached, 25 blocked, 5 uncached misses
	ring := make([]*mdns.Msg, 100)
	for i := 0; i < 70; i++ {
		r := new(mdns.Msg)
		r.SetQuestion(mdns.Fqdn(cachedDomains[i]), mdns.TypeA)
		ring[i] = r
	}
	for i := 70; i < 95; i++ {
		r := new(mdns.Msg)
		r.SetQuestion(fmt.Sprintf("ad%d.tracker-net.example.", i), mdns.TypeA)
		ring[i] = r
	}
	var missSeq atomic.Uint64
	w := &benchWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.0.10"), Port: 55000}}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			slot := i % 100
			i++
			if slot < 95 {
				h.ServeDNS(w, ring[slot])
			} else {
				n := missSeq.Add(1)
				r := new(mdns.Msg)
				r.SetQuestion(fmt.Sprintf("fresh-%d.example.net.", n), mdns.TypeA)
				h.ServeDNS(w, r)
			}
		}
	})
	sec := b.Elapsed().Seconds()
	if sec > 0 {
		b.ReportMetric(float64(b.N)/sec, "qps")
	}
	b.ReportMetric(float64(pool.Dropped()), "pool_drop")
	b.ReportMetric(float64(droppedLogs.Load()), "log_drop")
}

// BenchmarkUDPServer_E2E measures real UDP socket round-trip QPS & p50/p99 latency
// against a running dns.Server (80% cached/blocked, 20% upstream mock).
func BenchmarkUDPServer_E2E(b *testing.B) {
	pool := dns.NewWorkerPool(4, 8192)
	defer pool.Close()

	upAddr := startFastMockUpstream(b)
	cache := dns.NewCache(50_000)
	cachedDomains := make([]string, 64)
	for i := range cachedDomains {
		cachedDomains[i] = fmt.Sprintf("svc%d.example.org", i)
	}
	prewarmCache(cache, cachedDomains)

	h := &dns.Handler{
		Matcher:    buildBenchMatcher(100_000),
		Upstreams:  []string{upAddr},
		Cache:      cache,
		WorkerPool: pool,
	}

	// Pick a free ephemeral UDP+TCP port on loopback.
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	_ = pc.Close()

	srv, err := dns.Start(addr, h)
	if err != nil {
		b.Fatalf("dns.Start(%s): %v", addr, err)
	}
	defer srv.Shutdown()

	var (
		latMu sync.Mutex
		lats  = make([]time.Duration, 0, 8192)
		errs  atomic.Uint64
	)

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		conn, err := net.DialTimeout("udp", addr, 2*time.Second)
		if err != nil {
			for pb.Next() {
				errs.Add(1)
			}
			return
		}
		defer conn.Close()
		client := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}
		dc := &mdns.Conn{Conn: conn}

		localLats := make([]time.Duration, 0, 256)
		i := 0
		for pb.Next() {
			r := new(mdns.Msg)
			switch i % 5 {
			case 0:
				r.SetQuestion(fmt.Sprintf("ad%d.tracker-net.example.", i&63), mdns.TypeA)
			default:
				r.SetQuestion(mdns.Fqdn(cachedDomains[i&63]), mdns.TypeA)
			}
			i++
			t0 := time.Now()
			if _, _, err := client.ExchangeWithConn(r, dc); err != nil {
				errs.Add(1)
			} else if len(localLats) < 2048 {
				localLats = append(localLats, time.Since(t0))
			}
		}
		latMu.Lock()
		lats = append(lats, localLats...)
		latMu.Unlock()
	})
	b.StopTimer()

	sec := b.Elapsed().Seconds()
	if sec > 0 {
		b.ReportMetric(float64(b.N)/sec, "qps")
	}
	if len(lats) > 0 {
		sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
		p50 := lats[len(lats)*50/100]
		p99 := lats[len(lats)*99/100]
		b.ReportMetric(float64(p50.Microseconds()), "p50_us")
		b.ReportMetric(float64(p99.Microseconds()), "p99_us")
	}
	if e := errs.Load(); e > 0 {
		b.ReportMetric(float64(e), "errors")
	}
}
