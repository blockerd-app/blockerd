package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrGroupExists   = errors.New("a group with this name already exists")
	ErrInvalidInput  = errors.New("invalid input")
)

// ClientGroup groups multiple client devices under shared always-on content
// categories and makes them easy to target in time-based schedules.
type ClientGroup struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Color       string   `json:"color"` // periwinkle | sage | rose | amber | slate
	Description string   `json:"description"`
	Clients     []string `json:"clients"`
	Categories  []string `json:"categories"`
	CreatedAt   int64    `json:"created_at"`
}

// Schedule defines a recurring time window (supporting overnight wrap such as
// 21:00 -> 07:00) that enforces categories, specific domains, or a full
// internet bedtime pause on targeted groups, clients, or all devices.
type Schedule struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Enabled    bool     `json:"enabled"`
	Days       []int    `json:"days"`       // 0=Sun .. 6=Sat (matches time.Weekday)
	StartTime  string   `json:"start_time"` // "HH:MM" 24-hour
	EndTime    string   `json:"end_time"`   // "HH:MM" 24-hour
	Timezone   string   `json:"timezone"`   // optional IANA tz; "" = server local time
	Global     bool     `json:"global"`
	GroupIDs   []string `json:"group_ids"`
	ClientIDs  []string `json:"client_ids"`
	Action     string   `json:"action"` // block_categories | block_domains | block_all
	Categories []string `json:"categories"`
	Domains    []string `json:"domains"`
	CreatedAt  int64    `json:"created_at"`
	ActiveNow  bool     `json:"active_now"` // computed at read time
}

var validGroupColors = map[string]bool{
	"periwinkle": true,
	"sage":       true,
	"rose":       true,
	"amber":      true,
	"slate":      true,
}

func normalizeStringSlice(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func normalizeDays(in []int) ([]int, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("%w: select at least one day of the week", ErrInvalidInput)
	}
	seen := make(map[int]bool, len(in))
	out := make([]int, 0, len(in))
	for _, d := range in {
		if d < 0 || d > 6 {
			return nil, fmt.Errorf("%w: day must be between 0 (Sun) and 6 (Sat)", ErrInvalidInput)
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Ints(out)
	return out, nil
}

// ParseHHMM validates and parses "HH:MM" into minutes since midnight [0..1439].
func ParseHHMM(raw string) (int, string, error) {
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		return 0, "", fmt.Errorf("%w: time must be in HH:MM format", ErrInvalidInput)
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, "", fmt.Errorf("%w: invalid time %q (expected 00:00-23:59)", ErrInvalidInput, raw)
	}
	return h*60 + m, fmt.Sprintf("%02d:%02d", h, m), nil
}

// IsActiveAt reports whether schedule sc is enabled and active at instant now.
// Overnight windows (start_time > end_time, e.g. 21:00 -> 07:00) belong to the
// starting day: e.g. Sun-Thu 21:00-07:00 is active Mon 22:30 (Monday in Days)
// and Fri 06:30 (yesterday Thursday in Days), but NOT Sat 06:30.
func (sc Schedule) IsActiveAt(now time.Time) bool {
	if !sc.Enabled || len(sc.Days) == 0 {
		return false
	}
	loc := now.Location()
	if tz := strings.TrimSpace(sc.Timezone); tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	t := now.In(loc)
	startMin, _, err1 := ParseHHMM(sc.StartTime)
	endMin, _, err2 := ParseHHMM(sc.EndTime)
	if err1 != nil || err2 != nil {
		return false
	}
	nowMin := t.Hour()*60 + t.Minute()
	today := int(t.Weekday())

	switch {
	case startMin == endMin:
		// Full 24h on selected days.
		return slices.Contains(sc.Days, today)
	case startMin < endMin:
		// Same-day window [startMin, endMin).
		return slices.Contains(sc.Days, today) && nowMin >= startMin && nowMin < endMin
	default:
		// Overnight wrap: [startMin, 24:00) on today OR [00:00, endMin) from yesterday.
		if nowMin >= startMin {
			return slices.Contains(sc.Days, today)
		}
		if nowMin < endMin {
			yesterday := (today + 6) % 7
			return slices.Contains(sc.Days, yesterday)
		}
		return false
	}
}

func validateGroup(g ClientGroup) (ClientGroup, error) {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" || len(g.Name) > 64 {
		return g, fmt.Errorf("%w: group name must be 1-64 characters", ErrInvalidInput)
	}
	g.Description = strings.TrimSpace(g.Description)
	if len(g.Description) > 240 {
		g.Description = g.Description[:240]
	}
	g.Color = strings.ToLower(strings.TrimSpace(g.Color))
	if !validGroupColors[g.Color] {
		g.Color = "periwinkle"
	}
	g.Clients = normalizeStringSlice(g.Clients)
	g.Categories = normalizeStringSlice(g.Categories)
	return g, nil
}

func validateSchedule(sc Schedule) (Schedule, error) {
	sc.Name = strings.TrimSpace(sc.Name)
	if sc.Name == "" || len(sc.Name) > 80 {
		return sc, fmt.Errorf("%w: schedule name must be 1-80 characters", ErrInvalidInput)
	}
	days, err := normalizeDays(sc.Days)
	if err != nil {
		return sc, err
	}
	sc.Days = days
	_, startNorm, err := ParseHHMM(sc.StartTime)
	if err != nil {
		return sc, err
	}
	_, endNorm, err := ParseHHMM(sc.EndTime)
	if err != nil {
		return sc, err
	}
	sc.StartTime = startNorm
	sc.EndTime = endNorm
	sc.Timezone = strings.TrimSpace(sc.Timezone)
	if sc.Timezone != "" {
		if _, err := time.LoadLocation(sc.Timezone); err != nil {
			return sc, fmt.Errorf("%w: unknown timezone %q", ErrInvalidInput, sc.Timezone)
		}
	}
	sc.Action = strings.TrimSpace(sc.Action)
	switch sc.Action {
	case "block_categories", "block_domains", "block_all":
	default:
		return sc, fmt.Errorf("%w: action must be block_categories, block_domains, or block_all", ErrInvalidInput)
	}
	sc.GroupIDs = normalizeStringSlice(sc.GroupIDs)
	sc.ClientIDs = normalizeStringSlice(sc.ClientIDs)
	sc.Categories = normalizeStringSlice(sc.Categories)
	sc.Domains = normalizeStringSlice(sc.Domains)
	if !sc.Global && len(sc.GroupIDs) == 0 && len(sc.ClientIDs) == 0 {
		return sc, fmt.Errorf("%w: select at least one group, client, or apply to all devices", ErrInvalidInput)
	}
	if sc.Action == "block_categories" && len(sc.Categories) == 0 && len(sc.Domains) == 0 {
		return sc, fmt.Errorf("%w: select at least one content category to block", ErrInvalidInput)
	}
	if sc.Action == "block_domains" && len(sc.Domains) == 0 {
		return sc, fmt.Errorf("%w: add at least one domain pattern to block", ErrInvalidInput)
	}
	return sc, nil
}

// ---------- Client Groups CRUD ----------

func (s *Store) ClientGroups() ([]ClientGroup, error) {
	rows, err := s.db.Query(`SELECT id, name, color, description, clients_json, categories_json, created_at
		FROM client_groups ORDER BY LOWER(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ClientGroup, 0)
	for rows.Next() {
		var g ClientGroup
		var clientsRaw, catsRaw string
		if err := rows.Scan(&g.ID, &g.Name, &g.Color, &g.Description, &clientsRaw, &catsRaw, &g.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(clientsRaw), &g.Clients)
		_ = json.Unmarshal([]byte(catsRaw), &g.Categories)
		if g.Clients == nil {
			g.Clients = []string{}
		}
		if g.Categories == nil {
			g.Categories = []string{}
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) ClientGroup(id string) (ClientGroup, error) {
	var g ClientGroup
	var clientsRaw, catsRaw string
	err := s.db.QueryRow(`SELECT id, name, color, description, clients_json, categories_json, created_at
		FROM client_groups WHERE id=?`, id).
		Scan(&g.ID, &g.Name, &g.Color, &g.Description, &clientsRaw, &catsRaw, &g.CreatedAt)
	if err != nil {
		return g, err
	}
	_ = json.Unmarshal([]byte(clientsRaw), &g.Clients)
	_ = json.Unmarshal([]byte(catsRaw), &g.Categories)
	if g.Clients == nil {
		g.Clients = []string{}
	}
	if g.Categories == nil {
		g.Categories = []string{}
	}
	return g, nil
}

func (s *Store) CreateClientGroup(in ClientGroup) (ClientGroup, error) {
	g, err := validateGroup(in)
	if err != nil {
		return g, err
	}
	g.ID = newID()
	g.CreatedAt = time.Now().Unix()
	cJSON, _ := json.Marshal(g.Clients)
	catJSON, _ := json.Marshal(g.Categories)
	_, err = s.db.Exec(`INSERT INTO client_groups(id, name, color, description, clients_json, categories_json, created_at)
		VALUES(?,?,?,?,?,?,?)`, g.ID, g.Name, g.Color, g.Description, string(cJSON), string(catJSON), g.CreatedAt)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return g, ErrGroupExists
		}
		return g, err
	}
	return g, nil
}

func (s *Store) UpdateClientGroup(id string, in ClientGroup) (ClientGroup, error) {
	g, err := validateGroup(in)
	if err != nil {
		return g, err
	}
	existing, err := s.ClientGroup(id)
	if err != nil {
		return g, err
	}
	g.ID = id
	g.CreatedAt = existing.CreatedAt
	cJSON, _ := json.Marshal(g.Clients)
	catJSON, _ := json.Marshal(g.Categories)
	res, err := s.db.Exec(`UPDATE client_groups
		SET name=?, color=?, description=?, clients_json=?, categories_json=?
		WHERE id=?`, g.Name, g.Color, g.Description, string(cJSON), string(catJSON), id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return g, ErrGroupExists
		}
		return g, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return g, sql.ErrNoRows
	}
	return g, nil
}

func (s *Store) DeleteClientGroup(id string) error {
	res, err := s.db.Exec(`DELETE FROM client_groups WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	// Cleanly remove the deleted group ID from any schedules referencing it.
	if scheds, err := s.Schedules(); err == nil {
		for _, sc := range scheds {
			if slices.Contains(sc.GroupIDs, id) {
				filtered := make([]string, 0, len(sc.GroupIDs)-1)
				for _, gid := range sc.GroupIDs {
					if gid != id {
						filtered = append(filtered, gid)
					}
				}
				gJSON, _ := json.Marshal(filtered)
				_, _ = s.db.Exec(`UPDATE schedules SET group_ids_json=? WHERE id=?`, string(gJSON), sc.ID)
			}
		}
	}
	return nil
}

// ---------- Schedules CRUD ----------

func (s *Store) Schedules() ([]Schedule, error) {
	return s.SchedulesAt(time.Now())
}

func (s *Store) SchedulesAt(now time.Time) ([]Schedule, error) {
	rows, err := s.db.Query(`SELECT id, name, enabled, days_json, start_time, end_time, timezone,
		global, group_ids_json, client_ids_json, action, categories_json, domains_json, created_at
		FROM schedules ORDER BY LOWER(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Schedule, 0)
	for rows.Next() {
		var sc Schedule
		var en, gl int
		var daysRaw, grpRaw, cliRaw, catRaw, domRaw string
		if err := rows.Scan(&sc.ID, &sc.Name, &en, &daysRaw, &sc.StartTime, &sc.EndTime, &sc.Timezone,
			&gl, &grpRaw, &cliRaw, &sc.Action, &catRaw, &domRaw, &sc.CreatedAt); err != nil {
			return nil, err
		}
		sc.Enabled = en != 0
		sc.Global = gl != 0
		_ = json.Unmarshal([]byte(daysRaw), &sc.Days)
		_ = json.Unmarshal([]byte(grpRaw), &sc.GroupIDs)
		_ = json.Unmarshal([]byte(cliRaw), &sc.ClientIDs)
		_ = json.Unmarshal([]byte(catRaw), &sc.Categories)
		_ = json.Unmarshal([]byte(domRaw), &sc.Domains)
		if sc.Days == nil {
			sc.Days = []int{}
		}
		if sc.GroupIDs == nil {
			sc.GroupIDs = []string{}
		}
		if sc.ClientIDs == nil {
			sc.ClientIDs = []string{}
		}
		if sc.Categories == nil {
			sc.Categories = []string{}
		}
		if sc.Domains == nil {
			sc.Domains = []string{}
		}
		sc.ActiveNow = sc.IsActiveAt(now)
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Store) Schedule(id string) (Schedule, error) {
	var sc Schedule
	var en, gl int
	var daysRaw, grpRaw, cliRaw, catRaw, domRaw string
	err := s.db.QueryRow(`SELECT id, name, enabled, days_json, start_time, end_time, timezone,
		global, group_ids_json, client_ids_json, action, categories_json, domains_json, created_at
		FROM schedules WHERE id=?`, id).
		Scan(&sc.ID, &sc.Name, &en, &daysRaw, &sc.StartTime, &sc.EndTime, &sc.Timezone,
			&gl, &grpRaw, &cliRaw, &sc.Action, &catRaw, &domRaw, &sc.CreatedAt)
	if err != nil {
		return sc, err
	}
	sc.Enabled = en != 0
	sc.Global = gl != 0
	_ = json.Unmarshal([]byte(daysRaw), &sc.Days)
	_ = json.Unmarshal([]byte(grpRaw), &sc.GroupIDs)
	_ = json.Unmarshal([]byte(cliRaw), &sc.ClientIDs)
	_ = json.Unmarshal([]byte(catRaw), &sc.Categories)
	_ = json.Unmarshal([]byte(domRaw), &sc.Domains)
	sc.ActiveNow = sc.IsActiveAt(time.Now())
	return sc, nil
}

func (s *Store) CreateSchedule(in Schedule) (Schedule, error) {
	sc, err := validateSchedule(in)
	if err != nil {
		return sc, err
	}
	sc.ID = newID()
	sc.CreatedAt = time.Now().Unix()
	daysJSON, _ := json.Marshal(sc.Days)
	grpJSON, _ := json.Marshal(sc.GroupIDs)
	cliJSON, _ := json.Marshal(sc.ClientIDs)
	catJSON, _ := json.Marshal(sc.Categories)
	domJSON, _ := json.Marshal(sc.Domains)
	_, err = s.db.Exec(`INSERT INTO schedules(id, name, enabled, days_json, start_time, end_time, timezone,
		global, group_ids_json, client_ids_json, action, categories_json, domains_json, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		sc.ID, sc.Name, b2i(sc.Enabled), string(daysJSON), sc.StartTime, sc.EndTime, sc.Timezone,
		b2i(sc.Global), string(grpJSON), string(cliJSON), sc.Action, string(catJSON), string(domJSON), sc.CreatedAt)
	if err != nil {
		return sc, err
	}
	sc.ActiveNow = sc.IsActiveAt(time.Now())
	return sc, nil
}

func (s *Store) UpdateSchedule(id string, in Schedule) (Schedule, error) {
	sc, err := validateSchedule(in)
	if err != nil {
		return sc, err
	}
	existing, err := s.Schedule(id)
	if err != nil {
		return sc, err
	}
	sc.ID = id
	sc.CreatedAt = existing.CreatedAt
	daysJSON, _ := json.Marshal(sc.Days)
	grpJSON, _ := json.Marshal(sc.GroupIDs)
	cliJSON, _ := json.Marshal(sc.ClientIDs)
	catJSON, _ := json.Marshal(sc.Categories)
	domJSON, _ := json.Marshal(sc.Domains)
	res, err := s.db.Exec(`UPDATE schedules
		SET name=?, enabled=?, days_json=?, start_time=?, end_time=?, timezone=?,
		    global=?, group_ids_json=?, client_ids_json=?, action=?, categories_json=?, domains_json=?
		WHERE id=?`,
		sc.Name, b2i(sc.Enabled), string(daysJSON), sc.StartTime, sc.EndTime, sc.Timezone,
		b2i(sc.Global), string(grpJSON), string(cliJSON), sc.Action, string(catJSON), string(domJSON), id)
	if err != nil {
		return sc, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sc, sql.ErrNoRows
	}
	sc.ActiveNow = sc.IsActiveAt(time.Now())
	return sc, nil
}

func (s *Store) DeleteSchedule(id string) error {
	res, err := s.db.Exec(`DELETE FROM schedules WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// EnsurePolicyCategoryFeeds ensures managed feed rows exist in the lists table for
// a category referenced by a Client Group or Schedule without enabling it globally
// in category_scopes.
func (s *Store) EnsurePolicyCategoryFeeds(catID string, urls []string) error {
	if catID == "" || len(urls) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO category_scopes(category,enabled,global) VALUES(?,0,1) ON CONFLICT(category) DO NOTHING`, catID); err != nil {
		return err
	}
	for _, u := range urls {
		if _, err := tx.Exec(`INSERT INTO lists(url,enabled,category) VALUES(?,0,?) ON CONFLICT(url) DO NOTHING`, u, catID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
