package store

import (
	"context"
	"strconv"
	"strings"
	"time"
)

const policyRevKey = "policy_rev"

// PolicyRev returns the monotonic policy revision counter stored in settings.
// Used when multiple BlockerD nodes share a PostgreSQL database so edits made
// on one node are automatically detected and reloaded by sibling nodes.
func (s *Store) PolicyRev() int64 {
	raw, err := s.Setting(policyRevKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	return n
}

// BumpPolicyRev atomically increments the shared policy revision counter.
func (s *Store) BumpPolicyRev() (int64, error) {
	var next int64
	if s.Dialect() == DialectPostgres {
		err := s.db.QueryRow(
			`INSERT INTO settings(k,v) VALUES(?, '1')
			 ON CONFLICT(k) DO UPDATE SET v = (COALESCE(NULLIF(settings.v, ''), '0')::bigint + 1)::text
			 RETURNING v::bigint`,
			policyRevKey,
		).Scan(&next)
		return next, err
	}
	err := s.db.QueryRow(
		`INSERT INTO settings(k,v) VALUES(?, '1')
		 ON CONFLICT(k) DO UPDATE SET v = CAST(CAST(settings.v AS INTEGER) + 1 AS TEXT)
		 RETURNING CAST(v AS INTEGER)`,
		policyRevKey,
	).Scan(&next)
	return next, err
}

// WatchPolicyRev polls policy_rev every interval and invokes onChange whenever
// the revision increases relative to the last seen value (e.g. from another
// BlockerD node sharing the same PostgreSQL database). Blocks until ctx cancels.
func (s *Store) WatchPolicyRev(ctx context.Context, interval time.Duration, lastLocal func() int64, onChange func(rev int64)) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	seen := s.PolicyRev()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cur := s.PolicyRev()
			if lastLocal != nil {
				if local := lastLocal(); local > seen {
					seen = local
				}
			}
			if cur > seen {
				seen = cur
				if onChange != nil {
					onChange(cur)
				}
			}
		}
	}
}
