package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/blockerd-app/blockerd/internal/alerts"
	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func newBackupTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	gr, err := store.OpenGravity(dir)
	if err != nil {
		t.Fatalf("open gravity: %v", err)
	}
	t.Cleanup(func() { _ = gr.Close() })

	matcher := blocklist.NewMatcher(nil)
	cache := dns.NewCache(1000)
	ldns, err := localdns.New(st)
	if err != nil {
		t.Fatalf("localdns.New: %v", err)
	}
	handler := &dns.Handler{
		Matcher:  matcher,
		LocalDNS: ldns,
		Cache:    cache,
	}
	alertMgr := alerts.NewManager(st, "test-node", nil)
	encMgr := &dns.EncryptedManager{Handler: handler, DataDir: dir}

	return &Server{
		ID:           "srv-1",
		Name:         "test-node",
		DataDir:      dir,
		Store:        st,
		Mgr:          &blocklist.Manager{Store: st, Gravity: gr, Matcher: matcher, Dir: dir},
		DNS:          handler,
		Cache:        cache,
		LocalDNS:     ldns,
		EncryptedDNS: encMgr,
		Alerts:       alertMgr,
	}
}

func TestFullBackupExportAndRestore(t *testing.T) {
	src := newBackupTestServer(t)

	// Populate every section on source server:
	// 1. Lists & Rules & Clients
	if err := src.Store.AddList("https://example.com/block.txt"); err != nil {
		t.Fatalf("AddList: %v", err)
	}
	cli, err := src.Store.CreateClient("Kids iPad", []string{"10.0.2.55"})
	if err != nil {
		t.Fatalf("CreateClient: %v", err)
	}
	if _, err := src.Store.UpsertRule("ads.example.com", "deny", false, []string{cli.ID}); err != nil {
		t.Fatalf("UpsertRule: %v", err)
	}

	// 2. Groups & Schedules
	grp, err := src.Store.CreateClientGroup(store.ClientGroup{
		Name:       "Kids",
		Color:      "sage",
		Clients:    []string{cli.ID},
		Categories: []string{"social"},
	})
	if err != nil {
		t.Fatalf("CreateClientGroup: %v", err)
	}
	if _, err := src.Store.CreateSchedule(store.Schedule{
		Name:      "Bedtime",
		Enabled:   true,
		Days:      []int{0, 1, 2, 3, 4},
		StartTime: "21:00",
		EndTime:   "07:00",
		GroupIDs:  []string{grp.ID},
		Action:    "block_all",
	}); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	// 3. Apps & SafeSearch
	if _, err := src.Store.SetServicePolicy(store.ServicePolicy{
		ID:       "tiktok",
		Enabled:  true,
		GroupIDs: []string{grp.ID},
	}); err != nil {
		t.Fatalf("SetServicePolicy: %v", err)
	}
	if _, err := src.Store.SetSafeSearchPolicy(store.SafeSearchPolicy{
		ID:      "youtube",
		Enabled: true,
		Mode:    "strict",
		Global:  true,
	}); err != nil {
		t.Fatalf("SetSafeSearchPolicy: %v", err)
	}

	// 4. Local DNS record & Conditional Forwarding rule
	if _, err := src.LocalDNS.AddRecord(localdns.Record{Name: "nas.lan", Type: "A", Value: "10.0.2.50"}); err != nil {
		t.Fatalf("AddRecord: %v", err)
	}
	cfg := src.LocalDNS.Config()
	cfg.Rules = []localdns.ForwardRule{{
		Name:    "Corp VPN",
		Enabled: true,
		Zones:   []string{"corp.example.com", "192.168.50.0/24"},
		Servers: []string{"10.10.0.53"},
	}}
	if err := src.LocalDNS.SetConfig(cfg); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}

	// 5. Server settings: Upstreams, Retention, Encrypted DNS, Alert Webhooks (with token!)
	if err := src.Store.SetUpstreams([]string{"https://1.1.1.1/dns-query", "9.9.9.9:53"}); err != nil {
		t.Fatalf("SetUpstreams: %v", err)
	}
	if err := src.Store.SetRetainDays(14); err != nil {
		t.Fatalf("SetRetainDays: %v", err)
	}
	if _, err := src.Alerts.Create(alerts.Webhook{
		Name:     "Ops ntfy",
		Provider: alerts.ProviderNtfy,
		URL:      "https://ntfy.sh/blockerd-test",
		Token:    "super-secret-token",
		Enabled:  true,
		Events:   []string{alerts.EventThreatAlert},
	}); err != nil {
		t.Fatalf("Create webhook: %v", err)
	}

	// 6. Admin Portal SSO settings (with OIDC client secret that must NOT be exported!)
	if err := src.Store.SetSSOConfig(store.SSOConfig{
		Enabled:          true,
		Provider:         "oidc",
		ProviderName:     "Okta",
		BaseURL:          "https://dns.example.com",
		AllowTokenLogin:  true,
		SessionHours:     24,
		OIDCIssuer:       "https://dev-123.okta.com/oauth2/default",
		OIDCClientID:     "okta-client-id-123",
		OIDCClientSecret: "super-secret-oidc-key",
		OIDCScopes:       "openid profile email groups",
		OIDCGroupsClaim:  "groups",
		AdminGroups:      []string{"DNS-Admins"},
		ReadOnlyGroups:   []string{"DNS-Auditors"},
	}); err != nil {
		t.Fatalf("SetSSOConfig: %v", err)
	}

	// Export everything from source server
	hSrc := src.Handler()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/export", nil)
	rec := httptest.NewRecorder()
	hSrc.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("export status=%d body=%s", rec.Code, rec.Body.String())
	}
	exportedBytes := rec.Body.Bytes()
	if bytes.Contains(exportedBytes, []byte("super-secret-token")) {
		t.Fatal("webhook auth token leaked into exported backup JSON")
	}
	if bytes.Contains(exportedBytes, []byte("super-secret-oidc-key")) {
		t.Fatal("OIDC client secret leaked into exported backup JSON")
	}

	// Restore into a brand-new empty destination server
	dst := newBackupTestServer(t)
	hDst := dst.Handler()

	// Dry run first
	dryReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/import?dry_run=1", bytes.NewReader(exportedBytes))
	dryRec := httptest.NewRecorder()
	hDst.ServeHTTP(dryRec, dryReq)
	if dryRec.Code != 200 {
		t.Fatalf("dry-run import status=%d body=%s", dryRec.Code, dryRec.Body.String())
	}
	var dryRes store.ImportResult
	if err := json.Unmarshal(dryRec.Body.Bytes(), &dryRes); err != nil {
		t.Fatalf("decode dry result: %v", err)
	}
	if !dryRes.DryRun || dryRes.Groups == nil || dryRes.Groups.Added != 1 || dryRes.Schedules == nil || dryRes.Schedules.Added != 1 ||
		dryRes.Apps == nil || dryRes.Apps.ServicesAdded != 1 || dryRes.Apps.SafeSearchAdded != 1 ||
		dryRes.LocalDNS == nil || dryRes.LocalDNS.RecordsAdded != 1 || dryRes.LocalDNS.RulesAdded != 1 ||
		dryRes.Settings == nil || !dryRes.Settings.UpstreamsUpdated || !dryRes.Settings.RetainDaysUpdated || dryRes.Settings.WebhooksAdded != 1 ||
		dryRes.SSO == nil || !dryRes.SSO.Updated || dryRes.SSO.Provider != "oidc" || !dryRes.SSO.Enabled {
		t.Fatalf("unexpected dry-run summary: %+v", dryRes)
	}

	// Confirm dry-run did not mutate destination
	if grps, _ := dst.Store.ClientGroups(); len(grps) != 0 {
		t.Fatalf("dry-run mutated groups: %+v", grps)
	}

	// Apply real import
	appReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/import", bytes.NewReader(exportedBytes))
	appRec := httptest.NewRecorder()
	hDst.ServeHTTP(appRec, appReq)
	if appRec.Code != 200 {
		t.Fatalf("apply import status=%d body=%s", appRec.Code, appRec.Body.String())
	}

	// Verify every section was restored live on destination
	if grps, _ := dst.Store.ClientGroups(); len(grps) != 1 || grps[0].Name != "Kids" || len(grps[0].Clients) != 1 {
		t.Fatalf("restored groups = %+v", grps)
	}
	if scs, _ := dst.Store.Schedules(); len(scs) != 1 || scs[0].Name != "Bedtime" || len(scs[0].GroupIDs) != 1 {
		t.Fatalf("restored schedules = %+v", scs)
	}
	if svcs, _ := dst.Store.ServicePolicies(); !svcs["tiktok"].Enabled {
		t.Fatalf("restored services = %+v", svcs)
	}
	if ss, _ := dst.Store.SafeSearchPolicies(); !ss["youtube"].Enabled {
		t.Fatalf("restored safesearch = %+v", ss)
	}
	if recs := dst.LocalDNS.Records(); len(recs) != 1 || recs[0].Name != "nas.lan" {
		t.Fatalf("restored local dns records = %+v", recs)
	}
	if lcfg := dst.LocalDNS.Config(); len(lcfg.Rules) != 1 || lcfg.Rules[0].Name != "Corp VPN" {
		t.Fatalf("restored conditional forwarding rules = %+v", lcfg.Rules)
	}
	if ups, ok, _ := dst.Store.Upstreams(); !ok || len(ups) != 2 {
		t.Fatalf("restored upstreams = %v ok=%v", ups, ok)
	}
	if days := dst.Store.RetainDays(30); days != 14 {
		t.Fatalf("restored retain_days = %d, want 14", days)
	}
	if hooks, _ := dst.Alerts.List(); len(hooks) != 1 || hooks[0].Name != "Ops ntfy" {
		t.Fatalf("restored webhooks = %+v", hooks)
	}
	ssoCfg, err := dst.Store.SSOConfig()
	if err != nil {
		t.Fatalf("SSOConfig: %v", err)
	}
	if !ssoCfg.Enabled || ssoCfg.Provider != "oidc" || ssoCfg.ProviderName != "Okta" ||
		ssoCfg.OIDCIssuer != "https://dev-123.okta.com/oauth2/default" || ssoCfg.OIDCClientID != "okta-client-id-123" ||
		ssoCfg.OIDCClientSecret != "" || len(ssoCfg.AdminGroups) != 1 || ssoCfg.AdminGroups[0] != "DNS-Admins" {
		t.Fatalf("restored sso config = %+v", ssoCfg)
	}

	// Re-importing the same backup onto a server that already has an OIDC client secret must preserve it.
	ssoCfg.OIDCClientSecret = "existing-live-secret"
	if err := dst.Store.SetSSOConfig(ssoCfg); err != nil {
		t.Fatalf("SetSSOConfig live secret: %v", err)
	}
	reReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/import?include=sso", bytes.NewReader(exportedBytes))
	reRec := httptest.NewRecorder()
	hDst.ServeHTTP(reRec, reReq)
	if reRec.Code != 200 {
		t.Fatalf("re-import sso status=%d body=%s", reRec.Code, reRec.Body.String())
	}
	afterSSO, _ := dst.Store.SSOConfig()
	if afterSSO.OIDCClientSecret != "existing-live-secret" {
		t.Fatalf("expected existing OIDC client secret to be preserved, got %q", afterSSO.OIDCClientSecret)
	}
}

func TestSelectiveBackupImport(t *testing.T) {
	src := newBackupTestServer(t)

	if err := src.Store.AddList("https://example.com/list.txt"); err != nil {
		t.Fatalf("AddList: %v", err)
	}
	if _, err := src.Store.UpsertRule("blockme.example.com", "deny", true, nil); err != nil {
		t.Fatalf("UpsertRule: %v", err)
	}
	cli, err := src.Store.CreateClient("Unused Device", []string{"10.0.2.88"})
	if err != nil {
		t.Fatalf("CreateClient: %v", err)
	}
	if _, err := src.Store.CreateClientGroup(store.ClientGroup{
		Name:    "Family",
		Color:   "sage",
		Clients: []string{cli.ID},
	}); err != nil {
		t.Fatalf("CreateClientGroup: %v", err)
	}
	if _, err := src.LocalDNS.AddRecord(localdns.Record{Name: "box.lan", Type: "A", Value: "10.0.2.90"}); err != nil {
		t.Fatalf("AddRecord: %v", err)
	}
	if err := src.Store.SetRetainDays(45); err != nil {
		t.Fatalf("SetRetainDays: %v", err)
	}
	if err := src.Store.SetSSOConfig(store.SSOConfig{
		Enabled:         true,
		Provider:        "saml",
		ProviderName:    "Entra ID",
		SAMLIdPEntityID: "https://sts.windows.net/tenant/",
		SAMLIdPSSOURL:   "https://login.microsoftonline.com/tenant/saml2",
		AdminGroups:     []string{"Admins"},
	}); err != nil {
		t.Fatalf("SetSSOConfig: %v", err)
	}

	// Export full backup
	expReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/export", nil)
	expRec := httptest.NewRecorder()
	src.Handler().ServeHTTP(expRec, expReq)
	if expRec.Code != 200 {
		t.Fatalf("export status=%d body=%s", expRec.Code, expRec.Body.String())
	}
	backup := expRec.Body.Bytes()

	// Import ONLY rules and sso into fresh destination
	dst := newBackupTestServer(t)
	impReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/import?include=rules,sso", bytes.NewReader(backup))
	impRec := httptest.NewRecorder()
	dst.Handler().ServeHTTP(impRec, impReq)
	if impRec.Code != 200 {
		t.Fatalf("selective import status=%d body=%s", impRec.Code, impRec.Body.String())
	}
	var res store.ImportResult
	if err := json.Unmarshal(impRec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode selective import result: %v", err)
	}
	if res.Rules.Added != 1 {
		t.Fatalf("expected 1 rule added, got %+v", res.Rules)
	}
	if res.SSO == nil || !res.SSO.Updated || res.SSO.Provider != "saml" {
		t.Fatalf("expected SSO updated, got %+v", res.SSO)
	}
	if res.Lists.Added != 0 || res.Clients.Created != 0 || res.Groups != nil || res.LocalDNS != nil || res.Settings != nil {
		t.Fatalf("unselected sections should not be imported: %+v", res)
	}

	// Verify unselected sections were NOT mutated in store
	if ls, _ := dst.Store.UserLists(); func() bool {
		for _, l := range ls {
			if l.URL == "https://example.com/list.txt" {
				return true
			}
		}
		return false
	}() {
		t.Fatalf("unselected list was imported: %+v", ls)
	}
	if grps, _ := dst.Store.ClientGroups(); len(grps) != 0 {
		t.Fatalf("expected 0 groups, got %+v", grps)
	}
	if recs := dst.LocalDNS.Records(); len(recs) != 0 {
		t.Fatalf("expected 0 local dns records, got %+v", recs)
	}
	if days := dst.Store.RetainDays(30); days != 30 {
		t.Fatalf("expected retain_days unchanged (30), got %d", days)
	}
	ssoCfg, _ := dst.Store.SSOConfig()
	if !ssoCfg.Enabled || ssoCfg.Provider != "saml" || ssoCfg.ProviderName != "Entra ID" {
		t.Fatalf("expected SAML SSO restored, got %+v", ssoCfg)
	}
}
