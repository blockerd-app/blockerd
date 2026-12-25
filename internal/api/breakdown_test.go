package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

func TestQueryBreakdownEndpoint(t *testing.T) {
	_, st, _, _ := testUpstreamsServer(t, nil)
	s := &Server{
		Store: st,
		Token: adminTok,
		Mode:  "server",
	}
	h := s.Handler()
	tok := adminTok
	now := time.Now()

	samples := []model.Query{
		{Time: now, Domain: "ads.example.com", QType: "A", Client: "10.0.2.10", Blocked: true},
		{Time: now, Domain: "api.ring.com", QType: "HTTPS", Client: "10.0.2.10", Cached: true},
		{Time: now, Domain: "github.com", QType: "A", Client: "10.0.2.10", Upstream: "https://cloudflare-dns.com/dns-query"},
		{Time: now, Domain: "printer.local", QType: "PTR", Client: "10.0.2.20", Upstream: "mdns"},
		{Time: now, Domain: "nas.home.arpa", QType: "AAAA", Client: "10.0.2.20", Upstream: "local-record"},
	}
	if err := st.InsertQueries(samples); err != nil {
		t.Fatalf("InsertQueries: %v", err)
	}

	rec := call(h, "127.0.0.1", http.MethodGet, "/api/queries/breakdown?hours=24", tok, "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/queries/breakdown = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Total    int64 `json:"total"`
		Hours    int   `json:"hours"`
		Outcomes []struct {
			Name  string `json:"name"`
			Count int64  `json:"count"`
		} `json:"outcomes"`
		QTypes []struct {
			Name  string `json:"name"`
			Count int64  `json:"count"`
		} `json:"qtypes"`
		Upstreams []struct {
			Name  string `json:"name"`
			Count int64  `json:"count"`
		} `json:"upstreams"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Total != 5 || body.Hours != 24 {
		t.Fatalf("unexpected total/hours: %+v", body)
	}
	outMap := map[string]int64{}
	for _, o := range body.Outcomes {
		outMap[o.Name] = o.Count
	}
	if outMap["Blocked"] != 1 || outMap["Cached"] != 1 || outMap["Forwarded"] != 1 || outMap["Local DNS"] != 2 {
		t.Fatalf("unexpected outcomes: %+v", outMap)
	}

	// Client filter should restrict breakdown to 10.0.2.10 only (3 queries).
	rec2 := call(h, "127.0.0.1", http.MethodGet, "/api/queries/breakdown?hours=24&client=10.0.2.10", tok, "")
	if rec2.Code != 200 {
		t.Fatalf("client breakdown = %d %s", rec2.Code, rec2.Body.String())
	}
	body.Total = 0
	if err := json.Unmarshal(rec2.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode client breakdown: %v", err)
	}
	if body.Total != 3 {
		t.Fatalf("expected 3 queries for 10.0.2.10, got %d", body.Total)
	}
}
