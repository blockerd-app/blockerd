package dns

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/model"
)

type stubMatcher struct {
	blocked map[string]bool
}

func (m stubMatcher) Check(domain, _ string) bool { return m.blocked[domain] }

type captureWriter struct {
	remote net.Addr
	msg    *mdns.Msg
}

func (w *captureWriter) LocalAddr() net.Addr       { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5300} }
func (w *captureWriter) RemoteAddr() net.Addr      { return w.remote }
func (w *captureWriter) WriteMsg(m *mdns.Msg) error { w.msg = m; return nil }
func (w *captureWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *captureWriter) Close() error              { return nil }
func (w *captureWriter) TsigStatus() error         { return nil }
func (w *captureWriter) TsigTimersOnly(bool)       {}
func (w *captureWriter) Hijack()                   {}

func TestNormalizeRemoteDNS(t *testing.T) {
	good := map[string]string{
		"":                                     "",
		"   ":                                  "",
		"192.168.1.50":                         "192.168.1.50:53",
		"192.168.1.50:5353":                    "192.168.1.50:5353",
		"[fd00::50]:53":                        "[fd00::50]:53",
		"https://dns.example.com/dns-query":    "https://dns.example.com/dns-query",
	}
	for in, want := range good {
		got, err := NormalizeRemoteDNS(in)
		if err != nil || got != want {
			t.Errorf("NormalizeRemoteDNS(%q) = %q, %v; want %q, nil", in, got, err, want)
		}
	}

	bad := []string{
		"127.0.0.1",
		"127.0.0.1:53",
		"127.0.0.1:5300",
		"::1",
		"[::1]:53",
		"localhost",
		"localhost:53",
		"http://127.0.0.1:8080/dns-query",
		"https://localhost/dns-query",
		"192.168.1.50:0",
		"192.168.1.50:99999",
		"bad host:53",
	}
	for _, in := range bad {
		if got, err := NormalizeRemoteDNS(in); err == nil {
			t.Errorf("NormalizeRemoteDNS(%q) = %q, want error", in, got)
		}
	}
}

func TestHandlerRemoteDNSForwardingAndFallback(t *testing.T) {
	remoteAddr, remoteHits := delayedResolver(t, "10.0.0.99", 0)
	localUpAddr, localUpHits := delayedResolver(t, "1.1.1.1", 0)
	deadRemoteAddr, _ := fakeResolver(t, "", fakeDrop)

	var logged atomic.Int32
	h := &Handler{
		Matcher:   stubMatcher{blocked: map[string]bool{"blocked.example": true}},
		Upstreams: []string{localUpAddr},
		Cache:     NewCache(100),
		OnQuery: func(model.Query) {
			logged.Add(1)
		},
	}
	t.Cleanup(func() { _ = h.Close() })

	ask := func(name string) *mdns.Msg {
		req := new(mdns.Msg)
		req.SetQuestion(mdns.Fqdn(name), mdns.TypeA)
		w := &captureWriter{remote: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 55555}}
		h.ServeDNS(w, req)
		return w.msg
	}

	// Enable remote forwarding: local Matcher, local Cache, and local OnQuery are bypassed.
	h.SetRemoteDNS(remoteAddr)
	for i := 0; i < 2; i++ {
		resp := ask("blocked.example")
		if resp == nil || len(resp.Answer) != 1 {
			t.Fatalf("remote query %d: unexpected resp %v", i, resp)
		}
		a, ok := resp.Answer[0].(*mdns.A)
		if !ok || !a.A.Equal(net.ParseIP("10.0.0.99")) {
			t.Fatalf("remote query %d: answer = %v, want 10.0.0.99", i, resp.Answer[0])
		}
	}
	if remoteHits.Load() != 2 {
		t.Fatalf("remoteHits = %d, want 2 (local cache must be bypassed)", remoteHits.Load())
	}
	if localUpHits.Load() != 0 {
		t.Fatalf("localUpHits = %d, want 0", localUpHits.Load())
	}
	time.Sleep(30 * time.Millisecond)
	if logged.Load() != 0 {
		t.Fatalf("local OnQuery logged = %d, want 0 while forwarding to remote", logged.Load())
	}

	// Unreachable remote server falls back gracefully to local upstreams instead of breaking DNS.
	h.SetRemoteDNS(deadRemoteAddr)
	resp := ask("example.com")
	if resp == nil || len(resp.Answer) != 1 {
		t.Fatalf("fallback query: unexpected resp %v", resp)
	}
	if a, ok := resp.Answer[0].(*mdns.A); !ok || !a.A.Equal(net.ParseIP("1.1.1.1")) {
		t.Fatalf("fallback answer = %v, want 1.1.1.1", resp.Answer[0])
	}
	if localUpHits.Load() != 1 {
		t.Fatalf("localUpHits after fallback = %d, want 1", localUpHits.Load())
	}

	// Disabling remote forwarding resumes local Matcher blocking and local logging.
	h.SetRemoteDNS("")
	resp = ask("blocked.example")
	if resp == nil || len(resp.Answer) != 1 {
		t.Fatalf("local query after disable: unexpected resp %v", resp)
	}
	if a, ok := resp.Answer[0].(*mdns.A); !ok || !a.A.Equal(net.IPv4zero) {
		t.Fatalf("local blocked answer = %v, want 0.0.0.0", resp.Answer[0])
	}
	deadline := time.Now().Add(time.Second)
	for logged.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if logged.Load() != 1 {
		t.Fatalf("local OnQuery logged after disable = %d, want 1", logged.Load())
	}
}
