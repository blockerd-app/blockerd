package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"app/backend"
)

// fileStore persists backend.Model's small local state (known servers,
// selection, settings) as one JSON file under the OS config dir, in place of
// macOS's UserDefaults.
type fileStore struct {
	path string
}

func newFileStore() *fileStore {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, "BlockerD")
	_ = os.MkdirAll(dir, 0o700)
	return &fileStore{path: filepath.Join(dir, "client-state.json")}
}

type persistedDoc struct {
	ClientID               string                `json:"clientID"`
	Known                  []backend.KnownServer `json:"known"`
	SelectedID             string                `json:"selectedID"`
	DNSMethod              string                `json:"dnsMethod"`
	ProbePorts             string                `json:"probePorts"`
	CheckUpdates           *bool                 `json:"checkUpdates,omitempty"`
	DismissedUpdateVersion string                `json:"dismissedUpdateVersion,omitempty"`
}

func (s *fileStore) Load() (backend.Persisted, bool) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return backend.Persisted{}, false
	}
	var doc persistedDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return backend.Persisted{}, false
	}
	return backend.Persisted{
		ClientID: doc.ClientID, Known: doc.Known, SelectedID: doc.SelectedID,
		DNSMethod: doc.DNSMethod, ProbePorts: doc.ProbePorts,
		CheckUpdates: doc.CheckUpdates, DismissedUpdateVersion: doc.DismissedUpdateVersion,
	}, true
}

func (s *fileStore) Save(p backend.Persisted) {
	doc := persistedDoc{
		ClientID: p.ClientID, Known: p.Known, SelectedID: p.SelectedID,
		DNSMethod: p.DNSMethod, ProbePorts: p.ProbePorts,
		CheckUpdates: p.CheckUpdates, DismissedUpdateVersion: p.DismissedUpdateVersion,
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, data, 0o600)
}
