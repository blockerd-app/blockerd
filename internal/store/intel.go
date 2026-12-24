package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// ThreatEvent is a persisted AI/ML threat detection finding.
type ThreatEvent struct {
	ID        int64    `json:"id"`
	TS        int64    `json:"ts"` // unix milliseconds
	Domain    string   `json:"domain"`
	Apex      string   `json:"apex"`
	Client    string   `json:"client"`
	Kind      string   `json:"kind"`      // dga | tunneling | phishing | beacon | anomaly
	Score     int      `json:"score"`     // 0..100
	Action    string   `json:"action"`    // alerted | auto_blocked | blocked | allowed | dismissed
	Reasons   []string `json:"reasons"`   // human-readable signals
	AIVerdict string   `json:"ai_verdict,omitempty"`
	Status    string   `json:"status"` // open | resolved | dismissed
}

type ThreatFilter struct {
	Kind      string
	Status    string
	Search    string
	ClientIPs []string
	Limit     int
	Offset    int
}

type ThreatSummary struct {
	Open            int            `json:"open"`
	AutoBlocked     int            `json:"auto_blocked"`
	Total24h        int            `json:"total_24h"`
	AffectedClients int            `json:"affected_clients"`
	ByKind          map[string]int `json:"by_kind"`
}

func (s *Store) InsertThreatEvent(e ThreatEvent) (int64, error) {
	if e.TS == 0 {
		e.TS = time.Now().UnixMilli()
	}
	if e.Action == "" {
		e.Action = "alerted"
	}
	if e.Status == "" {
		e.Status = "open"
	}
	reasonsJSON, _ := json.Marshal(e.Reasons)
	var id int64
	err := s.db.QueryRow(
		`INSERT INTO threat_events(ts,domain,apex,client,kind,score,action,reasons,ai_verdict,status)
		 VALUES(?,?,?,?,?,?,?,?,?,?) RETURNING id`,
		e.TS, e.Domain, e.Apex, e.Client, e.Kind, e.Score, e.Action, string(reasonsJSON), e.AIVerdict, e.Status,
	).Scan(&id)
	if err == nil && s.OnThreatEvent != nil {
		e.ID = id
		s.OnThreatEvent(e)
	}
	return id, err
}

func (s *Store) ThreatEventByID(id int64) (ThreatEvent, bool, error) {
	var e ThreatEvent
	var reasonsStr string
	err := s.db.QueryRow(
		`SELECT id,ts,domain,apex,client,kind,score,action,reasons,ai_verdict,status FROM threat_events WHERE id=?`,
		id,
	).Scan(&e.ID, &e.TS, &e.Domain, &e.Apex, &e.Client, &e.Kind, &e.Score, &e.Action, &reasonsStr, &e.AIVerdict, &e.Status)
	if err == sql.ErrNoRows {
		return e, false, nil
	}
	if err != nil {
		return e, false, err
	}
	_ = json.Unmarshal([]byte(reasonsStr), &e.Reasons)
	if e.Reasons == nil {
		e.Reasons = []string{}
	}
	return e, true, nil
}

func (s *Store) ListThreatEvents(f ThreatFilter) ([]ThreatEvent, int, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	var where []string
	var args []any
	if f.Kind != "" && f.Kind != "all" {
		where = append(where, `kind=?`)
		args = append(args, f.Kind)
	}
	if f.Status != "" && f.Status != "all" {
		where = append(where, `status=?`)
		args = append(args, f.Status)
	}
	if q := strings.TrimSpace(strings.ToLower(f.Search)); q != "" {
		where = append(where, `(domain LIKE ? OR apex LIKE ? OR client LIKE ?)`)
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	if f.ClientIPs != nil {
		if len(f.ClientIPs) == 0 {
			return []ThreatEvent{}, 0, nil
		}
		ph := make([]string, len(f.ClientIPs))
		for i, ip := range f.ClientIPs {
			ph[i] = "?"
			args = append(args, ip)
		}
		where = append(where, `client IN (`+strings.Join(ph, ",")+`)`)
	}

	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM threat_events`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	qArgs := append(append([]any(nil), args...), f.Limit, f.Offset)
	rows, err := s.db.Query(
		`SELECT id,ts,domain,apex,client,kind,score,action,reasons,ai_verdict,status
		 FROM threat_events`+clause+` ORDER BY ts DESC, id DESC LIMIT ? OFFSET ?`,
		qArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]ThreatEvent, 0, f.Limit)
	for rows.Next() {
		var e ThreatEvent
		var reasonsStr string
		if err := rows.Scan(&e.ID, &e.TS, &e.Domain, &e.Apex, &e.Client, &e.Kind, &e.Score, &e.Action, &reasonsStr, &e.AIVerdict, &e.Status); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal([]byte(reasonsStr), &e.Reasons)
		if e.Reasons == nil {
			e.Reasons = []string{}
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func (s *Store) UpdateThreatEventAction(id int64, action, status string) error {
	_, err := s.db.Exec(`UPDATE threat_events SET action=?, status=? WHERE id=?`, action, status, id)
	return err
}

func (s *Store) UpdateThreatEventAIVerdict(id int64, verdict string) error {
	_, err := s.db.Exec(`UPDATE threat_events SET ai_verdict=? WHERE id=?`, verdict, id)
	return err
}

func (s *Store) ThreatSummaryStats(since time.Time, clientIPs []string) (ThreatSummary, error) {
	sum := ThreatSummary{ByKind: map[string]int{}}
	sinceMs := since.UnixMilli()

	var scopeClause string
	var scopeArgs []any
	if clientIPs != nil {
		if len(clientIPs) == 0 {
			return sum, nil
		}
		ph := make([]string, len(clientIPs))
		for i, ip := range clientIPs {
			ph[i] = "?"
			scopeArgs = append(scopeArgs, ip)
		}
		scopeClause = ` AND client IN (` + strings.Join(ph, ",") + `)`
	}

	_ = s.db.QueryRow(`SELECT COUNT(*) FROM threat_events WHERE status='open'`+scopeClause, scopeArgs...).Scan(&sum.Open)

	args24 := append([]any{sinceMs}, scopeArgs...)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM threat_events WHERE ts >= ?`+scopeClause, args24...).Scan(&sum.Total24h)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM threat_events WHERE ts >= ? AND action='auto_blocked'`+scopeClause, args24...).Scan(&sum.AutoBlocked)
	_ = s.db.QueryRow(`SELECT COUNT(DISTINCT client) FROM threat_events WHERE ts >= ? AND client != ''`+scopeClause, args24...).Scan(&sum.AffectedClients)

	rows, err := s.db.Query(`SELECT kind, COUNT(*) FROM threat_events WHERE ts >= ?`+scopeClause+` GROUP BY kind`, args24...)
	if err != nil {
		return sum, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var c int
		if err := rows.Scan(&k, &c); err == nil {
			sum.ByKind[k] = c
		}
	}
	return sum, rows.Err()
}

func (s *Store) PruneThreatEvents(olderThan time.Duration) error {
	cutoff := time.Now().Add(-olderThan).UnixMilli()
	_, err := s.db.Exec(`DELETE FROM threat_events WHERE ts < ?`, cutoff)
	return err
}

// ---- AI domain explanation cache ----

func (s *Store) GetAIDomainCache(domain string, maxAge time.Duration) (provider, resultJSON string, ok bool, err error) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	var updated int64
	err = s.db.QueryRow(`SELECT updated, provider, result_json FROM ai_domain_cache WHERE domain=?`, domain).
		Scan(&updated, &provider, &resultJSON)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	if maxAge > 0 && time.Since(time.UnixMilli(updated)) > maxAge {
		return "", "", false, nil
	}
	return provider, resultJSON, true, nil
}

func (s *Store) PutAIDomainCache(domain, provider, resultJSON string) error {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	_, err := s.db.Exec(
		`INSERT INTO ai_domain_cache(domain, updated, provider, result_json) VALUES(?,?,?,?)
		 ON CONFLICT(domain) DO UPDATE SET updated=excluded.updated, provider=excluded.provider, result_json=excluded.result_json`,
		domain, time.Now().UnixMilli(), provider, resultJSON,
	)
	return err
}
