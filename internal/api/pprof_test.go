package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPprofConfigurableAndAdminProtected(t *testing.T) {
	ui := fstest.MapFS{"index.html": {Data: []byte("<html>spa</html>")}}

	// 1. Disabled by default: /debug/pprof/heap must not expose pprof
	sOff := &Server{
		UI:    ui,
		Token: "admin-secret",
		Pprof: false,
	}
	req := httptest.NewRequest("GET", "/debug/pprof/heap", nil)
	req.Host = "127.0.0.1:8553"
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec := httptest.NewRecorder()
	sOff.Handler().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "<html>spa</html>") {
		t.Fatalf("expected SPA fallback when Pprof=false, got code=%d body=%q", rec.Code, rec.Body.String())
	}

	// 2. Enabled: unauthenticated request must be 401
	sOn := &Server{
		UI:    ui,
		Token: "admin-secret",
		Pprof: true,
	}
	h := sOn.Handler()

	req = httptest.NewRequest("GET", "/debug/pprof/heap", nil)
	req.Host = "127.0.0.1:8553"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /debug/pprof/heap = %d, want 401", rec.Code)
	}

	// 3. Enabled: admin Bearer header returns pprof heap profile (debug=1 text)
	req = httptest.NewRequest("GET", "/debug/pprof/heap?debug=1", nil)
	req.Host = "127.0.0.1:8553"
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "heap profile:") {
		t.Fatalf("admin Bearer /debug/pprof/heap?debug=1 = %d, body prefix=%q", rec.Code, rec.Body.String()[:min(80, rec.Body.Len())])
	}

	// 4. Enabled: admin query token (?token=...) works for `go tool pprof`
	req = httptest.NewRequest("GET", "/debug/pprof/heap?debug=1&token=admin-secret", nil)
	req.Host = "127.0.0.1:8553"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "heap profile:") {
		t.Fatalf("admin query token /debug/pprof/heap?debug=1 = %d", rec.Code)
	}
}
