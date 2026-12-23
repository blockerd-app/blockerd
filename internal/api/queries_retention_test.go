package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

func TestQueryLogClearAndRetentionAPI(t *testing.T) {
	_, st, _, _ := testUpstreamsServer(t, nil)
	s := &Server{
		Store:             st,
		Token:             adminTok,
		DefaultRetainDays: 30,
		Mode:              "server",
	}
	h := s.Handler()

	now := time.Now()
	seed := []model.Query{
		{Time: now.Add(-45 * 24 * time.Hour), Domain: "very-old.example", QType: "A", Client: "10.0.0.1"},
		{Time: now.Add(-10 * 24 * time.Hour), Domain: "ten-days.example", QType: "A", Client: "10.0.0.1"},
		{Time: now.Add(-2 * 24 * time.Hour), Domain: "two-days.example", QType: "A", Client: "10.0.0.1"},
		{Time: now.Add(-1 * time.Hour), Domain: "fresh.example", QType: "A", Client: "10.0.0.1"},
	}
	if err := st.InsertQueries(seed); err != nil {
		t.Fatal(err)
	}

	// GET retention default
	w := call(h, "127.0.0.1", "GET", "/api/queries/retention", adminTok, "")
	if w.Code != 200 {
		t.Fatalf("GET retention = %d: %s", w.Code, w.Body.String())
	}
	var ret struct {
		RetainDays  int   `json:"retain_days"`
		DefaultDays int   `json:"default_days"`
		Deleted     int64 `json:"deleted"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &ret); err != nil || ret.RetainDays != 30 {
		t.Fatalf("retention = %+v (err=%v), want 30", ret, err)
	}

	// PUT retention = 7 days with prune_now=true deletes 45d and 10d rows (2 rows)
	w = call(h, "127.0.0.1", "PUT", "/api/queries/retention", adminTok, `{"retain_days":7,"prune_now":true}`)
	if w.Code != 200 {
		t.Fatalf("PUT retention = %d: %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &ret)
	if ret.RetainDays != 7 || ret.Deleted != 2 {
		t.Fatalf("PUT retention resp = %+v, want retain_days=7 deleted=2", ret)
	}

	// DELETE older_than_days=1 removes 2-day row (1 row), leaving fresh.example
	w = call(h, "127.0.0.1", "DELETE", "/api/queries?older_than_days=1", adminTok, "")
	if w.Code != 200 {
		t.Fatalf("DELETE older_than_days=1 = %d: %s", w.Code, w.Body.String())
	}
	var delResp struct {
		Deleted int64 `json:"deleted"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &delResp)
	if delResp.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", delResp.Deleted)
	}

	// DELETE before=<future date> or scope=all clears remaining row
	w = call(h, "127.0.0.1", "DELETE", "/api/queries?scope=all", adminTok, "")
	if w.Code != 200 {
		t.Fatalf("DELETE scope=all = %d: %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &delResp)
	if delResp.Deleted != 1 {
		t.Fatalf("scope=all deleted = %d, want 1", delResp.Deleted)
	}

	// Missing / invalid params return 400
	if c := call(h, "127.0.0.1", "DELETE", "/api/queries", adminTok, "").Code; c != 400 {
		t.Errorf("DELETE without params = %d, want 400", c)
	}
	if c := call(h, "127.0.0.1", "DELETE", "/api/queries?before=not-a-date", adminTok, "").Code; c != 400 {
		t.Errorf("DELETE bad date = %d, want 400", c)
	}
	// Unauthenticated request rejected
	if c := call(h, "10.0.0.9", "DELETE", "/api/queries?scope=all", "", "").Code; c != 401 {
		t.Errorf("unauth DELETE = %d, want 401", c)
	}
}
