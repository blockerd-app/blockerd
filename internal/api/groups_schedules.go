package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/store"
)

func policyStatus(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrInvalidInput):
		fail(w, http.StatusBadRequest, err)
	case errors.Is(err, store.ErrGroupExists):
		fail(w, http.StatusConflict, err)
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, errors.New("not found"))
	default:
		fail(w, http.StatusInternalServerError, err)
	}
	return true
}

// ---- Client Groups ----

func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.Store.ClientGroups()
	if policyStatus(w, err) {
		return
	}
	writeJSON(w, groups)
}

func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	var in store.ClientGroup
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	created, err := s.Store.CreateClientGroup(in)
	if policyStatus(w, err) {
		return
	}
	s.changed()
	writeStatus(w, http.StatusCreated, created)
}

func (s *Server) updateGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in store.ClientGroup
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	updated, err := s.Store.UpdateClientGroup(id, in)
	if policyStatus(w, err) {
		return
	}
	s.changed()
	writeJSON(w, updated)
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Store.DeleteClientGroup(id); policyStatus(w, err) {
		return
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

// ---- Time-Based Schedules ----

type schedulesListResponse struct {
	Schedules     []store.Schedule `json:"schedules"`
	ServerTime    string           `json:"server_time"`
	ServerTZ      string           `json:"server_tz"`
	ServerWeekday int              `json:"server_weekday"`
}

func (s *Server) validateScheduleDomains(domains []string) error {
	for _, d := range domains {
		if _, _, _, err := blocklist.ParseRule(d); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) listSchedules(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	if s.Mgr != nil && s.Mgr.Now != nil {
		now = s.Mgr.Now()
	}
	scheds, err := s.Store.SchedulesAt(now)
	if policyStatus(w, err) {
		return
	}
	tzName, _ := now.Zone()
	writeJSON(w, schedulesListResponse{
		Schedules:     scheds,
		ServerTime:    now.Format("15:04"),
		ServerTZ:      tzName,
		ServerWeekday: int(now.Weekday()),
	})
}

func (s *Server) createSchedule(w http.ResponseWriter, r *http.Request) {
	var in store.Schedule
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.validateScheduleDomains(in.Domains); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	created, err := s.Store.CreateSchedule(in)
	if policyStatus(w, err) {
		return
	}
	s.changed()
	writeStatus(w, http.StatusCreated, created)
}

func (s *Server) updateSchedule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in store.Schedule
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.validateScheduleDomains(in.Domains); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	updated, err := s.Store.UpdateSchedule(id, in)
	if policyStatus(w, err) {
		return
	}
	s.changed()
	writeJSON(w, updated)
}

func (s *Server) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Store.DeleteSchedule(id); policyStatus(w, err) {
		return
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}
