package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) defaultRetainDays() int {
	if s.DefaultRetainDays > 0 {
		return s.DefaultRetainDays
	}
	return 30
}

// DELETE /api/queries?scope=all | older_than_days=N | older_than_hours=H | before=YYYY-MM-DD|RFC3339|unix_ms
func (s *Server) deleteQueries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scope := strings.ToLower(strings.TrimSpace(q.Get("scope")))
	olderDaysStr := strings.TrimSpace(q.Get("older_than_days"))
	olderHoursStr := strings.TrimSpace(q.Get("older_than_hours"))
	beforeStr := strings.TrimSpace(q.Get("before"))

	var (
		deleted int64
		err     error
	)
	switch {
	case scope == "all":
		deleted, err = s.Store.ClearQueries()
	case olderDaysStr != "":
		days, convErr := strconv.Atoi(olderDaysStr)
		if convErr != nil || days < 1 || days > 3650 {
			fail(w, http.StatusBadRequest, errors.New("older_than_days must be between 1 and 3650"))
			return
		}
		cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
		deleted, err = s.Store.PruneBefore(cutoff)
	case olderHoursStr != "":
		hours, convErr := strconv.Atoi(olderHoursStr)
		if convErr != nil || hours < 1 || hours > 24*3650 {
			fail(w, http.StatusBadRequest, errors.New("older_than_hours must be positive"))
			return
		}
		cutoff := time.Now().Add(-time.Duration(hours) * time.Hour).UnixMilli()
		deleted, err = s.Store.PruneBefore(cutoff)
	case beforeStr != "":
		cutoffMs, parseErr := parseBeforeCutoff(beforeStr)
		if parseErr != nil {
			fail(w, http.StatusBadRequest, parseErr)
			return
		}
		deleted, err = s.Store.PruneBefore(cutoffMs)
	default:
		fail(w, http.StatusBadRequest, errors.New("specify scope=all, older_than_days, older_than_hours, or before"))
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]int64{"deleted": deleted})
}

func parseBeforeCutoff(raw string) (int64, error) {
	if ms, err := strconv.ParseInt(raw, 10, 64); err == nil && ms > 0 {
		return ms, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UnixMilli(), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, time.Local); err == nil {
		return t.UnixMilli(), nil
	}
	return 0, errors.New("before must be YYYY-MM-DD, RFC3339, or Unix milliseconds")
}

// GET /api/queries/retention
func (s *Server) getQueryRetention(w http.ResponseWriter, r *http.Request) {
	def := s.defaultRetainDays()
	writeJSON(w, map[string]int{
		"retain_days":  s.Store.RetainDays(def),
		"default_days": def,
	})
}

// PUT /api/queries/retention {"retain_days": 7, "prune_now": true}
func (s *Server) setQueryRetention(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RetainDays int  `json:"retain_days"`
		PruneNow   bool `json:"prune_now"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, errors.New("invalid JSON body"))
		return
	}
	if err := s.Store.SetRetainDays(body.RetainDays); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var deleted int64
	if body.PruneNow {
		d := time.Duration(body.RetainDays) * 24 * time.Hour
		var err error
		deleted, err = s.Store.PruneBefore(time.Now().Add(-d).UnixMilli())
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		_ = s.Store.PruneThreatEvents(d)
	}
	writeJSON(w, map[string]any{
		"retain_days":  body.RetainDays,
		"default_days": s.defaultRetainDays(),
		"deleted":      deleted,
	})
}
