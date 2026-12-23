package sysdns

import (
	"errors"
	"fmt"
	"net"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blockerd-app/blockerd/internal/model"
)

// fakeOS is an in-memory operating system: network services with DNS servers.
// Installing it replaces plat, so tests never touch the real network settings.
type fakeOS struct {
	mu         sync.Mutex
	order      []string
	dns        map[string][]string // service -> servers (empty = automatic)
	primary    string
	primaryErr error
	curErr     map[string]error
	setErr     map[string]error
	pfErr      error
	pfOffErr   error
	onSet      func(svc string) // runs just before a set, outside the lock
	calls      []string
	flushes    int
}

func newFake(order []string, dns map[string][]string) *fakeOS {
	return &fakeOS{order: order, dns: dns, curErr: map[string]error{}, setErr: map[string]error{}}
}

func (f *fakeOS) install(t *testing.T) {
	t.Helper()
	old := plat
	t.Cleanup(func() { plat = old })
	plat = osLayer{
		services: func() ([]string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return append([]string(nil), f.order...), nil
		},
		current: func(svc string) ([]string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if err := f.curErr[svc]; err != nil {
				return nil, err
			}
			return append([]string(nil), f.dns[svc]...), nil
		},
		set: func(svc string, servers []string) error {
			if f.onSet != nil {
				f.onSet(svc)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			f.calls = append(f.calls, fmt.Sprintf("set %s [%s]", svc, strings.Join(servers, ",")))
			if err := f.setErr[svc]; err != nil {
				return err
			}
			f.dns[svc] = append([]string(nil), servers...)
			return nil
		},
		flush: func() {
			f.mu.Lock()
			f.flushes++
			f.mu.Unlock()
		},
		primary: func() (string, error) { return f.primary, f.primaryErr },
		enablePF: func(port int, lanIf string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.calls = append(f.calls, fmt.Sprintf("enablePF %d %s", port, lanIf))
			return f.pfErr
		},
		disablePF: func() error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.calls = append(f.calls, "disablePF")
			return f.pfOffErr
		},
	}
}

func (f *fakeOS) reset() {
	f.mu.Lock()
	f.calls, f.flushes = nil, 0
	f.mu.Unlock()
}

func (f *fakeOS) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeOS) servers(svc string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dns[svc]
}

func sameServers(a, b []string) bool { return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b) }

func wantServers(t *testing.T, f *fakeOS, svc string, want ...string) {
	t.Helper()
	if got := f.servers(svc); !sameServers(got, want) {
		t.Errorf("%s DNS = %v, want %v", svc, got, want)
	}
}

func wantCalls(t *testing.T, f *fakeOS, want ...string) {
	t.Helper()
	if got := f.got(); !(len(got) == 0 && len(want) == 0) && !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

func boolp(b bool) *bool    { return &b }
func strp(s string) *string { return &s }
func twoServices() *fakeOS {
	return newFake([]string{"Wi-Fi", "Ethernet"}, map[string][]string{
		"Wi-Fi":    {"1.1.1.1", "8.8.8.8"},
		"Ethernet": nil, // automatic (DHCP)
	})
}

func TestApplyBacksUpAndPointsEveryServiceAtLocal(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)

	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", local)
	wantServers(t, f, "Ethernet", local)
	if f.flushes != 1 {
		t.Errorf("flushes = %d, want 1", f.flushes)
	}
	bk := load(dir)
	if !sameServers(bk["Wi-Fi"], []string{"1.1.1.1", "8.8.8.8"}) {
		t.Errorf("Wi-Fi backup = %v", bk["Wi-Fi"])
	}
	if v, ok := bk["Ethernet"]; !ok || len(v) != 0 {
		t.Errorf("Ethernet backup = %v (present=%v), want empty entry meaning automatic", v, ok)
	}
}

func TestApplyIsIdempotentAndNeverOverwritesTheBackup(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	f.reset()

	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f) // nothing to change
	if f.flushes != 0 {
		t.Errorf("flushes = %d, want 0", f.flushes)
	}
	// The backup must still hold the user's original DNS, not 127.0.0.1.
	if bk := load(dir); !sameServers(bk["Wi-Fi"], []string{"1.1.1.1", "8.8.8.8"}) {
		t.Errorf("backup overwritten: %v", bk["Wi-Fi"])
	}
}

func TestApplyPicksUpNewServicesLater(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	f.reset()

	f.mu.Lock()
	f.order = append(f.order, "VPN")
	f.dns["VPN"] = []string{"10.0.0.1"}
	f.mu.Unlock()

	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f, "set VPN [127.0.0.1]")
	if bk := load(dir); !sameServers(bk["VPN"], []string{"10.0.0.1"}) {
		t.Errorf("VPN backup = %v", bk["VPN"])
	}
}

func TestApplySavesBackupBeforeChangingAnything(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	f.onSet = func(svc string) {
		// at the moment of the change, the original must already be on disk
		if _, ok := load(dir)[svc]; !ok {
			t.Errorf("no backup for %s when its DNS was changed", svc)
		}
	}
	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
}

func TestApplyStopsOnErrorButKeepsTheBackup(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	f.setErr["Wi-Fi"] = errors.New("boom")

	if err := Apply(dir); err == nil {
		t.Fatal("want an error")
	}
	if _, ok := load(dir)["Wi-Fi"]; !ok {
		t.Error("backup must exist so the user can still restore")
	}
	wantServers(t, f, "Ethernet") // never reached
}

func TestApplySkipsServicesItCannotRead(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	f.curErr["Wi-Fi"] = errors.New("unreadable")

	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", "1.1.1.1", "8.8.8.8") // untouched
	wantServers(t, f, "Ethernet", local)
}

func TestApplyIgnoresACorruptBackupFile(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	if err := os.WriteFile(backupPath(dir), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", local)
}

func TestApplyReportsAnUnwritableBackupDir(t *testing.T) {
	f := twoServices()
	f.install(t)
	err := Apply(t.TempDir() + "/does/not/exist")
	if err == nil {
		t.Fatal("want an error")
	}
	if len(f.got()) != 0 {
		t.Errorf("DNS changed although the backup could not be saved: %v", f.got())
	}
}

func TestRestorePutsOriginalsBackAndRemovesTheBackup(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	f.reset()

	if err := Restore(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", "1.1.1.1", "8.8.8.8")
	wantServers(t, f, "Ethernet") // back to automatic
	if _, err := os.Stat(backupPath(dir)); !os.IsNotExist(err) {
		t.Errorf("backup file should be removed, stat err = %v", err)
	}
	if f.flushes != 1 {
		t.Errorf("flushes = %d, want 1", f.flushes)
	}
}

func TestRestoreKeepsTheBackupWhenSomethingFails(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	if err := Apply(dir); err != nil {
		t.Fatal(err)
	}
	f.setErr["Wi-Fi"] = errors.New("boom")

	if err := Restore(dir); err == nil {
		t.Fatal("want an error")
	}
	if _, err := os.Stat(backupPath(dir)); err != nil {
		t.Errorf("backup must survive a failed restore: %v", err)
	}
	wantServers(t, f, "Ethernet") // the other service was still restored
}

func TestRestoreWithoutABackupDoesNothing(t *testing.T) {
	f := twoServices()
	f.install(t)
	if err := Restore(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f)
}

func TestApplyPrimaryFollowsTheDefaultRoute(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)

	f.primary = "Wi-Fi"
	if err := ApplyPrimary(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", local)
	wantServers(t, f, "Ethernet") // not touched
	if _, ok := load(dir)["Ethernet"]; ok {
		t.Error("Ethernet must not be in the backup")
	}

	// plug in Ethernet: Wi-Fi goes back to normal, Ethernet takes over
	f.primary = "Ethernet"
	if err := ApplyPrimary(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", "1.1.1.1", "8.8.8.8")
	wantServers(t, f, "Ethernet", local)
	bk := load(dir)
	if _, ok := bk["Wi-Fi"]; ok {
		t.Error("Wi-Fi was restored, so it should leave the backup")
	}
	if _, ok := bk["Ethernet"]; !ok {
		t.Error("Ethernet should be in the backup")
	}

	// and nothing more happens while the route is stable
	f.reset()
	if err := ApplyPrimary(dir); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f)
}

func TestApplyPrimaryFallsBackToEveryServiceWithoutADefaultRoute(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	f.primaryErr = errors.New("no route")

	if err := ApplyPrimary(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", local)
	wantServers(t, f, "Ethernet", local)
}

func TestApplyNetwork(t *testing.T) {
	t.Run("empty request changes nothing", func(t *testing.T) {
		f := twoServices()
		f.install(t)
		if err := ApplyNetwork(model.NetworkReq{}, t.TempDir(), 5300); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, f)
	})

	t.Run("pf only", func(t *testing.T) {
		f := twoServices()
		f.install(t)
		if err := ApplyNetwork(model.NetworkReq{PF: boolp(true)}, t.TempDir(), 5300); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, f, "enablePF 5300 ")
		f.reset()
		if err := ApplyNetwork(model.NetworkReq{PF: boolp(false)}, t.TempDir(), 5300); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, f, "disablePF")
	})

	t.Run("sysdns only", func(t *testing.T) {
		f := twoServices()
		f.install(t)
		if err := ApplyNetwork(model.NetworkReq{SysDNS: boolp(true)}, t.TempDir(), 5300); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, f, "set Wi-Fi [127.0.0.1]", "set Ethernet [127.0.0.1]")
	})

	t.Run("lan interface is passed to the redirect", func(t *testing.T) {
		f := twoServices()
		f.install(t)
		req := model.NetworkReq{PF: boolp(true), LanIf: strp("en0")}
		if err := ApplyNetwork(req, t.TempDir(), 5300); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, f, "enablePF 5300 en0")
	})

	t.Run("turning on: redirect first, then system DNS", func(t *testing.T) {
		f := twoServices()
		f.install(t)
		req := model.NetworkReq{PF: boolp(true), SysDNS: boolp(true)}
		if err := ApplyNetwork(req, t.TempDir(), 5300); err != nil {
			t.Fatal(err)
		}
		got := f.got()
		if len(got) != 3 || got[0] != "enablePF 5300 " || !strings.HasPrefix(got[1], "set ") {
			t.Errorf("order = %q", got)
		}
	})

	t.Run("turning off: restore DNS first, then drop the redirect", func(t *testing.T) {
		f, dir := twoServices(), t.TempDir()
		f.install(t)
		if err := Apply(dir); err != nil {
			t.Fatal(err)
		}
		f.reset()
		req := model.NetworkReq{PF: boolp(false), SysDNS: boolp(false)}
		if err := ApplyNetwork(req, dir, 5300); err != nil {
			t.Fatal(err)
		}
		got := f.got()
		if len(got) != 3 || !strings.HasPrefix(got[0], "set ") || got[2] != "disablePF" {
			t.Errorf("order = %q (DNS must never point at a dead resolver)", got)
		}
	})

	t.Run("turning on stops at the first failure", func(t *testing.T) {
		f := twoServices()
		f.install(t)
		f.pfErr = errors.New("pf failed")
		req := model.NetworkReq{PF: boolp(true), SysDNS: boolp(true)}
		err := ApplyNetwork(req, t.TempDir(), 5300)
		if err == nil || !strings.Contains(err.Error(), "pf failed") {
			t.Fatalf("err = %v", err)
		}
		wantCalls(t, f, "enablePF 5300 ") // system DNS was never changed
		wantServers(t, f, "Wi-Fi", "1.1.1.1", "8.8.8.8")
	})

	t.Run("turning off keeps going and reports every error", func(t *testing.T) {
		f, dir := twoServices(), t.TempDir()
		f.install(t)
		if err := Apply(dir); err != nil {
			t.Fatal(err)
		}
		f.setErr["Wi-Fi"] = errors.New("restore failed")
		f.pfOffErr = errors.New("pf off failed")
		req := model.NetworkReq{PF: boolp(false), SysDNS: boolp(false)}
		err := ApplyNetwork(req, dir, 5300)
		if err == nil || !strings.Contains(err.Error(), "restore failed") || !strings.Contains(err.Error(), "pf off failed") {
			t.Fatalf("err = %v, want both failures", err)
		}
		if got := f.got(); got[len(got)-1] != "disablePF" {
			t.Errorf("redirect was not removed after the DNS failure: %q", got)
		}
	})
}

func TestConcurrentUseIsSafe(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	f.primary = "Wi-Fi"

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 3 {
			case 0:
				_ = Apply(dir)
			case 1:
				_ = ApplyPrimary(dir)
			default:
				_ = Restore(dir)
			}
		}(i)
	}
	wg.Wait()

	// whatever the interleaving, a final Restore must leave the originals in place
	if err := Restore(dir); err != nil {
		t.Fatal(err)
	}
	wantServers(t, f, "Wi-Fi", "1.1.1.1", "8.8.8.8")
	wantServers(t, f, "Ethernet")
}

func TestApplyPrimaryReportsAnUnreadablePrimaryService(t *testing.T) {
	f, dir := twoServices(), t.TempDir()
	f.install(t)
	f.primary = "Wi-Fi"
	f.curErr["Wi-Fi"] = errors.New("unreadable")
	if err := ApplyPrimary(dir); err == nil {
		t.Fatal("want an error")
	}
	wantCalls(t, f)
}

func TestLookupDomain(t *testing.T) {
	domains := map[string][]string{
		"example.com":     {"10.0.0.1:53"},
		"sub.example.com": {"10.0.0.2:53"},
		"consul":          {"127.0.0.1:8600"},
	}
	cases := []struct {
		name string
		want []string
	}{
		{"example.com", []string{"10.0.0.1:53"}},
		{"api.example.com", []string{"10.0.0.1:53"}},
		{"API.EXAMPLE.COM.", []string{"10.0.0.1:53"}},
		{"sub.example.com", []string{"10.0.0.2:53"}},
		{"deep.sub.example.com", []string{"10.0.0.2:53"}},
		{"db.service.consul", []string{"127.0.0.1:8600"}},
		{"consul", []string{"127.0.0.1:8600"}},
		{"notexample.com", nil},
		{"google.com", nil},
	}
	for _, tc := range cases {
		if got := LookupDomain(domains, tc.name); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("LookupDomain(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDomainResolversCachingExcludeAndOnChange(t *testing.T) {
	var (
		mu      sync.Mutex
		current = map[string][]string{
			"corp.example.com":             {"10.9.9.9:53", "127.0.0.1:5300", "127.0.0.1:53"},
			"gateway.ai.corp.example.net": {"127.0.0.5:53"},
			"corp.example.net":                {"100.110.0.0:53"},
			"consul":                       {"127.0.0.1:8600"},
		}
		calls   int
		changed []string
	)
	old := getDomainResolvers
	t.Cleanup(func() { getDomainResolvers = old })
	getDomainResolvers = func() map[string][]string {
		mu.Lock()
		defer mu.Unlock()
		calls++
		out := make(map[string][]string, len(current))
		for k, v := range current {
			out[k] = append([]string(nil), v...)
		}
		return out
	}

	lookup := DomainResolvers(25*time.Millisecond, []string{"127.0.0.1:5300"}, func(dom string) {
		mu.Lock()
		changed = append(changed, dom)
		mu.Unlock()
	})

	// Initial load filters out our own port (5300) and 127.0.0.1:53, keeps remote:53, 127.0.0.5:53, and 127.0.0.1:8600
	if got := lookup("git.corp.example.com"); !reflect.DeepEqual(got, []string{"10.9.9.9:53"}) {
		t.Fatalf("got %v, want [10.9.9.9:53]", got)
	}
	if got := lookup("gateway.ai.corp.example.net"); !reflect.DeepEqual(got, []string{"127.0.0.5:53"}) {
		t.Fatalf("got %v, want [127.0.0.5:53]", got)
	}
	if got := lookup("www.corp.example.net"); !reflect.DeepEqual(got, []string{"100.110.0.0:53"}) {
		t.Fatalf("got %v, want [100.110.0.0:53]", got)
	}
	if got := lookup("db.consul"); !reflect.DeepEqual(got, []string{"127.0.0.1:8600"}) {
		t.Fatalf("got %v, want [127.0.0.1:8600]", got)
	}
	// Cached within TTL
	_ = lookup("other.corp.example.com")
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (cached)", calls)
	}
	if len(changed) != 0 {
		t.Fatalf("initial load should not trigger onChange, got %v", changed)
	}

	// Simulate WireGuard connecting with a new split-DNS domain & updating corp.example.com
	mu.Lock()
	current["wg.internal"] = []string{"10.200.0.1:53"}
	current["corp.example.com"] = []string{"10.9.9.10:53"}
	delete(current, "consul")
	mu.Unlock()

	time.Sleep(35 * time.Millisecond)

	if got := lookup("host.wg.internal"); !reflect.DeepEqual(got, []string{"10.200.0.1:53"}) {
		t.Fatalf("after VPN connect: got %v, want [10.200.0.1:53]", got)
	}
	if got := lookup("db.consul"); got != nil {
		t.Fatalf("after removal: got %v, want nil", got)
	}
	slices.Sort(changed)
	wantChanged := []string{"consul", "corp.example.com", "wg.internal"}
	if !reflect.DeepEqual(changed, wantChanged) {
		t.Errorf("onChange = %v, want %v", changed, wantChanged)
	}
}

func TestSelfMatcherAndSystemResolverExcludeLocalLANIP(t *testing.T) {
	oldIf := listInterfaceAddrs
	oldSys := getSystemUpstreamDNS
	t.Cleanup(func() {
		listInterfaceAddrs = oldIf
		getSystemUpstreamDNS = oldSys
	})

	listInterfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
			&net.IPNet{IP: net.ParseIP("10.0.2.140"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("fd00::140"), Mask: net.CIDRMask(64, 128)},
		}, nil
	}
	getSystemUpstreamDNS = func() []string {
		return []string{"10.0.2.140", "fd00::140", "10.0.2.1", "1.1.1.1"}
	}

	// Wildcard listen ":53" must exclude all local interface IPs on port 53, keeping router & public DNS.
	cWild := NewSystemResolverCacheWithExclude(time.Minute, []string{":53"})
	if got, want := cWild.Lookup(), []string{"10.0.2.1:53", "1.1.1.1:53"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("wildcard :53 Lookup() = %v, want %v", got, want)
	}

	// Explicit LAN IP bind "10.0.2.140:53" must exclude 10.0.2.140:53 while keeping non-self addresses.
	mExplicit := NewSelfMatcher([]string{"10.0.2.140:53"})
	if !mExplicit.IsSelf("10.0.2.140:53") {
		t.Fatal("expected 10.0.2.140:53 to match explicit bind")
	}
	if mExplicit.IsSelf("10.0.2.140:5353") {
		t.Fatal("expected 10.0.2.140:5353 not to match :53 bind")
	}
	if mExplicit.IsSelf("10.0.2.1:53") {
		t.Fatal("expected router 10.0.2.1:53 not to be treated as self")
	}
	if !mExplicit.IsSelf("127.0.0.1:53") {
		t.Fatal("expected 127.0.0.1:53 to be treated as self")
	}
	if mExplicit.IsSelf("127.0.0.5:53") {
		t.Fatal("expected 127.0.0.5:53 (VPN stub) not to be treated as self")
	}
	if mExplicit.IsSelf("127.0.0.1:8600") {
		t.Fatal("expected 127.0.0.1:8600 (Consul) not to be treated as self")
	}
}
