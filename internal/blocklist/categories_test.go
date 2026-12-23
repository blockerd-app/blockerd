package blocklist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/blockerd-app/blockerd/internal/store"
)

func TestDefaultCatalog(t *testing.T) {
	cat := DefaultCatalog()
	if err := ValidateCatalog(cat.Categories); err != nil {
		t.Fatalf("embedded catalog invalid: %v", err)
	}
	if len(cat.Categories) < 12 {
		t.Fatalf("expected at least 12 categories, got %d", len(cat.Categories))
	}
	for _, id := range []string{"malware", "adult", "gambling", "social", "piracy", "gaming"} {
		def, ok := cat.Get(id)
		if !ok {
			t.Errorf("missing expected category %q", id)
			continue
		}
		if len(def.Feeds) == 0 {
			t.Errorf("category %q has no feeds", id)
		}
	}
}

func TestParseWildcardDomains(t *testing.T) {
	src := `# wildcard domain feed
*.casino.example
*.sub.betting.example
plain.gamble.example
`
	got := Parse(strings.NewReader(src))
	for _, d := range []string{"casino.example", "sub.betting.example", "plain.gamble.example"} {
		if _, ok := got[d]; !ok {
			t.Errorf("expected %q in parsed set, got %v", d, got)
		}
	}
}

func TestScopedGravityMatcher(t *testing.T) {
	g := &fakeGravity{
		byID: map[int64]map[string]bool{
			1: {"ads.example.com": true},
			2: {"casino.example.com": true},
			3: {"social.example.com": true},
		},
	}
	m := NewMatcher(g)
	m.SetClientIPs(map[string]string{
		"10.0.0.10": "kids",
		"10.0.0.20": "parents",
	})
	m.Swap(Rules{
		HasScopedLists: true,
		GlobalListIDs:  []int64{1}, // ads blocked globally
		Allow:          map[string]struct{}{"ok.casino.example.com": {}},
		Clients: map[string]*Rules{
			"kids": {ExtraListIDs: []int64{2, 3}}, // kids also get gambling + social
		},
	})

	cases := []struct {
		domain, ip string
		want       bool
	}{
		{"ads.example.com", "10.0.0.10", true},
		{"ads.example.com", "10.0.0.20", true},
		{"ads.example.com", "10.0.0.99", true},
		{"casino.example.com", "10.0.0.10", true},
		{"sub.casino.example.com", "10.0.0.10", true},
		{"casino.example.com", "10.0.0.20", false},
		{"casino.example.com", "10.0.0.99", false},
		{"social.example.com", "10.0.0.10", true},
		{"social.example.com", "10.0.0.20", false},
		// Custom allow rule must always beat a category block.
		{"ok.casino.example.com", "10.0.0.10", false},
	}
	for _, tc := range cases {
		if got := m.Check(tc.domain, tc.ip); got != tc.want {
			t.Errorf("Check(%q, %q) = %v, want %v", tc.domain, tc.ip, got, tc.want)
		}
	}
	// Repeat checks to ensure per-client decision cache keeps verdicts isolated.
	if !m.Check("casino.example.com", "10.0.0.10") || m.Check("casino.example.com", "10.0.0.20") {
		t.Error("decision cache leaked scoped category verdict across clients")
	}
}

func TestManagerETag304AndMirrors(t *testing.T) {
	var version atomic.Int32
	version.Store(1)
	var hits304 atomic.Int32
	var primaryFails atomic.Int32
	var mirrorHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gambling.txt":
			v := version.Load()
			etag := `"v1"`
			body := "casino-one.example\n"
			if v == 2 {
				etag = `"v2"`
				body = "casino-two.example\n"
			}
			if r.Header.Get("If-None-Match") == etag {
				hits304.Add(1)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		case "/adult-primary.txt":
			primaryFails.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		case "/adult-mirror.txt":
			mirrorHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("nsfw-mirror.example\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Remove default list so no external network calls happen.
	for _, l := range mustLists(t, st) {
		_ = st.DeleteList(l.ID)
	}
	g, err := store.OpenGravity(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	cat, err := NewCatalog([]CategoryDef{
		{
			ID: "gambling", Name: "Gambling", Group: "Content",
			Feeds: []CategoryFeed{{URL: srv.URL + "/gambling.txt"}},
		},
		{
			ID: "adult", Name: "Adult", Group: "Content",
			Feeds: []CategoryFeed{{
				URL:     srv.URL + "/adult-primary.txt",
				Mirrors: []string{srv.URL + "/adult-mirror.txt"},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewMatcher(g)
	var refreshes atomic.Int32
	mgr := &Manager{
		Store: st, Gravity: g, Matcher: m, Dir: dir,
		Client:    srv.Client(),
		Catalog:   cat,
		OnRefresh: func() { refreshes.Add(1) },
	}

	// Enable gambling globally and adult for one client.
	kids, _ := st.ClientForIP("10.0.0.5")
	if err := st.SetCategory("gambling", []string{srv.URL + "/gambling.txt"}, true, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCategory("adult", []string{srv.URL + "/adult-primary.txt"}, true, false, []string{kids}); err != nil {
		t.Fatal(err)
	}
	m.SetClientIPs(map[string]string{"10.0.0.5": kids})

	ctx := context.Background()
	if err := mgr.Refresh(ctx, false); err != nil {
		t.Fatal(err)
	}
	if !m.Check("casino-one.example", "10.0.0.99") {
		t.Error("global gambling category should block casino-one.example")
	}
	if !m.Check("nsfw-mirror.example", "10.0.0.5") {
		t.Error("scoped adult category via mirror should block for kids client")
	}
	if m.Check("nsfw-mirror.example", "10.0.0.99") {
		t.Error("scoped adult category must not block other clients")
	}
	if primaryFails.Load() == 0 || mirrorHits.Load() == 0 {
		t.Errorf("expected mirror fallback: primaryFails=%d mirrorHits=%d", primaryFails.Load(), mirrorHits.Load())
	}

	// Second forced refresh: server returns 304 Not Modified for gambling.
	if err := mgr.Refresh(ctx, true); err != nil {
		t.Fatal(err)
	}
	if hits304.Load() != 1 {
		t.Errorf("expected 1 conditional 304 hit, got %d", hits304.Load())
	}
	if !m.Check("casino-one.example", "10.0.0.99") {
		t.Error("304 Not Modified must keep existing gravity entries")
	}

	// Third forced refresh: upstream publishes v2.
	version.Store(2)
	if err := mgr.Refresh(ctx, true); err != nil {
		t.Fatal(err)
	}
	if m.Check("casino-one.example", "10.0.0.99") {
		t.Error("old v1 domain should have been replaced")
	}
	if !m.Check("casino-two.example", "10.0.0.99") {
		t.Error("new v2 domain should now be blocked")
	}
	if refreshes.Load() < 3 {
		t.Errorf("expected OnRefresh called on each refresh, got %d", refreshes.Load())
	}
}

func TestManagerRemoteCatalog(t *testing.T) {
	custom := []CategoryDef{{
		ID: "custom_cat", Name: "Custom", Group: "Custom",
		Feeds: []CategoryFeed{{URL: "https://example.com/custom.txt"}},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.json" {
			_ = json.NewEncoder(w).Encode(custom)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	g, err := store.OpenGravity(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	mgr := &Manager{
		Store: st, Gravity: g, Matcher: NewMatcher(g), Dir: dir,
		Client: srv.Client(), CatalogURL: srv.URL + "/ok.json",
	}
	mgr.SyncCatalog(context.Background())
	if _, ok := mgr.GetCatalog().Get("custom_cat"); !ok {
		t.Fatal("expected remote catalog to be loaded")
	}

	// Invalid remote catalog must not overwrite a valid loaded catalog.
	mgr.CatalogURL = srv.URL + "/bad.json"
	mgr.SyncCatalog(context.Background())
	if _, ok := mgr.GetCatalog().Get("custom_cat"); !ok {
		t.Fatal("invalid remote catalog should keep previous catalog")
	}
}

func mustLists(t *testing.T, st *store.Store) []store.List {
	t.Helper()
	ls, err := st.Lists()
	if err != nil {
		t.Fatal(err)
	}
	return ls
}
