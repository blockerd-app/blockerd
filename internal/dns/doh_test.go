package dns

import (
	"bytes"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	mdns "github.com/miekg/dns"
)

func newTestDoHHandler(t *testing.T, blocked map[string]bool) *DoHHandler {
	t.Helper()
	pool := NewWorkerPool(2, 50)
	t.Cleanup(pool.Close)
	h := &Handler{
		Matcher:    &mockMatcher{blocked: blocked},
		Cache:      NewCache(100),
		WorkerPool: pool,
	}
	return &DoHHandler{Inner: h}
}

func packQuery(t *testing.T, name string) []byte {
	t.Helper()
	req := new(mdns.Msg)
	req.SetQuestion(name, mdns.TypeA)
	wire, err := req.Pack()
	if err != nil {
		t.Fatalf("pack query: %v", err)
	}
	return wire
}

func TestDoHHandlerPOST(t *testing.T) {
	doh := newTestDoHHandler(t, map[string]bool{"ads.example.com": true})
	srv := httptest.NewServer(doh)
	defer srv.Close()

	wire := packQuery(t, "ads.example.com.")
	resp, err := http.Post(srv.URL+"/dns-query", "application/dns-message", bytes.NewReader(wire))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/dns-message" {
		t.Fatalf("unexpected content-type %q", ct)
	}

	body := make([]byte, 512)
	n, _ := resp.Body.Read(body)
	m := new(mdns.Msg)
	if err := m.Unpack(body[:n]); err != nil {
		t.Fatalf("unpack response: %v", err)
	}
	if len(m.Answer) == 0 {
		t.Fatal("expected sinkhole answer for blocked domain")
	}
	a, ok := m.Answer[0].(*mdns.A)
	if !ok || !a.A.Equal(net.IPv4zero) {
		t.Fatalf("expected 0.0.0.0 sinkhole IP, got %v", m.Answer[0])
	}
}

func TestDoHHandlerGET(t *testing.T) {
	doh := newTestDoHHandler(t, map[string]bool{"ads.example.com": true})
	srv := httptest.NewServer(doh)
	defer srv.Close()

	wire := packQuery(t, "ads.example.com.")
	q := base64.RawURLEncoding.EncodeToString(wire)
	resp, err := http.Get(srv.URL + "/dns-query?dns=" + q)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	body := make([]byte, 512)
	n, _ := resp.Body.Read(body)
	m := new(mdns.Msg)
	if err := m.Unpack(body[:n]); err != nil {
		t.Fatalf("unpack response: %v", err)
	}
	if len(m.Answer) == 0 {
		t.Fatal("expected sinkhole answer for blocked domain")
	}
}

func TestDoHHandlerMethodNotAllowed(t *testing.T) {
	doh := newTestDoHHandler(t, nil)
	srv := httptest.NewServer(doh)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/dns-query", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", resp.StatusCode)
	}
}

func TestDoHHandlerBadBody(t *testing.T) {
	doh := newTestDoHHandler(t, nil)
	srv := httptest.NewServer(doh)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/dns-query", "application/dns-message", bytes.NewReader([]byte("not dns")))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

func TestDoHClientAddrNotUDP(t *testing.T) {
	addr := dohClientAddr(&http.Request{RemoteAddr: "192.168.1.50:12345"}, false)
	if _, isUDP := addr.(*net.UDPAddr); isUDP {
		t.Fatal("doh client addr must never be a *net.UDPAddr, or reply() would wrongly truncate")
	}
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		t.Fatalf("expected *net.TCPAddr, got %T", addr)
	}
	if tcp.IP.String() != "192.168.1.50" || tcp.Port != 12345 {
		t.Fatalf("unexpected parsed addr: %+v", tcp)
	}
}

func TestDoHClientAddrTrustedXFF(t *testing.T) {
	req := &http.Request{RemoteAddr: "10.0.0.1:9999", Header: http.Header{"X-Forwarded-For": []string{"203.0.113.5:1234, 10.0.0.1"}}}
	addr := dohClientAddr(req, true)
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || tcp.IP.String() != "203.0.113.5" {
		t.Fatalf("expected XFF-derived addr 203.0.113.5, got %+v", addr)
	}
}
