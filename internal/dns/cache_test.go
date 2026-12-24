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

func negative(ttl uint32) *mdns.Msg {
	m := new(mdns.Msg)
	m.SetQuestion("missing.example.", mdns.TypeA)
	m.Rcode = mdns.RcodeNameError
	m.Ns = []mdns.RR{&mdns.SOA{Hdr: mdns.RR_Header{Name: "example.", Rrtype: mdns.TypeSOA, Class: mdns.ClassINET, Ttl: ttl}, Minttl: ttl}}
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

func TestCacheSnapshotHitsAndSorting(t *testing.T) {
	c := NewCache(100)
	c.Put("alpha.example|1|1", positive(300))
	c.Put("beta.example|1|1", positive(60))
	c.Put("gamma.example|28|1", positive(120))
	c.Put("missing.example|1|1", negative(120))

	// Generate hits: beta gets 4 hits, alpha gets 2 hits, missing gets 1 miss + 1 hit.
	for range 4 {
		c.Get("beta.example|1|1")
	}
	for range 2 {
		c.Get("alpha.example|1|1")
	}
	c.Get("missing.example|1|1")
	c.Get("not-cached.example|1|1") // miss

	// Refreshing beta via Put must preserve its accumulated hit count.
	c.Put("beta.example|1|1", positive(90))

	stats, rows, total := c.Snapshot("", "", "hits", 1, 10)
	if stats.Entries != 4 || total != 4 {
		t.Fatalf("entries=%d total=%d, want 4/4", stats.Entries, total)
	}
	if stats.Hits != 7 || stats.Misses != 1 {
		t.Fatalf("hits=%d misses=%d, want 7/1", stats.Hits, stats.Misses)
	}
	if stats.Positive != 3 || stats.Negative != 1 {
		t.Fatalf("positive=%d negative=%d, want 3/1", stats.Positive, stats.Negative)
	}
	if len(rows) != 4 || rows[0].Domain != "beta.example" || rows[0].Hits != 4 {
		t.Fatalf("top cache-hit row = %+v, want beta.example with 4 hits", rows[0])
	}

	// Filter by NXDOMAIN
	_, nxRows, nxTotal := c.Snapshot("", "NXDOMAIN", "hits", 1, 10)
	if nxTotal != 1 || len(nxRows) != 1 || nxRows[0].Domain != "missing.example" {
		t.Fatalf("NXDOMAIN filter got total=%d rows=%+v", nxTotal, nxRows)
	}

	// Sort by ttl_asc
	_, ascRows, _ := c.Snapshot("", "A", "ttl_asc", 1, 10)
	if len(ascRows) < 2 || ascRows[0].Domain != "beta.example" {
		t.Fatalf("ttl_asc first A row = %+v, want beta.example", ascRows[0])
	}
}
