package dns

import (
	"sync"
	"sync/atomic"
	"time"

	mdns "github.com/miekg/dns"
)

const (
	udpPoolMaxPerHost = 64
	udpPoolIdleTTL    = 30 * time.Second
)

type pooledUDPConn struct {
	conn     *mdns.Conn
	lastUsed time.Time
}

// udpPool reuses connected UDP sockets per upstream resolver address, avoiding
// per-query ephemeral socket open/close syscalls and port exhaustion under load.
// Any socket that errors or times out is immediately closed and never returned to
// the pool so late packets can never pollute a subsequent query.
type udpPool struct {
	pools  sync.Map // addr (string) -> chan *pooledUDPConn
	closed atomic.Bool
}

func (p *udpPool) bucket(addr string) chan *pooledUDPConn {
	if v, ok := p.pools.Load(addr); ok {
		return v.(chan *pooledUDPConn)
	}
	ch := make(chan *pooledUDPConn, udpPoolMaxPerHost)
	actual, _ := p.pools.LoadOrStore(addr, ch)
	return actual.(chan *pooledUDPConn)
}

func (p *udpPool) get(addr string) *pooledUDPConn {
	if p.closed.Load() {
		return nil
	}
	ch := p.bucket(addr)
	now := time.Now()
	for {
		select {
		case pc := <-ch:
			if now.Sub(pc.lastUsed) <= udpPoolIdleTTL {
				return pc
			}
			_ = pc.conn.Close()
		default:
			return nil
		}
	}
}

func (p *udpPool) put(addr string, pc *pooledUDPConn) {
	if pc == nil || pc.conn == nil {
		return
	}
	if p.closed.Load() {
		_ = pc.conn.Close()
		return
	}
	pc.lastUsed = time.Now()
	ch := p.bucket(addr)
	select {
	case ch <- pc:
	default:
		_ = pc.conn.Close()
	}
}

func (p *udpPool) exchange(r *mdns.Msg, addr string, timeout time.Duration) (*mdns.Msg, error) {
	c := &mdns.Client{Net: "udp", Timeout: timeout}
	pc := p.get(addr)
	reused := pc != nil
	if pc == nil {
		conn, err := c.Dial(addr)
		if err != nil {
			return nil, err
		}
		pc = &pooledUDPConn{conn: conn}
	}

	resp, _, err := c.ExchangeWithConn(r, pc.conn)
	if err != nil {
		_ = pc.conn.Close()
		// If a stale pooled socket failed (e.g. network change), retry once on a fresh socket.
		if reused {
			conn, derr := c.Dial(addr)
			if derr != nil {
				return nil, derr
			}
			resp, _, err = c.ExchangeWithConn(r, conn)
			if err != nil {
				_ = conn.Close()
				return nil, err
			}
			p.put(addr, &pooledUDPConn{conn: conn})
			return resp, nil
		}
		return nil, err
	}
	p.put(addr, pc)
	return resp, nil
}

// Close closes all currently idle pooled sockets.
func (p *udpPool) Close() {
	if !p.closed.CompareAndSwap(false, true) {
		return
	}
	p.pools.Range(func(k, v any) bool {
		ch := v.(chan *pooledUDPConn)
		for {
			select {
			case pc := <-ch:
				_ = pc.conn.Close()
			default:
				p.pools.Delete(k)
				return true
			}
		}
	})
}
