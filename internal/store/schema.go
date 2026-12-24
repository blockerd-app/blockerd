package store

import (
	"database/sql"
	"log"
)

const schemaPostgres = `
CREATE TABLE IF NOT EXISTS queries(
  id BIGSERIAL PRIMARY KEY,
  ts BIGINT NOT NULL,
  domain TEXT NOT NULL,
  qtype TEXT NOT NULL DEFAULT '',
  client TEXT NOT NULL DEFAULT '',
  blocked INTEGER NOT NULL,
  cached INTEGER NOT NULL,
  ms DOUBLE PRECISION NOT NULL DEFAULT 0,
  upstream TEXT NOT NULL DEFAULT '',
  answer TEXT NOT NULL DEFAULT '',
  node_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_queries_ts ON queries(ts DESC);
CREATE INDEX IF NOT EXISTS idx_queries_ts_id ON queries(ts DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_queries_client_ts ON queries(client, ts DESC);
CREATE INDEX IF NOT EXISTS idx_queries_client_id ON queries(client, id DESC);
CREATE INDEX IF NOT EXISTS idx_queries_blocked_ts ON queries(blocked, ts DESC);

CREATE TABLE IF NOT EXISTS lists(
  id BIGSERIAL PRIMARY KEY,
  url TEXT UNIQUE NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  count INTEGER NOT NULL DEFAULT 0,
  updated BIGINT NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT '',
  etag TEXT NOT NULL DEFAULT '',
  last_modified TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS settings(
  k TEXT PRIMARY KEY,
  v TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS clients(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  auto INTEGER NOT NULL DEFAULT 0,
  last_seen BIGINT NOT NULL DEFAULT 0,
  revoked INTEGER NOT NULL DEFAULT 0,
  mac TEXT NOT NULL DEFAULT '',
  vendor TEXT NOT NULL DEFAULT '',
  hostname TEXT NOT NULL DEFAULT '',
  device_type TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS client_ips(
  ip TEXT PRIMARY KEY,
  client_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_client_ips_client ON client_ips(client_id);

CREATE TABLE IF NOT EXISTS client_tokens(
  client_id TEXT PRIMARY KEY,
  hash TEXT NOT NULL UNIQUE,
  created BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS rules_v2(
  id BIGSERIAL PRIMARY KEY,
  domain TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('allow','deny')),
  global INTEGER NOT NULL DEFAULT 0,
  UNIQUE(domain, kind)
);

CREATE TABLE IF NOT EXISTS rule_clients(
  rule_id BIGINT NOT NULL,
  client_id TEXT NOT NULL,
  PRIMARY KEY(rule_id, client_id)
);

CREATE TABLE IF NOT EXISTS category_scopes(
  category TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 0,
  global INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS category_clients(
  category TEXT NOT NULL,
  client_id TEXT NOT NULL,
  PRIMARY KEY(category, client_id)
);

CREATE TABLE IF NOT EXISTS threat_events(
  id BIGSERIAL PRIMARY KEY,
  ts BIGINT NOT NULL,
  domain TEXT NOT NULL,
  apex TEXT NOT NULL,
  client TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  score INTEGER NOT NULL,
  action TEXT NOT NULL DEFAULT 'alerted',
  reasons TEXT NOT NULL DEFAULT '[]',
  ai_verdict TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'open'
);
CREATE INDEX IF NOT EXISTS idx_threat_events_ts ON threat_events(ts DESC);
CREATE INDEX IF NOT EXISTS idx_threat_events_status ON threat_events(status, ts DESC);

CREATE TABLE IF NOT EXISTS ai_domain_cache(
  domain TEXT PRIMARY KEY,
  updated BIGINT NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  result_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sso_sessions(
  token_hash TEXT PRIMARY KEY,
  email TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  groups_json TEXT NOT NULL DEFAULT '[]',
  created_at BIGINT NOT NULL,
  expires_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sso_sessions_exp ON sso_sessions(expires_at);

CREATE TABLE IF NOT EXISTS client_groups(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  color TEXT NOT NULL DEFAULT 'periwinkle',
  description TEXT NOT NULL DEFAULT '',
  clients_json TEXT NOT NULL DEFAULT '[]',
  categories_json TEXT NOT NULL DEFAULT '[]',
  created_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS schedules(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  days_json TEXT NOT NULL DEFAULT '[]',
  start_time TEXT NOT NULL,
  end_time TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT '',
  global INTEGER NOT NULL DEFAULT 0,
  group_ids_json TEXT NOT NULL DEFAULT '[]',
  client_ids_json TEXT NOT NULL DEFAULT '[]',
  action TEXT NOT NULL DEFAULT 'block_categories',
  categories_json TEXT NOT NULL DEFAULT '[]',
  domains_json TEXT NOT NULL DEFAULT '[]',
  created_at BIGINT NOT NULL DEFAULT 0
);
`

func migratePostgres(db *sqlDB) error {
	if _, err := db.Raw().Exec(schemaPostgres); err != nil {
		return err
	}
	// Ensure columns added over time exist on pre-existing Postgres databases.
	if err := ensureColumnPostgres(db.Raw(), "queries", "node_id", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumnPostgres(db.Raw(), "queries", "upstream", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumnPostgres(db.Raw(), "queries", "answer", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumnPostgres(db.Raw(), "clients", "revoked", `INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	if err := ensureColumnPostgres(db.Raw(), "clients", "mac", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumnPostgres(db.Raw(), "clients", "vendor", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumnPostgres(db.Raw(), "clients", "hostname", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumnPostgres(db.Raw(), "clients", "device_type", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}

	// Best-effort trigram extension & GIN index for fast LIKE '%domain%' search across millions of rows.
	if _, err := db.Raw().Exec(`CREATE EXTENSION IF NOT EXISTS pg_trgm`); err != nil {
		log.Printf("postgres: pg_trgm extension not created (%v); substring domain search will still work without GIN index", err)
	} else if _, err := db.Raw().Exec(`CREATE INDEX IF NOT EXISTS idx_queries_domain_trgm ON queries USING gin (domain gin_trgm_ops)`); err != nil {
		log.Printf("postgres: idx_queries_domain_trgm not created: %v", err)
	}

	// Migrate legacy GitHub default blocklist URL if present.
	var hasNew int
	_ = db.QueryRow(`SELECT COUNT(*) FROM lists WHERE url=?`, DefaultList).Scan(&hasNew)
	if hasNew == 0 {
		_, _ = db.Exec(`UPDATE lists SET url=?, etag='', last_modified='' WHERE url=?`, DefaultList, legacyDefaultList)
	}
	return nil
}

func ensureColumnPostgres(db *sql.DB, table, col, def string) error {
	var exists int
	err := db.QueryRow(
		`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`,
		table, col,
	).Scan(&exists)
	if err != nil {
		return err
	}
	if exists == 0 {
		_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + col + ` ` + def)
		return err
	}
	return nil
}
