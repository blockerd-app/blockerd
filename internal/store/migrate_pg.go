package store

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

// MigrateStats reports how many rows were copied from SQLite to PostgreSQL.
type MigrateStats struct {
	Settings     int `json:"settings"`
	Lists        int `json:"lists"`
	Clients      int `json:"clients"`
	ClientIPs    int `json:"client_ips"`
	ClientTokens int `json:"client_tokens"`
	Categories   int `json:"categories"`
	Rules        int `json:"rules"`
	ThreatEvents int `json:"threat_events"`
	Queries      int `json:"queries"`
}

// MigrateSQLiteToPostgres copies data from an existing local SQLite directory
// (containing blocker.db) into dst (a PostgreSQL Store). It is idempotent and
// safe to re-run; pass includeQueries=true to also migrate historical query logs.
func MigrateSQLiteToPostgres(sqliteDir string, dst *Store, includeQueries bool) (MigrateStats, error) {
	var stats MigrateStats
	if dst == nil || dst.Dialect() != DialectPostgres {
		return stats, fmt.Errorf("destination store must be PostgreSQL")
	}
	src, err := Open(sqliteDir)
	if err != nil {
		return stats, fmt.Errorf("open source sqlite (%s): %w", filepath.Join(sqliteDir, "blocker.db"), err)
	}
	defer src.Close()

	// 1. Settings (includes upstreams, local_dns, sso_config, license, retain_days, blocking, server_id, etc.)
	if rows, err := src.db.Query(`SELECT k, v FROM settings`); err == nil {
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				rows.Close()
				return stats, err
			}
			if err := dst.SetSetting(k, v); err != nil {
				rows.Close()
				return stats, fmt.Errorf("migrate setting %q: %w", k, err)
			}
			stats.Settings++
		}
		rows.Close()
	} else {
		return stats, err
	}

	// 2. Lists (merge by URL; preserve enabled/category/count/updated/etag/last_modified)
	if lists, err := src.Lists(); err == nil {
		for _, l := range lists {
			if _, err := dst.db.Exec(
				`INSERT INTO lists(url,enabled,count,updated,error,category,etag,last_modified)
				 VALUES(?,?,?,?,?,?,?,?)
				 ON CONFLICT(url) DO UPDATE SET
				   enabled=excluded.enabled,
				   category=CASE WHEN excluded.category != '' THEN excluded.category ELSE lists.category END`,
				l.URL, b2i(l.Enabled), l.Count, l.Updated, l.Error, l.Category, l.ETag, l.LastModified,
			); err != nil {
				return stats, fmt.Errorf("migrate list %q: %w", l.URL, err)
			}
			stats.Lists++
		}
	} else {
		return stats, err
	}

	// 3. Clients, client_ips, client_tokens
	if rows, err := src.db.Query(`SELECT id, name, auto, last_seen, revoked, mac, vendor, hostname, device_type FROM clients`); err == nil {
		for rows.Next() {
			var id, name, mac, vendor, hostname, deviceType string
			var auto, revoked int
			var lastSeen int64
			if err := rows.Scan(&id, &name, &auto, &lastSeen, &revoked, &mac, &vendor, &hostname, &deviceType); err != nil {
				rows.Close()
				return stats, err
			}
			if _, err := dst.db.Exec(
				`INSERT INTO clients(id,name,auto,last_seen,revoked,mac,vendor,hostname,device_type) VALUES(?,?,?,?,?,?,?,?,?)
				 ON CONFLICT(id) DO UPDATE SET
				   name=excluded.name, auto=excluded.auto, last_seen=excluded.last_seen, revoked=excluded.revoked,
				   mac=excluded.mac, vendor=excluded.vendor, hostname=excluded.hostname, device_type=excluded.device_type`,
				id, name, auto, lastSeen, revoked, mac, vendor, hostname, deviceType,
			); err != nil {
				rows.Close()
				return stats, fmt.Errorf("migrate client %q: %w", id, err)
			}
			stats.Clients++
		}
		rows.Close()
	} else {
		return stats, err
	}

	if rows, err := src.db.Query(`SELECT ip, client_id FROM client_ips`); err == nil {
		for rows.Next() {
			var ip, cid string
			if err := rows.Scan(&ip, &cid); err != nil {
				rows.Close()
				return stats, err
			}
			if _, err := dst.db.Exec(
				`INSERT INTO client_ips(ip,client_id) VALUES(?,?) ON CONFLICT(ip) DO UPDATE SET client_id=excluded.client_id`,
				ip, cid,
			); err != nil {
				rows.Close()
				return stats, err
			}
			stats.ClientIPs++
		}
		rows.Close()
	} else {
		return stats, err
	}

	if rows, err := src.db.Query(`SELECT client_id, hash, created FROM client_tokens`); err == nil {
		for rows.Next() {
			var cid, hash string
			var created int64
			if err := rows.Scan(&cid, &hash, &created); err != nil {
				rows.Close()
				return stats, err
			}
			if _, err := dst.db.Exec(
				`INSERT INTO client_tokens(client_id,hash,created) VALUES(?,?,?)
				 ON CONFLICT(client_id) DO UPDATE SET hash=excluded.hash, created=excluded.created`,
				cid, hash, created,
			); err != nil {
				rows.Close()
				return stats, err
			}
			stats.ClientTokens++
		}
		rows.Close()
	} else {
		return stats, err
	}

	// 4. Category scopes & per-client bindings
	if rows, err := src.db.Query(`SELECT category, enabled, global FROM category_scopes`); err == nil {
		for rows.Next() {
			var cat string
			var en, gl int
			if err := rows.Scan(&cat, &en, &gl); err != nil {
				rows.Close()
				return stats, err
			}
			if _, err := dst.db.Exec(
				`INSERT INTO category_scopes(category,enabled,global) VALUES(?,?,?)
				 ON CONFLICT(category) DO UPDATE SET enabled=excluded.enabled, global=excluded.global`,
				cat, en, gl,
			); err != nil {
				rows.Close()
				return stats, err
			}
			stats.Categories++
		}
		rows.Close()
	} else {
		return stats, err
	}
	if rows, err := src.db.Query(`SELECT category, client_id FROM category_clients`); err == nil {
		for rows.Next() {
			var cat, cid string
			if err := rows.Scan(&cat, &cid); err != nil {
				rows.Close()
				return stats, err
			}
			if _, err := dst.db.Exec(
				`INSERT INTO category_clients(category,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`,
				cat, cid,
			); err != nil {
				rows.Close()
				return stats, err
			}
		}
		rows.Close()
	} else {
		return stats, err
	}

	// 5. Rules & per-client bindings
	if rules, err := src.Rules(); err == nil {
		for _, r := range rules {
			if _, err := dst.UpsertRule(r.Domain, r.Kind, r.Global, r.Clients); err != nil {
				return stats, fmt.Errorf("migrate rule %q: %w", r.Domain, err)
			}
			stats.Rules++
		}
	} else {
		return stats, err
	}

	// 6. AI domain explanation cache
	if rows, err := src.db.Query(`SELECT domain, updated, provider, result_json FROM ai_domain_cache`); err == nil {
		for rows.Next() {
			var dom, prov, resJSON string
			var upd int64
			if err := rows.Scan(&dom, &upd, &prov, &resJSON); err != nil {
				rows.Close()
				return stats, err
			}
			if _, err := dst.db.Exec(
				`INSERT INTO ai_domain_cache(domain,updated,provider,result_json) VALUES(?,?,?,?)
				 ON CONFLICT(domain) DO UPDATE SET updated=excluded.updated, provider=excluded.provider, result_json=excluded.result_json`,
				dom, upd, prov, resJSON,
			); err != nil {
				rows.Close()
				return stats, err
			}
		}
		rows.Close()
	}

	// 7. Threat events (only if destination table is empty so re-runs stay idempotent)
	var existingThreats int64
	_ = dst.db.QueryRow(`SELECT COUNT(*) FROM threat_events`).Scan(&existingThreats)
	if existingThreats == 0 {
		if rows, err := src.db.Query(`SELECT ts,domain,apex,client,kind,score,action,reasons,ai_verdict,status FROM threat_events ORDER BY id ASC`); err == nil {
			for rows.Next() {
				var ts int64
				var dom, apex, client, kind, action, reasons, verdict, status string
				var score int
				if err := rows.Scan(&ts, &dom, &apex, &client, &kind, &score, &action, &reasons, &verdict, &status); err != nil {
					rows.Close()
					return stats, err
				}
				if _, err := dst.db.Exec(
					`INSERT INTO threat_events(ts,domain,apex,client,kind,score,action,reasons,ai_verdict,status) VALUES(?,?,?,?,?,?,?,?,?,?)`,
					ts, dom, apex, client, kind, score, action, reasons, verdict, status,
				); err != nil {
					rows.Close()
					return stats, err
				}
				stats.ThreatEvents++
			}
			rows.Close()
		}
	}

	// 8. Optional historical query logs (streamed in chunks of 2000 rows, only if empty)
	if includeQueries {
		var existingQueries int64
		_ = dst.db.QueryRow(`SELECT COUNT(*) FROM queries`).Scan(&existingQueries)
		if existingQueries == 0 {
			rows, err := src.readDB().Query(`SELECT ts,domain,COALESCE(qtype,''),COALESCE(client,''),blocked,cached,COALESCE(ms,0),COALESCE(upstream,''),COALESCE(answer,'') FROM queries ORDER BY id ASC`)
			if err != nil {
				return stats, err
			}
			batch := make([]model.Query, 0, 2000)
			for rows.Next() {
				var q model.Query
				var ts int64
				var b, c int
				if err := rows.Scan(&ts, &q.Domain, &q.QType, &q.Client, &b, &c, &q.Millis, &q.Upstream, &q.Answer); err != nil {
					rows.Close()
					return stats, err
				}
				q.Time = time.UnixMilli(ts)
				q.Blocked = b == 1
				q.Cached = c == 1
				batch = append(batch, q)
				if len(batch) >= 2000 {
					if err := dst.InsertQueries(batch); err != nil {
						rows.Close()
						return stats, fmt.Errorf("migrate queries batch: %w", err)
					}
					stats.Queries += len(batch)
					batch = batch[:0]
				}
			}
			rows.Close()
			if len(batch) > 0 {
				if err := dst.InsertQueries(batch); err != nil {
					return stats, fmt.Errorf("migrate queries final batch: %w", err)
				}
				stats.Queries += len(batch)
			}
		}
	}

	_, _ = dst.BumpPolicyRev()
	return stats, nil
}
