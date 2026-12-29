package dns

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/model"
)

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSettings) Setting(k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[k], nil
}

func (s *memSettings) SetSetting(k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[k] = v
	return nil
}

func TestHandlerLocalDNSRecordsOverrideBlocklistAndLogAnswer(t *testing.T) {
	var upstreamHits atomic.Int32
	upAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		upstreamHits.Add(1)
		return makeAReply(r, "93.184.216.34")
	})

	st := &memSettings{}
	ld, err := localdns.New(st)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ld.AddRecord(localdns.Record{Name: "nas.lan", Type: "A", Value: "10.0.2.50"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ld.AddRecord(localdns.Record{Name: "*.apps.lan", Type: "A", Value: "10.0.2.60"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ld.AddRecord(localdns.Record{Name: "files.lan", Type: "CNAME", Value: "nas.lan"}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var logged []model.Query
	h := &Handler{
		Matcher:   blockAllMatcher{}, // Local DNS records must win over blocklist!
		LocalDNS:  ld,
		Upstreams: []string{upAddr},
		Cache:     NewCache(100),
		OnQuery: func(q model.Query) {
			mu.Lock()
			logged = append(logged, q)
			mu.Unlock()
		},
	}
	ld.SetResolver(h.ResolveExternal)
	ld.SetForwarder(h.ForwardGuarded)
	defer h.Close()

	// 1. Exact local A record
	q1 := new(mdns.Msg)
	q1.SetQuestion("nas.lan.", mdns.TypeA)
	rw1 := &captureRW{}
	h.ServeDNS(rw1, q1)
	if rw1.msg == nil || len(rw1.msg.Answer) != 1 || rw1.msg.Answer[0].(*mdns.A).A.String() != "10.0.2.50" {
		t.Fatalf("nas.lan got %v, want 10.0.2.50", rw1.msg)
	}

	// 2. Wildcard local A record
	q2 := new(mdns.Msg)
	q2.SetQuestion("grafana.apps.lan.", mdns.TypeA)
	rw2 := &captureRW{}
	h.ServeDNS(rw2, q2)
	if rw2.msg == nil || len(rw2.msg.Answer) != 1 || rw2.msg.Answer[0].(*mdns.A).A.String() != "10.0.2.60" {
		t.Fatalf("grafana.apps.lan got %v, want 10.0.2.60", rw2.msg)
	}

	// 3. Local CNAME -> local A
	q3 := new(mdns.Msg)
	q3.SetQuestion("files.lan.", mdns.TypeA)
	rw3 := &captureRW{}
	h.ServeDNS(rw3, q3)
	if rw3.msg == nil || len(rw3.msg.Answer) != 2 {
		t.Fatalf("files.lan got %v, want CNAME + A", rw3.msg)
	}

	// 4. Auto-generated reverse PTR for 10.0.2.50
	q4 := new(mdns.Msg)
	q4.SetQuestion("50.2.0.10.in-addr.arpa.", mdns.TypePTR)
	rw4 := &captureRW{}
	h.ServeDNS(rw4, q4)
	if rw4.msg == nil || len(rw4.msg.Answer) != 1 || rw4.msg.Answer[0].(*mdns.PTR).Ptr != "nas.lan." {
		t.Fatalf("PTR got %v, want nas.lan.", rw4.msg)
	}

	if upstreamHits.Load() != 0 {
		t.Fatalf("expected 0 upstream hits for local records, got %d", upstreamHits.Load())
	}

	// Drain worker pool and verify query log recorded upstream="local-record" and resolved IP
	h.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(logged) != 4 {
		t.Fatalf("logged %d queries, want 4", len(logged))
	}
	byDomain := make(map[string]model.Query, len(logged))
	for _, q := range logged {
		byDomain[q.Domain] = q
	}
	nasLog, ok := byDomain["nas.lan"]
	if !ok || nasLog.Upstream != "local-record" || nasLog.Answer != "10.0.2.50" || nasLog.Blocked {
		t.Fatalf("nas.lan log = %+v (found=%v), want upstream=local-record answer=10.0.2.50 blocked=false", nasLog, ok)
	}
	grafLog, ok := byDomain["grafana.apps.lan"]
	if !ok || grafLog.Upstream != "local-record" || grafLog.Answer != "10.0.2.60" || grafLog.Blocked {
		t.Fatalf("grafana.apps.lan log = %+v (found=%v), want upstream=local-record answer=10.0.2.60 blocked=false", grafLog, ok)
	}
}

func TestHandlerLocalDNSConditionalForwardLoopGuarded(t *testing.T) {
	st := &memSettings{}
	ld, err := localdns.New(st)
	if err != nil {
		t.Fatal(err)
	}

	var selfAddrVal atomic.Value
	var routerHits atomic.Int32
	routerAddr := startMockDNS(t, func(r *mdns.Msg) *mdns.Msg {
		routerHits.Add(1)
		target, _ := selfAddrVal.Load().(string)
		if target == "" {
			return nil
		}
		c := &mdns.Client{Net: "udp", Timeout: time.Second}
		resp, _, err := c.Exchange(r.Copy(), target)
		if err != nil {
			return nil
		}
		return resp
	})
	if err := ld.SetConfig(localdns.Config{
		Upstream:    routerAddr,
		Domains:     []string{"lan"},
		Reverse:     true,
		SingleLabel: true,
		MDNS:        false,
	}); err != nil {
		t.Fatal(err)
	}

	h := &Handler{
		Matcher:              allowAllMatcher{},
		LocalDNS:             ld,
		DisableCaptivePortal: true,
		Cache:                NewCache(100),
	}
	ld.SetForwarder(h.ForwardGuarded)
	defer h.Close()

	selfAddr, shutdown := startRealHandlerUDP(t, h)
	selfAddrVal.Store(selfAddr)

	c := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}
	q := new(mdns.Msg)
	q.SetQuestion("printer.lan.", mdns.TypeA)
	resp, _, err := c.Exchange(q, selfAddr)
	if err != nil {
		t.Fatalf("exchange failed: %v", err)
	}
	if resp == nil || resp.Rcode != mdns.RcodeServerFailure {
		t.Fatalf("expected SERVFAIL on looping conditional forward, got %v", resp)
	}
	if got := routerHits.Load(); got != 1 {
		t.Fatalf("expected router hit once before loop guard suppressed it, got %d", got)
	}
	shutdown()
}
