package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type CategoryResponse struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Group       string   `json:"group"`
	Icon        string   `json:"icon"`
	Enabled     bool     `json:"enabled"`
	Global      bool     `json:"global"`
	Clients     []string `json:"clients"`
	Count       int      `json:"count"`
	Updated     int64    `json:"updated"`
	Error       string   `json:"error"`
	Sources     []string `json:"sources"`
}

func (s *Server) listCategories(w http.ResponseWriter, r *http.Request) {
	states, err := s.Store.CategoryStates()
	if err != nil {
		fail(w, 500, err)
		return
	}
	cat := s.Mgr.GetCatalog()
	out := make([]CategoryResponse, 0, len(cat.Categories))
	for _, def := range cat.Categories {
		item := CategoryResponse{
			ID:          def.ID,
			Name:        def.Name,
			Description: def.Description,
			Group:       def.Group,
			Icon:        def.Icon,
			Global:      true,
			Clients:     []string{},
			Sources:     def.FeedURLs(),
		}
		if st := states[def.ID]; st != nil {
			item.Enabled = st.Enabled
			item.Global = st.Global
			if len(st.Clients) > 0 {
				item.Clients = st.Clients
			}
			item.Count = st.Count
			item.Updated = st.Updated
			item.Error = st.Error
		}
		if s.effectiveMode() == "standalone" {
			item.Global = true
			item.Clients = []string{}
		}
		out = append(out, item)
	}
	writeJSON(w, out)
}

func (s *Server) setCategory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	def, ok := s.Mgr.GetCatalog().Get(id)
	if !ok {
		fail(w, 404, errors.New("unknown category"))
		return
	}
	var body struct {
		Enabled *bool    `json:"enabled"`
		Global  *bool    `json:"global"`
		Clients []string `json:"clients"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, 400, err)
		return
	}

	states, err := s.Store.CategoryStates()
	if err != nil {
		fail(w, 500, err)
		return
	}
	cur := states[id]

	enabled := false
	global := true
	clients := []string{}
	if cur != nil {
		enabled = cur.Enabled
		global = cur.Global
		clients = cur.Clients
	}
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	if s.effectiveMode() == "standalone" {
		global = true
		clients = nil
	} else {
		if body.Global != nil {
			global = *body.Global
		}
		if body.Clients != nil {
			clients = body.Clients
		}
		if global {
			clients = nil
		}
	}

	if err := s.Store.SetCategory(def.ID, def.FeedURLs(), enabled, global, clients); err != nil {
		fail(w, 500, err)
		return
	}
	if s.Cache != nil {
		s.Cache.Flush()
	}
	s.rebuild(false)

	resp := CategoryResponse{
		ID:          def.ID,
		Name:        def.Name,
		Description: def.Description,
		Group:       def.Group,
		Icon:        def.Icon,
		Enabled:     enabled,
		Global:      global,
		Clients:     clients,
		Sources:     def.FeedURLs(),
	}
	if resp.Clients == nil {
		resp.Clients = []string{}
	}
	if cur != nil && enabled {
		resp.Count = cur.Count
		resp.Updated = cur.Updated
		resp.Error = cur.Error
	}
	writeJSON(w, resp)
}

func (s *Server) refreshCategories(w http.ResponseWriter, r *http.Request) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		s.Mgr.SyncCatalog(ctx)
		_ = s.Mgr.Refresh(ctx, true)
	}()
	w.WriteHeader(http.StatusAccepted)
}
