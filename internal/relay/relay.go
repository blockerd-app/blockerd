// Package relay is the Mac-side helper (runs as root). It does only what needs
// root: on request it listens on 127.0.0.1:53, forwards to the Blocker server's
// DNS port (read from the server's public /api/discovery), and points the
// current network service's DNS at itself. Discovery, enrollment, pause and
// rules are done by the app talking to the server directly.
//
// Nothing is bound to port 53 until DNS is switched on, so an idle helper
// cannot fail because something else owns that port.
package relay

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mdns "github.com/miekg/dns"

	dnsserver "github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/secret"
	"github.com/blockerd-app/blockerd/internal/sysdns"
)

type Config struct {
	Data, DNS, Control string
	Fallback           []string
}

type saved struct {
	API      string `json:"api"`
	Enabled  bool   `json:"enabled"`
	Mode     string `json:"mode"`     // auto | relay | pf
	Takeover bool   `json:"takeover"` // user agreed to update existing pf rules for port 53
}

type Relay struct {
	cfg Config
	ctl string // control-API token (file readable by the admin group)

	amu    sync.Mutex // serialises activate/deactivate (also guards lastPF)
	pf     *sysdns.PFManager
	lastPF time.Time

	mu      sync.RWMutex
	st      saved
	remote  string // ip:port of the server's DNS
	name    string
	srv     *dnsserver.Server // non-nil while the forwarder listens
	active  string            // method in use: "relay", "pf" or ""
	lastErr string

	downUntil atomic.Int64
	up        atomic.Bool
	fallback  atomic.Bool
}

func Run(ctx context.Context, cfg Config) error {
	r := &Relay{cfg: cfg, pf: &sysdns.PFManager{Dir: cfg.Data, Anchor: sysdns.DefaultPFAnchor}}
	if err := os.MkdirAll(cfg.Data, 0o755); err != nil {
		return err
	}
	if b, err := os.ReadFile(r.statePath()); err == nil {
		_ = json.Unmarshal(b, &r.st)
	}
	tok, err := secret.Load(filepath.Join(cfg.Data, "relay.token"), 0o640, "admin")
	if err != nil {
		return err
	}
	r.ctl = tok
	// Non-secret: tells the app where the control API is, so no port is hard-coded in it.
	info, _ := json.Marshal(map[string]string{"control": cfg.Control})
	_ = os.WriteFile(filepath.Join(cfg.Data, "relay.info"), info, 0o644)

	ln, err := net.Listen("tcp", cfg.Control)
	if err != nil {
		return fmt.Errorf("relay control API on %s: %w", cfg.Control, err)
	}
	ctl := &http.Server{Handler: r.control(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := ctl.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("relay control: %v", err)
		}
	}()
	log.Printf("relay: control API on http://%s (DNS listener starts when DNS is switched on)", cfg.Control)

	r.mu.RLock()
	api, on := r.st.API, r.st.Enabled
	r.mu.RUnlock()
	if api != "" {
		r.refresh(api)
	}
	if on {
		_ = r.activate()
	}
	go r.pollLoop(ctx)

	<-ctx.Done()
	r.deactivate() // always hand DNS back
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = ctl.Shutdown(sctx)
	return nil
}

func (r *Relay) statePath() string { return filepath.Join(r.cfg.Data, "relay.json") }

func (r *Relay) save() {
	r.mu.RLock()
	b, _ := json.Marshal(r.st)
	r.mu.RUnlock()
	_ = os.WriteFile(r.statePath(), b, 0o600)
}

func (r *Relay) api() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.st.API
}

func (r *Relay) setErr(msg string) {
	r.mu.Lock()
	changed := r.lastErr != msg
	r.lastErr = msg
	r.mu.Unlock()
	if changed && msg != "" {
		log.Printf("relay: %s", msg)
	}
}

// activate applies the configured method and then points the primary network service at 127.0.0.1.
func (r *Relay) activate() error { return r.activateWith(false) }

// activateWith: takeover means the user agreed to update existing pf rules for port 53.
//
//	auto  -> pf when the server runs on this Mac (no extra process), forwarder otherwise
//	relay -> listen on 127.0.0.1:53 and forward (also gives fallback DNS when the server is away)
//	pf    -> redirect 127.0.0.1:53 to the server's DNS port with a pf rule
func (r *Relay) activateWith(takeover bool) error {
	r.amu.Lock()
	defer r.amu.Unlock()
	r.mu.RLock()
	mode, consent, remote := r.st.Mode, r.st.Takeover, r.remote
	r.mu.RUnlock()
	if mode == "" || mode == "auto" {
		mode = "relay"
		if host, _, err := net.SplitHostPort(remote); err == nil && isLocal(host) {
			mode = "pf"
		}
	}
	var err error
	if mode == "pf" {
		err = r.activatePF(remote, takeover || consent)
	} else {
		err = r.activateRelay()
	}
	if err != nil {
		r.setErr(err.Error())
		return err
	}
	if err := sysdns.ApplyPrimary(r.cfg.Data); err != nil {
		r.setErr("setting system DNS: " + err.Error())
		return err
	}
	r.setErr("")
	return nil
}

func (r *Relay) setActive(m string) {
	r.mu.Lock()
	r.active = m
	r.mu.Unlock()
}

func (r *Relay) activateRelay() error {
	if r.active == "pf" {
		_ = r.pf.Restore() // give the user's pf rules back
	}
	r.mu.RLock()
	have := r.srv != nil
	r.mu.RUnlock()
	if !have {
		srv, err := dnsserver.Start(r.cfg.DNS, r)
		if err != nil {
			return fmt.Errorf("cannot listen on %s (is another DNS server using it?): %v", r.cfg.DNS, err)
		}
		r.mu.Lock()
		r.srv = srv
		r.mu.Unlock()
	}
	r.setActive("relay")
	return nil
}

func (r *Relay) activatePF(remote string, takeover bool) error {
	host, ps, err := net.SplitHostPort(remote)
	port, _ := strconv.Atoi(ps)
	if ip := net.ParseIP(host); err != nil || ip == nil || ip.To4() == nil || port == 0 {
		return errors.New("a pf rule needs the server's IPv4 address and DNS port")
	}
	if r.active == "pf" && time.Since(r.lastPF) < 30*time.Second {
		return nil // verified recently
	}
	if r.active != "pf" || !r.pf.InSync(port) {
		if err := r.pf.Apply(host, port, takeover); err != nil {
			return err
		}
		if err := probeRedirect(remote); err != nil {
			_ = r.pf.Restore() // never leave the Mac with a redirect that does not work
			return err
		}
	}
	r.lastPF = time.Now()
	r.stopListener() // pf now handles port 53
	r.setActive("pf")
	return nil
}

func (r *Relay) stopListener() {
	r.mu.Lock()
	srv := r.srv
	r.srv = nil
	r.mu.Unlock()
	if srv != nil {
		srv.Shutdown()
	}
}

// deactivate restores the network's DNS and pf rules first, then stops the listener.
func (r *Relay) deactivate() {
	r.amu.Lock()
	defer r.amu.Unlock()
	_ = sysdns.Restore(r.cfg.Data)
	if err := r.pf.Restore(); err != nil {
		log.Printf("relay: restoring pf rules: %v", err)
	}
	r.stopListener()
	r.setActive("")
}

// isLocal: the server runs on this Mac (loopback, or one of its own addresses).
func isLocal(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// probeRedirect checks the server answers, then that 127.0.0.1:53 really reaches it.
func probeRedirect(remote string) error {
	q := new(mdns.Msg)
	q.SetQuestion("example.com.", mdns.TypeA)
	if exchange(q, remote, 2*time.Second) == nil {
		return fmt.Errorf("the server at %s is not answering DNS queries", remote)
	}
	if exchange(q, "127.0.0.1:53", 2*time.Second) == nil {
		return errors.New("pf rule loaded, but queries to 127.0.0.1:53 do not reach the server (pf may be disabled, or its main ruleset may not evaluate the com.apple anchors)")
	}
	return nil
}

// ---------- DNS forwarding ----------

func (r *Relay) ServeDNS(w mdns.ResponseWriter, q *mdns.Msg) {
	resp := r.resolve(q)
	if resp == nil {
		resp = new(mdns.Msg)
		resp.SetRcode(q, mdns.RcodeServerFailure)
	}
	_ = w.WriteMsg(resp)
}

// resolve tries the Blocker server first. If it is unreachable (laptop away from
// home) it is marked down for 10s and the fallback resolvers keep the Mac working, unfiltered.
func (r *Relay) resolve(q *mdns.Msg) *mdns.Msg {
	r.mu.RLock()
	remote := r.remote
	r.mu.RUnlock()
	if remote != "" && time.Now().UnixNano() > r.downUntil.Load() {
		if resp := exchange(q, remote, 1500*time.Millisecond); resp != nil {
			r.fallback.Store(false)
			r.up.Store(true)
			return resp
		}
		r.up.Store(false)
		r.downUntil.Store(time.Now().Add(10 * time.Second).UnixNano())
	}
	r.fallback.Store(true)
	for _, f := range r.cfg.Fallback {
		if resp := exchange(q, f, 2*time.Second); resp != nil {
			return resp
		}
	}
	return nil
}

func exchange(q *mdns.Msg, addr string, to time.Duration) *mdns.Msg {
	c := &mdns.Client{Net: "udp", Timeout: to}
	resp, _, err := c.Exchange(q, addr)
	if err == nil && resp.Truncated {
		c.Net = "tcp"
		resp, _, err = c.Exchange(q, addr)
	}
	if err != nil {
		return nil
	}
	return resp
}

// ---------- discovery endpoint ----------

type discovery struct {
	Name    string `json:"name"`
	DNSPort int    `json:"dns_port"`
}

func discover(api string) (discovery, error) {
	var d discovery
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Get(api + "/api/discovery")
	if err != nil {
		return d, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return d, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil || d.DNSPort == 0 {
		return d, errors.New("not a Blocker server")
	}
	return d, nil
}

// remoteFrom builds ip:port. Use IP addresses or .local names in the API URL;
// other hostnames would resolve through this relay itself.
func remoteFrom(api string, port int) (string, error) {
	u, err := url.Parse(api)
	if err != nil {
		return "", err
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil {
		ips, err := net.LookupIP(host)
		if err != nil || len(ips) == 0 {
			return "", fmt.Errorf("cannot resolve %s", host)
		}
		host = ips[0].String()
		for _, ip := range ips {
			if ip.To4() != nil {
				host = ip.String()
				break
			}
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// refresh re-reads the discovery endpoint so a changed DNS port is followed.
func (r *Relay) refresh(api string) {
	d, err := discover(api)
	if err != nil {
		r.up.Store(false)
		return
	}
	remote, err := remoteFrom(api, d.DNSPort)
	if err != nil {
		return
	}
	r.mu.Lock()
	if r.remote != remote {
		log.Printf("relay: server %q -> %s", d.Name, remote)
	}
	r.remote, r.name = remote, d.Name
	r.mu.Unlock()
	r.up.Store(true)
}

// pollLoop: every 5s re-apply system DNS to the *current* primary service
// (follows Wi-Fi <-> Ethernet) and retry a failed start; every 30s re-read discovery.
func (r *Relay) pollLoop(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if api := r.api(); api != "" && n%6 == 0 {
			r.refresh(api)
		}
		r.mu.RLock()
		on := r.st.Enabled
		r.mu.RUnlock()
		if on {
			_ = r.activate()
		}
	}
}

// ---------- control API (token) ----------

func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (r *Relay) status() map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return map[string]any{"api": r.st.API, "name": r.name, "remote": r.remote, "enabled": r.st.Enabled,
		"up": r.up.Load(), "using_fallback": r.fallback.Load(), "listening": r.srv != nil, "error": r.lastErr,
		"mode": r.active, "method": r.st.Mode}
}

func (r *Relay) control() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /relay/status", func(w http.ResponseWriter, _ *http.Request) { jsonOut(w, r.status()) })
	mux.HandleFunc("POST /relay/target", r.setTarget)
	mux.HandleFunc("POST /relay/enable", r.enable)
	mux.HandleFunc("POST /relay/disable", r.disable)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
		if !loopbackHost(req.Host) || subtle.ConstantTimeCompare([]byte(got), []byte(r.ctl)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, req)
	})
}

// setTarget points the relay at a server: it reads that server's discovery
// endpoint and maps 127.0.0.1:53 to the DNS port found there.
func (r *Relay) setTarget(w http.ResponseWriter, req *http.Request) {
	var b struct {
		API string `json:"api"`
	}
	if err := json.NewDecoder(req.Body).Decode(&b); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	api := strings.TrimRight(strings.TrimSpace(b.API), "/")
	if u, err := url.Parse(api); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, "enter a full URL such as http://192.168.1.10:8553", 400)
		return
	}
	d, err := discover(api)
	if err != nil {
		http.Error(w, "cannot reach a Blocker server there: "+err.Error(), 502)
		return
	}
	remote, err := remoteFrom(api, d.DNSPort)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	r.mu.Lock()
	r.st.API, r.remote, r.name = api, remote, d.Name
	r.mu.Unlock()
	r.save()
	r.downUntil.Store(0)
	r.up.Store(true)
	jsonOut(w, r.status())
}

// enable body (all optional): {"mode":"auto|relay|pf","takeover":true}.
// A 409 with the existing pf rules means the app should ask the user before retrying with takeover.
func (r *Relay) enable(w http.ResponseWriter, req *http.Request) {
	var b struct {
		Mode     string `json:"mode"`
		Takeover bool   `json:"takeover"`
	}
	_ = json.NewDecoder(req.Body).Decode(&b)
	switch b.Mode {
	case "", "auto", "relay", "pf":
	default:
		http.Error(w, "mode must be auto, relay or pf", 400)
		return
	}
	r.mu.RLock()
	remote := r.remote
	r.mu.RUnlock()
	if remote == "" {
		http.Error(w, "choose a server first", 400)
		return
	}
	if b.Mode != "" {
		r.mu.Lock()
		r.st.Mode = b.Mode
		r.mu.Unlock()
	}
	if err := r.activateWith(b.Takeover); err != nil {
		var ce *sysdns.ConflictError
		if errors.As(err, &ce) {
			_, ps, _ := net.SplitHostPort(remote)
			port, _ := strconv.Atoi(ps)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"conflict": true, "editable": ce.Editable, "rules": ce.Rules, "port": port})
			return
		}
		http.Error(w, err.Error(), 500)
		return
	}
	r.mu.Lock()
	r.st.Enabled = true
	if b.Takeover {
		r.st.Takeover = true
	}
	r.mu.Unlock()
	r.save()
	jsonOut(w, r.status())
}

func (r *Relay) disable(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	r.st.Enabled, r.st.Takeover = false, false
	r.mu.Unlock()
	r.save()
	r.deactivate()
	jsonOut(w, r.status())
}

func loopbackHost(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	h = strings.Trim(h, "[]")
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}
