// Package migrate parses configuration exports from Pi-hole (v5 Teleporter .tar.gz,
// v6 Teleporter .zip with gravity.db + pihole.toml, and standalone pihole.toml / custom.list)
// and AdGuard Home (AdGuardHome.yaml) into BlockerD's native import structures.
package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
)

const (
	SourcePiHoleV5    = "pihole-v5"
	SourcePiHoleV6    = "pihole-v6"
	SourcePiHoleHosts = "pihole-hosts"
	SourceAdGuardHome = "adguard-home"

	maxExtractedBytes = 64 << 20 // 64 MiB decompression guard against archive bombs
	maxArchiveFiles   = 500
)

// Bundle is the normalized output of parsing a third-party DNS blocker export.
type Bundle struct {
	Source       string            `json:"source"`
	SourceLabel  string            `json:"source_label"`
	Export       store.Export      `json:"export"`
	LocalRecords []localdns.Record `json:"local_records"`
	Warnings     []string          `json:"warnings"`
}

// Parse auto-detects the format of data (using magic bytes, filename, and content)
// and parses blocklists, allow/deny rules, clients, and Local DNS records.
func Parse(filename string, data []byte) (*Bundle, error) {
	if len(data) == 0 {
		return nil, errors.New("uploaded file is empty")
	}
	lowName := strings.ToLower(strings.TrimSpace(filename))

	// 1. ZIP archive -> Pi-hole v6 Teleporter (.zip)
	if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 0x03 && data[3] == 0x04 {
		return parsePiHoleZip(data)
	}

	// 2. GZIP compressed tar archive -> Pi-hole v5 Teleporter (.tar.gz / .tgz)
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		return parsePiHoleTarGz(data)
	}

	// 3. Uncompressed tar archive ("ustar" magic at offset 257)
	if len(data) > 265 && string(data[257:262]) == "ustar" {
		return parsePiHoleTar(bytes.NewReader(data))
	}

	// 4. Text-based configs: AdGuardHome.yaml, pihole.toml, or custom.list
	text := string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})) // strip UTF-8 BOM
	if looksLikeAdGuardYAML(lowName, text) {
		return parseAdGuardYAML(text)
	}
	if looksLikePiHoleTOML(lowName, text) {
		return parsePiHoleTOMLStandalone(text)
	}
	if looksLikeCustomHosts(lowName, text) {
		return parsePiHoleHostsStandalone(text)
	}

	return nil, fmt.Errorf("unrecognized file format (%q): upload a Pi-hole Teleporter archive (.tar.gz or .zip), pihole.toml, custom.list, or AdGuardHome.yaml", filename)
}

func looksLikeAdGuardYAML(lowName, text string) bool {
	if strings.HasSuffix(lowName, ".yaml") || strings.HasSuffix(lowName, ".yml") {
		return true
	}
	return (strings.Contains(text, "\nfilters:") || strings.HasPrefix(text, "filters:")) ||
		(strings.Contains(text, "\nuser_rules:") || strings.HasPrefix(text, "user_rules:")) ||
		(strings.Contains(text, "\nfiltering:") && strings.Contains(text, "rewrites:")) ||
		(strings.Contains(text, "schema_version:") && strings.Contains(text, "dns:"))
}

func looksLikePiHoleTOML(lowName, text string) bool {
	if strings.HasSuffix(lowName, ".toml") {
		return true
	}
	return strings.Contains(text, "[dns]") &&
		(strings.Contains(text, "hosts") || strings.Contains(text, "cnameRecords"))
}

func looksLikeCustomHosts(lowName, text string) bool {
	if strings.HasSuffix(lowName, ".list") || strings.Contains(lowName, "hosts") {
		return true
	}
	// Check if at least one non-comment line begins with an IP followed by a hostname.
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && net.ParseIP(fields[0]) != nil {
			return true
		}
		break
	}
	return false
}

// dedupBundle removes duplicate lists, rules, clients, and local records while preserving order.
func (b *Bundle) finalize() {
	if b.Warnings == nil {
		b.Warnings = []string{}
	}
	if b.LocalRecords == nil {
		b.LocalRecords = []localdns.Record{}
	}
	b.Export.Format = store.ExportFormat
	b.Export.Version = store.ExportVersion

	seenList := map[string]bool{}
	var lists []store.ExportList
	for _, l := range b.Export.Lists {
		u := strings.TrimSpace(l.URL)
		if u == "" || seenList[u] {
			continue
		}
		seenList[u] = true
		lists = append(lists, store.ExportList{URL: u, Enabled: l.Enabled})
	}
	b.Export.Lists = lists

	seenRule := map[string]bool{}
	var rules []store.ExportRule
	for _, r := range b.Export.Rules {
		d := strings.TrimSpace(r.Domain)
		if d == "" {
			continue
		}
		k := r.Kind + "\x00" + strings.ToLower(d)
		if seenRule[k] {
			continue
		}
		seenRule[k] = true
		rules = append(rules, store.ExportRule{
			Domain: d, Kind: r.Kind, Global: r.Global, Clients: r.Clients,
		})
	}
	b.Export.Rules = rules

	seenRec := map[string]bool{}
	var recs []localdns.Record
	for _, r := range b.LocalRecords {
		name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.Name), "."))
		val := strings.TrimSpace(r.Value)
		typ := strings.ToUpper(strings.TrimSpace(r.Type))
		if name == "" || val == "" || typ == "" {
			continue
		}
		k := name + "\x00" + typ + "\x00" + strings.ToLower(val)
		if seenRec[k] {
			continue
		}
		seenRec[k] = true
		r.Name, r.Type, r.Value = name, typ, val
		recs = append(recs, r)
	}
	b.LocalRecords = recs

	seenClient := map[string]bool{}
	var clients []store.ExportClient
	for _, c := range b.Export.Clients {
		name := strings.TrimSpace(c.Name)
		if name == "" && len(c.IPs) == 0 {
			continue
		}
		k := strings.ToLower(name) + "\x00" + strings.Join(c.IPs, ",")
		if seenClient[k] {
			continue
		}
		seenClient[k] = true
		clients = append(clients, c)
	}
	b.Export.Clients = clients
}

func ipRecordType(ipStr string) (string, string) {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return "", ""
	}
	if v4 := ip.To4(); v4 != nil && !strings.Contains(ipStr, ":") {
		return "A", v4.String()
	}
	return "AAAA", ip.String()
}
