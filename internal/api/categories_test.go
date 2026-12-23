package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testModeServer(t *testing.T, opMode string) (http.Handler, *store.Store) {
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
	t.Cleanup(func() { time.Sleep(100 * time.Millisecond); g.Close(); st.Close() })
	ls, _ := st.Lists()
	for _, l := range ls {
		_ = st.DeleteList(l.ID)
	}
	m := blocklist.NewMatcher(g)
	fakeClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("blocked-cat.example\n")),
		}, nil
	})}
	s := &Server{
		Store: st, Matcher: m,
		Mgr:   &blocklist.Manager{Store: st, Gravity: g, Matcher: m, Dir: dir, Client: fakeClient},
		Cache: dns.NewCache(10), Hub: NewHub(),
		UI:         fstest.MapFS{"index.html": {Data: []byte("x")}},
		Token:      adminTok,
		Name:       "t",
		Mode:       opMode,
		DNSPort:    53,
		EnrollMode: "auto",
	}
	return s.Handler(), st
}

func TestCategoriesAPIStandaloneMode(t *testing.T) {
	h, _ := testModeServer(t, "standalone")

	// /api/me and /api/discovery report mode=standalone
	var me map[string]any
	rec := call(h, "127.0.0.1", "GET", "/api/me", adminTok, "")
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &me) != nil || me["mode"] != "standalone" {
		t.Fatalf("/api/me = %d %s", rec.Code, rec.Body)
	}
	var disc map[string]any
	rec = call(h, "127.0.0.1", "GET", "/api/discovery", "", "")
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &disc) != nil || disc["mode"] != "standalone" {
		t.Fatalf("/api/discovery = %d %s", rec.Code, rec.Body)
	}

	// GET /api/categories lists all 12 categories disabled by default
	var cats []CategoryResponse
	rec = call(h, "127.0.0.1", "GET", "/api/categories", adminTok, "")
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &cats) != nil || len(cats) < 12 {
		t.Fatalf("GET /api/categories = %d len=%d", rec.Code, len(cats))
	}

	// Standalone forces global=true even if client-scoped body is sent
	rec = call(h, "127.0.0.1", "PUT", "/api/categories/gambling", adminTok, `{"enabled":true,"global":false,"clients":["c1"]}`)
	if rec.Code != 200 {
		t.Fatalf("PUT /api/categories/gambling = %d %s", rec.Code, rec.Body)
	}
	var updated CategoryResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if !updated.Enabled || !updated.Global || len(updated.Clients) != 0 {
		t.Fatalf("standalone must force global=true: %+v", updated)
	}

	// GET /api/lists must not include category-managed feeds
	var lists []store.List
	rec = call(h, "127.0.0.1", "GET", "/api/lists", adminTok, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &lists)
	if len(lists) != 0 {
		t.Errorf("GET /api/lists leaked category feeds: %+v", lists)
	}
}

func TestCategoriesAPIServerMode(t *testing.T) {
	h, st := testModeServer(t, "server")

	cid, err := st.ClientForIP("10.0.0.42")
	if err != nil {
		t.Fatal(err)
	}

	// Server mode preserves per-client scoping
	body := `{"enabled":true,"global":false,"clients":["` + cid + `"]}`
	rec := call(h, "10.0.0.1", "PUT", "/api/categories/adult", adminTok, body)
	if rec.Code != 200 {
		t.Fatalf("PUT /api/categories/adult = %d %s", rec.Code, rec.Body)
	}
	var updated CategoryResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if !updated.Enabled || updated.Global || len(updated.Clients) != 1 || updated.Clients[0] != cid {
		t.Fatalf("server mode must preserve client scope: %+v", updated)
	}

	// Unknown category -> 404
	if c := call(h, "10.0.0.1", "PUT", "/api/categories/nonexistent", adminTok, `{"enabled":true}`).Code; c != 404 {
		t.Errorf("unknown category = %d, want 404", c)
	}

	// POST /api/categories/refresh -> 202
	if c := call(h, "10.0.0.1", "POST", "/api/categories/refresh", adminTok, "").Code; c != 202 {
		t.Errorf("refresh categories = %d, want 202", c)
	}
}
