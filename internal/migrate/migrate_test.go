package migrate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func buildTestTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildTestZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParsePiHoleV5Teleporter(t *testing.T) {
	raw := buildTestTarGz(t, map[string]string{
		"adlist.json": `[
			{"address":"https://big.oisd.nl/","enabled":1},
			{"address":"https://example.com/disabled.txt","enabled":0}
		]`,
		"domainlist.json": `[
			{"type":0,"domain":"good.example.com","enabled":1},
			{"type":1,"domain":"ads.example.com","enabled":1},
			{"type":3,"domain":"^track\\..*\\.net$","enabled":1},
			{"type":1,"domain":"disabled.example.com","enabled":0}
		]`,
		"custom.list": `10.0.2.10 nas.home
fd00::10 nas.home
`,
		"dnsmasq.d/05-pihole-custom-cname.conf": `cname=photos.home,nas.home
`,
		"client.json": `[{"ip":"10.0.2.55","comment":"Kids iPad"}]`,
	})

	b, err := Parse("pi-hole-teleporter.tar.gz", raw)
	if err != nil {
		t.Fatalf("Parse v5 error: %v", err)
	}
	if b.Source != SourcePiHoleV5 {
		t.Errorf("got source %q, want %q", b.Source, SourcePiHoleV5)
	}
	if len(b.Export.Lists) != 2 || !b.Export.Lists[0].Enabled || b.Export.Lists[1].Enabled {
		t.Errorf("unexpected lists: %+v", b.Export.Lists)
	}
	if len(b.Export.Rules) != 3 {
		t.Fatalf("expected 3 enabled rules, got %+v", b.Export.Rules)
	}
	if b.Export.Rules[0].Kind != "allow" || b.Export.Rules[0].Domain != "good.example.com" {
		t.Errorf("unexpected rule 0: %+v", b.Export.Rules[0])
	}
	if b.Export.Rules[2].Kind != "deny" || b.Export.Rules[2].Domain != `/^track\..*\.net$/` {
		t.Errorf("unexpected regex rule 2: %+v", b.Export.Rules[2])
	}
	if len(b.LocalRecords) != 3 {
		t.Fatalf("expected 3 local records (A, AAAA, CNAME), got %+v", b.LocalRecords)
	}
	if len(b.Export.Clients) != 1 || b.Export.Clients[0].Name != "Kids iPad" {
		t.Errorf("unexpected clients: %+v", b.Export.Clients)
	}
	if len(b.Warnings) != 1 {
		t.Errorf("expected 1 warning for disabled rule, got %+v", b.Warnings)
	}
}

func TestParsePiHoleV6TeleporterZip(t *testing.T) {
	// Create a real miniature SQLite gravity.db
	dbPath := filepath.Join(t.TempDir(), "gravity.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE adlist(id INTEGER PRIMARY KEY, address TEXT, enabled INTEGER);
		CREATE TABLE domainlist(id INTEGER PRIMARY KEY, type INTEGER, domain TEXT, enabled INTEGER);
		CREATE TABLE client(id INTEGER PRIMARY KEY, ip TEXT, comment TEXT);
		INSERT INTO adlist(address, enabled) VALUES('https://hagezi.org/pro.txt', 1);
		INSERT INTO domainlist(type, domain, enabled) VALUES(0, 'safe.org', 1), (1, 'bad.org', 1);
		INSERT INTO client(ip, comment) VALUES('10.0.2.88', 'Apple TV');
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	dbBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	tomlCfg := `
[dns]
  hosts = [
    "10.0.2.20 proxmox.lan",
    "10.0.2.21 synology.lan"
  ]
  cnameRecords = [
    "media.lan,synology.lan"
  ]
`
	raw := buildTestZip(t, map[string][]byte{
		"etc/pihole/gravity.db":  dbBytes,
		"etc/pihole/pihole.toml": []byte(tomlCfg),
	})

	b, err := Parse("pi-hole-v6-teleporter.zip", raw)
	if err != nil {
		t.Fatalf("Parse v6 zip error: %v", err)
	}
	if b.Source != SourcePiHoleV6 {
		t.Errorf("got source %q, want %q", b.Source, SourcePiHoleV6)
	}
	if len(b.Export.Lists) != 1 || b.Export.Lists[0].URL != "https://hagezi.org/pro.txt" {
		t.Errorf("unexpected lists: %+v", b.Export.Lists)
	}
	if len(b.Export.Rules) != 2 {
		t.Errorf("unexpected rules: %+v", b.Export.Rules)
	}
	if len(b.LocalRecords) != 3 {
		t.Errorf("expected 3 local records from pihole.toml, got %+v", b.LocalRecords)
	}
	if len(b.Export.Clients) != 1 || b.Export.Clients[0].Name != "Apple TV" {
		t.Errorf("unexpected clients: %+v", b.Export.Clients)
	}
}

func TestParseAdGuardHomeYAML(t *testing.T) {
	yamlDoc := `
http:
  address: 0.0.0.0:3000
dns:
  bind_hosts:
    - 0.0.0.0
filters:
  - enabled: true
    url: https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt
    name: AdGuard DNS filter
    id: 1
  - enabled: false
    url: 'https://oisd.nl/small.txt'
    name: OISD Small
whitelist_filters:
  - enabled: true
    url: https://example.com/allow.txt
user_rules:
  - '! Custom rules'
  - '||ads.tracker.io^'
  - '@@||metrics.good.com^$important'
  - '||*.telemetry.net^'
  - '/^ad[0-9]+\.example\.com$/'
  - '||special.com^$dnstype=AAAA'
  - ''
filtering:
  protection_enabled: true
  rewrites:
    - domain: homeassistant.lan
      answer: 10.0.2.40
    - domain: ha.lan
      answer: homeassistant.lan
    - domain: blocked-rewrite.com
      answer: 0.0.0.0
clients:
  persistent:
    - name: Living Room Shield
      ids:
        - 10.0.2.70
        - aa:bb:cc:dd:ee:ff
      use_global_settings: true
schema_version: 29
`
	b, err := Parse("AdGuardHome.yaml", []byte(yamlDoc))
	if err != nil {
		t.Fatalf("Parse AdGuardHome.yaml error: %v", err)
	}
	if b.Source != SourceAdGuardHome {
		t.Errorf("got source %q, want %q", b.Source, SourceAdGuardHome)
	}
	if len(b.Export.Lists) != 2 || !b.Export.Lists[0].Enabled || b.Export.Lists[1].Enabled {
		t.Errorf("unexpected lists: %+v", b.Export.Lists)
	}
	// 4 user_rules + 1 sinkhole rewrite (0.0.0.0 -> deny) = 5 rules
	if len(b.Export.Rules) != 5 {
		t.Fatalf("expected 5 rules, got %+v", b.Export.Rules)
	}
	if b.Export.Rules[0].Domain != "ads.tracker.io" || b.Export.Rules[0].Kind != "deny" {
		t.Errorf("unexpected rule 0: %+v", b.Export.Rules[0])
	}
	if b.Export.Rules[1].Domain != "metrics.good.com" || b.Export.Rules[1].Kind != "allow" {
		t.Errorf("unexpected rule 1: %+v", b.Export.Rules[1])
	}
	if b.Export.Rules[2].Domain != "*.telemetry.net" || b.Export.Rules[2].Kind != "deny" {
		t.Errorf("unexpected rule 2: %+v", b.Export.Rules[2])
	}
	if len(b.LocalRecords) != 2 {
		t.Fatalf("expected 2 local records (A + CNAME), got %+v", b.LocalRecords)
	}
	if b.LocalRecords[0].Type != "A" || b.LocalRecords[1].Type != "CNAME" {
		t.Errorf("unexpected local records: %+v", b.LocalRecords)
	}
	if len(b.Export.Clients) != 1 || b.Export.Clients[0].Name != "Living Room Shield" || len(b.Export.Clients[0].IPs) != 1 {
		t.Errorf("unexpected clients: %+v", b.Export.Clients)
	}
	if len(b.Warnings) != 2 {
		t.Errorf("expected 2 warnings (whitelist_filters + $dnstype rule), got %+v", b.Warnings)
	}
}
