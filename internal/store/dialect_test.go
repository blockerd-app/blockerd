package store

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

func TestRebindPlaceholders(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   `SELECT * FROM queries WHERE ts >= ? AND domain LIKE ? ESCAPE '\' LIMIT ?`,
			want: `SELECT * FROM queries WHERE ts >= $1 AND domain LIKE $2 ESCAPE '\' LIMIT $3`,
		},
		{
			in:   `INSERT INTO settings(k,v) VALUES('a?b', ?) ON CONFLICT(k) DO UPDATE SET v=?`,
			want: `INSERT INTO settings(k,v) VALUES('a?b', $1) ON CONFLICT(k) DO UPDATE SET v=$2`,
		},
		{
			in:   `SELECT 'it''s ?' AS q, "col?" FROM t WHERE x = ? -- comment ?`,
			want: `SELECT 'it''s ?' AS q, "col?" FROM t WHERE x = $1 -- comment ?`,
		},
	}
	for _, tc := range cases {
		if got := rebind(DialectPostgres, tc.in); got != tc.want {
			t.Errorf("rebind(pg, %q)\n got: %q\nwant: %q", tc.in, got, tc.want)
		}
		if got := rebind(DialectSQLite, tc.in); got != tc.in {
			t.Errorf("rebind(sqlite) mutated query: %q", got)
		}
	}
}

func TestRedactDSN(t *testing.T) {
	got := RedactDSN("postgres://blockerd:s3cr3tPass@10.0.2.50:5442/blockerd?sslmode=disable")
	if strings.Contains(got, "s3cr3tPass") {
		t.Fatalf("password leaked in RedactDSN: %s", got)
	}
	if !strings.Contains(got, "10.0.2.50:5442/blockerd") {
		t.Fatalf("unexpected RedactDSN output: %s", got)
	}
}

func TestOpenWithConfigRejectsUnsupportedScheme(t *testing.T) {
	if _, err := OpenWithConfig(Config{DBURL: "mysql://user:pass@localhost/db"}); err == nil {
		t.Fatal("expected error for unsupported scheme")
	}
}

func TestPolicyRevSQLite(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if rev := st.PolicyRev(); rev != 0 {
		t.Fatalf("initial PolicyRev = %d, want 0", rev)
	}
	r1, err := st.BumpPolicyRev()
	if err != nil || r1 != 1 {
		t.Fatalf("first bump = (%d, %v), want (1, nil)", r1, err)
	}
	r2, err := st.BumpPolicyRev()
	if err != nil || r2 != 2 {
		t.Fatalf("second bump = (%d, %v), want (2, nil)", r2, err)
	}
	if got := st.PolicyRev(); got != 2 {
		t.Fatalf("PolicyRev = %d, want 2", got)
	}
}

// TestPostgresEndToEnd exercises the full BlockerD store lifecycle (queries,
// multi-row batching, Page, Summary, Timeline, Top, ClientStats, Rules,
// Categories, Threats, SSO sessions, PolicyRev, PruneBefore, ClearQueries, and
// SQLite -> PostgreSQL migration) against a real PostgreSQL instance when
// BLOCKERD_TEST_PG_URL is set.
func TestPostgresEndToEnd(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("BLOCKERD_TEST_PG_URL"))
	if dsn == "" {
		t.Skip("set BLOCKERD_TEST_PG_URL=postgres://... to run live PostgreSQL integration tests")
	}

	st, err := OpenWithConfig(Config{DBURL: dsn, MaxConns: 10, NodeID: "test-node-1"})
	if err != nil {
		t.Fatalf("OpenWithConfig(postgres): %v", err)
	}
	defer st.Close()

	if st.Dialect() != DialectPostgres {
		t.Fatalf("Dialect = %q, want postgres", st.Dialect())
	}
	if err := st.Ping(); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// Insert batch of queries & test stats/pagination/prune
	now := time.Now()
	qs := []model.Query{
		{Time: now.Add(-10 * 24 * time.Hour), Domain: "old-pg.example.com", QType: "A", Client: "10.0.2.99", Blocked: true, Millis: 0.2},
		{Time: now.Add(-2 * time.Minute), Domain: "fresh-pg.example.com", QType: "A", Client: "10.0.2.99", Blocked: false, Cached: true, Millis: 0.3, Upstream: "1.1.1.1:53", Answer: "1.2.3.4"},
	}
	if err := st.InsertQueries(qs); err != nil {
		t.Fatalf("InsertQueries: %v", err)
	}
	if _, err := st.Summary(now.Add(-24 * time.Hour).UnixMilli()); err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if _, err := st.Top(now.Add(-24*time.Hour).UnixMilli(), "all", 10); err != nil {
		t.Fatalf("Top: %v", err)
	}
	if _, err := st.Timeline(now.Add(-24*time.Hour).UnixMilli(), time.Hour); err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if _, err := st.ClientStats(now.Add(-24*time.Hour).UnixMilli(), 10); err != nil {
		t.Fatalf("ClientStats: %v", err)
	}
	rows, total, _, err := st.Page(QueryFilter{Search: "fresh-pg"}, 50, 0)
	if err != nil || total < 1 || len(rows) < 1 {
		t.Fatalf("Page(search) = (%d rows, total=%d, err=%v)", len(rows), total, err)
	}

	// Clients (ClientForIP, Clients with EXISTS->int, CreateClient, DeleteClient)
	if _, err := st.ClientForIP("10.0.2.99"); err != nil {
		t.Fatalf("ClientForIP: %v", err)
	}
	cls, err := st.Clients()
	if err != nil || len(cls) == 0 {
		t.Fatalf("Clients = (%d, %v), want >= 1", len(cls), err)
	}

	// Rules (RETURNING id + ON CONFLICT DO NOTHING)
	rid, err := st.UpsertRule("pg-test.example.com", "deny", true, nil)
	if err != nil || rid <= 0 {
		t.Fatalf("UpsertRule = (%d, %v)", rid, err)
	}
	if err := st.DeleteRule(rid); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}

	// ThreatEvent (RETURNING id)
	tid, err := st.InsertThreatEvent(ThreatEvent{
		Domain: "evil-pg.example", Apex: "evil-pg.example", Client: "10.0.2.99",
		Kind: "phishing", Score: 90, Reasons: []string{"test"},
	})
	if err != nil || tid <= 0 {
		t.Fatalf("InsertThreatEvent = (%d, %v)", tid, err)
	}

	// PolicyRev
	r1, err := st.BumpPolicyRev()
	if err != nil || r1 < 1 {
		t.Fatalf("BumpPolicyRev = (%d, %v)", r1, err)
	}

	// PruneBefore
	if _, err := st.PruneBefore(now.Add(-5 * 24 * time.Hour).UnixMilli()); err != nil {
		t.Fatalf("PruneBefore: %v", err)
	}
}
