package migrate

import (
	"fmt"
	"net"
	"strings"

	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
)

type filterDraft struct {
	url     string
	enabled bool
	hasEn   bool
}
type rewriteDraft struct {
	domain string
	answer string
}
type clientDraft struct {
	name string
	ips  []string
}

// parseAdGuardYAML parses the relevant sections of AdGuardHome.yaml without
// external YAML dependencies:
//   - filters: (blocklist URLs + enabled flags)
//   - whitelist_filters: (noted as warning)
//   - user_rules: (ABP/AdGuard allow/deny domain, wildcard, and regex rules)
//   - filtering.rewrites: (Local DNS A / AAAA / CNAME records)
//   - clients.persistent: (Named LAN clients with IP addresses)
func parseAdGuardYAML(text string) (*Bundle, error) {
	b := &Bundle{
		Source:      SourceAdGuardHome,
		SourceLabel: "AdGuard Home (AdGuardHome.yaml)",
	}

	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")

	var curFilter *filterDraft
	var curRewrite *rewriteDraft
	var curClient *clientDraft

	flushFilter := func() {
		if curFilter != nil && curFilter.url != "" {
			en := true
			if curFilter.hasEn {
				en = curFilter.enabled
			}
			b.Export.Lists = append(b.Export.Lists, store.ExportList{
				URL:     curFilter.url,
				Enabled: en,
			})
		}
		curFilter = nil
	}
	flushRewrite := func() {
		if curRewrite != nil && curRewrite.domain != "" && curRewrite.answer != "" {
			addAdGuardRewrite(curRewrite.domain, curRewrite.answer, b)
		}
		curRewrite = nil
	}
	flushClient := func() {
		if curClient != nil && len(curClient.ips) > 0 {
			name := curClient.name
			if name == "" {
				name = curClient.ips[0]
			}
			b.Export.Clients = append(b.Export.Clients, store.ExportClient{
				Name: name,
				IPs:  curClient.ips,
			})
		}
		curClient = nil
	}
	flushAll := func() {
		flushFilter()
		flushRewrite()
		flushClient()
	}

	topSection := ""    // "filters" | "whitelist_filters" | "user_rules" | "filtering" | "clients" | ...
	subSection := ""    // "rewrites" | "persistent" | ...
	inClientIDs := false
	whitelistFilterCount := 0
	unsupportedRules := 0

	for _, raw := range lines {
		noComment := stripYAMLComment(raw)
		trimmed := strings.TrimSpace(noComment)
		if trimmed == "" || trimmed == "---" {
			continue
		}
		indent := countLeadingSpaces(raw)

		// Top-level key (indent == 0)
		if indent == 0 && !strings.HasPrefix(trimmed, "-") {
			flushAll()
			inClientIDs = false
			subSection = ""
			k, _ := splitYAMLKV(trimmed)
			topSection = k
			continue
		}

		switch topSection {
		case "filters":
			if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
				flushFilter()
				curFilter = &filterDraft{enabled: true}
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
				if rest != "" {
					k, v := splitYAMLKV(rest)
					applyFilterKV(curFilter, k, v)
				}
			} else if curFilter != nil {
				k, v := splitYAMLKV(trimmed)
				applyFilterKV(curFilter, k, v)
			}

		case "whitelist_filters":
			if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
				whitelistFilterCount++
			}

		case "user_rules":
			if strings.HasPrefix(trimmed, "-") {
				val := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
				if !parseAdGuardUserRule(val, b) {
					if val != "" && !strings.HasPrefix(val, "!") && !strings.HasPrefix(val, "#") {
						unsupportedRules++
					}
				}
			}

		case "filtering":
			if indent == 2 && !strings.HasPrefix(trimmed, "-") {
				flushRewrite()
				k, _ := splitYAMLKV(trimmed)
				subSection = k
				continue
			}
			if subSection == "rewrites" {
				if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
					flushRewrite()
					curRewrite = &rewriteDraft{}
					rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
					if rest != "" {
						k, v := splitYAMLKV(rest)
						applyRewriteKV(curRewrite, k, v)
					}
				} else if curRewrite != nil {
					k, v := splitYAMLKV(trimmed)
					applyRewriteKV(curRewrite, k, v)
				}
			}

		case "clients":
			if indent == 2 && !strings.HasPrefix(trimmed, "-") {
				flushClient()
				inClientIDs = false
				k, _ := splitYAMLKV(trimmed)
				subSection = k
				continue
			}
			if subSection == "persistent" {
				if indent <= 4 && (strings.HasPrefix(trimmed, "- ") || trimmed == "-") {
					flushClient()
					inClientIDs = false
					curClient = &clientDraft{}
					rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
					if rest != "" {
						k, v := splitYAMLKV(rest)
						if k == "name" {
							curClient.name = unquoteYAML(v)
						}
					}
					continue
				}
				if curClient == nil {
					continue
				}
				if strings.HasPrefix(trimmed, "-") && inClientIDs {
					v := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
					if ip := net.ParseIP(v); ip != nil {
						curClient.ips = append(curClient.ips, ip.String())
					}
					continue
				}
				k, v := splitYAMLKV(trimmed)
				switch k {
				case "name":
					inClientIDs = false
					curClient.name = unquoteYAML(v)
				case "ids":
					if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
						inClientIDs = false
						for _, part := range strings.Split(v[1:len(v)-1], ",") {
							ipStr := unquoteYAML(strings.TrimSpace(part))
							if ip := net.ParseIP(ipStr); ip != nil {
								curClient.ips = append(curClient.ips, ip.String())
							}
						}
					} else {
						inClientIDs = true
					}
				default:
					if k != "" {
						inClientIDs = false
					}
				}
			}
		}
	}

	flushAll()

	if whitelistFilterCount > 0 {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped %d AdGuard Home allowlist subscription %s (BlockerD uses allow rules instead of remote allowlist URLs)", whitelistFilterCount, plural(whitelistFilterCount, "feed", "feeds")))
	}
	if unsupportedRules > 0 {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped %d AdGuard user %s with advanced modifiers ($dnstype/$rewrite/$client) not applicable to domain rules", unsupportedRules, plural(unsupportedRules, "rule", "rules")))
	}

	b.finalize()
	return b, nil
}

func applyFilterKV(f *filterDraft, k, v string) {
	switch k {
	case "url":
		f.url = unquoteYAML(v)
	case "enabled":
		f.hasEn = true
		f.enabled = strings.EqualFold(unquoteYAML(v), "true")
	}
}

func applyRewriteKV(r *rewriteDraft, k, v string) {
	switch k {
	case "domain":
		r.domain = unquoteYAML(v)
	case "answer":
		r.answer = unquoteYAML(v)
	}
}

func addAdGuardRewrite(domain, answer string, b *Bundle) {
	dom := strings.TrimSuffix(strings.TrimSpace(domain), ".")
	ans := strings.TrimSuffix(strings.TrimSpace(answer), ".")
	if dom == "" || ans == "" {
		return
	}
	// Special sinkhole rewrite answers (0.0.0.0 / ::) translate cleanly to a deny rule.
	if ans == "0.0.0.0" || ans == "::" {
		b.Export.Rules = append(b.Export.Rules, store.ExportRule{
			Domain: dom,
			Kind:   "deny",
			Global: true,
		})
		return
	}
	if typ, val := ipRecordType(ans); typ != "" {
		b.LocalRecords = append(b.LocalRecords, localdns.Record{
			Name:    dom,
			Type:    typ,
			Value:   val,
			Comment: "Imported from AdGuard Home",
		})
		return
	}
	// Skip AdGuard special keywords like A / AAAA / REFUSED / NXDOMAIN
	upper := strings.ToUpper(ans)
	if upper == "A" || upper == "AAAA" || upper == "REFUSED" || upper == "NXDOMAIN" {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped special AdGuard rewrite %q -> %q", dom, ans))
		return
	}
	// Otherwise treat as CNAME (unless domain is wildcard, which Local DNS CNAME disallows).
	if strings.HasPrefix(dom, "*.") {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped wildcard CNAME rewrite %q -> %q", dom, ans))
		return
	}
	b.LocalRecords = append(b.LocalRecords, localdns.Record{
		Name:    dom,
		Type:    "CNAME",
		Value:   ans,
		Comment: "Imported from AdGuard Home",
	})
}

// parseAdGuardUserRule translates AdGuard / ABP user_rules into BlockerD allow/deny rules.
// Returns true if the line was handled (including comments/blanks), false if skipped as unsupported.
func parseAdGuardUserRule(raw string, b *Bundle) bool {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "!") || strings.HasPrefix(s, "#") {
		return true
	}

	kind := "deny"
	if strings.HasPrefix(s, "@@") {
		kind = "allow"
		s = strings.TrimSpace(s[2:])
	}

	// Regex rule: /pattern/ (check BEFORE $ modifier split because regexes frequently end with '$')
	if strings.HasPrefix(s, "/") {
		if strings.HasSuffix(s, "/") && len(s) > 2 {
			b.Export.Rules = append(b.Export.Rules, store.ExportRule{
				Domain: s,
				Kind:   kind,
				Global: true,
			})
			return true
		}
		if idx := strings.LastIndex(s, "/$"); idx > 1 {
			mods := strings.ToLower(strings.TrimSpace(s[idx+2:]))
			if mods != "" && mods != "important" {
				return false
			}
			b.Export.Rules = append(b.Export.Rules, store.ExportRule{
				Domain: s[:idx+1],
				Kind:   kind,
				Global: true,
			})
			return true
		}
	}

	// Handle modifiers ($important is safe to ignore; $dnstype/$rewrite/$client/$dnsrewrite are complex).
	if idx := strings.IndexByte(s, '$'); idx >= 0 {
		mods := strings.ToLower(strings.TrimSpace(s[idx+1:]))
		s = strings.TrimSpace(s[:idx])
		if mods != "" && mods != "important" {
			return false
		}
	}

	// ABP domain rule: ||example.com^ or |example.com^
	if strings.HasPrefix(s, "||") {
		s = s[2:]
	} else if strings.HasPrefix(s, "|") {
		s = s[1:]
	}
	s = strings.TrimSuffix(s, "^")
	s = strings.TrimSuffix(s, "|")
	s = strings.TrimSuffix(s, ".")

	// Hosts-file style inside user_rules: "0.0.0.0 ads.example.com"
	if fields := strings.Fields(s); len(fields) == 2 && net.ParseIP(fields[0]) != nil {
		s = strings.TrimSuffix(fields[1], ".")
	}

	// Reject paths/ports/URLs that aren't DNS rules
	if s == "" || strings.ContainsAny(s, "/: \t") {
		return false
	}

	b.Export.Rules = append(b.Export.Rules, store.ExportRule{
		Domain: s,
		Kind:   kind,
		Global: true,
	})
	return true
}

func countLeadingSpaces(s string) int {
	n := 0
	for _, ch := range s {
		if ch == ' ' {
			n++
		} else if ch == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func splitYAMLKV(s string) (string, string) {
	idx := strings.IndexByte(s, ':')
	if idx < 0 {
		return "", ""
	}
	return strings.TrimSpace(s[:idx]), strings.TrimSpace(s[idx+1:])
}

func stripYAMLComment(line string) string {
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inDouble {
			escaped = true
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if c == '#' && !inSingle && !inDouble {
			// In YAML, comments must be at start of line or preceded by whitespace
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' {
				return line[:i]
			}
		}
	}
	return line
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if s[0] == '\'' && s[len(s)-1] == '\'' {
			return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		}
		if s[0] == '"' && s[len(s)-1] == '"' {
			inner := s[1 : len(s)-1]
			inner = strings.ReplaceAll(inner, `\"`, `"`)
			inner = strings.ReplaceAll(inner, `\\`, `\`)
			return inner
		}
	}
	return s
}
