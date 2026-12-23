package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

func TestBloomFilterAccuracy(t *testing.T) {
	const n = 50_000
	bf := newBloomFilter(n)
	for i := 0; i < n; i++ {
		bf.Add(fmt.Sprintf("ad-%d.tracker.example", i))
	}
	// Zero false negatives allowed
	for i := 0; i < n; i++ {
		d := fmt.Sprintf("ad-%d.tracker.example", i)
		if !bf.MayContain(d) {
			t.Fatalf("false negative for %q", d)
		}
	}
	// False positive rate must stay well under 1.5% (expected ~0.82% at 10 bits/item, k=7)
	fp := 0
	for i := 0; i < n; i++ {
		if bf.MayContain(fmt.Sprintf("clean-%d.service.org", i)) {
			fp++
		}
	}
	rate := float64(fp) * 100 / float64(n)
	if rate > 1.5 {
		t.Fatalf("bloom false positive rate too high: %.2f%% (%d/%d)", rate, fp, n)
	}
}

func TestGravityBloomIntegrationAndReload(t *testing.T) {
	dir := t.TempDir()
	g, err := OpenGravity(dir)
	if err != nil {
		t.Fatal(err)
	}

	domains := make(map[string]struct{}, 2000)
	for i := 0; i < 2000; i++ {
		domains[fmt.Sprintf("ads-%d.example.net", i)] = struct{}{}
	}
	if err := g.Replace(1, domains); err != nil {
		t.Fatal(err)
	}

	// Present domains must match both Has and HasIn
	for i := 0; i < 100; i++ {
		d := fmt.Sprintf("ads-%d.example.net", i)
		if !g.Has([]string{d}) {
			t.Fatalf("expected Has(%q) = true", d)
		}
		if !g.HasIn([]string{d}, []int64{1}) {
			t.Fatalf("expected HasIn(%q, [1]) = true", d)
		}
		if g.HasIn([]string{d}, []int64{99}) {
			t.Fatalf("expected HasIn(%q, [99]) = false", d)
		}
	}

	// Non-blocked domains should almost all skip SQLite via the Bloom filter
	beforeSkips, beforeChecks := g.BloomStats()
	const misses = 2000
	for i := 0; i < misses; i++ {
		d := fmt.Sprintf("safe-%d.company.org", i)
		if g.Has([]string{d, "company.org"}) {
			t.Fatalf("expected Has(%q) = false", d)
		}
	}
	afterSkips, afterChecks := g.BloomStats()
	skipRate := float64(afterSkips-beforeSkips) * 100 / float64(afterChecks-beforeChecks)
	if skipRate < 95.0 {
		t.Fatalf("expected >=95%% SQLite skips via Bloom filter, got %.2f%%", skipRate)
	}

	// Reopening gravity.db must rebuild the Bloom filter cleanly
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	g2, err := OpenGravity(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer g2.Close()
	if !g2.Has([]string{"ads-42.example.net"}) {
		t.Fatal("expected ads-42.example.net to remain blocked after reopen")
	}

	// Removing the list must update the Bloom filter so lookups return false immediately
	if err := g2.Remove(1); err != nil {
		t.Fatal(err)
	}
	if g2.Has([]string{"ads-42.example.net"}) {
		t.Fatal("expected ads-42.example.net to be unblocked after Remove")
	}
}

func TestStoreConcurrentReadWriteWAL(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan model.Query, 4096)
	done := make(chan struct{})
	go func() {
		defer close(done)
		st.RunLogger(ctx, ch)
	}()

	var wg sync.WaitGroup
	// Concurrent writer feed
	wg.Add(1)
	go func() {
		defer wg.Done()
		now := time.Now()
		for i := 0; i < 3000; i++ {
			ch <- model.Query{
				Time:    now,
				Domain:  fmt.Sprintf("host%d.example.com", i%100),
				QType:   "A",
				Client:  fmt.Sprintf("10.0.0.%d", (i%10)+1),
				Blocked: i%4 == 0,
				Cached:  i%2 == 0,
				Millis:  0.4,
			}
		}
	}()

	// Concurrent dashboard readers running against readDB while RunLogger writes
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				if _, err := st.Summary(0); err != nil {
					t.Errorf("Summary failed under concurrent write: %v", err)
				}
				if _, err := st.Recent(25); err != nil {
					t.Errorf("Recent failed under concurrent write: %v", err)
				}
				if _, _, _, err := st.Page(QueryFilter{}, 25, 0); err != nil {
					t.Errorf("Page failed under concurrent write: %v", err)
				}
				if _, err := st.Top(0, "all", 10); err != nil {
					t.Errorf("Top failed under concurrent write: %v", err)
				}
			}
		}()
	}

	wg.Wait()
	cancel()
	<-done

	sum, err := st.Summary(0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 3000 {
		t.Fatalf("expected 3000 logged queries, got %d", sum.Total)
	}
}

func BenchmarkGravity_MissWithBloom(b *testing.B) {
	g, err := OpenGravity(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer g.Close()

	domains := make(map[string]struct{}, 100_000)
	for i := 0; i < 100_000; i++ {
		domains[fmt.Sprintf("ad%d.tracker-net.example", i)] = struct{}{}
	}
	if err := g.Replace(1, domains); err != nil {
		b.Fatal(err)
	}

	names := make([][]string, 256)
	for i := range names {
		names[i] = []string{fmt.Sprintf("sub.random-%d.clean-site.org", i), fmt.Sprintf("random-%d.clean-site.org", i), "clean-site.org"}
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			_ = g.Has(names[i&255])
			i++
		}
	})
	sec := b.Elapsed().Seconds()
	if sec > 0 {
		b.ReportMetric(float64(b.N)/sec, "lookups/s")
	}
}
