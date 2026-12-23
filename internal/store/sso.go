package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// SSOConfig holds the Admin Portal SSO configuration (OIDC or SAML 2.0) and
// group-to-role mapping for Admin and Read-only portal access.
type SSOConfig struct {
	Enabled         bool   `json:"enabled"`
	Provider        string `json:"provider"`          // "" | "oidc" | "saml"
	ProviderName    string `json:"provider_name"`     // Display label on the Login button
	BaseURL         string `json:"base_url"`          // Optional external portal URL (e.g. https://dns.corp.com)
	AllowTokenLogin bool   `json:"allow_token_login"` // Show break-glass API token login option on portal
	SessionHours    int    `json:"session_hours"`     // Cookie session lifetime (1..720 hours)

	// OIDC (OpenID Connect 1.0)
	OIDCIssuer       string `json:"oidc_issuer"`
	OIDCClientID     string `json:"oidc_client_id"`
	OIDCClientSecret string `json:"oidc_client_secret,omitempty"`
	OIDCScopes       string `json:"oidc_scopes"`
	OIDCGroupsClaim  string `json:"oidc_groups_claim"`

	// SAML 2.0
	SAMLEntityID       string `json:"saml_entity_id"`
	SAMLIdPMetadataURL string `json:"saml_idp_metadata_url"`
	SAMLIdPEntityID    string `json:"saml_idp_entity_id"`
	SAMLIdPSSOURL      string `json:"saml_idp_sso_url"`
	SAMLIdPCertPEM     string `json:"saml_idp_cert_pem"`
	SAMLGroupsAttr     string `json:"saml_groups_attr"`
	SAMLEmailAttr      string `json:"saml_email_attr"`
	SAMLNameAttr       string `json:"saml_name_attr"`

	// Role mapping
	AdminGroups    []string `json:"admin_groups"`
	ReadOnlyGroups []string `json:"readonly_groups"`
	DefaultRole    string   `json:"default_role"` // "" (deny unmatched) | "readonly"
}

// SSOSession represents an authenticated portal browser session created via OIDC or SAML.
type SSOSession struct {
	Email     string   `json:"email"`
	Name      string   `json:"name"`
	Role      string   `json:"role"`     // "admin" | "readonly"
	Provider  string   `json:"provider"` // "oidc" | "saml"
	Groups    []string `json:"groups"`
	CreatedAt int64    `json:"created_at"`
	ExpiresAt int64    `json:"expires_at"`
}

func defaultSSOConfig() SSOConfig {
	return SSOConfig{
		AllowTokenLogin: true,
		SessionHours:    12,
		OIDCScopes:      "openid profile email groups",
		OIDCGroupsClaim: "groups",
		SAMLGroupsAttr:  "groups",
		AdminGroups:     []string{},
		ReadOnlyGroups:  []string{},
	}
}

func normalizeSSOConfig(cfg SSOConfig) SSOConfig {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	cfg.ProviderName = strings.TrimSpace(cfg.ProviderName)
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.OIDCIssuer = strings.TrimRight(strings.TrimSpace(cfg.OIDCIssuer), "/")
	cfg.OIDCClientID = strings.TrimSpace(cfg.OIDCClientID)
	cfg.OIDCClientSecret = strings.TrimSpace(cfg.OIDCClientSecret)
	cfg.OIDCScopes = strings.TrimSpace(cfg.OIDCScopes)
	if cfg.OIDCScopes == "" {
		cfg.OIDCScopes = "openid profile email groups"
	}
	cfg.OIDCGroupsClaim = strings.TrimSpace(cfg.OIDCGroupsClaim)
	if cfg.OIDCGroupsClaim == "" {
		cfg.OIDCGroupsClaim = "groups"
	}
	cfg.SAMLEntityID = strings.TrimSpace(cfg.SAMLEntityID)
	cfg.SAMLIdPMetadataURL = strings.TrimSpace(cfg.SAMLIdPMetadataURL)
	cfg.SAMLIdPEntityID = strings.TrimSpace(cfg.SAMLIdPEntityID)
	cfg.SAMLIdPSSOURL = strings.TrimSpace(cfg.SAMLIdPSSOURL)
	cfg.SAMLIdPCertPEM = strings.TrimSpace(cfg.SAMLIdPCertPEM)
	cfg.SAMLGroupsAttr = strings.TrimSpace(cfg.SAMLGroupsAttr)
	if cfg.SAMLGroupsAttr == "" {
		cfg.SAMLGroupsAttr = "groups"
	}
	cfg.SAMLEmailAttr = strings.TrimSpace(cfg.SAMLEmailAttr)
	cfg.SAMLNameAttr = strings.TrimSpace(cfg.SAMLNameAttr)
	if cfg.SessionHours <= 0 {
		cfg.SessionHours = 12
	}
	if cfg.SessionHours > 720 {
		cfg.SessionHours = 720
	}
	cfg.AdminGroups = cleanGroupList(cfg.AdminGroups)
	cfg.ReadOnlyGroups = cleanGroupList(cfg.ReadOnlyGroups)
	cfg.DefaultRole = strings.ToLower(strings.TrimSpace(cfg.DefaultRole))
	if cfg.DefaultRole != "readonly" {
		cfg.DefaultRole = ""
	}
	return cfg
}

func cleanGroupList(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, g := range in {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		key := strings.ToLower(g)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, g)
	}
	return out
}

func (s *Store) SSOConfig() (SSOConfig, error) {
	cfg := defaultSSOConfig()
	raw, err := s.Setting("sso_config")
	if err != nil || raw == "" {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return defaultSSOConfig(), err
	}
	return normalizeSSOConfig(cfg), nil
}

func (s *Store) SetSSOConfig(cfg SSOConfig) error {
	cfg = normalizeSSOConfig(cfg)
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.SetSetting("sso_config", string(b))
}

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CreateSSOSession persists a new browser SSO session and returns the opaque cookie token.
func (s *Store) CreateSSOSession(sess SSOSession, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	now := time.Now().Unix()
	exp := time.Now().Add(ttl).Unix()
	if sess.Groups == nil {
		sess.Groups = []string{}
	}
	groupsJSON, _ := json.Marshal(sess.Groups)

	// Opportunistically prune expired sessions.
	_, _ = s.db.Exec(`DELETE FROM sso_sessions WHERE expires_at <= ?`, now)

	_, err := s.db.Exec(
		`INSERT INTO sso_sessions(token_hash,email,name,role,provider,groups_json,created_at,expires_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		hashSessionToken(raw), sess.Email, sess.Name, sess.Role, sess.Provider, string(groupsJSON), now, exp,
	)
	if err != nil {
		return "", err
	}
	return raw, nil
}

// GetSSOSession returns the session if the cookie token is valid and unexpired.
func (s *Store) GetSSOSession(raw string) (SSOSession, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return SSOSession{}, false, nil
	}
	var sess SSOSession
	var groupsJSON string
	err := s.readDB().QueryRow(
		`SELECT email,name,role,provider,groups_json,created_at,expires_at
		 FROM sso_sessions WHERE token_hash=? AND expires_at > ?`,
		hashSessionToken(raw), time.Now().Unix(),
	).Scan(&sess.Email, &sess.Name, &sess.Role, &sess.Provider, &groupsJSON, &sess.CreatedAt, &sess.ExpiresAt)
	if err == sql.ErrNoRows {
		return SSOSession{}, false, nil
	}
	if err != nil {
		return SSOSession{}, false, err
	}
	_ = json.Unmarshal([]byte(groupsJSON), &sess.Groups)
	if sess.Groups == nil {
		sess.Groups = []string{}
	}
	return sess, true, nil
}

func (s *Store) DeleteSSOSession(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM sso_sessions WHERE token_hash=?`, hashSessionToken(raw))
	return err
}

func (s *Store) DeleteAllSSOSessions() error {
	_, err := s.db.Exec(`DELETE FROM sso_sessions`)
	return err
}

func (s *Store) ActiveSSOSessionCount() int {
	var n int
	_ = s.readDB().QueryRow(`SELECT COUNT(*) FROM sso_sessions WHERE expires_at > ?`, time.Now().Unix()).Scan(&n)
	return n
}
