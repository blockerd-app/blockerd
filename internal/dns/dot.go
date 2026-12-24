package dns

import (
	"context"
	"crypto/tls"
	"log"
	"net"
	"time"

	"github.com/blockerd-app/blockerd/internal/pqtls"
	mdns "github.com/miekg/dns"
)

// DoTServer wraps an RFC 7858 DNS-over-TLS listener serving wire-format DNS
// queries over TLS (typically on port 853) using the same Handler hot path.
type DoTServer struct {
	srv  *mdns.Server
	addr string
}

// StartDoT binds addr and serves RFC 7858 DNS-over-TLS queries through h.
// It returns once the TCP/TLS listener is bound, so bind errors surface immediately.
func StartDoT(addr string, tlsCfg *tls.Config, h *Handler) (*DoTServer, error) {
	return StartDoTWithTracker(addr, tlsCfg, h, nil)
}

// StartDoTWithTracker is like StartDoT and records each TLS connection's
// negotiated key exchange curve in tracker.
func StartDoTWithTracker(addr string, tlsCfg *tls.Config, h *Handler, tracker *pqtls.Tracker) (*DoTServer, error) {
	cfg := tlsCfg.Clone()
	if cfg.MinVersion == 0 {
		cfg.MinVersion = tls.VersionTLS12
	}
	hasDotALPN := false
	for _, p := range cfg.NextProtos {
		if p == "dot" {
			hasDotALPN = true
			break
		}
	}
	if !hasDotALPN {
		cfg.NextProtos = append(append([]string(nil), cfg.NextProtos...), "dot")
	}

	rawLn, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	tlsLn := pqtls.TrackListener(rawLn, cfg, tracker)

	srv := &mdns.Server{
		Listener:     tlsLn,
		Net:          "tcp-tls",
		Handler:      h,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.ActivateAndServe(); err != nil {
			log.Printf("dot: %v", err)
		}
	}()
	return &DoTServer{srv: srv, addr: rawLn.Addr().String()}, nil
}

// Addr returns the actual bound address (useful when listening on ":0" in tests).
func (s *DoTServer) Addr() string {
	if s == nil {
		return ""
	}
	return s.addr
}

func (s *DoTServer) Shutdown() {
	if s == nil || s.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.srv.ShutdownContext(ctx)
}
