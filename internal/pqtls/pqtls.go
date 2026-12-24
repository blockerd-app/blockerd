// Package pqtls configures post-quantum hybrid key exchange (NIST FIPS 203 ML-KEM)
// for BlockerD's inbound Encrypted DNS listeners (DoH/DoT) and outbound TLS clients,
// and tracks live negotiated handshake telemetry.
package pqtls

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ModeHybrid prioritizes NIST FIPS 203 hybrid post-quantum key exchange
	// (X25519MLKEM768, SecP256r1MLKEM768, SecP384r1MLKEM1024) while allowing
	// classical ECDHE fallback (X25519, P-256, P-384) for legacy clients.
	ModeHybrid = "hybrid"

	// ModeStrict enforces TLS 1.3 and permits only post-quantum key exchange
	// groups (rejecting classical-only handshakes).
	ModeStrict = "strict"

	// Standard describes the NIST post-quantum KEM standard used.
	Standard = "NIST FIPS 203 (ML-KEM)"
)

// PQCurves are the NIST FIPS 203 hybrid post-quantum key exchange groups supported
// natively by Go's crypto/tls in preference order.
var PQCurves = []tls.CurveID{
	tls.X25519MLKEM768,
	tls.SecP256r1MLKEM768,
	tls.SecP384r1MLKEM1024,
}

// HybridCurves prefer post-quantum hybrid ML-KEM groups first, with classical
// ECDHE fallbacks for older devices and resolvers.
var HybridCurves = []tls.CurveID{
	tls.X25519MLKEM768,
	tls.SecP256r1MLKEM768,
	tls.SecP384r1MLKEM1024,
	tls.X25519,
	tls.CurveP256,
	tls.CurveP384,
}

// NormalizeMode validates and normalizes a PQ TLS mode string (empty defaults to hybrid).
func NormalizeMode(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ModeHybrid:
		return ModeHybrid, nil
	case ModeStrict:
		return ModeStrict, nil
	default:
		return "", fmt.Errorf("invalid pq_mode %q (choose %q or %q)", raw, ModeHybrid, ModeStrict)
	}
}

// SupportedGroupNames returns human-readable names of enabled PQ key exchange groups.
func SupportedGroupNames() []string {
	out := make([]string, 0, len(PQCurves))
	for _, c := range PQCurves {
		out = append(out, CurveName(c))
	}
	return out
}

// ApplyServer clones cfg (creating one if nil) and enforces BlockerD's
// post-quantum key exchange preferences and TLS minimum version.
func ApplyServer(cfg *tls.Config, mode string) *tls.Config {
	var out *tls.Config
	if cfg != nil {
		out = cfg.Clone()
	} else {
		out = &tls.Config{}
	}
	norm, err := NormalizeMode(mode)
	if err != nil {
		norm = ModeHybrid
	}
	if norm == ModeStrict {
		out.MinVersion = tls.VersionTLS13
		out.CurvePreferences = slices.Clone(PQCurves)
	} else {
		if out.MinVersion < tls.VersionTLS12 {
			out.MinVersion = tls.VersionTLS12
		}
		out.CurvePreferences = slices.Clone(HybridCurves)
	}
	return out
}

// ClientConfig builds an outbound *tls.Config configured for post-quantum
// hybrid key exchange (or strict PQ-only TLS 1.3).
func ClientConfig(mode string) *tls.Config {
	return ApplyServer(nil, mode)
}

// curveMLKEM1024 is the IANA TLS NamedGroup code point for pure ML-KEM-1024 (0x0202).
// Kept as a numeric CurveID so the package compiles under go 1.26 as well as go 1.27+.
const curveMLKEM1024 tls.CurveID = 514

// IsPQCurve reports whether id is a post-quantum or hybrid post-quantum key exchange group.
func IsPQCurve(id tls.CurveID) bool {
	switch id {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024, curveMLKEM1024:
		return true
	default:
		return false
	}
}

// CurveName returns a concise human-readable name for a TLS key exchange group.
func CurveName(id tls.CurveID) string {
	switch id {
	case tls.X25519MLKEM768:
		return "X25519MLKEM768"
	case tls.SecP256r1MLKEM768:
		return "SecP256r1MLKEM768"
	case tls.SecP384r1MLKEM1024:
		return "SecP384r1MLKEM1024"
	case curveMLKEM1024:
		return "MLKEM1024"
	case tls.X25519:
		return "X25519"
	case tls.CurveP256:
		return "P-256"
	case tls.CurveP384:
		return "P-384"
	case tls.CurveP521:
		return "P-521"
	case 0:
		return ""
	default:
		return id.String()
	}
}

// TLSVersionName returns a readable label for a TLS protocol version.
func TLSVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	default:
		return ""
	}
}

// HandshakeStats is a JSON-serializable snapshot of observed TLS handshakes.
type HandshakeStats struct {
	PQHandshakes        uint64 `json:"pq_handshakes"`
	ClassicalHandshakes uint64 `json:"classical_handshakes"`
	LastCurve           string `json:"last_curve,omitempty"`
	LastTLSVersion      string `json:"last_tls_version,omitempty"`
	LastPQ              bool   `json:"last_pq"`
	LastAt              string `json:"last_at,omitempty"`
}

// Status summarizes BlockerD's post-quantum readiness and live handshake telemetry.
type Status struct {
	Ready           bool           `json:"ready"`
	Mode            string         `json:"mode"`
	Standard        string         `json:"standard"`
	SupportedGroups []string       `json:"supported_groups"`
	Inbound         HandshakeStats `json:"inbound"`
	Outbound        HandshakeStats `json:"outbound"`
}

// Tracker records negotiated TLS key exchange groups in a concurrency-safe manner.
type Tracker struct {
	mu                  sync.RWMutex
	pqHandshakes        uint64
	classicalHandshakes uint64
	lastCurve           tls.CurveID
	lastVersion         uint16
	lastPQ              bool
	lastAt              time.Time
}

// Record records one completed TLS handshake state.
func (t *Tracker) Record(cs tls.ConnectionState) {
	if t == nil || !cs.HandshakeComplete {
		return
	}
	pq := IsPQCurve(cs.CurveID)
	t.mu.Lock()
	if pq {
		t.pqHandshakes++
	} else {
		t.classicalHandshakes++
	}
	if cs.CurveID != 0 {
		t.lastCurve = cs.CurveID
	}
	if cs.Version != 0 {
		t.lastVersion = cs.Version
	}
	t.lastPQ = pq
	t.lastAt = time.Now().UTC()
	t.mu.Unlock()
}

// Snapshot returns a point-in-time copy of the tracker metrics.
func (t *Tracker) Snapshot() HandshakeStats {
	if t == nil {
		return HandshakeStats{}
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := HandshakeStats{
		PQHandshakes:        t.pqHandshakes,
		ClassicalHandshakes: t.classicalHandshakes,
		LastCurve:           CurveName(t.lastCurve),
		LastTLSVersion:      TLSVersionName(t.lastVersion),
		LastPQ:              t.lastPQ,
	}
	if !t.lastAt.IsZero() {
		out.LastAt = t.lastAt.Format(time.RFC3339)
	}
	return out
}

// TrackListener wraps rawLn with TLS using tlsCfg and records each connection's
// negotiated key exchange curve in tracker once its TLS handshake completes.
func TrackListener(rawLn net.Listener, tlsCfg *tls.Config, tracker *Tracker) net.Listener {
	tlsLn := tls.NewListener(rawLn, tlsCfg)
	if tracker == nil {
		return tlsLn
	}
	return &trackedListener{Listener: tlsLn, tracker: tracker}
}

type trackedListener struct {
	net.Listener
	tracker *Tracker
}

func (l *trackedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if tc, ok := c.(*tls.Conn); ok {
		return &trackedConn{Conn: tc, tracker: l.tracker}, nil
	}
	return c, nil
}

type trackedConn struct {
	*tls.Conn
	tracker  *Tracker
	recorded atomic.Bool
}

func (c *trackedConn) maybeRecord() {
	if c.recorded.Load() {
		return
	}
	cs := c.Conn.ConnectionState()
	if cs.HandshakeComplete && c.recorded.CompareAndSwap(false, true) {
		c.tracker.Record(cs)
	}
}

func (c *trackedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.maybeRecord()
	return n, err
}

func (c *trackedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.maybeRecord()
	return n, err
}

// HTTPConnStateHook returns an http.Server.ConnState callback that records
// each TLS connection's negotiated curve once when the connection becomes active.
func HTTPConnStateHook(tracker *Tracker) func(net.Conn, http.ConnState) {
	if tracker == nil {
		return nil
	}
	var seen sync.Map
	return func(c net.Conn, state http.ConnState) {
		switch state {
		case http.StateActive:
			tc, ok := c.(*tls.Conn)
			if !ok {
				return
			}
			if _, loaded := seen.LoadOrStore(c, struct{}{}); loaded {
				return
			}
			if cs := tc.ConnectionState(); cs.HandshakeComplete {
				tracker.Record(cs)
			} else {
				seen.Delete(c)
			}
		case http.StateClosed, http.StateHijacked:
			seen.Delete(c)
		}
	}
}
