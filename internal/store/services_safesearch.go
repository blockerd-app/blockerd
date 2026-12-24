package store

import (
	"encoding/json"
	"strings"
)

const (
	blockedServicesKey = "blocked_services_v1"
	safeSearchKey      = "safesearch_v1"
)

// ServicePolicy stores whether a curated app/service (e.g. "tiktok", "youtube")
// is blocked globally or for selected Client Groups / Client Devices.
type ServicePolicy struct {
	ID        string   `json:"id"`
	Enabled   bool     `json:"enabled"`
	Global    bool     `json:"global"`
	GroupIDs  []string `json:"group_ids"`
	ClientIDs []string `json:"client_ids"`
}

// SafeSearchPolicy stores DNS SafeSearch / Restricted Mode enforcement for one engine.
type SafeSearchPolicy struct {
	ID        string   `json:"id"`
	Enabled   bool     `json:"enabled"`
	Mode      string   `json:"mode"` // "strict" (default) | "moderate" (YouTube)
	Global    bool     `json:"global"`
	GroupIDs  []string `json:"group_ids"`
	ClientIDs []string `json:"client_ids"`
}

func (s *Store) ServicePolicies() (map[string]ServicePolicy, error) {
	raw, err := s.Setting(blockedServicesKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return map[string]ServicePolicy{}, nil
	}
	var list []ServicePolicy
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return map[string]ServicePolicy{}, nil
	}
	out := make(map[string]ServicePolicy, len(list))
	for _, p := range list {
		p.ID = strings.ToLower(strings.TrimSpace(p.ID))
		if p.ID == "" {
			continue
		}
		if p.GroupIDs == nil {
			p.GroupIDs = []string{}
		}
		if p.ClientIDs == nil {
			p.ClientIDs = []string{}
		}
		out[p.ID] = p
	}
	return out, nil
}

func (s *Store) SetServicePolicy(p ServicePolicy) (ServicePolicy, error) {
	p.ID = strings.ToLower(strings.TrimSpace(p.ID))
	p.GroupIDs = normalizeStringSlice(p.GroupIDs)
	p.ClientIDs = normalizeStringSlice(p.ClientIDs)
	if p.Global {
		p.GroupIDs = []string{}
		p.ClientIDs = []string{}
	} else if len(p.GroupIDs) == 0 && len(p.ClientIDs) == 0 {
		// Scoped with no targets selected -> treat as disabled.
		p.Enabled = false
	}

	cur, err := s.ServicePolicies()
	if err != nil {
		return p, err
	}
	if !p.Enabled {
		delete(cur, p.ID)
	} else {
		cur[p.ID] = p
	}
	list := make([]ServicePolicy, 0, len(cur))
	for _, v := range cur {
		list = append(list, v)
	}
	b, err := json.Marshal(list)
	if err != nil {
		return p, err
	}
	return p, s.SetSetting(blockedServicesKey, string(b))
}

func (s *Store) SafeSearchPolicies() (map[string]SafeSearchPolicy, error) {
	raw, err := s.Setting(safeSearchKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return map[string]SafeSearchPolicy{}, nil
	}
	var list []SafeSearchPolicy
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return map[string]SafeSearchPolicy{}, nil
	}
	out := make(map[string]SafeSearchPolicy, len(list))
	for _, p := range list {
		p.ID = strings.ToLower(strings.TrimSpace(p.ID))
		if p.ID == "" {
			continue
		}
		if p.Mode != "moderate" {
			p.Mode = "strict"
		}
		if p.GroupIDs == nil {
			p.GroupIDs = []string{}
		}
		if p.ClientIDs == nil {
			p.ClientIDs = []string{}
		}
		out[p.ID] = p
	}
	return out, nil
}

func (s *Store) SetSafeSearchPolicy(p SafeSearchPolicy) (SafeSearchPolicy, error) {
	p.ID = strings.ToLower(strings.TrimSpace(p.ID))
	if strings.EqualFold(strings.TrimSpace(p.Mode), "moderate") {
		p.Mode = "moderate"
	} else {
		p.Mode = "strict"
	}
	p.GroupIDs = normalizeStringSlice(p.GroupIDs)
	p.ClientIDs = normalizeStringSlice(p.ClientIDs)
	if p.Global {
		p.GroupIDs = []string{}
		p.ClientIDs = []string{}
	} else if len(p.GroupIDs) == 0 && len(p.ClientIDs) == 0 {
		p.Enabled = false
	}

	cur, err := s.SafeSearchPolicies()
	if err != nil {
		return p, err
	}
	if !p.Enabled {
		delete(cur, p.ID)
	} else {
		cur[p.ID] = p
	}
	list := make([]SafeSearchPolicy, 0, len(cur))
	for _, v := range cur {
		list = append(list, v)
	}
	b, err := json.Marshal(list)
	if err != nil {
		return p, err
	}
	return p, s.SetSetting(safeSearchKey, string(b))
}
