package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

func seed(t *testing.T, s *Store, n int, age time.Duration, prefix string) {
	t.Helper()
	var qs []model.Query
	for i := 0; i < n; i++ {
		qs = append(qs, model.Query{Time: time.Now().Add(-age).Add(time.Duration(i) * time.Millisecond),
			Domain: fmt.Sprintf("%s%d.example.com", prefix, i), Client: "10.0.0.2", Blocked: i%5 == 0})
	}
	if err := s.InsertQueries(qs); err != nil {
		t.Fatal(err)
	}
}

func TestQueryPage(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seed(t, s, 250, 0, "host")
	if err := s.InsertQueries([]model.Query{{Time: time.Now().Add(time.Second), Domain: "other.net", Client: "10.0.0.3"}}); err != nil {
		t.Fatal(err)
	}

	rows, total, capped, err := s.Page(QueryFilter{}, 100, 0)
	if err != nil || len(rows) != 100 || total != 251 || capped {
		t.Fatalf("page 1: %d rows, total %d, capped %v, %v", len(rows), total, capped, err)
	}
	if rows[0].Domain != "other.net" {
		t.Errorf("newest first, got %s", rows[0].Domain)
	}
	if rows, _, _, _ = s.Page(QueryFilter{}, 100, 200); len(rows) != 51 {
		t.Errorf("last page has %d rows", len(rows))
	}
	if rows, total, _, _ = s.Page(QueryFilter{Search: "HOST1"}, 100, 0); total != 111 || len(rows) != 100 {
		t.Errorf("search: total %d rows %d", total, len(rows))
	}
	yes := true
	if _, total, _, _ = s.Page(QueryFilter{Blocked: &yes}, 100, 0); total != 50 {
		t.Errorf("blocked total %d", total)
	}
	if rows, total, _, _ = s.Page(QueryFilter{Restrict: true, IPs: []string{"10.0.0.3"}}, 100, 0); total != 1 || rows[0].Domain != "other.net" {
		t.Errorf("client restriction: %d %v", total, rows)
	}
	if _, total, _, _ = s.Page(QueryFilter{Restrict: true}, 100, 0); total != 0 {
		t.Error("a client with no IPs must see nothing")
	}
	if _, total, _, _ = s.Page(QueryFilter{Search: "100%"}, 100, 0); total != 0 {
		t.Error("LIKE wildcards in the search must be escaped")
	}
}

func TestCountCapAndExactTotals(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seed(t, s, 30, 40*24*time.Hour, "old")
	seed(t, s, 120, 0, "new")

	s.SetCountCap(50)
	if _, total, capped, _ := s.Page(QueryFilter{Search: "example"}, 100, 0); total != 50 || !capped {
		t.Errorf("filtered count must stop at the cap: total %d capped %v", total, capped)
	}
	if rows, _, _, _ := s.Page(QueryFilter{Search: "example"}, 100, 100); len(rows) != 50 {
		t.Errorf("paging past the cap must still work, got %d rows", len(rows))
	}
	if _, total, capped, _ := s.Page(QueryFilter{}, 100, 0); total != 150 || capped {
		t.Errorf("unfiltered total is exact and never capped: %d %v", total, capped)
	}

	if err := s.Prune(30 * 24 * time.Hour); err != nil { // removes the 30 old rows from the oldest end
		t.Fatal(err)
	}
	if _, total, _, _ := s.Page(QueryFilter{}, 100, 0); total != 120 {
		t.Errorf("exact total after prune: %d, want 120", total)
	}
	if _, total, _, _ := s.Page(QueryFilter{}, 100, 0); total != 120 {
		t.Error("count must stay exact")
	}
	if rows, _, _, _ := s.Page(QueryFilter{}, 100, 100); len(rows) != 20 {
		t.Errorf("last page after prune has %d rows", len(rows))
	}

	// PruneBefore with a cutoff 10 days ago deletes nothing (all 120 remaining rows are recent)
	if n, err := s.PruneBefore(time.Now().Add(-10 * 24 * time.Hour).UnixMilli()); err != nil || n != 0 {
		t.Errorf("PruneBefore recent = (%d, %v), want (0, nil)", n, err)
	}
	// ClearQueries deletes all remaining rows and keeps Page count accurate (0)
	if n, err := s.ClearQueries(); err != nil || n != 120 {
		t.Errorf("ClearQueries = (%d, %v), want (120, nil)", n, err)
	}
	if _, total, _, _ := s.Page(QueryFilter{}, 100, 0); total != 0 {
		t.Errorf("total after ClearQueries = %d, want 0", total)
	}
	// RetainDays default & persistence
	if got := s.RetainDays(30); got != 30 {
		t.Errorf("RetainDays default = %d, want 30", got)
	}
	if err := s.SetRetainDays(0); err == nil {
		t.Error("expected error for retain_days=0")
	}
	if err := s.SetRetainDays(7); err != nil {
		t.Fatalf("SetRetainDays(7): %v", err)
	}
	if got := s.RetainDays(30); got != 7 {
		t.Errorf("RetainDays saved = %d, want 7", got)
	}
}

func TestUpstreamRecordedAndMigrated(t *testing.T) {
	dir := t.TempDir()
	// Create a legacy database whose queries table has no upstream column.
	rawDB, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "blocker.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawDB.Exec(`
CREATE TABLE queries(
  id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, domain TEXT NOT NULL, qtype TEXT,
  client TEXT, blocked INTEGER NOT NULL, cached INTEGER NOT NULL, ms REAL);
INSERT INTO queries(ts,domain,qtype,client,blocked,cached,ms) VALUES(1000,'legacy.example.com','A','10.0.0.1',0,0,12.5);
`)
	rawDB.Close()
	if err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open legacy db: %v", err)
	}
	defer s.Close()

	if err := s.InsertQueries([]model.Query{
		{Time: time.UnixMilli(2000), Domain: "corp.internal", QType: "A", Client: "10.0.0.2", Upstream: "10.9.9.9:53 (domain)", Millis: 4.2},
		{Time: time.UnixMilli(3000), Domain: "ads.example.com", QType: "A", Client: "10.0.0.2", Blocked: true, Millis: 0.1},
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := s.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3", len(rows))
	}
	if rows[0].Domain != "ads.example.com" || rows[0].Upstream != "" {
		t.Errorf("blocked row: %+v", rows[0])
	}
	if rows[1].Domain != "corp.internal" || rows[1].Upstream != "10.9.9.9:53 (domain)" {
		t.Errorf("forwarded row: %+v", rows[1])
	}
	if rows[2].Domain != "legacy.example.com" || rows[2].Upstream != "" {
		t.Errorf("legacy row: %+v", rows[2])
	}
}
