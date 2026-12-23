package api

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
)

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	if s.Token != "" && !s.MetricsPublic {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		okAdmin := subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1
		okSync := s.SyncToken != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.SyncToken)) == 1
		if !okAdmin && !okSync {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}

	var b strings.Builder
	b.Grow(4096)

	fmt.Fprintf(&b, "# HELP blocker_info Blocker daemon build information.\n")
	fmt.Fprintf(&b, "# TYPE blocker_info gauge\n")
	fmt.Fprintf(&b, "blocker_info{version=%q} 1\n", Version)

	if s.DNS != nil {
		m := s.DNS.SnapshotMetrics()

		fmt.Fprintf(&b, "# HELP blocker_dns_queries_total Total DNS queries handled by outcome.\n")
		fmt.Fprintf(&b, "# TYPE blocker_dns_queries_total counter\n")
		fmt.Fprintf(&b, "blocker_dns_queries_total{result=\"allowed\"} %d\n", m.Allowed)
		fmt.Fprintf(&b, "blocker_dns_queries_total{result=\"blocked\"} %d\n", m.Blocked)
		fmt.Fprintf(&b, "blocker_dns_queries_total{result=\"cached\"} %d\n", m.Cached)
		fmt.Fprintf(&b, "blocker_dns_queries_total{result=\"coalesced\"} %d\n", m.Coalesced)
		fmt.Fprintf(&b, "blocker_dns_queries_total{result=\"servfail\"} %d\n", m.ServFail)
		fmt.Fprintf(&b, "blocker_dns_queries_total{result=\"rate_limited\"} %d\n", m.RateLimited)
		fmt.Fprintf(&b, "blocker_dns_queries_total{result=\"upstream\"} %d\n", m.UpstreamForwarded)

		fmt.Fprintf(&b, "# HELP blocker_dns_query_duration_seconds DNS query handling latency in seconds.\n")
		fmt.Fprintf(&b, "# TYPE blocker_dns_query_duration_seconds histogram\n")
		for i, bound := range m.BucketBounds {
			fmt.Fprintf(&b, "blocker_dns_query_duration_seconds_bucket{le=\"%s\"} %d\n",
				strconv.FormatFloat(bound, 'f', -1, 64), m.BucketCounts[i])
		}
		fmt.Fprintf(&b, "blocker_dns_query_duration_seconds_bucket{le=\"+Inf\"} %d\n", m.DurationCount)
		fmt.Fprintf(&b, "blocker_dns_query_duration_seconds_sum %.9f\n", m.DurationSumSec)
		fmt.Fprintf(&b, "blocker_dns_query_duration_seconds_count %d\n", m.DurationCount)

		fmt.Fprintf(&b, "# HELP blocker_dns_cache_entries Current number of entries in the sharded DNS cache.\n")
		fmt.Fprintf(&b, "# TYPE blocker_dns_cache_entries gauge\n")
		fmt.Fprintf(&b, "blocker_dns_cache_entries %d\n", m.CacheEntries)

		var hitRatio float64
		if m.Allowed > 0 {
			hitRatio = float64(m.Cached) / float64(m.Allowed)
		}
		fmt.Fprintf(&b, "# HELP blocker_dns_cache_hit_ratio Ratio of allowed queries served from DNS cache.\n")
		fmt.Fprintf(&b, "# TYPE blocker_dns_cache_hit_ratio gauge\n")
		fmt.Fprintf(&b, "blocker_dns_cache_hit_ratio %.6f\n", hitRatio)

		fmt.Fprintf(&b, "# HELP blocker_dns_worker_pool_dropped_total Async post-query worker pool jobs dropped due to saturation.\n")
		fmt.Fprintf(&b, "# TYPE blocker_dns_worker_pool_dropped_total counter\n")
		fmt.Fprintf(&b, "blocker_dns_worker_pool_dropped_total %d\n", m.PoolDropped)

		fmt.Fprintf(&b, "# HELP blocker_dns_rate_limited_total DNS queries rejected by per-client rate limiter.\n")
		fmt.Fprintf(&b, "# TYPE blocker_dns_rate_limited_total counter\n")
		fmt.Fprintf(&b, "blocker_dns_rate_limited_total %d\n", m.RateLimitDropped)

		fmt.Fprintf(&b, "# HELP blocker_dns_upstream_rejected_total Upstream lookups rejected due to max inflight cap.\n")
		fmt.Fprintf(&b, "# TYPE blocker_dns_upstream_rejected_total counter\n")
		fmt.Fprintf(&b, "blocker_dns_upstream_rejected_total %d\n", m.UpstreamRejected)

		if len(m.UpstreamRTT) > 0 {
			fmt.Fprintf(&b, "# HELP blocker_dns_upstream_rtt_seconds Smoothed EWMA upstream resolver RTT in seconds.\n")
			fmt.Fprintf(&b, "# TYPE blocker_dns_upstream_rtt_seconds gauge\n")
			for _, u := range m.UpstreamRTT {
				fmt.Fprintf(&b, "blocker_dns_upstream_rtt_seconds{upstream=%q} %.6f\n", u.Upstream, u.Seconds)
			}
		}
	}

	if s.LogDropped != nil {
		fmt.Fprintf(&b, "# HELP blocker_query_log_dropped_total Query log events shed due to SQLite logger channel saturation.\n")
		fmt.Fprintf(&b, "# TYPE blocker_query_log_dropped_total counter\n")
		fmt.Fprintf(&b, "blocker_query_log_dropped_total %d\n", s.LogDropped())
	}

	if s.Matcher != nil {
		fmt.Fprintf(&b, "# HELP blocker_matcher_domains Total blocked domains loaded in gravity and exact deny rules.\n")
		fmt.Fprintf(&b, "# TYPE blocker_matcher_domains gauge\n")
		fmt.Fprintf(&b, "blocker_matcher_domains %d\n", s.Matcher.Size())
	}

	if s.Mgr != nil && s.Mgr.Gravity != nil {
		skips, checks := s.Mgr.Gravity.BloomStats()
		fmt.Fprintf(&b, "# HELP blocker_gravity_bloom_checks_total Total gravity lookups screened by the in-memory Bloom filter.\n")
		fmt.Fprintf(&b, "# TYPE blocker_gravity_bloom_checks_total counter\n")
		fmt.Fprintf(&b, "blocker_gravity_bloom_checks_total %d\n", checks)
		fmt.Fprintf(&b, "# HELP blocker_gravity_bloom_skips_total Gravity lookups answered negative by Bloom filter without hitting SQLite.\n")
		fmt.Fprintf(&b, "# TYPE blocker_gravity_bloom_skips_total counter\n")
		fmt.Fprintf(&b, "blocker_gravity_bloom_skips_total %d\n", skips)
	}

	if s.Syncer != nil {
		st := s.Syncer.Status()
		up := 1
		if st.LastError != "" {
			up = 0
		}
		fmt.Fprintf(&b, "# HELP blocker_replica_sync_total Total successful policy syncs applied from Primary.\n")
		fmt.Fprintf(&b, "# TYPE blocker_replica_sync_total counter\n")
		fmt.Fprintf(&b, "blocker_replica_sync_total %d\n", st.SyncCount)
		fmt.Fprintf(&b, "# HELP blocker_replica_sync_up Whether the last Primary sync succeeded (1=ok, 0=error).\n")
		fmt.Fprintf(&b, "# TYPE blocker_replica_sync_up gauge\n")
		fmt.Fprintf(&b, "blocker_replica_sync_up %d\n", up)
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Fprintf(&b, "# HELP blocker_go_goroutines Number of active goroutines.\n")
	fmt.Fprintf(&b, "# TYPE blocker_go_goroutines gauge\n")
	fmt.Fprintf(&b, "blocker_go_goroutines %d\n", runtime.NumGoroutine())
	fmt.Fprintf(&b, "# HELP blocker_go_mem_alloc_bytes Current heap bytes allocated and still in use.\n")
	fmt.Fprintf(&b, "# TYPE blocker_go_mem_alloc_bytes gauge\n")
	fmt.Fprintf(&b, "blocker_go_mem_alloc_bytes %d\n", ms.Alloc)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(b.String()))
}
