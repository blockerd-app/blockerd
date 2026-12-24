package localdns

import (
	"context"
	"math/rand"
	"net"
	"strings"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
)

// mDNS lookup for *.local, as a "legacy unicast" query (RFC 6762 section 6.7):
// the question is sent to 224.0.0.251:5353 from an ordinary ephemeral port, so
// responders answer straight back to us. We never join the group or bind 5353,
// which keeps mDNSResponder / Avahi undisturbed.

const maxMDNSTTL = 120

type mdnsTarget struct {
	ifi  *net.Interface // interface to send from; nil sends via the default route (tests)
	addr *net.UDPAddr
}

// mdnsTargets lists where to send the question: the multicast group on every
// interface that is up, multicast capable, not loopback, and has an IPv4 address.
// A variable so tests can aim it at a fake responder.
var mdnsTargets = func() []mdnsTarget {
	group := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	ifs, _ := net.Interfaces()
	var out []mdnsTarget
	for i := range ifs {
		ifi := ifs[i]
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagMulticast == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifi.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				out = append(out, mdnsTarget{&ifi, group})
				break
			}
		}
	}
	return out
}

type mdnsResult struct {
	rrs    []dns.RR
	nodata bool // the host answered that it has no record of this type
}

// mdnsLookup resolves an A or AAAA name. It returns as soon as one responder
// answers, or says (with an NSEC record) that it has no such type, or the
// timeout expires, in which case the result is empty.
func mdnsLookup(parent context.Context, name string, qtype uint16, timeout time.Duration) mdnsResult {
	targets := mdnsTargets()
	if len(targets) == 0 {
		return mdnsResult{}
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	q := new(dns.Msg)
	q.Id = uint16(rand.Intn(65535) + 1)
	q.Question = []dns.Question{{Name: dns.Fqdn(name), Qtype: qtype, Qclass: dns.ClassINET}}
	wire, err := q.Pack()
	if err != nil {
		return mdnsResult{}
	}

	results := make(chan mdnsResult, len(targets))
	for _, t := range targets {
		go func(t mdnsTarget) { results <- mdnsAsk(ctx, t, wire, name, qtype) }(t)
	}
	for range targets {
		select {
		case r := <-results:
			if len(r.rrs) > 0 || r.nodata {
				return r
			}
		case <-ctx.Done():
			return mdnsResult{}
		}
	}
	return mdnsResult{}
}

func mdnsAsk(ctx context.Context, t mdnsTarget, wire []byte, name string, qtype uint16) mdnsResult {
	pc, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		return mdnsResult{}
	}
	defer pc.Close()
	go func() { <-ctx.Done(); _ = pc.Close() }() // unblocks the read below

	p := ipv4.NewPacketConn(pc)
	if t.ifi != nil {
		if p.SetMulticastInterface(t.ifi) != nil {
			return mdnsResult{}
		}
		_ = p.SetMulticastTTL(255)
		_ = p.SetMulticastLoopback(true)
	}
	if _, err := p.WriteTo(wire, nil, t.addr); err != nil {
		return mdnsResult{}
	}

	buf := make([]byte, 9000)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			return mdnsResult{}
		}
		var m dns.Msg
		if m.Unpack(buf[:n]) != nil || !m.Response {
			continue
		}
		if r := mdnsMatch(m.Answer, name, qtype); len(r.rrs) > 0 || r.nodata {
			return r
		}
	}
}

// mdnsMatch picks the records that answer the question out of a reply.
func mdnsMatch(answer []dns.RR, name string, qtype uint16) mdnsResult {
	var res mdnsResult
	for _, rr := range answer {
		if !strings.EqualFold(normName(rr.Header().Name), name) {
			continue
		}
		switch v := rr.(type) {
		case *dns.A:
			if qtype == dns.TypeA {
				res.rrs = append(res.rrs, capTTL(v))
			}
		case *dns.AAAA:
			if qtype == dns.TypeAAAA {
				res.rrs = append(res.rrs, capTTL(v))
			}
		case *dns.PTR:
			if qtype == dns.TypePTR {
				res.rrs = append(res.rrs, capTTL(v))
			}
		case *dns.NSEC:
			has := false
			for _, t := range v.TypeBitMap {
				if t == qtype {
					has = true
				}
			}
			if !has {
				res.nodata = true
			}
		}
	}
	if len(res.rrs) > 0 {
		res.nodata = false
	}
	return res
}

func capTTL(rr dns.RR) dns.RR {
	c := dns.Copy(rr)
	if c.Header().Ttl > maxMDNSTTL {
		c.Header().Ttl = maxMDNSTTL
	}
	return c
}

// LookupMDNS resolves a *.local hostname to IPv4 (falling back to IPv6) addresses
// via RFC 6762 legacy unicast mDNS without relying on /etc/resolv.conf.
func LookupMDNS(ctx context.Context, host string, timeout time.Duration) []net.IP {
	name := normName(host)
	if name == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	var ips []net.IP
	if res := mdnsLookup(ctx, name, dns.TypeA, timeout); len(res.rrs) > 0 {
		for _, rr := range res.rrs {
			if a, ok := rr.(*dns.A); ok && a.A != nil {
				ips = append(ips, a.A)
			}
		}
	}
	if len(ips) > 0 {
		return ips
	}
	if res := mdnsLookup(ctx, name, dns.TypeAAAA, timeout); len(res.rrs) > 0 {
		for _, rr := range res.rrs {
			if aaaa, ok := rr.(*dns.AAAA); ok && aaaa.AAAA != nil {
				ips = append(ips, aaaa.AAAA)
			}
		}
	}
	return ips
}

// LookupMDNSPTR performs an RFC 6762 legacy unicast reverse PTR lookup for an IP
// address against 224.0.0.251:5353, returning the first discovered hostname (without
// trailing dot) or "" if no responder answered within timeout.
func LookupMDNSPTR(ctx context.Context, ip string, timeout time.Duration) string {
	arpa, err := dns.ReverseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ""
	}
	if timeout <= 0 {
		timeout = 700 * time.Millisecond
	}
	res := mdnsLookup(ctx, normName(arpa), dns.TypePTR, timeout)
	for _, rr := range res.rrs {
		if ptr, ok := rr.(*dns.PTR); ok {
			if name := strings.TrimSuffix(strings.TrimSpace(ptr.Ptr), "."); name != "" {
				return name
			}
		}
	}
	return ""
}
