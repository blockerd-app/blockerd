package store

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

const (
	ExportFormat  = "blocker-export"
	ExportVersion = 2
)

type ExportServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type ExportList struct {
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}
type ExportCategory struct {
	ID      string   `json:"id"`
	Enabled bool     `json:"enabled"`
	Global  bool     `json:"global"`
	Clients []string `json:"clients,omitempty"`
}
type ExportRule struct {
	Domain  string   `json:"domain"`
	Kind    string   `json:"kind"` // allow | deny
	Global  bool     `json:"global"`
	Clients []string `json:"clients,omitempty"` // ids from the clients section below
}
type ExportClient struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	IPs  []string `json:"ips"`
}

// ExportOptions selects which configuration sections to include in a BlockerD backup.
type ExportOptions struct {
	Lists    bool // blocklist subscriptions + curated categories
	Rules    bool // custom allow/deny rules
	Clients  bool // named clients + client groups + bedtime/focus schedules
	Apps     bool // 1-click app/service blocks + SafeSearch / YouTube Restricted Mode
	LocalDNS bool // custom Local DNS records + conditional forwarding rules + mDNS/LAN config
	Settings bool // upstream DNS, log retention, Encrypted DNS (no private key), Alert Webhooks (no tokens)
	SSO      bool // Admin Portal SSO settings (OIDC / SAML 2.0, without OIDC client secret)
}

// Export is the portable backup document. It never contains API tokens, client tokens,
// TLS private keys, webhook auth tokens, OIDC client secrets, license keys, or query logs.
type Export struct {
	Format        string             `json:"format"`
	Version       int                `json:"version"`
	ExportedAt    string             `json:"exported_at,omitempty"`
	Server        *ExportServer      `json:"server,omitempty"`
	Lists         []ExportList       `json:"lists,omitempty"`
	Categories    []ExportCategory   `json:"categories,omitempty"`
	Rules         []ExportRule       `json:"rules,omitempty"`
	Clients       []ExportClient     `json:"clients,omitempty"`
	Groups        []ClientGroup      `json:"groups,omitempty"`
	Schedules     []Schedule         `json:"schedules,omitempty"`
	Services      []ServicePolicy    `json:"services,omitempty"`
	SafeSearch    []SafeSearchPolicy `json:"safesearch,omitempty"`
	LocalDNS      json.RawMessage    `json:"local_dns,omitempty"`
	Upstreams     *[]string          `json:"upstreams,omitempty"`
	RetainDays    *int               `json:"retain_days,omitempty"`
	EncryptedDNS  json.RawMessage    `json:"encrypted_dns,omitempty"`
	AlertWebhooks json.RawMessage    `json:"alert_webhooks,omitempty"`
	SSO           *SSOConfig         `json:"sso,omitempty"`
}

func (s *Store) Export(lists, rules bool) (Export, error) {
	return s.ExportWithOptions(ExportOptions{Lists: lists, Rules: rules})
}

func (s *Store) ExportWithOptions(opts ExportOptions) (Export, error) {
	ex := Export{Format: ExportFormat, Version: ExportVersion, ExportedAt: time.Now().UTC().Format(time.RFC3339)}
	used := map[string]bool{}
	if opts.Lists {
		ls, err := s.UserLists()
		if err != nil {
			return ex, err
		}
		for _, l := range ls {
			ex.Lists = append(ex.Lists, ExportList{URL: l.URL, Enabled: l.Enabled})
		}
		cats, err := s.CategoryStates()
		if err != nil {
			return ex, err
		}
		for _, c := range cats {
			if !c.Enabled {
				continue
			}
			ex.Categories = append(ex.Categories, ExportCategory{
				ID: c.ID, Enabled: c.Enabled, Global: c.Global, Clients: c.Clients,
			})
			for _, cid := range c.Clients {
				used[cid] = true
			}
		}
	}
	if opts.Rules {
		rs, err := s.Rules()
		if err != nil {
			return ex, err
		}
		for _, r := range rs {
			ex.Rules = append(ex.Rules, ExportRule{Domain: r.Domain, Kind: r.Kind, Global: r.Global, Clients: r.Clients})
			for _, c := range r.Clients {
				used[c] = true
			}
		}
	}
	if opts.Clients {
		groups, err := s.ClientGroups()
		if err != nil {
			return ex, err
		}
		for _, g := range groups {
			ex.Groups = append(ex.Groups, g)
			for _, cid := range g.Clients {
				used[cid] = true
			}
		}
		scheds, err := s.Schedules()
		if err != nil {
			return ex, err
		}
		for _, sc := range scheds {
			sc.ActiveNow = false
			ex.Schedules = append(ex.Schedules, sc)
			for _, cid := range sc.ClientIDs {
				used[cid] = true
			}
		}
	}
	if opts.Apps {
		svcs, err := s.ServicePolicies()
		if err != nil {
			return ex, err
		}
		for _, p := range svcs {
			if !p.Enabled {
				continue
			}
			ex.Services = append(ex.Services, p)
			for _, cid := range p.ClientIDs {
				used[cid] = true
			}
		}
		ss, err := s.SafeSearchPolicies()
		if err != nil {
			return ex, err
		}
		for _, p := range ss {
			if !p.Enabled {
				continue
			}
			ex.SafeSearch = append(ex.SafeSearch, p)
			for _, cid := range p.ClientIDs {
				used[cid] = true
			}
		}
	}
	if opts.Clients || len(used) > 0 {
		cs, err := s.Clients()
		if err != nil {
			return ex, err
		}
		for _, c := range cs {
			if used[c.ID] || (opts.Clients && !c.Auto) {
				ex.Clients = append(ex.Clients, ExportClient{ID: c.ID, Name: c.Name, IPs: c.IPs})
			}
		}
	}
	if opts.LocalDNS {
		if raw, err := s.Setting("local_dns"); err == nil && strings.TrimSpace(raw) != "" {
			if json.Valid([]byte(raw)) {
				ex.LocalDNS = json.RawMessage(raw)
			}
		}
	}
	if opts.Settings {
		if ups, ok, err := s.Upstreams(); err == nil && ok {
			cp := append([]string(nil), ups...)
			ex.Upstreams = &cp
		}
		if rawRet, err := s.Setting("retain_days"); err == nil && strings.TrimSpace(rawRet) != "" {
			if days := s.RetainDays(0); days > 0 {
				ex.RetainDays = &days
			}
		}
	}
	if opts.SSO {
		if rawSSO, err := s.Setting("sso_config"); err == nil && strings.TrimSpace(rawSSO) != "" {
			if cfg, err := s.SSOConfig(); err == nil && ssoConfigured(cfg) {
				cfg.OIDCClientSecret = "" // never export OIDC client secret
				ex.SSO = &cfg
			}
		}
	}
	return ex, nil
}

func ssoConfigured(cfg SSOConfig) bool {
	return cfg.Enabled ||
		strings.TrimSpace(cfg.Provider) != "" ||
		strings.TrimSpace(cfg.OIDCIssuer) != "" ||
		strings.TrimSpace(cfg.OIDCClientID) != "" ||
		strings.TrimSpace(cfg.SAMLIdPEntityID) != "" ||
		strings.TrimSpace(cfg.SAMLIdPSSOURL) != "" ||
		strings.TrimSpace(cfg.SAMLIdPMetadataURL) != "" ||
		len(cfg.AdminGroups) > 0 ||
		len(cfg.ReadOnlyGroups) > 0
}

type ListsResult struct {
	Added    int      `json:"added"`
	Existing int      `json:"existing"` // already present: left exactly as they are
	Invalid  []string `json:"invalid"`
}
type RuleProblem struct {
	Domain string `json:"domain"`
	Error  string `json:"error"`
}
type RulesResult struct {
	Added     int           `json:"added"`
	Merged    int           `json:"merged"`    // existing rule widened (made global, or clients added)
	Unchanged int           `json:"unchanged"` // already identical
	Invalid   []RuleProblem `json:"invalid"`
}
type ClientsResult struct {
	Matched int `json:"matched"` // found here by id, IP or name
	Created int `json:"created"` // new, named, no token: it enrolls itself when the device connects
}
type GroupsImportResult struct {
	Added  int `json:"added"`
	Merged int `json:"merged"`
}
type SchedulesImportResult struct {
	Added    int `json:"added"`
	Existing int `json:"existing"`
}
type AppsImportResult struct {
	ServicesAdded   int `json:"services_added"`
	SafeSearchAdded int `json:"safesearch_added"`
}
type LocalDNSBackupResult struct {
	RecordsAdded    int  `json:"records_added"`
	RecordsExisting int  `json:"records_existing"`
	RulesAdded      int  `json:"rules_added"`
	ConfigUpdated   bool `json:"config_updated"`
}
type SettingsImportResult struct {
	UpstreamsUpdated    bool `json:"upstreams_updated"`
	RetainDaysUpdated   bool `json:"retain_days_updated"`
	EncryptedDNSUpdated bool `json:"encrypted_dns_updated"`
	WebhooksAdded       int  `json:"webhooks_added"`
	WebhooksExisting    int  `json:"webhooks_existing"`
}
type SSOImportResult struct {
	Updated  bool   `json:"updated"`
	Provider string `json:"provider,omitempty"`
	Enabled  bool   `json:"enabled"`
}
type ImportResult struct {
	DryRun    bool                   `json:"dry_run"`
	Lists     ListsResult            `json:"lists"`
	Rules     RulesResult            `json:"rules"`
	Clients   ClientsResult          `json:"clients"`
	Groups    *GroupsImportResult    `json:"groups,omitempty"`
	Schedules *SchedulesImportResult `json:"schedules,omitempty"`
	Apps      *AppsImportResult      `json:"apps,omitempty"`
	LocalDNS  *LocalDNSBackupResult  `json:"local_dns,omitempty"`
	Settings  *SettingsImportResult  `json:"settings,omitempty"`
	SSO       *SSOImportResult       `json:"sso,omitempty"`
	Warnings  []string               `json:"warnings,omitempty"`
}

func okID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c == '-') {
			return false
		}
	}
	return true
}

// Import merges a document into this server in one transaction (all or nothing).
//
//   - lists: new URLs are added with their enabled flag; existing ones are not touched.
//   - rules: a new (pattern, action) is added with its scope; an existing one is only
//     widened: made global if the import says so, plus the imported clients.
//   - clients: each is matched by id, then by any IP, then by name; otherwise created.
//   - nothing is ever removed or disabled.
//
// norm validates and normalises a rule pattern. With dryRun the result is computed and rolled back.
func (s *Store) Import(in Export, dryRun bool, norm func(string) (string, error)) (*ImportResult, error) {
	res := &ImportResult{DryRun: dryRun, Lists: ListsResult{Invalid: []string{}}, Rules: RulesResult{Invalid: []RuleProblem{}}}

	// Pre-read existing groups, schedules, services & SafeSearch BEFORE starting tx
	// because SQLite write DB uses MaxOpenConns(1).
	var (
		preGroups []ClientGroup
		preScheds []Schedule
		preSvcs   map[string]ServicePolicy
		preSS     map[string]SafeSearchPolicy
	)
	if len(in.Groups) > 0 {
		preGroups, _ = s.ClientGroups()
	}
	if len(in.Schedules) > 0 {
		preScheds, _ = s.Schedules()
	}
	if len(in.Services) > 0 {
		preSvcs, _ = s.ServicePolicies()
	}
	if len(in.SafeSearch) > 0 {
		preSS, _ = s.SafeSearchPolicies()
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var newIPs []string

	idMap := map[string]string{} // id in the document -> id here
	for _, c := range in.Clients {
		local, created, ips, err := importClient(tx, c)
		if err != nil {
			return nil, err
		}
		idMap[c.ID] = local
		if created {
			res.Clients.Created++
			newIPs = append(newIPs, ips...)
		} else {
			res.Clients.Matched++
		}
	}

	for _, l := range in.Lists {
		u := strings.TrimSpace(l.URL)
		pu, e := url.Parse(u)
		if e != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" {
			res.Lists.Invalid = append(res.Lists.Invalid, l.URL)
			continue
		}
		ins, err := tx.Exec(`INSERT INTO lists(url,enabled) VALUES(?,?) ON CONFLICT DO NOTHING`, u, b2i(l.Enabled))
		if err != nil {
			return nil, err
		}
		if n, _ := ins.RowsAffected(); n > 0 {
			res.Lists.Added++
		} else {
			res.Lists.Existing++
		}
	}

	for _, c := range in.Categories {
		if !c.Enabled || strings.TrimSpace(c.ID) == "" {
			continue
		}
		var mapped []string
		for _, cid := range c.Clients {
			if local, ok := idMap[cid]; ok {
				mapped = append(mapped, local)
			} else if clientExists(tx, cid) {
				mapped = append(mapped, cid)
			}
		}
		if !c.Global && len(mapped) == 0 {
			continue
		}
		var existedEn, existedGl int
		err := tx.QueryRow(`SELECT enabled, global FROM category_scopes WHERE category=?`, c.ID).Scan(&existedEn, &existedGl)
		switch {
		case err == sql.ErrNoRows:
			if _, err := tx.Exec(`INSERT INTO category_scopes(category,enabled,global) VALUES(?,1,?)`, c.ID, b2i(c.Global)); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		default:
			newGl := existedGl == 1 || c.Global
			if _, err := tx.Exec(`UPDATE category_scopes SET enabled=1, global=? WHERE category=?`, b2i(newGl), c.ID); err != nil {
				return nil, err
			}
		}
		for _, cid := range mapped {
			if _, err := tx.Exec(`INSERT INTO category_clients(category,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`, c.ID, cid); err != nil {
				return nil, err
			}
		}
	}

	bad := func(domain, msg string) {
		res.Rules.Invalid = append(res.Rules.Invalid, RuleProblem{Domain: domain, Error: msg})
	}
	for _, r := range in.Rules {
		domain, e := norm(r.Domain)
		switch {
		case e != nil:
			bad(r.Domain, e.Error())
			continue
		case r.Kind != "allow" && r.Kind != "deny":
			bad(r.Domain, "action must be allow or deny")
			continue
		}
		var mapped []string
		for _, cid := range r.Clients {
			if local, ok := idMap[cid]; ok {
				mapped = append(mapped, local)
			} else if clientExists(tx, cid) {
				mapped = append(mapped, cid)
			}
		}
		if !r.Global && len(mapped) == 0 {
			bad(r.Domain, "limited to clients this server does not know")
			continue
		}
		var id int64
		var g int
		err := tx.QueryRow(`SELECT id, global FROM rules_v2 WHERE domain=? AND kind=?`, domain, r.Kind).Scan(&id, &g)
		existed, changed := err == nil, false
		switch {
		case err == sql.ErrNoRows:
			if err := tx.QueryRow(`INSERT INTO rules_v2(domain,kind,global) VALUES(?,?,?) RETURNING id`, domain, r.Kind, b2i(r.Global)).Scan(&id); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		case r.Global && g == 0:
			if _, err := tx.Exec(`UPDATE rules_v2 SET global=1 WHERE id=?`, id); err != nil {
				return nil, err
			}
			changed = true
		}
		for _, c := range mapped {
			ins, err := tx.Exec(`INSERT INTO rule_clients(rule_id,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`, id, c)
			if err != nil {
				return nil, err
			}
			if n, _ := ins.RowsAffected(); n > 0 && existed {
				changed = true
			}
		}
		switch {
		case !existed:
			res.Rules.Added++
		case changed:
			res.Rules.Merged++
		default:
			res.Rules.Unchanged++
		}
	}

	// Merge Client Groups (remapping imported client IDs through idMap)
	groupIDMap := map[string]string{}
	if len(in.Groups) > 0 {
		gr := &GroupsImportResult{}
		existingByID := map[string]ClientGroup{}
		existingByName := map[string]ClientGroup{}
		for _, g := range preGroups {
			existingByID[g.ID] = g
			existingByName[strings.ToLower(strings.TrimSpace(g.Name))] = g
		}
		for _, g := range in.Groups {
			name := strings.TrimSpace(g.Name)
			if name == "" {
				continue
			}
			mappedClients := remapIDs(g.Clients, idMap, tx)
			cats := normalizeStringSlice(g.Categories)
			color := strings.ToLower(strings.TrimSpace(g.Color))
			if !validGroupColors[color] {
				color = "periwinkle"
			}
			ex, found := existingByID[g.ID]
			if !found {
				ex, found = existingByName[strings.ToLower(name)]
			}
			if found {
				groupIDMap[g.ID] = ex.ID
				if !dryRun {
					mergedClients := normalizeStringSlice(append(ex.Clients, mappedClients...))
					mergedCats := normalizeStringSlice(append(ex.Categories, cats...))
					cJSON, _ := json.Marshal(mergedClients)
					catJSON, _ := json.Marshal(mergedCats)
					if _, err := tx.Exec(`UPDATE client_groups SET clients_json=?, categories_json=? WHERE id=?`,
						string(cJSON), string(catJSON), ex.ID); err != nil {
						return nil, err
					}
				}
				gr.Merged++
			} else {
				gid := g.ID
				if !okID(gid) {
					gid = newID()
				}
				groupIDMap[g.ID] = gid
				if !dryRun {
					cJSON, _ := json.Marshal(mappedClients)
					catJSON, _ := json.Marshal(cats)
					if _, err := tx.Exec(`INSERT INTO client_groups(id, name, color, description, clients_json, categories_json, created_at) VALUES(?,?,?,?,?,?,?)`,
						gid, name, color, strings.TrimSpace(g.Description), string(cJSON), string(catJSON), time.Now().Unix()); err != nil {
						return nil, err
					}
				}
				gr.Added++
			}
		}
		res.Groups = gr
	}

	// Merge Bedtime / Focus Schedules (remapping group & client IDs)
	if len(in.Schedules) > 0 {
		sr := &SchedulesImportResult{}
		existingByID := map[string]bool{}
		existingByName := map[string]bool{}
		for _, sc := range preScheds {
			existingByID[sc.ID] = true
			existingByName[strings.ToLower(strings.TrimSpace(sc.Name))] = true
		}
		for _, sc := range in.Schedules {
			name := strings.TrimSpace(sc.Name)
			if name == "" {
				continue
			}
			if existingByID[sc.ID] || existingByName[strings.ToLower(name)] {
				sr.Existing++
				continue
			}
			days, err := normalizeDays(sc.Days)
			if err != nil {
				continue
			}
			_, startNorm, err1 := ParseHHMM(sc.StartTime)
			_, endNorm, err2 := ParseHHMM(sc.EndTime)
			if err1 != nil || err2 != nil {
				continue
			}
			action := strings.ToLower(strings.TrimSpace(sc.Action))
			if action != "block_categories" && action != "block_domains" && action != "block_all" {
				continue
			}
			var mappedGroups []string
			for _, gid := range sc.GroupIDs {
				if mg, ok := groupIDMap[gid]; ok {
					mappedGroups = append(mappedGroups, mg)
				} else {
					mappedGroups = append(mappedGroups, gid)
				}
			}
			mappedGroups = normalizeStringSlice(mappedGroups)
			mappedClients := remapIDs(sc.ClientIDs, idMap, tx)
			sid := sc.ID
			if !okID(sid) {
				sid = newID()
			}
			if !dryRun {
				daysJSON, _ := json.Marshal(days)
				gJSON, _ := json.Marshal(mappedGroups)
				cJSON, _ := json.Marshal(mappedClients)
				catJSON, _ := json.Marshal(normalizeStringSlice(sc.Categories))
				domJSON, _ := json.Marshal(normalizeStringSlice(sc.Domains))
				if _, err := tx.Exec(`INSERT INTO schedules(id, name, enabled, days_json, start_time, end_time, timezone, global, group_ids_json, client_ids_json, action, categories_json, domains_json, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
					sid, name, b2i(sc.Enabled), string(daysJSON), startNorm, endNorm, strings.TrimSpace(sc.Timezone),
					b2i(sc.Global), string(gJSON), string(cJSON), action, string(catJSON), string(domJSON), time.Now().Unix()); err != nil {
					return nil, err
				}
			}
			existingByName[strings.ToLower(name)] = true
			sr.Added++
		}
		res.Schedules = sr
	}

	// Merge 1-Click App Blocking & SafeSearch policies
	if len(in.Services) > 0 || len(in.SafeSearch) > 0 {
		ar := &AppsImportResult{}
		if len(in.Services) > 0 {
			curSvcs := preSvcs
			if curSvcs == nil {
				curSvcs = map[string]ServicePolicy{}
			}
			for _, p := range in.Services {
				p.ID = strings.ToLower(strings.TrimSpace(p.ID))
				if p.ID == "" || !p.Enabled {
					continue
				}
				if ex, ok := curSvcs[p.ID]; ok && ex.Enabled && ex.Global {
					continue
				}
				p.ClientIDs = remapIDs(p.ClientIDs, idMap, tx)
				p.GroupIDs = remapStrings(p.GroupIDs, groupIDMap)
				if ex, ok := curSvcs[p.ID]; ok && ex.Enabled {
					p.Global = p.Global || ex.Global
					p.ClientIDs = normalizeStringSlice(append(ex.ClientIDs, p.ClientIDs...))
					p.GroupIDs = normalizeStringSlice(append(ex.GroupIDs, p.GroupIDs...))
				}
				if p.Global {
					p.ClientIDs, p.GroupIDs = []string{}, []string{}
				}
				if !p.Global && len(p.ClientIDs) == 0 && len(p.GroupIDs) == 0 {
					continue
				}
				curSvcs[p.ID] = p
				ar.ServicesAdded++
			}
			if !dryRun && ar.ServicesAdded > 0 {
				list := make([]ServicePolicy, 0, len(curSvcs))
				for _, v := range curSvcs {
					list = append(list, v)
				}
				if b, err := json.Marshal(list); err == nil {
					if _, err := tx.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, blockedServicesKey, string(b)); err != nil {
						return nil, err
					}
				}
			}
		}
		if len(in.SafeSearch) > 0 {
			curSS := preSS
			if curSS == nil {
				curSS = map[string]SafeSearchPolicy{}
			}
			for _, p := range in.SafeSearch {
				p.ID = strings.ToLower(strings.TrimSpace(p.ID))
				if p.ID == "" || !p.Enabled {
					continue
				}
				if p.Mode != "moderate" {
					p.Mode = "strict"
				}
				if ex, ok := curSS[p.ID]; ok && ex.Enabled && ex.Global {
					continue
				}
				p.ClientIDs = remapIDs(p.ClientIDs, idMap, tx)
				p.GroupIDs = remapStrings(p.GroupIDs, groupIDMap)
				if ex, ok := curSS[p.ID]; ok && ex.Enabled {
					p.Global = p.Global || ex.Global
					p.ClientIDs = normalizeStringSlice(append(ex.ClientIDs, p.ClientIDs...))
					p.GroupIDs = normalizeStringSlice(append(ex.GroupIDs, p.GroupIDs...))
				}
				if p.Global {
					p.ClientIDs, p.GroupIDs = []string{}, []string{}
				}
				if !p.Global && len(p.ClientIDs) == 0 && len(p.GroupIDs) == 0 {
					continue
				}
				curSS[p.ID] = p
				ar.SafeSearchAdded++
			}
			if !dryRun && ar.SafeSearchAdded > 0 {
				list := make([]SafeSearchPolicy, 0, len(curSS))
				for _, v := range curSS {
					list = append(list, v)
				}
				if b, err := json.Marshal(list); err == nil {
					if _, err := tx.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, safeSearchKey, string(b)); err != nil {
						return nil, err
					}
				}
			}
		}
		res.Apps = ar
	}

	if dryRun {
		return res, nil // deferred rollback
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, ip := range newIPs {
		s.markKnown(ip, true)
	}
	return res, nil
}

func remapIDs(ids []string, idMap map[string]string, tx *sqlTx) []string {
	var out []string
	seen := map[string]bool{}
	for _, cid := range ids {
		mapped := cid
		if local, ok := idMap[cid]; ok {
			mapped = local
		} else if !clientExists(tx, cid) {
			continue
		}
		if !seen[mapped] {
			seen[mapped] = true
			out = append(out, mapped)
		}
	}
	return out
}

func remapStrings(ids []string, m map[string]string) []string {
	var out []string
	for _, id := range ids {
		if v, ok := m[id]; ok {
			out = append(out, v)
		} else {
			out = append(out, id)
		}
	}
	return normalizeStringSlice(out)
}

func importClient(tx *sqlTx, c ExportClient) (id string, created bool, added []string, err error) {
	if c.ID != "" && clientExists(tx, c.ID) {
		return c.ID, false, nil, nil
	}
	var ips []string
	for _, raw := range c.IPs {
		if ip := model.NormIP(raw); ip != "" {
			ips = append(ips, ip)
		}
	}
	for _, ip := range ips {
		e := tx.QueryRow(`SELECT client_id FROM client_ips WHERE ip=?`, ip).Scan(&id)
		if e == nil {
			return id, false, nil, nil
		} else if e != sql.ErrNoRows {
			return "", false, nil, e
		}
	}
	name := strings.TrimSpace(c.Name)
	if name != "" {
		e := tx.QueryRow(`SELECT id FROM clients WHERE auto=0 AND LOWER(name)=LOWER(?)`, name).Scan(&id)
		if e == nil {
			return id, false, nil, nil
		} else if e != sql.ErrNoRows {
			return "", false, nil, e
		}
	}
	id = c.ID
	if !okID(id) {
		id = newID()
	}
	if name == "" {
		name = "imported-" + id[:min(6, len(id))]
	}
	if _, err = tx.Exec(`INSERT INTO clients(id,name,auto,last_seen) VALUES(?,?,0,0)`, id, name); err != nil {
		return "", false, nil, err
	}
	for _, ip := range ips {
		if _, err = tx.Exec(`INSERT INTO client_ips(ip,client_id) VALUES(?,?) ON CONFLICT DO NOTHING`, ip, id); err != nil {
			return "", false, nil, err
		}
		added = append(added, ip)
	}
	return id, true, added, nil
}
