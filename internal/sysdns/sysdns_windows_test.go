package sysdns

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

// decodePS returns the PowerShell script that was passed as -EncodedCommand.
func decodePS(t *testing.T, c cmdRecord) string {
	t.Helper()
	for i, a := range c.args {
		if a == "-EncodedCommand" && i+1 < len(c.args) {
			raw, err := base64.StdEncoding.DecodeString(c.args[i+1])
			if err != nil || len(raw)%2 != 0 {
				t.Fatalf("bad -EncodedCommand: %v", err)
			}
			u := make([]uint16, len(raw)/2)
			for j := range u {
				u[j] = uint16(raw[2*j]) | uint16(raw[2*j+1])<<8
			}
			return string(utf16.Decode(u))
		}
	}
	t.Fatalf("no -EncodedCommand in %q", c.line)
	return ""
}

func envVal(env []string, key string) (string, bool) {
	for _, e := range env {
		if strings.HasPrefix(e, key+"=") {
			return strings.TrimPrefix(e, key+"="), true
		}
	}
	return "", false
}

// freshSnap clears the adapter cache so tests do not see each other's data.
func freshSnap(t *testing.T) {
	t.Helper()
	invalidate()
	t.Cleanup(invalidate)
}

func TestPSIsEncodedAndForcesUTF8(t *testing.T) {
	f := useFakeRunner(t, nil)
	if _, err := ps("Write-Output 'Подключение'", "A=1"); err != nil {
		t.Fatal(err)
	}
	c := f.last()
	if c.name != "powershell.exe" {
		t.Errorf("name = %q", c.name)
	}
	for _, want := range []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass"} {
		if !contains(c.args, want) {
			t.Errorf("args are missing %q: %q", want, c.args)
		}
	}
	script := decodePS(t, c)
	if !strings.HasPrefix(script, "[Console]::OutputEncoding=") {
		t.Errorf("script must force UTF-8 output first: %q", script)
	}
	if !strings.Contains(script, "Подключение") {
		t.Errorf("non-ASCII text lost in encoding: %q", script)
	}
	if !hasEnv(c.env, "A=1") {
		t.Error("extra environment was not passed")
	}
	if strings.Contains(c.line, "Write-Output") {
		t.Error("the script must not appear in plain text on the command line")
	}
}

func TestSnapshotParsesEveryJSONShape(t *testing.T) {
	two := `[{"Name":"Ethernet","Static":""},{"Name":"Wi-Fi","Static":"1.1.1.1,8.8.8.8"}]`
	cases := map[string][]winAdapter{
		two:                                 {{"Ethernet", ""}, {"Wi-Fi", "1.1.1.1,8.8.8.8"}},
		"\ufeff" + two:                      {{"Ethernet", ""}, {"Wi-Fi", "1.1.1.1,8.8.8.8"}},
		`{"Name":"Ethernet 2","Static":""}`: {{"Ethernet 2", ""}}, // PowerShell 5 unwraps one item
		`[]`:                                {},
		``:                                  {},
		`null`:                              {},
	}
	for in, want := range cases {
		freshSnap(t)
		useFakeRunner(t, func(cmdRecord) (string, error) { return in, nil })
		got, err := snapshot()
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

func TestSnapshotReportsBadJSONAndCommandErrors(t *testing.T) {
	freshSnap(t)
	useFakeRunner(t, func(cmdRecord) (string, error) { return "not json", nil })
	if _, err := snapshot(); err == nil {
		t.Error("want a JSON error")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "{broken", nil })
	if _, err := snapshot(); err == nil {
		t.Error("want a JSON error for a single object too")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("access denied") })
	if _, err := snapshot(); err == nil {
		t.Error("want the command error")
	}
	if _, err := services(); err == nil {
		t.Error("services must report it")
	}
	if _, err := current("x"); err == nil {
		t.Error("current must report it")
	}
}

func TestSnapshotIsCachedAndSetInvalidatesIt(t *testing.T) {
	freshSnap(t)
	f := useFakeRunner(t, func(cmdRecord) (string, error) { return `[{"Name":"Wi-Fi","Static":""}]`, nil })

	for i := 0; i < 3; i++ {
		if _, err := services(); err != nil {
			t.Fatal(err)
		}
		if _, err := current("Wi-Fi"); err != nil {
			t.Fatal(err)
		}
	}
	if f.count() != 1 {
		t.Errorf("PowerShell started %d times for 6 reads, want 1", f.count())
	}

	if err := set("Wi-Fi", []string{local}); err != nil {
		t.Fatal(err)
	}
	f.clear()
	if _, err := services(); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Errorf("cache should be dropped after a change, runs = %d", f.count())
	}
}

func TestCurrentReadsStaticServers(t *testing.T) {
	freshSnap(t)
	useFakeRunner(t, func(cmdRecord) (string, error) {
		return `[{"Name":"Ethernet","Static":""},{"Name":"Wi-Fi","Static":"1.1.1.1 8.8.8.8"}]`, nil
	})
	if got, err := current("Wi-Fi"); err != nil || !reflect.DeepEqual(got, []string{"1.1.1.1", "8.8.8.8"}) {
		t.Errorf("Wi-Fi = %v, %v", got, err)
	}
	if got, err := current("Ethernet"); err != nil || len(got) != 0 {
		t.Errorf("DHCP adapter = %v, %v (empty means automatic)", got, err)
	}
	if _, err := current("Missing"); err == nil {
		t.Error("an unknown adapter must be an error")
	}
}

func TestSetPassesValuesThroughTheEnvironment(t *testing.T) {
	freshSnap(t)
	f := useFakeRunner(t, nil)
	name := `Wi-Fi "Home" 'x'; Remove-Item C:\*` // hostile but harmless: it never reaches the script text

	if err := set(name, []string{local}); err != nil {
		t.Fatal(err)
	}
	c := f.last()
	if v, _ := envVal(c.env, "BLK_IF"); v != name {
		t.Errorf("BLK_IF = %q", v)
	}
	if v, _ := envVal(c.env, "BLK_SERVERS"); v != "127.0.0.1" {
		t.Errorf("BLK_SERVERS = %q", v)
	}
	script := decodePS(t, c)
	if !strings.Contains(script, "Set-DnsClientServerAddress") || strings.Contains(script, "Remove-Item") {
		t.Errorf("script = %q", script)
	}

	// restore to automatic: no servers, so the script resets to DHCP
	if err := set("Wi-Fi", nil); err != nil {
		t.Fatal(err)
	}
	if v, ok := envVal(f.last().env, "BLK_SERVERS"); !ok || v != "" {
		t.Errorf("BLK_SERVERS = %q (present=%v), want empty", v, ok)
	}
	if !strings.Contains(decodePS(t, f.last()), "-ResetServerAddresses") {
		t.Error("automatic restore must use -ResetServerAddresses")
	}

	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("denied") })
	if err := set("Wi-Fi", []string{local}); err == nil {
		t.Error("want the error")
	}
}

func TestPrimaryService(t *testing.T) {
	useFakeRunner(t, func(cmdRecord) (string, error) { return "\ufeffEthernet 2\r\n", nil })
	if got, err := PrimaryService(); err != nil || got != "Ethernet 2" {
		t.Errorf("PrimaryService = %q, %v", got, err)
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "\r\n", nil })
	if _, err := PrimaryService(); err == nil {
		t.Error("empty output means no default route")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("no route") })
	if _, err := PrimaryService(); err == nil {
		t.Error("want the error")
	}
}

func TestFlushClearsTheResolverCache(t *testing.T) {
	f := useFakeRunner(t, nil)
	flush()
	if got := f.lines(); !reflect.DeepEqual(got, []string{"ipconfig /flushdns"}) {
		t.Errorf("commands = %q", got)
	}
}

func TestNoRedirectOnWindows(t *testing.T) {
	if err := EnablePF(53, ""); err != nil {
		t.Errorf("port 53 needs no redirect: %v", err)
	}
	err := EnablePF(5300, "")
	if err == nil || !strings.Contains(err.Error(), "127.0.0.1:53") {
		t.Errorf("err = %v, want advice to listen on 127.0.0.1:53", err)
	}
	if DisablePF() != nil {
		t.Error("DisablePF is a no-op")
	}
	if PFRuleActive(5300) {
		t.Error("there is never a redirect")
	}
}

// A small simulation of the DnsClient settings, driven through the real Apply / Restore.
func TestWindowsEndToEnd(t *testing.T) {
	freshSnap(t)
	static := map[string]string{"Wi-Fi": "1.1.1.1,8.8.8.8", "Ethernet": ""}
	order := []string{"Wi-Fi", "Ethernet"}
	f := useFakeRunner(t, func(c cmdRecord) (string, error) {
		if c.name != "powershell.exe" { // e.g. ipconfig /flushdns
			return "", nil
		}
		switch script := decodePS(t, c); {
		case strings.Contains(script, "Get-NetAdapter | Where-Object"):
			var list []winAdapter
			for _, n := range order {
				list = append(list, winAdapter{Name: n, Static: static[n]})
			}
			b, _ := json.Marshal(list)
			return string(b), nil
		case strings.Contains(script, "Set-DnsClientServerAddress"):
			ifc, _ := envVal(c.env, "BLK_IF")
			srv, _ := envVal(c.env, "BLK_SERVERS")
			static[ifc] = srv
		}
		return "", nil
	})
	if f.count() != 0 {
		t.Fatal("nothing should have run yet")
	}
	dir := t.TempDir()

	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	for n, s := range static {
		if s != local {
			t.Errorf("%s = %q after Apply", n, s)
		}
	}
	bk := load(dir)
	if !reflect.DeepEqual(bk["Wi-Fi"], []string{"1.1.1.1", "8.8.8.8"}) {
		t.Errorf("Wi-Fi backup = %v", bk["Wi-Fi"])
	}
	if v, ok := bk["Ethernet"]; !ok || len(v) != 0 {
		t.Errorf("DHCP adapter must be backed up as empty, got %v (present=%v)", v, ok)
	}

	if err := Restore(dir); err != nil {
		t.Fatal(err)
	}
	if static["Wi-Fi"] != "1.1.1.1,8.8.8.8" || static["Ethernet"] != "" {
		t.Errorf("after Restore: %v", static)
	}
}
