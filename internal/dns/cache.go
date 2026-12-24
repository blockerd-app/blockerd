package dns

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mdns "github.com/miekg/dns"
)

type State int

const (
	Miss     State = iota
	Fresh          // within its TTL
	Prefetch       // still valid but nearly expired: serve it and refresh in the background
	Stale          // expired: serve it (TTL 30s) and refresh in the background (RFC 8767)
)

type entry struct {
	msg     *mdns.Msg
	stored  time.Time
	exp     time.Time     // fresh until
	ttl     time.Duration // original TTL (prefetch threshold)
	staleOK bool          // only positive answers may be served stale
	hits    *atomic.Uint64
}

// CacheEntry describes one live entry in the DNS response cache for inspection.
type CacheEntry struct {
	Domain  string   `json:"domain"`
	QType   string   `json:"qtype"`
	Rcode   string   `json:"rcode"`
	Answers []string `json:"answers"`
	Hits    uint64   `json:"hits"`
	TTLSec  int      `json:"ttl_sec"`
	OrigTTL int      `json:"orig_ttl"`
	State   string   `json:"state"` // fresh | prefetch | stale
}

// CacheStats summarizes in-memory DNS cache health and utilization.
type CacheStats struct {
	Entries  int            `json:"entries"`
	Capacity int            `json:"capacity"`
	Hits     uint64         `json:"hits"`
	Misses   uint64         `json:"misses"`
	Fresh    int            `json:"fresh"`
	Prefetch int            `json:"prefetch"`
	Stale    int            `json:"stale"`
	Positive int            `json:"positive"`
	Negative int            `json:"negative"`
	ByType   map[string]int `json:"by_type"`
}

const cacheShards = 64

type cacheShard struct {
	mu sync.RWMutex
	m  map[string]entry
}

// Cache is a sharded, TTL-aware response cache with serve-stale and prefetch,
// so popular names never make a client wait for a full upstream lookup and
// multi-core readers/writers don't contend on a single lock.
type Cache struct {
	shards   [cacheShards]cacheShard
	perShard int
	StaleFor time.Duration // serve expired positive answers for this long (0 = off)
	hits     atomic.Uint64
	misses   atomic.Uint64
}

func NewCache(max int) *Cache {
	if max <= 0 {
		max = 50_000
	}
	per := (max + cacheShards - 1) / cacheShards
	if per < 8 {
		per = 8
	}
	c := &Cache{perShard: per}
	for i := range c.shards {
		c.shards[i].m = make(map[string]entry)
	}
	return c
}

func cacheShardIdx(k string) uint64 {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(k); i++ {
		h ^= uint64(k[i])
		h *= 1099511628211
	}
	return h & (cacheShards - 1)
}

func (c *Cache) shard(key string) *cacheShard {
	return &c.shards[cacheShardIdx(key)]
}

func (c *Cache) Get(key string) (*mdns.Msg, State) {
	s := c.shard(key)
	s.mu.RLock()
	e, ok := s.m[key]
	s.mu.RUnlock()
	if !ok {
		c.misses.Add(1)
		return nil, Miss
	}
	stale := c.StaleFor
	now := time.Now()
	switch {
	case now.Before(e.exp):
		c.hits.Add(1)
		if e.hits != nil {
			e.hits.Add(1)
		}
		out := e.msg.Copy()
		shiftTTL(out, uint32(now.Sub(e.stored).Seconds()))
		if e.exp.Sub(now) < e.ttl/10 {
			return out, Prefetch
		}
		return out, Fresh
	case e.staleOK && stale > 0 && now.Before(e.exp.Add(stale)):
		c.hits.Add(1)
		if e.hits != nil {
			e.hits.Add(1)
		}
		out := e.msg.Copy()
		setTTL(out, 30)
		return out, Stale
	}
	c.misses.Add(1)
	return nil, Miss
}

// Inspect returns a read-only view of a cached entry along with its remaining fresh TTL
// in seconds and cache state, without modifying the cache.
func (c *Cache) Inspect(key string) (msg *mdns.Msg, st State, ttlRemainingSec int) {
	s := c.shard(key)
	s.mu.RLock()
	e, ok := s.m[key]
	s.mu.RUnlock()
	if !ok {
		return nil, Miss, 0
	}
	stale := c.StaleFor
	now := time.Now()
	switch {
	case now.Before(e.exp):
		rem := int(math.Ceil(e.exp.Sub(now).Seconds()))
		if rem < 0 {
			rem = 0
		}
		out := e.msg.Copy()
		shiftTTL(out, uint32(now.Sub(e.stored).Seconds()))
		if e.exp.Sub(now) < e.ttl/10 {
			return out, Prefetch, rem
		}
		return out, Fresh, rem
	case e.staleOK && stale > 0 && now.Before(e.exp.Add(stale)):
		out := e.msg.Copy()
		setTTL(out, 30)
		return out, Stale, 0
	}
	return nil, Miss, 0
}

func (c *Cache) Put(key string, m *mdns.Msg) {
	if m.Truncated || (m.Rcode != mdns.RcodeSuccess && m.Rcode != mdns.RcodeNameError) {
		return
	}
	ttl := minTTL(m)
	if ttl > 3600 {
		ttl = 3600
	}
	if ttl == 0 {
		return
	}
	now := time.Now()
	d := time.Duration(ttl) * time.Second
	ent := entry{
		msg:     m.Copy(),
		stored:  now,
		exp:     now.Add(d),
		ttl:     d,
		staleOK: m.Rcode == mdns.RcodeSuccess && len(m.Answer) > 0,
	}
	s := c.shard(key)
	s.mu.Lock()
	if prev, exists := s.m[key]; exists && prev.hits != nil {
		ent.hits = prev.hits
	} else {
		ent.hits = &atomic.Uint64{}
	}
	if len(s.m) >= c.perShard {
		for k := range s.m { // random eviction within shard
			delete(s.m, k)
			break
		}
	}
	s.m[key] = ent
	s.mu.Unlock()
}

func (c *Cache) Flush() {
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		s.m = make(map[string]entry)
		s.mu.Unlock()
	}
}

// Delete removes the cached answers of one host and returns how many it removed.
// Keys are "name|type|class": the lowercase name without the trailing dot, the numeric
// record type (A=1, AAAA=28, HTTPS=65) and the class (1). qtype 0 = every type;
// subdomains also removes names below the host.
func (c *Cache) Delete(domain string, qtype uint16, subdomains bool) int {
	suffix := "." + domain
	want := ""
	if qtype != 0 {
		want = strconv.Itoa(int(qtype))
	}
	n := 0
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		for k := range s.m {
			parts := strings.SplitN(k, "|", 3)
			if len(parts) != 3 {
				continue
			}
			if parts[0] != domain && !(subdomains && strings.HasSuffix(parts[0], suffix)) {
				continue
			}
			if want != "" && parts[1] != want {
				continue
			}
			delete(s.m, k)
			n++
		}
		s.mu.Unlock()
	}
	return n
}

func (c *Cache) Len() int {
	n := 0
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.RLock()
		n += len(s.m)
		s.mu.RUnlock()
	}
	return n
}

// Snapshot inspects all live cached entries across shards, returning aggregate
// cache stats plus a filtered, sorted, paginated slice of entries.
func (c *Cache) Snapshot(search, qtypeFilter, sortBy string, page, limit int) (CacheStats, []CacheEntry, int) {
	now := time.Now()
	stale := c.StaleFor
	searchLower := strings.ToLower(strings.TrimSpace(search))
	typeFilter := strings.ToUpper(strings.TrimSpace(qtypeFilter))

	stats := CacheStats{
		Capacity: c.perShard * cacheShards,
		Hits:     c.hits.Load(),
		Misses:   c.misses.Load(),
		ByType:   map[string]int{},
	}

	var matched []CacheEntry
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.RLock()
		for k, e := range s.m {
			var stateStr string
			var ttlRem int
			switch {
			case now.Before(e.exp):
				rem := int(math.Ceil(e.exp.Sub(now).Seconds()))
				if rem < 0 {
					rem = 0
				}
				ttlRem = rem
				if e.exp.Sub(now) < e.ttl/10 {
					stateStr = "prefetch"
					stats.Prefetch++
				} else {
					stateStr = "fresh"
					stats.Fresh++
				}
			case e.staleOK && stale > 0 && now.Before(e.exp.Add(stale)):
				stateStr = "stale"
				ttlRem = 0
				stats.Stale++
			default:
				continue
			}

			parts := strings.SplitN(k, "|", 3)
			if len(parts) != 3 {
				continue
			}
			domain := parts[0]
			qtNum, _ := strconv.Atoi(parts[1])
			qtypeStr := mdns.TypeToString[uint16(qtNum)]
			if qtypeStr == "" {
				qtypeStr = parts[1]
			}
			rcodeStr := mdns.RcodeToString[e.msg.Rcode]
			if rcodeStr == "" {
				rcodeStr = strconv.Itoa(e.msg.Rcode)
			}

			stats.Entries++
			stats.ByType[qtypeStr]++
			if e.msg.Rcode == mdns.RcodeNameError || len(e.msg.Answer) == 0 {
				stats.Negative++
			} else {
				stats.Positive++
			}

			if typeFilter != "" && typeFilter != "ALL" {
				if typeFilter == "NXDOMAIN" {
					if e.msg.Rcode != mdns.RcodeNameError {
						continue
					}
				} else if qtypeStr != typeFilter {
					continue
				}
			}

			ans := extractAnswerList(e.msg)
			if searchLower != "" {
				hitSearch := strings.Contains(domain, searchLower)
				if !hitSearch {
					for _, a := range ans {
						if strings.Contains(strings.ToLower(a), searchLower) {
							hitSearch = true
							break
						}
					}
				}
				if !hitSearch {
					continue
				}
			}

			var hits uint64
			if e.hits != nil {
				hits = e.hits.Load()
			}
			matched = append(matched, CacheEntry{
				Domain:  domain,
				QType:   qtypeStr,
				Rcode:   rcodeStr,
				Answers: ans,
				Hits:    hits,
				TTLSec:  ttlRem,
				OrigTTL: int(e.ttl.Seconds()),
				State:   stateStr,
			})
		}
		s.mu.RUnlock()
	}

	switch sortBy {
	case "ttl_asc":
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].TTLSec != matched[j].TTLSec {
				return matched[i].TTLSec < matched[j].TTLSec
			}
			return matched[i].Domain < matched[j].Domain
		})
	case "ttl_desc":
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].TTLSec != matched[j].TTLSec {
				return matched[i].TTLSec > matched[j].TTLSec
			}
			return matched[i].Domain < matched[j].Domain
		})
	case "domain":
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].Domain != matched[j].Domain {
				return matched[i].Domain < matched[j].Domain
			}
			return matched[i].QType < matched[j].QType
		})
	default: // "hits" (top cache-hit domains first)
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].Hits != matched[j].Hits {
				return matched[i].Hits > matched[j].Hits
			}
			if matched[i].TTLSec != matched[j].TTLSec {
				return matched[i].TTLSec > matched[j].TTLSec
			}
			return matched[i].Domain < matched[j].Domain
		})
	}

	total := len(matched)
	if limit <= 0 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	if page < 1 {
		page = 1
	}
	start := (page - 1) * limit
	if start >= total {
		return stats, []CacheEntry{}, total
	}
	end := start + limit
	if end > total {
		end = total
	}
	return stats, matched[start:end], total
}

func eachRR(m *mdns.Msg, f func(h *mdns.RR_Header)) {
	for _, rrs := range [][]mdns.RR{m.Answer, m.Ns, m.Extra} {
		for _, rr := range rrs {
			if h := rr.Header(); h.Rrtype != mdns.TypeOPT {
				f(h)
			}
		}
	}
}

func shiftTTL(m *mdns.Msg, age uint32) {
	eachRR(m, func(h *mdns.RR_Header) {
		if h.Ttl > age {
			h.Ttl -= age
		} else {
			h.Ttl = 1
		}
	})
}

func setTTL(m *mdns.Msg, ttl uint32) { eachRR(m, func(h *mdns.RR_Header) { h.Ttl = ttl }) }

func minTTL(m *mdns.Msg) uint32 {
	min := uint32(math.MaxUint32)
	for _, rrs := range [][]mdns.RR{m.Answer, m.Ns} {
		for _, rr := range rrs {
			if rr.Header().Rrtype == mdns.TypeOPT {
				continue
			}
			if t := rr.Header().Ttl; t < min {
				min = t
			}
		}
	}
	if min == math.MaxUint32 {
		return 30
	}
	return min
}
