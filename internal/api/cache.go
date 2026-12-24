package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	mdns "github.com/miekg/dns"
)

// GET /api/cache?search=&type=&sort=hits|ttl_asc|ttl_desc|domain&page=1&limit=25
// Returns backwards-compatible {"entries": N} plus aggregate stats and paginated live records.
func (s *Server) cacheInfo(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page := intParam(r, "page", 1)
	limit := min(intParam(r, "limit", 25), 100)
	stats, rows, total := s.Cache.Snapshot(
		q.Get("search"),
		q.Get("type"),
		q.Get("sort"),
		page,
		limit,
	)
	writeJSON(w, map[string]any{
		"entries": stats.Entries,
		"stats":   stats,
		"rows":    rows,
		"total":   total,
		"page":    page,
		"limit":   limit,
	})
}

// POST /api/cache/flush clears every cached DNS answer and every remembered block/allow verdict.
func (s *Server) flushCache(w http.ResponseWriter, r *http.Request) {
	n := s.Cache.Len()
	s.Cache.Flush()
	s.Matcher.FlushDecisions()
	writeJSON(w, map[string]any{"removed": n})
}

// DELETE /api/cache?domain=example.com[&type=A][&subdomains=1]
// Removes the cached answers of one host (every record type unless type is given;
// type may be a name like AAAA or a number). With subdomains=1 names below it go too.
// The domain and type are what the query log shows: no cache key has to be built by hand.
func (s *Server) deleteCache(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(q.Get("domain")), "."))
	if domain == "" || strings.ContainsAny(domain, " /|") {
		fail(w, 400, errors.New("give the host in ?domain=example.com"))
		return
	}
	var qtype uint16
	if t := strings.TrimSpace(q.Get("type")); t != "" {
		if n, ok := mdns.StringToType[strings.ToUpper(t)]; ok {
			qtype = n
		} else if n, err := strconv.Atoi(t); err == nil && n > 0 && n < 65536 {
			qtype = uint16(n)
		} else {
			fail(w, 400, errors.New("unknown record type"))
			return
		}
	}
	writeJSON(w, map[string]any{"removed": s.Cache.Delete(domain, qtype, q.Get("subdomains") == "1")})
}
