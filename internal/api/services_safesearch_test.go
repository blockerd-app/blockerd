package api

import (
	"bytes"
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
	"github.com/blockerd-app/blockerd/internal/store"
)

type fakeDNSWriter struct {
	remote net.Addr
	msg    *mdns.Msg
}

func (f *fakeDNSWriter) LocalAddr() net.Addr       { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53} }
func (f *fakeDNSWriter) RemoteAddr() net.Addr      { return f.remote }
func (f *fakeDNSWriter) WriteMsg(m *mdns.Msg) error { f.msg = m.Copy(); return nil }
func (f *fakeDNSWriter) Write(b []byte) (int, error) { return len(b), nil }
func (f *fakeDNSWriter) Close() error              { return nil }
func (f *fakeDNSWriter) TsigStatus() error         { return nil }
func (f *fakeDNSWriter) TsigTimersOnly(bool)       {}
func (f *fakeDNSWriter) Hijack()                   {}

func TestAppBlockingAndSafeSearch_EndToEnd(t *testing.T) {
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
	mgr := &blocklist.Manager{Store: st, Gravity: g, Matcher: m, Dir: dir}
	cache := dns.NewCache(100)

	handler := &dns.Handler{
		Matcher: m,
		Cache:   cache,
	}
	t.Cleanup(func() { _ = handler.Close() })

	s := &Server{
		Store:      st,
		Matcher:    m,
		Mgr:        mgr,
		DNS:        handler,
		Cache:      cache,
		Hub:        NewHub(),
		UI:         fstest.MapFS{"index.html": {Data: []byte("x")}},
		Token:      adminTok,
		Name:       "svc-test",
		Mode:       "server",
		DNSPort:    53,
		EnrollMode: "auto",
	}
	h := s.Handler()

	// Create Kids group + client, plus an unrelated adult client.
	kid, err := st.CreateClient("Kids iPad", []string{"10.0.2.60"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CreateClient("Parents Mac", []string{"10.0.2.61"})
	if err != nil {
		t.Fatal(err)
	}
	kidsGroup, err := st.CreateClientGroup(store.ClientGroup{
		Name:    "Kids",
		Clients: []string{kid.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Block TikTok for Kids group via PUT /api/services/tiktok.
	body, _ := json.Marshal(map[string]any{
		"enabled":   true,
		"global":    false,
		"group_ids": []string{kidsGroup.ID},
	})
	req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8553/api/services/tiktok", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/services/tiktok = %d: %s", rec.Code, rec.Body.String())
	}
	if err := mgr.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	if !m.Check("v16.tiktokcdn.com", "10.0.2.60") {
		t.Fatal("Kids iPad should be blocked on TikTok CDN")
	}
	if m.Check("v16.tiktokcdn.com", "10.0.2.61") {
		t.Fatal("Parents Mac should NOT be blocked on TikTok")
	}

	// Domain Debugger should identify TikTok service block.
	dbgSvc := callDebug(t, h, "domain=v16.tiktokcdn.com&client="+url.QueryEscape(kid.ID))
	if dbgSvc.Verdict != "blocked" || dbgSvc.DecidedBy != "service" {
		t.Fatalf("debug service verdict=%q decided_by=%q, want blocked/service", dbgSvc.Verdict, dbgSvc.DecidedBy)
	}

	// 2. Enable Google SafeSearch globally and YouTube Moderate for Kids group.
	ssBody, _ := json.Marshal(map[string]any{"enabled": true, "global": true})
	req = httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8553/api/safesearch/google", bytes.NewReader(ssBody))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/safesearch/google = %d: %s", rec.Code, rec.Body.String())
	}

	ytBody, _ := json.Marshal(map[string]any{
		"enabled":   true,
		"mode":      "moderate",
		"global":    false,
		"group_ids": []string{kidsGroup.ID},
	})
	req = httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8553/api/safesearch/youtube", bytes.NewReader(ytBody))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/safesearch/youtube = %d: %s", rec.Code, rec.Body.String())
	}
	if err := mgr.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	// Pre-populate DNS cache for forcesafesearch.google.com after s.changed() cache flushes.
	ssGoogle := new(mdns.Msg)
	ssGoogle.SetQuestion("forcesafesearch.google.com.", mdns.TypeA)
	ssGoogle.Answer = []mdns.RR{&mdns.A{
		Hdr: mdns.RR_Header{Name: "forcesafesearch.google.com.", Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 300},
		A:   net.ParseIP("216.239.38.120").To4(),
	}}
	cache.Put("forcesafesearch.google.com|1|1", ssGoogle)

	// Query www.google.com A through dns.Handler -> expect CNAME forcesafesearch.google.com + A 216.239.38.120!
	qGoogle := new(mdns.Msg)
	qGoogle.SetQuestion("www.google.com.", mdns.TypeA)
	wGoogle := &fakeDNSWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.2.61"), Port: 55555}}
	handler.ServeDNS(wGoogle, qGoogle)
	if wGoogle.msg == nil || len(wGoogle.msg.Answer) < 2 {
		t.Fatalf("expected CNAME + A answer for Google SafeSearch, got %+v", wGoogle.msg)
	}
	cn, ok := wGoogle.msg.Answer[0].(*mdns.CNAME)
	if !ok || cn.Target != "forcesafesearch.google.com." {
		t.Fatalf("expected CNAME forcesafesearch.google.com., got %v", wGoogle.msg.Answer[0])
	}
	aRec, ok := wGoogle.msg.Answer[1].(*mdns.A)
	if !ok || aRec.A.String() != "216.239.38.120" {
		t.Fatalf("expected A 216.239.38.120, got %v", wGoogle.msg.Answer[1])
	}

	// HTTPS record for www.google.com must return clean NOERROR NODATA so browsers follow SafeSearch CNAME.
	qHTTPS := new(mdns.Msg)
	qHTTPS.SetQuestion("www.google.com.", mdns.TypeHTTPS)
	wHTTPS := &fakeDNSWriter{remote: &net.UDPAddr{IP: net.ParseIP("10.0.2.61"), Port: 55556}}
	handler.ServeDNS(wHTTPS, qHTTPS)
	if wHTTPS.msg == nil || wHTTPS.msg.Rcode != mdns.RcodeSuccess || len(wHTTPS.msg.Answer) != 0 {
		t.Fatalf("expected NOERROR NODATA for HTTPS SafeSearch query, got %+v", wHTTPS.msg)
	}

	// YouTube Moderate should rewrite for Kids iPad only (not Parents Mac).
	if got := m.SafeSearchTarget("www.youtube.com", "10.0.2.60"); got != "restrictmoderate.youtube.com" {
		t.Fatalf("Kids YouTube target = %q, want restrictmoderate.youtube.com", got)
	}
	if got := m.SafeSearchTarget("www.youtube.com", "10.0.2.61"); got != "" {
		t.Fatalf("Parents YouTube target = %q, want empty", got)
	}

	// Domain Debugger should trace SafeSearch rewrite.
	dbgSS := callDebug(t, h, "domain=www.youtube.com&client="+url.QueryEscape(kid.ID))
	if dbgSS.Verdict != "local" || dbgSS.DecidedBy != "safesearch" {
		t.Fatalf("debug safesearch verdict=%q decided_by=%q, want local/safesearch", dbgSS.Verdict, dbgSS.DecidedBy)
	}
}
