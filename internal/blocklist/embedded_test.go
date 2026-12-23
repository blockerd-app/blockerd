package blocklist

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/store"
)

type failingRoundTripper struct{}

func (failingRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline: corporate firewall blocked outbound request")
}

func TestEmbeddedDefaultListOfflineBootstrap(t *testing.T) {
	set, err := ParseEmbeddedDefaultList()
	if err != nil {
		t.Fatalf("ParseEmbeddedDefaultList: %v", err)
	}
	if len(set) < 50000 {
		t.Fatalf("expected at least 50,000 embedded domains, got %d", len(set))
	}
	if _, ok := set["doubleclick.net"]; !ok {
		t.Fatalf("expected doubleclick.net in embedded default list")
	}

	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	g, err := store.OpenGravity(dir)
	if err != nil {
		t.Fatalf("store.OpenGravity: %v", err)
	}
	defer g.Close()

	matcher := NewMatcher(g)
	mgr := &Manager{
		Store:   st,
		Gravity: g,
		Matcher: matcher,
		Dir:     filepath.Join(dir, "lists"),
		Client:  &http.Client{Transport: failingRoundTripper{}},
	}

	// First startup (force=false) must seed from embedded list with zero network access.
	if err := mgr.Refresh(context.Background(), false); err != nil {
		t.Fatalf("Refresh(false): %v", err)
	}
	if !matcher.Check("doubleclick.net", "127.0.0.1") {
		t.Fatal("expected doubleclick.net to be blocked immediately offline via embedded default list")
	}
	// Embedded seed must leave Updated == 0 so Run() still tries to fetch latest from downloads.blockerd.app.
	if !mgr.stale(24 * time.Hour) {
		t.Fatal("expected seeded default list to remain stale until first online refresh succeeds")
	}

	// Offline forced refresh must preserve the embedded domains instead of wiping gravity.
	if err := mgr.Refresh(context.Background(), true); err != nil {
		t.Fatalf("Refresh(true): %v", err)
	}
	if !matcher.Check("ad.doubleclick.net", "127.0.0.1") {
		t.Fatal("expected embedded domains to remain active after failed online refresh")
	}
}

func TestParseSupplyChainHardening(t *testing.T) {
	input := `
0.0.0.0 ads.tracker.example
0.0.0.0 blockerd.app
0.0.0.0 downloads.blockerd.app
0.0.0.0 license.blockerd.app
0.0.0.0 co.uk
0.0.0.0 com.au
0.0.0.0 bad..domain.com
0.0.0.0 -leading.com
0.0.0.0 <script>alert(1)</script>.com
0.0.0.0 foo.bar;rm -rf /
`
	got := Parse(strings.NewReader(input))
	if _, ok := got["ads.tracker.example"]; !ok {
		t.Fatal("expected valid domain ads.tracker.example to be parsed")
	}
	for _, forbidden := range []string{
		"blockerd.app", "downloads.blockerd.app", "license.blockerd.app",
		"co.uk", "com.au", "bad..domain.com", "-leading.com",
	} {
		if _, ok := got[forbidden]; ok {
			t.Errorf("forbidden/poisoned domain %q must never be accepted by Parse", forbidden)
		}
	}
	if len(got) != 1 {
		t.Errorf("expected exactly 1 valid domain, got %d: %v", len(got), got)
	}
}

func TestCatalogSelfHostedOnly(t *testing.T) {
	if !strings.HasPrefix(store.DefaultList, "https://downloads.blockerd.app/lists/") {
		t.Fatalf("DefaultList = %q, want https://downloads.blockerd.app/lists/...", store.DefaultList)
	}
	cat := DefaultCatalog()
	for _, def := range cat.Categories {
		for _, f := range def.Feeds {
			if !strings.HasPrefix(f.URL, "https://downloads.blockerd.app/lists/categories/") {
				t.Errorf("category %q feed URL %q is not hosted on downloads.blockerd.app", def.ID, f.URL)
			}
			if len(f.Mirrors) != 0 {
				t.Errorf("category %q feed %q should have no 3rd-party mirrors, got %v", def.ID, f.URL, f.Mirrors)
			}
		}
	}
}
