//go:build darwin

package sysdns

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseScutilDNSKeepsOnlyDefaultResolvers(t *testing.T) {
	out := `DNS configuration

resolver #1
  search domain[0] : corp.example.com
  nameserver[0] : 192.168.1.1
  nameserver[1] : fe80::1%en0
  if_index : 14 (en0)

resolver #2
  domain   : local
  options  : mdns

resolver #3
  domain   : corp.example.com
  nameserver[0] : 10.9.9.9

resolver #4
  nameserver[0] : 127.0.0.5
  nameserver[1] : 192.168.1.1

DNS configuration (for scoped queries)

resolver #1
  nameserver[0] : 172.16.0.1
  if_index : 14 (en0)
`
	want := []string{"192.168.1.1", "fe80::1%en0"}
	if got := parseScutilDNS(out); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := parseScutilDNS(strings.Repeat("\n", 3)); len(got) != 0 {
		t.Errorf("empty output gave %v", got)
	}
}

func TestPFRulesInterceptEverythingExceptRoot(t *testing.T) {
	got := PFRules(5300, "", "")
	for _, want := range []string{
		"rdr pass on lo0 inet proto { tcp udp } from any to 127.0.0.1 port 53 -> 127.0.0.1 port 5300",
		"no rdr on lo0 inet proto { tcp udp } from any to 127.0.0.0/8 port 53",
		"rdr pass on lo0 inet proto { tcp udp } from any to any port 53 -> 127.0.0.1 port 5300",
		"pass out on ! lo0 route-to lo0 inet proto { tcp udp } from any to any port 53 user != root keep state",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	iLocal := strings.Index(got, "to 127.0.0.1 port 53")
	iNoRdr := strings.Index(got, "no rdr on lo0")
	iAny := strings.Index(got, "to any port 53 -> 127")
	if !(iLocal >= 0 && iNoRdr > iLocal && iAny > iNoRdr) {
		t.Errorf("PF lo0 rule order wrong (want 127.0.0.1 < no rdr 127/8 < any):\n%s", got)
	}
	lan := PFRules(5300, "en0", "192.168.1.5")
	if i, j := strings.Index(lan, "to 192.168.1.5 port 53"), strings.Index(lan, "to any port 53 -> 127"); i < 0 || j < 0 || i > j {
		t.Errorf("LAN rules must precede the catch-all rdr:\n%s", lan)
	}
}

func TestParseResolverDir(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Standard /etc/resolver/corp.example.com
	write("corp.example.com", `
# WireGuard split DNS
nameserver 10.9.9.9 # primary
nameserver 10.9.9.10 ; secondary
nameserver fe80::1%utun3
`)
	// Explicit domain directive overrides filename + custom port on loopback
	write("01-consul", `
domain consul.
nameserver 127.0.0.1
port 8600
`)
	// Non-127.0.0.1 loopback alias (e.g. local VPN/split-DNS proxy on 127.0.0.5:53) must be kept
	// and take precedence over a broader parent domain.
	write("corp.example.net", "nameserver 100.110.0.0\n")
	write("gateway.ai.corp.example.net", "nameserver 127.0.0.5\nflags a\n")
	// 127.0.0.1 / ::1 on default port 53 must be skipped to prevent loops
	write("loop.example", "nameserver 127.0.0.1\nnameserver ::1\n")
	// Hidden file and directory must be ignored
	write(".hidden", "nameserver 10.1.1.1\n")
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := parseResolverDir(dir)
	want := map[string][]string{
		"corp.example.com":             {"10.9.9.9:53", "10.9.9.10:53", "[fe80::1%utun3]:53"},
		"consul":                       {"127.0.0.1:8600"},
		"corp.example.net":                {"100.110.0.0:53"},
		"gateway.ai.corp.example.net": {"127.0.0.5:53"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseResolverDir =\n  %#v\nwant\n  %#v", got, want)
	}
	if srvs := LookupDomain(got, "gateway.ai.corp.example.net"); !reflect.DeepEqual(srvs, []string{"127.0.0.5:53"}) {
		t.Errorf("LookupDomain(gateway.ai.corp.example.net) = %v, want [127.0.0.5:53]", srvs)
	}
	if srvs := LookupDomain(got, "other.corp.example.net"); !reflect.DeepEqual(srvs, []string{"100.110.0.0:53"}) {
		t.Errorf("LookupDomain(other.corp.example.net) = %v, want [100.110.0.0:53]", srvs)
	}
}

func TestParseScutilDomainDNS(t *testing.T) {
	out := `DNS configuration

resolver #1
  search domain[0] : home.arpa
  nameserver[0] : 192.168.1.1
  if_index : 14 (en0)

resolver #2
  domain   : local
  options  : mdns
  timeout  : 5

resolver #3
  domain   : corp.example.com
  nameserver[0] : 10.9.9.9
  nameserver[1] : 10.9.9.10

resolver #4
  domain   : .dev.internal.
  nameserver[0] : 127.0.0.1
  port     : 5353

resolver #5
  domain   : loop.local
  nameserver[0] : 127.0.0.1

DNS configuration (for scoped queries)

resolver #1
  domain   : scoped.only
  nameserver[0] : 172.16.0.1
`
	got := parseScutilDomainDNS(out)
	want := map[string][]string{
		"corp.example.com": {"10.9.9.9:53", "10.9.9.10:53"},
		"dev.internal":     {"127.0.0.1:5353"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseScutilDomainDNS =\n  %#v\nwant\n  %#v", got, want)
	}
}

func TestGetDomainResolversMergesResolverDirAndScutil(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "corp.example.com"), []byte("nameserver 10.9.9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldDir := resolverDir
	resolverDir = dir
	t.Cleanup(func() { resolverDir = oldDir })

	useFakeRunner(t, func(rec cmdRecord) (string, error) {
		if rec.name == "scutil" {
			return `DNS configuration

resolver #1
  domain   : corp.example.com
  nameserver[0] : 10.9.9.9
  nameserver[1] : 10.9.9.10

resolver #2
  domain   : wg.internal
  nameserver[0] : 10.200.0.1
`, nil
		}
		return "", nil
	})

	got := GetDomainResolvers()
	want := map[string][]string{
		"corp.example.com": {"10.9.9.9:53", "10.9.9.10:53"},
		"wg.internal":      {"10.200.0.1:53"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetDomainResolvers =\n  %#v\nwant\n  %#v", got, want)
	}
}
