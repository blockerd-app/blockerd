package api

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
)

type debugRuleMatch struct {
	ID        int64  `json:"id"`
	Pattern   string `json:"pattern"`
	Type      string `json:"type"` // Domain | Wildcard | Regex
	Scope     string `json:"scope"`
	MatchedOn string `json:"matched_on"`
}

type debugCategoryMatch struct {
	CategoryID    string `json:"category_id"`
	CategoryName  string `json:"category_name"`
	MatchedDomain string `json:"matched_domain"`
	FeedURL       string `json:"feed_url"`
	Scope         string `json:"scope"`
	Applies       bool   `json:"applies"`
}

type debugListMatch struct {
	ListID        int64  `json:"list_id"`
	URL           string `json:"url"`
	MatchedDomain string `json:"matched_domain"`
}

type debugLocalMatch struct {
	Kind     string            `json:"kind"`
	Records  []localdns.Record `json:"records,omitempty"`
	PTRNames []string          `json:"ptr_names,omitempty"`
	Upstream string            `json:"upstream,omitempty"`
}

type debugStep struct {
	Stage           string               `json:"stage"`
	Label           string               `json:"label"`
	Status          string               `json:"status"` // pass | block | allow | local | paused | hit | miss
	Overridden      bool                 `json:"overridden,omitempty"`
	Detail          string               `json:"detail"`
	RuleMatches     []debugRuleMatch     `json:"rule_matches,omitempty"`
	CategoryMatches []debugCategoryMatch `json:"category_matches,omitempty"`
	ListMatches     []debugListMatch     `json:"list_matches,omitempty"`
	LocalMatch      *debugLocalMatch     `json:"local_match,omitempty"`
	Answers         []string             `json:"answers,omitempty"`
	CacheState      string               `json:"cache_state,omitempty"`
	CacheRcode      string               `json:"cache_rcode,omitempty"`
	TTLSec          int                  `json:"ttl_sec,omitempty"`
}

type debugDomainResponse struct {
	Domain          string           `json:"domain"`
	QType           string           `json:"qtype"`
	ClientID        string           `json:"client_id,omitempty"`
	ClientName      string           `json:"client_name,omitempty"`
	Verdict         string           `json:"verdict"`    // blocked | allowed | local | paused
	DecidedBy       string           `json:"decided_by"` // local_dns | paused_global | paused_client | canary | allow_rule | deny_rule | category | blocklist | dynamic_ad | lan_dns | none
	Summary         string           `json:"summary"`
	BlockingEnabled bool             `json:"blocking_enabled"`
	GlobalPaused    bool             `json:"global_paused"`
	ClientPaused    bool             `json:"client_paused"`
	SuffixesChecked []string         `json:"suffixes_checked"`
	Steps           []debugStep      `json:"steps"`
	Resolution      *dns.ProbeResult `json:"resolution,omitempty"`
}

func normalizeDebugDomain(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			s = u.Hostname()
		}
	}
	if idx := strings.IndexAny(s, "/?#"); idx >= 0 {
		s = s[:idx]
	}
	if host, _, err := net.SplitHostPort(s); err == nil && host != "" {
		s = host
	}
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if s == "" || len(s) > 255 || strings.ContainsAny(s, " \t\r\n") {
		return ""
	}
	return s
}

func parseDebugQType(raw string) (uint16, string) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return mdns.TypeA, "A"
	}
	if qt, ok := mdns.StringToType[s]; ok && qt != 0 {
		return qt, s
	}
	return mdns.TypeA, "A"
}

func ruleTypeLabel(t blocklist.RuleType) string {
	switch t {
	case blocklist.RuleWildcard:
		return "Wildcard"
	case blocklist.RuleRegex:
		return "Regex"
	default:
		return "Domain"
	}
}

func matchCustomRule(ru store.Rule, domain string, sufs []string) (string, string, bool) {
	norm, typ, re, err := blocklist.ParseRule(ru.Domain)
	if err != nil {
		return "", "", false
	}
	label := ruleTypeLabel(typ)
	if typ == blocklist.RuleExact {
		if domain == norm || strings.HasSuffix(domain, "."+norm) {
			return label, norm, true
		}
		return "", "", false
	}
	if re == nil {
		return "", "", false
	}
	if re.MatchString(domain) {
		return label, domain, true
	}
	for _, d := range sufs {
		if d != domain && re.MatchString(d) {
			return label, d, true
		}
	}
	return "", "", false
}

func formatPauseUntil(until time.Time) string {
	if until.IsZero() {
		return "until resumed"
	}
	rem := time.Until(until).Round(time.Second)
	if rem <= 0 {
		return "ending momentarily"
	}
	if rem < time.Minute {
		return fmt.Sprintf("%ds remaining", int(rem.Seconds()))
	}
	mins := int((rem + 30*time.Second) / time.Minute)
	return fmt.Sprintf("%dm remaining", mins)
}

// GET /api/debug/domain?domain=<host>&client=<id-or-ip>&qtype=A&resolve=0|1
func (s *Server) debugDomain(w http.ResponseWriter, r *http.Request) {
	id := who(r)
	forcedClientID := ""
	rawClient := ""
	if !id.portalRead() {
		forcedClientID = id.client
	} else {
		rawClient = r.URL.Query().Get("client")
	}
	wantResolve := r.URL.Query().Get("resolve") == "1" || r.URL.Query().Get("resolve") == "true"
	resp, err := s.runDebugDomain(r.URL.Query().Get("domain"), r.URL.Query().Get("qtype"), rawClient, wantResolve, forcedClientID)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, resp)
}

func (s *Server) runDebugDomain(rawDomain, rawQType, rawClient string, wantResolve bool, forcedClientID string) (debugDomainResponse, error) {
	domain := normalizeDebugDomain(rawDomain)
	if domain == "" {
		return debugDomainResponse{}, fmt.Errorf("enter a valid domain name (e.g. ads.example.com)")
	}
	qtype, qtypeStr := parseDebugQType(rawQType)

	// Resolve target client (client tokens are locked to their own identity).
	var clientID, clientName string
	if forcedClientID != "" {
		clientID = forcedClientID
	} else if rawClient = strings.TrimSpace(rawClient); rawClient != "" {
		if clients, err := s.Store.Clients(); err == nil {
			lower := strings.ToLower(rawClient)
			for _, c := range clients {
				if c.ID == rawClient || strings.ToLower(c.Name) == lower || slices.Contains(c.IPs, rawClient) {
					clientID = c.ID
					clientName = c.Name
					break
				}
			}
		}
		if clientID == "" && s.Matcher != nil {
			if mapped := s.Matcher.ClientOf(rawClient); mapped != "" {
				clientID = mapped
			}
		}
		if clientName == "" && clientID == "" {
			clientName = rawClient
		}
	}
	if clientID != "" && clientName == "" {
		if clients, err := s.Store.Clients(); err == nil {
			for _, c := range clients {
				if c.ID == clientID {
					clientName = c.Name
					break
				}
			}
		}
		if clientName == "" {
			clientName = clientID
		}
	}

	sufs := blocklist.Suffixes(domain)
	resp := debugDomainResponse{
		Domain:          domain,
		QType:           qtypeStr,
		ClientID:        clientID,
		ClientName:      clientName,
		Verdict:         "allowed",
		DecidedBy:       "none",
		BlockingEnabled: true,
		SuffixesChecked: sufs,
		Steps:           make([]debugStep, 0, 10),
	}

	decided := false
	setDecision := func(verdict, by, summary string) {
		if decided {
			return
		}
		decided = true
		resp.Verdict = verdict
		resp.DecidedBy = by
		resp.Summary = summary
	}

	// 1. Static Local DNS records & built-in localhost (evaluated BEFORE blocklists).
	var localInsp localdns.Inspection
	if s.LocalDNS != nil {
		localInsp = s.LocalDNS.Inspect(domain, qtype)
	}
	if localInsp.Matched && !localInsp.Dynamic {
		step := debugStep{
			Stage:  "local_dns",
			Label:  "Local DNS Records",
			Status: "local",
			Detail: localInsp.Detail,
			LocalMatch: &debugLocalMatch{
				Kind:     string(localInsp.Kind),
				Records:  localInsp.Records,
				PTRNames: localInsp.PTRNames,
			},
		}
		resp.Steps = append(resp.Steps, step)
		setDecision("local", "local_dns", localInsp.Detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "local_dns",
			Label:  "Local DNS Records",
			Status: "pass",
			Detail: "No custom local DNS record or localhost rule matched",
		})
	}

	// 2. Global / Per-Client Pause status.
	globalEnabled := true
	var globalUntil time.Time
	clientPaused := false
	var clientUntil time.Time
	if s.Matcher != nil {
		globalEnabled = s.Matcher.Enabled()
		globalUntil = s.Matcher.Until()
		if clientID != "" {
			clientUntil, clientPaused = s.Matcher.ClientPause(clientID)
		}
	}
	resp.BlockingEnabled = globalEnabled
	resp.GlobalPaused = !globalEnabled
	resp.ClientPaused = clientPaused

	switch {
	case !globalEnabled:
		detail := fmt.Sprintf("Global DNS blocking is currently paused (%s)", formatPauseUntil(globalUntil))
		resp.Steps = append(resp.Steps, debugStep{
			Stage:      "pause",
			Label:      "Protection Status",
			Status:     "paused",
			Overridden: decided,
			Detail:     detail,
		})
		setDecision("paused", "paused_global", detail)
	case clientPaused:
		detail := fmt.Sprintf("Blocking is paused for %s (%s)", clientName, formatPauseUntil(clientUntil))
		resp.Steps = append(resp.Steps, debugStep{
			Stage:      "pause",
			Label:      "Protection Status",
			Status:     "paused",
			Overridden: decided,
			Detail:     detail,
		})
		setDecision("paused", "paused_client", detail)
	default:
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "pause",
			Label:  "Protection Status",
			Status: "pass",
			Detail: "DNS filtering is active",
		})
	}

	// 3. Canary / DoH Bypass Protection.
	if dns.IsCanary(domain) {
		detail := "Built-in DoH / Private Relay canary domain (returns NXDOMAIN so browsers/OSes use local DNS)"
		resp.Steps = append(resp.Steps, debugStep{
			Stage:      "canary",
			Label:      "Canary / Bypass Protection",
			Status:     "block",
			Overridden: decided,
			Detail:     detail,
		})
		setDecision("blocked", "canary", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "canary",
			Label:  "Canary / Bypass Protection",
			Status: "pass",
			Detail: "Not a DoH / Private Relay canary domain",
		})
	}

	// 4 & 5. Custom Allow & Deny Rules, plus Client Groups & Active Schedules.
	now := time.Now()
	if s.Mgr != nil && s.Mgr.Now != nil {
		now = s.Mgr.Now()
	}
	groups, _ := s.Store.ClientGroups()
	schedules, _ := s.Store.SchedulesAt(now)

	// Determine which Client Groups include clientID.
	clientGroupIDs := map[string]string{} // groupID -> groupName
	for _, g := range groups {
		if clientID != "" && slices.Contains(g.Clients, clientID) {
			clientGroupIDs[g.ID] = g.Name
		}
	}

	var allowMatches []debugRuleMatch
	var denyMatches []debugRuleMatch
	if rules, err := s.Store.Rules(); err == nil {
		for _, ru := range rules {
			applies := ru.Global || (clientID != "" && slices.Contains(ru.Clients, clientID))
			if !applies {
				continue
			}
			typLabel, matchedOn, ok := matchCustomRule(ru, domain, sufs)
			if !ok {
				continue
			}
			scope := "Global"
			if !ru.Global {
				if clientName != "" {
					scope = "Client: " + clientName
				} else {
					scope = "Client"
				}
			}
			m := debugRuleMatch{
				ID:        ru.ID,
				Pattern:   ru.Domain,
				Type:      typLabel,
				Scope:     scope,
				MatchedOn: matchedOn,
			}
			if ru.Kind == "allow" {
				allowMatches = append(allowMatches, m)
			} else {
				denyMatches = append(denyMatches, m)
			}
		}
	}

	if len(allowMatches) > 0 {
		first := allowMatches[0]
		detail := fmt.Sprintf("Matched %s allow rule %q (%s) — overrides all deny rules, schedules, categories, and blocklists",
			strings.ToLower(first.Type), first.Pattern, first.Scope)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:       "allow_rules",
			Label:       "Custom Allow Rules",
			Status:      "allow",
			Overridden:  decided,
			Detail:      detail,
			RuleMatches: allowMatches,
		})
		setDecision("allowed", "allow_rule", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "allow_rules",
			Label:  "Custom Allow Rules",
			Status: "pass",
			Detail: "No custom allow rule matched",
		})
	}

	// 4b. Active Time-Based Schedules (block_all & block_domains).
	scheduleApplies := func(sc store.Schedule) (bool, string) {
		if sc.Global {
			return true, "All devices"
		}
		if clientID != "" && slices.Contains(sc.ClientIDs, clientID) {
			return true, "Client: " + clientName
		}
		for _, gid := range sc.GroupIDs {
			if gName, ok := clientGroupIDs[gid]; ok {
				return true, "Group: " + gName
			}
		}
		return false, ""
	}
	var activeSchedMatches []debugRuleMatch
	var activeSchedCatScope = map[string]string{} // catID -> schedule label
	for _, sc := range schedules {
		if !sc.ActiveNow {
			continue
		}
		ok, scope := scheduleApplies(sc)
		if !ok {
			continue
		}
		if sc.Action == "block_all" {
			activeSchedMatches = append(activeSchedMatches, debugRuleMatch{
				Pattern:   sc.Name + " (" + sc.StartTime + "–" + sc.EndTime + ")",
				Type:      "Block All",
				Scope:     scope,
				MatchedOn: domain,
			})
		}
		if sc.Action == "block_categories" {
			for _, catID := range sc.Categories {
				if _, exists := activeSchedCatScope[catID]; !exists {
					activeSchedCatScope[catID] = fmt.Sprintf("Schedule: %s (%s)", sc.Name, scope)
				}
			}
		}
		for _, dom := range sc.Domains {
			typLabel, matchedOn, matched := matchCustomRule(store.Rule{Domain: dom, Kind: "deny"}, domain, sufs)
			if matched {
				activeSchedMatches = append(activeSchedMatches, debugRuleMatch{
					Pattern:   dom,
					Type:      "Schedule · " + typLabel,
					Scope:     sc.Name + " (" + scope + ")",
					MatchedOn: matchedOn,
				})
			}
		}
	}
	if len(activeSchedMatches) > 0 {
		first := activeSchedMatches[0]
		detail := fmt.Sprintf("Blocked by active schedule %s (%s)", first.Pattern, first.Scope)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:       "schedules",
			Label:       "Active Schedules",
			Status:      "block",
			Overridden:  decided,
			Detail:      detail,
			RuleMatches: activeSchedMatches,
		})
		setDecision("blocked", "schedule", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "schedules",
			Label:  "Active Schedules",
			Status: "pass",
			Detail: "No active time-based schedule blocked this domain",
		})
	}

	if len(denyMatches) > 0 {
		first := denyMatches[0]
		detail := fmt.Sprintf("Matched %s deny rule %q (%s)", strings.ToLower(first.Type), first.Pattern, first.Scope)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:       "deny_rules",
			Label:       "Custom Deny Rules",
			Status:      "block",
			Overridden:  decided,
			Detail:      detail,
			RuleMatches: denyMatches,
		})
		setDecision("blocked", "deny_rule", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "deny_rules",
			Label:  "Custom Deny Rules",
			Status: "pass",
			Detail: "No custom deny rule matched",
		})
	}

	// 5b. 1-Click Blocked Apps & Services.
	policyScopeApplies := func(global bool, groupIDs, clientIDs []string) (bool, string) {
		if global {
			return true, "All devices"
		}
		if clientID != "" && slices.Contains(clientIDs, clientID) {
			return true, "Client: " + clientName
		}
		for _, gid := range groupIDs {
			if gName, ok := clientGroupIDs[gid]; ok {
				return true, "Group: " + gName
			}
		}
		return false, ""
	}
	var serviceMatches []debugRuleMatch
	if svcPolicies, err := s.Store.ServicePolicies(); err == nil {
		for _, sp := range svcPolicies {
			if !sp.Enabled {
				continue
			}
			ok, scope := policyScopeApplies(sp.Global, sp.GroupIDs, sp.ClientIDs)
			if !ok {
				continue
			}
			def, exists := blocklist.ServiceByID(sp.ID)
			if !exists {
				continue
			}
			for _, d := range def.Domains {
				if domain == d || strings.HasSuffix(domain, "."+d) {
					serviceMatches = append(serviceMatches, debugRuleMatch{
						Pattern:   def.Name,
						Type:      "App / Service",
						Scope:     scope,
						MatchedOn: d,
					})
					break
				}
			}
		}
	}
	if len(serviceMatches) > 0 {
		first := serviceMatches[0]
		detail := fmt.Sprintf("Blocked by app/service %q (%s, matched %s)", first.Pattern, first.Scope, first.MatchedOn)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:       "services",
			Label:       "Blocked Apps & Services",
			Status:      "block",
			Overridden:  decided,
			Detail:      detail,
			RuleMatches: serviceMatches,
		})
		setDecision("blocked", "service", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "services",
			Label:  "Blocked Apps & Services",
			Status: "pass",
			Detail: "No 1-click app/service block matched",
		})
	}

	// 6 & 7. Content Categories & Blocklist Subscriptions (from Gravity).
	var catMatches []debugCategoryMatch
	var listMatches []debugListMatch
	var activeCatCount int
	if s.Mgr != nil && s.Mgr.Gravity != nil && len(sufs) > 0 {
		if gMatches, err := s.Mgr.Gravity.FindMatches(sufs); err == nil && len(gMatches) > 0 {
			lists, _ := s.Store.Lists()
			listByID := make(map[int64]store.List, len(lists))
			for _, l := range lists {
				listByID[l.ID] = l
			}
			catStates, _ := s.Store.CategoryStates()
			catNames := map[string]string{}
			if cat := s.Mgr.GetCatalog(); cat != nil {
				for _, def := range cat.Categories {
					catNames[def.ID] = def.Name
				}
			}

			for _, gm := range gMatches {
				l, ok := listByID[gm.ListID]
				if !ok {
					continue
				}
				if l.Category != "" {
					st := catStates[l.Category]
					applies := false
					scope := "Scoped to other clients"
					if st != nil && st.Enabled && st.Global {
						applies = true
						scope = "Global"
					} else if st != nil && st.Enabled && !st.Global && clientID != "" && slices.Contains(st.Clients, clientID) {
						applies = true
						scope = "Client: " + clientName
					} else if schedLabel, ok := activeSchedCatScope[l.Category]; ok {
						applies = true
						scope = schedLabel
					} else {
						for _, g := range groups {
							if _, inGroup := clientGroupIDs[g.ID]; inGroup && slices.Contains(g.Categories, l.Category) {
								applies = true
								scope = "Group: " + g.Name
								break
							}
						}
					}
					if !applies && (st == nil || !st.Enabled) && len(groups) == 0 && len(schedules) == 0 {
						continue
					}
					name := catNames[l.Category]
					if name == "" {
						name = l.Category
					}
					if applies {
						activeCatCount++
					}
					catMatches = append(catMatches, debugCategoryMatch{
						CategoryID:    l.Category,
						CategoryName:  name,
						MatchedDomain: gm.Domain,
						FeedURL:       l.URL,
						Scope:         scope,
						Applies:       applies,
					})
				} else if l.Enabled {
					listMatches = append(listMatches, debugListMatch{
						ListID:        l.ID,
						URL:           l.URL,
						MatchedDomain: gm.Domain,
					})
				}
			}
		}
	}

	if activeCatCount > 0 {
		var first debugCategoryMatch
		for _, cm := range catMatches {
			if cm.Applies {
				first = cm
				break
			}
		}
		viaParent := ""
		if first.MatchedDomain != domain {
			viaParent = fmt.Sprintf(" via parent %s", first.MatchedDomain)
		}
		detail := fmt.Sprintf("Blocked by category %q%s (%s)", first.CategoryName, viaParent, first.Scope)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:           "categories",
			Label:           "Content Categories",
			Status:          "block",
			Overridden:      decided,
			Detail:          detail,
			CategoryMatches: catMatches,
		})
		setDecision("blocked", "category", detail)
	} else if len(catMatches) > 0 {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:           "categories",
			Label:           "Content Categories",
			Status:          "pass",
			Detail:          "Matched a client-scoped category that does not apply to this client",
			CategoryMatches: catMatches,
		})
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "categories",
			Label:  "Content Categories",
			Status: "pass",
			Detail: "No enabled content category feed matched",
		})
	}

	if len(listMatches) > 0 {
		first := listMatches[0]
		viaParent := ""
		if first.MatchedDomain != domain {
			viaParent = fmt.Sprintf(" (matched parent %s)", first.MatchedDomain)
		}
		detail := fmt.Sprintf("Matched %d blocklist %s%s",
			len(listMatches), pluralWord(len(listMatches), "feed", "feeds"), viaParent)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:       "blocklists",
			Label:       "Blocklist Subscriptions",
			Status:      "block",
			Overridden:  decided,
			Detail:      detail,
			ListMatches: listMatches,
		})
		setDecision("blocked", "blocklist", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "blocklists",
			Label:  "Blocklist Subscriptions",
			Status: "pass",
			Detail: "No enabled blocklist subscription matched",
		})
	}

	// 8. Dynamic Ad Infrastructure Heuristic (read-only check; never calls AddBlock).
	if _, matched := blocklist.DynamicAdMatchedSubdomains(domain); matched {
		detail := "Matched dynamic ad staging heuristic ([0-9].stg.* pattern)"
		resp.Steps = append(resp.Steps, debugStep{
			Stage:      "dynamic_ad",
			Label:      "Dynamic Ad Heuristic",
			Status:     "block",
			Overridden: decided,
			Detail:     detail,
		})
		setDecision("blocked", "dynamic_ad", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "dynamic_ad",
			Label:  "Dynamic Ad Heuristic",
			Status: "pass",
			Detail: "No dynamic ad pattern matched",
		})
	}

	// 8b. SafeSearch & Restricted Mode Enforcement.
	var safeMatches []debugRuleMatch
	if ssPolicies, err := s.Store.SafeSearchPolicies(); err == nil {
		for _, sp := range ssPolicies {
			if !sp.Enabled {
				continue
			}
			ok, scope := policyScopeApplies(sp.Global, sp.GroupIDs, sp.ClientIDs)
			if !ok {
				continue
			}
			def, exists := blocklist.SafeSearchByID(sp.ID)
			if !exists {
				continue
			}
			if slices.Contains(def.Domains, domain) {
				target := def.TargetFor(sp.Mode)
				safeMatches = append(safeMatches, debugRuleMatch{
					Pattern:   def.Name + " → " + target,
					Type:      "SafeSearch",
					Scope:     scope,
					MatchedOn: domain,
				})
			}
		}
	}
	if len(safeMatches) > 0 {
		first := safeMatches[0]
		detail := fmt.Sprintf("Rewritten by %s (%s)", first.Pattern, first.Scope)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:       "safesearch",
			Label:       "SafeSearch & Restricted Mode",
			Status:      "local",
			Overridden:  decided,
			Detail:      detail,
			RuleMatches: safeMatches,
		})
		setDecision("local", "safesearch", detail)
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:  "safesearch",
			Label:  "SafeSearch & Restricted Mode",
			Status: "pass",
			Detail: "No SafeSearch or Restricted Mode rewrite matched",
		})
	}

	// 9. Dynamic LAN DNS (mDNS / conditional forwarding / single-label guard).
	if localInsp.Matched && localInsp.Dynamic {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:      "lan_dns",
			Label:      "LAN Discovery & Forwarding",
			Status:     "local",
			Overridden: decided && resp.Verdict == "blocked",
			Detail:     localInsp.Detail,
			LocalMatch: &debugLocalMatch{
				Kind:     string(localInsp.Kind),
				Upstream: localInsp.Upstream,
			},
		})
		setDecision("local", "lan_dns", localInsp.Detail)
	}

	// 10. DNS Cache inspection (read-only).
	var cacheAnswers []string
	cacheState, cacheRcode := "miss", ""
	ttlSec := 0
	cacheHit := false
	if s.DNS != nil {
		cacheAnswers, cacheState, cacheRcode, ttlSec, cacheHit = s.DNS.PeekCache(domain, qtype)
	} else if s.Cache != nil {
		key := domain + "|" + fmt.Sprintf("%d", qtype) + "|" + fmt.Sprintf("%d", mdns.ClassINET)
		if msg, st, rem := s.Cache.Inspect(key); msg != nil && st != dns.Miss {
			cacheHit = true
			cacheRcode = mdns.RcodeToString[msg.Rcode]
			ttlSec = rem
			switch st {
			case dns.Fresh:
				cacheState = "fresh"
			case dns.Prefetch:
				cacheState = "prefetch"
			case dns.Stale:
				cacheState = "stale"
			}
			for _, rr := range msg.Answer {
				switch v := rr.(type) {
				case *mdns.A:
					cacheAnswers = append(cacheAnswers, v.A.String())
				case *mdns.AAAA:
					cacheAnswers = append(cacheAnswers, v.AAAA.String())
				case *mdns.CNAME:
					cacheAnswers = append(cacheAnswers, strings.TrimSuffix(v.Target, "."))
				}
			}
		}
	}
	if cacheHit {
		detail := fmt.Sprintf("Cached (%s, %s, TTL %ds)", cacheState, cacheRcode, ttlSec)
		resp.Steps = append(resp.Steps, debugStep{
			Stage:      "cache",
			Label:      "DNS Response Cache",
			Status:     "hit",
			Detail:     detail,
			Answers:    cacheAnswers,
			CacheState: cacheState,
			CacheRcode: cacheRcode,
			TTLSec:     ttlSec,
		})
	} else {
		resp.Steps = append(resp.Steps, debugStep{
			Stage:      "cache",
			Label:      "DNS Response Cache",
			Status:     "miss",
			Detail:     fmt.Sprintf("No cached %s record for %s", qtypeStr, domain),
			CacheState: "miss",
		})
	}

	if !decided {
		resp.Summary = "Allowed — no blocking rules, categories, or blocklist feeds matched"
	} else if resp.DecidedBy == "allow_rule" {
		// Enrich summary if the allow rule explicitly overrode blocking matches.
		overriddenBlocks := len(activeSchedMatches) + len(denyMatches) + len(serviceMatches) + activeCatCount + len(listMatches)
		if overriddenBlocks > 0 {
			resp.Summary = fmt.Sprintf("Allowed by custom allow rule %q (overrides %d blocking %s)",
				allowMatches[0].Pattern, overriddenBlocks, pluralWord(overriddenBlocks, "match", "matches"))
		}
	}

	// 11. Optional live diagnostic upstream probe.
	if wantResolve && s.DNS != nil {
		probe := s.DNS.ProbeResolve(domain, qtype)
		resp.Resolution = &probe
	}

	return resp, nil
}

func pluralWord(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}
