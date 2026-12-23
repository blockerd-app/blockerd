package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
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
