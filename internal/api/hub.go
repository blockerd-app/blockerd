package api

import (
	"sync"

	"github.com/blockerd-app/blockerd/internal/model"
)

// Hub fans live queries out to SSE subscribers; slow clients drop events.
type Hub struct {
	mu   sync.Mutex
	subs map[chan model.Query]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan model.Query]struct{}{}} }

func (h *Hub) Publish(q model.Query) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- q:
		default:
		}
	}
}

func (h *Hub) Subscribe() (<-chan model.Query, func()) {
	c := make(chan model.Query, 64)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	return c, func() {
		h.mu.Lock()
		delete(h.subs, c)
		h.mu.Unlock()
	}
}
