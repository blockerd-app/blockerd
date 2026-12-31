package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/blockerd-app/blockerd/internal/store"
)

func TestCompareSemVerAndIsNewerVersion(t *testing.T) {
	cases := []struct {
		cand string
		cur  string
		want bool
	}{
		{"0.1.0-beta.12", "0.1.0-beta.11", true},
		{"0.1.0-beta.11", "0.1.0-beta.10", true},
		{"0.1.0-beta.10", "0.1.0-beta.9", true},
		{"0.1.0", "0.1.0-beta.11", true},
		{"v0.2.0", "0.1.0", true},
		{"1.0.0", "0.9.9", true},
		{"0.1.0-beta.11", "0.1.0-beta.11", false},
		{"0.1.0-beta.10", "0.1.0-beta.11", false},
		{"0.1.0-beta.11", "0.1.0", false},
		{"0.1.0-beta.11", "0.0.0-dev", false},
		{"0.1.0-beta.11", "dev", false},
		{"", "0.1.0-beta.11", false},
	}
	for _, tc := range cases {
		if got := IsNewerVersion(tc.cand, tc.cur); got != tc.want {
			t.Errorf("IsNewerVersion(%q, %q) = %v, want %v", tc.cand, tc.cur, got, tc.want)
		}
	}
}

func TestUpdateCheckEndpointsCachingAndOptOut(t *testing.T) {
	origVer := Version
	Version = "0.1.0-beta.11"
	defer func() { Version = origVer }()

	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":  "0.1.0-beta.12",
			"base_url": "https://downloads.blockerd.app/v0.1.0-beta.12",
		})
	}))
	defer upstream.Close()

	stStore, err := store.Open(filepath.Join(t.TempDir(), "update.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = stStore.Close() })

	srv := &Server{Store: stStore, Token: adminTok}
	srv.upd.manifestURL = upstream.URL
	srv.upd.client = upstream.Client()
	h := srv.Handler()

	// 1. First GET /api/update fetches manifest and detects newer version
	rec := call(h, "127.0.0.1", "GET", "/api/update", adminTok, "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/update = %d %s", rec.Code, rec.Body)
	}
	var st UpdateStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !st.Enabled || !st.UpdateAvailable || st.LatestVersion != "0.1.0-beta.12" || st.CurrentVersion != "0.1.0-beta.11" {
		t.Fatalf("unexpected UpdateStatus: %+v", st)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 manifest hit, got %d", hits.Load())
	}

	// 2. Second GET /api/update uses 24h cache without hitting upstream again
	rec = call(h, "127.0.0.1", "GET", "/api/update", adminTok, "")
	if rec.Code != 200 || hits.Load() != 1 {
		t.Fatalf("expected cached response (hits=1), got code=%d hits=%d", rec.Code, hits.Load())
	}

	// 3. POST /api/update/check forces an immediate re-fetch
	rec = call(h, "127.0.0.1", "POST", "/api/update/check", adminTok, "")
	if rec.Code != 200 || hits.Load() != 2 {
		t.Fatalf("expected forced check (hits=2), got code=%d hits=%d", rec.Code, hits.Load())
	}

	// 4. PUT /api/update enabled=false persists opt-out
	rec = call(h, "127.0.0.1", "PUT", "/api/update", adminTok, `{"enabled":false}`)
	if rec.Code != 200 {
		t.Fatalf("PUT /api/update = %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if st.Enabled {
		t.Fatalf("expected enabled=false after opt-out, got %+v", st)
	}
}
