package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/migrate"
	"github.com/blockerd-app/blockerd/internal/store"
)

// GET /api/export[?include=lists,rules]   (admin) -> a downloadable JSON document.
// Lists are exported as sources (URL + enabled), not as the domains inside them.
// Rules carry their scope; client-limited rules bring the clients' names and IPs.
func (s *Server) exportData(w http.ResponseWriter, r *http.Request) {
	lists, rules := true, true
	if inc := strings.TrimSpace(r.URL.Query().Get("include")); inc != "" {
		lists, rules = false, false
		for _, p := range strings.Split(inc, ",") {
			switch strings.TrimSpace(p) {
			case "lists":
				lists = true
			case "rules":
				rules = true
			default:
				fail(w, 400, errors.New("include may contain lists and rules"))
				return
			}
		}
	}
	ex, err := s.Store.Export(lists, rules)
	if status(w, err) {
		return
	}
	ex.Server = &store.ExportServer{ID: s.ID, Name: s.Name}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="blocker-export-%s.json"`, time.Now().Format("20060102-150405")))
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(ex)
}

// POST /api/import[?dry_run=1]   (admin) body: an export document, or just its lists / rules parts.
// Merges: nothing is removed or disabled. dry_run=1 reports what would change and changes nothing.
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
	if !dry {
		if s.Mgr != nil {
			s.Mgr.SyncCatalog(r.Context())
		}
		s.changed() // flush caches; new lists and categories download in the background
	}
	writeJSON(w, res)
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
