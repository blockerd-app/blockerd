package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultUpdateURL = "https://downloads.blockerd.app/latest/latest.json"
	updateCacheTTL   = 24 * time.Hour
	updateErrorTTL   = 1 * time.Hour
)

type updateManifest struct {
	Version string `json:"version"`
}

func (m *Model) updateEndpoint() string {
	if u := strings.TrimSpace(m.updateURL); u != "" {
		return u
	}
	if env := strings.TrimSpace(os.Getenv("BLOCKERD_UPDATE_URL")); env != "" {
		return env
	}
	return DefaultUpdateURL
}

func (m *Model) updateClient() *http.Client {
	if m.updateHTTP != nil {
		return m.updateHTTP
	}
	return &http.Client{Timeout: 8 * time.Second}
}

func updateDownloadURLForOS(goos string) string {
	switch goos {
	case "windows":
		return "https://blockerd.app/#download-windows"
	case "linux":
		return "https://blockerd.app/#download-linux-desktop"
	case "darwin":
		return "https://blockerd.app/#download-macos"
	default:
		return "https://blockerd.app/#download"
	}
}

func updateReleaseNotesURL(ver string) string {
	v := strings.TrimPrefix(strings.TrimSpace(ver), "v")
	if v == "" {
		return "https://github.com/blockerd-app/blockerd/releases"
	}
	return "https://github.com/blockerd-app/blockerd/releases/tag/v" + v
}

// CheckForUpdates forces an immediate check against downloads.blockerd.app/latest/latest.json.
func (m *Model) CheckForUpdates(ctx context.Context) error {
	return m.fetchLatestRelease(ctx)
}

// maybeAutoCheckUpdates checks for a new release at most once every 24 hours
// (or once per hour after an error) when automatic checks are enabled.
func (m *Model) maybeAutoCheckUpdates(ctx context.Context) {
	m.mu.Lock()
	enabled := m.state.CheckUpdates
	last := m.lastUpdateCheck
	hadErr := m.state.UpdateError != ""
	inFlight := m.updateChecking
	if !enabled || inFlight {
		m.mu.Unlock()
		return
	}
	ttl := updateCacheTTL
	if hadErr {
		ttl = updateErrorTTL
	}
	if !last.IsZero() && time.Since(last) < ttl {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	_ = m.fetchLatestRelease(ctx)
}

func (m *Model) fetchLatestRelease(ctx context.Context) error {
	m.mu.Lock()
	if m.updateChecking {
		m.mu.Unlock()
		return nil
	}
	m.updateChecking = true
	goos := m.state.OS
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.updateChecking = false
		m.mu.Unlock()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.updateEndpoint(), nil)
	if err != nil {
		m.recordUpdateError(err)
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "BlockerD-Desktop/"+strings.TrimSpace(AppVersion))

	resp, err := m.updateClient().Do(req)
	if err != nil {
		m.recordUpdateError(err)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("update check returned HTTP %d", resp.StatusCode)
		m.recordUpdateError(err)
		return err
	}

	var manifest updateManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&manifest); err != nil {
		err = fmt.Errorf("invalid update manifest: %w", err)
		m.recordUpdateError(err)
		return err
	}

	latest := strings.TrimPrefix(strings.TrimSpace(manifest.Version), "v")
	if latest == "" {
		err = fmt.Errorf("update manifest missing version")
		m.recordUpdateError(err)
		return err
	}

	now := time.Now().UTC()
	m.mu.Lock()
	m.lastUpdateCheck = now
	m.state.LatestVersion = latest
	m.state.UpdateDownloadURL = updateDownloadURLForOS(goos)
	m.state.UpdateReleaseNotesURL = updateReleaseNotesURL(latest)
	m.state.UpdateCheckedAt = now.Unix()
	m.state.UpdateError = ""
	m.mu.Unlock()
	m.emit()
	return nil
}

func (m *Model) recordUpdateError(err error) {
	now := time.Now().UTC()
	m.mu.Lock()
	m.lastUpdateCheck = now
	m.state.UpdateCheckedAt = now.Unix()
	m.state.UpdateError = err.Error()
	m.mu.Unlock()
	m.emit()
}

// SetCheckUpdates toggles automatic daily release checks and persists the choice.
func (m *Model) SetCheckUpdates(ctx context.Context, enabled bool) {
	m.mu.Lock()
	m.state.CheckUpdates = enabled
	m.mu.Unlock()
	m.persist()
	m.emit()
	if enabled {
		go m.maybeAutoCheckUpdates(ctx)
	}
}

// DismissUpdate hides the update banner for a specific version until a newer release ships.
func (m *Model) DismissUpdate(version string) {
	m.mu.Lock()
	m.state.DismissedUpdateVersion = strings.TrimPrefix(strings.TrimSpace(version), "v")
	m.mu.Unlock()
	m.persist()
	m.emit()
}

// CompareSemVer compares two semantic version strings (e.g., "0.1.0-beta.11" vs "0.1.0").
// Returns -1 if a < b, 0 if a == b, +1 if a > b.
func CompareSemVer(a, b string) int {
	pa, okA := parseSemVer(a)
	pb, okB := parseSemVer(b)
	if !okA && !okB {
		return 0
	}
	if !okA {
		return -1
	}
	if !okB {
		return 1
	}
	for i := 0; i < 3; i++ {
		if pa.core[i] < pb.core[i] {
			return -1
		}
		if pa.core[i] > pb.core[i] {
			return 1
		}
	}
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
		ai, bi := pa.pre[i], pb.pre[i]
		if ai == bi {
			continue
		}
		an, errA := strconv.Atoi(ai)
		bn, errB := strconv.Atoi(bi)
		switch {
		case errA == nil && errB == nil:
			if an < bn {
				return -1
			}
			return 1
		case errA == nil && errB != nil:
			return -1
		case errA != nil && errB == nil:
			return 1
		default:
			if ai < bi {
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

// IsNewerVersion returns true when candidate is strictly newer than current.
// Unversioned dev builds ("", "dev", "0.0.0-dev") never show false update prompts.
func IsNewerVersion(candidate, current string) bool {
	cur := strings.TrimPrefix(strings.TrimSpace(current), "v")
	cand := strings.TrimPrefix(strings.TrimSpace(candidate), "v")
	if cur == "" || cur == "dev" || cur == "0.0.0-dev" || cand == "" {
		return false
	}
	if _, ok := parseSemVer(cur); !ok {
		return false
	}
	if _, ok := parseSemVer(cand); !ok {
		return false
	}
	return CompareSemVer(cand, cur) > 0
}

type semVer struct {
	core [3]int
	pre  []string
}

func parseSemVer(raw string) (semVer, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if s == "" {
		return semVer{}, false
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var prePart string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		prePart = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return semVer{}, false
	}
	var sv semVer
	for i := 0; i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return semVer{}, false
		}
		sv.core[i] = n
	}
	if prePart != "" {
		sv.pre = strings.Split(prePart, ".")
	}
	return sv, true
}
