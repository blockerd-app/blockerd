package store

import (
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

func TestTopAndClientStats(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// One client with two IPs, one unregistered device.
	id, _ := s.ClientForIP("10.0.0.2")
	if err := s.RenameClient(id, "macbook"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddClientIP(id, "10.0.0.9"); err != nil {
		t.Fatal(err)
	}
	var qs []model.Query
	add := func(domain, ip string, blocked bool, n int) {
		for i := 0; i < n; i++ {
			qs = append(qs, model.Query{Time: time.Now(), Domain: domain, Client: ip, Blocked: blocked})
		}
	}
	add("ads.net", "10.0.0.2", true, 2)
	add("ads.net", "10.0.0.9", true, 1)
	add("news.org", "10.0.0.2", false, 3)
	add("news.org", "10.0.0.3", false, 4)
	add("ads.net", "10.0.0.3", true, 1)
	if err := s.InsertQueries(qs); err != nil {
		t.Fatal(err)
	}
	since := time.Now().Add(-time.Hour).UnixMilli()

	top := func(status string) []DomainCount {
		r, err := s.Top(since, status, 10)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := top("all"); len(r) != 2 || r[0].Domain != "news.org" || r[0].Count != 7 || r[1].Count != 4 {
		t.Errorf("all: %+v", r)
	}
	if r := top("blocked"); len(r) != 1 || r[0].Domain != "ads.net" || r[0].Count != 4 {
		t.Errorf("blocked: %+v", r)
	}
	if r := top("allowed"); len(r) != 1 || r[0].Domain != "news.org" || r[0].Count != 7 {
		t.Errorf("allowed: %+v", r)
	}

	stats, err := s.ClientStats(since, 10)
	if err != nil || len(stats) != 2 {
		t.Fatalf("stats: %+v %v", stats, err)
	}
	if m := stats[0]; m.Name != "macbook" || m.Total != 6 || m.Blocked != 3 || m.Allowed != 3 { // both IPs together
		t.Errorf("macbook: %+v", m)
	}
	if o := stats[1]; o.Name != "10.0.0.3" || o.Total != 5 || o.Blocked != 1 || o.Allowed != 4 {
		t.Errorf("other: %+v", o)
	}
}
