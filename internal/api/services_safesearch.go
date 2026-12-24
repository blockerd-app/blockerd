package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/store"
)

type serviceView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Group       string   `json:"group"`
	Description string   `json:"description"`
	Domains     []string `json:"domains"`
	Enabled     bool     `json:"enabled"`
	Global      bool     `json:"global"`
	GroupIDs    []string `json:"group_ids"`
	ClientIDs   []string `json:"client_ids"`
}

type safeSearchView struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	SupportsModes  bool     `json:"supports_modes"`
	Target         string   `json:"target"`
	TargetStrict   string   `json:"target_strict"`
	TargetModerate string   `json:"target_moderate,omitempty"`
	Domains        []string `json:"domains"`
	Enabled        bool     `json:"enabled"`
	Mode           string   `json:"mode"`
	Global         bool     `json:"global"`
	GroupIDs       []string `json:"group_ids"`
	ClientIDs      []string `json:"client_ids"`
}

func (s *Server) listServices(w http.ResponseWriter, r *http.Request) {
	policies, err := s.Store.ServicePolicies()
	if status(w, err) {
		return
	}
	defs := blocklist.DefaultServices()
	out := make([]serviceView, 0, len(defs))
	for _, d := range defs {
		p, ok := policies[d.ID]
		v := serviceView{
			ID:          d.ID,
			Name:        d.Name,
			Group:       d.Group,
			Description: d.Description,
			Domains:     d.Domains,
			Enabled:     ok && p.Enabled,
			Global:      !ok || p.Global,
			GroupIDs:    []string{},
			ClientIDs:   []string{},
		}
		if ok {
			v.GroupIDs = p.GroupIDs
			v.ClientIDs = p.ClientIDs
		}
		out = append(out, v)
	}
	writeJSON(w, out)
}

func (s *Server) setService(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d, ok := blocklist.ServiceByID(id)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("unknown service"))
		return
	}
	var body struct {
		Enabled   *bool    `json:"enabled"`
		Global    *bool    `json:"global"`
		GroupIDs  []string `json:"group_ids"`
		ClientIDs []string `json:"client_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	policies, _ := s.Store.ServicePolicies()
	cur, had := policies[d.ID]
	next := store.ServicePolicy{
		ID:        d.ID,
		Enabled:   had && cur.Enabled,
		Global:    !had || cur.Global,
		GroupIDs:  cur.GroupIDs,
		ClientIDs: cur.ClientIDs,
	}
	if body.Enabled != nil {
		next.Enabled = *body.Enabled
	}
	if body.Global != nil {
		next.Global = *body.Global
	}
	if body.GroupIDs != nil {
		next.GroupIDs = body.GroupIDs
	}
	if body.ClientIDs != nil {
		next.ClientIDs = body.ClientIDs
	}
	saved, err := s.Store.SetServicePolicy(next)
	if status(w, err) {
		return
	}
	s.changed()
	writeJSON(w, serviceView{
		ID:          d.ID,
		Name:        d.Name,
		Group:       d.Group,
		Description: d.Description,
		Domains:     d.Domains,
		Enabled:     saved.Enabled,
		Global:      saved.Global,
		GroupIDs:    saved.GroupIDs,
		ClientIDs:   saved.ClientIDs,
	})
}

func (s *Server) listSafeSearch(w http.ResponseWriter, r *http.Request) {
	policies, err := s.Store.SafeSearchPolicies()
	if status(w, err) {
		return
	}
	defs := blocklist.DefaultSafeSearch()
	out := make([]safeSearchView, 0, len(defs))
	for _, d := range defs {
		p, ok := policies[d.ID]
		mode := "strict"
		if ok && p.Mode != "" {
			mode = p.Mode
		}
		v := safeSearchView{
			ID:             d.ID,
			Name:           d.Name,
			Description:    d.Description,
			SupportsModes:  d.SupportsModes,
			Target:         d.TargetFor(mode),
			TargetStrict:   d.TargetStrict,
			TargetModerate: d.TargetModerate,
			Domains:        d.Domains,
			Enabled:        ok && p.Enabled,
			Mode:           mode,
			Global:         !ok || p.Global,
			GroupIDs:       []string{},
			ClientIDs:      []string{},
		}
		if ok {
			v.GroupIDs = p.GroupIDs
			v.ClientIDs = p.ClientIDs
		}
		out = append(out, v)
	}
	writeJSON(w, out)
}

func (s *Server) setSafeSearch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d, ok := blocklist.SafeSearchByID(id)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("unknown safesearch engine"))
		return
	}
	var body struct {
		Enabled   *bool    `json:"enabled"`
		Mode      *string  `json:"mode"`
		Global    *bool    `json:"global"`
		GroupIDs  []string `json:"group_ids"`
		ClientIDs []string `json:"client_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	policies, _ := s.Store.SafeSearchPolicies()
	cur, had := policies[d.ID]
	next := store.SafeSearchPolicy{
		ID:        d.ID,
		Enabled:   had && cur.Enabled,
		Mode:      cur.Mode,
		Global:    !had || cur.Global,
		GroupIDs:  cur.GroupIDs,
		ClientIDs: cur.ClientIDs,
	}
	if next.Mode == "" {
		next.Mode = "strict"
	}
	if body.Enabled != nil {
		next.Enabled = *body.Enabled
	}
	if body.Mode != nil {
		next.Mode = *body.Mode
	}
	if body.Global != nil {
		next.Global = *body.Global
	}
	if body.GroupIDs != nil {
		next.GroupIDs = body.GroupIDs
	}
	if body.ClientIDs != nil {
		next.ClientIDs = body.ClientIDs
	}
	saved, err := s.Store.SetSafeSearchPolicy(next)
	if status(w, err) {
		return
	}
	s.changed()
	writeJSON(w, safeSearchView{
		ID:             d.ID,
		Name:           d.Name,
		Description:    d.Description,
		SupportsModes:  d.SupportsModes,
		Target:         d.TargetFor(saved.Mode),
		TargetStrict:   d.TargetStrict,
		TargetModerate: d.TargetModerate,
		Domains:        d.Domains,
		Enabled:        saved.Enabled,
		Mode:           saved.Mode,
		Global:         saved.Global,
		GroupIDs:       saved.GroupIDs,
		ClientIDs:      saved.ClientIDs,
	})
}
