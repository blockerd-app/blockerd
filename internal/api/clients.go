package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/discovery"
	"github.com/blockerd-app/blockerd/internal/model"
	"github.com/blockerd-app/blockerd/internal/store"
)

func validID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c == '-') {
			return false
		}
	}
	return true
}

// caller identifies the client making the request and learns its current IP.
// With a client token the identity comes from the token. Only when the server
// runs without any admin token (loopback) is the X-Blocker-Client header trusted.
func (s *Server) caller(r *http.Request) (string, error) {
	ip := model.NormIP(r.RemoteAddr)
	id := who(r)
	hdr := r.Header.Get("X-Blocker-Client")
	switch {
	case id.client != "":
		_, changed, err := s.Store.TouchClient(id.client, "", ip)
		if err == nil && changed {
			s.Mgr.SyncClients()
		}
		return id.client, err
	case s.Token == "" && validID(hdr):
		cid, changed, err := s.Store.TouchClient(hdr, strings.TrimSpace(r.Header.Get("X-Blocker-Name")), ip)
		if err == nil && changed {
			s.Mgr.SyncClients()
		}
		return cid, err
	}
	if ip == "" {
		return "", errors.New("cannot determine client address")
	}
	return s.Store.ClientForIP(ip)
}

func (s *Server) bumpPolicyRev() {
	if s.Store == nil || s.Store.Dialect() != store.DialectPostgres {
		return
	}
	if rev, err := s.Store.BumpPolicyRev(); err == nil && s.OnPolicyBump != nil {
		s.OnPolicyBump(rev)
	}
}

func (s *Server) changed() {
	s.bumpPolicyRev()
	s.Cache.Flush()
	s.rebuild(false)
}

func status(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, sql.ErrNoRows):
		fail(w, 404, errors.New("not found"))
	case errors.Is(err, store.ErrUnknownClient):
		fail(w, 400, err)
	case errors.Is(err, store.ErrGlobalRule):
		fail(w, 403, err)
	default:
		fail(w, 500, err)
	}
	return true
}

// ---- clients ----

const clientOnlineWindow = 5 * time.Minute

func (s *Server) listClients(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.Clients()
	if status(w, err) {
		return
	}
	now := time.Now().Unix()
	cutoff := now - int64(clientOnlineWindow/time.Second)
	for i := range c {
		c[i].Online = c[i].LastSeen > 0 && c[i].LastSeen >= cutoff
		if s.Matcher != nil {
			if until, paused := s.Matcher.ClientPause(c[i].ID); paused {
				c[i].Paused = true
				if !until.IsZero() {
					c[i].PauseUntil = until.UnixMilli()
				}
			}
		}
	}
	writeJSON(w, c)
}

func (s *Server) createClient(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string   `json:"name"`
		IPs  []string `json:"ips"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		fail(w, 400, err)
		return
	}
	name := strings.TrimSpace(b.Name)
	if name == "" {
		fail(w, 400, errors.New("client name is required"))
		return
	}
	var cleanIPs []string
	for _, raw := range b.IPs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		ip := model.NormIP(raw)
		if ip == "" {
			fail(w, 400, errors.New("invalid IP address: "+raw))
			return
		}
		cleanIPs = append(cleanIPs, ip)
	}
	cl, err := s.Store.CreateClient(name, cleanIPs)
	if status(w, err) {
		return
	}
	s.changed()
	writeStatus(w, http.StatusCreated, cl)
}

func (s *Server) setClientBlocking(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.Store.ClientExists(id) {
		fail(w, 404, errors.New("client not found"))
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
		Seconds int  `json:"seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, 400, err)
		return
	}
	if body.Seconds < 0 || body.Seconds > 86400 {
		fail(w, 400, errors.New("pause must be between 0 and 86400 seconds"))
		return
	}
	if body.Enabled {
		s.Matcher.ResumeClient(id)
	} else {
		s.Matcher.PauseClient(id, time.Duration(body.Seconds)*time.Second)
	}
	if s.Cache != nil {
		s.Cache.Flush()
	}
	writeJSON(w, s.blockingState(id))
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) {
	if _, err := s.caller(r); status(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) patchClient(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var b struct {
		Name      *string  `json:"name"`
		AddIPs    []string `json:"add_ips"`
		RemoveIPs []string `json:"remove_ips"`
		Revoked   *bool    `json:"revoked"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		fail(w, 400, err)
		return
	}
	if b.Name != nil {
		if n := strings.TrimSpace(*b.Name); n != "" {
			if status(w, s.Store.RenameClient(id, n)) {
				return
			}
		}
	}
	if b.Revoked != nil {
		if status(w, s.Store.SetRevoked(id, *b.Revoked)) {
			return
		}
	}
	for _, raw := range b.AddIPs {
		ip := model.NormIP(raw)
		if ip == "" {
			fail(w, 400, errors.New("invalid IP address: "+raw))
			return
		}
		if status(w, s.Store.AddClientIP(id, ip)) {
			return
		}
	}
	for _, raw := range b.RemoveIPs {
		if status(w, s.Store.RemoveClientIP(id, model.NormIP(raw))) {
			return
		}
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteClient(w http.ResponseWriter, r *http.Request) {
	if status(w, s.Store.DeleteClient(r.PathValue("id"))) {
		return
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/clients/discover (admin): probes LAN clients (or a single client_id)
// via Local DNS, mDNS reverse PTR, router PTR, /etc/hosts, and OS ARP/neighbor
// tables to resolve hostnames, MAC addresses, and hardware OUI vendors.
func (s *Server) discoverClients(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClientID string `json:"client_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			fail(w, 400, err)
			return
		}
	}
	target := strings.TrimSpace(body.ClientID)
	if target != "" && !s.Store.ClientExists(target) {
		fail(w, 404, errors.New("client not found"))
		return
	}
	disc := s.Discoverer
	if disc == nil {
		disc = &discovery.Discoverer{
			Store:    s.Store,
			LocalDNS: s.LocalDNS,
		}
	}
	stats, err := disc.Sweep(r.Context(), target)
	if status(w, err) {
		return
	}
	if stats.Updated > 0 || stats.Renamed > 0 {
		s.bumpPolicyRev()
	}
	writeJSON(w, stats)
}

// ---- rules ----

func (s *Server) rules(w http.ResponseWriter, r *http.Request) {
	rs, err := s.Store.Rules()
	if status(w, err) {
		return
	}
	if id := who(r); !id.portalRead() { // clients see global rules and their own, never other clients
		mine := []store.Rule{}
		for _, ru := range rs {
			switch {
			case ru.Global:
				ru.Clients = []string{}
				mine = append(mine, ru)
			case slices.Contains(ru.Clients, id.client):
				ru.Clients = []string{id.client}
				mine = append(mine, ru)
			}
		}
		rs = mine
	}
	writeJSON(w, rs)
}

// addRule: scope "self" limits the rule to the calling client (what the Mac app
// sends), "clients" to the listed client ids, "all" (default) applies to everyone.
func (s *Server) addRule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain  string   `json:"domain"`
		Kind    string   `json:"kind"`
		Scope   string   `json:"scope"`
		Clients []string `json:"clients"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, 400, err)
		return
	}
	if req.Kind != "allow" && req.Kind != "deny" {
		fail(w, 400, errors.New("choose allow or deny"))
		return
	}
	norm, _, _, err := blocklist.ParseRule(req.Domain)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if id := who(r); id.readonly && !id.admin {
		fail(w, 403, errors.New("read-only role cannot add rules"))
		return
	}
	if id := who(r); !id.admin { // clients can only add rules for themselves
		if req.Scope != "" && req.Scope != "self" {
			fail(w, 403, errors.New("clients can only add rules for themselves"))
			return
		}
		req.Scope = "self"
	}
	global, ids := false, req.Clients
	switch req.Scope {
	case "self":
		cid, err := s.caller(r)
		if status(w, err) {
			return
		}
		ids = []string{cid}
	case "clients":
		if len(ids) == 0 {
			fail(w, 400, errors.New("choose at least one client"))
			return
		}
	case "all", "":
		global, ids = true, nil
	default:
		fail(w, 400, errors.New("scope must be self, clients or all"))
		return
	}
	id, err := s.Store.UpsertRule(norm, req.Kind, global, ids)
	if status(w, err) {
		return
	}
	s.changed()
	writeJSON(w, map[string]any{"id": id})
}

// patchRule is the admin edit: make global, or add/remove clients.
func (s *Server) patchRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 400, err)
		return
	}
	var b struct {
		Global *bool    `json:"global"`
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		fail(w, 400, err)
		return
	}
	if status(w, s.Store.PatchRule(id, b.Global, b.Add, b.Remove)) {
		return
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if cl := who(r); cl.readonly && !cl.admin {
		fail(w, 403, errors.New("read-only role cannot delete rules"))
		return
	}
	if cl := who(r); !cl.admin { // a client can only leave a rule
		if _, err := s.Store.RemoveClientFromRule(id, cl.client); status(w, err) {
			return
		}
		s.changed()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if status(w, s.Store.DeleteRule(id)) {
		return
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/stats/clients?hours=24&limit=50 (admin): queries, blocked and allowed per client.
func (s *Server) clientStats(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.ClientStats(sinceMs(r), min(intParam(r, "limit", 50), 200))
	if status(w, err) {
		return
	}
	writeJSON(w, rows)
}
