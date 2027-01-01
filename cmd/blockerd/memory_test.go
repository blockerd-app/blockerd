package main

import (
	"testing"

	"github.com/blockerd-app/blockerd/internal/store"
)

func TestResolveMemoryProfile(t *testing.T) {
	def, err := resolveMemoryProfile("default", memoryOverrides{SQLiteMmapMB: -1})
	if err != nil {
		t.Fatalf("default profile failed: %v", err)
	}
	if def.SQLiteWriterCacheMB != 32 || def.SQLiteMmapMB != 128 || def.SQLiteDisableMmap || def.DNSCacheSize != 50_000 {
		t.Fatalf("unexpected default profile: %+v", def)
	}

	low, err := resolveMemoryProfile("low", memoryOverrides{SQLiteMmapMB: -1})
	if err != nil {
		t.Fatalf("low profile failed: %v", err)
	}
	if low.SQLiteWriterCacheMB != 4 || low.SQLiteReaderCacheMB != 2 || !low.SQLiteDisableMmap ||
		low.SQLiteMaxReaders != 2 || low.GravityCacheMB != 2 || low.GravityMaxOpenConns != 2 ||
		low.DNSCacheSize != 10_000 || low.DecisionCacheSize != 25_000 || low.GoMemoryLimitMB != 64 {
		t.Fatalf("unexpected low profile: %+v", low)
	}

	high, err := resolveMemoryProfile("HIGH", memoryOverrides{SQLiteMmapMB: -1})
	if err != nil {
		t.Fatalf("high profile failed: %v", err)
	}
	if high.SQLiteWriterCacheMB != 64 || high.SQLiteMmapMB != 256 || high.DNSCacheSize != 200_000 {
		t.Fatalf("unexpected high profile: %+v", high)
	}

	// Explicit overrides beat preset values
	custom, err := resolveMemoryProfile("default", memoryOverrides{
		MemoryLimitMB: 96,
		DNSCacheSize:  8000,
		SQLiteCacheMB: 4,
		SQLiteMmapMB:  0,
	})
	if err != nil {
		t.Fatalf("custom overrides failed: %v", err)
	}
	if !custom.SQLiteDisableMmap || custom.SQLiteWriterCacheMB != 4 || custom.SQLiteReaderCacheMB != 4 ||
		custom.GravityCacheMB != 4 || custom.DNSCacheSize != 8000 || custom.GoMemoryLimitMB != 96 || !custom.ExplicitGoLimit {
		t.Fatalf("unexpected custom overrides: %+v", custom)
	}

	// Invalid profile returns error
	if _, err := resolveMemoryProfile("turbo", memoryOverrides{SQLiteMmapMB: -1}); err == nil {
		t.Fatalf("expected error for invalid memory profile")
	}
}

func TestOpenSQLiteAndGravityWithLowMemoryConfig(t *testing.T) {
	dir := t.TempDir()
	low, err := resolveMemoryProfile("low", memoryOverrides{SQLiteMmapMB: -1})
	if err != nil {
		t.Fatal(err)
	}

	st, err := store.OpenWithConfig(store.Config{
		DataDir:             dir,
		SQLiteWriterCacheMB: low.SQLiteWriterCacheMB,
		SQLiteReaderCacheMB: low.SQLiteReaderCacheMB,
		SQLiteMmapMB:        low.SQLiteMmapMB,
		SQLiteDisableMmap:   low.SQLiteDisableMmap,
		SQLiteMaxReaders:    low.SQLiteMaxReaders,
	})
	if err != nil {
		t.Fatalf("OpenWithConfig(low): %v", err)
	}
	defer st.Close()

	g, err := store.OpenGravityWithConfig(dir, store.GravityConfig{
		CacheMB:      low.GravityCacheMB,
		MaxOpenConns: low.GravityMaxOpenConns,
		MaxIdleConns: low.GravityMaxIdleConns,
	})
	if err != nil {
		t.Fatalf("OpenGravityWithConfig(low): %v", err)
	}
	defer g.Close()
}
