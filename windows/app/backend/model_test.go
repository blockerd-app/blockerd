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

	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, field := range []string{"known", "rules", "discoveredServers"} {
		if out[field] == nil {
			t.Errorf("JSON field %q is null, want []", field)
		}
	}
}
