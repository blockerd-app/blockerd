package sysdns

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// useBackend forces one Linux backend instead of auto-detecting the real system.
func useBackend(t *testing.T, b linuxBackend) {
	t.Helper()
	beOnce = sync.Once{}
	beOnce.Do(func() { be = b })
	t.Cleanup(func() { beOnce, be = sync.Once{}, nil })
}

func TestSplitServers(t *testing.T) {
	for in, want := range map[string][]string{
		"1.1.1.1,8.8.8.8 9.9.9.9": {"1.1.1.1", "8.8.8.8", "9.9.9.9"},
		"1.1.1.1\n8.8.8.8\n":      {"1.1.1.1", "8.8.8.8"},
		"  ":                      nil,
		"":                        nil,
	} {
		if got := splitServers(in); !sameServers(got, want) {
			t.Errorf("splitServers(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPrimaryDev(t *testing.T) {
	useFakeRunner(t, func(c cmdRecord) (string, error) {
		return "1.1.1.1 via 192.168.1.1 dev enp3s0 src 192.168.1.20 uid 1000 \\    cache\n", nil
	})
	if d, err := primaryDev(); err != nil || d != "enp3s0" {
		t.Errorf("primaryDev = %q, %v", d, err)
	}

	useFakeRunner(t, func(cmdRecord) (string, error) { return "unreachable\n", nil })
	if _, err := primaryDev(); err == nil {
		t.Error("want an error when there is no dev field")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("Network is unreachable") })
	if _, err := primaryDev(); err == nil {
		t.Error("want the command error")
	}
}

func TestNMRunning(t *testing.T) {
	useFakeRunner(t, func(cmdRecord) (string, error) { return "running\n", nil })
	if !nmRunning() {
		t.Error("want true")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "not running\n", nil })
	if nmRunning() {
		t.Error("want false")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("not found") })
	if nmRunning() {
		t.Error("want false when nmcli is missing")
	}
}

func TestBackendName(t *testing.T) {
	for b, want := range map[linuxBackend]string{
		resolvedBackend{}:   "systemd-resolved",
		&nmBackend{}:        "NetworkManager",
		resolvConfBackend{}: "resolv.conf",
	} {
		useBackend(t, b)
		if got := Backend(); got != want {
			t.Errorf("Backend() = %q, want %q", got, want)
		}
	}
}

// ---------- systemd-resolved ----------

const resolvectlDNS = `Global:
Link 2 (enp3s0): 192.168.1.1 fe80::1
Link 3 (wlp2s0):
Link 4 (docker0):
Link 5 (tun0): 10.8.0.1#vpn
`

func TestResolvedListsOnlyLinksThatHaveDNS(t *testing.T) {
	useFakeRunner(t, func(c cmdRecord) (string, error) { return resolvectlDNS, nil })
	svcs, err := resolvedBackend{}.services()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"enp3s0", "tun0"}; !reflect.DeepEqual(svcs, want) {
		t.Errorf("services = %v, want %v", svcs, want)
	}
	cur, _ := resolvedBackend{}.current("enp3s0")
	if want := []string{"192.168.1.1", "fe80::1"}; !reflect.DeepEqual(cur, want) {
		t.Errorf("current = %v, want %v", cur, want)
	}
	if cur, _ := (resolvedBackend{}).current("wlp2s0"); len(cur) != 0 {
		t.Errorf("link without DNS = %v", cur)
	}
}

func TestResolvedSetLocalAndRestore(t *testing.T) {
	f := useFakeRunner(t, nil)
	if err := (resolvedBackend{}).set("enp3s0", []string{local}); err != nil {
		t.Fatal(err)
	}
	want := []string{"resolvectl dns enp3s0 127.0.0.1", "resolvectl domain enp3s0 ~."}
	if got := f.lines(); !reflect.DeepEqual(got, want) {
		t.Errorf("apply commands = %q, want %q", got, want)
	}

	f.clear()
	if err := (resolvedBackend{}).set("enp3s0", []string{"192.168.1.1"}); err != nil {
		t.Fatal(err)
	}
	want = []string{"resolvectl revert enp3s0", "networkctl reconfigure enp3s0", "nmcli device reapply enp3s0"}
	if got := f.lines(); !reflect.DeepEqual(got, want) {
		t.Errorf("restore commands = %q, want %q", got, want)
	}
}

func TestResolvedRestoreIgnoresUnmanagedReapplyErrors(t *testing.T) {
	useFakeRunner(t, func(c cmdRecord) (string, error) {
		if c.name == "networkctl" || c.name == "nmcli" {
			return "", errors.New("not managed here")
		}
		return "", nil
	})
	if err := (resolvedBackend{}).set("enp3s0", nil); err != nil {
		t.Errorf("a manager that does not own the link must not fail the restore: %v", err)
	}
}

func TestResolvedRestoreFailsWhenRevertFails(t *testing.T) {
	useFakeRunner(t, func(c cmdRecord) (string, error) {
		if strings.Contains(c.line, "revert") {
			return "", errors.New("denied")
		}
		return "", nil
	})
	if err := (resolvedBackend{}).set("enp3s0", nil); err == nil {
		t.Error("want an error")
	}
}

func TestResolvedSetLocalReportsFailures(t *testing.T) {
	for _, failing := range []string{"resolvectl dns", "resolvectl domain"} {
		useFakeRunner(t, func(c cmdRecord) (string, error) {
			if strings.HasPrefix(c.line, failing) {
				return "", errors.New("denied")
			}
			return "", nil
		})
		if err := (resolvedBackend{}).set("enp3s0", []string{local}); err == nil {
			t.Errorf("%q failing should fail set", failing)
		}
	}
}

// A small simulation of resolved plus its network manager: revert brings the
// DHCP-provided servers back. Drives the real Apply / Restore through the backend.
func TestResolvedEndToEnd(t *testing.T) {
	dhcp := map[string][]string{"enp3s0": {"192.168.1.1"}, "tun0": {"10.8.0.1"}}
	state := map[string][]string{"enp3s0": {"192.168.1.1"}, "tun0": {"10.8.0.1"}}
	f := useFakeRunner(t, func(c cmdRecord) (string, error) {
		a := c.args
		switch {
		case c.name == "resolvectl" && len(a) == 1 && a[0] == "dns":
			var b strings.Builder
			b.WriteString("Global:\n")
			for _, l := range []string{"enp3s0", "tun0"} {
				b.WriteString("Link 1 (" + l + "): " + strings.Join(state[l], " ") + "\n")
			}
			return b.String(), nil
		case c.name == "resolvectl" && a[0] == "dns":
			state[a[1]] = a[2:]
		case c.name == "resolvectl" && a[0] == "revert":
			state[a[1]] = dhcp[a[1]]
		}
		return "", nil
	})
	useBackend(t, resolvedBackend{})
	dir := t.TempDir()

	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	for l, s := range state {
		if !reflect.DeepEqual(s, []string{local}) {
			t.Errorf("%s = %v after Apply", l, s)
		}
	}
	if !contains(f.lines(), "resolvectl flush-caches") {
		t.Error("caches were not flushed")
	}
	if err := Restore(dir); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state, dhcp) {
		t.Errorf("after Restore state = %v, want %v", state, dhcp)
	}
	if _, err := os.Stat(backupPath(dir)); !os.IsNotExist(err) {
		t.Error("backup should be gone")
	}
}

// ---------- NetworkManager ----------

const nmActive = `11111111-aaaa-bbbb-cccc-000000000001:enp3s0:802-3-ethernet
22222222-aaaa-bbbb-cccc-000000000002:lo:loopback
33333333-aaaa-bbbb-cccc-000000000003:--:vpn
44444444-aaaa-bbbb-cccc-000000000004::bridge
55555555-aaaa-bbbb-cccc-000000000005:wlp2s0:802-11-wireless
`

func TestNMListsRealActiveConnections(t *testing.T) {
	useFakeRunner(t, func(cmdRecord) (string, error) { return nmActive, nil })
	n := &nmBackend{dev: map[string]string{}}
	ids, err := n.services()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"11111111-aaaa-bbbb-cccc-000000000001", "33333333-aaaa-bbbb-cccc-000000000003", "55555555-aaaa-bbbb-cccc-000000000005"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
}

func TestNMCurrent(t *testing.T) {
	f := useFakeRunner(t, func(cmdRecord) (string, error) { return "1.1.1.1,8.8.8.8\n", nil })
	n := &nmBackend{dev: map[string]string{}}
	got, err := n.current("u1")
	if err != nil || !reflect.DeepEqual(got, []string{"1.1.1.1", "8.8.8.8"}) {
		t.Errorf("current = %v, %v", got, err)
	}
	if want := "nmcli -g ipv4.dns connection show uuid u1"; f.last().line != want {
		t.Errorf("command = %q, want %q", f.last().line, want)
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "\n", nil })
	if got, _ := n.current("u1"); len(got) != 0 {
		t.Errorf("automatic profile = %v", got)
	}
}

func TestNMSetLocalThenRestore(t *testing.T) {
	f := useFakeRunner(t, nil)
	n := &nmBackend{dev: map[string]string{"u1": "enp3s0"}}

	if err := n.set("u1", []string{local}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"nmcli connection modify uuid u1 ipv4.dns 127.0.0.1 ipv4.ignore-auto-dns yes ipv6.ignore-auto-dns yes",
		"nmcli device reapply enp3s0",
	}
	if got := f.lines(); !reflect.DeepEqual(got, want) {
		t.Errorf("apply = %q, want %q", got, want)
	}

	// restore automatic: ipv4.dns is emptied (a real empty argument) and auto DNS returns
	f.clear()
	if err := n.set("u1", nil); err != nil {
		t.Fatal(err)
	}
	want = []string{"connection", "modify", "uuid", "u1", "ipv4.dns", "", "ipv4.ignore-auto-dns", "no", "ipv6.ignore-auto-dns", "no"}
	if got := f.calls[0].args; !reflect.DeepEqual(got, want) {
		t.Errorf("restore auto args = %q, want %q", got, want)
	}

	// restore static servers
	f.clear()
	if err := n.set("u1", []string{"1.1.1.1", "8.8.8.8"}); err != nil {
		t.Fatal(err)
	}
	want = []string{"connection", "modify", "uuid", "u1", "ipv4.dns", "1.1.1.1,8.8.8.8", "ipv4.ignore-auto-dns", "yes", "ipv6.ignore-auto-dns", "no"}
	if got := f.calls[0].args; !reflect.DeepEqual(got, want) {
		t.Errorf("restore static args = %q, want %q", got, want)
	}
}

func TestNMSetFallsBackToReconnectWhenReapplyIsRefused(t *testing.T) {
	f := useFakeRunner(t, func(c cmdRecord) (string, error) {
		if strings.HasPrefix(c.line, "nmcli device reapply") {
			return "", errors.New("reapply refused")
		}
		return "", nil
	})
	n := &nmBackend{dev: map[string]string{"u1": "enp3s0"}}
	if err := n.set("u1", []string{local}); err != nil {
		t.Fatal(err)
	}
	if got := f.last().line; got != "nmcli connection up uuid u1" {
		t.Errorf("last command = %q", got)
	}
}

func TestNMSetLooksUpTheDeviceWhenUnknown(t *testing.T) {
	f := useFakeRunner(t, func(c cmdRecord) (string, error) {
		if strings.Contains(c.line, "connection show --active") {
			return nmActive, nil
		}
		return "", nil
	})
	n := &nmBackend{dev: map[string]string{}}
	if err := n.set("11111111-aaaa-bbbb-cccc-000000000001", []string{local}); err != nil {
		t.Fatal(err)
	}
	if got := f.last().line; got != "nmcli device reapply enp3s0" {
		t.Errorf("last command = %q", got)
	}
}

func TestNMSetStopsWhenModifyFails(t *testing.T) {
	f := useFakeRunner(t, func(c cmdRecord) (string, error) { return "", errors.New("denied") })
	n := &nmBackend{dev: map[string]string{"u1": "enp3s0"}}
	if err := n.set("u1", []string{local}); err == nil {
		t.Fatal("want an error")
	}
	if f.count() != 1 {
		t.Errorf("ran %d commands, want only the failed modify", f.count())
	}
}

func TestNMPrimary(t *testing.T) {
	useFakeRunner(t, func(c cmdRecord) (string, error) {
		if c.name == "ip" {
			return "1.1.1.1 via 192.168.1.1 dev wlp2s0 src 192.168.1.20\n", nil
		}
		return nmActive, nil
	})
	n := &nmBackend{dev: map[string]string{}}
	if got, err := n.primary(); err != nil || got != "55555555-aaaa-bbbb-cccc-000000000005" {
		t.Errorf("primary = %q, %v", got, err)
	}

	useFakeRunner(t, func(c cmdRecord) (string, error) {
		if c.name == "ip" {
			return "1.1.1.1 via 10.0.0.1 dev ppp0\n", nil
		}
		return nmActive, nil
	})
	if _, err := n.primary(); err == nil {
		t.Error("want an error for a device NetworkManager has no connection for")
	}
}

// ---------- plain /etc/resolv.conf ----------

func useResolvConf(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "resolv.conf")
	if content != "" {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := resolvPath
	resolvPath = p
	t.Cleanup(func() { resolvPath = old })
	return p
}

func TestResolvConfCurrentIgnoresCommentsAndOtherLines(t *testing.T) {
	useResolvConf(t, "# comment\nnameserver 192.168.1.1\nsearch example.com\n  nameserver  8.8.8.8  \noptions edns0\n")
	got, err := resolvConfBackend{}.current(resolvPath)
	if err != nil || !reflect.DeepEqual(got, []string{"192.168.1.1", "8.8.8.8"}) {
		t.Errorf("current = %v, %v", got, err)
	}
}

func TestResolvConfRoundTripKeepsSearchAndOptions(t *testing.T) {
	p := useResolvConf(t, "search corp.example.com\nnameserver 192.168.1.1\nnameserver 8.8.8.8\noptions edns0\n")
	b := resolvConfBackend{}

	if err := b.set(p, []string{local}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	s := string(got)
	for _, want := range []string{resolvMark, "nameserver 127.0.0.1\n", "search corp.example.com\n", "options edns0\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("after apply %q is missing %q", s, want)
		}
	}
	if strings.Contains(s, "192.168.1.1") || strings.Contains(s, "8.8.8.8") {
		t.Errorf("old nameservers still present: %q", s)
	}

	if err := b.set(p, []string{"192.168.1.1", "8.8.8.8"}); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(p)
	s = string(got)
	if strings.Contains(s, resolvMark) || strings.Contains(s, "127.0.0.1") {
		t.Errorf("restore left our changes behind: %q", s)
	}
	cur, _ := b.current(p)
	if !reflect.DeepEqual(cur, []string{"192.168.1.1", "8.8.8.8"}) {
		t.Errorf("nameservers after restore = %v", cur)
	}
	if !strings.Contains(s, "search corp.example.com") || !strings.Contains(s, "options edns0") {
		t.Errorf("search/options lost: %q", s)
	}
	if _, err := os.Stat(p + ".blocker.tmp"); !os.IsNotExist(err) {
		t.Error("temporary file left behind")
	}
}

func TestResolvConfCreatesAMissingFile(t *testing.T) {
	p := useResolvConf(t, "")
	if err := (resolvConfBackend{}).set(p, []string{local}); err != nil {
		t.Fatal(err)
	}
	if cur, _ := (resolvConfBackend{}).current(p); !reflect.DeepEqual(cur, []string{local}) {
		t.Errorf("current = %v", cur)
	}
}

func TestResolvConfRefusesASymlinkManagedByAnotherTool(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	_ = os.WriteFile(target, []byte("nameserver 10.0.0.1\n"), 0o644)
	link := filepath.Join(dir, "resolv.conf")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks not available")
	}
	old := resolvPath
	resolvPath = link
	t.Cleanup(func() { resolvPath = old })

	if _, err := (resolvConfBackend{}).services(); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a symlink refusal", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "nameserver 10.0.0.1\n" {
		t.Error("the symlink target must not be modified")
	}
}

func TestResolvConfServicesAndPrimary(t *testing.T) {
	p := useResolvConf(t, "nameserver 1.1.1.1\n")
	if s, err := (resolvConfBackend{}).services(); err != nil || !reflect.DeepEqual(s, []string{p}) {
		t.Errorf("services = %v, %v", s, err)
	}
	if got, _ := (resolvConfBackend{}).primary(); got != p {
		t.Errorf("primary = %q", got)
	}
}

func TestResolvConfEndToEnd(t *testing.T) {
	p := useResolvConf(t, "search lan\nnameserver 192.168.1.1\n")
	useFakeRunner(t, nil) // flush() runs resolvectl / nscd
	useBackend(t, resolvConfBackend{})
	dir := t.TempDir()

	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	if cur, _ := (resolvConfBackend{}).current(p); !reflect.DeepEqual(cur, []string{local}) {
		t.Fatalf("after Apply: %v", cur)
	}
	if err := Restore(dir); err != nil {
		t.Fatal(err)
	}
	if cur, _ := (resolvConfBackend{}).current(p); !reflect.DeepEqual(cur, []string{"192.168.1.1"}) {
		t.Errorf("after Restore: %v", cur)
	}
}

// ---------- backend selection and dispatch ----------

func TestBackendAutoDetection(t *testing.T) {
	reset := func() {
		beOnce, be = sync.Once{}, nil
		t.Cleanup(func() { beOnce, be = sync.Once{}, nil })
	}

	// nothing works: plain resolv.conf
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("not available") })
	reset()
	if got := Backend(); got != "resolv.conf" {
		t.Errorf("Backend() = %q, want resolv.conf", got)
	}

	// resolved is not running, NetworkManager is
	useFakeRunner(t, func(c cmdRecord) (string, error) {
		if c.name == "nmcli" {
			return "running\n", nil
		}
		return "", errors.New("not available")
	})
	reset()
	if got := Backend(); got != "NetworkManager" {
		t.Errorf("Backend() = %q, want NetworkManager", got)
	}
}

func TestTopLevelFunctionsDispatchToTheBackend(t *testing.T) {
	p := useResolvConf(t, "nameserver 10.0.0.1\n")
	useFakeRunner(t, nil)
	useBackend(t, resolvConfBackend{})

	if s, err := services(); err != nil || !reflect.DeepEqual(s, []string{p}) {
		t.Errorf("services = %v, %v", s, err)
	}
	if c, err := current(p); err != nil || !reflect.DeepEqual(c, []string{"10.0.0.1"}) {
		t.Errorf("current = %v, %v", c, err)
	}
	if err := set(p, []string{"10.0.0.2"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := current(p); !reflect.DeepEqual(c, []string{"10.0.0.2"}) {
		t.Errorf("after set: %v", c)
	}
	if got, err := PrimaryService(); err != nil || got != p {
		t.Errorf("PrimaryService = %q, %v", got, err)
	}
}

func TestResolvedPrimaryIsTheDefaultRouteDevice(t *testing.T) {
	useFakeRunner(t, func(cmdRecord) (string, error) { return "1.1.1.1 via 10.0.0.1 dev tun0 src 10.0.0.2\n", nil })
	if got, err := (resolvedBackend{}).primary(); err != nil || got != "tun0" {
		t.Errorf("primary = %q, %v", got, err)
	}
}

func TestBackendsReportCommandFailures(t *testing.T) {
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("boom") })
	if _, err := (resolvedBackend{}).services(); err == nil {
		t.Error("resolved services: want an error")
	}
	if _, err := (resolvedBackend{}).current("x"); err == nil {
		t.Error("resolved current: want an error")
	}
	n := &nmBackend{dev: map[string]string{}}
	if _, err := n.services(); err == nil {
		t.Error("nm services: want an error")
	}
	if _, err := n.current("u"); err == nil {
		t.Error("nm current: want an error")
	}
	if _, err := n.primary(); err == nil {
		t.Error("nm primary: want an error")
	}
	if _, err := (resolvedBackend{}).primary(); err == nil {
		t.Error("resolved primary: want an error")
	}
}
