package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

type pendingReq struct {
	Name string    `json:"name"`
	IP   string    `json:"ip"`
	At   time.Time `json:"at"`
}

type readyTok struct {
	tok string
	at  time.Time
}

type enrollState struct {
	mu    sync.Mutex
	pend  map[string]pendingReq
	ready map[string]readyTok // approved, waiting for the client to collect
	last  map[string]time.Time
}

func (e *enrollState) init() {
	if e.pend == nil {
		e.pend, e.ready, e.last = map[string]pendingReq{}, map[string]readyTok{}, map[string]time.Time{}
	}
	now := time.Now()
	for id, p := range e.pend {
		if now.Sub(p.At) > time.Hour {
			delete(e.pend, id)
		}
	}
	for id, t := range e.ready {
		if now.Sub(t.at) > 10*time.Minute {
			delete(e.ready, id)
		}
	}
	if len(e.last) > 2000 {
		e.last = map[string]time.Time{}
	}
}

func (s *Server) enrollMode() string {
	if s.EnrollMode == "" {
		return "auto"
	}
	return s.EnrollMode
}

func writeStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// enroll is how a client obtains its token. The client sends its stable id;
// the server answers with a token shown only once. An id that already has a
// token cannot enroll again (nobody can take over an existing client).
//
//	auto     the token is issued immediately (trust on first use)
//	approve  202 until an admin approves in the portal; the client keeps asking
//	off      refused; an admin hands out tokens manually
func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	if s.Token == "" {
		http.Error(w, "this server does not use tokens", http.StatusBadRequest)
		return
	}
	var b struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b); err != nil || !validID(b.ID) {
		http.Error(w, "send {\"id\": \"<8-64 hex chars>\", \"name\": \"...\"}", http.StatusBadRequest)
		return
	}
	mode := s.enrollMode()
	if mode == "off" {
		http.Error(w, "enrollment is disabled; ask the admin for a token", http.StatusForbidden)
		return
	}
	name := strings.TrimSpace(b.Name)
	if len(name) > 64 {
		name = name[:64]
	}
	ip := model.NormIP(r.RemoteAddr)

	e := &s.enr
	e.mu.Lock()
	defer e.mu.Unlock()
	e.init()
	if t, ok := e.ready[b.ID]; ok { // approved earlier: hand it over once
		delete(e.ready, b.ID)
		writeJSON(w, map[string]string{"token": t.tok, "client_id": b.ID})
		return
	}
	now := time.Now()
	if now.Sub(e.last[ip]) < 3*time.Second {
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}
	e.last[ip] = now
	if rv, _ := s.Store.IsRevoked(b.ID); rv {
		http.Error(w, "access was revoked by the admin", http.StatusForbidden)
		return
	}
	if has, _ := s.Store.HasToken(b.ID); has {
		http.Error(w, "already enrolled; ask the admin to issue a new token", http.StatusConflict)
		return
	}
	if mode == "approve" {
		if _, ok := e.pend[b.ID]; !ok && len(e.pend) >= 50 {
			http.Error(w, "too many pending requests", http.StatusTooManyRequests)
			return
		}
		e.pend[b.ID] = pendingReq{Name: name, IP: ip, At: now}
		writeStatus(w, http.StatusAccepted, map[string]string{"status": "pending"})
		return
	}
	if _, _, err := s.Store.TouchClient(b.ID, name, ip); status(w, err) {
		return
	}
	tok, err := s.Store.IssueToken(b.ID)
	if status(w, err) {
		return
	}
	s.Mgr.SyncClients()
	writeJSON(w, map[string]string{"token": tok, "client_id": b.ID})
}

// ---- admin: pending approvals and manual tokens ----

func (s *Server) listPending(w http.ResponseWriter, r *http.Request) {
	e := &s.enr
	e.mu.Lock()
	e.init()
	out := []map[string]any{}
	for id, p := range e.pend {
		out = append(out, map[string]any{"id": id, "name": p.Name, "ip": p.IP, "at": p.At.Unix()})
	}
	e.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i]["at"].(int64) < out[j]["at"].(int64) })
	writeJSON(w, out)
}

func (s *Server) approve(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	e := &s.enr
	e.mu.Lock()
	defer e.mu.Unlock()
	e.init()
	p, ok := e.pend[id]
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if _, _, err := s.Store.TouchClient(id, p.Name, p.IP); status(w, err) {
		return
	}
	tok, err := s.Store.IssueToken(id)
	if status(w, err) {
		return
	}
	e.ready[id] = readyTok{tok: tok, at: time.Now()}
	delete(e.pend, id)
	s.Mgr.SyncClients()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deny(w http.ResponseWriter, r *http.Request) {
	e := &s.enr
	e.mu.Lock()
	e.init()
	delete(e.pend, r.PathValue("id"))
	e.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// issueToken gives an admin a fresh token for a client (for devices that cannot
// enroll themselves). It replaces the old one and clears a revocation.
func (s *Server) issueToken(w http.ResponseWriter, r *http.Request) {
	tok, err := s.Store.IssueToken(r.PathValue("id"))
	if status(w, err) {
		return
	}
	writeJSON(w, map[string]string{"token": tok})
}
