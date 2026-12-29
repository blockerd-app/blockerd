package backend

import (
	"encoding/json"
	"testing"
)

type memStore struct {
	p  Persisted
	ok bool
}

func (s *memStore) Load() (Persisted, bool) { return s.p, s.ok }
func (s *memStore) Save(p Persisted)        { s.p = p; s.ok = true }

// TestSnapshotNeverNilSlices guards against a regression where a fresh
// Model (no persisted state, no discovery results yet) returns nil slices
// for Known/Rules/DiscoveredServers. encoding/json marshals a nil slice as
// JSON null, and the frontend calls .map()/.length on these fields
// unconditionally, so null throws and blanks the whole tab (this is exactly
// what made the Network & Servers tab render empty on first launch).
func TestSnapshotNeverNilSlices(t *testing.T) {
	m := NewModel(&memStore{}, nil)
	s := m.Snapshot()

	if s.Known == nil {
		t.Error("Snapshot().Known is nil, want non-nil empty slice")
	}
	if s.Rules == nil {
		t.Error("Snapshot().Rules is nil, want non-nil empty slice")
	}
	if s.DiscoveredServers == nil {
		t.Error("Snapshot().DiscoveredServers is nil, want non-nil empty slice")
	}
	if s.RecentBlocked == nil {
		t.Error("Snapshot().RecentBlocked is nil, want non-nil empty slice")
	}

	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, field := range []string{"known", "rules", "discoveredServers", "recentBlocked"} {
		if out[field] == nil {
			t.Errorf("JSON field %q is null, want []", field)
		}
	}
}

func TestDerivedProtectionAndRemoteDNSState(t *testing.T) {
	origVer := AppVersion
	defer func() { AppVersion = origVer }()
	AppVersion = "0.1.0-beta.10"

	// 1. Windows local server: blocking enabled, DNS off -> NOT healthy
	s := State{
		OS:                 "windows",
		LocalDaemonVersion: "0.1.0-beta.9",
		Known:              []KnownServer{{ID: "local", Name: "This PC", API: "http://127.0.0.1:8553"}},
		SelectedID:         "local",
		Link:               LinkReady,
		Blocking:           &BlockingState{Enabled: true},
		LocalNet:           &NetStatus{PF: false, PFActive: false, PFPort: 53, SysDNS: false},
	}
	computeDerived(&s)
	if s.DNSOn || s.Healthy {
		t.Fatalf("windows DNS off: got dnsOn=%v healthy=%v, want false/false", s.DNSOn, s.Healthy)
	}
	if !s.DaemonVersionMismatch {
		t.Fatalf("expected DaemonVersionMismatch=true for 0.1.0-beta.9 vs 0.1.0-beta.10")
	}

	// 2. Windows local server: SysDNS=true (even with PFActive=false) -> healthy
	s.LocalNet.SysDNS = true
	s.LocalDaemonVersion = "0.1.0-beta.10"
	computeDerived(&s)
	if !s.DNSOn || !s.Healthy {
		t.Fatalf("windows DNS on: got dnsOn=%v healthy=%v, want true/true", s.DNSOn, s.Healthy)
	}
	if s.DaemonVersionMismatch {
		t.Fatalf("expected DaemonVersionMismatch=false when versions match")
	}

	// 3. Linux local server on port 5300: SysDNS=true but PFActive=false -> NOT healthy
	sLinux := State{
		OS:         "linux",
		Known:      []KnownServer{{ID: "local", Name: "Desktop", API: "http://127.0.0.1:8553"}},
		SelectedID: "local",
		Link:       LinkReady,
		Blocking:   &BlockingState{Enabled: true},
		LocalNet:   &NetStatus{PF: true, PFActive: false, PFPort: 5300, SysDNS: true},
	}
	computeDerived(&sLinux)
	if sLinux.DNSOn || sLinux.Healthy {
		t.Fatalf("linux without nftables redirect: got dnsOn=%v healthy=%v, want false/false", sLinux.DNSOn, sLinux.Healthy)
	}
	sLinux.LocalNet.PFActive = true
	computeDerived(&sLinux)
	if !sLinux.DNSOn || !sLinux.Healthy {
		t.Fatalf("linux with nftables redirect: got dnsOn=%v healthy=%v, want true/true", sLinux.DNSOn, sLinux.Healthy)
	}

	// 4. Remote server forwarded through local daemon on Windows
	sRemote := State{
		OS:         "windows",
		Known:      []KnownServer{{ID: "pi", Name: "raspi-400", API: "http://10.0.2.140:8553"}},
		SelectedID: "pi",
		Link:       LinkReady,
		Info:       &DiscoveryInfo{Name: "raspi-400", DNSPort: 53},
		Blocking:   &BlockingState{Enabled: true},
		LocalNet:   &NetStatus{SysDNS: true, RemoteDNS: "10.0.2.140:53"},
	}
	computeDerived(&sRemote)
	if !sRemote.UsingLocalDaemonForward || sRemote.CurrentRemoteDNSAddr != "10.0.2.140:53" || !sRemote.DNSOn || !sRemote.Healthy {
		t.Fatalf("remote forward state unexpected: %+v", sRemote)
	}
}
