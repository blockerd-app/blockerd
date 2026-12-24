package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/blockerd-app/blockerd/internal/alerts"
)

func (s *Server) alertsManager() *alerts.Manager {
	if s.Alerts != nil {
		return s.Alerts
	}
	return alerts.NewManager(s.Store, s.Name, nil)
}

func (s *Server) listAlerts(w http.ResponseWriter, r *http.Request) {
	ws, hist := s.alertsManager().List()
	writeJSON(w, map[string]any{
		"webhooks":   ws,
		"deliveries": hist,
	})
}

func (s *Server) createAlert(w http.ResponseWriter, r *http.Request) {
	if s.Alerts == nil {
		fail(w, 503, errors.New("alerts manager is not initialized"))
		return
	}
	var req alerts.Webhook
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		fail(w, 400, err)
		return
	}
	created, err := s.Alerts.Create(req)
	if err != nil {
		fail(w, 400, err)
		return
	}
	s.bumpPolicyRev()
	writeStatus(w, http.StatusCreated, created)
}

func (s *Server) updateAlert(w http.ResponseWriter, r *http.Request) {
	if s.Alerts == nil {
		fail(w, 503, errors.New("alerts manager is not initialized"))
		return
	}
	var req struct {
		alerts.Webhook
		ClearToken bool `json:"clear_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		fail(w, 400, err)
		return
	}
	updated, err := s.Alerts.Update(r.PathValue("id"), req.Webhook, req.ClearToken)
	if err != nil {
		if err.Error() == "webhook not found" {
			fail(w, 404, err)
			return
		}
		fail(w, 400, err)
		return
	}
	s.bumpPolicyRev()
	writeJSON(w, updated)
}

func (s *Server) deleteAlert(w http.ResponseWriter, r *http.Request) {
	if s.Alerts == nil {
		fail(w, 503, errors.New("alerts manager is not initialized"))
		return
	}
	if err := s.Alerts.Delete(r.PathValue("id")); err != nil {
		fail(w, 404, err)
		return
	}
	s.bumpPolicyRev()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testAlert(w http.ResponseWriter, r *http.Request) {
	if s.Alerts == nil {
		fail(w, 503, errors.New("alerts manager is not initialized"))
		return
	}
	del, err := s.Alerts.SendTest(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err)
		return
	}
	writeJSON(w, del)
}
