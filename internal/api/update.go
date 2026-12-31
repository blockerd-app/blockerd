package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultUpdateURL       = "https://downloads.blockerd.app/latest/latest.json"
	DefaultDownloadPageURL = "https://blockerd.app/#download"
	DefaultReleasesBaseURL = "https://github.com/blockerd-app/blockerd/releases/tag/v"
	updateCacheTTL         = 24 * time.Hour
	updateErrorCacheTTL    = 1 * time.Hour
	settingUpdateCheck     = "update_check_enabled"
)

type updateState struct {
	mu              sync.Mutex
	checkedAt       time.Time
	latestVersion   string
	downloadURL     string
	releaseNotesURL string
	lastErr         string
	fetching        bool
	client          *http.Client
	manifestURL     string // optional override for tests
}

// UpdateStatus is returned by GET /api/update, PUT /api/update, and POST /api/update/check.
type UpdateStatus struct {
	Enabled         bool   `json:"enabled"`
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	DownloadURL     string `json:"download_url"`
	ReleaseNotesURL string `json:"release_notes_url,omitempty"`
	CheckedAt       int64  `json:"checked_at,omitempty"`
	Error           string `json:"error,omitempty"`
}

type latestManifest struct {
	Version         string `json:"version"`
	BaseURL         string `json:"base_url"`
	ReleaseNotesURL string `json:"release_notes_url,omitempty"`
}

func (s *Server) updateCheckEnabled() bool {
	if s.Store != nil {
		if v, err := s.Store.Setting(settingUpdateCheck); err == nil && strings.TrimSpace(v) != "" {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "false", "0", "no", "off":
				return false
			case "true", "1", "yes", "on":
				return true
			}
		}
	}
	if env := strings.ToLower(strings.TrimSpace(os.Getenv("BLOCKERD_UPDATE_CHECK"))); env != "" {
		switch env {
		case "false", "0", "no", "off":
			return false
		}
	}
	return true
}

func (s *Server) updateManifestURL() string {
	s.upd.mu.Lock()
	override := s.upd.manifestURL
	s.upd.mu.Unlock()
	if override != "" {
		return override
	}
	if env := strings.TrimSpace(os.Getenv("BLOCKERD_UPDATE_URL")); env != "" {
		return env
	}
	return DefaultUpdateURL
}

func (s *Server) updateHTTPClient() *http.Client {
	s.upd.mu.Lock()
	c := s.upd.client
	s.upd.mu.Unlock()
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 4 * time.Second}
}

func (s *Server) snapshotUpdateStatus() UpdateStatus {
	enabled := s.updateCheckEnabled()
	s.upd.mu.Lock()
	latest := s.upd.latestVersion
	dlURL := s.upd.downloadURL
	notesURL := s.upd.releaseNotesURL
	checkedAt := s.upd.checkedAt
	lastErr := s.upd.lastErr
	s.upd.mu.Unlock()

	if dlURL == "" {
		dlURL = DefaultDownloadPageURL
	}
	cur := strings.TrimSpace(Version)
	avail := IsNewerVersion(latest, cur)
	if notesURL == "" && latest != "" {
		notesURL = DefaultReleasesBaseURL + strings.TrimPrefix(latest, "v")
	}
	var checkedUnix int64
	if !checkedAt.IsZero() {
		checkedUnix = checkedAt.Unix()
	}
	return UpdateStatus{
		Enabled:         enabled,
		CurrentVersion:  cur,
		LatestVersion:   latest,
		UpdateAvailable: avail,
		DownloadURL:     dlURL,
		ReleaseNotesURL: notesURL,
		CheckedAt:       checkedUnix,
		Error:           lastErr,
	}
}

func (s *Server) refreshUpdate(ctx context.Context, force bool) UpdateStatus {
	if !force && !s.updateCheckEnabled() {
		return s.snapshotUpdateStatus()
	}

	s.upd.mu.Lock()
	ttl := updateCacheTTL
	if s.upd.lastErr != "" {
		ttl = updateErrorCacheTTL
	}
	fresh := !s.upd.checkedAt.IsZero() && time.Since(s.upd.checkedAt) < ttl
	if !force && fresh {
		s.upd.mu.Unlock()
		return s.snapshotUpdateStatus()
	}
	if s.upd.fetching {
		s.upd.mu.Unlock()
		return s.snapshotUpdateStatus()
	}
	s.upd.fetching = true
	s.upd.mu.Unlock()

	defer func() {
		s.upd.mu.Lock()
		s.upd.fetching = false
		s.upd.mu.Unlock()
	}()

	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.updateManifestURL(), nil)
	if err != nil {
		s.recordUpdateErr(err.Error())
		return s.snapshotUpdateStatus()
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "BlockerD/"+strings.TrimSpace(Version))

	resp, err := s.updateHTTPClient().Do(req)
	if err != nil {
		s.recordUpdateErr("Unable to reach update server")
		return s.snapshotUpdateStatus()
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		s.recordUpdateErr(fmt.Sprintf("Update server returned HTTP %d", resp.StatusCode))
		return s.snapshotUpdateStatus()
	}

	var m latestManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		s.recordUpdateErr("Invalid update manifest")
		return s.snapshotUpdateStatus()
	}
	ver := strings.TrimSpace(strings.TrimPrefix(m.Version, "v"))
	if ver == "" {
		s.recordUpdateErr("Update manifest missing version")
		return s.snapshotUpdateStatus()
	}

	notesURL := strings.TrimSpace(m.ReleaseNotesURL)
	if notesURL == "" {
		notesURL = DefaultReleasesBaseURL + ver
	}

	s.upd.mu.Lock()
	s.upd.latestVersion = ver
	s.upd.downloadURL = DefaultDownloadPageURL
	s.upd.releaseNotesURL = notesURL
	s.upd.checkedAt = time.Now()
	s.upd.lastErr = ""
	s.upd.mu.Unlock()

	return s.snapshotUpdateStatus()
}

func (s *Server) recordUpdateErr(msg string) {
	s.upd.mu.Lock()
	s.upd.checkedAt = time.Now()
	s.upd.lastErr = msg
	s.upd.mu.Unlock()
}

// GET /api/update
func (s *Server) getUpdateStatus(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	writeJSON(w, s.refreshUpdate(r.Context(), force))
}

// POST /api/update/check
func (s *Server) checkUpdateNow(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.refreshUpdate(r.Context(), true))
}

// PUT /api/update
func (s *Server) setUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	val := "false"
	if body.Enabled {
		val = "true"
	}
	if s.Store != nil {
		if err := s.Store.SetSetting(settingUpdateCheck, val); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if !body.Enabled {
		s.upd.mu.Lock()
		s.upd.lastErr = ""
		s.upd.mu.Unlock()
		writeJSON(w, s.snapshotUpdateStatus())
		return
	}
	writeJSON(w, s.refreshUpdate(r.Context(), false))
}

// IsNewerVersion returns true when candidate is strictly newer than current.
// Development placeholders ("", "dev", "0.0.0-dev") never trigger false alerts.
func IsNewerVersion(candidate, current string) bool {
	cand := strings.TrimSpace(strings.TrimPrefix(candidate, "v"))
	cur := strings.TrimSpace(strings.TrimPrefix(current, "v"))
	if cand == "" || cur == "" || cur == "dev" || cur == "0.0.0-dev" {
		return false
	}
	return CompareSemVer(cand, cur) > 0
}

// CompareSemVer compares two SemVer strings (e.g. "0.1.0-beta.11" vs "0.1.0-beta.10").
// Returns -1 if a < b, 0 if equal, +1 if a > b.
func CompareSemVer(a, b string) int {
	pa := parseSemVer(a)
	pb := parseSemVer(b)
	for i := 0; i < 3; i++ {
		if pa.core[i] < pb.core[i] {
			return -1
		}
		if pa.core[i] > pb.core[i] {
			return 1
		}
	}
	// Release version > pre-release version (e.g. 0.1.0 > 0.1.0-beta.11)
	if len(pa.pre) == 0 && len(pb.pre) == 0 {
		return 0
	}
	if len(pa.pre) == 0 {
		return 1
	}
	if len(pb.pre) == 0 {
		return -1
	}
	n := len(pa.pre)
	if len(pb.pre) < n {
		n = len(pb.pre)
	}
	for i := 0; i < n; i++ {
		sa, sb := pa.pre[i], pb.pre[i]
		if sa == sb {
			continue
		}
		na, errA := strconv.Atoi(sa)
		nb, errB := strconv.Atoi(sb)
		switch {
		case errA == nil && errB == nil:
			if na < nb {
				return -1
			}
			return 1
		case errA == nil:
			return -1 // SemVer: numeric identifiers have lower precedence than non-numeric
		case errB == nil:
			return 1
		default:
			if sa < sb {
				return -1
			}
			return 1
		}
	}
	if len(pa.pre) < len(pb.pre) {
		return -1
	}
	if len(pa.pre) > len(pb.pre) {
		return 1
	}
	return 0
}

type parsedSemVer struct {
	core [3]int
	pre  []string
}

func parseSemVer(raw string) parsedSemVer {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var prePart string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		prePart = s[idx+1:]
		s = s[:idx]
	}
	var out parsedSemVer
	parts := strings.Split(s, ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out.core[i] = n
	}
	if prePart != "" {
		out.pre = strings.Split(prePart, ".")
	}
	return out
}
