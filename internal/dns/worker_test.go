package dns

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/model"
)

func TestWorkerPoolExecution(t *testing.T) {
	pool := NewWorkerPool(4, 100)
	defer pool.Close()

	var count atomic.Int32
	var wg sync.WaitGroup
	const total = 50

	wg.Add(total)
	for i := 0; i < total; i++ {
		ok := pool.Submit(FuncJob(func() {
			count.Add(1)
			wg.Done()
		}))
		if !ok {
			t.Fatalf("failed to submit job %d", i)
		}
	}

	wg.Wait()
	if count.Load() != total {
		t.Fatalf("expected %d executed jobs, got %d", total, count.Load())
	}
}

func TestCacheWriteJob(t *testing.T) {
	pool := NewWorkerPool(2, 50)
	defer pool.Close()

	cache := NewCache(100)
	msg := positive(60)
	key := "example.com|1|1"

	job := &CacheWriteJob{
		Cache: cache,
		Key:   key,
		Msg:   msg,
	}

	if !pool.Submit(job) {
		t.Fatal("failed to submit CacheWriteJob")
	}

	// Wait up to 1s for the async job to execute
	deadline := time.Now().Add(time.Second)
	var cached *mdns.Msg
	for time.Now().Before(deadline) {
		cached, _ = cache.Get(key)
		if cached != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if cached == nil {
		t.Fatal("expected entry to be written to cache by worker")
	}
	if len(cached.Answer) == 0 {
		t.Fatal("expected answer in cached response")
	}
}

func TestLogWriteJob(t *testing.T) {
	pool := NewWorkerPool(2, 50)
	defer pool.Close()

	var receivedQuery model.Query
	var mu sync.Mutex
	done := make(chan struct{})

	job := &LogWriteJob{
		Query: model.Query{
			Domain: "tracker.com",
			QType:  "A",
			Client: "192.168.1.100",
			Blocked: true,
			Millis: 12.5,
		},
		SlowMs: 10,
		Via:    "blocked",
		OnQuery: func(q model.Query) {
			mu.Lock()
			receivedQuery = q
			mu.Unlock()
			close(done)
		},
	}

	if !pool.Submit(job) {
		t.Fatal("failed to submit LogWriteJob")
	}

	select {
	case <-done:
		mu.Lock()
		defer mu.Unlock()
		if receivedQuery.Domain != "tracker.com" || !receivedQuery.Blocked {
			t.Fatalf("unexpected query received: %+v", receivedQuery)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for LogWriteJob to run")
	}
}

func TestWorkerPoolSaturation(t *testing.T) {
	// 1 worker, buffer size 1
	pool := NewWorkerPool(1, 1)

	blocker := make(chan struct{})
	// Block the single worker
	pool.Submit(FuncJob(func() {
		<-blocker
	}))

	// Fill the 1-slot buffer
	pool.Submit(FuncJob(func() {}))

	// Third job should be dropped because worker is busy and queue is full
	ok := pool.Submit(FuncJob(func() {}))
	if ok {
		t.Error("expected job submission to return false when queue is full")
	}

	if pool.Dropped() == 0 {
		t.Error("expected dropped counter to be greater than 0")
	}

	close(blocker)
	pool.Close()
}
