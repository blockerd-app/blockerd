package store

import (
	"context"
	"database/sql"
	"net/url"
	"strconv"
	"strings"
)

// Dialect identifies the active SQL backend.
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
)

// Config controls how Store connects to its backing database.
// When DBURL is empty, BlockerD uses zero-config embedded SQLite in DataDir.
// When DBURL starts with postgres:// or postgresql://, BlockerD connects to PostgreSQL.
type Config struct {
	DataDir  string
	DBURL    string
	MaxConns int
	NodeID   string

	// Optional SQLite memory tuning (0 values keep built-in defaults).
	SQLiteWriterCacheMB int  // per-writer SQLite page cache in MiB (default 32)
	SQLiteReaderCacheMB int  // per-reader SQLite page cache in MiB (default 32)
	SQLiteMmapMB        int  // SQLite mmap_size in MiB when SQLiteDisableMmap is false (default 128)
	SQLiteDisableMmap   bool // if true, sets PRAGMA mmap_size=0 (lowest RSS)
	SQLiteMaxReaders    int  // concurrent read-only SQLite connections (default max(NumCPU, 4))
}

// RedactDSN masks credentials in a database URL before logging or displaying it.
func RedactDSN(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "<redacted-dsn>"
	}
	if u.User != nil {
		if _, hasPass := u.User.Password(); hasPass {
			u.User = url.UserPassword(u.User.Username(), "***")
		}
	}
	return u.String()
}

// rebind translates SQLite-style '?' positional placeholders into PostgreSQL
// '$1, $2, ...' placeholders while ignoring '?' inside quoted literals or comments.
func rebind(d Dialect, q string) string {
	if d != DialectPostgres || !strings.Contains(q, "?") {
		return q
	}
	var b strings.Builder
	b.Grow(len(q) + 16)
	arg := 1
	inSingle := false
	inDouble := false
	inLineComment := false
	for i := 0; i < len(q); i++ {
		c := q[i]
		if inLineComment {
			b.WriteByte(c)
			if c == '\n' {
				inLineComment = false
			}
			continue
		}
		if !inSingle && !inDouble && c == '-' && i+1 < len(q) && q[i+1] == '-' {
			inLineComment = true
			b.WriteByte(c)
			continue
		}
		if c == '\'' && !inDouble {
			b.WriteByte(c)
			if inSingle && i+1 < len(q) && q[i+1] == '\'' {
				i++
				b.WriteByte(q[i])
				continue
			}
			inSingle = !inSingle
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			b.WriteByte(c)
			continue
		}
		if c == '?' && !inSingle && !inDouble {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(arg))
			arg++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// sqlDB wraps *sql.DB to transparently rebind placeholders for PostgreSQL.
type sqlDB struct {
	raw     *sql.DB
	dialect Dialect
}

func wrapDB(db *sql.DB, d Dialect) *sqlDB {
	if db == nil {
		return nil
	}
	return &sqlDB{raw: db, dialect: d}
}

func (d *sqlDB) Raw() *sql.DB { return d.raw }

func (d *sqlDB) Close() error { return d.raw.Close() }

func (d *sqlDB) PingContext(ctx context.Context) error { return d.raw.PingContext(ctx) }

func (d *sqlDB) Exec(q string, args ...any) (sql.Result, error) {
	return d.raw.Exec(rebind(d.dialect, q), args...)
}

func (d *sqlDB) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return d.raw.ExecContext(ctx, rebind(d.dialect, q), args...)
}

func (d *sqlDB) Query(q string, args ...any) (*sql.Rows, error) {
	return d.raw.Query(rebind(d.dialect, q), args...)
}

func (d *sqlDB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return d.raw.QueryContext(ctx, rebind(d.dialect, q), args...)
}

func (d *sqlDB) QueryRow(q string, args ...any) *sql.Row {
	return d.raw.QueryRow(rebind(d.dialect, q), args...)
}

func (d *sqlDB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	return d.raw.QueryRowContext(ctx, rebind(d.dialect, q), args...)
}

func (d *sqlDB) Begin() (*sqlTx, error) {
	tx, err := d.raw.Begin()
	if err != nil {
		return nil, err
	}
	return &sqlTx{raw: tx, dialect: d.dialect}, nil
}

// sqlTx wraps *sql.Tx to transparently rebind placeholders for PostgreSQL.
type sqlTx struct {
	raw     *sql.Tx
	dialect Dialect
}

func (t *sqlTx) Commit() error   { return t.raw.Commit() }
func (t *sqlTx) Rollback() error { return t.raw.Rollback() }

func (t *sqlTx) Exec(q string, args ...any) (sql.Result, error) {
	return t.raw.Exec(rebind(t.dialect, q), args...)
}

func (t *sqlTx) Query(q string, args ...any) (*sql.Rows, error) {
	return t.raw.Query(rebind(t.dialect, q), args...)
}

func (t *sqlTx) QueryRow(q string, args ...any) *sql.Row {
	return t.raw.QueryRow(rebind(t.dialect, q), args...)
}

func (t *sqlTx) Prepare(q string) (*sql.Stmt, error) {
	return t.raw.Prepare(rebind(t.dialect, q))
}
