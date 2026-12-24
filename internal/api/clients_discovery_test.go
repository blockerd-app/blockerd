package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/discovery"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/model"
	"github.com/blockerd-app/blockerd/internal/store"
)

func TestClientDiscoveryAPIAndStats(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cid1, err := st.ClientForIP("10.0.2.55")
	if err != nil {
		t.Fatal(err)
	}
	cid2, err := st.ClientForIP("10.0.2.88")
	if err != nil {
		t.Fatal(err)
	}
	// Manually rename cid2 — discovery must NOT overwrite its custom name.
	if err := st.RenameClient(cid2, "Living Room NAS"); err != nil {
		t.Fatal(err)
	}

	// Record queries for cid1 so ClientStats picks it up.
	if err := st.InsertQueries([]model.Query{
		{Time: time.Now(), Domain: "apple.com", QType: "A", Client: "10.0.2.55", Blocked: false, Millis: 1.2},
		{Time: time.Now(), Domain: "ads.example.com", QType: "A", Client: "10.0.2.55", Blocked: true, Millis: 0.2},
	}); err != nil {
		t.Fatal(err)
	}

	ld, err := localdns.New(st)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ld.AddRecord(localdns.Record{Name: "nas.home", Type: "A", Value: "10.0.2.88"}); err != nil {
		t.Fatal(err)
	}

	disc := &discovery.Discoverer{
		Store:    st,
		LocalDNS: ld,
		ReadARP: func(context.Context) map[string]string {
			return map[string]string{
				"10.0.2.55": "a4:83:e7:12:34:56", // Apple
				"10.0.2.88": "00:11:32:aa:bb:cc", // Synology
			}
		},
		ReadHosts: func() map[string]string { return map[string]string{} },
		LookupMDNS: func(_ context.Context, ip string, _ time.Duration) string {
			if ip == "10.0.2.55" {
				return "Prashanth-iPhone.local"
			}
			return ""
		},
		LookupPTR: func(_ context.Context, _, _ string, _ time.Duration) string { return "" },
	}

	m := blocklist.NewMatcher(nil)
	srv := &Server{
		Store:      st,
		Matcher:    m,
		Mgr:        &blocklist.Manager{Store: st, Matcher: m, Dir: t.TempDir()},
		LocalDNS:   ld,
		Discoverer: disc,
		Cache:      dns.NewCache(100),
		Hub:        NewHub(),
		Token:      "secret-admin",
	}
	h := srv.Handler()

	// 1. Trigger full discovery sweep
	req := httptest.NewRequest("POST", "http://127.0.0.1:8553/api/clients/discover", nil)
	req.Header.Set("Authorization", "Bearer secret-admin")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/clients/discover = %d: %s", rec.Code, rec.Body.String())
	}
	var stats discovery.Stats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Checked != 2 || stats.HostnamesFound != 2 || stats.MACsFound != 2 || stats.VendorsFound != 2 || stats.Renamed != 1 {
		t.Fatalf("unexpected discovery stats: %+v", stats)
	}

	// 2. Verify GET /api/clients returns enriched metadata & preserved manual name
	req = httptest.NewRequest("GET", "http://127.0.0.1:8553/api/clients", nil)
	req.Header.Set("Authorization", "Bearer secret-admin")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/clients = %d", rec.Code)
	}
	var clients []store.Client
	if err := json.Unmarshal(rec.Body.Bytes(), &clients); err != nil {
		t.Fatal(err)
	}
	byID := map[string]store.Client{}
	for _, c := range clients {
		byID[c.ID] = c
	}
	c1 := byID[cid1]
	if c1.Name != "Prashanth-iPhone" || c1.Hostname != "Prashanth-iPhone.local" || c1.MAC != "a4:83:e7:12:34:56" || c1.Vendor != "Apple" || c1.DeviceType != "phone" {
		t.Errorf("unexpected enriched c1: %+v", c1)
	}
	c2 := byID[cid2]
	if c2.Name != "Living Room NAS" || c2.Hostname != "nas.home" || c2.MAC != "00:11:32:aa:bb:cc" || c2.Vendor != "Synology" || c2.DeviceType != "server" {
		t.Errorf("unexpected enriched c2: %+v", c2)
	}

	// 3. Verify GET /api/stats/clients includes discovered name, vendor & device_type
	req = httptest.NewRequest("GET", "http://127.0.0.1:8553/api/stats/clients?hours=24", nil)
	req.Header.Set("Authorization", "Bearer secret-admin")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/stats/clients = %d", rec.Code)
	}
	var cstats []store.ClientStat
	if err := json.Unmarshal(rec.Body.Bytes(), &cstats); err != nil {
		t.Fatal(err)
	}
	if len(cstats) != 1 || cstats[0].Name != "Prashanth-iPhone" || cstats[0].Vendor != "Apple" || cstats[0].DeviceType != "phone" {
		t.Fatalf("unexpected client stats: %+v", cstats)
	}

	// 4. Single-client probe for unknown ID -> 404
	req = httptest.NewRequest("POST", "http://127.0.0.1:8553/api/clients/discover", bytes.NewBufferString(`{"client_id":"nonexistent"}`))
	req.Header.Set("Authorization", "Bearer secret-admin")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown client_id, got %d", rec.Code)
	}
}
