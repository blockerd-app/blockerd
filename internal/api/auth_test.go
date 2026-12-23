package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

const adminTok = "admin-secret-token"

func testServer(t *testing.T, mode string) http.Handler {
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
	ls, _ := st.Lists()
	for _, l := range ls { // no network in tests
		_ = st.DeleteList(l.ID)
	}
	m := blocklist.NewMatcher(g)
	s := &Server{
		Store: st, Matcher: m, Mgr: &blocklist.Manager{Store: st, Gravity: g, Matcher: m, Dir: dir},
		Cache: dns.NewCache(10), Hub: NewHub(), UI: fstest.MapFS{"index.html": {Data: []byte("x")}},
		Token: adminTok, Name: "t", DNSPort: 53, EnrollMode: mode,
	}
	return s.Handler()
}

func call(h http.Handler, ip, method, path, tok, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host, req.RemoteAddr = "10.0.0.1:8553", ip+":4000"
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTrustModel(t *testing.T) {
	h := testServer(t, "auto")
	const id = "abcdef0123456789"

	if c := call(h, "10.0.0.7", "GET", "/api/summary", "", "").Code; c != 401 {
		t.Fatalf("no token: %d", c)
	}
	rec := call(h, "10.0.0.7", "POST", "/api/enroll", "", `{"id":"`+id+`","name":"mac"}`)
	if rec.Code != 200 {
		t.Fatalf("enroll: %d %s", rec.Code, rec.Body)
	}
	var e struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if !strings.HasPrefix(e.Token, "bc_") {
		t.Fatalf("token %q", e.Token)
	}
	time.Sleep(3100 * time.Millisecond) // enrollment rate limit
	if c := call(h, "10.0.0.7", "POST", "/api/enroll", "", `{"id":"`+id+`","name":"evil"}`).Code; c != 409 {
		t.Errorf("re-enrolling an existing client must fail, got %d", c)
	}

	// A client token can act only on itself.
	if c := call(h, "10.0.0.7", "GET", "/api/me", e.Token, "").Code; c != 200 {
		t.Errorf("me: %d", c)
	}
	for _, p := range []string{"/api/summary", "/api/clients", "/api/lists", "/api/enrollments", "/api/cache", "/api/stats/clients"} {
		if c := call(h, "10.0.0.7", "GET", p, e.Token, "").Code; c != 403 {
			t.Errorf("client GET %s = %d, want 403", p, c)
		}
	}
	if c := call(h, "10.0.0.7", "POST", "/api/rules", e.Token, `{"domain":"a.example.com","kind":"deny","scope":"all"}`).Code; c != 403 {
		t.Errorf("client adding a global rule = %d, want 403", c)
	}
	if c := call(h, "10.0.0.7", "POST", "/api/rules", e.Token, `{"domain":"ads.example.com","kind":"deny","scope":"self"}`).Code; c != 200 {
		t.Fatalf("client adding its own rule = %d", c)
	}
	var rules []store.Rule
	_ = json.Unmarshal(call(h, "10.0.0.7", "GET", "/api/rules", adminTok, "").Body.Bytes(), &rules)
	if len(rules) != 1 || rules[0].Global || len(rules[0].Clients) != 1 || rules[0].Clients[0] != id {
		t.Fatalf("rule must be limited to the client: %+v", rules)
	}
	if c := call(h, "10.0.0.7", "DELETE", "/api/cache?domain=example.com", e.Token, "").Code; c != 403 {
		t.Errorf("client clearing the cache = %d, want 403", c)
	}
	if rec := call(h, "10.0.0.1", "DELETE", "/api/cache?domain=example.com&subdomains=1&type=AAAA", adminTok, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"removed"`) {
		t.Errorf("admin clearing a host: %d %s", rec.Code, rec.Body)
	}
	if c := call(h, "10.0.0.1", "DELETE", "/api/cache?domain=example.com&type=BOGUS", adminTok, "").Code; c != 400 {
		t.Errorf("unknown type = %d, want 400", c)
	}
	if rec := call(h, "10.0.0.1", "GET", "/api/stats/clients?hours=24", adminTok, ""); rec.Code != 200 || !strings.HasPrefix(strings.TrimSpace(rec.Body.String()), "[") {
		t.Errorf("admin client stats: %d %s", rec.Code, rec.Body)
	}
	// Clients may only pause themselves, even if they ask for everyone.
	call(h, "10.0.0.7", "PUT", "/api/blocking", e.Token, `{"enabled":false,"seconds":60,"self":false}`)
	if rec := call(h, "10.0.0.9", "GET", "/api/blocking", adminTok, ""); !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Errorf("client pause leaked to everyone: %s", rec.Body)
	}

	// Admin revokes: the token dies and the client cannot enroll again.
	if c := call(h, "10.0.0.1", "PATCH", "/api/clients/"+id, adminTok, `{"revoked":true}`).Code; c != 204 {
		t.Fatalf("revoke: %d", c)
	}
	if c := call(h, "10.0.0.7", "GET", "/api/me", e.Token, "").Code; c != 401 {
		t.Errorf("revoked token still works: %d", c)
	}
	time.Sleep(3100 * time.Millisecond)
	if c := call(h, "10.0.0.7", "POST", "/api/enroll", "", `{"id":"`+id+`","name":"mac"}`).Code; c != 403 {
		t.Errorf("revoked client enrolling = %d, want 403", c)
	}
}

func TestApproveMode(t *testing.T) {
	h := testServer(t, "approve")
	const id = "0123456789abcdef"
	if c := call(h, "10.0.0.7", "POST", "/api/enroll", "", `{"id":"`+id+`","name":"mac"}`).Code; c != 202 {
		t.Fatalf("approve mode must answer 202, got %d", c)
	}
	if c := call(h, "10.0.0.7", "POST", "/api/enrollments/"+id+"/approve", "", "").Code; c != 401 {
		t.Errorf("approving without a token = %d", c)
	}
	if c := call(h, "10.0.0.1", "POST", "/api/enrollments/"+id+"/approve", adminTok, "").Code; c != 204 {
		t.Fatalf("approve: %d", c)
	}
	time.Sleep(3100 * time.Millisecond)
	rec := call(h, "10.0.0.7", "POST", "/api/enroll", "", `{"id":"`+id+`","name":"mac"}`)
	var e struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != 200 || e.Token == "" {
		t.Fatalf("client must collect its token after approval: %d %s", rec.Code, rec.Body)
	}
}
