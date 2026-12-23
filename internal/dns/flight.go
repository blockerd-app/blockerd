package dns

import "sync"

const flightShards = 64

type flightCall[T any] struct {
	wg  sync.WaitGroup
	val T
}

type flightShard[T any] struct {
	mu sync.Mutex
	m  map[string]*flightCall[T]
}

// flightGroup coalesces concurrent identical work (e.g. cold DNS cache misses)
// across 64 lock-striped shards so only one upstream lookup runs per in-flight
// key while other callers wait and share the result without global lock contention.
type flightGroup[T any] struct {
	shards [flightShards]flightShard[T]
}

// Do executes fn once for key while concurrent callers with the same key wait
// for the first call's result. shared is true for callers that waited on an
// already in-flight execution.
func (g *flightGroup[T]) Do(key string, fn func() T) (val T, shared bool) {
	s := &g.shards[cacheShardIdx(key)&(flightShards-1)]
	s.mu.Lock()
	if s.m == nil {
		s.m = make(map[string]*flightCall[T])
	}
	if c, ok := s.m[key]; ok {
		s.mu.Unlock()
		c.wg.Wait()
		return c.val, true
	}
	c := &flightCall[T]{}
	c.wg.Add(1)
	s.m[key] = c
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.m, key)
		s.mu.Unlock()
		c.wg.Done()
	}()

	c.val = fn()
	return c.val, false
}
