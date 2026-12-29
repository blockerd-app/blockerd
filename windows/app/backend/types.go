package backend

// Package backend is the Windows/Linux desktop client's Go backend: a port of the
// macOS app's AppModel/Net.swift logic (discovery, enrollment, pause, rules, DNS
// routing) as a plain Go state machine that the Wails frontend binds to.

// AppVersion is injected at build time via -ldflags "-X app/backend.AppVersion=...".
var AppVersion = "0.0.0-dev"

// DiscoveryInfo mirrors blockerd's GET /api/discovery response.
type DiscoveryInfo struct {
	ID           string `json:"id,omitempty"`
	Name         string `json:"name"`
	Version      string `json:"version,omitempty"`
	Mode         string `json:"mode,omitempty"`
	DNSPort      int    `json:"dns_port"`
	AuthRequired bool   `json:"auth_required"`
	Enroll       string `json:"enroll,omitempty"`
	DoHPort      int    `json:"doh_port,omitempty"`
	DoHPath      string `json:"doh_path,omitempty"`
}

// SummaryStats mirrors GET /api/summary (best-effort; nil in client-only mode).
type SummaryStats struct {
	Total          int     `json:"total"`
	Blocked        int     `json:"blocked"`
	Cached         int     `json:"cached"`
	UniqueDomains  int     `json:"unique_domains"`
	PercentBlocked float64 `json:"percent_blocked"`
	BlocklistSize  int     `json:"blocklist_size"`
}

// RecentQuery mirrors one row of GET /api/queries.
type RecentQuery struct {
	Time    string  `json:"time"`
	Domain  string  `json:"domain"`
	QType   string  `json:"qtype"`
	Blocked bool    `json:"blocked"`
	Cached  bool    `json:"cached"`
	Ms      float64 `json:"ms"`
}

// QueryPageResp mirrors GET /api/queries?blocked=1&limit=25.
type QueryPageResp struct {
	Rows  []RecentQuery `json:"rows"`
	Total int           `json:"total"`
}

// BlockingState mirrors GET /api/blocking?self=1.
type BlockingState struct {
	Enabled bool  `json:"enabled"`
	Until   int64 `json:"until"`
}

// RuleItem mirrors one entry of GET /api/rules.
type RuleItem struct {
	ID     int    `json:"id"`
	Domain string `json:"domain"`
	Kind   string `json:"kind"`
	Global bool   `json:"global"`
}

// KnownServer is a server the user has connected to before, persisted locally.
type KnownServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	API  string `json:"api"`
}

// FoundServer is a server seen on the LAN via mDNS/Bonjour, not yet added.
type FoundServer struct {
	Name string `json:"name"`
	API  string `json:"api"`
}

// NetStatus mirrors GET /api/pfstatus.
type NetStatus struct {
	PF        bool   `json:"pf"`
	PFActive  bool   `json:"pf_active"`
	PFPort    int    `json:"pf_port"`
	SysDNS    bool   `json:"sysdns"`
	RemoteDNS string `json:"remote_dns,omitempty"`
}

// HelperStatus mirrors the relay helper's GET /relay/status.
type HelperStatus struct {
	API           string `json:"api"`
	Name          string `json:"name"`
	Remote        string `json:"remote"`
	Enabled       bool   `json:"enabled"`
	Up            bool   `json:"up"`
	UsingFallback bool   `json:"using_fallback"`
	Listening     bool   `json:"listening"`
	Error         string `json:"error"`
	Mode          string `json:"mode"`
	Method        string `json:"method"`
}

// PFRuleItem is one conflicting pf/nft rule reported by the server.
type PFRuleItem struct {
	Anchor string `json:"anchor"`
	Rule   string `json:"rule"`
}

// PFConflict is the 409 body returned by POST /api/network when a redirect rule
// already exists outside Blocker's own anchor.
type PFConflict struct {
	Conflict bool         `json:"conflict"`
	Editable bool         `json:"editable"`
	Rules    []PFRuleItem `json:"rules"`
	Port     int          `json:"port"`
}

// APIError is returned for any non-2xx HTTP response.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return "HTTP error"
	}
	return e.Message
}

// Link is the connection state to the currently selected server.
type Link string

const (
	LinkNone        Link = "none"
	LinkConnecting  Link = "connecting"
	LinkReady       Link = "ready"
	LinkPending     Link = "pending"
	LinkUnreachable Link = "unreachable"
	LinkDenied      Link = "denied"
)

// LocalState mirrors ServerStateModel's LocalState: whether a full server is
// running on this machine and whether it is already routing DNS.
type LocalState string

const (
	LocalChecking   LocalState = "checking"
	LocalNotRunning LocalState = "notRunning"
	LocalNeedsSetup LocalState = "needsSetup"
	LocalActive     LocalState = "active"
)

// PauseOption is one entry in the quick-pause preset list.
type PauseOption struct {
	Label   string `json:"label"`
	Seconds int    `json:"seconds"`
}

// PauseOptions mirrors AppModel.pauses.
var PauseOptions = []PauseOption{
	{"5 seconds", 5},
	{"10 seconds", 10},
	{"30 seconds", 30},
	{"1 minute", 60},
	{"5 minutes", 300},
	{"15 minutes", 900},
	{"30 minutes", 1800},
	{"Until I resume", 0},
}
