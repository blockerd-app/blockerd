package dns

import (
	"net/http"
	"net/http/httptest"
	"testing"

	mdns "github.com/miekg/dns"
)

// dohUpstreamServer answers every RFC 8484 POST with a canned A-record response
// for whatever question it received.
func dohUpstreamServer(t *testing.T, ip string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 512)
		n, _ := r.Body.Read(body)
		req := new(mdns.Msg)
		if err := req.Unpack(body[:n]); err != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		resp := new(mdns.Msg)
		resp.SetReply(req)
		rr, _ := mdns.NewRR(req.Question[0].Name + " 300 IN A " + ip)
		resp.Answer = append(resp.Answer, rr)
		wire, _ := resp.Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(wire)
	}))
}

func TestHandlerForwardDoHUpstream(t *testing.T) {
	srv := dohUpstreamServer(t, "203.0.113.9")
	defer srv.Close()

	pool := NewWorkerPool(2, 50)
	defer pool.Close()
	h := &Handler{
		Matcher:    &mockMatcher{blocked: map[string]bool{}},
		Cache:      NewCache(100),
		WorkerPool: pool,
		Upstreams:  []string{srv.URL},
	}

	req := new(mdns.Msg)
	req.SetQuestion("example.com.", mdns.TypeA)
	resp, up := h.forward(req)
	if resp == nil || len(resp.Answer) == 0 {
		t.Fatalf("expected forwarded answer, got %v", resp)
	}
	if up != srv.URL {
		t.Fatalf("expected upstream %q, got %q", srv.URL, up)
	}
	a, ok := resp.Answer[0].(*mdns.A)
	if !ok || a.A.String() != "203.0.113.9" {
		t.Fatalf("unexpected answer: %v", resp.Answer[0])
	}
}

func TestAskDoHUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	h := &Handler{}
	req := new(mdns.Msg)
	req.SetQuestion("example.com.", mdns.TypeA)
	if resp := h.ask(req, srv.URL); resp != nil {
		t.Fatalf("expected nil resp on non-200, got %v", resp)
	}
}

func TestIsDoHUpstream(t *testing.T) {
	cases := map[string]bool{
		"https://dns.quad9.net/dns-query": true,
		"http://127.0.0.1:8080/dns-query": true,
		"1.1.1.1:53":                      false,
		"9.9.9.9:53":                      false,
	}
	for up, want := range cases {
		if got := IsDoHUpstream(up); got != want {
			t.Errorf("IsDoHUpstream(%q) = %v, want %v", up, got, want)
		}
	}
}
