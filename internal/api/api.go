package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/alerts"
	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/discovery"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/ext"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/model"
	"github.com/blockerd-app/blockerd/internal/store"
	"github.com/blockerd-app/blockerd/internal/sysdns"
)

type Server struct {
	Store             *store.Store
	Matcher           *blocklist.Matcher
	Mgr               *blocklist.Manager
	DNS               *dns.Handler
	LocalDNS          *localdns.Local
	Discoverer        *discovery.Discoverer
	EncryptedDNS      *dns.EncryptedManager
	Alerts            *alerts.Manager
	DefaultUpstreams  []string
	DefaultRetainDays int
	Cache             *dns.Cache
	Hub               *Hub
	Ext               *ext.Runtime // optional commercial Pro extension hooks (nil in Community OSS)
	UI                fs.FS

	Token         string   // if set, /api/* (except /api/discovery) needs it
	SyncToken     string   // optional dedicated read-only token for GET /api/sync/bundle and /metrics
	MetricsPublic bool     // allow unauthenticated GET /metrics scraping on internal networks
	Pprof         bool     // opt-in Go runtime pprof handlers under /debug/pprof/ (admin-authenticated)
	AllowedHosts  []string // additional allowed HTTP Host header patterns (e.g. "dns.corp.internal", "*.corp.internal", "*")
	Ready         func() bool
	LogDropped    func() uint64
	OnPolicyBump  func(rev int64) // optional hook notified when this node bumps shared policy_rev
	Syncer        *ReplicaSyncer
	Name         string
	ID      string // stable server id (clients key their token by it, so IP changes are harmless)
	DNSPort int    // port clients should use for DNS (as seen from the network)
	DoHPort int    // port clients should use for DNS-over-HTTPS, 0 if disabled

	EnrollMode string // auto | approve | off: how clients get a token
	Mode       string // standalone | server (defaults to "server" when unset)
	enr        enrollState
	IsDev      bool
	netMu      sync.RWMutex
	UsePF      bool
	SysDNS     bool
	PFPort     int
	DataDir    string
	upd        updateState
}

// Version is the build version reported by /api/discovery (overridden via -ldflags).
var Version = "1.0.3"

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("GET /metrics", s.metrics)
	mux.HandleFunc("GET /api/discovery", s.discovery)
	mux.HandleFunc("GET /api/auth/info", s.authInfo)
	mux.HandleFunc("GET /api/sync/bundle", s.syncBundle)
	mux.HandleFunc("GET /api/sync/status", s.viewer(s.syncStatus))
	mux.HandleFunc("GET /api/summary", s.viewer(s.summary))
	mux.HandleFunc("GET /api/top", s.viewer(s.top))
	mux.HandleFunc("GET /api/stats/clients", s.viewer(s.clientStats))
	mux.HandleFunc("GET /api/export", s.admin(s.exportData))
	mux.HandleFunc("POST /api/import", s.admin(s.importData))
	mux.HandleFunc("POST /api/import/migrate", s.admin(s.importMigrate))
	mux.HandleFunc("GET /api/timeline", s.viewer(s.timeline))
	mux.HandleFunc("GET /api/queries", s.queries)
	mux.HandleFunc("GET /api/queries/breakdown", s.queryBreakdown)
	mux.HandleFunc("DELETE /api/queries", s.admin(s.deleteQueries))
	mux.HandleFunc("GET /api/queries/retention", s.viewer(s.getQueryRetention))
	mux.HandleFunc("PUT /api/queries/retention", s.admin(s.setQueryRetention))
	mux.HandleFunc("GET /api/stream", s.stream)
	mux.HandleFunc("GET /api/blocking", s.getBlocking)
	mux.HandleFunc("PUT /api/blocking", s.setBlocking)
	mux.HandleFunc("GET /api/lists", s.viewer(s.lists))
	mux.HandleFunc("POST /api/lists", s.admin(s.addList))
	mux.HandleFunc("POST /api/lists/refresh", s.admin(s.refreshLists))
	mux.HandleFunc("PATCH /api/lists/{id}", s.admin(s.patchList))
	mux.HandleFunc("DELETE /api/lists/{id}", s.admin(s.deleteList))
	mux.HandleFunc("GET /api/categories", s.viewer(s.listCategories))
	mux.HandleFunc("PUT /api/categories/{id}", s.admin(s.setCategory))
	mux.HandleFunc("POST /api/categories/refresh", s.admin(s.refreshCategories))
	mux.HandleFunc("GET /api/services", s.viewer(s.listServices))
	mux.HandleFunc("PUT /api/services/{id}", s.admin(s.setService))
	mux.HandleFunc("GET /api/safesearch", s.viewer(s.listSafeSearch))
	mux.HandleFunc("PUT /api/safesearch/{id}", s.admin(s.setSafeSearch))
	mux.HandleFunc("GET /api/rules", s.rules)
	mux.HandleFunc("POST /api/rules", s.addRule)
	mux.HandleFunc("PATCH /api/rules/{id}", s.admin(s.patchRule))
	mux.HandleFunc("DELETE /api/rules/{id}", s.deleteRule)
	mux.HandleFunc("GET /api/clients", s.viewer(s.listClients))
	mux.HandleFunc("POST /api/clients", s.admin(s.createClient))
	mux.HandleFunc("POST /api/clients/discover", s.admin(s.discoverClients))
	mux.HandleFunc("POST /api/clients/heartbeat", s.heartbeat)
	mux.HandleFunc("PATCH /api/clients/{id}", s.admin(s.patchClient))
	mux.HandleFunc("PUT /api/clients/{id}/blocking", s.admin(s.setClientBlocking))
	mux.HandleFunc("DELETE /api/clients/{id}", s.admin(s.deleteClient))
	mux.HandleFunc("GET /api/groups", s.viewer(s.listGroups))
	mux.HandleFunc("POST /api/groups", s.admin(s.createGroup))
	mux.HandleFunc("PUT /api/groups/{id}", s.admin(s.updateGroup))
	mux.HandleFunc("DELETE /api/groups/{id}", s.admin(s.deleteGroup))
	mux.HandleFunc("GET /api/schedules", s.viewer(s.listSchedules))
	mux.HandleFunc("POST /api/schedules", s.admin(s.createSchedule))
	mux.HandleFunc("PUT /api/schedules/{id}", s.admin(s.updateSchedule))
	mux.HandleFunc("DELETE /api/schedules/{id}", s.admin(s.deleteSchedule))
	mux.HandleFunc("GET /api/cache", s.viewer(s.cacheInfo))
	mux.HandleFunc("POST /api/cache/flush", s.admin(s.flushCache))
	mux.HandleFunc("DELETE /api/cache", s.admin(s.deleteCache))
	mux.HandleFunc("GET /api/debug/domain", s.debugDomain)
	mux.HandleFunc("GET /api/upstreams", s.viewer(s.getUpstreams))
	mux.HandleFunc("PUT /api/upstreams", s.admin(s.setUpstreams))
	mux.HandleFunc("POST /api/upstreams/reset", s.admin(s.resetUpstreams))
	mux.HandleFunc("GET /api/local-dns/records", s.viewer(s.handleLocalDNS))
	mux.HandleFunc("POST /api/local-dns/records", s.admin(s.handleLocalDNS))
	mux.HandleFunc("DELETE /api/local-dns/records/{id}", s.admin(s.handleLocalDNS))
	mux.HandleFunc("GET /api/local-dns/config", s.viewer(s.handleLocalDNS))
	mux.HandleFunc("PUT /api/local-dns/config", s.admin(s.handleLocalDNS))
	mux.HandleFunc("GET /api/encrypted-dns", s.viewer(s.getEncryptedDNS))
	mux.HandleFunc("PUT /api/encrypted-dns", s.admin(s.setEncryptedDNS))
	mux.HandleFunc("POST /api/encrypted-dns/generate-selfsigned", s.admin(s.generateSelfSignedCert))
	mux.HandleFunc("GET /api/encrypted-dns/mobileconfig", s.viewer(s.downloadMobileConfig))
	mux.HandleFunc("GET /api/alerts", s.viewer(s.listAlerts))
	mux.HandleFunc("POST /api/alerts", s.admin(s.createAlert))
	mux.HandleFunc("PUT /api/alerts/{id}", s.admin(s.updateAlert))
	mux.HandleFunc("DELETE /api/alerts/{id}", s.admin(s.deleteAlert))
	mux.HandleFunc("POST /api/alerts/{id}/test", s.admin(s.testAlert))
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("POST /api/enroll", s.enroll)
	mux.HandleFunc("GET /api/enrollments", s.viewer(s.listPending))
	mux.HandleFunc("POST /api/enrollments/{id}/approve", s.admin(s.approve))
	mux.HandleFunc("DELETE /api/enrollments/{id}", s.admin(s.deny))
	mux.HandleFunc("POST /api/clients/{id}/token", s.admin(s.issueToken))
	mux.HandleFunc("GET /api/pfstatus", s.viewer(s.pfStatus))
	mux.HandleFunc("POST /api/network", s.admin(s.updateNetwork))
	mux.HandleFunc("GET /api/update", s.viewer(s.getUpdateStatus))
	mux.HandleFunc("PUT /api/update", s.admin(s.setUpdateConfig))
	mux.HandleFunc("POST /api/update/check", s.admin(s.checkUpdateNow))
	if s.Pprof {
		mux.HandleFunc("GET /debug/pprof/", s.admin(pprof.Index))
		mux.HandleFunc("GET /debug/pprof/cmdline", s.admin(pprof.Cmdline))
		mux.HandleFunc("GET /debug/pprof/profile", s.admin(pprof.Profile))
		mux.HandleFunc("GET /debug/pprof/symbol", s.admin(pprof.Symbol))
		mux.HandleFunc("POST /debug/pprof/symbol", s.admin(pprof.Symbol))
		mux.HandleFunc("GET /debug/pprof/trace", s.admin(pprof.Trace))
		mux.HandleFunc("GET /debug/pprof/{profile}", s.admin(pprof.Index))
	}
	if s.Ext != nil && s.Ext.MountRoutes != nil {
		s.Ext.MountRoutes(mux, coreAPIAdapter{s})
	}
	mux.Handle("/", spa(s.UI))
	return guard(s.IsDev, s.AllowedHosts, s.extHostAllowed, s.auth(mux))
}

func (s *Server) extHostAllowed(host string) bool {
	return s.Ext != nil && s.Ext.AllowHost != nil && s.Ext.AllowHost(host)
}

func (s *Server) authInfo(w http.ResponseWriter, r *http.Request) {
	if s.Ext != nil && s.Ext.AuthInfo != nil {
		resp := s.Ext.AuthInfo(s.effectiveMode())
		if resp != nil {
			if _, ok := resp["auth_required"]; !ok {
				ssoOn, _ := resp["sso_enabled"].(bool)
				resp["auth_required"] = s.Token != "" || ssoOn
			}
			writeJSON(w, resp)
			return
		}
	}
	writeJSON(w, map[string]any{
		"sso_enabled":       false,
		"provider":          "",
		"provider_name":     "",
		"allow_token_login": true,
		"auth_required":     s.Token != "",
		"mode":              s.effectiveMode(),
		"pro_available":     s.Ext != nil,
	})
}

// coreAPIAdapter exposes *Server to extension plugins via ext.CoreAPI.
type coreAPIAdapter struct{ s *Server }

func (a coreAPIAdapter) Admin(h http.HandlerFunc) http.HandlerFunc  { return a.s.admin(h) }
func (a coreAPIAdapter) Viewer(h http.HandlerFunc) http.HandlerFunc { return a.s.viewer(h) }
func (a coreAPIAdapter) EffectiveMode() string                      { return a.s.effectiveMode() }
func (a coreAPIAdapter) ServerID() string                           { return a.s.ID }
func (a coreAPIAdapter) AdminToken() string                         { return a.s.Token }
func (a coreAPIAdapter) Store() *store.Store         { return a.s.Store }
func (a coreAPIAdapter) Matcher() *blocklist.Matcher { return a.s.Matcher }
func (a coreAPIAdapter) Cache() *dns.Cache           { return a.s.Cache }
func (a coreAPIAdapter) LocalDNS() *localdns.Local   { return a.s.LocalDNS }
func (a coreAPIAdapter) CategoryCatalog() *blocklist.Catalog {
	if a.s.Mgr == nil {
		return nil
	}
	return a.s.Mgr.GetCatalog()
}
func (a coreAPIAdapter) GetUpstreams() []string {
	resp := a.s.currentUpstreamsResponse()
	return resp.Upstreams
}
func (a coreAPIAdapter) DebugDomain(domain, qtype, client string, resolve bool) (any, error) {
	return a.s.runDebugDomain(domain, qtype, client, resolve, "")
}
func (a coreAPIAdapter) Version() string    { return Version }
func (a coreAPIAdapter) Changed()           { a.s.changed() }
func (a coreAPIAdapter) Rebuild(force bool) { a.s.rebuild(force) }
func (a coreAPIAdapter) Identity(r *http.Request) ext.Identity {
	id := who(r)
	return ext.Identity{
		Admin:      id.admin,
		ReadOnly:   id.readonly,
		Sync:       id.sync,
		Client:     id.client,
		AuthMethod: id.authMethod,
		User:       id.user,
	}
}

func (s *Server) handleLocalDNS(w http.ResponseWriter, r *http.Request) {
	if s.LocalDNS == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("local DNS is not enabled"))
		return
	}
	http.StripPrefix("/api/local-dns", localdns.NewAPI(s.LocalDNS).Handler()).ServeHTTP(w, r)
}

// guard blocks DNS-rebinding (Host must be an IP literal, localhost, *.local, or explicitly
// listed in allowedHosts / SSO base URL) and cross-site writes (Origin, when present, must match Host,
// except for SAML 2.0 ACS POST callbacks which are cross-origin by specification and verified via XML-DSig).
// Unauthenticated load-balancer probes (/healthz, /readyz) and Prometheus /metrics bypass host-rebinding checks.
func guard(isDev bool, allowedHosts []string, extraCheck func(string) bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		if !hostAllowed(host, allowedHosts) && (extraCheck == nil || !extraCheck(host)) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if !isDev && r.Method != http.MethodGet && r.Method != http.MethodHead && r.URL.Path != "/api/auth/saml/acs" {
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "forbidden origin", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func hostAllowed(host string, extra []string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".local") || net.ParseIP(host) != nil {
		return true
	}
	for _, pat := range extra {
		p := strings.ToLower(strings.TrimSpace(pat))
		if p == "" {
			continue
		}
		if p == "*" || p == host {
			return true
		}
		if strings.HasPrefix(p, "*.") {
			suffix := p[1:] // ".corp.internal"
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
		}
	}
	return false
}

func spa(ui fs.FS) http.Handler {
	files := http.FileServer(http.FS(ui))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(ui, p); err != nil {
			r2 := *r
			r2.URL = &url.URL{Path: "/"}
			files.ServeHTTP(w, &r2)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) { http.Error(w, err.Error(), code) }

func sinceMs(r *http.Request) int64 {
	h, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if h <= 0 {
		h = 24
	}
	return time.Now().Add(-time.Duration(h) * time.Hour).UnixMilli()
}

func intParam(r *http.Request, k string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil && v > 0 {
		return v
	}
	return def
}

func (s *Server) rebuild(force bool) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = s.Mgr.Refresh(ctx, force)
	}()
}

// ---- stats ----

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.Store.Summary(sinceMs(r))
	if err != nil {
		fail(w, 500, err)
		return
	}
	pct := 0.0
	if sum.Total > 0 {
		pct = float64(sum.Blocked) * 100 / float64(sum.Total)
	}
	writeJSON(w, map[string]any{
		"total": sum.Total, "blocked": sum.Blocked, "cached": sum.Cached,
		"unique_domains": sum.UniqueDomains, "percent_blocked": pct,
		"blocklist_size": s.Matcher.Size(), "enabled": s.Matcher.Enabled(), "until": untilMs(s.Matcher),
	})
}

func (s *Server) top(w http.ResponseWriter, r *http.Request) {
	// ?status=all|blocked|allowed (the older ?blocked=1 still means blocked, else allowed)
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "allowed"
		if r.URL.Query().Get("blocked") == "1" {
			status = "blocked"
		}
	}
	rows, err := s.Store.Top(sinceMs(r), status, intParam(r, "limit", 10))
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, rows)
}

func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	hours := intParam(r, "hours", 24)
	bucket := 10 * time.Minute
	if hours > 24 {
		bucket = time.Hour
	}
	rows, err := s.Store.Timeline(sinceMs(r), bucket)
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, rows)
}

// GET /api/queries?page=1&limit=100&search=text&blocked=1|0&client=id-or-ip
// At most 100 rows per page. Clients only ever see their own queries.
func (s *Server) queries(w http.ResponseWriter, r *http.Request) {
	limit := min(intParam(r, "limit", 100), 100)
	page := intParam(r, "page", 1)
	f := store.QueryFilter{Search: strings.TrimSpace(r.URL.Query().Get("search"))}
	switch r.URL.Query().Get("blocked") {
	case "1":
		t := true
		f.Blocked = &t
	case "0":
		t := false
		f.Blocked = &t
	}
	if id := who(r); !id.portalRead() {
		ips, err := s.Store.ClientIPList(id.client)
		if err != nil {
			fail(w, 500, err)
			return
		}
		f.Restrict, f.IPs = true, ips
	} else if clientParam := strings.TrimSpace(r.URL.Query().Get("client")); clientParam != "" {
		ips, err := s.Store.ResolveClientFilterIPs(clientParam)
		if err != nil {
			fail(w, 500, err)
			return
		}
		f.Restrict, f.IPs = true, ips
	}
	rows, total, capped, err := s.Store.Page(f, limit, (page-1)*limit)
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, map[string]any{"rows": rows, "total": total, "capped": capped, "page": page, "limit": limit})
}

// GET /api/queries/breakdown?hours=24&search=text&blocked=1|0&client=id-or-ip
// Returns aggregated outcome, qtype, and upstream distributions for the Query Log charts.
func (s *Server) queryBreakdown(w http.ResponseWriter, r *http.Request) {
	hours := intParam(r, "hours", 24)
	if r.URL.Query().Get("hours") == "0" {
		hours = 0
	}
	if hours > 24*90 {
		hours = 24 * 90
	}
	var sinceMs int64
	if hours > 0 {
		sinceMs = time.Now().Add(-time.Duration(hours) * time.Hour).UnixMilli()
	}

	f := store.QueryFilter{Search: strings.TrimSpace(r.URL.Query().Get("search"))}
	switch r.URL.Query().Get("blocked") {
	case "1":
		t := true
		f.Blocked = &t
	case "0":
		t := false
		f.Blocked = &t
	}
	if id := who(r); !id.portalRead() {
		ips, err := s.Store.ClientIPList(id.client)
		if err != nil {
			fail(w, 500, err)
			return
		}
		f.Restrict, f.IPs = true, ips
	} else if clientParam := strings.TrimSpace(r.URL.Query().Get("client")); clientParam != "" {
		ips, err := s.Store.ResolveClientFilterIPs(clientParam)
		if err != nil {
			fail(w, 500, err)
			return
		}
		f.Restrict, f.IPs = true, ips
	}
	bd, err := s.Store.Breakdown(f, sinceMs)
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, map[string]any{
		"total":     bd.Total,
		"hours":     hours,
		"outcomes":  bd.Outcomes,
		"qtypes":    bd.QTypes,
		"upstreams": bd.Upstreams,
	})
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, errors.New("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch, cancel := s.Hub.Subscribe()
	defer cancel()
	fmt.Fprint(w, ": connected\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case q := <-ch:
			if id := who(r); !id.portalRead() && s.Matcher.ClientOf(q.Client) != id.client {
				continue // clients only see their own queries
			}
			b, _ := json.Marshal(q)
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
	}
}

// ---- blocking toggle ----

func untilMs(m *blocklist.Matcher) int64 {
	if u := m.Until(); !u.IsZero() {
		return u.UnixMilli()
	}
	return 0
}

// blockingState: cid == "" is the server-wide state; otherwise the state for that client.
func (s *Server) blockingState(cid string) map[string]any {
	if cid == "" {
		return map[string]any{"enabled": s.Matcher.Enabled(), "until": untilMs(s.Matcher)}
	}
	until, paused := s.Matcher.ClientPause(cid)
	var u int64
	if paused && !until.IsZero() {
		u = until.UnixMilli()
	}
	return map[string]any{"enabled": s.Matcher.Enabled() && !paused, "until": u, "self": true}
}

// GET /api/blocking[?self=1]
func (s *Server) getBlocking(w http.ResponseWriter, r *http.Request) {
	cid := ""
	if r.URL.Query().Get("self") == "1" || !who(r).portalRead() {
		var err error
		if cid, err = s.caller(r); status(w, err) {
			return
		}
	}
	writeJSON(w, s.blockingState(cid))
}

// PUT {"enabled":false,"seconds":300,"self":true}
// self=true pauses only the calling client; otherwise everyone. seconds 0 = until resumed.
func (s *Server) setBlocking(w http.ResponseWriter, r *http.Request) {
	if who(r).readonly && !who(r).admin {
		fail(w, 403, errors.New("read-only role cannot change protection state"))
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
		Seconds int  `json:"seconds"`
		Self    bool `json:"self"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, 400, err)
		return
	}
	if body.Seconds > 86400 {
		fail(w, 400, errors.New("pause for at most 24 hours"))
		return
	}
	if !who(r).admin {
		body.Self = true // clients can only pause themselves
	}
	if body.Self {
		cid, err := s.caller(r)
		if status(w, err) {
			return
		}
		if body.Enabled {
			s.Matcher.ResumeClient(cid)
		} else {
			s.Matcher.PauseClient(cid, time.Duration(body.Seconds)*time.Second)
		}
		writeJSON(w, s.blockingState(cid))
		return
	}
	switch {
	case !body.Enabled && body.Seconds > 0:
		s.Matcher.DisableFor(time.Duration(body.Seconds) * time.Second)
		_ = s.Store.SetSetting("blocking", "on") // a restart ends a timed pause
	default:
		s.Matcher.SetEnabled(body.Enabled)
		v := "on"
		if !body.Enabled {
			v = "off"
		}
		_ = s.Store.SetSetting("blocking", v)
	}
	s.Cache.Flush()
	writeJSON(w, s.blockingState(""))
}

// ---- lists ----

func (s *Server) effectiveMode() string {
	if s.Mode == "standalone" {
		return "standalone"
	}
	return "server"
}

func (s *Server) lists(w http.ResponseWriter, r *http.Request) {
	l, err := s.Store.UserLists()
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, l)
}

func (s *Server) addList(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, 400, err)
		return
	}
	u, err := url.Parse(strings.TrimSpace(body.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fail(w, 400, errors.New("enter a full http(s) URL"))
		return
	}
	if err := s.Store.AddList(u.String()); err != nil {
		fail(w, 500, err)
		return
	}
	s.rebuild(false)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) refreshLists(w http.ResponseWriter, r *http.Request) {
	s.rebuild(true)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) patchList(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 400, err)
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, 400, err)
		return
	}
	if err := s.Store.SetListEnabled(id, body.Enabled); err != nil {
		fail(w, 500, err)
		return
	}
	s.rebuild(false)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if err := s.Store.DeleteList(id); err != nil {
		fail(w, 500, err)
		return
	}
	s.rebuild(false)
	w.WriteHeader(http.StatusNoContent)
}

// discovery is unauthenticated: clients learn the DNS port, mode, and whether a token is needed.
func (s *Server) discovery(w http.ResponseWriter, r *http.Request) {
	dbKind := string(store.DialectSQLite)
	if s.Store != nil {
		dbKind = string(s.Store.Dialect())
	}
	edition := "community"
	if s.Ext != nil && s.Ext.Edition != "" {
		edition = s.Ext.Edition
	}
	resp := map[string]any{"id": s.ID, "name": s.Name, "version": Version, "edition": edition, "mode": s.effectiveMode(), "db": dbKind, "dns_port": s.DNSPort, "auth_required": s.Token != "", "enroll": s.enrollMode()}
	if s.DoHPort > 0 {
		resp["doh_port"] = s.DoHPort
		resp["doh_path"] = "/dns-query"
	}
	writeJSON(w, resp)
}

// pfStatus returns whether pf is enabled and active by checking pf anchor rules are in place
func (s *Server) pfStatus(w http.ResponseWriter, r *http.Request) {
	s.netMu.RLock()
	usePF := s.UsePF
	sysDNS := s.SysDNS
	port := s.PFPort
	s.netMu.RUnlock()
	if port <= 0 {
		port = s.DNSPort
	}
	pfActive := port > 0 && sysdns.PFRuleActive(port)
	st := model.NetStatus{
		PF:       usePF || pfActive,
		PFPort:   port,
		PFActive: pfActive,
		SysDNS:   sysDNS,
	}
	if s.DNS != nil {
		st.RemoteDNS = s.DNS.GetRemoteDNS()
	}
	writeJSON(w, st)
}

// POST /api/network
func (s *Server) updateNetwork(w http.ResponseWriter, r *http.Request) {
	var req model.NetworkReq // {PF *bool, SysDNS *bool, LanIf *string, RemoteDNS *string}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req) != nil {
		http.Error(w, "bad json", 400)
		return
	}

	var remoteNorm string
	if req.RemoteDNS != nil {
		var err error
		remoteNorm, err = dns.NormalizeRemoteDNS(*req.RemoteDNS)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	if req.PF != nil || req.SysDNS != nil || req.LanIf != nil {
		if err := sysdns.ApplyNetwork(req, s.DataDir, s.PFPort); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		s.netMu.Lock()
		if req.PF != nil {
			s.UsePF = *req.PF
		}
		if req.SysDNS != nil {
			s.SysDNS = *req.SysDNS
		}
		s.netMu.Unlock()
	}

	if req.RemoteDNS != nil {
		if s.DNS != nil {
			s.DNS.SetRemoteDNS(remoteNorm)
		}
		if s.Store != nil {
			if remoteNorm == "" {
				_ = s.Store.DeleteSetting("remote_dns")
			} else {
				_ = s.Store.SetSetting("remote_dns", remoteNorm)
			}
		}
		if s.Cache != nil {
			s.Cache.Flush()
		}
		if remoteNorm == "" {
			log.Printf("remote dns forwarding disabled (local filtering active)")
		} else {
			log.Printf("remote dns forwarding -> %s", remoteNorm)
		}
	}
	w.WriteHeader(204)
}
