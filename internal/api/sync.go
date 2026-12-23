package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

// ---- Health & Readiness Probes ----

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	role := "primary"
	if s.Syncer != nil {
		role = "replica"
	}
	writeJSON(w, map[string]any{
		"ok":      true,
		"version": Version,
		"role":    role,
	})
}

func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	role := "primary"
	if s.Syncer != nil {
		role = "replica"
	}
	if s.Ready != nil && !s.Ready() {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":     false,
			"role":   role,
			"reason": "not ready",
		})
		return
	}
	if s.Store != nil {
		if err := s.Store.Ping(); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     false,
				"role":   role,
				"reason": "store unavailable",
			})
			return
		}
	}
	dbKind := string(store.DialectSQLite)
	if s.Store != nil {
		dbKind = string(s.Store.Dialect())
	}
	resp := map[string]any{
		"ok":      true,
		"version": Version,
		"role":    role,
		"db":      dbKind,
	}
	if s.Syncer != nil {
		st := s.Syncer.Status()
		resp["sync_primary"] = st.PrimaryURL
		resp["sync_revision"] = st.Revision
		if !st.LastSync.IsZero() {
			resp["last_sync"] = st.LastSync.UTC().Format(time.RFC3339)
		}
		if st.LastError != "" {
			resp["sync_error"] = st.LastError
		}
	}
	writeJSON(w, resp)
}

// ---- Primary Sync Endpoint ----

func (s *Server) syncBundle(w http.ResponseWriter, r *http.Request) {
	id := who(r)
	if !id.admin && !id.sync {
		http.Error(w, "admin or sync token required", http.StatusForbidden)
		return
	}
	bundle, err := s.Store.ExportSyncBundle()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	etag := `"` + bundle.Revision + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-store")
	if etagMatches(r.Header.Get("If-None-Match"), bundle.Revision) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, bundle)
}

func (s *Server) syncStatus(w http.ResponseWriter, _ *http.Request) {
	if s.Syncer == nil {
		b, err := s.Store.ExportSyncBundle()
		rev := ""
		if err == nil {
			rev = b.Revision
		}
		writeJSON(w, map[string]any{
			"role":     "primary",
			"revision": rev,
		})
		return
	}
	writeJSON(w, s.Syncer.Status())
}

func etagMatches(header, rev string) bool {
	if header == "" || rev == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		tag := strings.TrimSpace(part)
		tag = strings.TrimPrefix(tag, "W/")
		tag = strings.Trim(tag, `"`)
		if tag == rev || tag == "*" {
			return true
		}
	}
	return false
}

// ---- Replica Sync Client ----

// SyncStatus reports the current synchronization state of a Replica node.
type SyncStatus struct {
	Role       string    `json:"role"`
	PrimaryURL string    `json:"primary_url"`
	Revision   string    `json:"revision,omitempty"`
	LastSync   time.Time `json:"last_sync,omitempty"`
	LastError  string    `json:"last_error,omitempty"`
	SyncCount  uint64    `json:"sync_count"`
}

// ReplicaSyncer periodically pulls authoritative SyncBundles from a Primary node
// using ETag conditional requests (304 Not Modified when unchanged) and applies
// them locally without interrupting the DNS hot path.
type ReplicaSyncer struct {
	PrimaryURL       string
	Token            string
	Interval         time.Duration
	Client           *http.Client
	Store            *store.Store
	Mgr              *blocklist.Manager
	DNS              *dns.Handler
	DefaultUpstreams []string
	Cache            *dns.Cache
	OnLocalDNSChange func() // optional callback when local_dns setting changes

	mu        sync.RWMutex
	revision  string
	lastSync  time.Time
	lastErr   string
	syncCount uint64
}

func (rs *ReplicaSyncer) Status() SyncStatus {
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	return SyncStatus{
		Role:       "replica",
		PrimaryURL: rs.PrimaryURL,
		Revision:   rs.revision,
		LastSync:   rs.lastSync,
		LastError:  rs.lastErr,
		SyncCount:  rs.syncCount,
	}
}

func (rs *ReplicaSyncer) httpClient() *http.Client {
	if rs.Client != nil {
		return rs.Client
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// SyncOnce performs a single conditional pull from PrimaryURL/api/sync/bundle.
// Returns changed=false on 304 Not Modified.
func (rs *ReplicaSyncer) SyncOnce(ctx context.Context) (changed bool, rev string, err error) {
	base := strings.TrimRight(strings.TrimSpace(rs.PrimaryURL), "/")
	if base == "" {
		return false, "", fmt.Errorf("sync primary URL is empty")
	}

	rs.mu.RLock()
	curRev := rs.revision
	rs.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/sync/bundle", nil)
	if err != nil {
		rs.recordErr(err)
		return false, curRev, err
	}
	if tok := strings.TrimSpace(rs.Token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if curRev != "" {
		req.Header.Set("If-None-Match", `"`+curRev+`"`)
	}

	resp, err := rs.httpClient().Do(req)
	if err != nil {
		rs.recordErr(err)
		return false, curRev, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		rs.mu.Lock()
		rs.lastSync = time.Now()
		rs.lastErr = ""
		rs.mu.Unlock()
		return false, curRev, nil
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		err = fmt.Errorf("primary returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		rs.recordErr(err)
		return false, curRev, err
	}

	var bundle store.SyncBundle
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&bundle); err != nil {
		err = fmt.Errorf("decode sync bundle: %w", err)
		rs.recordErr(err)
		return false, curRev, err
	}

	applyRes, err := rs.Store.ApplySyncBundle(bundle)
	if err != nil {
		rs.recordErr(err)
		return false, curRev, err
	}

	if rs.Mgr != nil {
		if applyRes.ListsChanged {
			rs.Mgr.SyncCatalog(ctx)
		}
		if err := rs.Mgr.Refresh(ctx, false); err != nil {
			log.Printf("replica sync refresh: %v", err)
		}
		rs.Mgr.SyncClients()
	}
	if applyRes.UpstreamsChanged && rs.DNS != nil {
		if bundle.Upstreams != nil {
			rs.DNS.SetUpstreams(*bundle.Upstreams)
		} else if len(rs.DefaultUpstreams) > 0 {
			rs.DNS.SetUpstreams(rs.DefaultUpstreams)
		}
	}
	if applyRes.LocalDNSChanged && rs.OnLocalDNSChange != nil {
		rs.OnLocalDNSChange()
	}
	if rs.Cache != nil {
		rs.Cache.Flush()
	}

	rs.mu.Lock()
	rs.revision = bundle.Revision
	rs.lastSync = time.Now()
	rs.lastErr = ""
	rs.syncCount++
	rs.mu.Unlock()

	log.Printf("replica sync applied rev=%s (rules=%d lists=%d categories=%d clients=%d listsChanged=%v)",
		bundle.Revision, applyRes.Rules, applyRes.Lists, applyRes.Categories, applyRes.Clients, applyRes.ListsChanged)
	return true, bundle.Revision, nil
}

func (rs *ReplicaSyncer) recordErr(err error) {
	rs.mu.Lock()
	rs.lastErr = err.Error()
	rs.mu.Unlock()
}

// Run performs an immediate sync and then polls Primary every Interval until ctx is cancelled.
func (rs *ReplicaSyncer) Run(ctx context.Context) {
	interval := rs.Interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if _, _, err := rs.SyncOnce(ctx); err != nil && ctx.Err() == nil {
		log.Printf("replica initial sync (%s): %v", rs.PrimaryURL, err)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if _, _, err := rs.SyncOnce(ctx); err != nil && ctx.Err() == nil {
				log.Printf("replica sync (%s): %v", rs.PrimaryURL, err)
			}
		case <-ctx.Done():
			return
		}
	}
}
