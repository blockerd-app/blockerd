package migrate

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/blockerd-app/blockerd/internal/localdns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func parsePiHoleTarGz(data []byte) (*Bundle, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer gz.Close()
	return parsePiHoleTar(gz)
}

func parsePiHoleTar(r io.Reader) (*Bundle, error) {
	tr := tar.NewReader(r)
	files := map[string][]byte{}
	var totalBytes int64
	count := 0

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		count++
		if count > maxArchiveFiles {
			return nil, fmt.Errorf("archive contains too many files (max %d)", maxArchiveFiles)
		}
		clean := normalizeArchivePath(hdr.Name)
		if !wantPiHoleFile(clean) {
			continue
		}
		remain := maxExtractedBytes - totalBytes
		if remain <= 0 {
			return nil, fmt.Errorf("archive exceeds max extracted size (%d MiB)", maxExtractedBytes>>20)
		}
		b, err := io.ReadAll(io.LimitReader(tr, remain+1))
		if err != nil {
			return nil, fmt.Errorf("read %s from tar: %w", clean, err)
		}
		totalBytes += int64(len(b))
		if totalBytes > maxExtractedBytes {
			return nil, fmt.Errorf("archive exceeds max extracted size (%d MiB)", maxExtractedBytes>>20)
		}
		files[clean] = b
	}

	return buildPiHoleBundle(files, SourcePiHoleV5, "Pi-hole Teleporter")
}

func parsePiHoleZip(data []byte) (*Bundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid zip archive: %w", err)
	}
	files := map[string][]byte{}
	var totalBytes int64
	if len(zr.File) > maxArchiveFiles {
		return nil, fmt.Errorf("archive contains too many files (max %d)", maxArchiveFiles)
	}

	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		clean := normalizeArchivePath(zf.Name)
		if !wantPiHoleFile(clean) {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, fmt.Errorf("open %s in zip: %w", clean, err)
		}
		remain := maxExtractedBytes - totalBytes
		b, err := io.ReadAll(io.LimitReader(rc, remain+1))
		_ = rc.Close()
		if err != nil {
			return nil, fmt.Errorf("read %s in zip: %w", clean, err)
		}
		totalBytes += int64(len(b))
		if totalBytes > maxExtractedBytes {
			return nil, fmt.Errorf("archive exceeds max extracted size (%d MiB)", maxExtractedBytes>>20)
		}
		files[clean] = b
	}

	source := SourcePiHoleV6
	label := "Pi-hole v6 Teleporter"
	if _, hasGravity := findFileBySuffix(files, "gravity.db"); !hasGravity {
		if _, hasToml := findFileBySuffix(files, "pihole.toml"); !hasToml {
			source = SourcePiHoleV5
			label = "Pi-hole Teleporter"
		}
	}
	return buildPiHoleBundle(files, source, label)
}

func normalizeArchivePath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	return strings.ToLower(name)
}

func wantPiHoleFile(p string) bool {
	base := path.Base(p)
	switch base {
	case "adlist.json", "adlists.list", "domainlist.json", "whitelist.txt", "blacklist.txt",
		"regex.list", "custom.list", "client.json", "gravity.db", "pihole.toml",
		"05-pihole-custom-cname.conf":
		return true
	}
	return strings.HasSuffix(base, ".conf") && strings.Contains(p, "dnsmasq")
}

func findFileBySuffix(files map[string][]byte, suffix string) ([]byte, bool) {
	suffix = strings.ToLower(suffix)
	for k, v := range files {
		if k == suffix || strings.HasSuffix(k, "/"+suffix) {
			return v, true
		}
	}
	return nil, false
}

func buildPiHoleBundle(files map[string][]byte, source, label string) (*Bundle, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("no Pi-hole configuration files found in archive (expected adlist.json, domainlist.json, custom.list, gravity.db, or pihole.toml)")
	}
	b := &Bundle{
		Source:      source,
		SourceLabel: label,
	}

	// Pi-hole v6 gravity.db (SQLite)
	if dbBytes, ok := findFileBySuffix(files, "gravity.db"); ok {
		if err := parsePiHoleGravityDB(dbBytes, b); err != nil {
			b.Warnings = append(b.Warnings, fmt.Sprintf("Could not read gravity.db: %v", err))
		}
	}

	// Pi-hole v5 JSON exports
	if raw, ok := findFileBySuffix(files, "adlist.json"); ok {
		parsePiHoleAdlistJSON(raw, b)
	} else if raw, ok := findFileBySuffix(files, "adlists.list"); ok {
		parsePiHoleAdlistsTxt(raw, b)
	}

	if raw, ok := findFileBySuffix(files, "domainlist.json"); ok {
		parsePiHoleDomainlistJSON(raw, b)
	} else {
		if raw, ok := findFileBySuffix(files, "whitelist.txt"); ok {
			parsePiHolePlainDomains(raw, "allow", false, b)
		}
		if raw, ok := findFileBySuffix(files, "blacklist.txt"); ok {
			parsePiHolePlainDomains(raw, "deny", false, b)
		}
		if raw, ok := findFileBySuffix(files, "regex.list"); ok {
			parsePiHolePlainDomains(raw, "deny", true, b)
		}
	}

	if raw, ok := findFileBySuffix(files, "client.json"); ok {
		parsePiHoleClientJSON(raw, b)
	}

	// Custom Local DNS (v5 custom.list + dnsmasq CNAMEs; v6 pihole.toml)
	if raw, ok := findFileBySuffix(files, "custom.list"); ok {
		parsePiHoleHostsText(string(raw), b)
	}
	for k, raw := range files {
		if strings.HasSuffix(k, ".conf") && (strings.Contains(k, "cname") || strings.Contains(k, "dnsmasq")) {
			parseDnsmasqCNAMEs(string(raw), b)
		}
	}
	if raw, ok := findFileBySuffix(files, "pihole.toml"); ok {
		parsePiHoleTOML(string(raw), b)
	}

	b.finalize()
	return b, nil
}

func parsePiHoleTOMLStandalone(text string) (*Bundle, error) {
	b := &Bundle{
		Source:      SourcePiHoleV6,
		SourceLabel: "Pi-hole v6 (pihole.toml)",
	}
	parsePiHoleTOML(text, b)
	b.finalize()
	return b, nil
}

func parsePiHoleHostsStandalone(text string) (*Bundle, error) {
	b := &Bundle{
		Source:      SourcePiHoleHosts,
		SourceLabel: "Pi-hole Custom DNS (custom.list)",
	}
	parsePiHoleHostsText(text, b)
	b.finalize()
	return b, nil
}

type piholeAdlistRow struct {
	Address string `json:"address"`
	Enabled any    `json:"enabled"`
}

func toBoolEnabled(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case int:
		return x != 0
	case string:
		x = strings.TrimSpace(strings.ToLower(x))
		return x == "1" || x == "true" || x == "yes"
	default:
		return true
	}
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		var n int
		_, _ = fmt.Sscanf(strings.TrimSpace(x), "%d", &n)
		return n
	default:
		return -1
	}
}

func parsePiHoleAdlistJSON(raw []byte, b *Bundle) {
	var rows []piholeAdlistRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped malformed adlist.json: %v", err))
		return
	}
	for _, r := range rows {
		if u := strings.TrimSpace(r.Address); u != "" {
			b.Export.Lists = append(b.Export.Lists, store.ExportList{
				URL:     u,
				Enabled: toBoolEnabled(r.Enabled),
			})
		}
	}
}

func parsePiHoleAdlistsTxt(raw []byte, b *Bundle) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			b.Export.Lists = append(b.Export.Lists, store.ExportList{URL: fields[0], Enabled: true})
		}
	}
}

type piholeDomainRow struct {
	Type    any    `json:"type"`
	Domain  string `json:"domain"`
	Enabled any    `json:"enabled"`
}

func parsePiHoleDomainlistJSON(raw []byte, b *Bundle) {
	var rows []piholeDomainRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped malformed domainlist.json: %v", err))
		return
	}
	disabled := 0
	for _, r := range rows {
		if !toBoolEnabled(r.Enabled) {
			disabled++
			continue
		}
		addPiHoleDomainRule(toInt(r.Type), r.Domain, b)
	}
	if disabled > 0 {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped %d disabled Pi-hole domain %s", disabled, plural(disabled, "rule", "rules")))
	}
}

func addPiHoleDomainRule(typ int, rawDomain string, b *Bundle) {
	d := strings.TrimSpace(rawDomain)
	if d == "" {
		return
	}
	switch typ {
	case 0: // exact allow
		b.Export.Rules = append(b.Export.Rules, store.ExportRule{Domain: d, Kind: "allow", Global: true})
	case 1: // exact deny
		b.Export.Rules = append(b.Export.Rules, store.ExportRule{Domain: d, Kind: "deny", Global: true})
	case 2: // regex allow
		b.Export.Rules = append(b.Export.Rules, store.ExportRule{Domain: wrapRegex(d), Kind: "allow", Global: true})
	case 3: // regex deny
		b.Export.Rules = append(b.Export.Rules, store.ExportRule{Domain: wrapRegex(d), Kind: "deny", Global: true})
	}
}

func wrapRegex(pattern string) string {
	if strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") && len(pattern) >= 2 {
		return pattern
	}
	return "/" + pattern + "/"
}

func parsePiHolePlainDomains(raw []byte, kind string, regex bool, b *Bundle) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if regex {
			line = wrapRegex(line)
		}
		b.Export.Rules = append(b.Export.Rules, store.ExportRule{Domain: line, Kind: kind, Global: true})
	}
}

type piholeClientRow struct {
	IP      string `json:"ip"`
	Comment string `json:"comment"`
}

func parsePiHoleClientJSON(raw []byte, b *Bundle) {
	var rows []piholeClientRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return
	}
	for _, r := range rows {
		ip := strings.TrimSpace(r.IP)
		if parsed := net.ParseIP(ip); parsed != nil {
			name := strings.TrimSpace(r.Comment)
			if name == "" {
				name = parsed.String()
			}
			b.Export.Clients = append(b.Export.Clients, store.ExportClient{
				Name: name,
				IPs:  []string{parsed.String()},
			})
		}
	}
}

// parsePiHoleGravityDB reads Pi-hole v6's SQLite gravity.db (adlist, domainlist, client).
func parsePiHoleGravityDB(dbBytes []byte, b *Bundle) error {
	dir, err := os.MkdirTemp("", "blockerd-pihole-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	dbPath := filepath.Join(dir, "gravity.db")
	if err := os.WriteFile(dbPath, dbBytes, 0o600); err != nil {
		return err
	}

	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()

	// 1. adlist table (Pi-hole v6 also supports type=0 blocklist, type=1 allowlist)
	if rows, err := db.Query(`SELECT address, enabled FROM adlist`); err == nil {
		for rows.Next() {
			var addr string
			var en int
			if rows.Scan(&addr, &en) == nil && strings.TrimSpace(addr) != "" {
				b.Export.Lists = append(b.Export.Lists, store.ExportList{
					URL:     strings.TrimSpace(addr),
					Enabled: en != 0,
				})
			}
		}
		_ = rows.Close()
	}

	// 2. domainlist table
	if rows, err := db.Query(`SELECT type, domain, enabled FROM domainlist`); err == nil {
		disabled := 0
		for rows.Next() {
			var typ, en int
			var dom string
			if rows.Scan(&typ, &dom, &en) == nil {
				if en == 0 {
					disabled++
					continue
				}
				addPiHoleDomainRule(typ, dom, b)
			}
		}
		_ = rows.Close()
		if disabled > 0 {
			b.Warnings = append(b.Warnings, fmt.Sprintf("Skipped %d disabled Pi-hole domain %s", disabled, plural(disabled, "rule", "rules")))
		}
	}

	// 3. client table
	if rows, err := db.Query(`SELECT ip, COALESCE(comment, '') FROM client`); err == nil {
		for rows.Next() {
			var ip, comment string
			if rows.Scan(&ip, &comment) == nil {
				if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
					name := strings.TrimSpace(comment)
					if name == "" {
						name = parsed.String()
					}
					b.Export.Clients = append(b.Export.Clients, store.ExportClient{
						Name: name,
						IPs:  []string{parsed.String()},
					})
				}
			}
		}
		_ = rows.Close()
	}

	return nil
}

// parsePiHoleHostsText parses custom.list ("10.0.2.10 nas.home").
func parsePiHoleHostsText(text string, b *Bundle) {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		typ, val := ipRecordType(fields[0])
		if typ == "" {
			continue
		}
		for _, host := range fields[1:] {
			host = strings.TrimSuffix(strings.TrimSpace(host), ".")
			if host == "" {
				continue
			}
			b.LocalRecords = append(b.LocalRecords, localdns.Record{
				Name:    host,
				Type:    typ,
				Value:   val,
				Comment: "Imported from Pi-hole",
			})
		}
	}
}

// parseDnsmasqCNAMEs parses dnsmasq cname=alias,target lines.
func parseDnsmasqCNAMEs(text string, b *Bundle) {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(line), "cname=") {
			continue
		}
		rest := strings.TrimSpace(line[len("cname="):])
		parts := strings.Split(rest, ",")
		if len(parts) < 2 {
			continue
		}
		alias := strings.TrimSuffix(strings.TrimSpace(parts[0]), ".")
		target := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".")
		if alias != "" && target != "" {
			b.LocalRecords = append(b.LocalRecords, localdns.Record{
				Name:    alias,
				Type:    "CNAME",
				Value:   target,
				Comment: "Imported from Pi-hole",
			})
		}
	}
}

// parsePiHoleTOML extracts dns.hosts and dns.cnameRecords arrays from Pi-hole v6 pihole.toml.
func parsePiHoleTOML(text string, b *Bundle) {
	section := ""
	inArray := "" // "hosts" | "cnameRecords"

	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := stripTOMLComment(sc.Text())
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") && inArray == "" {
			section = strings.ToLower(strings.TrimSpace(trimmed[1 : len(trimmed)-1]))
			continue
		}
		if section != "dns" {
			continue
		}

		if inArray == "" {
			eq := strings.IndexByte(trimmed, '=')
			if eq < 0 {
				continue
			}
			key := strings.TrimSpace(trimmed[:eq])
			val := strings.TrimSpace(trimmed[eq+1:])
			if key == "hosts" || key == "cnameRecords" {
				if strings.HasPrefix(val, "[") {
					inArray = key
					val = val[1:]
					if end := strings.IndexByte(val, ']'); end >= 0 {
						consumeTOMLArrayItems(inArray, val[:end], b)
						inArray = ""
					} else {
						consumeTOMLArrayItems(inArray, val, b)
					}
				}
			}
		} else {
			if end := strings.IndexByte(trimmed, ']'); end >= 0 {
				consumeTOMLArrayItems(inArray, trimmed[:end], b)
				inArray = ""
			} else {
				consumeTOMLArrayItems(inArray, trimmed, b)
			}
		}
	}
}

func stripTOMLComment(line string) string {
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
			return line[:i]
		}
	}
	return line
}

func consumeTOMLArrayItems(kind, chunk string, b *Bundle) {
	// Extract quoted strings from the TOML array chunk.
	for i := 0; i < len(chunk); i++ {
		if chunk[i] != '"' && chunk[i] != '\'' {
			continue
		}
		quote := chunk[i]
		i++
		start := i
		for i < len(chunk) && chunk[i] != quote {
			if chunk[i] == '\\' && quote == '"' && i+1 < len(chunk) {
				i++
			}
			i++
		}
		item := strings.TrimSpace(chunk[start:i])
		if item == "" {
			continue
		}
		switch kind {
		case "hosts":
			parsePiHoleHostsText(item, b)
		case "cnameRecords":
			parts := strings.Split(item, ",")
			if len(parts) >= 2 {
				alias := strings.TrimSuffix(strings.TrimSpace(parts[0]), ".")
				target := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".")
				if alias != "" && target != "" {
					b.LocalRecords = append(b.LocalRecords, localdns.Record{
						Name:    alias,
						Type:    "CNAME",
						Value:   target,
						Comment: "Imported from Pi-hole",
					})
				}
			}
		}
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
