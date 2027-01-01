package store

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

// Gravity is the blocklist domain table, kept in its own SQLite file so a big
// list reload (one long write transaction) can never block the query-log writer.
// The data is rebuildable from the cached list files, hence synchronous=OFF.
// An immutable in-memory Bloom filter sits in front of SQLite so 99%+ of
// non-blocked domain lookups return false in nanoseconds without touching disk.
type Gravity struct {
	db          *sql.DB
	bloom       atomic.Pointer[bloomFilter]
	bloomSkips  atomic.Uint64
	bloomChecks atomic.Uint64
}

const gravitySchema = `
CREATE TABLE IF NOT EXISTS gravity(
  domain  TEXT    NOT NULL,
  list_id INTEGER NOT NULL,
  PRIMARY KEY(domain, list_id)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS loaded(
  list_id INTEGER PRIMARY KEY, count INTEGER NOT NULL, updated INTEGER NOT NULL);
`

// GravityConfig tunes SQLite page cache and connection pooling for gravity.db.
// Zero values use built-in defaults (16 MiB cache, 4 max open / 2 max idle conns).
type GravityConfig struct {
	CacheMB      int
	MaxOpenConns int
	MaxIdleConns int
}

func OpenGravity(dir string) (*Gravity, error) {
	return OpenGravityWithConfig(dir, GravityConfig{})
}

func OpenGravityWithConfig(dir string, cfg GravityConfig) (*Gravity, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	cacheMB := cfg.CacheMB
	if cacheMB <= 0 {
		cacheMB = 16
	}
	maxOpen := cfg.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 4
	}
	maxIdle := cfg.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = 2
	}
	if maxIdle > maxOpen {
		maxIdle = maxOpen
	}
	dsn := fmt.Sprintf(
		"file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(30000)&_pragma=cache_size(%d)&_pragma=temp_store(MEMORY)",
		filepath.Join(dir, "gravity.db"), -cacheMB*1024,
	)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	if _, err := db.Exec(gravitySchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Flush schema creation out of WAL into the main db file immediately so all
	// pooled reader connections see the tables even across concurrent Replace().
	_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	g := &Gravity{db: db}
	g.rebuildBloom()
	return g, nil
}

func (g *Gravity) ensureSchema() {
	if _, err := g.db.Exec(gravitySchema); err != nil {
		log.Printf("gravity ensure schema: %v", err)
	}
}

// rebuildBloom constructs a fresh immutable Bloom filter from all domains currently
// in gravity and atomically swaps it in. If the scan fails, bloom is set to nil so
// lookups fail-safe by querying SQLite directly.
func (g *Gravity) rebuildBloom() {
	var approx int
	_ = g.db.QueryRow(`SELECT COALESCE(SUM(count), 0) FROM loaded`).Scan(&approx)
	if approx == 0 {
		_ = g.db.QueryRow(`SELECT COUNT(*) FROM gravity`).Scan(&approx)
	}
	if approx == 0 {
		g.bloom.Store(newBloomFilter(0))
		return
	}
	bf := newBloomFilter(approx)
	rows, err := g.db.Query(`SELECT DISTINCT domain FROM gravity`)
	if err != nil {
		log.Printf("gravity bloom rebuild: %v", err)
		g.bloom.Store(nil)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			log.Printf("gravity bloom scan: %v", err)
			g.bloom.Store(nil)
			return
		}
		bf.Add(d)
	}
	if err := rows.Err(); err != nil {
		log.Printf("gravity bloom rows: %v", err)
		g.bloom.Store(nil)
		return
	}
	g.bloom.Store(bf)
}

// BloomStats returns (skips, checks) counters for observability/metrics.
func (g *Gravity) BloomStats() (skips, checks uint64) {
	return g.bloomSkips.Load(), g.bloomChecks.Load()
}

func (g *Gravity) Close() error { return g.db.Close() }

// Replace atomically swaps all rows of one list. Readers keep seeing the old
// rows until the transaction commits (WAL snapshot).
func (g *Gravity) Replace(listID int64, domains map[string]struct{}) error {
	tx, err := g.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM gravity WHERE list_id=?`, listID); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO gravity(domain,list_id) VALUES(?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for d := range domains {
		if _, err := stmt.Exec(d, listID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO loaded(list_id,count,updated) VALUES(?,?,?)
		ON CONFLICT(list_id) DO UPDATE SET count=excluded.count, updated=excluded.updated`,
		listID, len(domains), time.Now().Unix()); err != nil {
		return err
	}
	g.bloom.Store(nil) // bypass stale bloom across commit + rebuild window (zero false negatives)
	if err := tx.Commit(); err != nil {
		g.rebuildBloom()
		return err
	}
	g.rebuildBloom()
	return nil
}

func (g *Gravity) Remove(listID int64) error {
	tx, err := g.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM gravity WHERE list_id=?`, listID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM loaded WHERE list_id=?`, listID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	g.rebuildBloom()
	return nil
}

// Loaded returns list id -> number of domains currently stored for it.
func (g *Gravity) Loaded() (map[int64]int, error) {
	rows, err := g.db.Query(`SELECT list_id, count FROM loaded`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// filterBloom narrows names to those that may exist in gravity.
// Returns (candidates, hitAny). When bloom is nil, returns all names untouched.
func (g *Gravity) filterBloom(names []string) ([]string, bool) {
	bf := g.bloom.Load()
	if bf == nil {
		return names, true
	}
	g.bloomChecks.Add(1)
	var out []string
	for _, n := range names {
		if bf.MayContain(n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		g.bloomSkips.Add(1)
		return nil, false
	}
	return out, true
}

// Has reports whether any of names is on a loaded list. Fails open (false) on
// database errors so DNS keeps working.
func (g *Gravity) Has(names []string) bool {
	if len(names) == 0 {
		return false
	}
	candidates, ok := g.filterBloom(names)
	if !ok {
		return false
	}
	q := `SELECT 1 FROM gravity WHERE domain IN (?` + strings.Repeat(",?", len(candidates)-1) + `) LIMIT 1`
	args := make([]any, len(candidates))
	for i, n := range candidates {
		args[i] = n
	}
	var one int
	err := g.db.QueryRow(q, args...).Scan(&one)
	if err != nil && strings.Contains(err.Error(), "no such table") {
		g.ensureSchema()
		err = g.db.QueryRow(q, args...).Scan(&one)
	}
	switch err {
	case nil:
		return true
	case sql.ErrNoRows:
		return false
	default:
		log.Printf("gravity lookup: %v", err)
		return false
	}
}

// HasIn reports whether any of names appears on one of the given listIDs.
// Uses the PRIMARY KEY(domain, list_id) WITHOUT ROWID index directly.
func (g *Gravity) HasIn(names []string, listIDs []int64) bool {
	if len(names) == 0 || len(listIDs) == 0 {
		return false
	}
	candidates, ok := g.filterBloom(names)
	if !ok {
		return false
	}
	q := `SELECT 1 FROM gravity WHERE domain IN (?` + strings.Repeat(",?", len(candidates)-1) +
		`) AND list_id IN (?` + strings.Repeat(",?", len(listIDs)-1) + `) LIMIT 1`
	args := make([]any, 0, len(candidates)+len(listIDs))
	for _, n := range candidates {
		args = append(args, n)
	}
	for _, id := range listIDs {
		args = append(args, id)
	}
	var one int
	err := g.db.QueryRow(q, args...).Scan(&one)
	if err != nil && strings.Contains(err.Error(), "no such table") {
		g.ensureSchema()
		err = g.db.QueryRow(q, args...).Scan(&one)
	}
	switch err {
	case nil:
		return true
	case sql.ErrNoRows:
		return false
	default:
		log.Printf("gravity scoped lookup: %v", err)
		return false
	}
}

// GravityMatch identifies a domain suffix found in a loaded blocklist/category feed.
type GravityMatch struct {
	Domain string `json:"domain"`
	ListID int64  `json:"list_id"`
}

// FindMatches returns every (domain, list_id) pair in gravity matching any of names.
// Used by the Domain Debugger to report exact blocklists and categories.
func (g *Gravity) FindMatches(names []string) ([]GravityMatch, error) {
	if len(names) == 0 {
		return nil, nil
	}
	candidates, ok := g.filterBloom(names)
	if !ok {
		return nil, nil
	}
	q := `SELECT domain, list_id FROM gravity WHERE domain IN (?` +
		strings.Repeat(",?", len(candidates)-1) + `) ORDER BY list_id, domain`
	args := make([]any, len(candidates))
	for i, n := range candidates {
		args[i] = n
	}
	rows, err := g.db.Query(q, args...)
	if err != nil && strings.Contains(err.Error(), "no such table") {
		g.ensureSchema()
		rows, err = g.db.Query(q, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GravityMatch
	for rows.Next() {
		var m GravityMatch
		if err := rows.Scan(&m.Domain, &m.ListID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
