package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func TestHealthzReadyzAndAllowedHosts(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var ready atomic.Bool
	ready.Store(true)

	s := &Server{
		Store:        st,
		UI:           fstest.MapFS{"index.html": {Data: []byte("ok")}},
		Token:        "admin-secret",
		SyncToken:    "ro-sync-secret",
		AllowedHosts: []string{"*.corp.internal", "dns-edge.example.org"},
		Ready:        ready.Load,
		Name:         "primary-1",
		Mode:         "server",
		DNSPort:      53,
	}
	h := s.Handler()

	// 1. /healthz and /readyz work unauthenticated from any Host (for L4/Keepalived probes)
	for _, path := range []string{"/healthz", "/readyz"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "unlisted-lb-probe.internal:8553"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s, want 200", path, rec.Code, rec.Body)
		}
	}

	// 2. /readyz flips to 503 when Ready() is false (graceful drain)
	ready.Store(false)
	req := httptest.NewRequest("GET", "/readyz", nil)
	req.Host = "127.0.0.1:8553"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz while draining = %d, want 503", rec.Code)
	}

	// 3. AllowedHosts permits enterprise hostnames & wildcards, while rejecting unknown hosts
	for _, host := range []string{"primary.corp.internal:8553", "dns-edge.example.org:8553", "raspi.local:8553", "10.0.2.140:8553"} {
		req := httptest.NewRequest("GET", "/api/discovery", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("Host %q should be allowed, got %d %s", host, rec.Code, rec.Body)
		}
	}
	req = httptest.NewRequest("GET", "/api/discovery", nil)
	req.Host = "evil-rebind.attacker.net:8553"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unlisted Host should return 403, got %d", rec.Code)
	}

	// 4. Read-only SyncToken can access GET /api/sync/bundle, NOT admin endpoints
	req = httptest.NewRequest("GET", "/api/sync/bundle", nil)
	req.Host = "127.0.0.1:8553"
	req.Header.Set("Authorization", "Bearer ro-sync-secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" {
		t.Fatalf("GET /api/sync/bundle with SyncToken = %d etag=%q", rec.Code, rec.Header().Get("ETag"))
	}

	req = httptest.NewRequest("GET", "/api/summary", nil)
	req.Host = "127.0.0.1:8553"
	req.Header.Set("Authorization", "Bearer ro-sync-secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("SyncToken must not access /api/summary, got %d", rec.Code)
	}
}

func TestPrimaryReplicaSyncLifecycleAndDeletions(t *testing.T) {
	// Primary node setup
	pDir := t.TempDir()
	pStore, err := store.Open(pDir)
	if err != nil {
		t.Fatal(err)
	}
	pGrav, err := store.OpenGravity(pDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pGrav.Close(); _ = pStore.Close() })

	// Remove default internet blocklist URL on Primary so test makes zero outbound internet requests
	if ls, err := pStore.Lists(); err == nil {
		for _, l := range ls {
			_ = pStore.DeleteList(l.ID)
		}
	}
	pMatcher := blocklist.NewMatcher(pGrav)
	pMgr := &blocklist.Manager{Store: pStore, Gravity: pGrav, Matcher: pMatcher, Dir: pDir}
	pSrv := &Server{
		Store:     pStore,
		Matcher:   pMatcher,
		Mgr:       pMgr,
		Cache:     dns.NewCache(100),
		Hub:       NewHub(),
		UI:        fstest.MapFS{"index.html": {Data: []byte("ok")}},
		Token:     "admin-tok",
		SyncToken: "sync-tok",
		Name:      "primary",
		Mode:      "server",
		DNSPort:   53,
	}
	primaryHTTP := httptest.NewServer(pSrv.Handler())
	t.Cleanup(primaryHTTP.Close)

	// Add initial policy on Primary: global deny rule, custom upstream, local_dns setting
	ruleID, err := pStore.UpsertRule("ads.ha-test.example", "deny", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pStore.SetUpstreams([]string{"9.9.9.9:53"}); err != nil {
		t.Fatal(err)
	}
	if err := pStore.SetSetting("local_dns", `{"mdns":true,"records":[]}`); err != nil {
		t.Fatal(err)
	}

	// Replica node setup
	rDir := t.TempDir()
	rStore, err := store.Open(rDir)
	if err != nil {
		t.Fatal(err)
	}
	rGrav, err := store.OpenGravity(rDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rGrav.Close(); _ = rStore.Close() })

	rMatcher := blocklist.NewMatcher(rGrav)
	rMgr := &blocklist.Manager{Store: rStore, Gravity: rGrav, Matcher: rMatcher, Dir: rDir}
	rDNS := &dns.Handler{Matcher: rMatcher, Upstreams: []string{"1.1.1.1:53"}, Cache: dns.NewCache(100)}
	t.Cleanup(func() { _ = rDNS.Close() })

	var localDNSReloads atomic.Int32
	syncer := &ReplicaSyncer{
		PrimaryURL:       primaryHTTP.URL,
		Token:            "sync-tok",
		Interval:         time.Second,
		Store:            rStore,
		Mgr:              rMgr,
		DNS:              rDNS,
		DefaultUpstreams: []string{"1.1.1.1:53"},
		Cache:            rDNS.Cache,
		OnLocalDNSChange: func() { localDNSReloads.Add(1) },
	}

	ctx := context.Background()
	// 1. Initial sync pulls rule, upstream, local_dns
	changed, rev1, err := syncer.SyncOnce(ctx)
	if err != nil || !changed || rev1 == "" {
		t.Fatalf("initial SyncOnce: changed=%v rev=%q err=%v", changed, rev1, err)
	}
	if !rMatcher.Check("ads.ha-test.example", "10.0.0.5") {
		t.Fatal("replica matcher should block ads.ha-test.example after sync")
	}
	if ups := rDNS.GetUpstreams(); len(ups) != 1 || ups[0] != "9.9.9.9:53" {
		t.Fatalf("replica upstreams = %v, want [9.9.9.9:53]", ups)
	}
	if localDNSReloads.Load() != 1 {
		t.Fatalf("expected OnLocalDNSChange called once, got %d", localDNSReloads.Load())
	}

	// 2. Second sync with no changes gets 304 Not Modified (changed == false)
	changed, rev2, err := syncer.SyncOnce(ctx)
	if err != nil || changed || rev2 != rev1 {
		t.Fatalf("second SyncOnce (304 expected): changed=%v rev=%q want %q err=%v", changed, rev2, rev1, err)
	}

	// 3. Delete rule on Primary -> Replica mirrors the deletion!
	if err := pStore.DeleteRule(ruleID); err != nil {
		t.Fatal(err)
	}
	changed, rev3, err := syncer.SyncOnce(ctx)
	if err != nil || !changed || rev3 == rev1 {
		t.Fatalf("third SyncOnce after delete: changed=%v rev3=%q rev1=%q err=%v", changed, rev3, rev1, err)
	}
	if rMatcher.Check("ads.ha-test.example", "10.0.0.5") {
		t.Fatal("replica matcher should unblock ads.ha-test.example after Primary deletion")
	}

	// 4. Verify Replica /readyz reports sync_revision cleanly
	rSrv := &Server{Store: rStore, Syncer: syncer, UI: fstest.MapFS{"index.html": {Data: []byte("ok")}}}
	rec := httptest.NewRecorder()
	rSrv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("replica /readyz = %d %s", rec.Code, rec.Body)
	}
	var readyBody map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &readyBody)
	if readyBody["role"] != "replica" || readyBody["sync_revision"] != rev3 {
		t.Fatalf("unexpected replica /readyz payload: %v", readyBody)
	}
}
