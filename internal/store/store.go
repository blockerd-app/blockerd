package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/blockerd-app/blockerd/internal/model"
)

const (
	DefaultList       = "https://downloads.blockerd.app/lists/default.txt"
	legacyDefaultList = "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts"
)

// StarterLists are popular community blocklist feeds pre-seeded once in the
// Blocklist Subscriptions table with enabled=0 so users can enable them with
// one click or permanently delete them.
var StarterLists = []string{
	"https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/multi-onlydomains.txt",
	"https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/pro-onlydomains.txt",
	"https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/tif-onlydomains.txt",
	"https://big.oisd.nl/domainswild2",
	"https://adguardteam.github.io/AdGuardSDNSFilter/Filters/filter.txt",
	"https://blocklistproject.github.io/Lists/ads.txt",
}

func seedStarterLists(db *sqlDB) {
	var seeded string
	_ = db.QueryRow(`SELECT v FROM settings WHERE k=?`, "starter_lists_seeded").Scan(&seeded)
	if seeded == "1" {
		return
	}
	for _, u := range StarterLists {
		_, _ = db.Exec(`INSERT INTO lists(url, enabled) VALUES(?, 0) ON CONFLICT(url) DO NOTHING`, u)
	}
	_, _ = db.Exec(`INSERT INTO settings(k, v) VALUES(?, ?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, "starter_lists_seeded", "1")
}

const schema = `
CREATE TABLE IF NOT EXISTS queries(
  id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, domain TEXT NOT NULL, qtype TEXT,
  client TEXT, blocked INTEGER NOT NULL, cached INTEGER NOT NULL, ms REAL,
  upstream TEXT NOT NULL DEFAULT '', answer TEXT NOT NULL DEFAULT '', node_id TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS idx_queries_ts ON queries(ts);
CREATE INDEX IF NOT EXISTS idx_queries_client_id ON queries(client, id DESC);
CREATE TABLE IF NOT EXISTS lists(
  id INTEGER PRIMARY KEY, url TEXT UNIQUE NOT NULL, enabled INTEGER NOT NULL DEFAULT 1,
  count INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

type Store struct {
	db      *sqlDB // single-writer pool on SQLite; pooled connections on PostgreSQL
	rdb     *sqlDB // concurrent read-only pool on SQLite WAL; same pool as db on PostgreSQL
	dialect Dialect
	nodeID  string

	mu    sync.Mutex
	known map[string]bool // client IPs already registered

	// OnNewClient is invoked asynchronously when a brand-new client IP is first seen.
	OnNewClient   func()
	OnNewClientIP func(ip string)
	OnThreatEvent func(e ThreatEvent)

	countCap int // how far Page counts *filtered* matches
}

// Open opens a zero-config local SQLite Store in dir.
func Open(dir string) (*Store, error) {
	return OpenWithConfig(Config{DataDir: dir})
}

// OpenWithConfig opens either a local SQLite database (when cfg.DBURL is empty)
// or a PostgreSQL database (when cfg.DBURL is a postgres:// / postgresql:// DSN).
func OpenWithConfig(cfg Config) (*Store, error) {
	dsn := strings.TrimSpace(cfg.DBURL)
	if dsn == "" {
		return openSQLite(cfg)
	}
	low := strings.ToLower(dsn)
	if strings.HasPrefix(low, "postgres://") || strings.HasPrefix(low, "postgresql://") {
		return openPostgres(cfg, dsn)
	}
	return nil, fmt.Errorf("unsupported db-url scheme (expected postgres:// or postgresql://)")
}

func openSQLite(cfg Config) (*Store, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, err
	}
	base := "file:" + filepath.Join(cfg.DataDir, "blocker.db")
	writerCacheMB := cfg.SQLiteWriterCacheMB
	if writerCacheMB <= 0 {
		writerCacheMB = 32
	}
	readerCacheMB := cfg.SQLiteReaderCacheMB
	if readerCacheMB <= 0 {
		readerCacheMB = 32
	}
	mmapBytes := int64(128) * 1024 * 1024
	if cfg.SQLiteDisableMmap {
		mmapBytes = 0
	} else if cfg.SQLiteMmapMB > 0 {
		mmapBytes = int64(cfg.SQLiteMmapMB) * 1024 * 1024
	}

	writeDSN := fmt.Sprintf(
		"%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(10000)&_pragma=cache_size(%d)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(%d)",
		base, -writerCacheMB*1024, mmapBytes,
	)
	db, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM lists`).Scan(&n)
	if n == 0 {
		_, _ = db.Exec(`INSERT INTO lists(url) VALUES(?) ON CONFLICT DO NOTHING`, DefaultList)
	}
	wdb := wrapDB(db, DialectSQLite)
	seedStarterLists(wdb)

	readDSN := fmt.Sprintf(
		"%s?_pragma=journal_mode(WAL)&_pragma=query_only(ON)&_pragma=busy_timeout(10000)&_pragma=cache_size(%d)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(%d)",
		base, -readerCacheMB*1024, mmapBytes,
	)
	rdb, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	readers := cfg.SQLiteMaxReaders
	if readers <= 0 {
		readers = runtime.NumCPU()
		if readers < 4 {
			readers = 4
		}
	}
	rdb.SetMaxOpenConns(readers)
	rdb.SetMaxIdleConns(readers)

	return &Store{
		db:       wdb,
		rdb:      wrapDB(rdb, DialectSQLite),
		dialect:  DialectSQLite,
		nodeID:   strings.TrimSpace(cfg.NodeID),
		known:    map[string]bool{},
		countCap: defaultCountCap,
	}, nil
}

func openPostgres(cfg Config, dsn string) (*Store, error) {
	raw, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres (%s): %w", RedactDSN(dsn), err)
	}
	maxConns := cfg.MaxConns
	if maxConns <= 0 {
		maxConns = 25
	}
	idleConns := maxConns / 2
	if idleConns < 4 {
		idleConns = 4
	}
	if idleConns > maxConns {
		idleConns = maxConns
	}
	raw.SetMaxOpenConns(maxConns)
	raw.SetMaxIdleConns(idleConns)
	raw.SetConnMaxLifetime(30 * time.Minute)
	raw.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := raw.PingContext(ctx); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("connect postgres (%s): %w", RedactDSN(dsn), err)
	}

	wdb := wrapDB(raw, DialectPostgres)
	if err := migratePostgres(wdb); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("migrate postgres: %w", err)
	}
	var n int
	_ = wdb.QueryRow(`SELECT COUNT(*) FROM lists`).Scan(&n)
	if n == 0 {
		_, _ = wdb.Exec(`INSERT INTO lists(url) VALUES(?) ON CONFLICT DO NOTHING`, DefaultList)
	}
	seedStarterLists(wdb)

	return &Store{
		db:       wdb,
		rdb:      wdb,
		dialect:  DialectPostgres,
		nodeID:   strings.TrimSpace(cfg.NodeID),
		known:    map[string]bool{},
		countCap: defaultCountCap,
	}, nil
}

// Dialect returns the active database dialect ("sqlite" or "postgres").
func (s *Store) Dialect() Dialect {
	if s.dialect == "" {
		return DialectSQLite
	}
	return s.dialect
}

// NodeID returns the node identifier tagged on queries written by this Store.
func (s *Store) NodeID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nodeID
}

// SetNodeID updates the node identifier tagged on newly logged queries.
func (s *Store) SetNodeID(id string) {
	s.mu.Lock()
	s.nodeID = strings.TrimSpace(id)
	s.mu.Unlock()
}

// PingContext verifies connectivity to the backing database.
func (s *Store) PingContext(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *Store) Close() error {
	var rerr error
	if s.rdb != nil && s.rdb != s.db {
		rerr = s.rdb.Close()
	}
	werr := s.db.Close()
	if werr != nil {
		return werr
	}
	return rerr
}

func (s *Store) readDB() *sqlDB {
	if s.rdb != nil {
		return s.rdb
	}
	return s.db
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---- query log ----

func (s *Store) InsertQueries(qs []model.Query) error {
	if len(qs) == 0 {
		return nil
	}
	nodeID := s.NodeID()
	if s.Dialect() == DialectPostgres {
		return s.insertQueriesPostgres(qs, nodeID)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO queries(ts,domain,qtype,client,blocked,cached,ms,upstream,answer,node_id) VALUES(?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, q := range qs {
		if _, err := stmt.Exec(q.Time.UnixMilli(), q.Domain, q.QType, q.Client, b2i(q.Blocked), b2i(q.Cached), q.Millis, q.Upstream, q.Answer, nodeID); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// insertQueriesPostgres writes up to 500 rows per multi-value INSERT statement
// (1 network round-trip per chunk) for high-QPS log ingestion.
func (s *Store) insertQueriesPostgres(qs []model.Query, nodeID string) error {
	const chunk = 500
	for start := 0; start < len(qs); start += chunk {
		end := start + chunk
		if end > len(qs) {
			end = len(qs)
		}
		batch := qs[start:end]
		var b strings.Builder
		b.WriteString(`INSERT INTO queries(ts,domain,qtype,client,blocked,cached,ms,upstream,answer,node_id) VALUES `)
		args := make([]any, 0, len(batch)*10)
		for i, q := range batch {
			if i > 0 {
				b.WriteByte(',')
			}
			base := i*10 + 1
			b.WriteString("($")
			b.WriteString(strconv.Itoa(base))
			for j := 1; j < 10; j++ {
				b.WriteString(",$")
				b.WriteString(strconv.Itoa(base + j))
			}
			b.WriteByte(')')
			args = append(args, q.Time.UnixMilli(), q.Domain, q.QType, q.Client, b2i(q.Blocked), b2i(q.Cached), q.Millis, q.Upstream, q.Answer, nodeID)
		}
		if _, err := s.db.Raw().Exec(b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

const loggerBatchSize = 2048

// RunLogger batches queries from ch into SQLite so DNS latency is unaffected.
func (s *Store) RunLogger(ctx context.Context, ch <-chan model.Query) {
	buf := make([]model.Query, 0, loggerBatchSize)
	flush := func() {
		if len(buf) == 0 {
			return
		}
		if err := s.InsertQueries(buf); err != nil {
			log.Printf("query log: %v", err)
		}
		seen := map[string]bool{}
		for _, q := range buf {
			if q.Client != "" {
				seen[q.Client] = true
			}
		}
		s.NoteClients(seen)
		buf = buf[:0]
	}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case q := <-ch:
			buf = append(buf, q)
			if len(buf) >= loggerBatchSize {
				flush()
			}
		case <-t.C:
			flush()
		case <-ctx.Done():
			for {
				select {
				case q, ok := <-ch:
					if !ok {
						flush()
						return
					}
					buf = append(buf, q)
					if len(buf) >= loggerBatchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

// Prune deletes old log rows. It always removes a contiguous run from the oldest
// end (by id), so the remaining ids stay gap-free and Page can count them exactly.
func (s *Store) Prune(olderThan time.Duration) error {
	_, err := s.PruneBefore(time.Now().Add(-olderThan).UnixMilli())
	return err
}

// PruneBefore deletes all query log rows up through the newest row older than
// beforeMs (Unix milliseconds), keeping remaining IDs contiguous on SQLite for
// O(1) Page counts and using bounded chunks on PostgreSQL to avoid long locks.
func (s *Store) PruneBefore(beforeMs int64) (int64, error) {
	if s.Dialect() == DialectPostgres {
		const chunk = 25000
		var total int64
		for {
			res, err := s.db.Exec(
				`DELETE FROM queries WHERE id IN (SELECT id FROM queries WHERE ts < ? LIMIT ?)`,
				beforeMs, chunk,
			)
			if err != nil {
				return total, err
			}
			n, _ := res.RowsAffected()
			total += n
			if n < chunk {
				return total, nil
			}
		}
	}
	res, err := s.db.Exec(`DELETE FROM queries WHERE id <= (SELECT MAX(id) FROM queries WHERE ts < ?)`, beforeMs)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ClearQueries removes all rows from the query log.
func (s *Store) ClearQueries() (int64, error) {
	res, err := s.db.Exec(`DELETE FROM queries`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RetainDays returns the configured query log retention period in days, falling
// back to defaultDays (or 30) when unset.
func (s *Store) RetainDays(defaultDays int) int {
	if defaultDays <= 0 {
		defaultDays = 30
	}
	raw, err := s.Setting("retain_days")
	if err != nil || strings.TrimSpace(raw) == "" {
		return defaultDays
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > 365 {
		return defaultDays
	}
	return n
}

// SetRetainDays persists the automatic query log retention period (1..365 days).
func (s *Store) SetRetainDays(days int) error {
	if days < 1 || days > 365 {
		return fmt.Errorf("retain_days must be between 1 and 365")
	}
	return s.SetSetting("retain_days", strconv.Itoa(days))
}

func (s *Store) Recent(limit int) ([]model.Query, error) { return s.recent("", nil, limit, 0) }

func (s *Store) recent(where string, args []any, limit, offset int) ([]model.Query, error) {
	rows, err := s.readDB().Query(`SELECT ts,domain,COALESCE(qtype,''),COALESCE(client,''),blocked,cached,COALESCE(ms,0),COALESCE(upstream,''),COALESCE(answer,'')
		FROM queries `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Query{}
	for rows.Next() {
		var q model.Query
		var ts int64
		var b, c int
		if err := rows.Scan(&ts, &q.Domain, &q.QType, &q.Client, &b, &c, &q.Millis, &q.Upstream, &q.Answer); err != nil {
			return nil, err
		}
		q.Time, q.Blocked, q.Cached = time.UnixMilli(ts), b == 1, c == 1
		out = append(out, q)
	}
	return out, rows.Err()
}

type Summary struct {
	Total         int64 `json:"total"`
	Blocked       int64 `json:"blocked"`
	Cached        int64 `json:"cached"`
	UniqueDomains int64 `json:"unique_domains"`
}

func (s *Store) Summary(sinceMs int64) (Summary, error) {
	var r Summary
	err := s.readDB().QueryRow(`SELECT COUNT(*), COALESCE(SUM(blocked),0), COALESCE(SUM(cached),0), COUNT(DISTINCT domain)
		FROM queries WHERE ts >= ?`, sinceMs).Scan(&r.Total, &r.Blocked, &r.Cached, &r.UniqueDomains)
	return r, err
}

type DomainCount struct {
	Domain string `json:"domain"`
	Count  int64  `json:"count"`
}

// Top returns the most queried domains. status: "all", "blocked" or "allowed".
func (s *Store) Top(sinceMs int64, status string, limit int) ([]DomainCount, error) {
	where, args := "WHERE ts >= ?", []any{sinceMs}
	switch status {
	case "blocked":
		where += " AND blocked = 1"
	case "allowed":
		where += " AND blocked = 0"
	}
	rows, err := s.readDB().Query(`SELECT domain, COUNT(*) c FROM queries `+where+`
		GROUP BY domain ORDER BY c DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DomainCount{}
	for rows.Next() {
		var d DomainCount
		if err := rows.Scan(&d.Domain, &d.Count); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type Bucket struct {
	T       int64 `json:"t"`
	Total   int64 `json:"total"`
	Blocked int64 `json:"blocked"`
}

func (s *Store) Timeline(sinceMs int64, bucket time.Duration) ([]Bucket, error) {
	b := bucket.Milliseconds()
	rows, err := s.readDB().Query(`SELECT (ts/?)*? AS b, COUNT(*), COALESCE(SUM(blocked),0)
		FROM queries WHERE ts >= ? GROUP BY b ORDER BY b`, b, b, sinceMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bucket{}
	for rows.Next() {
		var x Bucket
		if err := rows.Scan(&x.T, &x.Total, &x.Blocked); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- lists ----

type List struct {
	ID           int64  `json:"id"`
	URL          string `json:"url"`
	Enabled      bool   `json:"enabled"`
	Count        int    `json:"count"`
	Updated      int64  `json:"updated"`
	Error        string `json:"error"`
	Category     string `json:"category,omitempty"`
	ETag         string `json:"-"`
	LastModified string `json:"-"`
}

func (s *Store) queryLists(where string, args ...any) ([]List, error) {
	rows, err := s.db.Query(`SELECT id,url,enabled,count,updated,error,COALESCE(category,''),COALESCE(etag,''),COALESCE(last_modified,'') FROM lists `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []List{}
	for rows.Next() {
		var l List
		var en int
		if err := rows.Scan(&l.ID, &l.URL, &en, &l.Count, &l.Updated, &l.Error, &l.Category, &l.ETag, &l.LastModified); err != nil {
			return nil, err
		}
		l.Enabled = en == 1
		out = append(out, l)
	}
	return out, rows.Err()
}

// Lists returns all list rows (both user subscriptions and category-managed feeds).
func (s *Store) Lists() ([]List, error) { return s.queryLists("") }

// UserLists returns only manually configured user blocklist subscriptions.
func (s *Store) UserLists() ([]List, error) { return s.queryLists(`WHERE COALESCE(category,'')=''`) }

func (s *Store) AddList(url string) error {
	_, err := s.db.Exec(`INSERT INTO lists(url) VALUES(?) ON CONFLICT DO NOTHING`, url)
	return err
}
func (s *Store) SetListEnabled(id int64, on bool) error {
	_, err := s.db.Exec(`UPDATE lists SET enabled=? WHERE id=?`, b2i(on), id)
	return err
}
func (s *Store) DeleteList(id int64) error {
	_, err := s.db.Exec(`DELETE FROM lists WHERE id=?`, id)
	return err
}
func (s *Store) UpdateListResult(id int64, count int, errMsg string) error {
	_, err := s.db.Exec(`UPDATE lists SET count=?, updated=?, error=? WHERE id=?`, count, time.Now().Unix(), errMsg, id)
	return err
}
func (s *Store) UpdateListResultWithMeta(id int64, count int, etag, lastMod, errMsg string) error {
	_, err := s.db.Exec(`UPDATE lists SET count=?, updated=?, error=?, etag=?, last_modified=? WHERE id=?`,
		count, time.Now().Unix(), errMsg, etag, lastMod, id)
	return err
}
func (s *Store) SeedListCount(id int64, count int) error {
	_, err := s.db.Exec(`UPDATE lists SET count=?, error='' WHERE id=?`, count, id)
	return err
}
func (s *Store) TouchListUpdated(id int64) error {
	_, err := s.db.Exec(`UPDATE lists SET updated=?, error='' WHERE id=?`, time.Now().Unix(), id)
	return err
}

// ---- categories ----

type CategoryState struct {
	ID      string   `json:"id"`
	Enabled bool     `json:"enabled"`
	Global  bool     `json:"global"`
	Clients []string `json:"clients"`
	Count   int      `json:"count"`
	Updated int64    `json:"updated"`
	Error   string   `json:"error"`
	ListIDs []int64  `json:"-"`
}

// CategoryStates returns stored category enablement, scoping, and aggregated feed stats
// keyed by category slug.
func (s *Store) CategoryStates() (map[string]*CategoryState, error) {
	out := map[string]*CategoryState{}
	rows, err := s.db.Query(`SELECT category, enabled, global FROM category_scopes`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var en, gl int
		if err := rows.Scan(&id, &en, &gl); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = &CategoryState{ID: id, Enabled: en == 1, Global: gl == 1, Clients: []string{}}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	crows, err := s.db.Query(`SELECT category, client_id FROM category_clients ORDER BY client_id`)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var cat, cid string
		if err := crows.Scan(&cat, &cid); err != nil {
			crows.Close()
			return nil, err
		}
		if st := out[cat]; st != nil {
			st.Clients = append(st.Clients, cid)
		}
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, err
	}

	lrows, err := s.queryLists(`WHERE COALESCE(category,'')!=''`)
	if err != nil {
		return nil, err
	}
	for _, l := range lrows {
		st := out[l.Category]
		if st == nil {
			st = &CategoryState{ID: l.Category, Enabled: l.Enabled, Global: true, Clients: []string{}}
			out[l.Category] = st
		}
		if l.Enabled {
			st.ListIDs = append(st.ListIDs, l.ID)
			st.Count += l.Count
			if l.Error != "" && st.Error == "" {
				st.Error = l.Error
			}
		}
		if l.Updated > st.Updated {
			st.Updated = l.Updated
		}
	}
	return out, nil
}

// SetCategory persists a category's enabled/global/clients state and synchronizes
// its managed feed rows in the lists table.
func (s *Store) SetCategory(catID string, urls []string, enabled, global bool, clients []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`INSERT INTO category_scopes(category,enabled,global) VALUES(?,?,?)
		ON CONFLICT(category) DO UPDATE SET enabled=excluded.enabled, global=excluded.global`,
		catID, b2i(enabled), b2i(global)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM category_clients WHERE category=?`, catID); err != nil {
		return err
	}
	if !global {
		for _, cid := range clients {
			if cid = strings.TrimSpace(cid); cid != "" {
				if _, err := tx.Exec(`INSERT INTO category_clients(category,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`, catID, cid); err != nil {
					return err
				}
			}
		}
	}

	if err := syncCategoryListsTx(tx, catID, urls, enabled); err != nil {
		return err
	}
	return tx.Commit()
}

// SyncCategoryFeeds updates the managed list rows for an already-configured category
// when catalog URLs change (e.g. after a daemon upgrade or remote catalog update).
func (s *Store) SyncCategoryFeeds(catID string, urls []string) error {
	var en int
	err := s.db.QueryRow(`SELECT enabled FROM category_scopes WHERE category=?`, catID).Scan(&en)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := syncCategoryListsTx(tx, catID, urls, en == 1); err != nil {
		return err
	}
	return tx.Commit()
}

func syncCategoryListsTx(tx *sqlTx, catID string, urls []string, enabled bool) error {
	want := make(map[string]bool, len(urls))
	for _, u := range urls {
		want[u] = true
		// If the user previously added the exact same URL manually, don't overwrite its category;
		// only manage rows owned by this category or newly inserted ones.
		if _, err := tx.Exec(`INSERT INTO lists(url,enabled,category) VALUES(?,?,?)
			ON CONFLICT(url) DO UPDATE SET
				enabled=CASE WHEN lists.category=excluded.category THEN excluded.enabled ELSE lists.enabled END,
				error=CASE WHEN lists.category=excluded.category THEN '' ELSE lists.error END`,
			u, b2i(enabled), catID); err != nil {
			return err
		}
	}
	// Remove obsolete feed rows that used to belong to this category.
	rows, err := tx.Query(`SELECT id, url FROM lists WHERE category=?`, catID)
	if err != nil {
		return err
	}
	var drop []int64
	for rows.Next() {
		var id int64
		var u string
		if err := rows.Scan(&id, &u); err != nil {
			rows.Close()
			return err
		}
		if !want[u] {
			drop = append(drop, id)
		}
	}
	rows.Close()
	for _, id := range drop {
		if _, err := tx.Exec(`DELETE FROM lists WHERE id=?`, id); err != nil {
			return err
		}
	}
	return nil
}

// ---- settings ----

func (s *Store) Setting(k string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT v FROM settings WHERE k=?`, k).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}
func (s *Store) SetSetting(k, v string) error {
	_, err := s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}
func (s *Store) DeleteSetting(k string) error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE k=?`, k)
	return err
}

// Upstreams returns the user-configured ordered list of custom upstream DNS servers
// saved in settings. ok is false when no custom override has been saved yet.
func (s *Store) Upstreams() (ups []string, ok bool, err error) {
	raw, err := s.Setting("upstreams")
	if err != nil || raw == "" {
		return nil, false, err
	}
	if err := json.Unmarshal([]byte(raw), &ups); err != nil {
		return nil, false, err
	}
	if ups == nil {
		ups = []string{}
	}
	return ups, true, nil
}

// SetUpstreams persists the ordered list of custom upstream DNS servers.
func (s *Store) SetUpstreams(ups []string) error {
	if ups == nil {
		ups = []string{}
	}
	b, err := json.Marshal(ups)
	if err != nil {
		return err
	}
	return s.SetSetting("upstreams", string(b))
}

// ClearUpstreams removes the saved upstream override so startup defaults apply again.
func (s *Store) ClearUpstreams() error {
	return s.DeleteSetting("upstreams")
}

// QueryFilter narrows the query log. Restrict limits it to the given client IPs (a client token's own queries).
type QueryFilter struct {
	Restrict bool
	IPs      []string
	Search   string // substring of the domain
	Blocked  *bool
}

const defaultCountCap = 10000

// SetCountCap sets how many matches Page counts for searches and filters before it reports "N+".
func (s *Store) SetCountCap(n int) {
	if n > 0 {
		s.countCap = n
	}
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Page returns one page of the log (newest first) and the number of matching rows.
// With no filter the total is exact and instant (ids are contiguous, see Prune).
// With a search or filter, matches are counted only up to the cap; capped=true then
// means "at least total".
func (s *Store) Page(f QueryFilter, limit, offset int) (rows []model.Query, total int, capped bool, err error) {
	var conds []string
	var args []any
	if f.Restrict {
		if len(f.IPs) == 0 {
			return []model.Query{}, 0, false, nil
		}
		conds = append(conds, "client IN (?"+strings.Repeat(",?", len(f.IPs)-1)+")")
		for _, ip := range f.IPs {
			args = append(args, ip)
		}
	}
	if f.Search != "" {
		conds = append(conds, `domain LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(strings.ToLower(f.Search))+"%")
	}
	if f.Blocked != nil {
		conds = append(conds, "blocked = ?")
		args = append(args, b2i(*f.Blocked))
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	if where == "" {
		if s.Dialect() == DialectPostgres {
			if err = s.readDB().QueryRow(`SELECT COUNT(*) FROM (SELECT 1 FROM queries LIMIT ?) AS sub`, s.countCap+1).Scan(&total); err != nil {
				return
			}
			if total > s.countCap {
				total, capped = s.countCap, true
				var est int64
				if e := s.readDB().QueryRow(`SELECT COALESCE(reltuples::bigint, 0) FROM pg_class WHERE relname = 'queries'`).Scan(&est); e == nil && int(est) > total {
					total = int(est)
				}
			}
		} else {
			var n sql.NullInt64
			if err = s.readDB().QueryRow(`SELECT MAX(id)-MIN(id)+1 FROM queries`).Scan(&n); err != nil {
				return
			}
			total = int(n.Int64)
		}
	} else {
		if err = s.readDB().QueryRow(`SELECT COUNT(*) FROM (SELECT 1 FROM queries `+where+` LIMIT ?) AS sub`,
			append(append([]any{}, args...), s.countCap+1)...).Scan(&total); err != nil {
			return
		}
		if total > s.countCap {
			total, capped = s.countCap, true
		}
	}
	rows, err = s.recent(where, args, limit, offset)
	return
}
