package localdns

import (
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// memSettings is an in-memory Settings with failure injection.
type memSettings struct {
	mu      sync.Mutex
	m       map[string]string
	getErr  error
	setErr  error
	setCall int
}

func newMem() *memSettings { return &memSettings{m: map[string]string{}} }

func (s *memSettings) Setting(k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[k], s.getErr
}

func (s *memSettings) SetSetting(k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setCall++
	if s.setErr != nil {
		return s.setErr
	}
	s.m[k] = v
	return nil
}

func (s *memSettings) fail(err error) {
	s.mu.Lock()
	s.setErr = err
	s.mu.Unlock()
}

var errBoom = errors.New("disk full")

// startUDP runs a DNS server on a free loopback port and returns its address.
func startUDP(t *testing.T, h dns.Handler) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	srv := &dns.Server{PacketConn: pc, Handler: h, NotifyStartedFunc: func() { close(started) }}
	go func() { _ = srv.ActivateAndServe() }()
	<-started
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

// refused marks "this query was not local, the normal pipeline would take it".
func front(l *Local) dns.Handler {
	return dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		if _, ok := l.Serve(w, r); ok {
			return
		}
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeRefused)
		_ = w.WriteMsg(m)
	})
}

func ask(t *testing.T, addr, name string, qtype uint16) *dns.Msg {
	t.Helper()
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	c := &dns.Client{Net: "udp", Timeout: 3 * time.Second}
	r, _, err := c.Exchange(m, addr)
	if err != nil {
		t.Fatalf("query %s %s: %v", name, dns.TypeToString[qtype], err)
	}
	return r
}

func ips(m *dns.Msg) []string {
	var out []string
	for _, rr := range m.Answer {
		switch v := rr.(type) {
		case *dns.A:
			out = append(out, v.A.String())
		case *dns.AAAA:
			out = append(out, v.AAAA.String())
		}
	}
	return out
}

// newLocal returns a Local with in-memory storage. tweak may change the config.
func newLocal(t *testing.T, tweak func(*Config)) (*Local, *memSettings) {
	t.Helper()
	st := newMem()
	l, err := New(st, "127.0.0.1:53")
	if err != nil {
		t.Fatal(err)
	}
	if tweak != nil {
		c := l.Config()
		tweak(&c)
		if err := l.SetConfig(c); err != nil {
			t.Fatal(err)
		}
	}
	return l, st
}

func mustAdd(t *testing.T, l *Local, name, typ, value string) Record {
	t.Helper()
	r, err := l.AddRecord(Record{Name: name, Type: typ, Value: value})
	if err != nil {
		t.Fatalf("add %s %s %s: %v", name, typ, value, err)
	}
	return r
}
