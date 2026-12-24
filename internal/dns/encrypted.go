package dns

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/pqtls"
)

const (
	CertModeFiles      = "files"
	CertModePEM        = "pem"
	CertModeAutocert   = "autocert"
	CertModeSelfSigned = "selfsigned"
)

// EncryptedConfig is the persisted configuration for BlockerD's DoH & DoT listeners.
type EncryptedConfig struct {
	Hostname         string `json:"hostname"`
	DOHEnabled       bool   `json:"doh_enabled"`
	DOHAddr          string `json:"doh_addr"`
	DOHPort          int    `json:"doh_port"` // optional external port (0 = infer from DOHAddr)
	DOHTrustXFF      bool   `json:"doh_trust_xff"`
	DOTEnabled       bool   `json:"dot_enabled"`
	DOTAddr          string `json:"dot_addr"`
	DOTPort          int    `json:"dot_port"` // optional external port (0 = infer from DOTAddr)
	CertMode         string `json:"cert_mode"`
	CertFile         string `json:"cert_file"`
	KeyFile          string `json:"key_file"`
	CertPEM          string `json:"cert_pem,omitempty"`
	KeyPEM           string `json:"key_pem,omitempty"`
	AutocertDomain   string `json:"autocert_domain"`
	AutocertCacheDir string `json:"autocert_cache_dir,omitempty"`
	PQMode           string `json:"pq_mode,omitempty"` // "hybrid" (default) | "strict"
}

// CertInfo describes the active TLS leaf certificate for portal diagnostics.
type CertInfo struct {
	Valid      bool     `json:"valid"`
	Subject    string   `json:"subject,omitempty"`
	Issuer     string   `json:"issuer,omitempty"`
	KeyAlg     string   `json:"key_alg,omitempty"`
	DNSNames   []string `json:"dns_names,omitempty"`
	IPs        []string `json:"ips,omitempty"`
	NotAfter   string   `json:"not_after,omitempty"`
	DaysLeft   int      `json:"days_left,omitempty"`
	SelfSigned bool     `json:"self_signed,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// EncryptedStatus combines the sanitized configuration with live listener state.
type EncryptedStatus struct {
	Config     EncryptedConfig `json:"config"`
	HasKeyPEM  bool            `json:"has_key_pem"`
	DOHRunning bool            `json:"doh_running"`
	DOTRunning bool            `json:"dot_running"`
	DOHBound   string          `json:"doh_bound,omitempty"`
	DOTBound   string          `json:"dot_bound,omitempty"`
	DOHError   string          `json:"doh_error,omitempty"`
	DOTError   string          `json:"dot_error,omitempty"`
	DOHURL     string          `json:"doh_url,omitempty"`
	DOTHost    string          `json:"dot_host,omitempty"`
	Cert       CertInfo        `json:"cert"`
	ServerIPs  []string        `json:"server_ips"`
	PQC        pqtls.Status    `json:"pqc"`
}

// EncryptedManager manages DoH (RFC 8484) and DoT (RFC 7858) listeners at runtime,
// allowing live reconfiguration from the portal without restarting blockerd.
type EncryptedManager struct {
	Handler *Handler
	DataDir string

	mu         sync.Mutex
	cfg        EncryptedConfig
	dohSrv     *DoHServer
	dotSrv     *DoTServer
	dohBound   string
	dotBound   string
	dohErr     string
	dotErr     string
	pqcTracker pqtls.Tracker
}

// DefaultEncryptedConfig returns sensible defaults for Encrypted DNS.
func DefaultEncryptedConfig() EncryptedConfig {
	host, _ := os.Hostname()
	host = strings.TrimSpace(host)
	return EncryptedConfig{
		Hostname: host,
		DOHAddr:  ":8443",
		DOTAddr:  ":853",
		CertMode: CertModeSelfSigned,
		PQMode:   pqtls.ModeHybrid,
	}
}

// Normalize fills defaults and validates structural fields of cfg.
func (c EncryptedConfig) Normalize(dataDir string) (EncryptedConfig, error) {
	c.Hostname = strings.TrimSuffix(strings.TrimSpace(c.Hostname), ".")
	c.DOHAddr = strings.TrimSpace(c.DOHAddr)
	if c.DOHAddr == "" {
		c.DOHAddr = ":8443"
	}
	c.DOTAddr = strings.TrimSpace(c.DOTAddr)
	if c.DOTAddr == "" {
		c.DOTAddr = ":853"
	}
	c.CertFile = strings.TrimSpace(c.CertFile)
	c.KeyFile = strings.TrimSpace(c.KeyFile)
	c.CertPEM = strings.TrimSpace(c.CertPEM)
	c.KeyPEM = strings.TrimSpace(c.KeyPEM)
	c.AutocertDomain = strings.TrimSuffix(strings.TrimSpace(c.AutocertDomain), ".")
	c.AutocertCacheDir = strings.TrimSpace(c.AutocertCacheDir)

	if c.DOHPort < 0 || c.DOHPort > 65535 {
		return c, errors.New("doh_port must be between 0 and 65535")
	}
	if c.DOTPort < 0 || c.DOTPort > 65535 {
		return c, errors.New("dot_port must be between 0 and 65535")
	}
	pqMode, err := pqtls.NormalizeMode(c.PQMode)
	if err != nil {
		return c, err
	}
	c.PQMode = pqMode

	switch strings.ToLower(strings.TrimSpace(c.CertMode)) {
	case "", CertModeFiles:
		if c.CertMode == "" {
			switch {
			case c.AutocertDomain != "":
				c.CertMode = CertModeAutocert
			case c.CertPEM != "" || c.KeyPEM != "":
				c.CertMode = CertModePEM
			case c.CertFile != "" || c.KeyFile != "":
				c.CertMode = CertModeFiles
			default:
				c.CertMode = CertModeSelfSigned
			}
		} else {
			c.CertMode = CertModeFiles
		}
	case CertModePEM:
		c.CertMode = CertModePEM
	case CertModeAutocert:
		c.CertMode = CertModeAutocert
	case CertModeSelfSigned:
		c.CertMode = CertModeSelfSigned
	default:
		return c, fmt.Errorf("invalid cert_mode %q (choose files, pem, autocert, or selfsigned)", c.CertMode)
	}

	if c.DOHEnabled {
		if _, _, err := net.SplitHostPort(c.DOHAddr); err != nil {
			return c, fmt.Errorf("invalid doh_addr %q: %w", c.DOHAddr, err)
		}
	}
	if c.DOTEnabled {
		if _, _, err := net.SplitHostPort(c.DOTAddr); err != nil {
			return c, fmt.Errorf("invalid dot_addr %q: %w", c.DOTAddr, err)
		}
	}
	if c.DOHEnabled && c.DOTEnabled && c.DOHAddr == c.DOTAddr && !strings.HasSuffix(c.DOHAddr, ":0") {
		return c, errors.New("doh_addr and dot_addr cannot use the same port")
	}
	if c.Hostname == "" && c.AutocertDomain != "" {
		c.Hostname = c.AutocertDomain
	}

	if c.DOHEnabled || c.DOTEnabled {
		switch c.CertMode {
		case CertModeFiles:
			if c.CertFile == "" || c.KeyFile == "" {
				return c, errors.New("certificate file path and key file path are required")
			}
		case CertModePEM:
			if c.CertPEM == "" || c.KeyPEM == "" {
				return c, errors.New("both PEM certificate and private key are required")
			}
			if _, err := tls.X509KeyPair([]byte(c.CertPEM), []byte(c.KeyPEM)); err != nil {
				return c, fmt.Errorf("invalid PEM certificate/key pair: %w", err)
			}
		case CertModeAutocert:
			if c.AutocertDomain == "" {
				return c, errors.New("autocert domain is required for Let's Encrypt mode")
			}
		case CertModeSelfSigned:
			if dataDir == "" {
				return c, errors.New("data directory is required for self-signed certificates")
			}
		}
	}

	return c, nil
}

func (m *EncryptedManager) tlsDir() string {
	return filepath.Join(m.DataDir, "tls")
}

func (m *EncryptedManager) selfSignedPaths() (certPath, keyPath string) {
	return filepath.Join(m.tlsDir(), "selfsigned.crt"), filepath.Join(m.tlsDir(), "selfsigned.key")
}

func (m *EncryptedManager) pastedPEMPaths() (certPath, keyPath string) {
	return filepath.Join(m.tlsDir(), "uploaded.crt"), filepath.Join(m.tlsDir(), "uploaded.key")
}

// GenerateSelfSigned creates (or overwrites) a 10-year ECDSA P-384 (CNSA 2.0 transition)
// self-signed certificate valid for hostname and all non-loopback local LAN IPs + 127.0.0.1.
func (m *EncryptedManager) GenerateSelfSigned(hostname string) (CertInfo, error) {
	if m.DataDir == "" {
		return CertInfo{}, errors.New("data directory not configured")
	}
	if err := os.MkdirAll(m.tlsDir(), 0o700); err != nil {
		return CertInfo{}, err
	}

	priv, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return CertInfo{}, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return CertInfo{}, err
	}

	cn := strings.TrimSuffix(strings.TrimSpace(hostname), ".")
	if cn == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			cn = strings.TrimSpace(h)
		} else {
			cn = "blockerd.local"
		}
	}

	dnsNames := []string{}
	seenDNS := map[string]bool{}
	addDNS := func(s string) {
		s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
		if s == "" || net.ParseIP(s) != nil || seenDNS[s] {
			return
		}
		seenDNS[s] = true
		dnsNames = append(dnsNames, s)
	}
	addDNS(cn)
	if !strings.Contains(cn, ".") {
		addDNS(cn + ".local")
	}
	addDNS("localhost")

	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	seenIP := map[string]bool{"127.0.0.1": true, "::1": true}
	if ip := net.ParseIP(cn); ip != nil && !seenIP[ip.String()] {
		seenIP[ip.String()] = true
		ips = append(ips, ip)
	}
	for _, s := range LocalLANIPs() {
		if ip := net.ParseIP(s); ip != nil && !seenIP[ip.String()] {
			seenIP[ip.String()] = true
			ips = append(ips, ip)
		}
	}

	now := time.Now().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   cn,
			Organization: []string{"BlockerD Local DNS"},
		},
		NotBefore:             now,
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return CertInfo{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return CertInfo{}, err
	}

	certPath, keyPath := m.selfSignedPaths()
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return CertInfo{}, err
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return CertInfo{}, err
	}
	return inspectCertBytes(certPEM), nil
}

// ActiveCertDER returns the raw DER bytes of the active leaf certificate (used to
// optionally embed a self-signed cert inside an Apple .mobileconfig profile).
func (m *EncryptedManager) ActiveCertDER() ([]byte, bool) {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()

	var certPEM []byte
	switch cfg.CertMode {
	case CertModeSelfSigned:
		p, _ := m.selfSignedPaths()
		certPEM, _ = os.ReadFile(p)
	case CertModePEM:
		if cfg.CertPEM != "" {
			certPEM = []byte(cfg.CertPEM)
		} else {
			p, _ := m.pastedPEMPaths()
			certPEM, _ = os.ReadFile(p)
		}
	case CertModeFiles:
		if cfg.CertFile != "" {
			certPEM, _ = os.ReadFile(cfg.CertFile)
		}
	}
	if len(certPEM) == 0 {
		return nil, false
	}
	blk, _ := pem.Decode(certPEM)
	if blk == nil || len(blk.Bytes) == 0 {
		return nil, false
	}
	return blk.Bytes, true
}

// Apply validates cfg, builds TLS configuration, and live-restarts DoH and DoT
// listeners cleanly. Returns any startup bind error while updating Status().
func (m *EncryptedManager) Apply(raw EncryptedConfig) error {
	cfg, err := raw.Normalize(m.DataDir)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Preserve existing saved key_pem if caller left key_pem empty in PEM mode
	// when re-saving other settings.
	if cfg.CertMode == CertModePEM && cfg.KeyPEM == "" && m.cfg.KeyPEM != "" {
		cfg.KeyPEM = m.cfg.KeyPEM
	}

	var tlsCfg *tls.Config
	if cfg.DOHEnabled || cfg.DOTEnabled {
		tlsCfg, err = m.buildTLSConfig(cfg)
		if err != nil {
			return err
		}
	}

	// Shut down previous listeners before rebinding (allows switching ports or toggling off).
	if m.dohSrv != nil {
		m.dohSrv.Shutdown()
		m.dohSrv = nil
		m.dohBound = ""
	}
	if m.dotSrv != nil {
		m.dotSrv.Shutdown()
		m.dotSrv = nil
		m.dotBound = ""
	}
	m.dohErr = ""
	m.dotErr = ""
	m.cfg = cfg
	SetUpstreamPQMode(cfg.PQMode)

	var firstErr error
	if cfg.DOHEnabled && m.Handler != nil {
		dohH := &DoHHandler{Inner: m.Handler, TrustedXFF: cfg.DOHTrustXFF}
		srv, berr := StartDoHWithTracker(cfg.DOHAddr, tlsCfg.Clone(), dohH, &m.pqcTracker)
		if berr != nil {
			m.dohErr = berr.Error()
			firstErr = fmt.Errorf("doh listen %s: %w", cfg.DOHAddr, berr)
		} else {
			m.dohSrv = srv
			m.dohBound = srv.Addr()
		}
	}

	if cfg.DOTEnabled && m.Handler != nil {
		srv, berr := StartDoTWithTracker(cfg.DOTAddr, tlsCfg.Clone(), m.Handler, &m.pqcTracker)
		if berr != nil {
			m.dotErr = berr.Error()
			if firstErr == nil {
				firstErr = fmt.Errorf("dot listen %s: %w", cfg.DOTAddr, berr)
			}
		} else {
			m.dotSrv = srv
			m.dotBound = srv.Addr()
		}
	}

	return firstErr
}

func (m *EncryptedManager) buildTLSConfig(cfg EncryptedConfig) (*tls.Config, error) {
	var base *tls.Config
	var err error
	switch cfg.CertMode {
	case CertModeAutocert:
		cacheDir := cfg.AutocertCacheDir
		if cacheDir == "" && m.DataDir != "" {
			cacheDir = filepath.Join(m.DataDir, "autocert")
		}
		base, err = DoHTLSConfig("", "", cfg.AutocertDomain, cacheDir)

	case CertModeFiles:
		// Eagerly verify files are readable and valid before starting listeners.
		if _, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile); err != nil {
			return nil, fmt.Errorf("load cert/key files: %w", err)
		}
		base, err = DoHTLSConfig(cfg.CertFile, cfg.KeyFile, "", "")

	case CertModePEM:
		if m.DataDir != "" {
			if err := os.MkdirAll(m.tlsDir(), 0o700); err != nil {
				return nil, err
			}
			cp, kp := m.pastedPEMPaths()
			if err := os.WriteFile(cp, []byte(cfg.CertPEM+"\n"), 0o644); err != nil {
				return nil, err
			}
			if err := os.WriteFile(kp, []byte(cfg.KeyPEM+"\n"), 0o600); err != nil {
				return nil, err
			}
			base, err = DoHTLSConfig(cp, kp, "", "")
		} else {
			cert, perr := tls.X509KeyPair([]byte(cfg.CertPEM), []byte(cfg.KeyPEM))
			if perr != nil {
				return nil, perr
			}
			base = &tls.Config{
				Certificates: []tls.Certificate{cert},
			}
		}

	case CertModeSelfSigned:
		cp, kp := m.selfSignedPaths()
		if _, err := tls.LoadX509KeyPair(cp, kp); err != nil {
			if _, gerr := m.GenerateSelfSigned(cfg.Hostname); gerr != nil {
				return nil, fmt.Errorf("generate self-signed cert: %w", gerr)
			}
		}
		base, err = DoHTLSConfig(cp, kp, "", "")

	default:
		return nil, fmt.Errorf("unsupported cert_mode %q", cfg.CertMode)
	}
	if err != nil {
		return nil, err
	}
	return pqtls.ApplyServer(base, cfg.PQMode), nil
}

// Shutdown stops both DoH and DoT listeners cleanly.
func (m *EncryptedManager) Shutdown() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dohSrv != nil {
		m.dohSrv.Shutdown()
		m.dohSrv = nil
	}
	if m.dotSrv != nil {
		m.dotSrv.Shutdown()
		m.dotSrv = nil
	}
}

// Config returns the current (unredacted) config for persistence.
func (m *EncryptedManager) Config() EncryptedConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// Status returns a sanitized snapshot of config, live listener state, computed URLs, and cert info.
func (m *EncryptedManager) Status() EncryptedStatus {
	m.mu.Lock()
	cfg := m.cfg
	dohRunning := m.dohSrv != nil
	dotRunning := m.dotSrv != nil
	dohBound := m.dohBound
	dotBound := m.dotBound
	dohErr := m.dohErr
	dotErr := m.dotErr
	m.mu.Unlock()

	hasKey := cfg.KeyPEM != ""
	sanitized := cfg
	sanitized.KeyPEM = "" // never send private key back to browser

	host := sanitized.Hostname
	if host == "" && sanitized.AutocertDomain != "" {
		host = sanitized.AutocertDomain
	}
	ips := LocalLANIPs()
	if host == "" && len(ips) > 0 {
		host = ips[0]
	}

	dohPort := sanitized.DOHPort
	if dohPort == 0 {
		dohPort = portFromAddr(sanitized.DOHAddr, 8443)
	}
	dotPort := sanitized.DOTPort
	if dotPort == 0 {
		dotPort = portFromAddr(sanitized.DOTAddr, 853)
	}

	dohURL := ""
	dotHost := ""
	if host != "" {
		if dohPort == 443 {
			dohURL = fmt.Sprintf("https://%s/dns-query", host)
		} else {
			dohURL = fmt.Sprintf("https://%s:%d/dns-query", host, dohPort)
		}
		if dotPort == 853 {
			dotHost = host
		} else {
			dotHost = fmt.Sprintf("%s:%d", host, dotPort)
		}
	}

	pqMode, _ := pqtls.NormalizeMode(sanitized.PQMode)
	sanitized.PQMode = pqMode

	return EncryptedStatus{
		Config:     sanitized,
		HasKeyPEM:  hasKey,
		DOHRunning: dohRunning,
		DOTRunning: dotRunning,
		DOHBound:   dohBound,
		DOTBound:   dotBound,
		DOHError:   dohErr,
		DOTError:   dotErr,
		DOHURL:     dohURL,
		DOTHost:    dotHost,
		Cert:       m.inspectActiveCert(cfg),
		ServerIPs:  ips,
		PQC: pqtls.Status{
			Ready:           true,
			Mode:            pqMode,
			Standard:        pqtls.Standard,
			SupportedGroups: pqtls.SupportedGroupNames(),
			Inbound:         m.pqcTracker.Snapshot(),
			Outbound:        UpstreamPQCStats(),
		},
	}
}

func (m *EncryptedManager) inspectActiveCert(cfg EncryptedConfig) CertInfo {
	switch cfg.CertMode {
	case CertModeAutocert:
		if cfg.AutocertDomain == "" {
			return CertInfo{Error: "Autocert domain not configured"}
		}
		cacheDir := cfg.AutocertCacheDir
		if cacheDir == "" && m.DataDir != "" {
			cacheDir = filepath.Join(m.DataDir, "autocert")
		}
		if b, err := os.ReadFile(filepath.Join(cacheDir, cfg.AutocertDomain)); err == nil {
			if info := inspectCertBytes(b); info.Valid {
				return info
			}
		}
		return CertInfo{
			Valid:   true,
			Subject: cfg.AutocertDomain,
			Issuer:  "Let's Encrypt (issues automatically on first TLS handshake)",
		}
	case CertModeFiles:
		if cfg.CertFile == "" {
			return CertInfo{Error: "No certificate file configured"}
		}
		b, err := os.ReadFile(cfg.CertFile)
		if err != nil {
			return CertInfo{Error: err.Error()}
		}
		return inspectCertBytes(b)
	case CertModePEM:
		if cfg.CertPEM != "" {
			return inspectCertBytes([]byte(cfg.CertPEM))
		}
		cp, _ := m.pastedPEMPaths()
		if b, err := os.ReadFile(cp); err == nil {
			return inspectCertBytes(b)
		}
		return CertInfo{Error: "No PEM certificate uploaded"}
	case CertModeSelfSigned:
		cp, _ := m.selfSignedPaths()
		if b, err := os.ReadFile(cp); err == nil {
			return inspectCertBytes(b)
		}
		return CertInfo{Error: "Self-signed certificate will be generated when enabled"}
	}
	return CertInfo{}
}

func inspectCertBytes(pemData []byte) CertInfo {
	var blk *pem.Block
	rest := pemData
	for {
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		if blk.Type == "CERTIFICATE" {
			break
		}
	}
	if blk == nil {
		return CertInfo{Error: "No CERTIFICATE block found in PEM"}
	}
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		return CertInfo{Error: err.Error()}
	}
	var ipStrs []string
	for _, ip := range cert.IPAddresses {
		ipStrs = append(ipStrs, ip.String())
	}
	days := int(time.Until(cert.NotAfter).Hours() / 24)
	selfSigned := cert.Issuer.String() == cert.Subject.String()
	issuer := cert.Issuer.CommonName
	if issuer == "" && len(cert.Issuer.Organization) > 0 {
		issuer = cert.Issuer.Organization[0]
	}
	subject := cert.Subject.CommonName
	if subject == "" && len(cert.DNSNames) > 0 {
		subject = cert.DNSNames[0]
	}
	return CertInfo{
		Valid:      time.Now().Before(cert.NotAfter) && time.Now().After(cert.NotBefore),
		Subject:    subject,
		Issuer:     issuer,
		KeyAlg:     certKeyAlg(cert),
		DNSNames:   cert.DNSNames,
		IPs:        ipStrs,
		NotAfter:   cert.NotAfter.UTC().Format(time.RFC3339),
		DaysLeft:   days,
		SelfSigned: selfSigned,
	}
}

func certKeyAlg(cert *x509.Certificate) string {
	switch pub := cert.PublicKey.(type) {
	case *ecdsa.PublicKey:
		return "ECDSA " + pub.Curve.Params().Name
	case ed25519.PublicKey:
		return "Ed25519"
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA %d", pub.N.BitLen())
	default:
		return cert.PublicKeyAlgorithm.String()
	}
}

func portFromAddr(addr string, fallback int) int {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return fallback
	}
	n, err := strconv.Atoi(p)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// LocalLANIPs returns non-loopback IPv4 addresses on up interfaces (for cert SANs & .mobileconfig bootstrap).
func LocalLANIPs() []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, ifi := range ifs {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			if v4 := ipNet.IP.To4(); v4 != nil && !v4.IsLoopback() && !v4.IsLinkLocalUnicast() {
				s := v4.String()
				if !seen[s] {
					seen[s] = true
					out = append(out, s)
				}
			}
		}
	}
	return out
}
