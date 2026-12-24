package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func newDebugTestServer(t *testing.T) (*Server, http.Handler, *store.Store, *store.Gravity) {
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
	for _, l := range ls {
		_ = st.DeleteList(l.ID)
	}

	m := blocklist.NewMatcher(g)
	ld, err := localdns.New(st)
	if err != nil {
		t.Fatal(err)
	}
	cache := dns.NewCache(100)
	s := &Server{
		Store:      st,
		Matcher:    m,
		Mgr:        &blocklist.Manager{Store: st, Gravity: g, Matcher: m, Dir: dir},
		LocalDNS:   ld,
		Cache:      cache,
		Hub:        NewHub(),
		UI:         fstest.MapFS{"index.html": {Data: []byte("x")}},
		Token:      adminTok,
		Name:       "debug-test",
		Mode:       "server",
		DNSPort:    53,
		EnrollMode: "auto",
	}
	return s, s.Handler(), st, g
}

func callDebug(t *testing.T, h http.Handler, rawQuery string) debugDomainResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8553/api/debug/domain?"+rawQuery, nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/debug/domain?%s = %d: %s", rawQuery, rec.Code, rec.Body.String())
	}
	var out debugDomainResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func TestDebugDomain_BlocklistAllowLocalPauseAndCategories(t *testing.T) {
	s, h, st, g := newDebugTestServer(t)

	// 1. Add a blocklist feed and populate gravity with doubleclick.net.
	if err := st.AddList("https://lists.example/ads.txt"); err != nil {
		t.Fatal(err)
	}
	lists, _ := st.Lists()
	var listID int64
	for _, l := range lists {
		if l.URL == "https://lists.example/ads.txt" {
			listID = l.ID
		}
	}
	if err := g.Replace(listID, map[string]struct{}{"doubleclick.net": {}}); err != nil {
		t.Fatal(err)
	}

	// Subdomain of doubleclick.net should report blocked by blocklist via parent.
	res := callDebug(t, h, "domain="+url.QueryEscape("https://ads.doubleclick.net/pixel?x=1"))
	if res.Domain != "ads.doubleclick.net" {
		t.Fatalf("normalized domain = %q, want ads.doubleclick.net", res.Domain)
	}
	if res.Verdict != "blocked" || res.DecidedBy != "blocklist" {
		t.Fatalf("got verdict=%q decided_by=%q, want blocked/blocklist", res.Verdict, res.DecidedBy)
	}

	// 2. Custom allow rule should override the blocklist AND still surface the overridden blocklist match.
	allowID, err := st.UpsertRule("doubleclick.net", "allow", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	res = callDebug(t, h, "domain=ads.doubleclick.net")
	if res.Verdict != "allowed" || res.DecidedBy != "allow_rule" {
		t.Fatalf("got verdict=%q decided_by=%q, want allowed/allow_rule", res.Verdict, res.DecidedBy)
	}
	foundOverriddenList := false
	for _, step := range res.Steps {
		if step.Stage == "blocklists" && step.Status == "block" && step.Overridden && len(step.ListMatches) == 1 {
			foundOverriddenList = true
		}
	}
	if !foundOverriddenList {
		t.Fatalf("expected overridden blocklist step in trace, got %+v", res.Steps)
	}
	_ = st.DeleteRule(allowID)

	// 3. Client-scoped deny rule should block only for that client, not globally.
	c, err := st.CreateClient("Kids iPad", []string{"10.0.2.55"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertRule("*.gaming.example", "deny", false, []string{c.ID}); err != nil {
		t.Fatal(err)
	}
	globalRes := callDebug(t, h, "domain=play.gaming.example")
	if globalRes.Verdict != "allowed" {
		t.Fatalf("global verdict = %q, want allowed", globalRes.Verdict)
	}
	clientRes := callDebug(t, h, "domain=play.gaming.example&client="+url.QueryEscape(c.ID))
	if clientRes.Verdict != "blocked" || clientRes.DecidedBy != "deny_rule" {
		t.Fatalf("client verdict=%q decided_by=%q, want blocked/deny_rule", clientRes.Verdict, clientRes.DecidedBy)
	}

	// 4. Client pause should report paused_client while surfacing the overridden deny rule.
	s.Matcher.PauseClient(c.ID, 5*time.Minute)
	pausedRes := callDebug(t, h, "domain=play.gaming.example&client="+url.QueryEscape(c.ID))
	if pausedRes.Verdict != "paused" || pausedRes.DecidedBy != "paused_client" || !pausedRes.ClientPaused {
		t.Fatalf("paused verdict=%q decided_by=%q client_paused=%v", pausedRes.Verdict, pausedRes.DecidedBy, pausedRes.ClientPaused)
	}
	s.Matcher.ResumeClient(c.ID)

	// 5. Local DNS record takes priority over blocklists.
	if _, err := s.LocalDNS.AddRecord(localdns.Record{Name: "nas.lan", Type: "A", Value: "10.0.2.50"}); err != nil {
		t.Fatal(err)
	}
	localRes := callDebug(t, h, "domain=nas.lan")
	if localRes.Verdict != "local" || localRes.DecidedBy != "local_dns" {
		t.Fatalf("local verdict=%q decided_by=%q, want local/local_dns", localRes.Verdict, localRes.DecidedBy)
	}

	// 6. Canary domain reports blocked/canary.
	canaryRes := callDebug(t, h, "domain=mask.icloud.com")
	if canaryRes.Verdict != "blocked" || canaryRes.DecidedBy != "canary" {
		t.Fatalf("canary verdict=%q decided_by=%q, want blocked/canary", canaryRes.Verdict, canaryRes.DecidedBy)
	}

	// 7. Dynamic ad heuristic reports blocked/dynamic_ad without mutating Matcher.
	dynRes := callDebug(t, h, "domain=3.stg.adtrack.example")
	if dynRes.Verdict != "blocked" || dynRes.DecidedBy != "dynamic_ad" {
		t.Fatalf("dynamic_ad verdict=%q decided_by=%q, want blocked/dynamic_ad", dynRes.Verdict, dynRes.DecidedBy)
	}
	// Ensure AddBlock was NOT called by checking the base domain isn't blocked.
	if s.Matcher.Blocked("adtrack.example") {
		t.Fatalf("debug endpoint mutated Matcher state for adtrack.example")
	}

	// 8. Cache hit inspection reports cached answer + TTL.
	msg := new(mdns.Msg)
	msg.SetQuestion("example.com.", mdns.TypeA)
	msg.Answer = []mdns.RR{&mdns.A{
		Hdr: mdns.RR_Header{Name: "example.com.", Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 120},
		A:   net.ParseIP("93.184.216.34").To4(),
	}}
	s.Cache.Put("example.com|1|1", msg)
	cachedRes := callDebug(t, h, "domain=example.com")
	foundCacheHit := false
	for _, step := range cachedRes.Steps {
		if step.Stage == "cache" && step.Status == "hit" && len(step.Answers) == 1 && step.Answers[0] == "93.184.216.34" && step.TTLSec > 0 {
			foundCacheHit = true
		}
	}
	if !foundCacheHit {
		t.Fatalf("expected cache hit in trace, got %+v", cachedRes.Steps)
	}

	// 9. Category match (client-scoped) reports active for assigned client and inactive globally.
	if err := st.SetCategory("social", []string{"https://lists.example/social.txt"}, true, false, []string{c.ID}); err != nil {
		t.Fatal(err)
	}
	lists, _ = st.Lists()
	for _, l := range lists {
		if l.Category == "social" {
			if err := g.Replace(l.ID, map[string]struct{}{"tiktok.com": {}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = s.Mgr.Refresh(context.Background(), false)

	catGlobal := callDebug(t, h, "domain=www.tiktok.com")
	if catGlobal.Verdict != "allowed" {
		t.Fatalf("scoped category should not block globally, got %q", catGlobal.Verdict)
	}
	catClient := callDebug(t, h, "domain=www.tiktok.com&client="+url.QueryEscape(c.ID))
	if catClient.Verdict != "blocked" || catClient.DecidedBy != "category" {
		t.Fatalf("scoped category client verdict=%q decided_by=%q, want blocked/category", catClient.Verdict, catClient.DecidedBy)
	}
}
