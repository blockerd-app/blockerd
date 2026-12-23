package dns

import (
	"net"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

func TestNormalizeUpstreams(t *testing.T) {
	good := map[string]string{
		"1.1.1.1":                              "1.1.1.1:53",
		" 9.9.9.9:5353 ":                       "9.9.9.9:5353",
		"2606:4700:4700::1111":                 "[2606:4700:4700::1111]:53",
		"[2606:4700:4700::1111]:5353":          "[2606:4700:4700::1111]:5353",
		"https://cloudflare-dns.com/dns-query": "https://cloudflare-dns.com/dns-query",
		"http://127.0.0.1:8080/dns-query":      "http://127.0.0.1:8080/dns-query",
	}
	for in, want := range good {
		got, err := NormalizeUpstream(in)
		if err != nil || got != want {
			t.Errorf("NormalizeUpstream(%q) = %q, %v; want %q, nil", in, got, err, want)
		}
	}

	bad := []string{
		"",
		"   ",
		"dns.google",
		"dns.google:53",
		"1.1.1.1:0",
		"1.1.1.1:70000",
		"1.1.1.1:abc",
		"ftp://1.1.1.1",
		"https://",
		"https://bad host/dns-query",
	}
	for _, in := range bad {
		if got, err := NormalizeUpstream(in); err == nil {
			t.Errorf("NormalizeUpstream(%q) = %q, want error", in, got)
		}
	}

	// Duplicate detection after normalization ("1.1.1.1" == "1.1.1.1:53")
	if _, err := NormalizeUpstreams([]string{"1.1.1.1", "1.1.1.1:53"}); err == nil {
		t.Error("expected duplicate upstream error")
	}

	list, err := NormalizeUpstreams([]string{"https://dns.quad9.net/dns-query", "1.1.1.1", "8.8.8.8:53"})
	want := []string{"https://dns.quad9.net/dns-query", "1.1.1.1:53", "8.8.8.8:53"}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Fatalf("NormalizeUpstreams = %v, %v; want %v", list, err, want)
	}
}

func delayedResolver(t *testing.T, ip string, delay time.Duration) (string, *atomic.Int32) {
	t.Helper()
	hits := new(atomic.Int32)
	started := make(chan struct{})
	srv := &mdns.Server{
		Addr: "127.0.0.1:0", Net: "udp",
		NotifyStartedFunc: func() { close(started) },
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			hits.Add(1)
			if delay > 0 {
				time.Sleep(delay)
			}
			m := new(mdns.Msg)
			m.SetReply(r)
			m.Answer = []mdns.RR{&mdns.A{
				Hdr: mdns.RR_Header{Name: r.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60},
				A:   net.ParseIP(ip),
			}}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = srv.ListenAndServe() }()
	<-started
	t.Cleanup(func() { _ = srv.Shutdown() })
	return srv.PacketConn.LocalAddr().String(), hits
}

func TestHandlerRespectsConfiguredUpstreamOrderAndHotReorder(t *testing.T) {
	// Primary is intentionally slightly slower than secondary; configured order must still win.
	primary, pHits := delayedResolver(t, "1.1.1.1", 15*time.Millisecond)
	secondary, sHits := delayedResolver(t, "2.2.2.2", 0)

	h := &Handler{Upstreams: []string{primary, secondary}}

	for i := 0; i < 3; i++ {
		resp, via := h.forward(query())
		if resp == nil || via != primary {
			t.Fatalf("query %d: via = %q, want primary %q", i, via, primary)
		}
	}
	if pHits.Load() != 3 || sHits.Load() != 0 {
		t.Fatalf("hits primary=%d secondary=%d, want 3 and 0", pHits.Load(), sHits.Load())
	}

	// Reorder at runtime: secondary becomes #1
	h.SetUpstreams([]string{secondary, primary})
	if got := h.GetUpstreams(); !reflect.DeepEqual(got, []string{secondary, primary}) {
		t.Fatalf("GetUpstreams = %v", got)
	}

	resp, via := h.forward(query())
	if resp == nil || via != secondary {
		t.Fatalf("after reorder: via = %q, want %q", via, secondary)
	}
	if pHits.Load() != 3 || sHits.Load() != 1 {
		t.Fatalf("after reorder hits primary=%d secondary=%d, want 3 and 1", pHits.Load(), sHits.Load())
	}

	// Failover in configured order when #1 drops packets
	dead, _ := fakeResolver(t, "", fakeDrop)
	h.SetUpstreams([]string{dead, secondary})
	resp, via = h.forward(query())
	if resp == nil || via != secondary {
		t.Fatalf("failover: via = %q, want %q", via, secondary)
	}
}
