package sysdns

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Linux has no single DNS setting, so three backends are tried in this order:
//
//  1. systemd-resolved (Ubuntu, Fedora, Debian 12+, Arch): per-link settings via
//     resolvectl. They are runtime-only, so a reboot returns to the defaults
//     even if blockerd dies without cleaning up.
//  2. NetworkManager without resolved: edits the active connection profiles.
//  3. A plain /etc/resolv.conf: rewrites the nameserver lines.

type linuxBackend interface {
	services() ([]string, error)
	current(svc string) ([]string, error)
	set(svc string, servers []string) error
	primary() (string, error)
}

var (
	beOnce sync.Once
	be     linuxBackend
)

func backend() linuxBackend {
	beOnce.Do(func() {
		switch {
		case resolvedActive():
			be = resolvedBackend{}
		case nmRunning():
			be = &nmBackend{dev: map[string]string{}}
		default:
			be = resolvConfBackend{}
		}
	})
	return be
}

func services() ([]string, error)          { return backend().services() }
func current(svc string) ([]string, error) { return backend().current(svc) }
func set(svc string, s []string) error     { return backend().set(svc, s) }
func PrimaryService() (string, error)      { return backend().primary() }

func flush() {
	_, _ = out("resolvectl", "flush-caches")
	_, _ = out("nscd", "-i", "hosts")
}

// Backend returns which mechanism is in use, for logs and the status API.
func Backend() string {
	switch backend().(type) {
	case resolvedBackend:
		return "systemd-resolved"
	case *nmBackend:
		return "NetworkManager"
	default:
		return "resolv.conf"
	}
}

// primaryDev returns the network device that carries the default route.
func primaryDev() (string, error) {
	o, err := out("ip", "-o", "route", "get", "1.1.1.1")
	if err != nil {
		return "", err
	}
	f := strings.Fields(o)
	for i, w := range f {
		if w == "dev" && i+1 < len(f) {
			return f[i+1], nil
		}
	}
	return "", errors.New("no default route")
}

func splitServers(s string) []string {
	return strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool {
		return r == ',' || r == ' ' || r == ';' || r == '\n'
	})
}

// ---- systemd-resolved ----

type resolvedBackend struct{}

func resolvedActive() bool {
	if _, err := exec.LookPath("resolvectl"); err != nil {
		return false
	}
	if _, err := out("systemctl", "is-active", "--quiet", "systemd-resolved"); err != nil {
		return false
	}
	// Only useful when applications actually read the resolved stub.
	real, err := filepath.EvalSymlinks("/etc/resolv.conf")
	return err == nil && strings.HasPrefix(real, "/run/systemd/resolve/")
}

var resolvedLink = regexp.MustCompile(`^Link \d+ \(([^)]+)\):\s*(.*)$`)

func resolvedDNS() (map[string][]string, error) {
	o, err := out("resolvectl", "dns")
	if err != nil {
		return nil, err
	}
	m := map[string][]string{}
	for _, l := range strings.Split(o, "\n") {
		if g := resolvedLink.FindStringSubmatch(strings.TrimSpace(l)); g != nil {
			m[g[1]] = strings.Fields(g[2])
		}
	}
	return m, nil
}

func (resolvedBackend) services() ([]string, error) {
	m, err := resolvedDNS()
	if err != nil {
		return nil, err
	}
	var s []string
	for link, d := range m {
		if len(d) > 0 && link != "lo" { // only links that already have DNS
			s = append(s, link)
		}
	}
	sort.Strings(s)
	return s, nil
}

func (resolvedBackend) current(link string) ([]string, error) {
	m, err := resolvedDNS()
	if err != nil {
		return nil, err
	}
	return m[link], nil
}

func (resolvedBackend) set(link string, servers []string) error {
	if len(servers) == 1 && servers[0] == local {
		if _, err := out("resolvectl", "dns", link, local); err != nil {
			return err
		}
		// "~." routes every domain to this link's server
		_, err := out("resolvectl", "domain", link, "~.")
		return err
	}
	// Restore: drop our runtime overrides, then ask the network manager to push
	// its own settings again (the one that does not manage this link just errors).
	if _, err := out("resolvectl", "revert", link); err != nil {
		return err
	}
	_, _ = out("networkctl", "reconfigure", link)
	_, _ = out("nmcli", "device", "reapply", link)
	return nil
}

func (resolvedBackend) primary() (string, error) { return primaryDev() }

// ---- NetworkManager ----

type nmBackend struct {
	mu  sync.Mutex
	dev map[string]string // connection UUID -> device
}

func nmRunning() bool {
	o, err := out("nmcli", "-t", "-f", "RUNNING", "general")
	return err == nil && strings.TrimSpace(o) == "running"
}

// active lists active connections by UUID (names can repeat or contain colons).
func (n *nmBackend) active() ([]string, error) {
	o, err := out("nmcli", "-t", "-f", "UUID,DEVICE,TYPE", "connection", "show", "--active")
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.dev = map[string]string{}
	var ids []string
	for _, l := range strings.Split(o, "\n") {
		f := strings.Split(strings.TrimSpace(l), ":")
		if len(f) < 3 || f[1] == "" || f[1] == "lo" || f[2] == "loopback" {
			continue
		}
		n.dev[f[0]] = f[1]
		ids = append(ids, f[0])
	}
	return ids, nil
}

func (n *nmBackend) services() ([]string, error) { return n.active() }

func (n *nmBackend) current(uuid string) ([]string, error) {
	o, err := out("nmcli", "-g", "ipv4.dns", "connection", "show", "uuid", uuid)
	if err != nil {
		return nil, err
	}
	return splitServers(o), nil // empty = automatic
}

func (n *nmBackend) set(uuid string, servers []string) error {
	args := []string{"connection", "modify", "uuid", uuid}
	if len(servers) == 1 && servers[0] == local {
		args = append(args, "ipv4.dns", local, "ipv4.ignore-auto-dns", "yes", "ipv6.ignore-auto-dns", "yes")
	} else {
		ignore := "no"
		if len(servers) > 0 {
			ignore = "yes"
		}
		args = append(args, "ipv4.dns", strings.Join(servers, ","), "ipv4.ignore-auto-dns", ignore, "ipv6.ignore-auto-dns", "no")
	}
	if _, err := out("nmcli", args...); err != nil {
		return err
	}
	n.mu.Lock()
	dev := n.dev[uuid]
	n.mu.Unlock()
	if dev == "" {
		_, _ = n.active()
		n.mu.Lock()
		dev = n.dev[uuid]
		n.mu.Unlock()
	}
	if dev == "" {
		return nil
	}
	if _, err := out("nmcli", "device", "reapply", dev); err != nil {
		_, err = out("nmcli", "connection", "up", "uuid", uuid) // reapply can be refused; fall back
		return err
	}
	return nil
}

func (n *nmBackend) primary() (string, error) {
	d, err := primaryDev()
	if err != nil {
		return "", err
	}
	if _, err := n.active(); err != nil {
		return "", err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for u, dv := range n.dev {
		if dv == d {
			return u, nil
		}
	}
	return "", fmt.Errorf("no NetworkManager connection for %s", d)
}

// ---- plain /etc/resolv.conf ----

const resolvPath = "/etc/resolv.conf"
const resolvMark = "# managed by Blocker"

type resolvConfBackend struct{}

func (resolvConfBackend) services() ([]string, error) {
	if fi, err := os.Lstat(resolvPath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s is a symlink managed by another tool (resolvconf, netconfig...); automatic DNS setup is not supported on this system", resolvPath)
	}
	return []string{resolvPath}, nil
}

func (resolvConfBackend) current(string) ([]string, error) {
	b, err := os.ReadFile(resolvPath)
	if err != nil {
		return nil, err
	}
	var ns []string
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "nameserver" {
			ns = append(ns, f[1])
		}
	}
	return ns, nil
}

func (resolvConfBackend) set(_ string, servers []string) error {
	b, _ := os.ReadFile(resolvPath) // a missing file is fine
	var keep []string               // search / options / domain lines survive
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == "nameserver" {
			continue
		}
		if t := strings.TrimSpace(l); t == "" || strings.HasPrefix(t, resolvMark) {
			continue
		}
		keep = append(keep, l)
	}
	var sb strings.Builder
	if len(servers) == 1 && servers[0] == local {
		sb.WriteString(resolvMark + "; the original is restored when it stops\n")
	}
	for _, s := range servers {
		fmt.Fprintf(&sb, "nameserver %s\n", s)
	}
	for _, l := range keep {
		sb.WriteString(l + "\n")
	}
	tmp := resolvPath + ".blocker.tmp"
	if err := os.WriteFile(tmp, []byte(sb.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, resolvPath)
}

func (resolvConfBackend) primary() (string, error) { return resolvPath, nil }
