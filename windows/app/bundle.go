package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// bundledBlockerdPath returns the path to the blockerd binary expected to sit
// alongside this app's own executable (Contents/MacOS/blockerd next to
// Contents/MacOS/blocker-client on macOS, or the plain sibling file on other
// OSes) — the same packaging convention macos/Blocker uses today (see
// Makefile's stagemac target).
func bundledBlockerdPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve own executable path: %w", err)
	}
	dir := filepath.Dir(exe)
	name := "blockerd"
	if filepath.Ext(exe) == ".exe" {
		name = "blockerd.exe"
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("blockerd not found next to the app at %s: %w", path, err)
	}
	return path, nil
}
