package dns

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/pqtls"
	mdns "github.com/miekg/dns"
)

const dohPath = "/dns-query"
const dohMaxBody = 65535 // RFC 8484: a DNS message is at most 65535 bytes

// dohResponseWriter adapts one DoH HTTP request/response pair to mdns.ResponseWriter
// so Handler.ServeDNS can run unmodified; it captures the written message instead of
// hitting a socket. RemoteAddr is always a *net.TCPAddr (never *net.UDPAddr) so
// reply()'s UDP-truncation branch never fires for DoH.
type dohResponseWriter struct {
	remote net.Addr
	msg    *mdns.Msg
}

func (w *dohResponseWriter) LocalAddr() net.Addr         { return &net.TCPAddr{} }
func (w *dohResponseWriter) RemoteAddr() net.Addr        { return w.remote }
func (w *dohResponseWriter) WriteMsg(m *mdns.Msg) error  { w.msg = m; return nil }
func (w *dohResponseWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *dohResponseWriter) Close() error                { return nil }
func (w *dohResponseWriter) TsigStatus() error           { return nil }
func (w *dohResponseWriter) TsigTimersOnly(bool)         {}
func (w *dohResponseWriter) Hijack()                     {}

// DoHHandler serves RFC 8484 DNS-over-HTTPS by feeding wire-format messages into
// an existing Handler's ServeDNS logic (matcher/cache/forward unchanged).
type DoHHandler struct {
	Inner      *Handler
	TrustedXFF bool // trust X-Forwarded-For for client IP (only behind a trusted reverse proxy)
}

func (h *DoHHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != dohPath {
		http.NotFound(w, r)
		return
	}

	var wire []byte
	switch r.Method {
	case http.MethodGet:
		b, err := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("dns"))
		if err != nil || len(b) == 0 {
			http.Error(w, "bad dns param", http.StatusBadRequest)
			return
		}
		wire = b
	case http.MethodPost:
		if r.Header.Get("Content-Type") != "application/dns-message" {
			http.Error(w, "unsupported content-type", http.StatusUnsupportedMediaType)
			return
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, dohMaxBody+1))
		if err != nil || len(b) == 0 || len(b) > dohMaxBody {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		wire = b
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	req := new(mdns.Msg)
	if err := req.Unpack(wire); err != nil {
		http.Error(w, "malformed dns message", http.StatusBadRequest)
		return
	}

	rw := &dohResponseWriter{remote: dohClientAddr(r, h.TrustedXFF)}
	h.Inner.ServeDNS(rw, req)
	if rw.msg == nil {
		http.Error(w, "no response", http.StatusInternalServerError)
		return
	}
	out, err := rw.msg.Pack()
	if err != nil {
		http.Error(w, "pack failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/dns-message")
	_, _ = w.Write(out)
}

// dohClientAddr returns the client address parsed from the HTTP request's RemoteAddr,
// or from X-Forwarded-For only when explicitly trusted (never trusted by default, since
// it is attacker-controlled and would otherwise let a client spoof its way around
// per-client blocking rules).
func dohClientAddr(r *http.Request, trustXFF bool) net.Addr {
	host := r.RemoteAddr
	if trustXFF {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			host = strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	ip, port, err := net.SplitHostPort(host)
	if err != nil {
		ip, port = host, "0"
	}
	p, _ := strconv.Atoi(port)
	return &net.TCPAddr{IP: net.ParseIP(ip), Port: p}
}

// DoHServer wraps an http.Server serving RFC 8484 DNS-over-HTTPS.
type DoHServer struct {
	srv  *http.Server
	addr string
}

// StartDoH binds addr and begins serving DoH queries through h using tlsCfg.
// It returns once the listener is bound, so bind errors surface immediately.
func StartDoH(addr string, tlsCfg *tls.Config, h *DoHHandler) (*DoHServer, error) {
	return StartDoHWithTracker(addr, tlsCfg, h, nil)
}

// StartDoHWithTracker is like StartDoH and records each TLS connection's
// negotiated key exchange curve in tracker.
func StartDoHWithTracker(addr string, tlsCfg *tls.Config, h *DoHHandler, tracker *pqtls.Tracker) (*DoHServer, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{
		Handler:           h,
		TLSConfig:         tlsCfg,
		ConnState:         pqtls.HTTPConnStateHook(tracker),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		// Cert/key paths are empty: ServeTLS relies solely on tlsCfg.GetCertificate.
		if err := srv.ServeTLS(ln, "", ""); err != nil && err != http.ErrServerClosed {
			log.Printf("doh: %v", err)
		}
	}()
	return &DoHServer{srv: srv, addr: ln.Addr().String()}, nil
}

// Addr returns the actual bound address.
func (s *DoHServer) Addr() string {
	if s == nil {
		return ""
	}
	return s.addr
}

func (s *DoHServer) Shutdown() {
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.srv.Shutdown(sctx)
}
