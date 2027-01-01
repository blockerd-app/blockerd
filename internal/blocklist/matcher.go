package blocklist

import (
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// GravityLookup is the blocklist database (store.Gravity): does any of these
// names appear on an enabled list (or on a specific subset of list IDs)?
type GravityLookup interface {
	Has(names []string) bool
	HasIn(names []string, listIDs []int64) bool
}

// Rules are the user's own (small) rule sets, held in memory. Clients holds
// rules and extra category list IDs that apply only to one client (keyed by client id)
// on top of the global ones.
type Rules struct {
	Block, Allow     map[string]struct{}
	BlockRe, AllowRe []*regexp.Regexp
	BlockAll         bool              // true during an active "block_all" (internet bedtime) schedule
	SafeSearch       map[string]string // domain -> SafeSearch CNAME target (e.g. "www.google.com" -> "forcesafesearch.google.com")
	GravitySize      int               // domains stored in gravity, for display only
	GlobalListIDs    []int64           // enabled global lists + global categories
	HasScopedLists   bool              // true when at least one client-scoped category/group/schedule list is active
	ExtraListIDs     []int64           // per-client: additional category list IDs for this client
	Clients          map[string]*Rules
}

const (
	decisionCacheMax    = 200_000
	decisionCacheShards = 64
)

type decisionShard struct {
	mu sync.RWMutex
	m  map[string]bool
}

// decisionCache remembers verdicts across 64 lock-striped shards. It lives inside a
// snapshot, so installing new rules discards it: stale verdicts are impossible.
type decisionCache struct {
	shards      [decisionCacheShards]decisionShard
	perShardMax int
}

func newDecisionCache(maxEntries int) *decisionCache {
	if maxEntries <= 0 {
		maxEntries = decisionCacheMax
	}
	per := (maxEntries + decisionCacheShards - 1) / decisionCacheShards
	if per < 16 {
		per = 16
	}
	c := &decisionCache{perShardMax: per}
	for i := range c.shards {
		c.shards[i].m = make(map[string]bool)
	}
	return c
}

func (c *decisionCache) shard(k string) *decisionShard {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(k); i++ {
		h ^= uint64(k[i])
		h *= 1099511628211
	}
	return &c.shards[h&(decisionCacheShards-1)]
}

func (c *decisionCache) get(k string) (blocked, ok bool) {
	s := c.shard(k)
	s.mu.RLock()
	blocked, ok = s.m[k]
	s.mu.RUnlock()
	return
}

func (c *decisionCache) put(k string, v bool) {
	s := c.shard(k)
	s.mu.Lock()
	if len(s.m) >= c.perShardMax {
		for old := range s.m { // random eviction within shard
			delete(s.m, old)
			break
		}
	}
	s.m[k] = v
	s.mu.Unlock()
}

func (c *decisionCache) delete(k string) {
	s := c.shard(k)
	s.mu.Lock()
	delete(s.m, k)
	s.mu.Unlock()
}

func (c *decisionCache) deleteMany(keys []string) {
	for _, k := range keys {
		c.delete(k)
	}
}

type snapshot struct {
	Rules
	cache *decisionCache
}

type pause struct {
	until   time.Time
	forever bool
}

type Matcher struct {
	snap    atomic.Pointer[snapshot]
	ips     atomic.Pointer[map[string]string] // client IP -> client id
	enabled atomic.Bool
	gravity GravityLookup // may be nil (tests)
	onBlock atomic.Pointer[func(domain string)]

	mu    sync.Mutex // global timed pause
	gen   uint64
	until time.Time

	pmu              sync.RWMutex // per-client pauses
	pauses           map[string]pause
	npaused          atomic.Int32
	decisionCacheCap atomic.Int64
}

func NewMatcher(g GravityLookup) *Matcher {
	m := &Matcher{gravity: g, pauses: map[string]pause{}}
	m.Swap(Rules{})
	m.enabled.Store(true)
	return m
}

// SetDecisionCacheMax overrides the max entries held in the matcher's verdict cache
// (0 restores the default 200,000). Takes effect immediately on a fresh cache.
func (m *Matcher) SetDecisionCacheMax(maxEntries int) {
	if maxEntries < 0 {
		maxEntries = 0
	}
	m.decisionCacheCap.Store(int64(maxEntries))
	for {
		old := m.snap.Load()
		if m.snap.CompareAndSwap(old, &snapshot{Rules: old.Rules, cache: newDecisionCache(maxEntries)}) {
			return
		}
	}
}

// Swap installs new rules and, with them, a fresh empty decision cache.
func (m *Matcher) Swap(r Rules) {
	m.snap.Store(&snapshot{Rules: r, cache: newDecisionCache(int(m.decisionCacheCap.Load()))})
}

// SetOnBlock registers a callback invoked whenever a domain is added to the block list.
func (m *Matcher) SetOnBlock(fn func(domain string)) {
	if fn == nil {
		m.onBlock.Store(nil)
		return
	}
	m.onBlock.Store(&fn)
}

// AddBlock adds one or more names (lowercase, no trailing dot) to the in-memory exact block list
// in a single atomic snapshot swap.
func (m *Matcher) AddBlock(names ...string) {
	// Normalize and deduplicate upfront outside the CAS loop
	normalized := make([]string, 0, len(names))
	for _, raw := range names {
		n := strings.ToLower(strings.TrimSuffix(raw, "."))
		if n != "" {
			normalized = append(normalized, n)
		}
	}
	if len(normalized) == 0 {
		return
	}

	var added []string
	for {
		old := m.snap.Load()
		added = added[:0]

		for _, n := range normalized {
			if _, ok := old.Block[n]; !ok {
				added = append(added, n)
			}
		}
		if len(added) == 0 {
			return // Everything is already blocked
		}

		newBlock := make(map[string]struct{}, len(old.Block)+len(added))
		for k, v := range old.Block {
			newBlock[k] = v
		}
		for _, n := range added {
			newBlock[n] = struct{}{}
		}

		newSnap := &snapshot{
			Rules: Rules{
				Block:          newBlock,
				Allow:          old.Allow,
				BlockRe:        old.BlockRe,
				AllowRe:        old.AllowRe,
				BlockAll:       old.BlockAll,
				SafeSearch:     old.SafeSearch,
				GravitySize:    old.GravitySize,
				GlobalListIDs:  old.GlobalListIDs,
				HasScopedLists: old.HasScopedLists,
				ExtraListIDs:   old.ExtraListIDs,
				Clients:        old.Clients,
			},
			cache: old.cache,
		}
		if m.snap.CompareAndSwap(old, newSnap) {
			if newSnap.cache != nil {
				newSnap.cache.deleteMany(added)
			}
			break
		}
	}

	if fn := m.onBlock.Load(); fn != nil && *fn != nil {
		for _, n := range added {
			(*fn)(n)
		}
	}
}

// // AddBlock adds name (lowercase, no trailing dot) to the in-memory exact block list.
// func (m *Matcher) AddBlock(name string) {
// 	name = strings.ToLower(strings.TrimSuffix(name, "."))
// 	if name == "" {
// 		return
// 	}
// 	added := false
// 	for {
// 		old := m.snap.Load()
// 		if _, ok := old.Block[name]; ok {
// 			break
// 		}
// 		newBlock := make(map[string]struct{}, len(old.Block)+1)
// 		for k, v := range old.Block {
// 			newBlock[k] = v
// 		}
// 		newBlock[name] = struct{}{}
//
// 		newSnap := &snapshot{
// 			Rules: Rules{
// 				Block:       newBlock,
// 				Allow:       old.Allow,
// 				BlockRe:     old.BlockRe,
// 				AllowRe:     old.AllowRe,
// 				GravitySize: old.GravitySize,
// 				Clients:     old.Clients,
// 			},
// 			cache: old.cache,
// 		}
// 		if m.snap.CompareAndSwap(old, newSnap) {
// 			if newSnap.cache != nil {
// 				newSnap.cache.delete(name) // evict stale ALLOW verdict
// 			}
// 			added = true
// 			break
// 		}
// 	}
// 	if added {
// 		if fn := m.onBlock.Load(); fn != nil && *fn != nil {
// 			(*fn)(name)
// 		}
// 	}
// }

func (m *Matcher) SetClientIPs(ips map[string]string) { m.ips.Store(&ips) }

func (m *Matcher) Size() int {
	s := m.snap.Load()
	return s.GravitySize + len(s.Block)
}
func (m *Matcher) Enabled() bool { return m.enabled.Load() }

func (m *Matcher) SetEnabled(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gen++ // cancels any pending timed pause
	m.until = time.Time{}
	m.enabled.Store(on)
}

// DisableFor pauses blocking for everyone and re-enables it automatically after d.
func (m *Matcher) DisableFor(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gen++
	g := m.gen
	m.enabled.Store(false)
	m.until = time.Now().Add(d)
	time.AfterFunc(d, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.gen == g {
			m.until = time.Time{}
			m.enabled.Store(true)
		}
	})
}

// Until is when a global timed pause ends (zero if none).
func (m *Matcher) Until() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.until
}

// PauseClient stops blocking for one client only. d <= 0 means until resumed.
func (m *Matcher) PauseClient(cid string, d time.Duration) {
	m.pmu.Lock()
	m.pauses[cid] = pause{until: time.Now().Add(d), forever: d <= 0}
	m.npaused.Store(int32(len(m.pauses)))
	m.pmu.Unlock()
}

func (m *Matcher) ResumeClient(cid string) {
	m.pmu.Lock()
	delete(m.pauses, cid)
	m.npaused.Store(int32(len(m.pauses)))
	m.pmu.Unlock()
}

// ClientPause reports whether cid is paused and until when (zero = until resumed).
func (m *Matcher) ClientPause(cid string) (time.Time, bool) {
	m.pmu.RLock()
	p, ok := m.pauses[cid]
	m.pmu.RUnlock()
	if !ok {
		return time.Time{}, false
	}
	if p.forever {
		return time.Time{}, true
	}
	if time.Now().After(p.until) {
		m.ResumeClient(cid)
		return time.Time{}, false
	}
	return p.until, true
}

// Match is Check for an unidentified client (alias for Blocked).
func (m *Matcher) Match(name string) bool { return m.Check(name, "") }

// Blocked is Check for an unidentified client.
func (m *Matcher) Blocked(name string) bool { return m.Check(name, "") }

// Check reports whether name (lowercase, no trailing dot) is blocked for the
// client at ip. Match looks for the FQDN in cache; if not found, matches
// subdomains until top domain match, then checks regex domains if any.
func (m *Matcher) Check(name, ip string) bool {
	if !m.enabled.Load() {
		return false
	}
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	cid := ""
	if p := m.ips.Load(); p != nil {
		cid = (*p)[ip]
	}
	if cid != "" && m.npaused.Load() > 0 {
		if _, paused := m.ClientPause(cid); paused {
			return false
		}
	}
	s := m.snap.Load()
	cr := s.Clients[cid] // nil unless this client has rules of its own
	key := name
	if cr != nil {
		key = cid + "|" + name // clients without own rules share one verdict per domain
	}
	if v, ok := s.cache.get(key); ok {
		return v
	}
	v := m.decide(s, cr, name, cid)
	s.cache.put(key, v)
	return v
}

func allowed(r *Rules, name string, sufs []string) bool {
	if walk(r.Allow, name) {
		return true
	}
	_, ok := matchRe(r.AllowRe, name, sufs)
	return ok
}

func (m *Matcher) decide(s *snapshot, cr *Rules, name, cid string) bool {
	g := &s.Rules
	sufs := suffixes(name)

	// 1. Allow rules win (global or this client's)
	if allowed(g, name, sufs) || (cr != nil && allowed(cr, name, sufs)) {
		return false
	}

	// 1b. Active "block_all" (internet bedtime) schedule blocks all non-allowed queries.
	if g.BlockAll || (cr != nil && cr.BlockAll) {
		return true
	}

	// 2. Match sub domains until top domain match:
	// a) Check decision cache for any parent subdomain already blocked
	if len(sufs) > 1 {
		for _, sub := range sufs[1:] {
			if cr != nil {
				if v, ok := s.cache.get(cid + "|" + sub); ok && v {
					return true
				}
			}
			if v, ok := s.cache.get(sub); ok && v {
				return true
			}
		}
	}

	// b) Match sub domains against exact block rules
	if d, ok := walkMatch(g.Block, name); ok {
		if d != name {
			s.cache.put(d, true)
		}
		return true
	}
	if cr != nil {
		if d, ok := walkMatch(cr.Block, name); ok {
			if d != name {
				s.cache.put(cid+"|"+d, true)
			}
			return true
		}
	}

	// c) Match sub domains against gravity
	if m.gravity != nil {
		if !g.HasScopedLists {
			if m.gravity.Has(sufs) {
				return true
			}
		} else {
			ids := g.GlobalListIDs
			if cr != nil && len(cr.ExtraListIDs) > 0 {
				combined := make([]int64, 0, len(ids)+len(cr.ExtraListIDs))
				combined = append(combined, ids...)
				combined = append(combined, cr.ExtraListIDs...)
				ids = combined
			}
			if m.gravity.HasIn(sufs, ids) {
				return true
			}
		}
	}

	// 3. Then check regex domains if any
	if d, ok := matchRe(g.BlockRe, name, sufs); ok {
		if d != name {
			s.cache.put(d, true)
		}
		return true
	}

	// 4. Dynamic ad infrastructure detection (e.g. [0-9].stg.*.com or [0-9].stg.*.*.com)
	if relatedDomains, matched := DynamicAdMatchedSubdomains(name); matched {
		m.AddBlock(relatedDomains...)
		return true
	}

	if cr != nil {
		if d, ok := matchRe(cr.BlockRe, name, sufs); ok {
			if d != name {
				s.cache.put(cid+"|"+d, true)
			}
			return true
		}
	}

	return false
}

// DynamicAdMatchedSubdomains checks if a domain matches [0-9].stg.*.com or [0-9].stg.*.*.com.
// If matched, it returns the domain itself, stg.<base>, <base> and, for five labels,
// the registrable domain (the last two labels).
func DynamicAdMatchedSubdomains(domain string) ([]string, bool) {
	normalized := strings.ToLower(strings.TrimSuffix(domain, "."))
	parts := strings.Split(normalized, ".")
	n := len(parts)

	// Must have 4 labels ([0-9].stg.domain.com) or 5 labels ([0-9].stg.sub.domain.com)
	if n != 4 && n != 5 {
		return nil, false
	}

	// Second label must be "stg"
	if parts[1] != "stg" {
		return nil, false
	}

	// First label must be a single digit 0-9
	if len(parts[0]) != 1 || parts[0][0] < '0' || parts[0][0] > '9' {
		return nil, false
	}

	// Base suffix after "<digit>.stg." (e.g., "amusedlotus.com" or "sub.amusedlotus.com")
	baseSuffix := strings.Join(parts[2:], ".")

	results := make([]string, 0, 4)

	// 1. Add the domain
	results = append(results, domain)

	// 2. Add the staging parent (e.g., "stg.amusedlotus.com")
	results = append(results, "stg."+baseSuffix)

	// 3. Add the base suffix (e.g., "sub.amusedlotus.com" or "amusedlotus.com")
	results = append(results, baseSuffix)

	// 4. If 5 labels, also include the TLD+1 organizational root (e.g., "amusedlotus.com")
	if n == 5 {
		rootDomain := strings.Join(parts[3:], ".")
		results = append(results, rootDomain)
	}

	return results, true
}

func walkMatch(set map[string]struct{}, name string) (string, bool) {
	if len(set) == 0 {
		return "", false
	}
	for d := name; d != ""; {
		if _, ok := set[d]; ok {
			return d, true
		}
		i := strings.IndexByte(d, '.')
		if i < 0 {
			break
		}
		d = d[i+1:]
	}
	return "", false
}

func walk(set map[string]struct{}, name string) bool {
	_, ok := walkMatch(set, name)
	return ok
}

func matchRe(res []*regexp.Regexp, name string, sufs []string) (string, bool) {
	if len(res) == 0 {
		return "", false
	}
	for _, re := range res {
		if re.MatchString(name) {
			return name, true
		}
		for _, d := range sufs {
			if d != name && re.MatchString(d) {
				return d, true
			}
		}
	}
	return "", false
}

func anyRe(res []*regexp.Regexp, name string) bool {
	for _, re := range res {
		if re.MatchString(name) {
			return true
		}
	}
	return false
}

// Suffixes returns the domain and all of its registrable parent suffixes checked
// during matching (bare TLDs excluded, max 16).
func Suffixes(name string) []string {
	return suffixes(strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), ".")))
}

// suffixes("a.b.com") = ["a.b.com", "b.com"] (bare TLDs excluded, max 16).
func suffixes(name string) []string {
	var out []string
	for d := name; strings.Contains(d, "."); d = d[strings.IndexByte(d, '.')+1:] {
		out = append(out, d)
	}
	if len(out) > 16 {
		out = out[len(out)-16:]
	}
	return out
}

// ClientOf returns the client id owning ip ("" if unknown).
func (m *Matcher) ClientOf(ip string) string {
	if p := m.ips.Load(); p != nil {
		return (*p)[ip]
	}
	return ""
}

// SafeSearchTarget returns the SafeSearch/Restricted Mode CNAME target for (name, ip),
// or "" if no SafeSearch policy applies (or if blocking is paused globally/for this client).
func (m *Matcher) SafeSearchTarget(name, ip string) string {
	if !m.enabled.Load() {
		return ""
	}
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	cid := ""
	if p := m.ips.Load(); p != nil {
		cid = (*p)[ip]
	}
	if cid != "" && m.npaused.Load() > 0 {
		if _, paused := m.ClientPause(cid); paused {
			return ""
		}
	}
	s := m.snap.Load()
	if cr := s.Clients[cid]; cr != nil && len(cr.SafeSearch) > 0 {
		if target, ok := cr.SafeSearch[name]; ok && target != "" {
			return target
		}
	}
	if len(s.SafeSearch) > 0 {
		if target, ok := s.SafeSearch[name]; ok && target != "" {
			return target
		}
	}
	return ""
}

// FlushDecisions drops every remembered block/allow verdict (rules stay as they are).
func (m *Matcher) FlushDecisions() {
	for {
		old := m.snap.Load()
		if m.snap.CompareAndSwap(old, &snapshot{Rules: old.Rules, cache: newDecisionCache(int(m.decisionCacheCap.Load()))}) {
			return
		}
	}
}
