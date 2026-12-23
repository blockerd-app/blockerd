package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"testing/fstest"
	"time"

	mdns "github.com/miekg/dns"
	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func testUpstreamsServer(t *testing.T, sys []string) (http.Handler, *store.Store, *dns.Handler, *dns.Cache) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, err := store.OpenGravity(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond); g.Close(); st.Close() })
	for _, l := range mustAllLists(t, st) {
		_ = st.DeleteList(l.ID)
	}

	m := blocklist.NewMatcher(g)
	cache := dns.NewCache(100)
	defaults := []string{"1.1.1.1:53", "9.9.9.9:53"}
	h := &dns.Handler{
		Matcher:   m,
		Upstreams: append([]string(nil), defaults...),
		SystemDNS: func() []string { return sys },
		Cache:     cache,
	}
	s := &Server{
		Store:            st,
		Matcher:          m,
		Mgr:              &blocklist.Manager{Store: st, Gravity: g, Matcher: m, Dir: dir},
		DNS:              h,
		DefaultUpstreams: defaults,
		Cache:            cache,
		Hub:              NewHub(),
		UI:               fstest.MapFS{"index.html": {Data: []byte("x")}},
		Token:            adminTok,
		Name:             "t",
		Mode:             "standalone",
		DNSPort:          53,
		EnrollMode:       "auto",
	}
	return s.Handler(), st, h, cache
}

func mustAllLists(t *testing.T, st *store.Store) []store.List {
	t.Helper()
	ls, err := st.Lists()
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

func TestUpstreamsAPIEditReorderAndReset(t *testing.T) {
	h, st, dnsH, cache := testUpstreamsServer(t, []string{"192.168.1.1:53"})

	// GET returns initial upstreams, read-only system resolvers, and defaults
	rec := call(h, "127.0.0.1", "GET", "/api/upstreams", adminTok, "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/upstreams = %d %s", rec.Code, rec.Body)
	}
	var got UpstreamsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Upstreams, []string{"1.1.1.1:53", "9.9.9.9:53"}) {
		t.Fatalf("initial upstreams = %v", got.Upstreams)
	}
	if !reflect.DeepEqual(got.System, []string{"192.168.1.1:53"}) {
		t.Fatalf("system = %v", got.System)
	}

	// Put a cache entry to confirm PUT /api/upstreams flushes DNS cache
	msg := new(mdns.Msg)
	msg.SetQuestion("example.com.", mdns.TypeA)
	cache.Put("example.com|1|1", msg)

	// Reorder and add custom DoH + bare IP (normalized to :53)
	body := `{"upstreams":["https://dns.quad9.net/dns-query","8.8.8.8","1.1.1.1:53"]}`
	rec = call(h, "127.0.0.1", "PUT", "/api/upstreams", adminTok, body)
	if rec.Code != 200 {
		t.Fatalf("PUT /api/upstreams = %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	want := []string{"https://dns.quad9.net/dns-query", "8.8.8.8:53", "1.1.1.1:53"}
	if !reflect.DeepEqual(got.Upstreams, want) {
		t.Fatalf("updated upstreams = %v, want %v", got.Upstreams, want)
	}
	// System DNS remains read-only and untouched
	if !reflect.DeepEqual(got.System, []string{"192.168.1.1:53"}) {
		t.Fatalf("system changed unexpectedly: %v", got.System)
	}
	// Live DNS handler and persistent store both updated in exact order
	if !reflect.DeepEqual(dnsH.GetUpstreams(), want) {
		t.Fatalf("live handler upstreams = %v, want %v", dnsH.GetUpstreams(), want)
	}
	saved, ok, err := st.Upstreams()
	if err != nil || !ok || !reflect.DeepEqual(saved, want) {
		t.Fatalf("saved upstreams = %v ok=%v err=%v", saved, ok, err)
	}
	if cache.Len() != 0 {
		t.Errorf("expected DNS cache flushed, len=%d", cache.Len())
	}

	// Validation errors: invalid host, duplicate entry
	if c := call(h, "127.0.0.1", "PUT", "/api/upstreams", adminTok, `{"upstreams":["not-an-ip"]}`).Code; c != 400 {
		t.Errorf("invalid upstream = %d, want 400", c)
	}
	if c := call(h, "127.0.0.1", "PUT", "/api/upstreams", adminTok, `{"upstreams":["1.1.1.1","1.1.1.1:53"]}`).Code; c != 400 {
		t.Errorf("duplicate upstream = %d, want 400", c)
	}

	// Empty custom upstreams is allowed when system DNS fallback exists
	if c := call(h, "127.0.0.1", "PUT", "/api/upstreams", adminTok, `{"upstreams":[]}`).Code; c != 200 {
		t.Errorf("empty upstreams with system fallback = %d, want 200", c)
	}

	// Reset restores startup defaults and clears saved override
	rec = call(h, "127.0.0.1", "POST", "/api/upstreams/reset", adminTok, "")
	if rec.Code != 200 {
		t.Fatalf("POST /api/upstreams/reset = %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if !reflect.DeepEqual(got.Upstreams, []string{"1.1.1.1:53", "9.9.9.9:53"}) {
		t.Fatalf("reset upstreams = %v", got.Upstreams)
	}
	if _, ok, _ := st.Upstreams(); ok {
		t.Error("expected saved upstreams cleared after reset")
	}
}

func TestUpstreamsAPIRequiresOneWhenNoSystemDNS(t *testing.T) {
	h, _, _, _ := testUpstreamsServer(t, nil)
	if c := call(h, "127.0.0.1", "PUT", "/api/upstreams", adminTok, `{"upstreams":[]}`).Code; c != 400 {
		t.Errorf("empty upstreams without system DNS = %d, want 400", c)
	}
}

func TestUpstreamsAPIRejectsSelfAddress(t *testing.T) {
	h, _, dh, _ := testUpstreamsServer(t, nil)
	dh.IsSelfUpstream = func(addr string) bool { return addr == "10.0.2.140:53" }
	if c := call(h, "127.0.0.1", "PUT", "/api/upstreams", adminTok, `{"upstreams":["10.0.2.140"]}`).Code; c != 400 {
		t.Errorf("self upstream = %d, want 400", c)
	}
	if c := call(h, "127.0.0.1", "PUT", "/api/upstreams", adminTok, `{"upstreams":["1.1.1.1"]}`).Code; c != 200 {
		t.Errorf("valid upstream = %d, want 200", c)
	}
}
