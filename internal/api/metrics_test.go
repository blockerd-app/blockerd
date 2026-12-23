package api

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

type metricsMockWriter struct {
	remote net.Addr
}

func (w *metricsMockWriter) LocalAddr() net.Addr       { return &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 53} }
func (w *metricsMockWriter) RemoteAddr() net.Addr      { return w.remote }
func (w *metricsMockWriter) WriteMsg(*mdns.Msg) error  { return nil }
func (w *metricsMockWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *metricsMockWriter) Close() error              { return nil }
func (w *metricsMockWriter) TsigStatus() error         { return nil }
func (w *metricsMockWriter) TsigTimersOnly(bool)       {}
func (w *metricsMockWriter) Hijack()                   {}

func TestPrometheusMetricsEndpointAndAuth(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	grav, err := store.OpenGravity(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = grav.Close(); _ = st.Close() })

	matcher := blocklist.NewMatcher(grav)
	matcher.Swap(blocklist.Rules{
		Block: map[string]struct{}{"ads.metrics.test": {}},
	})
	cache := dns.NewCache(100)
	cachedResp := new(mdns.Msg)
	cachedResp.SetQuestion("ok.metrics.test.", mdns.TypeA)
	cachedResp.Response = true
	cachedResp.Answer = []mdns.RR{&mdns.A{
		Hdr: mdns.RR_Header{Name: "ok.metrics.test.", Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 120},
		A:   net.IPv4(1, 2, 3, 4),
	}}
	cache.Put("ok.metrics.test|1|1", cachedResp)

	pool := dns.NewWorkerPool(2, 64)
	dnsH := &dns.Handler{
		Matcher:    matcher,
		Cache:      cache,
		WorkerPool: pool,
	}
	t.Cleanup(func() { _ = dnsH.Close() })

	// Drive 1 blocked query + 1 cached query through ServeDNS
	w := &metricsMockWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.0.10"), Port: 50000}}
	q1 := new(mdns.Msg)
	q1.SetQuestion("ads.metrics.test.", mdns.TypeA)
	dnsH.ServeDNS(w, q1)

	q2 := new(mdns.Msg)
	q2.SetQuestion("ok.metrics.test.", mdns.TypeA)
	dnsH.ServeDNS(w, q2)

	s := &Server{
		Store:      st,
		Matcher:    matcher,
		Mgr:        &blocklist.Manager{Store: st, Gravity: grav, Matcher: matcher, Dir: dir},
		DNS:        dnsH,
		Cache:      cache,
		UI:         fstest.MapFS{"index.html": {Data: []byte("ok")}},
		Token:      "admin-secret",
		SyncToken:  "ro-sync-secret",
		LogDropped: func() uint64 { return 7 },
	}
	h := s.Handler()

	// 1. Unauthenticated /metrics rejected when Token is set and MetricsPublic is false
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Host = "prometheus-target.monitoring.svc:8553"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /metrics = %d, want 401", rec.Code)
	}

	// 2. SyncToken succeeds and returns Prometheus exposition metrics
	req = httptest.NewRequest("GET", "/metrics", nil)
	req.Host = "prometheus-target.monitoring.svc:8553"
	req.Header.Set("Authorization", "Bearer ro-sync-secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics with SyncToken = %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`blocker_dns_queries_total{result="blocked"} 1`,
		`blocker_dns_queries_total{result="cached"} 1`,
		`blocker_dns_queries_total{result="allowed"} 1`,
		`blocker_dns_query_duration_seconds_count 2`,
		`blocker_dns_cache_entries 1`,
		`blocker_query_log_dropped_total 7`,
		`blocker_gravity_bloom_checks_total`,
		`blocker_go_goroutines`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("expected /metrics output to contain %q\nfull output:\n%s", want, body)
		}
	}

	// 3. MetricsPublic=true permits unauthenticated scraping
	s.MetricsPublic = true
	hPublic := s.Handler()
	req = httptest.NewRequest("GET", "/metrics", nil)
	req.Host = "prometheus-target.monitoring.svc:8553"
	rec = httptest.NewRecorder()
	hPublic.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics with MetricsPublic=true = %d, want 200", rec.Code)
	}
}
