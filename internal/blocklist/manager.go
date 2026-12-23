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
	"strconv"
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
	CatalogURL string // optional remote catalog.json URL
	OnRefresh  func() // optional callback invoked after Matcher.Swap (e.g. cache.Flush)

	mu    sync.Mutex
	catMu sync.RWMutex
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

	lists, err := m.Store.Lists()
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
		switch {
		case !l.Enabled:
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
	catStates, err := m.Store.CategoryStates()
	if err != nil {
		return err
	}

	r := Rules{Block: map[string]struct{}{}, Allow: map[string]struct{}{}, Clients: map[string]*Rules{}}
	for _, n := range loaded {
		r.GravitySize += n
	}

	// Partition loaded lists into global lists vs. client-scoped category lists.
	for _, l := range lists {
		if !l.Enabled {
			continue
		}
		if _, ok := loaded[l.ID]; !ok {
			continue
		}
		if l.Category == "" {
			r.GlobalListIDs = append(r.GlobalListIDs, l.ID)
			continue
		}
		st := catStates[l.Category]
		if st == nil || st.Global {
			r.GlobalListIDs = append(r.GlobalListIDs, l.ID)
			continue
		}
		// Client-scoped category: attach this list ID only to its assigned clients.
		r.HasScopedLists = true
		for _, cid := range st.Clients {
			cr := r.Clients[cid]
			if cr == nil {
				cr = &Rules{Block: map[string]struct{}{}, Allow: map[string]struct{}{}}
				r.Clients[cid] = cr
			}
			cr.ExtraListIDs = append(cr.ExtraListIDs, l.ID)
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
			cr := r.Clients[cid]
			if cr == nil {
				cr = &Rules{Block: map[string]struct{}{}, Allow: map[string]struct{}{}}
				r.Clients[cid] = cr
			}
			addRule(cr, ru.Kind, norm, typ, re)
		}
	}
	m.SyncClients()
	m.Matcher.Swap(r)
	if m.OnRefresh != nil {
		m.OnRefresh()
	}
	log.Printf("rules ready: %d gravity domains, %d global exact deny, %d global allow, %d+%d global patterns, %d clients with own rules/categories",
		r.GravitySize, len(r.Block), len(r.Allow), len(r.BlockRe), len(r.AllowRe), len(r.Clients))
	return nil
}

// Run starts fast from gravity as it is, refreshes stale lists, then every `every`.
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
	for {
		select {
		case <-t.C:
			m.SyncCatalog(ctx)
			_ = m.Refresh(ctx, true)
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
