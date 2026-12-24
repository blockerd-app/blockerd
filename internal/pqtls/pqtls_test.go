package pqtls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"sync"
	"testing"
	"time"
)

func selfSignedTestCert(t *testing.T) tls.Certificate {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
}

type pipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{
		ch:     make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 853} }

func (l *pipeListener) Dial() (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.ch <- c2:
		return c1, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, errors.New("listener closed")
	}
}

func startTestTLSServer(t *testing.T, mode string) (*pipeListener, *Tracker, func()) {
	t.Helper()
	cert := selfSignedTestCert(t)
	srvCfg := ApplyServer(&tls.Config{Certificates: []tls.Certificate{cert}}, mode)
	rawLn := newPipeListener()
	tracker := &Tracker{}
	ln := TrackListener(rawLn, srvCfg, tracker)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 4)
				if _, err := conn.Read(buf); err != nil {
					return
				}
				_, _ = conn.Write([]byte("ok"))
			}(c)
		}
	}()
	return rawLn, tracker, func() {
		_ = ln.Close()
		<-done
	}
}

func dialPipeTLS(ln *pipeListener, cfg *tls.Config) (*tls.Conn, error) {
	raw, err := ln.Dial()
	if err != nil {
		return nil, err
	}
	c := tls.Client(raw, cfg)
	if err := c.Handshake(); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func TestHybridNegotiatesMLKEM(t *testing.T) {
	rawLn, tracker, stop := startTestTLSServer(t, ModeHybrid)
	defer stop()

	cliCfg := ClientConfig(ModeHybrid)
	cliCfg.InsecureSkipVerify = true

	conn, err := dialPipeTLS(rawLn, cliCfg)
	if err != nil {
		t.Fatalf("pq dial failed: %v", err)
	}
	_, _ = conn.Write([]byte("hi"))
	buf := make([]byte, 4)
	_, _ = conn.Read(buf)
	cs := conn.ConnectionState()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Millisecond))
	_ = conn.Close()

	if cs.Version != tls.VersionTLS13 {
		t.Fatalf("expected TLS 1.3, got %s", TLSVersionName(cs.Version))
	}
	if !IsPQCurve(cs.CurveID) {
		t.Fatalf("expected post-quantum curve, got %s (%d)", CurveName(cs.CurveID), cs.CurveID)
	}
	if cs.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("expected preferred X25519MLKEM768, got %s", CurveName(cs.CurveID))
	}

	snap := tracker.Snapshot()
	if snap.PQHandshakes != 1 || snap.ClassicalHandshakes != 0 {
		t.Fatalf("unexpected tracker counts: %+v", snap)
	}
	if snap.LastCurve != "X25519MLKEM768" || !snap.LastPQ {
		t.Fatalf("unexpected tracker curve: %+v", snap)
	}
}

func TestHybridAllowsClassicalFallbackAndTracksIt(t *testing.T) {
	rawLn, tracker, stop := startTestTLSServer(t, ModeHybrid)
	defer stop()

	legacyCfg := &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
		CurvePreferences:   []tls.CurveID{tls.X25519},
	}
	conn, err := dialPipeTLS(rawLn, legacyCfg)
	if err != nil {
		t.Fatalf("expected classical fallback to succeed in hybrid mode: %v", err)
	}
	_, _ = conn.Write([]byte("hi"))
	buf := make([]byte, 4)
	_, _ = conn.Read(buf)
	cs := conn.ConnectionState()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Millisecond))
	_ = conn.Close()

	if IsPQCurve(cs.CurveID) {
		t.Fatalf("expected classical curve, got %s", CurveName(cs.CurveID))
	}
	snap := tracker.Snapshot()
	if snap.ClassicalHandshakes != 1 || snap.PQHandshakes != 0 || snap.LastPQ {
		t.Fatalf("expected 1 classical handshake, got %+v", snap)
	}
}

func TestStrictRejectsClassicalAndAcceptsPQ(t *testing.T) {
	rawLn, tracker, stop := startTestTLSServer(t, ModeStrict)
	defer stop()

	// Classical-only client must be rejected in strict PQ mode.
	legacyCfg := &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   []tls.CurveID{tls.X25519},
	}
	if conn, err := dialPipeTLS(rawLn, legacyCfg); err == nil {
		_ = conn.Close()
		t.Fatal("expected strict PQ server to reject classical-only client")
	}

	// PQ client must succeed.
	pqCfg := ClientConfig(ModeStrict)
	pqCfg.InsecureSkipVerify = true
	conn, err := dialPipeTLS(rawLn, pqCfg)
	if err != nil {
		t.Fatalf("expected strict PQ client to succeed: %v", err)
	}
	_, _ = conn.Write([]byte("hi"))
	buf := make([]byte, 4)
	_, _ = conn.Read(buf)
	cs := conn.ConnectionState()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Millisecond))
	_ = conn.Close()

	if cs.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("expected X25519MLKEM768, got %s", CurveName(cs.CurveID))
	}
	if snap := tracker.Snapshot(); snap.PQHandshakes != 1 {
		t.Fatalf("expected 1 PQ handshake recorded, got %+v", snap)
	}
}

func TestNormalizeMode(t *testing.T) {
	if got, err := NormalizeMode(""); err != nil || got != ModeHybrid {
		t.Fatalf("empty mode: got %q, %v", got, err)
	}
	if got, err := NormalizeMode("STRICT"); err != nil || got != ModeStrict {
		t.Fatalf("strict mode: got %q, %v", got, err)
	}
	if _, err := NormalizeMode("quantum-bogus"); err == nil {
		t.Fatal("expected error for invalid mode")
	}
}
