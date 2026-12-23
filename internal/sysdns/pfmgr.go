package sysdns

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// DefaultPFAnchor lives under com.apple/*, which macOS's stock /etc/pf.conf already
// evaluates for redirects, so /etc/pf.conf never has to be edited.
const DefaultPFAnchor = "com.apple/app.blockerd"

// PFManager keeps "127.0.0.1:53 -> server:port" in pf.
//
//   - If rules that redirect destination port 53 already exist inside a pf anchor,
//     only their *target port* is changed (the originals are backed up and put back
//     by Restore). Rules in the main ruleset (/etc/pf.conf) cannot be edited here
//     and are reported instead.
//   - Otherwise one rule is installed in our own anchor.
type PFManager struct {
	Dir    string // helper data dir: backups + pf token
	Anchor string // our anchor
}

type PFRule struct {
	Anchor string `json:"anchor"`
	Rule   string `json:"rule"`
}

// ConflictError means rules redirecting port 53 already exist.
type ConflictError struct {
	Rules    []PFRule
	Editable bool // false: they live in the main ruleset
}

func (e *ConflictError) Error() string { return "pf already redirects port 53" }

var (
	// pfctl prints "to 127.0.0.1 port = 53"; hand-written files say "port 53".
	reRdr53  = regexp.MustCompile(`^rdr\b.*\bto\s+\S+\s+port\s*(?:=\s*)?53\b`)
	reTarget = regexp.MustCompile(`(->\s*\S+\s+port\s+)(\d+)`)
)

// retarget changes the target port of a "to ... port 53" redirect; other rules are untouched.
func retarget(rule string, port int) (string, bool) {
	if !reRdr53.MatchString(rule) || !reTarget.MatchString(rule) {
		return rule, false
	}
	return reTarget.ReplaceAllString(rule, "${1}"+strconv.Itoa(port)), true
}

func lines(out []byte) []string {
	var res []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "No ALTQ") && !strings.HasPrefix(l, "ALTQ") {
			res = append(res, l)
		}
	}
	return res
}

func natRules(anchor string) []string {
	args := []string{"-s", "nat"}
	if anchor != "" {
		args = []string{"-a", anchor, "-s", "nat"}
	}
	out, err := exec.Command("pfctl", args...).Output() // stdout only: warnings go to stderr
	if err != nil {
		return nil
	}
	return lines(out)
}

func subAnchors(parent string) []string {
	args := []string{"-s", "Anchors"}
	if parent != "" {
		args = []string{"-a", parent, "-s", "Anchors"}
	}
	out, err := exec.Command("pfctl", args...).Output()
	if err != nil {
		return nil
	}
	var res []string
	for _, name := range lines(out) {
		if parent != "" && !strings.HasPrefix(name, parent+"/") {
			name = parent + "/" + name
		}
		res = append(res, name)
	}
	return res
}

// scan finds rules that redirect destination port 53, in anchors and in the main ruleset.
func (m *PFManager) scan(includeOurs bool) (found []PFRule, inMain []string) {
	for _, r := range natRules("") {
		if reRdr53.MatchString(r) {
			inMain = append(inMain, r)
		}
	}
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		if depth > 3 {
			return
		}
		for _, a := range subAnchors(parent) {
			if a == m.Anchor && !includeOurs {
				continue
			}
			for _, r := range natRules(a) {
				if reRdr53.MatchString(r) {
					found = append(found, PFRule{Anchor: a, Rule: r})
				}
			}
			walk(a, depth+1)
		}
	}
	walk("", 0)
	return
}

// Apply makes 127.0.0.1:53 reach host:port. Existing rules in anchors are only
// touched when takeover is true; otherwise a ConflictError is returned.
func (m *PFManager) Apply(host string, port int, takeover bool) error {
	found, inMain := m.scan(false)
	if len(inMain) > 0 {
		rules := make([]PFRule, len(inMain))
		for i, r := range inMain {
			rules[i] = PFRule{Anchor: "main ruleset (/etc/pf.conf)", Rule: r}
		}
		return &ConflictError{Rules: rules, Editable: false}
	}
	if len(found) > 0 {
		if !takeover {
			return &ConflictError{Rules: found, Editable: true}
		}
		return m.update(found, port)
	}
	rule := fmt.Sprintf("rdr pass on lo0 inet proto { tcp udp } from any to 127.0.0.1 port 53 -> %s port %d", host, port)
	if err := m.load(m.Anchor, []string{rule}, false); err != nil {
		return err
	}
	return m.enable()
}

func (m *PFManager) update(found []PFRule, port int) error {
	anchors := map[string]bool{}
	for _, f := range found {
		anchors[f.Anchor] = true
	}
	for a := range anchors {
		all := natRules(a)
		if err := m.backup(a, all); err != nil {
			return err
		}
		out := make([]string, 0, len(all))
		for _, r := range all {
			nr, _ := retarget(r, port)
			out = append(out, nr)
		}
		if err := m.load(a, out, true); err != nil {
			return err
		}
	}
	_ = exec.Command("pfctl", "-a", m.Anchor, "-F", "all").Run() // no duplicate of our own
	return m.enable()
}

// InSync reports whether every port-53 redirect already points at port.
func (m *PFManager) InSync(port int) bool {
	found, inMain := m.scan(true)
	if len(inMain) > 0 {
		return true // not ours to fix
	}
	if len(found) == 0 {
		return false
	}
	for _, f := range found {
		t := reTarget.FindStringSubmatch(f.Rule)
		if t == nil || t[2] != strconv.Itoa(port) {
			return false
		}
	}
	return true
}

// Restore removes our rule and puts any rules we changed back exactly as they were.
func (m *PFManager) Restore() error {
	var first error
	_ = exec.Command("pfctl", "-a", m.Anchor, "-F", "all").Run()
	dir := filepath.Join(m.Dir, "pf-backup")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		anchor, err := url.PathUnescape(strings.TrimSuffix(e.Name(), ".rules"))
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		if err := m.load(anchor, lines(data), true); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
	if b, err := os.ReadFile(m.tokenPath()); err == nil {
		if tok := strings.TrimSpace(string(b)); tok != "" && tok != "none" {
			_ = exec.Command("pfctl", "-X", tok).Run()
		}
		_ = os.Remove(m.tokenPath())
	}
	return first
}

func (m *PFManager) backup(anchor string, rules []string) error {
	dir := filepath.Join(m.Dir, "pf-backup")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	p := filepath.Join(dir, url.PathEscape(anchor)+".rules")
	if _, err := os.Stat(p); err == nil {
		return nil // keep the very first (original) copy
	}
	return os.WriteFile(p, []byte(strings.Join(rules, "\n")+"\n"), 0o600)
}

// load replaces an anchor's rules from text. natOnly (-N) leaves its filter rules alone.
func (m *PFManager) load(anchor string, rules []string, natOnly bool) error {
	f, err := os.CreateTemp(m.Dir, "pf-*.conf")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, werr := f.WriteString(strings.Join(rules, "\n") + "\n")
	f.Close()
	if werr != nil {
		return werr
	}
	args := []string{"-a", anchor}
	if natOnly {
		args = append(args, "-N")
	}
	args = append(args, "-f", f.Name())
	if out, err := exec.Command("pfctl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("pfctl %s: %v: %s", anchor, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (m *PFManager) tokenPath() string { return filepath.Join(m.Dir, "pf.token") }

// enable turns pf on (reference-counted token) if it is not already on through us.
func (m *PFManager) enable() error {
	info, _ := exec.Command("pfctl", "-s", "info").Output()
	if strings.Contains(string(info), "Status: Enabled") {
		if _, err := os.Stat(m.tokenPath()); err == nil {
			return nil
		}
	}
	out, err := exec.Command("pfctl", "-E").CombinedOutput()
	if err != nil {
		return fmt.Errorf("pfctl -E: %v: %s", err, strings.TrimSpace(string(out)))
	}
	tok := "none"
	for _, l := range lines(out) {
		if strings.HasPrefix(l, "Token") {
			if i := strings.Index(l, ":"); i >= 0 {
				tok = strings.TrimSpace(l[i+1:])
			}
		}
	}
	return os.WriteFile(m.tokenPath(), []byte(tok), 0o600)
}
