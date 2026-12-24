package dns

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeSelfSignedCert generates a throwaway self-signed cert/key pair for tests.
func writeSelfSignedCert(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "doh-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	certOut, err := os.Create(certFile)
	if err != nil {
		t.Fatalf("create cert file: %v", err)
	}
	defer certOut.Close()
	if err := pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		t.Fatalf("encode cert: %v", err)
	}
	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyOut, err := os.Create(keyFile)
	if err != nil {
		t.Fatalf("create key file: %v", err)
	}
	defer keyOut.Close()
	if err := pem.Encode(keyOut, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes}); err != nil {
		t.Fatalf("encode key: %v", err)
	}
	return certFile, keyFile
}

func TestDoHTLSConfigStaticCert(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writeSelfSignedCert(t, dir)

	cfg, err := DoHTLSConfig(certFile, keyFile, "", "")
	if err != nil {
		t.Fatalf("DoHTLSConfig: %v", err)
	}
	if cfg.GetCertificate == nil {
		t.Fatal("expected GetCertificate to be set")
	}
	cert, err := cfg.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatalf("GetCertificate: %v", err)
	}
	if cert == nil {
		t.Fatal("expected a certificate")
	}
	if len(cfg.CurvePreferences) == 0 || cfg.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("expected X25519MLKEM768 first in CurvePreferences, got %v", cfg.CurvePreferences)
	}
}

func TestDoHTLSConfigAutocert(t *testing.T) {
	cfg, err := DoHTLSConfig("", "", "example.com", t.TempDir())
	if err != nil {
		t.Fatalf("DoHTLSConfig: %v", err)
	}
	if cfg == nil || cfg.GetCertificate == nil {
		t.Fatal("expected an autocert-backed tls.Config")
	}
	if len(cfg.CurvePreferences) == 0 || cfg.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("expected X25519MLKEM768 first in autocert CurvePreferences, got %v", cfg.CurvePreferences)
	}
}

func TestEncryptedManagerPQCDefaultsAndP384SelfSigned(t *testing.T) {
	mgr := &EncryptedManager{DataDir: t.TempDir()}
	info, err := mgr.GenerateSelfSigned("raspi-400.local")
	if err != nil {
		t.Fatalf("GenerateSelfSigned: %v", err)
	}
	if !info.Valid || info.KeyAlg != "ECDSA P-384" {
		t.Fatalf("expected valid ECDSA P-384 self-signed cert, got %+v", info)
	}
	st := mgr.Status()
	if !st.PQC.Ready || st.PQC.Mode != "hybrid" || len(st.PQC.SupportedGroups) == 0 {
		t.Fatalf("expected PQC ready status, got %+v", st.PQC)
	}
	if st.PQC.SupportedGroups[0] != "X25519MLKEM768" {
		t.Fatalf("expected X25519MLKEM768 first, got %v", st.PQC.SupportedGroups)
	}
}
