package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
	"github.com/blockerd-app/blockerd/internal/store"
)

func TestAdminClientManagementOfflineOnlinePauseRulesCategories(t *testing.T) {
	h, st := testModeServer(t, "server")

	// 1. Admin creates an offline client pre-assigned to an IP.
	rec := call(h, "10.0.0.1", http.MethodPost, "/api/clients", adminTok, `{"name":"Kids iPad","ips":["10.0.0.88"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/clients = %d %s", rec.Code, rec.Body)
	}
	var created store.Client
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Name != "Kids iPad" || len(created.IPs) != 1 || created.IPs[0] != "10.0.0.88" {
		t.Fatalf("unexpected created client: %+v", created)
	}

	// Also add an online client (recently seen via DNS).
	onlineID, err := st.ClientForIP("10.0.0.99")
	if err != nil {
		t.Fatal(err)
	}

	// 2. GET /api/clients reports online vs offline accurately.
	rec = call(h, "10.0.0.1", http.MethodGet, "/api/clients", adminTok, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/clients = %d %s", rec.Code, rec.Body)
	}
	var list []store.Client
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	byID := map[string]store.Client{}
	for _, c := range list {
		byID[c.ID] = c
	}
	if byID[created.ID].Online {
		t.Fatalf("expected newly created client to be offline, got %+v", byID[created.ID])
	}
	if !byID[onlineID].Online {
		t.Fatalf("expected recently-seen client to be online, got %+v", byID[onlineID])
	}

	// 3. Admin pauses and resumes filtering for a specific client (even while offline).
	rec = call(h, "10.0.0.1", http.MethodPut, "/api/clients/"+created.ID+"/blocking", adminTok, `{"enabled":false,"seconds":300}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/clients/{id}/blocking pause = %d %s", rec.Code, rec.Body)
	}
	rec = call(h, "10.0.0.1", http.MethodGet, "/api/clients", adminTok, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	for _, c := range list {
		if c.ID == created.ID && (!c.Paused || c.PauseUntil == 0) {
			t.Fatalf("expected client paused with timer, got %+v", c)
		}
		if c.ID == onlineID && c.Paused {
			t.Fatalf("expected other client not paused, got %+v", c)
		}
	}

	rec = call(h, "10.0.0.1", http.MethodPut, "/api/clients/"+created.ID+"/blocking", adminTok, `{"enabled":true,"seconds":0}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/clients/{id}/blocking resume = %d %s", rec.Code, rec.Body)
	}

	// 4. Admin enables a category exclusively for the offline client (global: false).
	rec = call(h, "10.0.0.1", http.MethodPut, "/api/categories/gaming", adminTok,
		`{"enabled":true,"global":false,"clients":["`+created.ID+`"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/categories/gaming = %d %s", rec.Code, rec.Body)
	}
	var cat CategoryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	if !cat.Enabled || cat.Global || len(cat.Clients) != 1 || cat.Clients[0] != created.ID {
		t.Fatalf("expected gaming enabled only for %s, got %+v", created.ID, cat)
	}

	// 5. Admin adds and removes a rule specifically for that client.
	rec = call(h, "10.0.0.1", http.MethodPost, "/api/rules", adminTok,
		`{"domain":"tiktok.com","kind":"deny","scope":"clients","clients":["`+created.ID+`"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/rules = %d %s", rec.Code, rec.Body)
	}
	var added struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &added); err != nil || added.ID == 0 {
		t.Fatalf("unexpected rule id response: %s", rec.Body)
	}
	rec = call(h, "10.0.0.1", http.MethodDelete, "/api/rules/"+strconv.FormatInt(added.ID, 10), adminTok, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/rules = %d %s", rec.Code, rec.Body)
	}
}

func TestQueryLogFilterByClient(t *testing.T) {
	h, st := testModeServer(t, "server")

	mac, err := st.CreateClient("Office Mac", []string{"10.0.2.50", "10.0.2.51"})
	if err != nil {
		t.Fatal(err)
	}
	tv, err := st.CreateClient("Apple TV", []string{"10.0.2.60"})
	if err != nil {
		t.Fatal(err)
	}
	tvTok, err := st.IssueToken(tv.ID)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	if err := st.InsertQueries([]model.Query{
		{Time: now, Domain: "ads.example.com", QType: "A", Client: "10.0.2.50", Blocked: true},
		{Time: now, Domain: "github.com", QType: "A", Client: "10.0.2.51", Blocked: false},
		{Time: now, Domain: "netflix.com", QType: "A", Client: "10.0.2.60", Blocked: false},
		{Time: now, Domain: "iot.example.org", QType: "A", Client: "10.0.2.99", Blocked: false},
	}); err != nil {
		t.Fatal(err)
	}

	type pageResp struct {
		Rows  []model.Query `json:"rows"`
		Total int           `json:"total"`
	}
	fetch := func(tok, qs string) pageResp {
		t.Helper()
		rec := call(h, "10.0.2.1", http.MethodGet, "/api/queries?"+qs, tok, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/queries?%s = %d %s", qs, rec.Code, rec.Body)
		}
		var out pageResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 1. Admin filters by multi-IP client ID -> returns both IPs' queries.
	res := fetch(adminTok, "client="+url.QueryEscape(mac.ID))
	if res.Total != 2 || len(res.Rows) != 2 {
		t.Fatalf("filter by client ID: got total=%d rows=%d, want 2", res.Total, len(res.Rows))
	}

	// 2. Admin filters by client display name (case-insensitive) + blocked=1.
	res = fetch(adminTok, "client="+url.QueryEscape("office mac")+"&blocked=1")
	if res.Total != 1 || res.Rows[0].Domain != "ads.example.com" {
		t.Fatalf("filter by client name+blocked: got %+v", res)
	}

	// 3. Admin filters by raw unconfigured IP address.
	res = fetch(adminTok, "client=10.0.2.99")
	if res.Total != 1 || res.Rows[0].Domain != "iot.example.org" {
		t.Fatalf("filter by raw IP: got %+v", res)
	}

	// 4. Client token attempting ?client=<other> remains strictly isolated to its own queries.
	res = fetch(tvTok, "client="+url.QueryEscape(mac.ID))
	if res.Total != 1 || res.Rows[0].Domain != "netflix.com" {
		t.Fatalf("client token must ignore ?client override: got %+v", res)
	}
}
