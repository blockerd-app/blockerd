package localdns

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func apiServer(t *testing.T) (*httptest.Server, *Local, *memSettings) {
	t.Helper()
	l, st := newLocal(t, nil)
	mux := http.NewServeMux()
	mux.Handle("/api/local-dns/", http.StripPrefix("/api/local-dns", NewAPI(l).Handler()))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, l, st
}

func do(t *testing.T, srv *httptest.Server, method, path, body string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+"/api/local-dns"+path, strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, sb.String(), resp.Header
}

func errMsg(body string) string {
	var e struct{ Error string }
	_ = json.Unmarshal([]byte(body), &e)
	return e.Error
}

func TestAPIRecordLifecycle(t *testing.T) {
	srv, l, st := apiServer(t)

	if code, body, _ := do(t, srv, "GET", "/records", ""); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Errorf("empty list = %d %q (must be [] not null)", code, body)
	}

	code, body, h := do(t, srv, "POST", "/records", `{"name":"NAS.lan.","type":"a","value":"192.168.0.10","comment":"file server"}`)
	if code != 201 || h.Get("Content-Type") != "application/json" {
		t.Fatalf("add = %d %q", code, body)
	}
	var rec Record
	json.Unmarshal([]byte(body), &rec)
	if rec.ID == "" || rec.Name != "nas.lan" || rec.Type != "A" || rec.TTL != 300 || rec.Comment != "file server" {
		t.Errorf("created = %+v", rec)
	}
	if !strings.Contains(st.m[settingsKey], "192.168.0.10") {
		t.Error("the record was not saved")
	}

	_, body, _ = do(t, srv, "GET", "/records", "")
	var list []Record
	json.Unmarshal([]byte(body), &list)
	if len(list) != 1 || list[0].ID != rec.ID {
		t.Errorf("list = %+v", list)
	}

	if code, _, _ := do(t, srv, "DELETE", "/records/"+rec.ID, ""); code != 204 {
		t.Errorf("delete = %d", code)
	}
	if len(l.Records()) != 0 {
		t.Error("record still present")
	}
	if code, body, _ := do(t, srv, "DELETE", "/records/"+rec.ID, ""); code != 404 || errMsg(body) == "" {
		t.Errorf("second delete = %d %q", code, body)
	}
}

func TestAPIAddErrors(t *testing.T) {
	srv, _, _ := apiServer(t)
	do(t, srv, "POST", "/records", `{"name":"a.lan","type":"A","value":"10.0.0.1"}`)

	for _, c := range []struct {
		why, body string
		code      int
		contains  string
	}{
		{"bad name", `{"name":"bad name","type":"A","value":"10.0.0.1"}`, 400, "invalid name"},
		{"bad type", `{"name":"b.lan","type":"MX","value":"10.0.0.1"}`, 400, "type must be"},
		{"bad value", `{"name":"b.lan","type":"A","value":"nope"}`, 400, "not an IPv4"},
		{"duplicate", `{"name":"a.lan","type":"A","value":"10.0.0.1"}`, 409, "already exists"},
		{"cname conflict", `{"name":"a.lan","type":"CNAME","value":"x.lan"}`, 409, "CNAME"},
		{"malformed json", `{"name":`, 400, "invalid JSON"},
		{"unknown field", `{"name":"b.lan","type":"A","value":"10.0.0.1","admin":true}`, 400, "unknown field"},
		{"empty body", ``, 400, "invalid JSON"},
	} {
		code, body, _ := do(t, srv, "POST", "/records", c.body)
		if code != c.code || !strings.Contains(errMsg(body), c.contains) {
			t.Errorf("%s: %d %q, want %d containing %q", c.why, code, body, c.code, c.contains)
		}
	}
}

func TestAPIIgnoresAClientSuppliedID(t *testing.T) {
	srv, l, _ := apiServer(t)
	do(t, srv, "POST", "/records", `{"id":"chosen","name":"a.lan","type":"A","value":"10.0.0.1"}`)
	if id := l.Records()[0].ID; id == "chosen" || id == "" {
		t.Errorf("id = %q: IDs must come from the server", id)
	}
}

func TestAPIBodyLimit(t *testing.T) {
	srv, _, _ := apiServer(t)
	big := `{"name":"a.lan","type":"A","value":"10.0.0.1","comment":"` + strings.Repeat("x", maxBody) + `"}`
	if code, _, _ := do(t, srv, "POST", "/records", big); code != http.StatusRequestEntityTooLarge {
		t.Errorf("code = %d, want 413", code)
	}
}

func TestAPIConfig(t *testing.T) {
	srv, l, _ := apiServer(t)

	code, body, _ := do(t, srv, "GET", "/config", "")
	var c Config
	json.Unmarshal([]byte(body), &c)
	if code != 200 || !reflect.DeepEqual(c, DefaultConfig()) {
		t.Errorf("default config = %d %+v", code, c)
	}

	put := `{"upstream":"192.168.0.1","domains":["LAN","corp.example.com"],"reverse":true,"single_label":false,"mdns":false}`
	code, body, _ = do(t, srv, "PUT", "/config", put)
	json.Unmarshal([]byte(body), &c)
	if code != 200 || c.Upstream != "192.168.0.1:53" || !reflect.DeepEqual(c.Domains, []string{"lan", "corp.example.com"}) || c.SingleLabel || c.MDNS {
		t.Errorf("saved config = %d %+v", code, c)
	}
	if got := l.Config(); !reflect.DeepEqual(got, c) {
		t.Errorf("applied config differs: %+v vs %+v", got, c)
	}

	for _, bad := range []string{
		`{"upstream":"router.lan"}`,
		`{"upstream":"127.0.0.1:53"}`,
		`{"domains":["bad domain"]}`,
	} {
		if code, body, _ := do(t, srv, "PUT", "/config", bad); code != 400 || errMsg(body) == "" {
			t.Errorf("%s: %d %q", bad, code, body)
		}
	}
	if code, _, _ := do(t, srv, "PUT", "/config", `{"bogus":1}`); code != 400 {
		t.Errorf("unknown field: %d", code)
	}
	if l.Config().Upstream != "192.168.0.1:53" {
		t.Error("a rejected update changed the config")
	}
}

func TestAPIRoutingAndMethods(t *testing.T) {
	srv, _, _ := apiServer(t)
	for _, c := range []struct {
		method, path string
		code         int
		allow        string
	}{
		{"PUT", "/records", 405, "GET, POST"},
		{"DELETE", "/records", 405, "GET, POST"},
		{"GET", "/records/abc", 405, "DELETE"},
		{"POST", "/config", 405, "GET, PUT"},
		{"GET", "/nothing", 404, ""},
		{"GET", "/records/a/b", 404, ""},
		{"GET", "/", 404, ""},
	} {
		code, _, h := do(t, srv, c.method, c.path, "")
		if code != c.code || h.Get("Allow") != c.allow {
			t.Errorf("%s %s = %d (Allow %q), want %d (%q)", c.method, c.path, code, h.Get("Allow"), c.code, c.allow)
		}
	}
	// the trailing slash form works too
	if code, _, _ := do(t, srv, "GET", "/records/", ""); code != 200 {
		t.Errorf("trailing slash = %d", code)
	}
}

func TestAPISaveFailureIs500AndLeavesNoRecord(t *testing.T) {
	srv, l, st := apiServer(t)
	st.fail(errBoom)
	code, body, _ := do(t, srv, "POST", "/records", `{"name":"a.lan","type":"A","value":"10.0.0.1"}`)
	if code != 500 || !strings.Contains(errMsg(body), "could not save") {
		t.Errorf("code %d body %q", code, body)
	}
	if len(l.Records()) != 0 {
		t.Error("a record that failed to save is still active")
	}
}

func TestAPIEndToEndRecordIsServed(t *testing.T) {
	srv, l, _ := apiServer(t)
	do(t, srv, "POST", "/records", `{"name":"printer.lan","type":"A","value":"192.168.0.77"}`)
	addr := startUDP(t, front(l))
	r := ask(t, addr, "printer.lan", 1)
	if got := ips(r); !reflect.DeepEqual(got, []string{"192.168.0.77"}) {
		t.Errorf("answer = %v", got)
	}
}
