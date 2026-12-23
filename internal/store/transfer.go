package store

import (
	"database/sql"
	"net/url"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

const (
	ExportFormat  = "blocker-export"
	ExportVersion = 1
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

// Export is the portable document: block list sources, categories, rules and the clients those
// rules are limited to. It never contains tokens or the query log.
type Export struct {
	Format     string           `json:"format"`
	Version    int              `json:"version"`
	ExportedAt string           `json:"exported_at,omitempty"`
	Server     *ExportServer    `json:"server,omitempty"`
	Lists      []ExportList     `json:"lists,omitempty"`
	Categories []ExportCategory `json:"categories,omitempty"`
	Rules      []ExportRule     `json:"rules,omitempty"`
	Clients    []ExportClient   `json:"clients,omitempty"`
}

func (s *Store) Export(lists, rules bool) (Export, error) {
	ex := Export{Format: ExportFormat, Version: ExportVersion, ExportedAt: time.Now().UTC().Format(time.RFC3339)}
	used := map[string]bool{}
	if lists {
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
	if rules {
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
	if len(used) > 0 {
		cs, err := s.Clients()
		if err != nil {
			return ex, err
		}
		for _, c := range cs {
			if used[c.ID] {
				ex.Clients = append(ex.Clients, ExportClient{ID: c.ID, Name: c.Name, IPs: c.IPs})
			}
		}
	}
	return ex, nil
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
type ImportResult struct {
	DryRun  bool          `json:"dry_run"`
	Lists   ListsResult   `json:"lists"`
	Rules   RulesResult   `json:"rules"`
	Clients ClientsResult `json:"clients"`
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
