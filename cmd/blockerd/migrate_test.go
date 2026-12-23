package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateDataDirFromLegacy(t *testing.T) {
	tmp := t.TempDir()
	legacyDir := filepath.Join(tmp, "Blocker")
	newDir := filepath.Join(tmp, "BlockerD")

	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Simulate partial upgrade where BlockerD already has a fresh config.json
	// (e.g. from pkg payload or first boot) while legacy Blocker still holds blocker.db & license.
	if err := os.WriteFile(filepath.Join(newDir, "config.json"), []byte(`{"data":"/Library/Application Support/BlockerD"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "blocker.db"), []byte("legacy-history-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "license.json"), []byte(`{"tier":"pro"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "config.json"), []byte(`{"data":"/Library/Application Support/Blocker"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	migrateDataDirFromLegacy(legacyDir, newDir)

	gotDB, err := os.ReadFile(filepath.Join(newDir, "blocker.db"))
	if err != nil {
		t.Fatalf("expected blocker.db migrated: %v", err)
	}
	if string(gotDB) != "legacy-history-db" {
		t.Fatalf("unexpected blocker.db contents: %q", string(gotDB))
	}
	if _, err := os.Stat(filepath.Join(newDir, "license.json")); err != nil {
		t.Fatalf("expected license.json migrated: %v", err)
	}
	// Existing newDir/config.json should be preserved (not clobbered by old config.json).
	gotCfg, err := os.ReadFile(filepath.Join(newDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotCfg) != `{"data":"/Library/Application Support/BlockerD"}` {
		t.Fatalf("new config.json should not be overwritten, got %q", string(gotCfg))
	}
	// Legacy directory should be renamed to .migrated so migration won't re-run.
	if _, err := os.Stat(legacyDir + ".migrated"); err != nil {
		t.Fatalf("expected legacy dir renamed to .migrated: %v", err)
	}
}

func TestMigrateDataDirFromLegacySkipsWhenNewDBExists(t *testing.T) {
	tmp := t.TempDir()
	legacyDir := filepath.Join(tmp, "Blocker")
	newDir := filepath.Join(tmp, "BlockerD")
	_ = os.MkdirAll(legacyDir, 0o755)
	_ = os.MkdirAll(newDir, 0o755)
	_ = os.WriteFile(filepath.Join(legacyDir, "blocker.db"), []byte("old"), 0o600)
	_ = os.WriteFile(filepath.Join(newDir, "blocker.db"), []byte("current"), 0o600)

	migrateDataDirFromLegacy(legacyDir, newDir)

	gotDB, err := os.ReadFile(filepath.Join(newDir, "blocker.db"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotDB) != "current" {
		t.Fatalf("expected existing DB preserved, got %q", string(gotDB))
	}
	if _, err := os.Stat(legacyDir); err != nil {
		t.Fatalf("expected legacy dir untouched when new DB exists")
	}
}
