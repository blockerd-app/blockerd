package api

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func TestEncryptedDNSAndMobileConfigAPI(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	m := blocklist.NewMatcher(nil)
	cache := dns.NewCache(64)
	hDNS := &dns.Handler{Matcher: m, Cache: cache}
	encMgr := &dns.EncryptedManager{Handler: hDNS, DataDir: dir}
	defer encMgr.Shutdown()

	srv := &Server{
		Store:        st,
		Matcher:      m,
		DNS:          hDNS,
		Cache:        cache,
		EncryptedDNS: encMgr,
		Hub:          NewHub(),
		Token:        "admin-secret",
		Name:         "raspi-400",
		DataDir:      dir,
	}
	h := srv.Handler()

	// 1. Generate self-signed cert
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8553/api/encrypted-dns/generate-selfsigned", bytes.NewBufferString(`{"hostname":"raspi-400.local"}`))
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("generate-selfsigned = %d: %s", rec.Code, rec.Body.String())
	}
	var cinfo dns.CertInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &cinfo); err != nil {
		t.Fatal(err)
	}
	if !cinfo.Valid || !cinfo.SelfSigned {
		t.Fatalf("expected valid self-signed cert info, got %+v", cinfo)
	}

	// 2. Enable DoT on ephemeral port via PUT /api/encrypted-dns
	putBody := `{
		"hostname": "raspi-400.local",
		"doh_enabled": false,
		"doh_addr": "127.0.0.1:0",
		"dot_enabled": true,
		"dot_addr": "127.0.0.1:0",
		"cert_mode": "selfsigned"
	}`
	req = httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8553/api/encrypted-dns", bytes.NewBufferString(putBody))
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/encrypted-dns = %d: %s", rec.Code, rec.Body.String())
	}
	var status dns.EncryptedStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.DOTRunning || status.DOHRunning {
		t.Fatalf("expected DoT running and DoH stopped, got %+v", status)
	}
	// Verify persisted to store settings
	rawSaved, err := st.Setting("encrypted_dns")
	if err != nil || !strings.Contains(rawSaved, "raspi-400.local") {
		t.Fatalf("expected encrypted_dns saved in settings, got %q (err=%v)", rawSaved, err)
	}

	// 3. Download Apple .mobileconfig profile with Home Wi-Fi SSID and embedded self-signed cert
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8553/api/encrypted-dns/mobileconfig?protocol=dot&ssids=MyHomeWiFi&include_cert=1", nil)
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET mobileconfig = %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "x-apple-aspen-config") {
		t.Errorf("unexpected Content-Type: %q", ct)
	}
	var parsed any
	if err := xml.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("mobileconfig XML invalid: %v", err)
	}
	body := rec.Body.String()
	for _, want := range []string{"<string>TLS</string>", "<string>raspi-400.local</string>", "<string>MyHomeWiFi</string>", "com.apple.security.root"} {
		if !strings.Contains(body, want) {
			t.Errorf("expected %q in mobileconfig XML", want)
		}
	}
}
