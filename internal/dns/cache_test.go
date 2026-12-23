package dns

import (
	"net"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

func positive(ttl uint32) *mdns.Msg {
	m := new(mdns.Msg)
	m.SetQuestion("a.example.com.", mdns.TypeA)
	m.Answer = []mdns.RR{&mdns.A{Hdr: mdns.RR_Header{Name: "a.example.com.", Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: ttl}, A: net.ParseIP("1.2.3.4")}}
	return m
}

func setExp(c *Cache, key string, d time.Duration) {
	s := c.shard(key)
	s.mu.Lock()
	e := s.m[key]
	e.exp = time.Now().Add(d)
	s.m[key] = e
	s.mu.Unlock()
}

func TestCacheFreshPrefetchStale(t *testing.T) {
	c := NewCache(10)
	c.StaleFor = time.Hour
	c.Put("k", positive(100))
	if _, st := c.Get("k"); st != Fresh {
		t.Fatalf("want Fresh, got %v", st)
	}
	setExp(c, "k", 5*time.Second) // under 10% of the TTL left
	if _, st := c.Get("k"); st != Prefetch {
		t.Errorf("want Prefetch, got %v", st)
	}
	setExp(c, "k", -time.Minute) // expired, inside the stale window
	m, st := c.Get("k")
	if st != Stale || m.Answer[0].Header().Ttl != 30 {
		t.Errorf("want Stale with TTL 30, got %v %v", st, m)
	}
	setExp(c, "k", -2*time.Hour) // beyond the window
	if _, st := c.Get("k"); st != Miss {
		t.Errorf("want Miss, got %v", st)
	}
}

func TestNegativeAnswersAreNeverServedStale(t *testing.T) {
	c := NewCache(10)
	c.StaleFor = time.Hour
	nx := new(mdns.Msg)
	nx.SetQuestion("nope.example.com.", mdns.TypeA)
	nx.Rcode = mdns.RcodeNameError
	nx.Ns = []mdns.RR{&mdns.SOA{Hdr: mdns.RR_Header{Name: "example.com.", Rrtype: mdns.TypeSOA, Class: mdns.ClassINET, Ttl: 60}, Ns: "ns.", Mbox: "m.", Minttl: 60}}
	c.Put("nx", nx)
	setExp(c, "nx", -time.Minute)
	if _, st := c.Get("nx"); st != Miss {
		t.Errorf("expired NXDOMAIN must not be served, got %v", st)
	}
}

func TestStaleOffByDefaultSetting(t *testing.T) {
	c := NewCache(10) // StaleFor == 0
	c.Put("k", positive(100))
	setExp(c, "k", -time.Second)
	if _, st := c.Get("k"); st != Miss {
		t.Errorf("with StaleFor=0 expired entries must miss, got %v", st)
	}
}

func TestCacheDeleteByHost(t *testing.T) {
	fill := func() *Cache {
		c := NewCache(10)
		for _, k := range []string{"a.example.com|1|1", "a.example.com|28|1", "b.a.example.com|1|1", "other.com|1|1", "xa.example.com|1|1"} {
			c.Put(k, positive(100))
		}
		return c
	}
	if c := fill(); c.Delete("a.example.com", 0, false) != 2 || c.Len() != 3 {
		t.Errorf("all types of one host: len %d", c.Len())
	}
	if c := fill(); c.Delete("a.example.com", 0, true) != 3 || c.Len() != 2 { // "xa.example.com" is a different host
		t.Errorf("with subdomains: len %d", c.Len())
	}
	if c := fill(); c.Delete("a.example.com", 28, false) != 1 || c.Len() != 4 {
		t.Errorf("one record type: len %d", c.Len())
	}
	if c := fill(); c.Delete("nothing.example", 0, true) != 0 || c.Len() != 5 {
		t.Error("unknown host must remove nothing")
	}
}
