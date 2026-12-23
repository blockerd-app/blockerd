package dns

import (
	"sync"
	"sync/atomic"
	"time"
)

const (
	rrlShards         = 64
	rrlMaxPerShard    = 4096
	rrlStaleThreshold = 60 * time.Second
)

type rrlBucket struct {
	tokens float64
	last   time.Time
}

type rrlShard struct {
	mu      sync.Mutex
	buckets map[string]*rrlBucket
}

// RateLimiter implements a 64-shard per-client token bucket for DNS Response Rate
// Limiting (RRL). Keys are client IPs (or tenant-scoped client keys). Memory is
// strictly bounded by evicting stale entries when a shard grows past rrlMaxPerShard.
type RateLimiter struct {
	shards  [rrlShards]rrlShard
	rate    float64 // tokens per second
	burst   float64 // max tokens
	dropped atomic.Uint64
	now     func() time.Time // overridable in tests
}

// NewRateLimiter creates a per-key rate limiter. Returns nil if qps <= 0 (disabled).
func NewRateLimiter(qps, burst int) *RateLimiter {
	if qps <= 0 {
		return nil
	}
	if burst <= 0 {
		burst = qps * 2
		if burst < 10 {
			burst = 10
		}
	}
	rl := &RateLimiter{
		rate:  float64(qps),
		burst: float64(burst),
		now:   time.Now,
	}
	for i := range rl.shards {
		rl.shards[i].buckets = make(map[string]*rrlBucket)
	}
	return rl
}

// Allow consumes 1 token for key and returns true if permitted, or false if throttled.
func (rl *RateLimiter) Allow(key string) bool {
	if rl == nil || key == "" {
		return true
	}
	now := rl.now()
	s := &rl.shards[cacheShardIdx(key)&(rrlShards-1)]
	s.mu.Lock()
	b, ok := s.buckets[key]
	if !ok {
		if len(s.buckets) >= rrlMaxPerShard {
			// Sweep stale clients first; if still full, evict one arbitrary entry.
			for k, v := range s.buckets {
				if now.Sub(v.last) > rrlStaleThreshold {
					delete(s.buckets, k)
				}
			}
			if len(s.buckets) >= rrlMaxPerShard {
				for k := range s.buckets {
					delete(s.buckets, k)
					break
				}
			}
		}
		b = &rrlBucket{tokens: rl.burst - 1, last: now}
		s.buckets[key] = b
		s.mu.Unlock()
		return true
	}

	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens += dt * rl.rate
		if b.tokens > rl.burst {
			b.tokens = rl.burst
		}
		b.last = now
	}
	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		s.mu.Unlock()
		return true
	}
	s.mu.Unlock()
	rl.dropped.Add(1)
	return false
}

// Dropped returns the total number of queries rejected by this rate limiter.
func (rl *RateLimiter) Dropped() uint64 {
	if rl == nil {
		return 0
	}
	return rl.dropped.Load()
}
