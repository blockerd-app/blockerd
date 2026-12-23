package dns

import (
	"net"
	"sync"
	"sync/atomic"
	"time"

	mdns "github.com/miekg/dns"
)

const (
	udpPoolMaxPerHost        = 64
	udpPoolMaxPerVPNLoopback = 16
	udpPoolIdleTTL           = 30 * time.Second

	// Dedicated outbound source port range (below macOS's 49152..65535 ephemeral range)
	// matching the PF `no rdr` rule so blockerd's own queries to local VPN loopback DNS
	// stubs (e.g. 127.0.0.5:53, 127.0.0.6:53) reach them directly without looping.
	vpnBypassPortStart = 45300
	vpnBypassPortCount = 100
)

var vpnBypassPortCursor atomic.Uint32

func dialDNSConn(network, addr string, timeout time.Duration) (*mdns.Conn, error) {
	if isVPNLoopbackServer(addr) {
		start := int(vpnBypassPortCursor.Add(1) % vpnBypassPortCount)
		for i := 0; i < vpnBypassPortCount; i++ {
			port := vpnBypassPortStart + (start+i)%vpnBypassPortCount
			var laddr net.Addr
			if network == "tcp" {
				laddr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
			} else {
				laddr = &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
			}
			d := &net.Dialer{Timeout: timeout, LocalAddr: laddr}
			raw, err := d.Dial(network, addr)
			if err == nil {
				return &mdns.Conn{Conn: raw, UDPSize: mdns.DefaultMsgSize}, nil
			}
		}
	}
	c := &mdns.Client{Net: network, Timeout: timeout}
	return c.Dial(addr)
}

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
	capN := udpPoolMaxPerHost
	if isVPNLoopbackServer(addr) {
		capN = udpPoolMaxPerVPNLoopback
	}
	ch := make(chan *pooledUDPConn, capN)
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
		conn, err := dialDNSConn("udp", addr, timeout)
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
			conn, derr := dialDNSConn("udp", addr, timeout)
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
