package dns

import (
	"log"
	"net"
	"runtime"

	mdns "github.com/miekg/dns"
)

// ServerOptions tunes socket-level concurrency for the DNS listener.
type ServerOptions struct {
	// UDPListeners sets the number of SO_REUSEPORT UDP listeners (0 = auto: min(NumCPU, 8) on Unix, 1 on Windows).
	UDPListeners int
	// SocketBufferBytes sets SO_RCVBUF / SO_SNDBUF per UDP socket (0 = default 4 MiB).
	SocketBufferBytes int
}

type Server struct {
	udps    []*mdns.Server
	tcp     *mdns.Server
	handler mdns.Handler
}

// Listeners returns the number of active UDP listeners bound by this Server.
func (s *Server) Listeners() int { return len(s.udps) }

// Start binds UDP+TCP on addr using default multi-listener options and returns once UDP is accepting queries.
func Start(addr string, h mdns.Handler) (*Server, error) {
	return StartWithOptions(addr, h, ServerOptions{})
}

// StartWithOptions binds one or more UDP sockets (using SO_REUSEPORT on Unix) plus TCP on addr.
func StartWithOptions(addr string, h mdns.Handler, opts ServerOptions) (*Server, error) {
	n := opts.UDPListeners
	if n <= 0 {
		n = defaultUDPListeners(addr)
	}
	if !reusePortSupported || isEphemeralPort(addr) {
		n = 1
	}
	bufBytes := opts.SocketBufferBytes
	if bufBytes <= 0 {
		bufBytes = 4 << 20
	}

	reuse := n > 1
	pcs := make([]net.PacketConn, 0, n)
	for i := 0; i < n; i++ {
		pc, err := listenUDP(addr, reuse, bufBytes)
		if err != nil {
			for _, p := range pcs {
				_ = p.Close()
			}
			return nil, err
		}
		pcs = append(pcs, pc)
	}

	s := &Server{
		udps:    make([]*mdns.Server, 0, len(pcs)),
		tcp:     &mdns.Server{Addr: addr, Net: "tcp", Handler: h},
		handler: h,
	}

	for _, pc := range pcs {
		started := make(chan struct{})
		errc := make(chan error, 1)
		u := &mdns.Server{
			PacketConn:        pc,
			Handler:           h,
			NotifyStartedFunc: func() { close(started) },
		}
		go func(srv *mdns.Server) { errc <- srv.ActivateAndServe() }(u)
		select {
		case <-started:
			s.udps = append(s.udps, u)
		case err := <-errc:
			for _, startedSrv := range s.udps {
				_ = startedSrv.Shutdown()
			}
			_ = pc.Close()
			return nil, err
		}
	}

	go func() {
		if err := s.tcp.ListenAndServe(); err != nil {
			log.Printf("dns tcp listener: %v", err)
		}
	}()
	return s, nil
}

func defaultUDPListeners(addr string) int {
	if !reusePortSupported || isEphemeralPort(addr) {
		return 1
	}
	n := runtime.NumCPU()
	if n < 1 {
		return 1
	}
	if n > 8 {
		return 8
	}
	return n
}

func isEphemeralPort(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	return err == nil && (port == "0" || port == "")
}

func (s *Server) Shutdown() {
	for _, u := range s.udps {
		_ = u.Shutdown()
	}
	if s.tcp != nil {
		_ = s.tcp.Shutdown()
	}
	if closer, ok := s.handler.(interface{ Close() error }); ok {
		_ = closer.Close()
	} else if closer, ok := s.handler.(interface{ Close() }); ok {
		closer.Close()
	}
}
