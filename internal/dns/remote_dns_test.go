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

func TestHandlerRemoteDNSVPNLoopbackFallback(t *testing.T) {
	// Mock remote BlockerD server: returns NXDOMAIN for unknown corporate host,
	// returns 0.0.0.0 for blocked ad, and returns 93.184.216.34 for public host.
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	remoteAddr := pc.LocalAddr().String()
	var remoteHits atomic.Int32
	remoteSrv := &mdns.Server{
		PacketConn: pc,
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			remoteHits.Add(1)
			m := new(mdns.Msg)
			m.SetReply(r)
			q := r.Question[0]
			switch q.Name {
			case "internal.corp.":
				m.SetRcode(r, mdns.RcodeNameError)
			case "ad.tracker.":
				m.Answer = []mdns.RR{&mdns.A{Hdr: mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60}, A: net.IPv4zero}}
			case "public.example.":
				m.Answer = []mdns.RR{&mdns.A{Hdr: mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60}, A: net.ParseIP("93.184.216.34")}}
			default:
				m.SetRcode(r, mdns.RcodeNameError)
			}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = remoteSrv.ActivateAndServe() }()
	t.Cleanup(func() { _ = remoteSrv.Shutdown() })

	// Mock corporate VPN DNS stub on 127.0.0.5:<ephemeral> (or skip if OS disallows binding 127.0.0.5)
	vpnPC, err := net.ListenPacket("udp", "127.0.0.5:0")
	if err != nil {
		// On machines without 127.0.0.5 configured on lo0, verify pure predicate directly and skip socket test.
		if !isVPNLoopbackServer("127.0.0.5:53") || isVPNLoopbackServer("127.0.0.1:53") || isVPNLoopbackServer("10.0.2.131:53") {
			t.Fatal("isVPNLoopbackServer predicate failed")
		}
		t.Skipf("127.0.0.5 not bound on lo0: %v", err)
	}
	vpnAddr := vpnPC.LocalAddr().String()
	var vpnHits atomic.Int32
	var vpnSrcPort atomic.Int32
	vpnSrv := &mdns.Server{
		PacketConn: vpnPC,
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			vpnHits.Add(1)
			if ua, ok := w.RemoteAddr().(*net.UDPAddr); ok {
				vpnSrcPort.Store(int32(ua.Port))
			}
			m := new(mdns.Msg)
			m.SetReply(r)
			q := r.Question[0]
			if q.Name == "internal.corp." {
				m.Answer = []mdns.RR{&mdns.A{Hdr: mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60}, A: net.ParseIP("10.200.1.42")}}
			} else {
				m.SetRcode(r, mdns.RcodeNameError)
			}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = vpnSrv.ActivateAndServe() }()
	t.Cleanup(func() { _ = vpnSrv.Shutdown() })

	// Also verify a non-loopback secondary DHCP server is NEVER queried on NXDOMAIN in remote mode.
	dhcpAddr, dhcpHits := delayedResolver(t, "10.0.0.222", 0)

	h := &Handler{
		Matcher:   stubMatcher{},
		Upstreams: []string{dhcpAddr},
		Cache:     NewCache(100),
		SystemDNS: func() []string { return []string{"127.0.0.1:53", vpnAddr, dhcpAddr} },
	}
	h.SetRemoteDNS(remoteAddr)
	t.Cleanup(func() { _ = h.Close() })

	ask := func(name string, qt uint16) *mdns.Msg {
		req := new(mdns.Msg)
		req.SetQuestion(mdns.Fqdn(name), qt)
		w := &captureWriter{remote: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 55555}}
		h.ServeDNS(w, req)
		return w.msg
	}

	// 1. Public domain answered by remote -> VPN stub NOT queried (0 overhead).
	resp := ask("public.example", mdns.TypeA)
	if resp == nil || len(resp.Answer) != 1 || !resp.Answer[0].(*mdns.A).A.Equal(net.ParseIP("93.184.216.34")) {
		t.Fatalf("public.example = %v", resp)
	}
	if vpnHits.Load() != 0 {
		t.Fatalf("vpnHits after public query = %d, want 0", vpnHits.Load())
	}

	// 2. Blocked ad returns 0.0.0.0 from remote -> VPN stub NOT queried (no ad leak!).
	resp = ask("ad.tracker", mdns.TypeA)
	if resp == nil || len(resp.Answer) != 1 || !resp.Answer[0].(*mdns.A).A.Equal(net.IPv4zero) {
		t.Fatalf("ad.tracker = %v", resp)
	}
	if vpnHits.Load() != 0 {
		t.Fatalf("vpnHits after blocked query = %d, want 0", vpnHits.Load())
	}

	// 3. Unlisted internal corporate host -> remote NXDOMAIN -> falls back to 127.0.0.5 VPN stub!
	resp = ask("internal.corp", mdns.TypeA)
	if resp == nil || len(resp.Answer) != 1 || !resp.Answer[0].(*mdns.A).A.Equal(net.ParseIP("10.200.1.42")) {
		t.Fatalf("internal.corp = %v, want 10.200.1.42 via VPN stub", resp)
	}
	if vpnHits.Load() != 1 {
		t.Fatalf("vpnHits after internal.corp = %d, want 1", vpnHits.Load())
	}
	if sp := vpnSrcPort.Load(); sp < vpnBypassPortStart || sp >= vpnBypassPortStart+vpnBypassPortCount {
		t.Fatalf("vpn stub saw source port %d, want [%d, %d) for PF bypass", sp, vpnBypassPortStart, vpnBypassPortStart+vpnBypassPortCount)
	}
	if dhcpHits.Load() != 0 {
		t.Fatalf("dhcpHits = %d, want 0 (must not leak NXDOMAIN to non-loopback DHCP servers)", dhcpHits.Load())
	}
}
