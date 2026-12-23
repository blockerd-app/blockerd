package localdns

import (
	"context"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// fakeMDNS plays a LAN host. It answers like a legacy-unicast mDNS responder:
//
//	nas.local     A  192.168.0.60 (ttl 4500)
//	nas.local     AAAA -> an NSEC record saying "no AAAA here"
//	silent.local  never answers
func fakeMDNS(t *testing.T) (questions func() []dns.Question) {
	t.Helper()
	var mu sync.Mutex
	var qs []dns.Question
	addr := startUDP(t, dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		q := r.Question[0]
		mu.Lock()
		qs = append(qs, q)
		mu.Unlock()
		m := new(dns.Msg)
		m.SetReply(r)
		m.Authoritative = true
		switch strings.ToLower(q.Name) {
		case "nas.local.":
			if q.Qtype == dns.TypeA {
				rr, _ := dns.NewRR("nas.local. 4500 IN A 192.168.0.60")
				m.Answer = []dns.RR{rr}
			} else {
				m.Answer = []dns.RR{&dns.NSEC{
					Hdr:        dns.RR_Header{Name: q.Name, Rrtype: dns.TypeNSEC, Class: dns.ClassINET, Ttl: 120},
					NextDomain: q.Name, TypeBitMap: []uint16{dns.TypeA},
				}}
			}
		case "other.local.":
			rr, _ := dns.NewRR("somebody-else.local. 120 IN A 192.168.0.99") // not what was asked
			m.Answer = []dns.RR{rr}
		default:
			return // silent
		}
		_ = w.WriteMsg(m)
	}))
	udp, _ := net.ResolveUDPAddr("udp", addr)
	old := mdnsTargets
	mdnsTargets = func() []mdnsTarget { return []mdnsTarget{{nil, udp}} }
	t.Cleanup(func() { mdnsTargets = old })
	return func() []dns.Question { mu.Lock(); defer mu.Unlock(); return append([]dns.Question(nil), qs...) }
}

func TestMDNSLookupFindsAHost(t *testing.T) {
	fakeMDNS(t)
	res := mdnsLookup(context.Background(), "nas.local", dns.TypeA, time.Second)
	if len(res.rrs) != 1 || res.rrs[0].(*dns.A).A.String() != "192.168.0.60" {
		t.Fatalf("result = %+v", res)
	}
	if ttl := res.rrs[0].Header().Ttl; ttl != maxMDNSTTL {
		t.Errorf("ttl = %d, want it capped at %d", ttl, maxMDNSTTL)
	}
}

func TestMDNSNSECMeansNoSuchTypeImmediately(t *testing.T) {
	fakeMDNS(t)
	start := time.Now()
	res := mdnsLookup(context.Background(), "nas.local", dns.TypeAAAA, 3*time.Second)
	if !res.nodata || len(res.rrs) != 0 {
		t.Errorf("result = %+v, want NODATA", res)
	}
	if time.Since(start) > time.Second {
		t.Errorf("took %v: NODATA must not wait for the timeout", time.Since(start))
	}
}

func TestMDNSTimesOutWhenNobodyAnswers(t *testing.T) {
	fakeMDNS(t)
	start := time.Now()
	res := mdnsLookup(context.Background(), "silent.local", dns.TypeA, 200*time.Millisecond)
	if len(res.rrs) != 0 || res.nodata {
		t.Errorf("result = %+v", res)
	}
	if d := time.Since(start); d < 150*time.Millisecond || d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestMDNSIgnoresAnswersForOtherNames(t *testing.T) {
	fakeMDNS(t)
	if res := mdnsLookup(context.Background(), "other.local", dns.TypeA, 200*time.Millisecond); len(res.rrs) != 0 {
		t.Errorf("accepted an answer for a different name: %+v", res)
	}
}

func TestMDNSWithNoInterfaces(t *testing.T) {
	old := mdnsTargets
	mdnsTargets = func() []mdnsTarget { return nil }
	t.Cleanup(func() { mdnsTargets = old })
	if res := mdnsLookup(context.Background(), "nas.local", dns.TypeA, time.Second); len(res.rrs) != 0 || res.nodata {
		t.Errorf("result = %+v", res)
	}
}

func TestMDNSQuestionIsALegacyUnicastQuery(t *testing.T) {
	qs := fakeMDNS(t)
	mdnsLookup(context.Background(), "NAS.local", dns.TypeA, time.Second)
	got := qs()
	if len(got) != 1 || got[0].Name != "NAS.local." || got[0].Qtype != dns.TypeA || got[0].Qclass != dns.ClassINET {
		t.Errorf("question = %+v (the QU bit must not be set)", got)
	}
}

func TestDefaultTargetsAreWellFormed(t *testing.T) {
	// The real interface list differs per machine; it only has to be sane.
	for _, tg := range mdnsTargets() {
		if tg.ifi == nil || tg.ifi.Flags&net.FlagLoopback != 0 || tg.ifi.Flags&net.FlagUp == 0 {
			t.Errorf("bad target %+v", tg)
		}
		if !tg.addr.IP.Equal(net.IPv4(224, 0, 0, 251)) || tg.addr.Port != 5353 {
			t.Errorf("target address = %v", tg.addr)
		}
	}
}

func TestMDNSMatch(t *testing.T) {
	a, _ := dns.NewRR("nas.local. 30 IN A 10.0.0.1")
	aaaa, _ := dns.NewRR("nas.local. 30 IN AAAA fd00::1")
	other, _ := dns.NewRR("x.local. 30 IN A 10.0.0.2")
	nsecA := &dns.NSEC{Hdr: dns.RR_Header{Name: "nas.local.", Rrtype: dns.TypeNSEC, Class: dns.ClassINET}, TypeBitMap: []uint16{dns.TypeA}}
	nsecBoth := &dns.NSEC{Hdr: dns.RR_Header{Name: "NAS.local.", Rrtype: dns.TypeNSEC, Class: dns.ClassINET}, TypeBitMap: []uint16{dns.TypeA, dns.TypeAAAA}}

	if r := mdnsMatch([]dns.RR{a, aaaa, other}, "nas.local", dns.TypeAAAA); len(r.rrs) != 1 || r.nodata {
		t.Errorf("AAAA = %+v", r)
	}
	if r := mdnsMatch([]dns.RR{other}, "nas.local", dns.TypeA); len(r.rrs) != 0 || r.nodata {
		t.Errorf("other name = %+v", r)
	}
	if r := mdnsMatch([]dns.RR{nsecA}, "nas.local", dns.TypeAAAA); !r.nodata {
		t.Errorf("NSEC without the type = %+v", r)
	}
	if r := mdnsMatch([]dns.RR{nsecBoth}, "nas.local", dns.TypeAAAA); r.nodata {
		t.Errorf("an NSEC that lists the type is not NODATA: %+v", r)
	}
	if r := mdnsMatch([]dns.RR{nsecA, a}, "nas.local", dns.TypeA); len(r.rrs) != 1 || r.nodata {
		t.Errorf("an answer wins over NODATA: %+v", r)
	}
	// capTTL must not touch the original record
	if a.Header().Ttl != 30 {
		t.Error("original modified")
	}
}

func TestCapTTL(t *testing.T) {
	long, _ := dns.NewRR("a.local. 4500 IN A 10.0.0.1")
	short, _ := dns.NewRR("a.local. 10 IN A 10.0.0.1")
	if capTTL(long).Header().Ttl != maxMDNSTTL || long.Header().Ttl != 4500 {
		t.Error("long TTL not capped, or original changed")
	}
	if capTTL(short).Header().Ttl != 10 {
		t.Error("short TTL must stay")
	}
}

// ---------- through Serve ----------

func TestDotLocalIsResolvedWithMDNS(t *testing.T) {
	qs := fakeMDNS(t)
	l, _ := newLocal(t, nil)
	addr := startUDP(t, front(l))

	r := ask(t, addr, "nas.local", dns.TypeA)
	if r.Rcode != dns.RcodeSuccess || !reflect.DeepEqual(ips(r), []string{"192.168.0.60"}) || r.Authoritative {
		t.Errorf("rcode %d answers %v aa=%v", r.Rcode, ips(r), r.Authoritative)
	}
	if r := ask(t, addr, "nas.local", dns.TypeAAAA); r.Rcode != dns.RcodeSuccess || len(r.Answer) != 0 {
		t.Errorf("AAAA must be NODATA, rcode %d answers %d", r.Rcode, len(r.Answer))
	}
	if n := len(qs()); n != 2 {
		t.Errorf("responder saw %d questions", n)
	}
}

func TestDotLocalOtherTypesAnswerAtOnceWithoutMulticast(t *testing.T) {
	qs := fakeMDNS(t)
	l, _ := newLocal(t, nil)
	addr := startUDP(t, front(l))

	start := time.Now()
	for _, qt := range []uint16{dns.TypeHTTPS, dns.TypeTXT, dns.TypeSVCB, dns.TypeMX} {
		if r := ask(t, addr, "nas.local", qt); r.Rcode != dns.RcodeSuccess || len(r.Answer) != 0 {
			t.Errorf("%s: rcode %d answers %d", dns.TypeToString[qt], r.Rcode, len(r.Answer))
		}
	}
	if time.Since(start) > 800*time.Millisecond || len(qs()) != 0 {
		t.Errorf("took %v, %d multicast questions: Apple clients ask for HTTPS records and must not wait", time.Since(start), len(qs()))
	}
}

func TestUnknownDotLocalIsNXDOMAINAfterTheTimeout(t *testing.T) {
	fakeMDNS(t)
	l, _ := newLocal(t, nil)
	l.MDNSTimeout = 150 * time.Millisecond
	addr := startUDP(t, front(l))

	start := time.Now()
	if r := ask(t, addr, "silent.local", dns.TypeA); r.Rcode != dns.RcodeNameError {
		t.Errorf("rcode = %d, want NXDOMAIN", r.Rcode)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestUnknownDotLocalCanFallBackToTheRouter(t *testing.T) {
	fakeMDNS(t)
	router, asked := fakeRouter(t)
	l, _ := newLocal(t, func(c *Config) { c.Upstream = router; c.Domains = append(c.Domains, "local") })
	l.MDNSTimeout = 150 * time.Millisecond
	addr := startUDP(t, front(l))

	// mDNS still wins when the host answers
	if got := ips(ask(t, addr, "nas.local", dns.TypeA)); !reflect.DeepEqual(got, []string{"192.168.0.60"}) {
		t.Errorf("nas.local = %v", got)
	}
	if len(asked()) != 0 {
		t.Errorf("router asked although mDNS answered: %v", asked())
	}
	// and the router is the fallback
	if r := ask(t, addr, "silent.local", dns.TypeA); r.Rcode != dns.RcodeNameError || len(asked()) != 1 {
		t.Errorf("rcode %d, router saw %v", r.Rcode, asked())
	}
}

func TestMDNSCanBeSwitchedOff(t *testing.T) {
	qs := fakeMDNS(t)
	l, _ := newLocal(t, func(c *Config) { c.MDNS = false })
	addr := startUDP(t, front(l))
	if r := ask(t, addr, "nas.local", dns.TypeA); r.Rcode != dns.RcodeRefused {
		t.Errorf("rcode = %d, want fall-through", r.Rcode)
	}
	if len(qs()) != 0 {
		t.Error("multicast was used although switched off")
	}
}

func TestAdminRecordsBeatMDNS(t *testing.T) {
	qs := fakeMDNS(t)
	l, _ := newLocal(t, nil)
	mustAdd(t, l, "nas.local", "A", "10.9.9.9")
	addr := startUDP(t, front(l))
	if got := ips(ask(t, addr, "nas.local", dns.TypeA)); !reflect.DeepEqual(got, []string{"10.9.9.9"}) {
		t.Errorf("A = %v", got)
	}
	if len(qs()) != 0 {
		t.Error("the LAN was asked although a local record exists")
	}
}

func TestTheBareNameLocalIsNotAnMDNSHost(t *testing.T) {
	qs := fakeMDNS(t)
	l, _ := newLocal(t, nil)
	addr := startUDP(t, front(l))
	ask(t, addr, "local", dns.TypeA)
	if len(qs()) != 0 {
		t.Error(`"local" itself must not be sent to the LAN`)
	}
}

func TestLookupMDNS(t *testing.T) {
	fakeMDNS(t)
	ips := LookupMDNS(context.Background(), "nas.local", time.Second)
	if len(ips) != 1 || ips[0].String() != "192.168.0.60" {
		t.Fatalf("LookupMDNS(nas.local) = %v, want [192.168.0.60]", ips)
	}
}
