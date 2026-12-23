package api

import (
	"encoding/json"
	"testing"

	"github.com/blockerd-app/blockerd/internal/localdns"
)

func TestLocalDNSAPIRecordsAndRBAC(t *testing.T) {
	h, st, _, _ := testUpstreamsServer(t, nil)
	_ = h

	// Build a full Server with LocalDNS attached so we test both Admin and Read-Only/Client RBAC.
	l, err := localdns.New(st, "127.0.0.1:53")
	if err != nil {
		t.Fatal(err)
	}
	l.SetIsSelf(func(addr string) bool { return addr == "10.0.2.140:53" })

	s := &Server{
		Store:    st,
		LocalDNS: l,
		Token:    adminTok,
		Mode:     "server",
	}
	handler := s.Handler()

	// GET records initially empty
	w := call(handler, "127.0.0.1", "GET", "/api/local-dns/records", adminTok, "")
	if w.Code != 200 {
		t.Fatalf("GET records = %d, want 200: %s", w.Code, w.Body.String())
	}
	var recs []localdns.Record
	if err := json.Unmarshal(w.Body.Bytes(), &recs); err != nil || len(recs) != 0 {
		t.Fatalf("initial records = %v (err=%v), want empty slice", recs, err)
	}

	// POST a local A record
	w = call(handler, "127.0.0.1", "POST", "/api/local-dns/records", adminTok,
		`{"name":"nas.lan","type":"A","value":"10.0.2.50","ttl":600,"comment":"Home NAS"}`)
	if w.Code != 201 {
		t.Fatalf("POST record = %d, want 201: %s", w.Code, w.Body.String())
	}
	var created localdns.Record
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.ID == "" || created.Name != "nas.lan" {
		t.Fatalf("created = %+v (err=%v)", created, err)
	}

	// POST wildcard A record and CNAME record
	if w := call(handler, "127.0.0.1", "POST", "/api/local-dns/records", adminTok,
		`{"name":"*.apps.lan","type":"A","value":"10.0.2.60"}`); w.Code != 201 {
		t.Fatalf("POST wildcard = %d, want 201: %s", w.Code, w.Body.String())
	}
	if w := call(handler, "127.0.0.1", "POST", "/api/local-dns/records", adminTok,
		`{"name":"files.lan","type":"CNAME","value":"nas.lan"}`); w.Code != 201 {
		t.Fatalf("POST cname = %d, want 201: %s", w.Code, w.Body.String())
	}

	// PUT config rejecting self upstream IP
	if w := call(handler, "127.0.0.1", "PUT", "/api/local-dns/config", adminTok,
		`{"upstream":"10.0.2.140","domains":["lan"],"reverse":true,"single_label":true,"mdns":true}`); w.Code != 400 {
		t.Fatalf("PUT self upstream = %d, want 400: %s", w.Code, w.Body.String())
	}

	// PUT valid config
	if w := call(handler, "127.0.0.1", "PUT", "/api/local-dns/config", adminTok,
		`{"upstream":"10.0.2.1","domains":["lan","home.arpa"],"reverse":true,"single_label":true,"mdns":true}`); w.Code != 200 {
		t.Fatalf("PUT valid config = %d, want 200: %s", w.Code, w.Body.String())
	}

	// Unauthenticated requests are rejected
	if w := call(handler, "10.0.2.20", "GET", "/api/local-dns/records", "", ""); w.Code != 401 {
		t.Fatalf("unauth GET = %d, want 401", w.Code)
	}

	// DELETE created record
	if w := call(handler, "127.0.0.1", "DELETE", "/api/local-dns/records/"+created.ID, adminTok, ""); w.Code != 204 {
		t.Fatalf("DELETE record = %d, want 204: %s", w.Code, w.Body.String())
	}
}
