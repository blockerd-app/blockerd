package dns

import (
	"log"
	"sync"
	"sync/atomic"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/model"
)

// Job represents an asynchronous task offloaded from the DNS query path.
type Job interface {
	Run()
}

// CacheWriteJob writes a resolved DNS response into the cache asynchronously.
type CacheWriteJob struct {
	Cache *Cache
	Key   string
	Msg   *mdns.Msg
}

func (j *CacheWriteJob) Run() {
	if j.Cache != nil && j.Msg != nil {
		j.Cache.Put(j.Key, j.Msg)
	}
}

// LogWriteJob records query events to the database/logger and handles slow query reporting.
type LogWriteJob struct {
	Query   model.Query
	SlowMs  int
	Via     string
	OnQuery func(model.Query)
}

func (j *LogWriteJob) Run() {
	if j.SlowMs > 0 && j.Query.Millis >= float64(j.SlowMs) {
		log.Printf("slow query: %s %s took %.0f ms (%s)", j.Query.QType, j.Query.Domain, j.Query.Millis, j.Via)
	}
	if j.OnQuery != nil {
		j.OnQuery(j.Query)
	}
}

// FuncJob wraps an arbitrary function as a Job.
type FuncJob func()

func (f FuncJob) Run() {
	f()
}

// WorkerPool processes asynchronous DNS post-query tasks (cache writes, db log writes).
type WorkerPool struct {
	jobs    chan Job
	wg      sync.WaitGroup
	workers int
	closed  atomic.Bool
	dropped atomic.Uint64
}

// NewWorkerPool creates and starts a worker pool with the specified number of worker goroutines
// and queue buffer size.
func NewWorkerPool(workers, queueSize int) *WorkerPool {
	if workers <= 0 {
		workers = 4
	}
	if queueSize <= 0 {
		queueSize = 8192
	}
	p := &WorkerPool{
		jobs:    make(chan Job, queueSize),
		workers: workers,
	}
	p.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go p.workerLoop()
	}
	return p
}

func (p *WorkerPool) workerLoop() {
	defer p.wg.Done()
	for job := range p.jobs {
		job.Run()
	}
}

// Submit enqueues a job without blocking the caller.
// If the worker pool is saturated or closed, it returns false and increments the dropped counter.
func (p *WorkerPool) Submit(job Job) bool {
	if p == nil || p.closed.Load() {
		return false
	}
	select {
	case p.jobs <- job:
		return true
	default:
		p.dropped.Add(1)
		return false
	}
}

// Close stops accepting new jobs, drains the remaining jobs in the queue,
// and waits for all worker goroutines to exit.
func (p *WorkerPool) Close() {
	if p == nil {
		return
	}
	if p.closed.CompareAndSwap(false, true) {
		close(p.jobs)
		p.wg.Wait()
	}
}

// Dropped returns the total number of jobs dropped due to queue saturation.
func (p *WorkerPool) Dropped() uint64 {
	if p == nil {
		return 0
	}
	return p.dropped.Load()
}

// QueueLen returns the current number of queued jobs waiting to be processed.
func (p *WorkerPool) QueueLen() int {
	if p == nil {
		return 0
	}
	return len(p.jobs)
}
