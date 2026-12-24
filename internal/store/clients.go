package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

var (
	ErrUnknownClient = errors.New("unknown client")
	ErrGlobalRule    = errors.New("this rule applies to everyone; only an admin can change it")
)

const schemaV2 = `
CREATE TABLE IF NOT EXISTS clients(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, auto INTEGER NOT NULL DEFAULT 0, last_seen INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS client_ips(ip TEXT PRIMARY KEY, client_id TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS client_tokens(client_id TEXT PRIMARY KEY, hash TEXT NOT NULL UNIQUE, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS rules_v2(
  id INTEGER PRIMARY KEY, domain TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('allow','deny')), global INTEGER NOT NULL DEFAULT 0,
  UNIQUE(domain, kind));
CREATE TABLE IF NOT EXISTS rule_clients(rule_id INTEGER NOT NULL, client_id TEXT NOT NULL, PRIMARY KEY(rule_id, client_id));
CREATE TABLE IF NOT EXISTS category_scopes(
  category TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 0,
  global INTEGER NOT NULL DEFAULT 1);
CREATE TABLE IF NOT EXISTS category_clients(
  category TEXT NOT NULL,
  client_id TEXT NOT NULL,
  PRIMARY KEY(category, client_id));
CREATE TABLE IF NOT EXISTS threat_events(
  id INTEGER PRIMARY KEY,
  ts INTEGER NOT NULL,
  domain TEXT NOT NULL,
  apex TEXT NOT NULL,
  client TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  score INTEGER NOT NULL,
  action TEXT NOT NULL DEFAULT 'alerted',
  reasons TEXT NOT NULL DEFAULT '[]',
  ai_verdict TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'open');
CREATE INDEX IF NOT EXISTS idx_threat_events_ts ON threat_events(ts DESC);
CREATE INDEX IF NOT EXISTS idx_threat_events_status ON threat_events(status, ts DESC);
CREATE TABLE IF NOT EXISTS ai_domain_cache(
  domain TEXT PRIMARY KEY,
  updated INTEGER NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  result_json TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sso_sessions(
  token_hash TEXT PRIMARY KEY,
  email TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  groups_json TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS idx_sso_sessions_exp ON sso_sessions(expires_at);
CREATE TABLE IF NOT EXISTS client_groups(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  color TEXT NOT NULL DEFAULT 'periwinkle',
  description TEXT NOT NULL DEFAULT '',
  clients_json TEXT NOT NULL DEFAULT '[]',
  categories_json TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL DEFAULT 0);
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
  created_at INTEGER NOT NULL DEFAULT 0);
`

func migrate(db *sql.DB) error {
	if _, err := db.Exec(schemaV2); err != nil {
		return err
	}
	// clients.revoked was added after the first release of this table
	if err := ensureColumn(db, "clients", "revoked", `INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	// Auto-discovered device identity metadata (hostname, MAC, OUI vendor, device kind)
	if err := ensureColumn(db, "clients", "mac", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumn(db, "clients", "vendor", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumn(db, "clients", "hostname", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumn(db, "clients", "device_type", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	// queries.upstream / queries.answer record upstream resolver and resolved IPs/answers
	if err := ensureColumn(db, "queries", "upstream", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumn(db, "queries", "answer", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumn(db, "queries", "node_id", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	// lists.category / etag / last_modified support category feeds and conditional HTTP refreshes
	if err := ensureColumn(db, "lists", "category", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumn(db, "lists", "etag", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := ensureColumn(db, "lists", "last_modified", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='rules'`).Scan(&n)
	if n > 0 { // pre-client-scoping rules become global rules
		_, err := db.Exec(`INSERT OR IGNORE INTO rules_v2(domain,kind,global) SELECT domain,kind,1 FROM rules; DROP TABLE rules;`)
		return err
	}
	// Migrate legacy GitHub default blocklist URL to BlockerD's self-hosted R2 URL.
	var hasNew int
	_ = db.QueryRow(`SELECT COUNT(*) FROM lists WHERE url=?`, DefaultList).Scan(&hasNew)
	if hasNew == 0 {
		_, _ = db.Exec(`UPDATE lists SET url=?, etag='', last_modified='' WHERE url=?`, DefaultList, legacyDefaultList)
	}
	return nil
}

func ensureColumn(db *sql.DB, table, col, def string) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	has := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err == nil && name == col {
			has = true
		}
	}
	rows.Close()
	if !has {
		if _, err := db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + col + ` ` + def); err != nil {
			return err
		}
	}
	return nil
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------- clients ----------

type Client struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Auto       bool     `json:"auto"` // created automatically from DNS traffic, not yet renamed
	LastSeen   int64    `json:"last_seen"`
	Online     bool     `json:"online"`
	Paused     bool     `json:"paused"`
	PauseUntil int64    `json:"pause_until"`
	IPs        []string `json:"ips"`
	Enrolled   bool     `json:"enrolled"` // has a token
	Revoked    bool     `json:"revoked"`  // enrollment refused until re-allowed
	MAC        string   `json:"mac,omitempty"`
	Vendor     string   `json:"vendor,omitempty"`
	Hostname   string   `json:"hostname,omitempty"`
	DeviceType string   `json:"device_type,omitempty"`
}

func (s *Store) lookupIP(ip string) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT client_id FROM client_ips WHERE ip=?`, ip).Scan(&id)
	return id, err
}

// ClientForIP returns the client owning ip, creating an automatic one if unseen.
func (s *Store) ClientForIP(ip string) (string, error) {
	if id, err := s.lookupIP(ip); err == nil {
		return id, nil
	} else if err != sql.ErrNoRows {
		return "", err
	}
	id := newID()
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO clients(id,name,auto,last_seen) VALUES(?,?,1,?)`, id, ip, time.Now().Unix()); err != nil {
		return "", err
	}
	res, err := tx.Exec(`INSERT INTO client_ips(ip,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`, ip, id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 { // lost a race; use the winner
		return s.lookupIP(ip)
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	s.markKnown(ip, true)
	if s.OnNewClient != nil {
		s.OnNewClient()
	}
	if s.OnNewClientIP != nil {
		s.OnNewClientIP(ip)
	}
	return id, nil
}

// TouchClient registers/refreshes a client that identifies itself with a stable id
// (the Mac relay) and points ip at it. An automatic placeholder previously
// created for that IP is merged into the real client, rules included.
func (s *Store) TouchClient(id, name, ip string) (cid string, changed bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	var have string
	switch err := tx.QueryRow(`SELECT id FROM clients WHERE id=?`, id).Scan(&have); err {
	case nil:
		_, err = tx.Exec(`UPDATE clients SET last_seen=? WHERE id=?`, now, id)
		if err != nil {
			return "", false, err
		}
	case sql.ErrNoRows:
		if name == "" {
			name = id[:min(8, len(id))]
		}
		if _, err := tx.Exec(`INSERT INTO clients(id,name,auto,last_seen) VALUES(?,?,0,?)`, id, name, now); err != nil {
			return "", false, err
		}
	default:
		return "", false, err
	}
	var old string
	var oldAuto int
	err = tx.QueryRow(`SELECT c.id, c.auto FROM client_ips i JOIN clients c ON c.id=i.client_id WHERE i.ip=?`, ip).Scan(&old, &oldAuto)
	switch {
	case err == sql.ErrNoRows:
		_, err = tx.Exec(`INSERT INTO client_ips(ip,client_id) VALUES(?,?)`, ip, id)
		changed = true
	case err != nil:
	case old != id:
		changed = true
		if _, err = tx.Exec(`UPDATE client_ips SET client_id=? WHERE ip=?`, id, ip); err == nil && oldAuto == 1 {
			for _, st := range []struct {
				q    string
				args []any
			}{
				{`UPDATE client_ips SET client_id=? WHERE client_id=?`, []any{id, old}},
				{`INSERT INTO rule_clients(rule_id,client_id) SELECT rule_id,? FROM rule_clients WHERE client_id=? ON CONFLICT DO NOTHING`, []any{id, old}},
				{`DELETE FROM rule_clients WHERE client_id=?`, []any{old}},
				{`INSERT INTO category_clients(category,client_id) SELECT category,? FROM category_clients WHERE client_id=? ON CONFLICT DO NOTHING`, []any{id, old}},
				{`DELETE FROM category_clients WHERE client_id=?`, []any{old}},
				{`UPDATE clients SET
					mac = CASE WHEN mac = '' THEN COALESCE((SELECT mac FROM clients WHERE id=?), '') ELSE mac END,
					vendor = CASE WHEN vendor = '' THEN COALESCE((SELECT vendor FROM clients WHERE id=?), '') ELSE vendor END,
					hostname = CASE WHEN hostname = '' THEN COALESCE((SELECT hostname FROM clients WHERE id=?), '') ELSE hostname END,
					device_type = CASE WHEN device_type = '' THEN COALESCE((SELECT device_type FROM clients WHERE id=?), '') ELSE device_type END
					WHERE id=?`, []any{old, old, old, old, id}},
				{`DELETE FROM clients WHERE id=?`, []any{old}},
			} {
				if _, err = tx.Exec(st.q, st.args...); err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	s.markKnown(ip, true)
	return id, changed, nil
}

func (s *Store) markKnown(ip string, v bool) {
	s.mu.Lock()
	if v {
		s.known[ip] = true
	} else {
		delete(s.known, ip)
	}
	s.mu.Unlock()
}

// NoteClients is called by the query logger: it makes sure every source IP
// has a client record and bumps last_seen.
func (s *Store) NoteClients(ips map[string]bool) {
	now := time.Now().Unix()
	for ip := range ips {
		s.mu.Lock()
		known := s.known[ip]
		s.mu.Unlock()
		if !known {
			if _, err := s.ClientForIP(ip); err != nil {
				continue
			}
		}
		_, _ = s.db.Exec(`UPDATE clients SET last_seen=? WHERE id=(SELECT client_id FROM client_ips WHERE ip=?)`, now, ip)
	}
}

func (s *Store) Clients() ([]Client, error) {
	rows, err := s.db.Query(`SELECT c.id,c.name,c.auto,c.last_seen,c.revoked,
		c.mac,c.vendor,c.hostname,c.device_type,
		CASE WHEN EXISTS(SELECT 1 FROM client_tokens t WHERE t.client_id=c.id) THEN 1 ELSE 0 END
		FROM clients c ORDER BY c.auto, LOWER(c.name)`)
	if err != nil {
		return nil, err
	}
	out := []Client{}
	idx := map[string]int{}
	for rows.Next() {
		var c Client
		var a, rv, en int
		if err := rows.Scan(&c.ID, &c.Name, &a, &c.LastSeen, &rv, &c.MAC, &c.Vendor, &c.Hostname, &c.DeviceType, &en); err != nil {
			rows.Close()
			return nil, err
		}
		c.Auto, c.Revoked, c.Enrolled, c.IPs = a == 1, rv == 1, en == 1, []string{}
		idx[c.ID] = len(out)
		out = append(out, c)
	}
	rows.Close()
	ir, err := s.db.Query(`SELECT ip, client_id FROM client_ips ORDER BY ip`)
	if err != nil {
		return nil, err
	}
	defer ir.Close()
	for ir.Next() {
		var ip, id string
		if err := ir.Scan(&ip, &id); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			out[i].IPs = append(out[i].IPs, ip)
		}
	}
	return out, ir.Err()
}

func (s *Store) ClientIPs() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT ip, client_id FROM client_ips`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var ip, id string
		if err := rows.Scan(&ip, &id); err != nil {
			return nil, err
		}
		out[ip] = id
	}
	return out, rows.Err()
}

func (s *Store) ClientExists(id string) bool {
	var x int
	return s.db.QueryRow(`SELECT 1 FROM clients WHERE id=?`, id).Scan(&x) == nil
}

// CreateClient manually creates a named client (useful for pre-configuring
// offline devices with per-client categories and rules before they query DNS).
func (s *Store) CreateClient(name string, ips []string) (Client, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Client{}, errors.New("client name is required")
	}
	id := newID()
	tx, err := s.db.Begin()
	if err != nil {
		return Client{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO clients(id,name,auto,last_seen) VALUES(?,?,0,0)`, id, name); err != nil {
		return Client{}, err
	}
	cleanIPs := []string{}
	seen := map[string]bool{}
	for _, raw := range ips {
		ip := model.NormIP(raw)
		if ip == "" || seen[ip] {
			continue
		}
		seen[ip] = true
		if _, err := tx.Exec(`INSERT INTO client_ips(ip,client_id) VALUES(?,?)
			ON CONFLICT(ip) DO UPDATE SET client_id=excluded.client_id`, ip, id); err != nil {
			return Client{}, err
		}
		cleanIPs = append(cleanIPs, ip)
	}
	if err := tx.Commit(); err != nil {
		return Client{}, err
	}
	for _, ip := range cleanIPs {
		s.markKnown(ip, true)
	}
	if len(cleanIPs) > 0 {
		s.prune()
	}
	return Client{ID: id, Name: name, IPs: cleanIPs}, nil
}

func (s *Store) RenameClient(id, name string) error {
	res, err := s.db.Exec(`UPDATE clients SET name=?, auto=0 WHERE id=?`, name, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// UpdateClientDiscovery persists auto-discovered identity metadata for a client.
// Empty arguments preserve previously discovered values so offline devices retain
// their MAC/vendor/hostname after dropping out of the OS ARP cache.
// If the client is still automatic (auto=1) and displayName is non-empty, its
// display name is updated while keeping auto=1 so a manual RenameClient always wins.
func (s *Store) UpdateClientDiscovery(id, hostname, displayName, mac, vendor, deviceType string) (updated bool, renamed bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()

	var curName, curHost, curMAC, curVendor, curKind string
	var curAuto int
	err = tx.QueryRow(`SELECT name, auto, hostname, mac, vendor, device_type FROM clients WHERE id=?`, id).
		Scan(&curName, &curAuto, &curHost, &curMAC, &curVendor, &curKind)
	if err != nil {
		return false, false, err
	}

	nextName := curName
	nextHost := curHost
	nextMAC := curMAC
	nextVendor := curVendor
	nextKind := curKind

	if hostname != "" && hostname != curHost {
		nextHost = hostname
		updated = true
	}
	if mac != "" && mac != curMAC {
		nextMAC = mac
		updated = true
	}
	if vendor != "" && vendor != curVendor {
		nextVendor = vendor
		updated = true
	}
	if deviceType != "" && deviceType != curKind {
		nextKind = deviceType
		updated = true
	}
	if curAuto == 1 && displayName != "" && displayName != curName {
		nextName = displayName
		renamed = true
		updated = true
	}
	if !updated {
		return false, false, nil
	}

	if _, err := tx.Exec(
		`UPDATE clients SET name=?, hostname=?, mac=?, vendor=?, device_type=? WHERE id=?`,
		nextName, nextHost, nextMAC, nextVendor, nextKind, id,
	); err != nil {
		return false, false, err
	}
	if err := tx.Commit(); err != nil {
		return false, false, err
	}
	return updated, renamed, nil
}

// prune drops automatic clients that lost all their IPs.
func (s *Store) prune() {
	_, _ = s.db.Exec(`DELETE FROM clients WHERE auto=1 AND id NOT IN (SELECT client_id FROM client_ips)`)
	_, _ = s.db.Exec(`DELETE FROM rule_clients WHERE client_id NOT IN (SELECT id FROM clients)`)
	_, _ = s.db.Exec(`DELETE FROM category_clients WHERE client_id NOT IN (SELECT id FROM clients)`)
}

// AddClientIP assigns ip to the client (moving it from any other client).
func (s *Store) AddClientIP(id, ip string) error {
	var x int
	if err := s.db.QueryRow(`SELECT 1 FROM clients WHERE id=?`, id).Scan(&x); err != nil {
		return err
	}
	if _, err := s.db.Exec(`INSERT INTO client_ips(ip,client_id) VALUES(?,?)
		ON CONFLICT(ip) DO UPDATE SET client_id=excluded.client_id`, ip, id); err != nil {
		return err
	}
	s.markKnown(ip, true)
	s.prune()
	return nil
}

func (s *Store) RemoveClientIP(id, ip string) error {
	if _, err := s.db.Exec(`DELETE FROM client_ips WHERE ip=? AND client_id=?`, ip, id); err != nil {
		return err
	}
	s.markKnown(ip, false) // next query from it creates a fresh automatic client
	s.prune()
	return nil
}

func (s *Store) DeleteClient(id string) error {
	ips, err := s.db.Query(`SELECT ip FROM client_ips WHERE client_id=?`, id)
	if err != nil {
		return err
	}
	var gone []string
	for ips.Next() {
		var ip string
		_ = ips.Scan(&ip)
		gone = append(gone, ip)
	}
	ips.Close()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM rule_clients WHERE client_id=?`, `DELETE FROM category_clients WHERE client_id=?`, `DELETE FROM client_ips WHERE client_id=?`, `DELETE FROM client_tokens WHERE client_id=?`, `DELETE FROM clients WHERE id=?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, ip := range gone {
		s.markKnown(ip, false)
	}
	return nil
}

// ---------- rules (global, or limited to a set of clients) ----------

type Rule struct {
	ID      int64    `json:"id"`
	Domain  string   `json:"domain"`
	Kind    string   `json:"kind"` // "allow" | "deny"
	Global  bool     `json:"global"`
	Clients []string `json:"clients"` // client ids; only used while Global is false
}

func (s *Store) Rules() ([]Rule, error) {
	rows, err := s.db.Query(`SELECT id,domain,kind,global FROM rules_v2 ORDER BY kind, domain`)
	if err != nil {
		return nil, err
	}
	out := []Rule{}
	idx := map[int64]int{}
	for rows.Next() {
		r := Rule{Clients: []string{}}
		var g int
		if err := rows.Scan(&r.ID, &r.Domain, &r.Kind, &g); err != nil {
			rows.Close()
			return nil, err
		}
		r.Global = g == 1
		idx[r.ID] = len(out)
		out = append(out, r)
	}
	rows.Close()
	rc, err := s.db.Query(`SELECT rule_id, client_id FROM rule_clients ORDER BY client_id`)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	for rc.Next() {
		var id int64
		var cid string
		if err := rc.Scan(&id, &cid); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			out[i].Clients = append(out[i].Clients, cid)
		}
	}
	return out, rc.Err()
}

func clientExists(tx *sqlTx, id string) bool {
	var x int
	return tx.QueryRow(`SELECT 1 FROM clients WHERE id=?`, id).Scan(&x) == nil
}

// UpsertRule creates the rule if needed and widens its scope: global=true makes
// it apply to everyone, and the given clients are added to its client set.
// The same pattern added by another client simply adds that client.
func (s *Store) UpsertRule(domain, kind string, global bool, clients []string) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, c := range clients {
		if !clientExists(tx, c) {
			return 0, ErrUnknownClient
		}
	}
	if _, err := tx.Exec(`INSERT INTO rules_v2(domain,kind,global) VALUES(?,?,0) ON CONFLICT DO NOTHING`, domain, kind); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRow(`SELECT id FROM rules_v2 WHERE domain=? AND kind=?`, domain, kind).Scan(&id); err != nil {
		return 0, err
	}
	if global {
		if _, err := tx.Exec(`UPDATE rules_v2 SET global=1 WHERE id=?`, id); err != nil {
			return 0, err
		}
	}
	for _, c := range clients {
		if _, err := tx.Exec(`INSERT INTO rule_clients(rule_id,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`, id, c); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// PatchRule is the admin edit: toggle global, add clients, remove clients.
func (s *Store) PatchRule(id int64, global *bool, add, remove []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var x int
	if err := tx.QueryRow(`SELECT 1 FROM rules_v2 WHERE id=?`, id).Scan(&x); err != nil {
		return err
	}
	for _, c := range add {
		if !clientExists(tx, c) {
			return ErrUnknownClient
		}
	}
	if global != nil {
		g := 0
		if *global {
			g = 1
		}
		if _, err := tx.Exec(`UPDATE rules_v2 SET global=? WHERE id=?`, g, id); err != nil {
			return err
		}
	}
	for _, c := range add {
		if _, err := tx.Exec(`INSERT INTO rule_clients(rule_id,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`, id, c); err != nil {
			return err
		}
	}
	for _, c := range remove {
		if _, err := tx.Exec(`DELETE FROM rule_clients WHERE rule_id=? AND client_id=?`, id, c); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteRule(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM rule_clients WHERE rule_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM rules_v2 WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------- client tokens (stored as SHA-256 hashes; the plaintext is shown once) ----------

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// IssueToken creates (or replaces) the client's token and clears any revocation.
func (s *Store) IssueToken(clientID string) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := "bc_" + hex.EncodeToString(b)
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if !clientExists(tx, clientID) {
		return "", sql.ErrNoRows
	}
	if _, err := tx.Exec(`INSERT INTO client_tokens(client_id,hash,created) VALUES(?,?,?)
		ON CONFLICT(client_id) DO UPDATE SET hash=excluded.hash, created=excluded.created`, clientID, hashToken(tok), time.Now().Unix()); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE clients SET revoked=0 WHERE id=?`, clientID); err != nil {
		return "", err
	}
	return tok, tx.Commit()
}

func (s *Store) ClientByToken(tok string) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT client_id FROM client_tokens WHERE hash=?`, hashToken(tok)).Scan(&id)
	return id, err
}

func (s *Store) HasToken(id string) (bool, error) {
	var x int
	err := s.db.QueryRow(`SELECT 1 FROM client_tokens WHERE client_id=?`, id).Scan(&x)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) IsRevoked(id string) (bool, error) {
	var r int
	err := s.db.QueryRow(`SELECT revoked FROM clients WHERE id=?`, id).Scan(&r)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return r == 1, err
}

// SetRevoked blocks (and deletes the token of) a client, or allows it to enroll again.
func (s *Store) SetRevoked(id string, v bool) error {
	n := 0
	if v {
		n = 1
	}
	res, err := s.db.Exec(`UPDATE clients SET revoked=? WHERE id=?`, n, id)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return sql.ErrNoRows
	}
	if v {
		_, err = s.db.Exec(`DELETE FROM client_tokens WHERE client_id=?`, id)
	}
	return err
}

func (s *Store) ClientName(id string) string {
	var n string
	_ = s.db.QueryRow(`SELECT name FROM clients WHERE id=?`, id).Scan(&n)
	return n
}

// ---------- reads limited to one client ----------

func (s *Store) ClientIPList(cid string) ([]string, error) {
	rows, err := s.db.Query(`SELECT ip FROM client_ips WHERE client_id=?`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}

// ResolveClientFilterIPs resolves a query-log client filter (which may be a client ID,
// a client display name, or a raw IP address) to the exact IP addresses to match.
func (s *Store) ResolveClientFilterIPs(ref string) ([]string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	if s.ClientExists(ref) {
		return s.ClientIPList(ref)
	}
	var id string
	if err := s.db.QueryRow(`SELECT id FROM clients WHERE LOWER(name)=LOWER(?) LIMIT 1`, ref).Scan(&id); err == nil && id != "" {
		return s.ClientIPList(id)
	}
	return []string{ref}, nil
}

func (s *Store) RecentFor(ips []string, limit int) ([]model.Query, error) {
	if len(ips) == 0 {
		return []model.Query{}, nil
	}
	args := make([]any, len(ips))
	for i, ip := range ips {
		args[i] = ip
	}
	return s.recent(`WHERE client IN (?`+strings.Repeat(",?", len(ips)-1)+`)`, args, limit, 0)
}

// RemoveClientFromRule is what a client may do to a rule: leave it. A rule left
// with no clients is deleted. Global rules can only be changed by an admin.
func (s *Store) RemoveClientFromRule(ruleID int64, cid string) (deleted bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var g int
	if err := tx.QueryRow(`SELECT global FROM rules_v2 WHERE id=?`, ruleID).Scan(&g); err != nil {
		return false, err
	}
	if g == 1 {
		return false, ErrGlobalRule
	}
	res, err := tx.Exec(`DELETE FROM rule_clients WHERE rule_id=? AND client_id=?`, ruleID, cid)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, sql.ErrNoRows
	}
	var left int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM rule_clients WHERE rule_id=?`, ruleID).Scan(&left); err != nil {
		return false, err
	}
	if left == 0 {
		if _, err := tx.Exec(`DELETE FROM rules_v2 WHERE id=?`, ruleID); err != nil {
			return false, err
		}
		deleted = true
	}
	return deleted, tx.Commit()
}

// ---------- per-client statistics ----------

type ClientStat struct {
	Name       string `json:"name"`
	Vendor     string `json:"vendor,omitempty"`
	DeviceType string `json:"device_type,omitempty"`
	MAC        string `json:"mac,omitempty"`
	Hostname   string `json:"hostname,omitempty"`
	Total      int64  `json:"total"`
	Blocked    int64  `json:"blocked"`
	Allowed    int64  `json:"allowed"`
}

// ClientStats counts queries per client since sinceMs, busiest first. All IPs of a
// client count together; IPs without a client record count on their own.
func (s *Store) ClientStats(sinceMs int64, limit int) ([]ClientStat, error) {
	rows, err := s.readDB().Query(`SELECT
		COALESCE(MAX(c.name), MAX(q.client), ''),
		COALESCE(MAX(c.vendor), ''),
		COALESCE(MAX(c.device_type), ''),
		COALESCE(MAX(c.mac), ''),
		COALESCE(MAX(c.hostname), ''),
		COUNT(*),
		COALESCE(SUM(q.blocked), 0)
		FROM queries q
		LEFT JOIN client_ips i ON i.ip = q.client
		LEFT JOIN clients c ON c.id = i.client_id
		WHERE q.ts >= ?
		GROUP BY COALESCE(c.id, q.client)
		ORDER BY COUNT(*) DESC LIMIT ?`, sinceMs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClientStat{}
	for rows.Next() {
		var c ClientStat
		if err := rows.Scan(&c.Name, &c.Vendor, &c.DeviceType, &c.MAC, &c.Hostname, &c.Total, &c.Blocked); err != nil {
			return nil, err
		}
		if c.Name == "" {
			c.Name = "unknown"
		}
		c.Allowed = c.Total - c.Blocked
		out = append(out, c)
	}
	return out, rows.Err()
}
