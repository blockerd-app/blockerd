package backend

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"
)

// State is the full snapshot the frontend polls/subscribes to; it mirrors
// everything @Published on AppModel that the UI actually needs to render.
type State struct {
	OS                      string         `json:"os"`
	AppVersion              string         `json:"appVersion"`
	LocalDaemonVersion      string         `json:"localDaemonVersion"`
	DaemonVersionMismatch   bool           `json:"daemonVersionMismatch"`
	Known                   []KnownServer  `json:"known"`
	SelectedID              string         `json:"selectedID"`
	Link                    Link           `json:"link"`
	LinkText                string         `json:"linkText"`
	Info                    *DiscoveryInfo `json:"info"`
	Blocking                *BlockingState `json:"blocking"`
	Rules                   []RuleItem     `json:"rules"`
	Summary                 *SummaryStats  `json:"summary"`
	RecentBlocked           []RecentQuery  `json:"recentBlocked"`
	RecentBlockedTotal      int            `json:"recentBlockedTotal"`
	FlushNotice             string         `json:"flushNotice"`
	Helper                  *HelperStatus  `json:"helper"`
	HelperNote              string         `json:"helperNote"`
	Banner                  string         `json:"banner"`
	LocalNet                *NetStatus     `json:"localNet"`
	NetError                string         `json:"netError"`
	DiscoveredServers       []FoundServer  `json:"discoveredServers"`
	IsScanning              bool           `json:"isScanning"`
	LocalState              LocalState     `json:"localState"`
	NeedsLocalSetup         bool           `json:"needsLocalSetup"`
	IsLocalServer           bool           `json:"isLocalServer"`
	UsingLocalDaemonForward bool           `json:"usingLocalDaemonForward"`
	CurrentRemoteDNSAddr    string         `json:"currentRemoteDNSAddr"`
	DNSOn                   bool           `json:"dnsOn"`
	CanToggleDNS            bool           `json:"canToggleDNS"`
	Healthy                 bool           `json:"healthy"`
	PFConflict              *PFConflict    `json:"pfConflict"`
	DNSMethod               string         `json:"dnsMethod"`
	ProbePorts              string         `json:"probePorts"`
	ClientID                string         `json:"clientID"`
	CheckUpdates            bool           `json:"checkUpdates"`
	LatestVersion           string         `json:"latestVersion"`
	UpdateAvailable         bool           `json:"updateAvailable"`
	UpdateDownloadURL       string         `json:"updateDownloadURL"`
	UpdateReleaseNotesURL   string         `json:"updateReleaseNotesURL"`
	UpdateCheckedAt         int64          `json:"updateCheckedAt"`
	UpdateError             string         `json:"updateError"`
	DismissedUpdateVersion  string         `json:"dismissedUpdateVersion"`
}

// Store persists Known/SelectedID/DNSMethod/ProbePorts/ClientID across runs.
// A thin interface so the Wails app can back it with whatever local file/
// settings store makes sense per OS, without this package knowing about it.
type Store interface {
	Load() (Persisted, bool)
	Save(Persisted)
}

// Persisted is the small slice of Model state that survives a restart.
type Persisted struct {
	ClientID               string        `json:"clientID"`
	Known                  []KnownServer `json:"known"`
	SelectedID             string        `json:"selectedID"`
	DNSMethod              string        `json:"dnsMethod"`
	ProbePorts             string        `json:"probePorts"`
	CheckUpdates           *bool         `json:"checkUpdates,omitempty"`
	DismissedUpdateVersion string        `json:"dismissedUpdateVersion,omitempty"`
}

// Model is the Go port of AppModel: all client-side state and the polling
// loop, with no UI framework dependency so it can be bound into Wails (or any
// other Go GUI shell) directly.
type Model struct {
	mu    sync.Mutex
	state State

	store     Store
	helper    HelperClient
	discovery *Discovery

	busy bool
	tick int

	setupDismissed bool
	onChange       func(State)

	updateURL       string
	updateHTTP      *http.Client
	lastUpdateCheck time.Time
	updateChecking  bool
}

func NewModel(store Store, onChange func(State)) *Model {
	m := &Model{store: store, helper: NewHelperClient(), onChange: onChange}
	m.state.OS = runtime.GOOS
	m.state.CheckUpdates = true
	p, ok := store.Load()
	if ok {
		m.state.ClientID = p.ClientID
		m.state.Known = p.Known
		m.state.SelectedID = p.SelectedID
		m.state.DNSMethod = p.DNSMethod
		m.state.ProbePorts = p.ProbePorts
		if p.CheckUpdates != nil {
			m.state.CheckUpdates = *p.CheckUpdates
		}
		m.state.DismissedUpdateVersion = p.DismissedUpdateVersion
	}
	if m.state.ClientID == "" {
		m.state.ClientID = newClientID()
	}
	if m.state.DNSMethod == "" {
		m.state.DNSMethod = "auto"
	}
	if m.state.ProbePorts == "" {
		m.state.ProbePorts = "8553"
	}
	m.state.Link = LinkNone
	m.state.LocalState = LocalChecking
	m.discovery = NewDiscovery(func(list []FoundServer) {
		m.mu.Lock()
		m.state.DiscoveredServers = list
		m.mu.Unlock()
		go m.absorb(list)
	})
	return m
}

func newClientID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		for i := range b {
			b[i] = byte(time.Now().UnixNano() >> (i * 8))
		}
	}
	const hex = "0123456789abcdef"
	out := make([]byte, 16)
	for i, c := range b {
		out[i*2] = hex[c>>4]
		out[i*2+1] = hex[c&0xf]
	}
	return string(out)
}

// Start begins the background poll loop (mirrors AppModel.startAsync) and the
// mDNS discovery browser. Call once at app startup.
func (m *Model) Start(ctx context.Context) {
	m.discovery.Start()
	go m.maybeAutoCheckUpdates(ctx)
	go func() {
		m.detectLocal(ctx)
		for {
			m.refresh(ctx)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
}

func (m *Model) Snapshot() State {
	m.mu.Lock()
	s := m.state
	m.mu.Unlock()
	// A nil Go slice marshals to JSON null, not []; the frontend calls .map()/
	// .length on these unconditionally, so null would throw and blank the
	// whole tab (e.g. before any server has ever been discovered/persisted).
	if s.Known == nil {
		s.Known = []KnownServer{}
	}
	if s.Rules == nil {
		s.Rules = []RuleItem{}
	}
	if s.DiscoveredServers == nil {
		s.DiscoveredServers = []FoundServer{}
	}
	if s.RecentBlocked == nil {
		s.RecentBlocked = []RecentQuery{}
	}
	computeDerived(&s)
	return s
}

func isLocalRoutingActive(st *NetStatus, goos string) bool {
	if st == nil {
		return false
	}
	switch goos {
	case "windows":
		return st.SysDNS
	case "darwin":
		return st.PFActive
	default:
		// Linux: requires system DNS pointed at 127.0.0.1 and nftables redirect
		// unless blockerd is bound directly to port 53.
		if !st.SysDNS {
			return false
		}
		return st.PFActive || st.PFPort == 53
	}
}

func osNetworkFlags(on bool, goos string, st *NetStatus) (pf bool, sysdns bool) {
	if !on {
		return false, false
	}
	switch goos {
	case "windows":
		return false, true
	case "darwin":
		return true, false
	default:
		needPF := st == nil || st.PFPort != 53
		return needPF, true
	}
}

func remoteDNSAddrFor(api string, info *DiscoveryInfo) string {
	u, err := url.Parse(api)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if host == "" {
		return ""
	}
	if idx := strings.IndexByte(host, '%'); idx >= 0 {
		host = host[:idx]
	}
	port := 53
	if info != nil && info.DNSPort > 0 {
		port = info.DNSPort
	}
	if strings.Contains(host, ":") {
		return fmt.Sprintf("[%s]:%d", host, port)
	}
	return fmt.Sprintf("%s:%d", host, port)
}

func isForwardingTo(api string, info *DiscoveryInfo, st *NetStatus, goos string) bool {
	if !isLocalRoutingActive(st, goos) || st.RemoteDNS == "" {
		return false
	}
	expected := remoteDNSAddrFor(api, info)
	if expected == "" {
		return false
	}
	if st.RemoteDNS == expected {
		return true
	}
	u, err := url.Parse(api)
	if err != nil {
		return false
	}
	host := strings.Trim(u.Hostname(), "[]")
	if net.ParseIP(host) == nil {
		port := 53
		if info != nil && info.DNSPort > 0 {
			port = info.DNSPort
		}
		return strings.HasSuffix(st.RemoteDNS, fmt.Sprintf(":%d", port))
	}
	return false
}

func computeDerived(s *State) {
	appVer := strings.TrimSpace(AppVersion)
	s.AppVersion = appVer
	running := strings.TrimSpace(s.LocalDaemonVersion)
	s.DaemonVersionMismatch = appVer != "" && appVer != "0.0.0-dev" && running != "" && running != appVer
	s.UpdateAvailable = IsNewerVersion(s.LatestVersion, appVer)

	var selected *KnownServer
	for i := range s.Known {
		if s.Known[i].ID == s.SelectedID {
			selected = &s.Known[i]
			break
		}
	}
	if selected == nil {
		s.IsLocalServer = true
	} else {
		s.IsLocalServer = isLoopbackAPI(selected.API)
	}

	if !s.IsLocalServer && selected != nil {
		s.CurrentRemoteDNSAddr = remoteDNSAddrFor(selected.API, s.Info)
	} else {
		s.CurrentRemoteDNSAddr = ""
	}
	s.UsingLocalDaemonForward = !s.IsLocalServer && s.LocalNet != nil

	if s.IsLocalServer {
		s.DNSOn = isLocalRoutingActive(s.LocalNet, s.OS) && (s.LocalNet == nil || s.LocalNet.RemoteDNS == "")
	} else if s.LocalNet != nil && selected != nil {
		s.DNSOn = isForwardingTo(selected.API, s.Info, s.LocalNet, s.OS)
	} else {
		s.DNSOn = s.Helper != nil && s.Helper.Enabled
	}

	if s.Link == LinkReady {
		if s.IsLocalServer {
			s.CanToggleDNS = s.LocalNet != nil
		} else {
			s.CanToggleDNS = s.LocalNet != nil || s.Helper != nil
		}
	} else {
		s.CanToggleDNS = false
	}

	s.Healthy = s.Link == LinkReady && s.DNSOn && s.Blocking != nil && s.Blocking.Enabled
}

func (m *Model) emit() {
	if m.onChange != nil {
		m.onChange(m.Snapshot())
	}
}

func (m *Model) persist() {
	m.mu.Lock()
	chk := m.state.CheckUpdates
	p := Persisted{
		ClientID: m.state.ClientID, Known: m.state.Known, SelectedID: m.state.SelectedID,
		DNSMethod: m.state.DNSMethod, ProbePorts: m.state.ProbePorts,
		CheckUpdates: &chk, DismissedUpdateVersion: m.state.DismissedUpdateVersion,
	}
	m.mu.Unlock()
	m.store.Save(p)
}

func isLoopbackAPI(api string) bool {
	u, err := url.Parse(api)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (m *Model) server() (KnownServer, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.state.Known {
		if s.ID == m.state.SelectedID {
			return s, true
		}
	}
	return KnownServer{}, false
}

func (m *Model) client() (ServerClient, bool) {
	s, ok := m.server()
	if !ok {
		return ServerClient{}, false
	}
	return ServerClient{API: s.API, Token: GetToken(s.ID), ClientID: m.state.ClientID}, true
}

// IsLocalServer mirrors AppModel.isLocalServer.
func (m *Model) IsLocalServer() bool {
	s, ok := m.server()
	if !ok {
		return true
	}
	return isLoopbackAPI(s.API)
}

func (m *Model) setLink(l Link) {
	m.mu.Lock()
	m.state.Link = l
	m.state.LinkText = linkText(l)
	m.mu.Unlock()
}

func linkText(l Link) string {
	switch l {
	case LinkNone:
		return "No server found yet"
	case LinkConnecting:
		return "Connecting…"
	case LinkReady:
		return "Connected"
	case LinkPending:
		return "Waiting for the admin to approve this device"
	case LinkUnreachable:
		return "Server unreachable"
	case LinkDenied:
		return "Access denied"
	}
	return ""
}

// Refresh is the exported, single-shot version of AppModel.refresh(), useful
// for a manual "refresh now" button as well as the internal poll loop.
func (m *Model) Refresh(ctx context.Context) {
	m.refresh(ctx)
}

func (m *Model) refresh(ctx context.Context) {
	m.mu.Lock()
	state := m.state.LocalState
	link := m.state.Link
	m.mu.Unlock()
	if state != LocalActive || link == LinkUnreachable {
		m.detectLocal(ctx)
	}

	m.mu.Lock()
	m.tick++
	tick := m.tick
	m.mu.Unlock()
	if tick%6 == 1 {
		m.probeLocal()
	}
	if tick%120 == 0 {
		go m.maybeAutoCheckUpdates(ctx)
	}
	m.refreshHelper(ctx)

	_, ok := m.server()
	if !ok {
		m.setLink(LinkNone)
		m.emit()
		return
	}

	m.mu.Lock()
	link = m.state.Link
	m.mu.Unlock()

	switch link {
	case LinkReady:
		c, ok := m.client()
		if !ok {
			m.emit()
			return
		}
		if tick%6 == 0 {
			_ = c.Heartbeat(ctx)
			if d, err := c.Discovery(ctx); err == nil {
				m.mu.Lock()
				changed := m.state.Info == nil || d.DNSPort != m.state.Info.DNSPort
				m.state.Info = &d
				m.mu.Unlock()
				if changed {
					m.syncHelperTarget(ctx)
				}
			}
		}
		m.pull(ctx, c)
	case LinkDenied:
		// needs the user: a new token, or the admin re-allowing this client
	default:
		m.Connect(ctx)
	}
	m.emit()
}

// Connect mirrors AppModel.connect().
func (m *Model) Connect(ctx context.Context) {
	m.mu.Lock()
	if m.busy {
		m.mu.Unlock()
		return
	}
	m.busy = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
	}()

	s, ok := m.server()
	if !ok {
		return
	}
	m.setLink(LinkConnecting)
	c := ServerClient{API: s.API, Token: GetToken(s.ID), ClientID: m.state.ClientID}

	d, err := c.Discovery(ctx)
	if err != nil {
		m.setLink(classifyErr(err))
		m.emit()
		return
	}
	m.mu.Lock()
	m.state.Info = &d
	m.mu.Unlock()

	if d.AuthRequired && c.Token == "" {
		token, pending, err := c.Enroll(ctx)
		if err != nil {
			m.setLink(classifyErr(err))
			m.emit()
			return
		}
		if pending {
			m.setLink(LinkPending)
			m.emit()
			return
		}
		SetToken(s.ID, token)
		c.Token = token
	}

	m.setLink(LinkReady)
	m.mu.Lock()
	m.state.Banner = ""
	m.mu.Unlock()
	_ = c.Heartbeat(ctx)
	m.pull(ctx, c)
	m.syncHelperTarget(ctx)
	m.emit()
}

func (m *Model) pull(ctx context.Context, c ServerClient) {
	blocking, err := c.GetBlocking(ctx)
	if err != nil {
		m.setLink(classifyErr(err))
		return
	}
	rules, err := c.GetRules(ctx)
	if err != nil {
		m.setLink(classifyErr(err))
		return
	}
	m.mu.Lock()
	m.state.Blocking = &blocking
	m.state.Rules = rules
	m.mu.Unlock()

	// Live activity stats & recently blocked feed (best-effort; /api/summary is
	// admin-only so nil in client-only mode).
	if sum, err := c.GetSummary(ctx); err == nil {
		m.mu.Lock()
		m.state.Summary = &sum
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		m.state.Summary = nil
		m.mu.Unlock()
	}
	if page, err := c.GetRecentBlocked(ctx); err == nil {
		seen := make(map[string]struct{}, 5)
		unique := make([]RecentQuery, 0, 5)
		for _, row := range page.Rows {
			key := strings.ToLower(row.Domain)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			unique = append(unique, row)
			if len(unique) == 5 {
				break
			}
		}
		m.mu.Lock()
		m.state.RecentBlocked = unique
		m.state.RecentBlockedTotal = page.Total
		m.mu.Unlock()
	}

	if m.IsLocalServer() {
		m.refreshLocalNet(ctx, &c)
	}
}

// FlushCache clears the active server's DNS cache and briefly sets FlushNotice.
func (m *Model) FlushCache(ctx context.Context) error {
	c, ok := m.client()
	if !ok {
		return &APIError{Status: 0, Message: "no server selected"}
	}
	if err := c.FlushCache(ctx); err != nil {
		m.mu.Lock()
		m.state.Banner = err.Error()
		m.mu.Unlock()
		m.emit()
		return err
	}
	m.mu.Lock()
	m.state.Banner = ""
	m.state.FlushNotice = "Cache flushed"
	m.mu.Unlock()
	m.emit()
	go func() {
		time.Sleep(2500 * time.Millisecond)
		m.mu.Lock()
		if m.state.FlushNotice == "Cache flushed" {
			m.state.FlushNotice = ""
			m.mu.Unlock()
			m.emit()
			return
		}
		m.mu.Unlock()
	}()
	return nil
}

// --- Servers -----------------------------------------------------------

func (m *Model) Select(ctx context.Context, id string) {
	if id == "" {
		return
	}
	m.mu.Lock()
	m.state.SelectedID = id
	m.state.Blocking = nil
	m.state.Rules = nil
	m.state.Summary = nil
	m.state.RecentBlocked = nil
	m.state.RecentBlockedTotal = 0
	m.mu.Unlock()
	m.persist()
	go m.refreshLocalStatus(ctx)
	go m.Connect(ctx)
}

// AddServer mirrors AppModel.addServer(url:token:).
func (m *Model) AddServer(ctx context.Context, rawURL, token string) {
	api := strings.TrimSpace(rawURL)
	api = strings.TrimRight(api, "/")
	if !strings.HasPrefix(strings.ToLower(api), "http") {
		api = "http://" + api
	}
	probe := ServerClient{API: api, ClientID: m.state.ClientID}
	d, err := probe.Discovery(ctx)
	if err != nil {
		m.mu.Lock()
		m.state.Banner = "No Blocker server at " + api + ": " + err.Error()
		m.mu.Unlock()
		m.emit()
		return
	}
	id := d.ID
	if id == "" {
		id = api
	}
	m.mu.Lock()
	found := false
	for i := range m.state.Known {
		if m.state.Known[i].ID == id {
			m.state.Known[i].API = api
			found = true
			break
		}
	}
	if !found {
		m.state.Known = append(m.state.Known, KnownServer{ID: id, Name: d.Name, API: api})
	}
	m.state.Banner = ""
	m.mu.Unlock()
	if token != "" {
		SetToken(id, token)
	}
	m.Select(ctx, id)
}

// AddManualServer mirrors AppModel.addManualServer(host:port:token:).
func (m *Model) AddManualServer(ctx context.Context, host, port, token string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		m.mu.Lock()
		m.state.Banner = "Please enter an IP address or hostname"
		m.mu.Unlock()
		m.emit()
		return false
	}
	if !strings.HasPrefix(strings.ToLower(h), "http://") && !strings.HasPrefix(strings.ToLower(h), "https://") {
		h = "http://" + h
	}
	u, err := url.Parse(h)
	if err != nil {
		m.mu.Lock()
		m.state.Banner = "Invalid address format"
		m.mu.Unlock()
		m.emit()
		return false
	}
	p := strings.TrimSpace(port)
	if p != "" {
		u.Host = u.Hostname() + ":" + p
	} else if u.Port() == "" {
		u.Host = u.Hostname() + ":8553"
	}
	api := strings.TrimRight(u.String(), "/")

	probe := ServerClient{API: api, ClientID: m.state.ClientID}
	d, err := probe.Discovery(ctx)
	if err != nil {
		m.mu.Lock()
		m.state.Banner = "Unable to connect to Blocker service at " + api + ": " + err.Error()
		m.mu.Unlock()
		m.emit()
		return false
	}
	id := d.ID
	if id == "" {
		id = api
	}
	m.mu.Lock()
	found := false
	for i := range m.state.Known {
		if m.state.Known[i].ID == id {
			m.state.Known[i].API = api
			m.state.Known[i].Name = d.Name
			found = true
			break
		}
	}
	if !found {
		m.state.Known = append(m.state.Known, KnownServer{ID: id, Name: d.Name, API: api})
	}
	m.state.Banner = ""
	m.mu.Unlock()
	if token != "" {
		SetToken(id, token)
	}
	m.persist()
	m.Select(ctx, id)
	return true
}

func (m *Model) UseDiscoveredServer(ctx context.Context, f FoundServer) {
	m.mu.Lock()
	var existing string
	for _, s := range m.state.Known {
		if s.API == f.API {
			existing = s.ID
			break
		}
	}
	m.mu.Unlock()
	if existing != "" {
		m.Select(ctx, existing)
		return
	}
	m.AddServer(ctx, f.API, "")
}

func (m *Model) Forget(ctx context.Context, id string) {
	SetToken(id, "")
	m.mu.Lock()
	kept := make([]KnownServer, 0, len(m.state.Known))
	for _, s := range m.state.Known {
		if s.ID != id {
			kept = append(kept, s)
		}
	}
	m.state.Known = kept
	wasSelected := m.state.SelectedID == id
	if wasSelected {
		m.state.SelectedID = ""
		if len(kept) > 0 {
			m.state.SelectedID = kept[0].ID
		}
		m.state.Link = LinkNone
		m.state.Blocking = nil
		m.state.Rules = nil
		m.state.Summary = nil
		m.state.RecentBlocked = nil
		m.state.RecentBlockedTotal = 0
	}
	sel := m.state.SelectedID
	m.mu.Unlock()
	m.persist()
	if sel != "" {
		go m.Connect(ctx)
	}
}

func (m *Model) SetToken(ctx context.Context, token string) {
	s, ok := m.server()
	if !ok {
		return
	}
	SetToken(s.ID, token)
	go m.Connect(ctx)
}

func (m *Model) ScanNetwork() {
	m.mu.Lock()
	m.state.IsScanning = true
	m.mu.Unlock()
	m.emit()
	m.discovery.Restart()
	go func() {
		m.probeLocal()
		time.Sleep(2 * time.Second)
		m.mu.Lock()
		m.state.IsScanning = false
		m.mu.Unlock()
		m.emit()
	}()
}

func (m *Model) probeLocal() {
	m.mu.Lock()
	portsRaw := m.state.ProbePorts
	known := append([]KnownServer(nil), m.state.Known...)
	m.mu.Unlock()

	ports := map[string]bool{}
	for _, p := range strings.FieldsFunc(portsRaw, func(r rune) bool { return r == ',' || r == ' ' }) {
		if p != "" {
			ports[p] = true
		}
	}
	for _, s := range known {
		if isLoopbackAPI(s.API) {
			if u, err := url.Parse(s.API); err == nil && u.Port() != "" {
				ports[u.Port()] = true
			}
		}
	}
	var list []FoundServer
	for p := range ports {
		list = append(list, FoundServer{Name: "this device", API: "http://127.0.0.1:" + p})
	}
	go m.absorb(list)
}

// absorb mirrors AppModel.absorb(_:): confirms each candidate still answers,
// then adds/updates it in Known.
func (m *Model) absorb(list []FoundServer) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, f := range list {
		probe := ServerClient{API: f.API, ClientID: m.state.ClientID}
		d, err := probe.Discovery(ctx)
		if err != nil {
			continue
		}
		id := d.ID
		if id == "" {
			id = f.API
		}
		m.mu.Lock()
		idx := -1
		for i, s := range m.state.Known {
			if s.ID == id {
				idx = i
				break
			}
		}
		var selectID, reconnectID string
		if idx >= 0 {
			if m.state.Known[idx].API != f.API {
				m.state.Known[idx].API = f.API
				if m.state.SelectedID == id {
					reconnectID = id
				}
			}
		} else {
			m.state.Known = append(m.state.Known, KnownServer{ID: id, Name: d.Name, API: f.API})
		}
		if m.state.SelectedID == "" {
			selectID = id
		}
		m.mu.Unlock()
		m.persist()
		if selectID != "" {
			m.Select(ctx, selectID)
		} else if reconnectID != "" {
			go m.Connect(context.Background())
		}
	}
}

// --- Blocking and rules --------------------------------------------------

func (m *Model) act(ctx context.Context, work func(ServerClient) error) {
	c, ok := m.client()
	if !ok {
		return
	}
	if err := work(c); err != nil {
		m.mu.Lock()
		m.state.Banner = err.Error()
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		m.state.Banner = ""
		m.mu.Unlock()
	}
	if c2, ok := m.client(); ok {
		m.pull(ctx, c2)
	}
	m.emit()
}

func (m *Model) SetBlocking(ctx context.Context, on bool, pauseSeconds int) {
	m.act(ctx, func(c ServerClient) error {
		secs := 0
		if !on {
			secs = pauseSeconds
		}
		return c.SetBlocking(ctx, on, secs)
	})
}

func (m *Model) Pause(ctx context.Context, seconds int) {
	m.act(ctx, func(c ServerClient) error { return c.SetBlocking(ctx, false, seconds) })
}

func (m *Model) AddRule(ctx context.Context, domain, kind string) {
	m.act(ctx, func(c ServerClient) error { return c.AddRule(ctx, domain, kind) })
}

func (m *Model) RemoveRule(ctx context.Context, id int) {
	m.act(ctx, func(c ServerClient) error { return c.RemoveRule(ctx, id) })
}

// --- Network routing / helper --------------------------------------------

func (m *Model) localDaemonClient() (ServerClient, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.state.Known {
		if isLoopbackAPI(s.API) {
			return ServerClient{API: s.API, Token: GetToken(s.ID), ClientID: m.state.ClientID}, true
		}
	}
	return ServerClient{}, false
}

func (m *Model) refreshLocalNet(ctx context.Context, given *ServerClient) {
	var c ServerClient
	if given != nil {
		c = *given
	} else {
		var ok bool
		if m.IsLocalServer() {
			c, ok = m.client()
		} else {
			c, ok = m.localDaemonClient()
		}
		if !ok {
			m.mu.Lock()
			m.state.LocalNet = nil
			m.state.NetError = "no local server found"
			m.mu.Unlock()
			return
		}
	}
	ns, err := c.GetNetStatus(ctx)
	m.mu.Lock()
	if err != nil {
		m.state.LocalNet = nil
		m.state.NetError = err.Error()
	} else {
		m.state.LocalNet = &ns
		m.state.NetError = ""
	}
	m.state.HelperNote = localPFNote(m.state.LocalNet, m.state.OS)
	m.mu.Unlock()
}

func (m *Model) refreshLocalStatus(ctx context.Context) {
	var c ServerClient
	var ok bool
	if m.IsLocalServer() {
		c, ok = m.client()
	} else {
		c, ok = m.localDaemonClient()
	}
	if ok {
		m.refreshLocalNet(ctx, &c)
	}
}

func localPFNote(st *NetStatus, goos string) string {
	if st == nil {
		return ""
	}
	if goos == "windows" {
		if st.SysDNS {
			if st.RemoteDNS != "" {
				return "Forwarding system DNS to " + st.RemoteDNS + " via local BlockerD."
			}
			return "System DNS is pointed at BlockerD (127.0.0.1:53)."
		}
		return "System DNS routing is off. BlockerD is not receiving DNS queries."
	}
	fw := "nftables"
	if goos == "darwin" {
		fw = "pf"
	}
	if isLocalRoutingActive(st, goos) {
		if st.RemoteDNS != "" {
			return fmt.Sprintf("Forwarding DNS via %s (port 53 → %s).", fw, st.RemoteDNS)
		}
		if st.PFPort == 53 {
			return "System DNS is pointed at BlockerD (127.0.0.1:53)."
		}
		return fmt.Sprintf("Connected via %s redirect (port 53 → %d).", fw, st.PFPort)
	}
	if st.PF && st.PFActive && !st.SysDNS {
		return fmt.Sprintf("%s redirect is active, but system DNS is not pointed at BlockerD.", fw)
	}
	if st.PF && !st.PFActive {
		return fmt.Sprintf("%s redirect is enabled but the rule is not loaded.", fw)
	}
	return "DNS routing is off. BlockerD is not receiving system DNS."
}

func (m *Model) refreshHelper(ctx context.Context) {
	if m.IsLocalServer() {
		m.mu.Lock()
		m.state.Helper = nil
		if m.state.Link != LinkReady {
			m.state.LocalNet = nil
			m.state.NetError = ""
			m.state.HelperNote = ""
		}
		m.mu.Unlock()
		return
	}

	// Remote server: prefer the local BlockerD daemon's built-in remote_dns
	// forwarding when it is running on this device.
	if lc, ok := m.localDaemonClient(); ok {
		m.refreshLocalNet(ctx, &lc)
	} else {
		api := m.localClientAPI()
		probe := ServerClient{API: api, ClientID: m.state.ClientID}
		if d, err := probe.Discovery(ctx); err == nil {
			id := d.ID
			if id == "" {
				id = api
			}
			m.mu.Lock()
			m.state.LocalDaemonVersion = d.Version
			m.mu.Unlock()
			lc := ServerClient{API: api, Token: GetToken(id), ClientID: m.state.ClientID}
			m.refreshLocalNet(ctx, &lc)
		} else {
			m.mu.Lock()
			m.state.LocalNet = nil
			m.mu.Unlock()
		}
	}

	m.mu.Lock()
	hasLocal := m.state.LocalNet != nil
	if hasLocal {
		m.state.Helper = nil
		m.state.NetError = ""
	}
	m.mu.Unlock()
	if hasLocal {
		return
	}

	// Fallback when local blockerd is not running: optional standalone relay helper.
	m.mu.Lock()
	m.state.NetError = ""
	m.mu.Unlock()

	status, err := m.helper.Status(ctx)
	m.mu.Lock()
	if err != nil {
		m.state.Helper = nil
		if m.helper.Installed() {
			m.state.HelperNote = "The relay helper is not responding."
		} else {
			m.state.HelperNote = "The local BlockerD service is not running."
		}
	} else {
		m.state.Helper = &status
		m.state.HelperNote = ""
	}
	m.mu.Unlock()
}

func (m *Model) syncHelperTarget(ctx context.Context) {
	// Keep local blockerd's remote_dns in sync with the selected server whenever local routing is active.
	var lc ServerClient
	var ok bool
	if m.IsLocalServer() {
		lc, ok = m.client()
	} else {
		lc, ok = m.localDaemonClient()
	}
	if ok {
		m.refreshLocalNet(ctx, &lc)
		snap := m.Snapshot()
		if snap.LocalNet != nil {
			if snap.IsLocalServer {
				if snap.LocalNet.RemoteDNS != "" {
					empty := ""
					m.SetNetwork(ctx, nil, nil, &empty)
				}
			} else if isLocalRoutingActive(snap.LocalNet, snap.OS) && snap.CurrentRemoteDNSAddr != "" && !snap.DNSOn {
				pf, sysdns := osNetworkFlags(true, snap.OS, snap.LocalNet)
				remote := snap.CurrentRemoteDNSAddr
				m.SetNetwork(ctx, &pf, &sysdns, &remote)
			}
		}
	}

	m.mu.Lock()
	hasHelper := m.state.Helper != nil
	m.mu.Unlock()
	if !hasHelper {
		return
	}
	s, ok := m.server()
	if !ok {
		return
	}
	_, _ = m.helper.Request(ctx, "/relay/target", "POST", map[string]any{"api": s.API})
}

// SetDNS mirrors AppModel.setDNS(_:takeover:) with OS-aware Windows/Linux/macOS routing.
func (m *Model) SetDNS(ctx context.Context, on, takeover bool) {
	snap := m.Snapshot()

	if snap.IsLocalServer {
		pf, sysdns := osNetworkFlags(on, snap.OS, snap.LocalNet)
		empty := ""
		m.SetNetwork(ctx, &pf, &sysdns, &empty)
		return
	}

	// Remote server with local blockerd running: forward local DNS queries to the remote server.
	if snap.LocalNet != nil {
		if on {
			if snap.CurrentRemoteDNSAddr == "" {
				m.mu.Lock()
				m.state.Banner = "Unable to determine DNS address for the selected server."
				m.mu.Unlock()
				m.emit()
				return
			}
			pf, sysdns := osNetworkFlags(true, snap.OS, snap.LocalNet)
			remote := snap.CurrentRemoteDNSAddr
			m.SetNetwork(ctx, &pf, &sysdns, &remote)
		} else {
			empty := ""
			m.SetNetwork(ctx, boolPtr(false), boolPtr(false), &empty)
		}
		return
	}

	// Fallback when local blockerd is not running: standalone relay helper.
	if on {
		m.syncHelperTarget(ctx)
	}
	var body map[string]any
	path := "/relay/disable"
	if on {
		path = "/relay/enable"
		m.mu.Lock()
		method := m.state.DNSMethod
		m.mu.Unlock()
		body = map[string]any{"mode": method, "takeover": takeover}
	}
	_, err := m.helper.Request(ctx, path, "POST", body)
	m.mu.Lock()
	if err != nil {
		if apiErr, ok := err.(*APIError); ok && apiErr.Status == 409 {
			var conflict PFConflict
			if jsonErr := json.Unmarshal([]byte(apiErr.Message), &conflict); jsonErr == nil {
				m.state.PFConflict = &conflict
			} else {
				m.state.Banner = apiErr.Error()
			}
		} else {
			m.state.Banner = err.Error()
		}
	} else {
		m.state.Banner = ""
	}
	m.mu.Unlock()
	m.refreshHelper(ctx)
	m.emit()
}

func (m *Model) ConfirmPF(ctx context.Context) {
	m.mu.Lock()
	m.state.PFConflict = nil
	m.mu.Unlock()
	m.SetDNS(ctx, true, true)
}

func (m *Model) SetNetwork(ctx context.Context, pf, sysdns *bool, remoteDNS *string) {
	var c ServerClient
	var ok bool
	if m.IsLocalServer() {
		c, ok = m.client()
	} else {
		c, ok = m.localDaemonClient()
	}
	if !ok {
		return
	}
	err := c.SetNetwork(ctx, pf, sysdns, remoteDNS)
	m.mu.Lock()
	if err != nil {
		m.state.Banner = "Could not change network settings: " + err.Error()
	} else {
		m.state.Banner = ""
	}
	m.mu.Unlock()
	m.refreshLocalNet(ctx, &c)
	m.emit()
}

func boolPtr(b bool) *bool { return &b }

// --- Local server onboarding (ServerStateModel.swift) --------------------

func (m *Model) localClientAPI() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.state.Known {
		if isLoopbackAPI(s.API) {
			return s.API
		}
	}
	return "http://127.0.0.1:8553"
}

// detectLocal mirrors ServerStateModel.detectLocal(): runs at startup and on
// every poll until the local service is active.
func (m *Model) detectLocal(ctx context.Context) {
	api := m.localClientAPI()
	probe := ServerClient{API: api, ClientID: m.state.ClientID}
	d, err := probe.Discovery(ctx)
	if err != nil {
		m.mu.Lock()
		m.state.LocalState = LocalNotRunning
		m.state.LocalDaemonVersion = ""
		m.state.LocalNet = nil
		m.mu.Unlock()
		return
	}
	id := d.ID
	if id == "" {
		id = api
	}
	m.mu.Lock()
	m.state.LocalDaemonVersion = d.Version
	known := false
	for _, s := range m.state.Known {
		if s.ID == id {
			known = true
			break
		}
	}
	if !known {
		m.state.Known = append(m.state.Known, KnownServer{ID: id, Name: d.Name, API: api})
	}
	m.mu.Unlock()
	if !known {
		m.persist()
	}

	c := ServerClient{API: api, Token: GetToken(id), ClientID: m.state.ClientID}
	m.refreshLocalNet(ctx, &c)

	m.mu.Lock()
	was := m.state.LocalState
	active := isLocalRoutingActive(m.state.LocalNet, m.state.OS)
	if active {
		m.state.LocalState = LocalActive
	} else {
		m.state.LocalState = LocalNeedsSetup
	}
	localSelected := false
	for _, s := range m.state.Known {
		if s.ID == m.state.SelectedID && isLoopbackAPI(s.API) {
			localSelected = true
		}
	}
	noSelection := m.state.SelectedID == ""
	m.mu.Unlock()

	if (active && was != LocalActive && !localSelected) || noSelection {
		m.Select(ctx, id)
	}
	m.updateNeedsLocalSetup()
}

func (m *Model) updateNeedsLocalSetup() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setupDismissed {
		m.state.NeedsLocalSetup = false
		return
	}
	for _, s := range m.state.Known {
		if s.ID == m.state.SelectedID && !isLoopbackAPI(s.API) && m.state.Link == LinkReady {
			m.state.NeedsLocalSetup = false
			return
		}
	}
	m.state.NeedsLocalSetup = m.state.LocalState == LocalNeedsSetup || m.state.LocalState == LocalNotRunning
}

// ConnectLocal mirrors ServerStateModel.connectLocal(pf:sysdns:).
func (m *Model) ConnectLocal(ctx context.Context, pf, sysdns bool) {
	m.mu.Lock()
	goos := m.state.OS
	m.mu.Unlock()
	if goos == "windows" {
		pf = false
	}
	empty := ""
	m.SetNetwork(ctx, &pf, &sysdns, &empty)
	m.detectLocal(ctx)
	m.mu.Lock()
	var localID string
	for _, s := range m.state.Known {
		if isLoopbackAPI(s.API) {
			localID = s.ID
			break
		}
	}
	needsSelect := localID != "" && m.state.SelectedID != localID
	if goos == "windows" {
		m.setupDismissed = !sysdns
	} else {
		m.setupDismissed = !(pf && sysdns)
	}
	m.mu.Unlock()
	if needsSelect {
		m.Select(ctx, localID)
	}
	m.updateNeedsLocalSetup()
	m.emit()
}

func (m *Model) DismissSetup() {
	m.mu.Lock()
	m.setupDismissed = true
	m.mu.Unlock()
	m.updateNeedsLocalSetup()
	m.emit()
}

// --- Settings --------------------------------------------------------------

func (m *Model) SetDNSMethod(method string) {
	m.mu.Lock()
	m.state.DNSMethod = method
	m.mu.Unlock()
	m.persist()
	m.emit()
}

func (m *Model) SetProbePorts(ports string) {
	m.mu.Lock()
	m.state.ProbePorts = ports
	m.mu.Unlock()
	m.persist()
	m.emit()
}
