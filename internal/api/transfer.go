package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/alerts"
	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/migrate"
	"github.com/blockerd-app/blockerd/internal/store"
)

// GET /api/export[?include=lists,rules,clients,apps,local_dns,settings] (admin)
// Returns a downloadable JSON backup document. Never contains API tokens, client tokens,
// TLS private keys, webhook bearer tokens, license keys, or query logs.
func (s *Server) exportData(w http.ResponseWriter, r *http.Request) {
	opts := store.ExportOptions{
		Lists:    true,
		Rules:    true,
		Clients:  true,
		Apps:     true,
		LocalDNS: true,
		Settings: true,
	}
	if inc := strings.TrimSpace(r.URL.Query().Get("include")); inc != "" {
		opts = store.ExportOptions{}
		for _, p := range strings.Split(inc, ",") {
			switch strings.ToLower(strings.TrimSpace(p)) {
			case "":
			case "lists":
				opts.Lists = true
			case "rules":
				opts.Rules = true
			case "clients":
				opts.Clients = true
			case "apps":
				opts.Apps = true
			case "local_dns":
				opts.LocalDNS = true
			case "settings":
				opts.Settings = true
			default:
				fail(w, 400, errors.New("include may contain lists, rules, clients, apps, local_dns, and settings"))
				return
			}
		}
	}
	ex, err := s.Store.ExportWithOptions(opts)
	if status(w, err) {
		return
	}
	if opts.Settings {
		if s.EncryptedDNS != nil {
			sanitized := s.EncryptedDNS.Status().Config
			sanitized.KeyPEM = "" // never export private TLS key
			if b, err := json.Marshal(sanitized); err == nil {
				ex.EncryptedDNS = b
			}
		} else if raw, err := s.Store.Setting(encryptedDNSSettingKey); err == nil && strings.TrimSpace(raw) != "" {
			var cfg dns.EncryptedConfig
			if json.Unmarshal([]byte(raw), &cfg) == nil {
				cfg.KeyPEM = ""
				if b, err := json.Marshal(cfg); err == nil {
					ex.EncryptedDNS = b
				}
			}
		}
		if s.Alerts != nil {
			hooks, _ := s.Alerts.List()
			if len(hooks) > 0 {
				sanitized := make([]alerts.Webhook, 0, len(hooks))
				for _, h := range hooks {
					h.Token = "" // never export webhook auth tokens
					sanitized = append(sanitized, h)
				}
				if b, err := json.Marshal(sanitized); err == nil {
					ex.AlertWebhooks = b
				}
			}
		}
	}
	ex.Server = &store.ExportServer{ID: s.ID, Name: s.Name}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="blocker-export-%s.json"`, time.Now().Format("20060102-150405")))
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(ex)
}

// POST /api/import[?dry_run=1] (admin) body: a BlockerD backup document (v1 or v2).
// Merges cleanly: nothing is removed or disabled. dry_run=1 previews all changes without modifying state.
func (s *Server) importData(w http.ResponseWriter, r *http.Request) {
	var in store.Export
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&in); err != nil {
		fail(w, 400, fmt.Errorf("not valid JSON: %w", err))
		return
	}
	if in.Format != "" && in.Format != store.ExportFormat {
		fail(w, 400, errors.New("not a Blocker export"))
		return
	}
	if in.Version > store.ExportVersion {
		fail(w, 400, fmt.Errorf("export version %d is newer than this server understands (%d)", in.Version, store.ExportVersion))
		return
	}
	dry := r.URL.Query().Get("dry_run") == "1"
	res, err := s.Store.Import(in, dry, func(raw string) (string, error) {
		n, _, _, err := blocklist.ParseRule(raw)
		return n, err
	})
	if status(w, err) {
		return
	}

	// Merge Local DNS records & Conditional Forwarding rules/config if present
	if len(in.LocalDNS) > 0 && s.LocalDNS != nil {
		lres, warns := s.applyLocalDNSBackup(in.LocalDNS, dry)
		res.LocalDNS = lres
		res.Warnings = append(res.Warnings, warns...)
	}

	// Apply Server Settings (Upstreams, Log Retention, Encrypted DNS, Alert Webhooks) if present
	if in.Upstreams != nil || in.RetainDays != nil || len(in.EncryptedDNS) > 0 || len(in.AlertWebhooks) > 0 {
		sres, warns := s.applySettingsBackup(in, dry)
		res.Settings = sres
		res.Warnings = append(res.Warnings, warns...)
	}

	if !dry {
		if s.Mgr != nil {
			s.Mgr.SyncCatalog(r.Context())
		}
		s.changed() // flush caches; new lists and categories download in the background
		if s.Discoverer != nil && res.Clients.Created > 0 {
			s.Discoverer.TriggerAsync()
		}
	}
	writeJSON(w, res)
}

func (s *Server) applyLocalDNSBackup(raw json.RawMessage, dry bool) (*store.LocalDNSBackupResult, []string) {
	var doc struct {
		Config  localdns.Config   `json:"config"`
		Records []localdns.Record `json:"records"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, []string{"Skipped Local DNS section: invalid format"}
	}
	out := &store.LocalDNSBackupResult{}
	var warns []string

	recRes := s.applyLocalDNSImport(doc.Records, dry)
	out.RecordsAdded = recRes.Added
	out.RecordsExisting = recRes.Existing
	for _, inv := range recRes.Invalid {
		warns = append(warns, fmt.Sprintf("Skipped Local DNS record %q: %s", inv.Domain, inv.Error))
	}

	cur := s.LocalDNS.Config()
	merged := cur
	changed := false

	// Merge Conditional Forwarding rules (avoid duplicating identical zone+server rules)
	ruleSig := func(r localdns.ForwardRule) string {
		return strings.ToLower(strings.Join(r.Zones, ",")) + "->" + strings.Join(r.Servers, ",")
	}
	existingSigs := map[string]bool{}
	for _, r := range cur.Rules {
		existingSigs[ruleSig(r)] = true
	}
	for _, r := range doc.Config.Rules {
		if len(r.Zones) == 0 || len(r.Servers) == 0 {
			continue
		}
		if existingSigs[ruleSig(r)] {
			continue
		}
		merged.Rules = append(merged.Rules, r)
		existingSigs[ruleSig(r)] = true
		out.RulesAdded++
		changed = true
	}

	// Merge LAN router upstream only when current server has none set
	if cur.Upstream == "" && strings.TrimSpace(doc.Config.Upstream) != "" {
		merged.Upstream = doc.Config.Upstream
		changed = true
	}
	// Merge LAN domains union
	domSeen := map[string]bool{}
	for _, d := range merged.Domains {
		domSeen[strings.ToLower(strings.TrimSpace(d))] = true
	}
	for _, d := range doc.Config.Domains {
		dn := strings.ToLower(strings.TrimSpace(d))
		if dn != "" && !domSeen[dn] {
			merged.Domains = append(merged.Domains, dn)
			domSeen[dn] = true
			changed = true
		}
	}
	if changed {
		out.ConfigUpdated = true
		if !dry {
			if err := s.LocalDNS.SetConfig(merged); err != nil {
				out.ConfigUpdated = false
				warns = append(warns, "Could not apply Local DNS forwarding config: "+err.Error())
			}
		}
	}
	return out, warns
}

func (s *Server) applySettingsBackup(in store.Export, dry bool) (*store.SettingsImportResult, []string) {
	out := &store.SettingsImportResult{}
	var warns []string

	if in.Upstreams != nil && len(*in.Upstreams) > 0 {
		norm, err := dns.NormalizeUpstreams(*in.Upstreams)
		if err != nil {
			warns = append(warns, "Skipped upstream DNS servers: "+err.Error())
		} else {
			out.UpstreamsUpdated = true
			if !dry {
				if err := s.Store.SetUpstreams(norm); err != nil {
					out.UpstreamsUpdated = false
					warns = append(warns, "Could not save upstreams: "+err.Error())
				} else if s.DNS != nil {
					s.DNS.SetUpstreams(norm)
				}
			}
		}
	}

	if in.RetainDays != nil && *in.RetainDays >= 1 && *in.RetainDays <= 3650 {
		out.RetainDaysUpdated = true
		if !dry {
			if err := s.Store.SetRetainDays(*in.RetainDays); err != nil {
				out.RetainDaysUpdated = false
				warns = append(warns, "Could not save log retention: "+err.Error())
			}
		}
	}

	if len(in.EncryptedDNS) > 0 {
		var cfg dns.EncryptedConfig
		if err := json.Unmarshal(in.EncryptedDNS, &cfg); err != nil {
			warns = append(warns, "Skipped Encrypted DNS settings: invalid JSON")
		} else {
			out.EncryptedDNSUpdated = true
			if cfg.CertMode == dns.CertModePEM && cfg.KeyPEM == "" {
				warns = append(warns, "Encrypted DNS uses Paste PEM mode: private keys are never exported — re-paste your private key on Settings → Encrypted DNS.")
			}
			if !dry {
				if s.EncryptedDNS != nil {
					cur := s.EncryptedDNS.Config()
					if cfg.CertMode == dns.CertModePEM && cfg.KeyPEM == "" && cur.KeyPEM != "" {
						cfg.KeyPEM = cur.KeyPEM
					}
					if err := s.EncryptedDNS.Apply(cfg); err != nil {
						// Persist config without failing the whole backup restore (e.g. cert files on another host).
						warns = append(warns, "Encrypted DNS config saved but listener not started yet: "+err.Error())
						if b, merr := json.Marshal(cfg); merr == nil {
							_ = s.Store.SetSetting(encryptedDNSSettingKey, string(b))
						}
					} else if b, merr := json.Marshal(s.EncryptedDNS.Config()); merr == nil {
						_ = s.Store.SetSetting(encryptedDNSSettingKey, string(b))
					}
				} else if b, merr := json.Marshal(cfg); merr == nil {
					_ = s.Store.SetSetting(encryptedDNSSettingKey, string(b))
				}
			}
		}
	}

	if len(in.AlertWebhooks) > 0 && s.Alerts != nil {
		var hooks []alerts.Webhook
		if err := json.Unmarshal(in.AlertWebhooks, &hooks); err != nil {
			warns = append(warns, "Skipped Alert Webhooks: invalid JSON")
		} else {
			cur, _ := s.Alerts.List()
			existing := map[string]bool{}
			for _, h := range cur {
				existing[strings.ToLower(h.Provider)+"|"+strings.TrimSpace(h.URL)] = true
			}
			needToken := false
			for _, h := range hooks {
				key := strings.ToLower(strings.TrimSpace(h.Provider)) + "|" + strings.TrimSpace(h.URL)
				if existing[key] {
					out.WebhooksExisting++
					continue
				}
				if h.HasToken && h.Token == "" {
					needToken = true
				}
				h.ID = ""
				if !dry {
					if _, err := s.Alerts.Create(h); err != nil {
						warns = append(warns, fmt.Sprintf("Skipped webhook %q: %v", h.Name, err))
						continue
					}
				}
				existing[key] = true
				out.WebhooksAdded++
			}
			if needToken {
				warns = append(warns, "Webhook auth tokens are stripped from backups for security — re-enter tokens under Settings → Alert Webhooks.")
			}
		}
	}

	return out, warns
}

type LocalDNSImportResult struct {
	Added    int                 `json:"added"`
	Existing int                 `json:"existing"`
	Invalid  []store.RuleProblem `json:"invalid"`
}

type MigrateImportResult struct {
	DryRun       bool                 `json:"dry_run"`
	Source       string               `json:"source"`
	SourceLabel  string               `json:"source_label"`
	Lists        store.ListsResult    `json:"lists"`
	Rules        store.RulesResult    `json:"rules"`
	Clients      store.ClientsResult  `json:"clients"`
	LocalRecords LocalDNSImportResult `json:"local_records"`
	Warnings     []string             `json:"warnings"`
}

// POST /api/import/migrate[?dry_run=1&filename=...] (admin)
// Accepts Pi-hole v5 Teleporter (.tar.gz), Pi-hole v6 Teleporter (.zip / pihole.toml),
// Pi-hole custom.list, or AdGuard Home (AdGuardHome.yaml) as either multipart/form-data
// (field "file") or raw request body. Merges cleanly without deleting existing config.
func (s *Server) importMigrate(w http.ResponseWriter, r *http.Request) {
	const maxUploadBytes = 16 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	var (
		data     []byte
		filename string
		err      error
	)

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err = r.ParseMultipartForm(maxUploadBytes); err != nil {
			fail(w, 400, fmt.Errorf("invalid multipart upload: %w", err))
			return
		}
		f, hdr, ferr := r.FormFile("file")
		if ferr != nil {
			fail(w, 400, errors.New("missing file field in upload"))
			return
		}
		defer f.Close()
		filename = hdr.Filename
		data, err = io.ReadAll(f)
		if err != nil {
			fail(w, 400, fmt.Errorf("read uploaded file: %w", err))
			return
		}
	} else {
		filename = strings.TrimSpace(r.URL.Query().Get("filename"))
		if filename == "" {
			filename = strings.TrimSpace(r.Header.Get("X-Filename"))
		}
		data, err = io.ReadAll(r.Body)
		if err != nil {
			fail(w, 400, fmt.Errorf("read upload body: %w", err))
			return
		}
	}

	bundle, err := migrate.Parse(filename, data)
	if err != nil {
		fail(w, 400, err)
		return
	}

	dry := r.URL.Query().Get("dry_run") == "1"
	res, err := s.Store.Import(bundle.Export, dry, func(raw string) (string, error) {
		n, _, _, err := blocklist.ParseRule(raw)
		return n, err
	})
	if status(w, err) {
		return
	}

	localRes := s.applyLocalDNSImport(bundle.LocalRecords, dry)

	if !dry {
		if s.Mgr != nil {
			s.Mgr.SyncCatalog(r.Context())
		}
		s.changed()
		if s.Discoverer != nil && (localRes.Added > 0 || res.Clients.Created > 0) {
			s.Discoverer.TriggerAsync()
		}
	}

	out := MigrateImportResult{
		DryRun:       dry,
		Source:       bundle.Source,
		SourceLabel:  bundle.SourceLabel,
		Lists:        res.Lists,
		Rules:        res.Rules,
		Clients:      res.Clients,
		LocalRecords: localRes,
		Warnings:     bundle.Warnings,
	}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	writeJSON(w, out)
}

func (s *Server) applyLocalDNSImport(recs []localdns.Record, dryRun bool) LocalDNSImportResult {
	out := LocalDNSImportResult{Invalid: []store.RuleProblem{}}
	if len(recs) == 0 || s.LocalDNS == nil {
		return out
	}

	// Build a lookup set of existing records so exact duplicates are counted as Existing,
	// and use an in-memory Table copy to validate conflicts cleanly during dry-run.
	existing := map[string]bool{}
	cur := s.LocalDNS.Records()
	scratch := localdns.NewTable()
	scratch.Replace(cur)
	for _, r := range cur {
		k := strings.ToLower(r.Name) + "\x00" + strings.ToUpper(r.Type) + "\x00" + strings.ToLower(r.Value)
		existing[k] = true
	}

	for _, rec := range recs {
		k := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rec.Name), ".")) + "\x00" +
			strings.ToUpper(strings.TrimSpace(rec.Type)) + "\x00" +
			strings.ToLower(strings.TrimSpace(rec.Value))
		if existing[k] {
			out.Existing++
			continue
		}
		if _, err := scratch.Add(rec); err != nil {
			out.Invalid = append(out.Invalid, store.RuleProblem{
				Domain: rec.Name,
				Error:  err.Error(),
			})
			continue
		}
		if !dryRun {
			if _, err := s.LocalDNS.AddRecord(rec); err != nil {
				out.Invalid = append(out.Invalid, store.RuleProblem{
					Domain: rec.Name,
					Error:  err.Error(),
				})
				continue
			}
		}
		existing[k] = true
		out.Added++
	}
	return out
}
