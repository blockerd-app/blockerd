package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	SyncFormat  = "blocker-sync"
	SyncVersion = 1
)

// SyncBundle is the authoritative policy snapshot served by a Primary node at
// GET /api/sync/bundle and reconciled by Replicas. Revision is a deterministic
// SHA-256 content hash over the canonical bundle payload (used as HTTP ETag).
//
// Designed to be forward-compatible with upcoming multi-tenant & RBAC extensions
// (additional top-level sections can be added without breaking v1 replicas).
type SyncBundle struct {
	Format     string           `json:"format"`
	Version    int              `json:"version"`
	Revision   string           `json:"revision"`
	Lists      []ExportList     `json:"lists"`
	Categories []ExportCategory `json:"categories"`
	Rules      []ExportRule     `json:"rules"`
	Clients    []ExportClient   `json:"clients"`
	Upstreams  *[]string        `json:"upstreams,omitempty"`
	LocalDNS   json.RawMessage  `json:"local_dns,omitempty"`
}

// SyncApplyResult summarizes what changed when a Replica reconciled a SyncBundle.
type SyncApplyResult struct {
	ListsChanged     bool `json:"lists_changed"`
	UpstreamsChanged bool `json:"upstreams_changed"`
	LocalDNSChanged  bool `json:"local_dns_changed"`
	Lists            int  `json:"lists"`
	Categories       int  `json:"categories"`
	Rules            int  `json:"rules"`
	Clients          int  `json:"clients"`
}

// Ping verifies that the underlying SQLite store is readable (used by /readyz).
func (s *Store) Ping() error {
	var one int
	return s.readDB().QueryRow(`SELECT 1`).Scan(&one)
}

// ExportSyncBundle produces a deterministic, content-hashed snapshot of all
// filtering policy (lists, categories, rules, clients, upstreams, local DNS).
// Never includes API tokens, license keys, or query logs.
func (s *Store) ExportSyncBundle() (SyncBundle, error) {
	b := SyncBundle{
		Format:     SyncFormat,
		Version:    SyncVersion,
		Lists:      []ExportList{},
		Categories: []ExportCategory{},
		Rules:      []ExportRule{},
		Clients:    []ExportClient{},
	}

	ls, err := s.UserLists()
	if err != nil {
		return b, err
	}
	for _, l := range ls {
		b.Lists = append(b.Lists, ExportList{URL: l.URL, Enabled: l.Enabled})
	}
	sort.Slice(b.Lists, func(i, j int) bool { return b.Lists[i].URL < b.Lists[j].URL })

	cats, err := s.CategoryStates()
	if err != nil {
		return b, err
	}
	for _, c := range cats {
		cids := append([]string(nil), c.Clients...)
		sort.Strings(cids)
		b.Categories = append(b.Categories, ExportCategory{
			ID: c.ID, Enabled: c.Enabled, Global: c.Global, Clients: cids,
		})
	}
	sort.Slice(b.Categories, func(i, j int) bool { return b.Categories[i].ID < b.Categories[j].ID })

	rs, err := s.Rules()
	if err != nil {
		return b, err
	}
	for _, r := range rs {
		cids := append([]string(nil), r.Clients...)
		sort.Strings(cids)
		b.Rules = append(b.Rules, ExportRule{
			Domain: r.Domain, Kind: r.Kind, Global: r.Global, Clients: cids,
		})
	}
	sort.Slice(b.Rules, func(i, j int) bool {
		if b.Rules[i].Domain != b.Rules[j].Domain {
			return b.Rules[i].Domain < b.Rules[j].Domain
		}
		return b.Rules[i].Kind < b.Rules[j].Kind
	})

	cs, err := s.Clients()
	if err != nil {
		return b, err
	}
	for _, c := range cs {
		if c.Auto && !c.Enrolled {
			// Skip transient auto-discovered unnamed clients unless referenced; include all named/configured clients.
			if c.Name == "" || (len(c.IPs) == 1 && c.Name == c.IPs[0]) {
				continue
			}
		}
		ips := append([]string(nil), c.IPs...)
		sort.Strings(ips)
		b.Clients = append(b.Clients, ExportClient{ID: c.ID, Name: c.Name, IPs: ips})
	}
	sort.Slice(b.Clients, func(i, j int) bool { return b.Clients[i].ID < b.Clients[j].ID })

	if ups, ok, err := s.Upstreams(); err != nil {
		return b, err
	} else if ok {
		cp := append([]string(nil), ups...)
		b.Upstreams = &cp
	}

	if rawLocal, err := s.Setting("local_dns"); err != nil {
		return b, err
	} else if strings.TrimSpace(rawLocal) != "" && json.Valid([]byte(rawLocal)) {
		b.LocalDNS = json.RawMessage(strings.TrimSpace(rawLocal))
	}

	b.Revision = computeBundleRevision(b)
	return b, nil
}

func computeBundleRevision(b SyncBundle) string {
	b.Revision = ""
	raw, _ := json.Marshal(b)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// ApplySyncBundle authoritatively reconciles this node's filtering policy with b
// in a single SQLite transaction. Unlike Import (which merges), deletions and
// disables on the Primary are mirrored on the Replica. Local client_tokens and
// query logs are preserved untouched.
func (s *Store) ApplySyncBundle(b SyncBundle) (SyncApplyResult, error) {
	var res SyncApplyResult
	if b.Format != "" && b.Format != SyncFormat {
		return res, fmt.Errorf("unexpected sync format %q", b.Format)
	}
	if b.Version > SyncVersion {
		return res, fmt.Errorf("sync bundle version %d is newer than supported (%d)", b.Version, SyncVersion)
	}

	// Capture current list/category/settings state to detect whether heavy reloads are needed.
	prevLists := map[string]bool{}
	if cur, err := s.UserLists(); err == nil {
		for _, l := range cur {
			prevLists[l.URL] = l.Enabled
		}
	}
	prevCats, _ := s.CategoryStates()
	prevCatsJSON, _ := json.Marshal(prevCats)
	prevUpsRaw, _ := s.Setting("upstreams")
	prevLocalRaw, _ := s.Setting("local_dns")

	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	// 1. Reconcile user blocklist sources (leaving category-owned rows for Mgr.SyncCatalog)
	wantLists := make(map[string]bool, len(b.Lists))
	for _, l := range b.Lists {
		u := strings.TrimSpace(l.URL)
		if u == "" {
			continue
		}
		wantLists[u] = l.Enabled
		if _, err := tx.Exec(`INSERT INTO lists(url, enabled) VALUES(?, ?)
			ON CONFLICT(url) DO UPDATE SET enabled=excluded.enabled WHERE COALESCE(category,'')=''`,
			u, b2i(l.Enabled)); err != nil {
			return res, err
		}
		res.Lists++
	}
	rows, err := tx.Query(`SELECT id, url FROM lists WHERE COALESCE(category,'') = ''`)
	if err != nil {
		return res, err
	}
	var dropListIDs []int64
	for rows.Next() {
		var id int64
		var u string
		if err := rows.Scan(&id, &u); err != nil {
			rows.Close()
			return res, err
		}
		if _, keep := wantLists[u]; !keep {
			dropListIDs = append(dropListIDs, id)
		}
	}
	rows.Close()
	for _, id := range dropListIDs {
		if _, err := tx.Exec(`DELETE FROM lists WHERE id=?`, id); err != nil {
			return res, err
		}
		res.ListsChanged = true
	}
	if len(wantLists) != len(prevLists) {
		res.ListsChanged = true
	} else {
		for u, en := range wantLists {
			if prevEn, ok := prevLists[u]; !ok || prevEn != en {
				res.ListsChanged = true
				break
			}
		}
	}

	// 2. Reconcile configured clients & IPs (preserving client_tokens & auto clients)
	for _, c := range b.Clients {
		if !okID(c.ID) {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO clients(id, name, auto, last_seen) VALUES(?, ?, 0, 0)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, auto=0`, c.ID, c.Name); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM client_ips WHERE client_id=?`, c.ID); err != nil {
			return res, err
		}
		for _, ip := range c.IPs {
			ip = strings.TrimSpace(ip)
			if ip == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO client_ips(ip, client_id) VALUES(?, ?)
				ON CONFLICT(ip) DO UPDATE SET client_id=excluded.client_id`, ip, c.ID); err != nil {
				return res, err
			}
		}
		res.Clients++
	}

	// 3. Reconcile category scopes authoritatively
	if _, err := tx.Exec(`DELETE FROM category_clients`); err != nil {
		return res, err
	}
	if _, err := tx.Exec(`DELETE FROM category_scopes`); err != nil {
		return res, err
	}
	for _, c := range b.Categories {
		if strings.TrimSpace(c.ID) == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO category_scopes(category, enabled, global) VALUES(?, ?, ?)`,
			c.ID, b2i(c.Enabled), b2i(c.Global)); err != nil {
			return res, err
		}
		for _, cid := range c.Clients {
			if _, err := tx.Exec(`INSERT INTO category_clients(category, client_id) VALUES(?, ?) ON CONFLICT DO NOTHING`, c.ID, cid); err != nil {
				return res, err
			}
		}
		res.Categories++
	}

	// 4. Reconcile allow/deny rules authoritatively (deletions on Primary are mirrored)
	if _, err := tx.Exec(`DELETE FROM rule_clients`); err != nil {
		return res, err
	}
	if _, err := tx.Exec(`DELETE FROM rules_v2`); err != nil {
		return res, err
	}
	for _, r := range b.Rules {
		if r.Kind != "allow" && r.Kind != "deny" {
			continue
		}
		dom := strings.TrimSpace(r.Domain)
		if dom == "" {
			continue
		}
		var rid int64
		if err := tx.QueryRow(`INSERT INTO rules_v2(domain, kind, global) VALUES(?, ?, ?) RETURNING id`, dom, r.Kind, b2i(r.Global)).Scan(&rid); err != nil {
			return res, err
		}
		for _, cid := range r.Clients {
			if _, err := tx.Exec(`INSERT INTO rule_clients(rule_id, client_id) VALUES(?, ?) ON CONFLICT DO NOTHING`, rid, cid); err != nil {
				return res, err
			}
		}
		res.Rules++
	}

	// 5. Reconcile upstreams & local_dns settings
	newUpsRaw := ""
	if b.Upstreams != nil {
		enc, _ := json.Marshal(*b.Upstreams)
		newUpsRaw = string(enc)
		if _, err := tx.Exec(`INSERT INTO settings(k,v) VALUES('upstreams',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, newUpsRaw); err != nil {
			return res, err
		}
	} else {
		if _, err := tx.Exec(`DELETE FROM settings WHERE k='upstreams'`); err != nil {
			return res, err
		}
	}
	if newUpsRaw != prevUpsRaw {
		res.UpstreamsChanged = true
	}

	newLocalRaw := strings.TrimSpace(string(b.LocalDNS))
	if newLocalRaw != "" && json.Valid([]byte(newLocalRaw)) {
		if _, err := tx.Exec(`INSERT INTO settings(k,v) VALUES('local_dns',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, newLocalRaw); err != nil {
			return res, err
		}
	} else {
		newLocalRaw = ""
		if _, err := tx.Exec(`DELETE FROM settings WHERE k='local_dns'`); err != nil {
			return res, err
		}
	}
	if newLocalRaw != strings.TrimSpace(prevLocalRaw) {
		res.LocalDNSChanged = true
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}

	// Check if categories changed so Replica knows whether to sync/download category feeds.
	newCats, _ := s.CategoryStates()
	newCatsJSON, _ := json.Marshal(newCats)
	if string(newCatsJSON) != string(prevCatsJSON) {
		res.ListsChanged = true
	}

	return res, nil
}
