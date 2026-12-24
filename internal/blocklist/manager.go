package blocklist

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/store"
)

var errNotModified = errors.New("not modified")

// maxListBytes caps any single downloaded blocklist file at 100 MiB to guard
// against oversized or malicious upstream responses exhausting disk or RAM.
const maxListBytes = 100 << 20

// Manager keeps the gravity database in sync with the configured lists and
// category feeds, and rebuilds the in-memory rule set.
type Manager struct {
	Store      *store.Store
	Gravity    *store.Gravity
	Matcher    *Matcher
	Client     *http.Client
	Dir        string // cache dir for downloaded list files
	Catalog    *Catalog
	CatalogURL  string                   // optional remote catalog.json URL
	OnRefresh   func()                   // optional callback invoked after Matcher.Swap (e.g. cache.Flush)
	OnListError func(url, errMsg string) // optional callback invoked when a blocklist download fails
	Now         func() time.Time         // optional clock override for deterministic schedule tests

	mu           sync.Mutex
	catMu        sync.RWMutex
	lastSchedSig string
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func activeScheduleSig(schedules []store.Schedule) string {
	var ids []string
	for _, sc := range schedules {
		if sc.ActiveNow {
			ids = append(ids, sc.ID)
		}
	}
	return strings.Join(ids, ",")
}

// GetCatalog returns the active category catalog (defaulting to the embedded catalog).
func (m *Manager) GetCatalog() *Catalog {
	m.catMu.RLock()
	c := m.Catalog
	m.catMu.RUnlock()
	if c != nil {
		return c
	}
	c = DefaultCatalog()
	m.catMu.Lock()
	if m.Catalog == nil {
		m.Catalog = c
	} else {
		c = m.Catalog
	}
	m.catMu.Unlock()
	return c
}

func (m *Manager) httpClient() *http.Client {
	if m.Client != nil {
		return m.Client
	}
	return http.DefaultClient
}

// SyncCatalog refreshes the remote catalog manifest (when CatalogURL is set) and
// synchronizes feed URLs for any enabled categories into the lists table.
func (m *Manager) SyncCatalog(ctx context.Context) {
	if m.CatalogURL != "" {
		if remote, err := LoadRemoteCatalog(ctx, m.httpClient(), m.CatalogURL); err != nil {
			log.Printf("category catalog refresh: %v (keeping current catalog)", err)
		} else {
			m.catMu.Lock()
			m.Catalog = remote
			m.catMu.Unlock()
			log.Printf("category catalog updated (%d categories)", len(remote.Categories))
		}
	}
	cat := m.GetCatalog()
	for _, def := range cat.Categories {
		if err := m.Store.SyncCategoryFeeds(def.ID, def.FeedURLs()); err != nil {
			log.Printf("sync category %s feeds: %v", def.ID, err)
		}
	}
}

// Refresh syncs gravity with the list and category settings, then reloads custom rules.
//
//	force=false: only (re)load enabled lists that have no rows yet, drop rows of
//	             disabled/removed lists. Cheap; used after rule or list edits and
//	             at startup (no parsing when gravity is already populated).
//	force=true:  conditionally re-download (ETag / If-Modified-Since) and replace
//	             changed enabled lists.
func (m *Manager) Refresh(ctx context.Context, force bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	groups, err := m.Store.ClientGroups()
	if err != nil {
		groups = nil
	}
	schedules, err := m.Store.SchedulesAt(now)
	if err != nil {
		schedules = nil
	}

	// Categories referenced by any Client Group or enabled Schedule must have
	// their feed rows present and loaded in Gravity even if category_scopes is off.
	policyCats := map[string]bool{}
	for _, g := range groups {
		for _, catID := range g.Categories {
			policyCats[catID] = true
		}
	}
	for _, sc := range schedules {
		if sc.Enabled && sc.Action == "block_categories" {
			for _, catID := range sc.Categories {
				policyCats[catID] = true
			}
		}
	}
	if len(policyCats) > 0 {
		cat := m.GetCatalog()
		for _, def := range cat.Categories {
			if policyCats[def.ID] {
				if err := m.Store.EnsurePolicyCategoryFeeds(def.ID, def.FeedURLs()); err != nil {
					log.Printf("ensure policy category %s feeds: %v", def.ID, err)
				}
			}
		}
	}

	lists, err := m.Store.Lists()
	if err != nil {
		return err
	}
	catStates, err := m.Store.CategoryStates()
	if err != nil {
		return err
	}
	loaded, err := m.Gravity.Loaded()
	if err != nil {
		return err
	}
	known := map[int64]bool{}
	for _, l := range lists {
		known[l.ID] = true
		_, have := loaded[l.ID]
		needLoaded := l.Enabled
		if l.Category != "" {
			st := catStates[l.Category]
			needLoaded = (st != nil && st.Enabled) || policyCats[l.Category]
		}
		switch {
		case !needLoaded:
			if have {
				if err := m.Gravity.Remove(l.ID); err != nil {
					log.Printf("gravity remove %d: %v", l.ID, err)
				}
				delete(loaded, l.ID)
			}
		case force || !have:
			set, etag, lastMod, notMod, seeded, errMsg := m.load(ctx, l, force)
			if notMod && have {
				_ = m.Store.TouchListUpdated(l.ID)
				continue
			}
			if errMsg != "" {
				log.Printf("blocklist %s: %s", l.URL, errMsg)
			}
			count := loaded[l.ID]
			if len(set) > 0 { // on failure keep the previous rows
				if err := m.Gravity.Replace(l.ID, set); err != nil {
					log.Printf("gravity replace %d: %v", l.ID, err)
					errMsg = err.Error()
				} else {
					count = len(set)
					loaded[l.ID] = count
				}
			}
			if seeded && errMsg == "" {
				// Leave updated=0 so the next background stale check still fetches
				// the freshest list from downloads.blockerd.app once online.
				log.Printf("blocklist %s: seeded %d domains from embedded default list", l.URL, count)
				_ = m.Store.SeedListCount(l.ID, count)
			} else {
				_ = m.Store.UpdateListResultWithMeta(l.ID, count, etag, lastMod, errMsg)
				if errMsg != "" && m.OnListError != nil {
					m.OnListError(l.URL, errMsg)
				}
			}
		}
	}
	for id := range loaded { // lists deleted in the UI
		if !known[id] {
			_ = m.Gravity.Remove(id)
			delete(loaded, id)
		}
	}

	rules, err := m.Store.Rules()
	if err != nil {
		return err
	}

	r := Rules{Block: map[string]struct{}{}, Allow: map[string]struct{}{}, Clients: map[string]*Rules{}}
	for _, n := range loaded {
		r.GravitySize += n
	}

	ensureClientRules := func(cid string) *Rules {
		cr := r.Clients[cid]
		if cr == nil {
			cr = &Rules{Block: map[string]struct{}{}, Allow: map[string]struct{}{}}
			r.Clients[cid] = cr
		}
		return cr
	}
	addExtraList := func(cr *Rules, listID int64) {
		if !slices.Contains(cr.ExtraListIDs, listID) {
			cr.ExtraListIDs = append(cr.ExtraListIDs, listID)
		}
	}
	addGlobalList := func(listID int64) {
		if !slices.Contains(r.GlobalListIDs, listID) {
			r.GlobalListIDs = append(r.GlobalListIDs, listID)
		}
	}

	// Build group lookup and category -> loaded list IDs index.
	groupByID := make(map[string]store.ClientGroup, len(groups))
	for _, g := range groups {
		groupByID[g.ID] = g
	}
	catListIDs := make(map[string][]int64)

	// Partition loaded lists into global lists vs. client-scoped category lists.
	for _, l := range lists {
		if _, ok := loaded[l.ID]; !ok {
			continue
		}
		if l.Category == "" {
			if l.Enabled {
				addGlobalList(l.ID)
			}
			continue
		}
		catListIDs[l.Category] = append(catListIDs[l.Category], l.ID)
		st := catStates[l.Category]
		if st == nil || !st.Enabled {
			// Category is loaded solely for Groups or Schedules (scoped below).
			r.HasScopedLists = true
			continue
		}
		if st.Global {
			addGlobalList(l.ID)
			continue
		}
		// Client-scoped category: attach this list ID only to its assigned clients.
		r.HasScopedLists = true
		for _, cid := range st.Clients {
			addExtraList(ensureClientRules(cid), l.ID)
		}
	}

	// Apply Client Group always-on categories to member clients.
	for _, g := range groups {
		if len(g.Clients) == 0 || len(g.Categories) == 0 {
			continue
		}
		for _, catID := range g.Categories {
			ids := catListIDs[catID]
			if len(ids) == 0 {
				continue
			}
			r.HasScopedLists = true
			for _, cid := range g.Clients {
				cr := ensureClientRules(cid)
				for _, lid := range ids {
					addExtraList(cr, lid)
				}
			}
		}
	}

	// Apply currently active Time-Based Schedules.
	activeSchedCount := 0
	for _, sc := range schedules {
		if !sc.ActiveNow {
			continue
		}
		activeSchedCount++
		var targetClients []string
		if !sc.Global {
			seen := map[string]bool{}
			for _, cid := range sc.ClientIDs {
				if cid != "" && !seen[cid] {
					seen[cid] = true
					targetClients = append(targetClients, cid)
				}
			}
			for _, gid := range sc.GroupIDs {
				if g, ok := groupByID[gid]; ok {
					for _, cid := range g.Clients {
						if cid != "" && !seen[cid] {
							seen[cid] = true
							targetClients = append(targetClients, cid)
						}
					}
				}
			}
			if len(targetClients) == 0 {
				continue
			}
		}

		switch sc.Action {
		case "block_all":
			if sc.Global {
				r.BlockAll = true
			} else {
				for _, cid := range targetClients {
					ensureClientRules(cid).BlockAll = true
				}
			}
		case "block_categories":
			for _, catID := range sc.Categories {
				ids := catListIDs[catID]
				if len(ids) == 0 {
					continue
				}
				if sc.Global {
					for _, lid := range ids {
						addGlobalList(lid)
					}
				} else {
					r.HasScopedLists = true
					for _, cid := range targetClients {
						cr := ensureClientRules(cid)
						for _, lid := range ids {
							addExtraList(cr, lid)
						}
					}
				}
			}
		}

		// Apply scheduled domain patterns (for block_domains or extra domains on block_categories).
		for _, rawDom := range sc.Domains {
			norm, typ, re, err := ParseRule(rawDom)
			if err != nil {
				log.Printf("skipping invalid schedule domain %q: %v", rawDom, err)
				continue
			}
			if sc.Global {
				addRule(&r, "deny", norm, typ, re)
			} else {
				for _, cid := range targetClients {
					addRule(ensureClientRules(cid), "deny", norm, typ, re)
				}
			}
		}
	}

	for _, ru := range rules {
		norm, typ, re, err := ParseRule(ru.Domain)
		if err != nil {
			log.Printf("skipping invalid rule %q: %v", ru.Domain, err)
			continue
		}
		if ru.Global {
			addRule(&r, ru.Kind, norm, typ, re)
			continue
		}
		for _, cid := range ru.Clients {
			addRule(ensureClientRules(cid), ru.Kind, norm, typ, re)
		}
	}

	// Helper to expand (GroupIDs + ClientIDs) into deduplicated member client IDs.
	expandTargets := func(groupIDs, clientIDs []string) []string {
		seen := map[string]bool{}
		var out []string
		for _, cid := range clientIDs {
			if cid != "" && !seen[cid] {
				seen[cid] = true
				out = append(out, cid)
			}
		}
		for _, gid := range groupIDs {
			if g, ok := groupByID[gid]; ok {
				for _, cid := range g.Clients {
					if cid != "" && !seen[cid] {
						seen[cid] = true
						out = append(out, cid)
					}
				}
			}
		}
		return out
	}

	// Apply 1-click App / Service blocks (exact domains compiled straight into r.Block / cr.Block).
	if svcPolicies, err := m.Store.ServicePolicies(); err == nil {
		for _, sp := range svcPolicies {
			if !sp.Enabled {
				continue
			}
			def, ok := ServiceByID(sp.ID)
			if !ok {
				continue
			}
			if sp.Global {
				for _, d := range def.Domains {
					r.Block[d] = struct{}{}
				}
				continue
			}
			for _, cid := range expandTargets(sp.GroupIDs, sp.ClientIDs) {
				cr := ensureClientRules(cid)
				for _, d := range def.Domains {
					cr.Block[d] = struct{}{}
				}
			}
		}
	}

	// Apply SafeSearch & Restricted Mode CNAME rewrite rules.
	if ssPolicies, err := m.Store.SafeSearchPolicies(); err == nil {
		for _, sp := range ssPolicies {
			if !sp.Enabled {
				continue
			}
			def, ok := SafeSearchByID(sp.ID)
			if !ok {
				continue
			}
			target := def.TargetFor(sp.Mode)
			if sp.Global {
				if r.SafeSearch == nil {
					r.SafeSearch = make(map[string]string, len(def.Domains))
				}
				for _, d := range def.Domains {
					r.SafeSearch[d] = target
				}
				continue
			}
			for _, cid := range expandTargets(sp.GroupIDs, sp.ClientIDs) {
				cr := ensureClientRules(cid)
				if cr.SafeSearch == nil {
					cr.SafeSearch = make(map[string]string, len(def.Domains))
				}
				for _, d := range def.Domains {
					cr.SafeSearch[d] = target
				}
			}
		}
	}

	m.SyncClients()
	m.Matcher.Swap(r)
	m.lastSchedSig = activeScheduleSig(schedules)
	if m.OnRefresh != nil {
		m.OnRefresh()
	}
	log.Printf("rules ready: %d gravity domains, %d global exact deny, %d global allow, %d+%d global patterns, %d clients with own rules/categories, %d active schedules",
		r.GravitySize, len(r.Block), len(r.Allow), len(r.BlockRe), len(r.AllowRe), len(r.Clients), activeSchedCount)
	return nil
}

// TickSchedules checks whether the set of currently active time-based schedules
// has changed since the last refresh, and reloads rules + flushes DNS cache when so.
func (m *Manager) TickSchedules(ctx context.Context) bool {
	schedules, err := m.Store.SchedulesAt(m.now())
	if err != nil {
		return false
	}
	sig := activeScheduleSig(schedules)
	m.mu.Lock()
	changed := sig != m.lastSchedSig
	m.mu.Unlock()
	if !changed {
		return false
	}
	if err := m.Refresh(ctx, false); err != nil {
		log.Printf("schedule transition refresh: %v", err)
		return false
	}
	return true
}

// Run starts fast from gravity as it is, refreshes stale lists, then every `every`.
// Also watches time-based schedules so bedtime/focus windows activate promptly.
func (m *Manager) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 24 * time.Hour
	}
	m.SyncCatalog(ctx)
	_ = m.Refresh(ctx, false)
	if m.stale(every) {
		_ = m.Refresh(ctx, true)
	}
	t := time.NewTicker(every)
	defer t.Stop()
	schedTick := time.NewTicker(20 * time.Second)
	defer schedTick.Stop()
	for {
		select {
		case <-t.C:
			m.SyncCatalog(ctx)
			_ = m.Refresh(ctx, true)
		case <-schedTick.C:
			m.TickSchedules(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) stale(maxAge time.Duration) bool {
	lists, err := m.Store.Lists()
	if err != nil {
		return false
	}
	for _, l := range lists {
		if l.Enabled && (l.Updated == 0 || time.Since(time.Unix(l.Updated, 0)) > maxAge) {
			return true
		}
	}
	return false
}

func (m *Manager) load(ctx context.Context, l store.List, force bool) (set map[string]struct{}, etag, lastMod string, notMod, seeded bool, errMsg string) {
	cache := filepath.Join(m.Dir, strconv.FormatInt(l.ID, 10)+".txt")
	if !force {
		if f, err := os.Open(cache); err == nil {
			defer f.Close()
			return Parse(f), l.ETag, l.LastModified, false, false, ""
		}
		if l.URL == store.DefaultList {
			if s, err := ParseEmbeddedDefaultList(); err == nil && len(s) > 0 {
				return s, "", "", false, true, ""
			}
		}
	}

	// Only send conditional validators when we already have data to keep on 304.
	reqETag, reqLastMod := l.ETag, l.LastModified
	if !force || l.Count == 0 {
		reqETag, reqLastMod = "", ""
	}

	urls := append([]string{l.URL}, m.GetCatalog().Mirrors(l.URL)...)
	var lastErr error
	for _, u := range urls {
		s, newETag, newLastMod, err := m.download(ctx, u, cache, reqETag, reqLastMod)
		if errors.Is(err, errNotModified) {
			return nil, l.ETag, l.LastModified, true, false, ""
		}
		if err == nil {
			return s, newETag, newLastMod, false, false, ""
		}
		lastErr = err
		// Conditional validators belong to the primary URL; clear before trying mirrors.
		reqETag, reqLastMod = "", ""
	}
	if f, e := os.Open(cache); e == nil { // fall back to stale cache
		defer f.Close()
		return Parse(f), l.ETag, l.LastModified, false, false, lastErr.Error() + " (using cached copy)"
	}
	if l.URL == store.DefaultList {
		if s, err := ParseEmbeddedDefaultList(); err == nil && len(s) > 0 {
			return s, "", "", false, true, lastErr.Error() + " (using embedded default list)"
		}
	}
	return nil, l.ETag, l.LastModified, false, false, lastErr.Error()
}

func (m *Manager) download(ctx context.Context, url, cache, etag, lastMod string) (map[string]struct{}, string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", "", err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastMod != "" {
		req.Header.Set("If-Modified-Since", lastMod)
	}
	resp, err := m.httpClient().Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, lastMod, errNotModified
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return nil, "", "", err
	}
	tmp := cache + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, "", "", err
	}
	lr := &io.LimitedReader{R: resp.Body, N: maxListBytes + 1}
	set := Parse(io.TeeReader(lr, f))
	f.Close()
	if lr.N == 0 {
		os.Remove(tmp)
		return nil, "", "", fmt.Errorf("list exceeds %d MiB safety limit", maxListBytes>>20)
	}
	if len(set) == 0 {
		os.Remove(tmp)
		return nil, "", "", errors.New("no domains found in list")
	}
	if err := os.Rename(tmp, cache); err != nil {
		return nil, "", "", err
	}
	return set, resp.Header.Get("ETag"), resp.Header.Get("Last-Modified"), nil
}

// SyncClients refreshes the client IP -> client id map used for per-client rules and categories.
func (m *Manager) SyncClients() {
	if ips, err := m.Store.ClientIPs(); err == nil {
		m.Matcher.SetClientIPs(ips)
	}
}

func addRule(dst *Rules, kind, norm string, typ RuleType, re *regexp.Regexp) {
	switch {
	case typ == RuleExact && kind == "allow":
		dst.Allow[norm] = struct{}{}
	case typ == RuleExact:
		dst.Block[norm] = struct{}{}
	case kind == "allow":
		dst.AllowRe = append(dst.AllowRe, re)
	default:
		dst.BlockRe = append(dst.BlockRe, re)
	}
}
