package dns

import (
	"crypto/tls"

	"github.com/blockerd-app/blockerd/internal/pqtls"
	"golang.org/x/crypto/acme/autocert"
)

// DoHTLSConfig builds a *tls.Config for the DoH listener. If autocertDomain is set,
// it uses Let's Encrypt (TLS-ALPN-01, validated in-band on this same listener) with
// certs cached in autocertCacheDir; otherwise it loads a static cert/key pair from
// disk, re-reading it on every handshake so a cert renewed on disk (e.g. by certbot)
// takes effect without a restart.
func DoHTLSConfig(certFile, keyFile, autocertDomain, autocertCacheDir string) (*tls.Config, error) {
	if autocertDomain != "" {
		m := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(autocertDomain),
			Cache:      autocert.DirCache(autocertCacheDir),
		}
		return pqtls.ApplyServer(m.TLSConfig(), pqtls.ModeHybrid), nil
	}
	return pqtls.ApplyServer(&tls.Config{
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, err := tls.LoadX509KeyPair(certFile, keyFile)
			if err != nil {
				return nil, err
			}
			return &cert, nil
		},
	}, pqtls.ModeHybrid), nil
}
