package dns

import (
	"sort"
	"sync/atomic"
	"time"
)

// Histogram bucket upper bounds in seconds for DNS query duration.
var durationBucketBounds = []float64{
	0.0001, // 0.1ms
	0.0005, // 0.5ms
	0.001,  // 1ms
	0.005,  // 5ms
	0.025,  // 25ms
	0.1,    // 100ms
	0.5,    // 500ms
	1.0,    // 1s
}

// Metrics tracks lock-free atomic DNS throughput, outcomes, coalescing, and
// query-duration histogram buckets on the hot path (zero allocations per query).
type Metrics struct {
	Allowed           atomic.Uint64
	Blocked           atomic.Uint64
	Cached            atomic.Uint64
	Coalesced         atomic.Uint64
	ServFail          atomic.Uint64
	RateLimited       atomic.Uint64
	UpstreamForwarded atomic.Uint64

	// Histogram: buckets[i] counts observations <= durationBucketBounds[i];
	// buckets[len(durationBucketBounds)] is +Inf (total count).
	buckets [9]atomic.Uint64
	sumNs   atomic.Uint64
}

// ObserveDuration records one DNS query latency into the histogram without allocations.
func (m *Metrics) ObserveDuration(d time.Duration) {
	if m == nil {
		return
	}
	if d < 0 {
		d = 0
	}
	m.sumNs.Add(uint64(d.Nanoseconds()))
	sec := d.Seconds()
	for i, bound := range durationBucketBounds {
		if sec <= bound {
			m.buckets[i].Add(1)
		}
	}
	m.buckets[len(durationBucketBounds)].Add(1)
}

// MetricsSnapshot is an immutable point-in-time view of Handler metrics for /metrics.
type MetricsSnapshot struct {
	Allowed           uint64
	Blocked           uint64
	Cached            uint64
	Coalesced         uint64
	ServFail          uint64
	RateLimited       uint64
	UpstreamForwarded uint64
	BucketBounds      []float64
	BucketCounts      []uint64 // cumulative counts matching BucketBounds + total (+Inf)
	DurationSumSec    float64
	DurationCount     uint64
	CacheEntries      int
	PoolDropped       uint64
	RateLimitDropped  uint64
	UpstreamRejected  uint64
	UpstreamRTT       []UpstreamRTTMetric
}

type UpstreamRTTMetric struct {
	Upstream string
	Seconds  float64
}

// SnapshotMetrics returns an immutable point-in-time snapshot of all DNS handler metrics.
func (h *Handler) SnapshotMetrics() MetricsSnapshot {
	snap := MetricsSnapshot{
		Allowed:           h.metrics.Allowed.Load(),
		Blocked:           h.metrics.Blocked.Load(),
		Cached:            h.metrics.Cached.Load(),
		Coalesced:         h.metrics.Coalesced.Load(),
		ServFail:          h.metrics.ServFail.Load(),
		RateLimited:       h.metrics.RateLimited.Load(),
		UpstreamForwarded: h.metrics.UpstreamForwarded.Load(),
		BucketBounds:      durationBucketBounds,
		BucketCounts:      make([]uint64, len(durationBucketBounds)+1),
		DurationSumSec:    float64(h.metrics.sumNs.Load()) / 1e9,
		DurationCount:     h.metrics.buckets[len(durationBucketBounds)].Load(),
		UpstreamRejected:  h.upRejected.Load(),
	}
	for i := range snap.BucketCounts {
		snap.BucketCounts[i] = h.metrics.buckets[i].Load()
	}
	if h.Cache != nil {
		snap.CacheEntries = h.Cache.Len()
	}
	if h.pool != nil {
		snap.PoolDropped = h.pool.Dropped()
	} else if h.WorkerPool != nil {
		snap.PoolDropped = h.WorkerPool.Dropped()
	}
	if h.RateLimiter != nil {
		snap.RateLimitDropped = h.RateLimiter.Dropped()
	}
	h.rttMap.Range(func(k, v any) bool {
		if up, ok := k.(string); ok {
			if ns := v.(*atomic.Int64).Load(); ns > 0 {
				snap.UpstreamRTT = append(snap.UpstreamRTT, UpstreamRTTMetric{
					Upstream: up,
					Seconds:  float64(ns) / 1e9,
				})
			}
		}
		return true
	})
	sort.Slice(snap.UpstreamRTT, func(i, j int) bool {
		return snap.UpstreamRTT[i].Upstream < snap.UpstreamRTT[j].Upstream
	})
	return snap
}
