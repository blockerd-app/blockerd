package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/blockerd-app/blockerd/internal/alerts"
	"github.com/blockerd-app/blockerd/internal/store"
)

func TestAlertsCRUDAndTestAPI(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	received := 0
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received++
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	mgr := alerts.NewManager(st, "raspi-400", hookSrv.Client())
	srv := &Server{
		Store:  st,
		Alerts: mgr,
		Hub:    NewHub(),
		Token:  "admin-secret",
		Name:   "raspi-400",
	}
	h := srv.Handler()

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1:8553"+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer admin-secret")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create Slack webhook
	rec := doReq(http.MethodPost, "/api/alerts", `{
		"name": "Homelab Slack",
		"provider": "slack",
		"url": "`+hookSrv.URL+`",
		"enabled": true,
		"events": ["blocklist_error", "upstream_down"]
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/alerts = %d: %s", rec.Code, rec.Body.String())
	}
	var created alerts.Webhook
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("unexpected created webhook: %+v (err=%v)", created, err)
	}

	// 2. Test webhook
	rec = doReq(http.MethodPost, "/api/alerts/"+created.ID+"/test", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/alerts/{id}/test = %d: %s", rec.Code, rec.Body.String())
	}
	var del alerts.Delivery
	if err := json.Unmarshal(rec.Body.Bytes(), &del); err != nil || !del.OK || received != 1 {
		t.Fatalf("expected successful delivery, got %+v received=%d", del, received)
	}

	// 3. List webhooks + deliveries
	rec = doReq(http.MethodGet, "/api/alerts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/alerts = %d", rec.Code)
	}
	var listResp struct {
		Webhooks   []alerts.Webhook  `json:"webhooks"`
		Deliveries []alerts.Delivery `json:"deliveries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || len(listResp.Webhooks) != 1 || len(listResp.Deliveries) != 1 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// 4. Delete webhook
	rec = doReq(http.MethodDelete, "/api/alerts/"+created.ID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/alerts = %d", rec.Code)
	}
}
