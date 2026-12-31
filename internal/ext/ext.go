// Package ext defines the extension interfaces that decouple BlockerD's
// open-source Community core from optional commercial Pro modules (licensing,
// local AI threat intelligence, LLM analyst, and enterprise Portal SSO).
//
// In pure Community builds, Active() returns nil and all hooks are no-ops.
// Commercial builds register a Plugin via Register() from a build-tagged init().
package ext

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/model"
	"github.com/blockerd-app/blockerd/internal/store"
)

// AuthSession is a browser portal session resolved by an external auth plugin (e.g. SSO).
type AuthSession struct {
	Admin    bool
	ReadOnly bool
	User     *store.SSOSession
}

// Identity describes the authenticated caller on an HTTP request.
type Identity struct {
	Admin      bool
	ReadOnly   bool
	Sync       bool
	Client     string
	AuthMethod string // "token" | "sso" | "none"
	User       *store.SSOSession
}

// PortalRead reports whether the caller has portal-level read access (admin or read-only).
func (id Identity) PortalRead() bool { return id.Admin || id.ReadOnly }

// CoreAPI exposes the minimal set of core API server helpers an extension needs
// to mount routes with consistent authentication, RBAC, and cache invalidation.
type CoreAPI interface {
	Admin(http.HandlerFunc) http.HandlerFunc
	Viewer(http.HandlerFunc) http.HandlerFunc
	Identity(r *http.Request) Identity
	EffectiveMode() string
	ServerID() string
	AdminToken() string
	Store() *store.Store
	Matcher() *blocklist.Matcher
	Cache() *dns.Cache
	LocalDNS() *localdns.Local
	CategoryCatalog() *blocklist.Catalog
	GetUpstreams() []string
	DebugDomain(domain, qtype, client string, resolve bool) (any, error)
	Version() string
	Changed()
	Rebuild(force bool)
}

// Runtime holds live extension callbacks wired into the DNS handler and HTTP API.
type Runtime struct {
	Edition string // e.g. "pro"

	// DNS hot-path threat intelligence hooks (optional)
	CheckSync func(domain, qtype, client string) bool
	Observe   func(q model.Query)

	// Portal SSO & host-guard hooks (optional)
	SSOActive  func(mode string) bool
	AuthCookie func(r *http.Request) (AuthSession, bool)
	AllowHost  func(host string) bool
	AuthInfo   func(mode string) map[string]any

	// MountRoutes registers extension HTTP endpoints onto mux.
	MountRoutes func(mux *http.ServeMux, core CoreAPI)

	// Prune runs periodic retention cleanup for extension tables.
	Prune func(olderThan time.Duration)
}

// InitParams passes core daemon dependencies into Plugin.Init.
type InitParams struct {
	Ctx        context.Context
	Store      *store.Store
	Matcher    *blocklist.Matcher
	Cache      *dns.Cache
	HTTPClient *http.Client
	ServerName string
	Version    string
}

// Plugin is implemented by an optional commercial extension package.
type Plugin interface {
	RegisterFlags()
	Init(p InitParams) *Runtime
}

var (
	regMu  sync.RWMutex
	active Plugin
)

// Register installs the active extension plugin (typically called from init()).
func Register(p Plugin) {
	regMu.Lock()
	active = p
	regMu.Unlock()
}

// Active returns the registered extension plugin, or nil in Community builds.
func Active() Plugin {
	regMu.RLock()
	defer regMu.RUnlock()
	return active
}
