package store

import (
	"strings"
)

// BreakdownSlice is one named segment of a query breakdown chart.
type BreakdownSlice struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// QueryBreakdown aggregates resolution outcomes, DNS query types, and upstream
// destinations for a filtered slice of the query log.
type QueryBreakdown struct {
	Total     int64            `json:"total"`
	Outcomes  []BreakdownSlice `json:"outcomes"`
	QTypes    []BreakdownSlice `json:"qtypes"`
	Upstreams []BreakdownSlice `json:"upstreams"`
}

func buildFilterWhere(f QueryFilter, sinceMs int64) (string, []any, bool) {
	var conds []string
	var args []any
	if sinceMs > 0 {
		conds = append(conds, "ts >= ?")
		args = append(args, sinceMs)
	}
	if f.Restrict {
		if len(f.IPs) == 0 {
			return "", nil, true
		}
		conds = append(conds, "client IN (?"+strings.Repeat(",?", len(f.IPs)-1)+")")
		for _, ip := range f.IPs {
			args = append(args, ip)
		}
	}
	if f.Search != "" {
		conds = append(conds, `domain LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(strings.ToLower(f.Search))+"%")
	}
	if f.Blocked != nil {
		conds = append(conds, "blocked = ?")
		args = append(args, b2i(*f.Blocked))
	}
	if len(conds) == 0 {
		return "", nil, false
	}
	return "WHERE " + strings.Join(conds, " AND "), args, false
}

func collapseTop(items []BreakdownSlice, topN int) []BreakdownSlice {
	if len(items) <= topN {
		return items
	}
	out := make([]BreakdownSlice, 0, topN+1)
	out = append(out, items[:topN]...)
	var other int64
	for _, it := range items[topN:] {
		other += it.Count
	}
	if other > 0 {
		out = append(out, BreakdownSlice{Name: "Other", Count: other})
	}
	return out
}

// Breakdown computes resolution outcomes, query types, and upstream server
// distribution for queries matching f (and optionally ts >= sinceMs).
func (s *Store) Breakdown(f QueryFilter, sinceMs int64) (QueryBreakdown, error) {
	res := QueryBreakdown{
		Outcomes:  []BreakdownSlice{},
		QTypes:    []BreakdownSlice{},
		Upstreams: []BreakdownSlice{},
	}
	where, args, empty := buildFilterWhere(f, sinceMs)
	if empty {
		return res, nil
	}

	// 1. Resolution outcomes (Cached / Forwarded / Blocked / Local DNS).
	const localExpr = `(upstream IN ('local-record', 'builtin', 'mdns', 'local-forward', 'local-nxdomain') OR upstream LIKE 'local%' OR upstream LIKE 'rule:%')`
	var total, blocked, cached, localDNS, forwarded int64
	outcomeSQL := `SELECT
		COUNT(*),
		COALESCE(SUM(CASE WHEN blocked = 1 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN blocked = 0 AND cached = 1 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN blocked = 0 AND cached = 0 AND ` + localExpr + ` THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN blocked = 0 AND cached = 0 AND NOT ` + localExpr + ` THEN 1 ELSE 0 END), 0)
		FROM queries ` + where
	if err := s.readDB().QueryRow(outcomeSQL, args...).Scan(&total, &blocked, &cached, &localDNS, &forwarded); err != nil {
		return res, err
	}
	res.Total = total
	if total == 0 {
		return res, nil
	}
	if cached > 0 {
		res.Outcomes = append(res.Outcomes, BreakdownSlice{Name: "Cached", Count: cached})
	}
	if forwarded > 0 {
		res.Outcomes = append(res.Outcomes, BreakdownSlice{Name: "Forwarded", Count: forwarded})
	}
	if blocked > 0 {
		res.Outcomes = append(res.Outcomes, BreakdownSlice{Name: "Blocked", Count: blocked})
	}
	if localDNS > 0 {
		res.Outcomes = append(res.Outcomes, BreakdownSlice{Name: "Local DNS", Count: localDNS})
	}

	// 2. Query types (A, AAAA, HTTPS, PTR, ...).
	qtSQL := `SELECT CASE WHEN qtype IS NULL OR qtype = '' THEN 'Other' ELSE qtype END AS qt, COUNT(*) AS c
		FROM queries ` + where + ` GROUP BY qt ORDER BY c DESC`
	qtRows, err := s.readDB().Query(qtSQL, args...)
	if err != nil {
		return res, err
	}
	defer qtRows.Close()
	var qtypes []BreakdownSlice
	for qtRows.Next() {
		var it BreakdownSlice
		if err := qtRows.Scan(&it.Name, &it.Count); err != nil {
			return res, err
		}
		if it.Count > 0 {
			qtypes = append(qtypes, it)
		}
	}
	if err := qtRows.Err(); err != nil {
		return res, err
	}
	res.QTypes = collapseTop(qtypes, 5)

	// 3. Upstream / local destinations (for non-blocked, non-cached queries).
	upWhere := where
	if upWhere == "" {
		upWhere = "WHERE blocked = 0 AND cached = 0 AND upstream <> ''"
	} else {
		upWhere += " AND blocked = 0 AND cached = 0 AND upstream <> ''"
	}
	upSQL := `SELECT upstream, COUNT(*) AS c FROM queries ` + upWhere + ` GROUP BY upstream ORDER BY c DESC`
	upRows, err := s.readDB().Query(upSQL, args...)
	if err != nil {
		return res, err
	}
	defer upRows.Close()
	var upstreams []BreakdownSlice
	for upRows.Next() {
		var it BreakdownSlice
		if err := upRows.Scan(&it.Name, &it.Count); err != nil {
			return res, err
		}
		if it.Count > 0 {
			upstreams = append(upstreams, it)
		}
	}
	if err := upRows.Err(); err != nil {
		return res, err
	}
	res.Upstreams = collapseTop(upstreams, 5)

	return res, nil
}
