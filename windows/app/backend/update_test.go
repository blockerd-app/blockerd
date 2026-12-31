package backend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type updateMemStore struct {
	p  Persisted
	ok bool
}

func (s *updateMemStore) Load() (Persisted, bool) { return s.p, s.ok }
func (s *updateMemStore) Save(p Persisted)        { s.p = p; s.ok = true }

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		cand, cur string
		want      bool
	}{
		{"0.1.0-beta.12", "0.1.0-beta.11", true},
		{"0.1.0-beta.11", "0.1.0-beta.9", true},
		{"0.1.0", "0.1.0-beta.11", true},
		{"0.1.0-beta.11", "0.1.0-beta.11", false},
		{"0.1.0-beta.10", "0.1.0-beta.11", false},
		{"0.1.0-beta.12", "0.0.0-dev", false},
		{"0.1.0-beta.12", "dev", false},
		{"0.2.0", "0.1.9", true},
	}
	for _, tc := range cases {
		if got := IsNewerVersion(tc.cand, tc.cur); got != tc.want {
			t.Errorf("IsNewerVersion(%q, %q) = %v, want %v", tc.cand, tc.cur, got, tc.want)
		}
	}
}

func TestModelUpdateCheckAndDismiss(t *testing.T) {
	prevVer := AppVersion
	AppVersion = "0.1.0-beta.11"
	t.Cleanup(func() { AppVersion = prevVer })

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"0.1.0-beta.12"}`))
	}))
	defer ts.Close()

	st := &updateMemStore{}
	m := NewModel(st, nil)
	m.updateURL = ts.URL
	m.updateHTTP = ts.Client()

	snap := m.Snapshot()
	if !snap.CheckUpdates {
		t.Fatalf("expected CheckUpdates default true")
	}

	if err := m.CheckForUpdates(context.Background()); err != nil {
		t.Fatalf("CheckForUpdates failed: %v", err)
	}
	snap = m.Snapshot()
	if !snap.UpdateAvailable || snap.LatestVersion != "0.1.0-beta.12" {
		t.Fatalf("expected update available to 0.1.0-beta.12, got %+v", snap)
	}

	m.DismissUpdate("0.1.0-beta.12")
	snap = m.Snapshot()
	if snap.DismissedUpdateVersion != "0.1.0-beta.12" {
		t.Fatalf("expected dismissed version persisted, got %q", snap.DismissedUpdateVersion)
	}

	m.SetCheckUpdates(context.Background(), false)
	if st.p.CheckUpdates == nil || *st.p.CheckUpdates {
		t.Fatalf("expected persisted CheckUpdates=false")
	}
	if m.Snapshot().CheckUpdates {
		t.Fatalf("expected snapshot CheckUpdates=false")
	}
}
