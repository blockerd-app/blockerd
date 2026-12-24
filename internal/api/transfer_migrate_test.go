package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func makePiHoleTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestImportMigratePiHoleAndAdGuard(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ld, err := localdns.New(st)
	if err != nil {
		t.Fatal(err)
	}
	g, err := store.OpenGravity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	m := blocklist.NewMatcher(g)
	srv := &Server{
		Store:    st,
		Matcher:  m,
		Mgr:      &blocklist.Manager{Store: st, Gravity: g, Matcher: m, Dir: t.TempDir()},
		LocalDNS: ld,
		Cache:    dns.NewCache(100),
		Hub:      NewHub(),
		Token:    "admin-tok",
	}
	h := srv.Handler()

	tarBytes := makePiHoleTarGz(t, map[string]string{
		"adlist.json":     `[{"address":"https://example.org/pihole-list.txt","enabled":1}]`,
		"domainlist.json": `[{"type":0,"domain":"allowed.test","enabled":1},{"type":1,"domain":"blocked.test","enabled":1}]`,
		"custom.list":     "10.0.2.10 nas.home\n",
		"dnsmasq.d/05-pihole-custom-cname.conf": "cname=files.home,nas.home\n",
		"client.json": `[{"ip":"10.0.2.50","comment":"Living Room TV"}]`,
	})

	postRaw := func(url, filename string, payload []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer admin-tok")
		req.Header.Set("X-Filename", filename)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Dry-run preview must NOT mutate store or Local DNS
	rec := postRaw("http://127.0.0.1:8553/api/import/migrate?dry_run=1", "pi-hole-teleporter.tar.gz", tarBytes)
	if rec.Code != http.StatusOK {
		t.Fatalf("dry_run status=%d: %s", rec.Code, rec.Body.String())
	}
	var res MigrateImportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || res.Source != "pihole-v5" || res.Lists.Added != 1 || res.Rules.Added != 2 || res.LocalRecords.Added != 2 || res.Clients.Created != 1 {
		t.Fatalf("unexpected dry_run result: %+v", res)
	}
	if len(ld.Records()) != 0 {
		t.Fatalf("dry_run mutated Local DNS records: %+v", ld.Records())
	}

	// 2. Apply migration -> commits lists, rules, clients, and Local DNS records
	rec = postRaw("http://127.0.0.1:8553/api/import/migrate", "pi-hole-teleporter.tar.gz", tarBytes)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status=%d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.DryRun || res.Lists.Added != 1 || res.Rules.Added != 2 || res.LocalRecords.Added != 2 || res.Clients.Created != 1 {
		t.Fatalf("unexpected apply result: %+v", res)
	}
	if len(ld.Records()) != 2 {
		t.Fatalf("expected 2 persisted Local DNS records, got %+v", ld.Records())
	}

	// 3. Re-importing same file is idempotent (everything existing/unchanged/matched)
	rec = postRaw("http://127.0.0.1:8553/api/import/migrate", "pi-hole-teleporter.tar.gz", tarBytes)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-import status=%d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Lists.Added != 0 || res.Lists.Existing != 1 || res.Rules.Added != 0 || res.Rules.Unchanged != 2 || res.LocalRecords.Added != 0 || res.LocalRecords.Existing != 2 || res.Clients.Matched != 1 {
		t.Fatalf("expected idempotent re-import, got %+v", res)
	}

	// 4. Multipart upload of AdGuardHome.yaml
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, err := mw.CreateFormFile("file", "AdGuardHome.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(`
filters:
  - enabled: true
    url: https://example.org/adguard-filter.txt
user_rules:
  - '||adguard-blocked.test^'
  - '@@||adguard-allowed.test^'
filtering:
  rewrites:
    - domain: printer.lan
      answer: 10.0.2.99
`))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8553/api/import/migrate", &mp)
	req.Header.Set("Authorization", "Bearer admin-tok")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("multipart AdGuard status=%d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Source != "adguard-home" || res.Lists.Added != 1 || res.Rules.Added != 2 || res.LocalRecords.Added != 1 {
		t.Fatalf("unexpected AdGuard import result: %+v", res)
	}
}
