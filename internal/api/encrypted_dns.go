package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/blockerd-app/blockerd/internal/dns"
)

const encryptedDNSSettingKey = "encrypted_dns"

func (s *Server) encryptedManager() *dns.EncryptedManager {
	if s.EncryptedDNS != nil {
		return s.EncryptedDNS
	}
	return &dns.EncryptedManager{
		Handler: s.DNS,
		DataDir: s.DataDir,
	}
}

// GET /api/encrypted-dns (viewer): returns sanitized config, live DoH/DoT status, and cert info.
func (s *Server) getEncryptedDNS(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.encryptedManager().Status())
}

// PUT /api/encrypted-dns (admin): validates, live-applies DoH/DoT listeners, and persists config.
func (s *Server) setEncryptedDNS(w http.ResponseWriter, r *http.Request) {
	if s.EncryptedDNS == nil {
		fail(w, 503, errors.New("encrypted DNS manager is not initialized"))
		return
	}
	var req dns.EncryptedConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		fail(w, 400, err)
		return
	}

	// Preserve existing private key when re-saving PEM mode without pasting a new key.
	cur := s.EncryptedDNS.Config()
	if strings.EqualFold(strings.TrimSpace(req.CertMode), dns.CertModePEM) && strings.TrimSpace(req.KeyPEM) == "" && cur.KeyPEM != "" {
		req.KeyPEM = cur.KeyPEM
	}

	if err := s.EncryptedDNS.Apply(req); err != nil {
		fail(w, 400, err)
		return
	}

	saved := s.EncryptedDNS.Config()
	raw, err := json.Marshal(saved)
	if status(w, err) {
		return
	}
	if status(w, s.Store.SetSetting(encryptedDNSSettingKey, string(raw))) {
		return
	}
	s.bumpPolicyRev()
	writeJSON(w, s.EncryptedDNS.Status())
}

// POST /api/encrypted-dns/generate-selfsigned (admin): generates a fresh 10-year ECDSA P-256
// self-signed certificate for the requested (or configured) hostname and local LAN IPs.
func (s *Server) generateSelfSignedCert(w http.ResponseWriter, r *http.Request) {
	if s.EncryptedDNS == nil {
		fail(w, 503, errors.New("encrypted DNS manager is not initialized"))
		return
	}
	var body struct {
		Hostname string `json:"hostname"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body)
	}
	host := strings.TrimSpace(body.Hostname)
	if host == "" {
		host = s.EncryptedDNS.Config().Hostname
	}
	info, err := s.EncryptedDNS.GenerateSelfSigned(host)
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, info)
}

// GET /api/encrypted-dns/mobileconfig (viewer): generates a downloadable Apple iOS/iPadOS/macOS
// encrypted DNS configuration profile (.mobileconfig).
func (s *Server) downloadMobileConfig(w http.ResponseWriter, r *http.Request) {
	mgr := s.encryptedManager()
	st := mgr.Status()
	q := r.URL.Query()

	proto := strings.ToLower(strings.TrimSpace(q.Get("protocol")))
	if proto == "" {
		if st.Config.DOHEnabled || !st.Config.DOTEnabled {
			proto = "doh"
		} else {
			proto = "dot"
		}
	}

	host := strings.TrimSpace(q.Get("hostname"))
	if host == "" {
		host = st.Config.Hostname
		if host == "" {
			host = st.Config.AutocertDomain
		}
		if host == "" && len(st.ServerIPs) > 0 {
			host = st.ServerIPs[0]
		}
	}

	dohURL := strings.TrimSpace(q.Get("doh_url"))
	if dohURL == "" {
		dohURL = st.DOHURL
	}

	profileName := strings.TrimSpace(q.Get("name"))
	if profileName == "" {
		if s.Name != "" {
			profileName = "BlockerD (" + s.Name + ")"
		} else {
			profileName = "BlockerD Encrypted DNS"
		}
	}

	splitCSV := func(raw string) []string {
		var out []string
		for _, p := range strings.Split(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}

	opts := dns.MobileConfigOptions{
		Protocol:        proto,
		Hostname:        host,
		DOHURL:          dohURL,
		ServerAddresses: splitCSV(q.Get("server_ips")),
		ProfileName:     profileName,
		Organization:    "BlockerD",
		OnlySSIDs:       splitCSV(q.Get("ssids")),
		ExcludeSSIDs:    splitCSV(q.Get("exclude_ssids")),
	}
	if len(opts.ServerAddresses) == 0 && len(st.ServerIPs) > 0 {
		opts.ServerAddresses = st.ServerIPs[:1]
	}

	incCert := strings.ToLower(strings.TrimSpace(q.Get("include_cert")))
	if incCert == "1" || incCert == "true" || incCert == "yes" {
		if der, ok := mgr.ActiveCertDER(); ok {
			opts.CertDER = der
		}
	}

	profile, err := dns.GenerateMobileConfig(opts)
	if err != nil {
		fail(w, 400, err)
		return
	}

	w.Header().Set("Content-Type", "application/x-apple-aspen-config")
	w.Header().Set("Content-Disposition", `attachment; filename="blockerd-dns-`+proto+`.mobileconfig"`)
	_, _ = w.Write(profile)
}
