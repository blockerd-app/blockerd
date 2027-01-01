package main

import (
	"fmt"
	"log"
	"os"
	"runtime/debug"
	"strings"
)

// memoryTuning captures all tunable memory parameters resolved from -memory-profile
// and optional per-knob overrides (-memory-limit-mb, -dns-cache-size, -sqlite-cache-mb,
// -sqlite-mmap-mb).
type memoryTuning struct {
	Profile string

	// SQLite blocker.db tuning
	SQLiteWriterCacheMB int
	SQLiteReaderCacheMB int
	SQLiteMmapMB        int
	SQLiteDisableMmap   bool
	SQLiteMaxReaders    int // 0 = auto (max(NumCPU, 4))

	// SQLite gravity.db tuning
	GravityCacheMB      int
	GravityMaxOpenConns int
	GravityMaxIdleConns int

	// In-memory DNS & matcher caches
	DNSCacheSize      int
	DecisionCacheSize int
	QueryLogBufSize   int

	// Go runtime tuning
	GoMemoryLimitMB int // 0 = untouched
	GoGCPercent     int // 0 = untouched (Go default 100)
	ExplicitGoLimit bool
}

type memoryOverrides struct {
	MemoryLimitMB int // >0 overrides profile Go soft memory limit
	DNSCacheSize  int // >0 overrides DNS response cache entry cap
	SQLiteCacheMB int // >0 overrides SQLite page cache (writer & reader & gravity)
	SQLiteMmapMB  int // >=0 overrides SQLite mmap_size in MiB (0 disables mmap); <0 uses profile default
}

func resolveMemoryProfile(profile string, ov memoryOverrides) (memoryTuning, error) {
	p := strings.ToLower(strings.TrimSpace(profile))
	if p == "" {
		p = "default"
	}

	var t memoryTuning
	switch p {
	case "default":
		t = memoryTuning{
			Profile:             "default",
			SQLiteWriterCacheMB: 32,
			SQLiteReaderCacheMB: 32,
			SQLiteMmapMB:        128,
			SQLiteDisableMmap:   false,
			SQLiteMaxReaders:    0,
			GravityCacheMB:      16,
			GravityMaxOpenConns: 4,
			GravityMaxIdleConns: 2,
			DNSCacheSize:        50_000,
			DecisionCacheSize:   200_000,
			QueryLogBufSize:     32_768,
		}
	case "low":
		// Tuned for low-RAM hardware (Raspberry Pi Zero 2 W, 512 MB–1 GB SBCs, small VPS).
		// DNS hot path still runs off the in-memory Bloom filter + LRU cache.
		t = memoryTuning{
			Profile:             "low",
			SQLiteWriterCacheMB: 4,
			SQLiteReaderCacheMB: 2,
			SQLiteMmapMB:        0,
			SQLiteDisableMmap:   true,
			SQLiteMaxReaders:    2,
			GravityCacheMB:      2,
			GravityMaxOpenConns: 2,
			GravityMaxIdleConns: 1,
			DNSCacheSize:        10_000,
			DecisionCacheSize:   25_000,
			QueryLogBufSize:     4_096,
			GoMemoryLimitMB:     64,
			GoGCPercent:         50,
		}
	case "high":
		t = memoryTuning{
			Profile:             "high",
			SQLiteWriterCacheMB: 64,
			SQLiteReaderCacheMB: 32,
			SQLiteMmapMB:        256,
			SQLiteDisableMmap:   false,
			SQLiteMaxReaders:    0,
			GravityCacheMB:      32,
			GravityMaxOpenConns: 8,
			GravityMaxIdleConns: 4,
			DNSCacheSize:        200_000,
			DecisionCacheSize:   500_000,
			QueryLogBufSize:     65_536,
		}
	default:
		return memoryTuning{}, fmt.Errorf("-memory-profile must be default, low, or high (got %q)", profile)
	}

	if ov.SQLiteCacheMB > 0 {
		t.SQLiteWriterCacheMB = ov.SQLiteCacheMB
		t.SQLiteReaderCacheMB = ov.SQLiteCacheMB
		t.GravityCacheMB = ov.SQLiteCacheMB
	}
	if ov.SQLiteMmapMB == 0 {
		t.SQLiteDisableMmap = true
		t.SQLiteMmapMB = 0
	} else if ov.SQLiteMmapMB > 0 {
		t.SQLiteDisableMmap = false
		t.SQLiteMmapMB = ov.SQLiteMmapMB
	}
	if ov.DNSCacheSize > 0 {
		t.DNSCacheSize = ov.DNSCacheSize
	}
	if ov.MemoryLimitMB > 0 {
		t.GoMemoryLimitMB = ov.MemoryLimitMB
		t.ExplicitGoLimit = true
	}

	return t, nil
}

// applyRuntimeMemoryTuning applies Go runtime GC / soft memory limit settings.
// Respects an explicit GOMEMLIMIT or GOGC env var unless -memory-limit-mb was set.
func applyRuntimeMemoryTuning(t memoryTuning) {
	if t.GoGCPercent > 0 && strings.TrimSpace(os.Getenv("GOGC")) == "" {
		debug.SetGCPercent(t.GoGCPercent)
	}
	if t.GoMemoryLimitMB > 0 && (t.ExplicitGoLimit || strings.TrimSpace(os.Getenv("GOMEMLIMIT")) == "") {
		debug.SetMemoryLimit(int64(t.GoMemoryLimitMB) << 20)
	}
}

func logMemoryTuning(t memoryTuning, customOverride bool) {
	if t.Profile == "default" && !customOverride {
		return
	}
	mmapStr := fmt.Sprintf("%dMiB", t.SQLiteMmapMB)
	if t.SQLiteDisableMmap {
		mmapStr = "off"
	}
	goLim := "default"
	if t.GoMemoryLimitMB > 0 {
		goLim = fmt.Sprintf("%dMiB", t.GoMemoryLimitMB)
	}
	log.Printf("memory: profile=%s go_limit=%s sqlite_cache=%d/%dMiB sqlite_mmap=%s gravity_cache=%dMiB dns_cache=%d decision_cache=%d",
		t.Profile, goLim, t.SQLiteWriterCacheMB, t.SQLiteReaderCacheMB, mmapStr, t.GravityCacheMB, t.DNSCacheSize, t.DecisionCacheSize)
}
