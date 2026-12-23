//go:build darwin

package sysdns

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Optional: redirect port 53 -> an unprivileged port with macOS pf, so the
// DNS listener doesn't need to bind :53 itself.

const (
	pfAnchor       = "app.blockerd"
	pfAnchorFile   = "/etc/pf.anchors/app.blockerd"
	legacyPFAnchor = "com.local.dnsfilter"
	legacyPFFile   = "/etc/pf.anchors/com.local.dnsfilter"
	pfConf         = "/etc/pf.conf"
)

var pfToken string

func pfctlBin() string {
	if _, err := os.Stat("/sbin/pfctl"); err == nil {
		return "/sbin/pfctl"
	}
	return "pfctl"
}

func PFRuleActive(port int) bool {
	bin := pfctlBin()
	want1 := "port " + strconv.Itoa(port)
	want2 := "port = " + strconv.Itoa(port)
	for _, anchor := range []string{pfAnchor, DefaultPFAnchor, legacyPFAnchor, "com.apple/" + legacyPFAnchor} {
		out, err := exec.Command(bin, "-a", anchor, "-s", "nat").Output()
		if err != nil {
			continue
		}
		s := string(out)
		if strings.Contains(s, want1) || strings.Contains(s, want2) {
			return true
		}
	}
	return false
}

// PFRules renders the interception rules. Apps keep sending DNS to whatever
// resolver the system is configured with; the route-to rule bends every
// outgoing port-53 packet onto lo0 and the rdr rule hands it to the daemon.
// Traffic owned by root (the daemon's own upstream queries) is left alone,
// otherwise the daemon would intercept itself. lanIP/lanIf are optional
// (serve other devices).
func PFRules(port int, lanIf, lanIP string) string {
	p := strconv.Itoa(port)
	var b strings.Builder
	if lanIP != "" {
		fmt.Fprintf(&b, "rdr pass on lo0 inet proto { tcp udp } from any to %s port 53 -> %s port %s\n", lanIP, lanIP, p)
		fmt.Fprintf(&b, "rdr pass on %s inet proto { tcp udp } from any to %s port 53 -> %s port %s\n", lanIf, lanIP, lanIP, p)
	}
	// Let blockerd's own outbound queries to local VPN loopback stubs (e.g. 127.0.0.5:53,
	// 127.0.0.6:53) bypass redirection via dedicated source ports 45300:45399 (below macOS's
	// 49152..65535 ephemeral range), while redirecting ALL user/system port-53 traffic —
	// including traffic sent to 127.0.0.1:53, VPN loopback resolvers like 127.0.0.5:53, and
	// external DNS bent onto lo0 by the route-to rule — into blockerd.
	b.WriteString("no rdr on lo0 inet proto { tcp udp } from any port 45300:45399 to 127.0.0.0/8 port 53\n")
	fmt.Fprintf(&b, "rdr pass on lo0 inet proto { tcp udp } from any to any port 53 -> 127.0.0.1 port %s\n", p)
	b.WriteString("pass out on ! lo0 route-to lo0 inet proto { tcp udp } from any to any port 53 user != root keep state\n")
	return b.String()
}

func ifaceIPv4(name string) (string, error) {
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return "", err
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			return ipn.IP.String(), nil
		}
	}
	return "", fmt.Errorf("no IPv4 address on %s", name)
}

// ensureAnchorRefs inserts our anchor into /etc/pf.conf right after Apple's
// (translation rules must precede filter rules). We need both the rdr-anchor
// and the filter anchor: the interception uses a route-to rule. macOS updates
// may revert this file, so EnablePF is re-run at every daemon start.
func ensureAnchorRefs() error {
	b, err := os.ReadFile(pfConf)
	if err != nil {
		return err
	}
	s := string(b)
	rdrRef := `rdr-anchor "` + pfAnchor + `"`
	filterRef := `anchor "` + pfAnchor + `"`
	loadRef := `load anchor "` + pfAnchor + `" from "` + pfAnchorFile + `"`
	has := func(ref string) bool {
		for _, l := range strings.Split(s, "\n") {
			if strings.TrimSpace(l) == ref {
				return true
			}
		}
		return false
	}
	hasLegacy := strings.Contains(s, legacyPFAnchor)
	needRdr, needFilter, needLoad := !has(rdrRef), !has(filterRef), !has(loadRef)
	if !needRdr && !needFilter && !needLoad && !hasLegacy {
		return nil
	}
	if _, err := os.Stat(pfConf + ".blockerd.bak"); os.IsNotExist(err) {
		if _, err2 := os.Stat(pfConf + ".dnsfilter.bak"); os.IsNotExist(err2) {
			_ = os.WriteFile(pfConf+".blockerd.bak", b, 0o644)
		}
	}
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, legacyPFAnchor) {
			continue
		}
		out = append(out, l)
		switch {
		case needRdr && strings.HasPrefix(l, `rdr-anchor "com.apple/*"`):
			out = append(out, rdrRef)
		case needFilter && strings.HasPrefix(l, `anchor "com.apple/*"`):
			out = append(out, filterRef)
		case needLoad && strings.HasPrefix(l, `load anchor "com.apple"`):
			out = append(out, loadRef)
		}
	}
	_ = os.Remove(legacyPFFile)
	return os.WriteFile(pfConf, []byte(strings.Join(out, "\n")), 0o644)
}

// EnablePF installs the redirect. If lanIf != "" it also redirects traffic for
// that interface's current IPv4 address (re-run if the DHCP lease changes).
func EnablePF(port int, lanIf string) error {
	lanIP := ""
	if lanIf != "" {
		ip, err := ifaceIPv4(lanIf)
		if err != nil {
			return err
		}
		lanIP = ip
	}
	if err := os.WriteFile(pfAnchorFile, []byte(PFRules(port, lanIf, lanIP)), 0o644); err != nil {
		return err
	}
	if err := ensureAnchorRefs(); err != nil {
		return err
	}
	bin := pfctlBin()
	_ = exec.Command(bin, "-a", legacyPFAnchor, "-F", "all").Run()
	_ = exec.Command(bin, "-a", "com.apple/"+legacyPFAnchor, "-F", "all").Run()
	if out, err := exec.Command(bin, "-f", pfConf).CombinedOutput(); err != nil {
		return fmt.Errorf("pfctl -f: %v: %s", err, out)
	}
	out, _ := exec.Command(bin, "-E").CombinedOutput()
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Token") {
			if i := strings.Index(l, ":"); i >= 0 {
				pfToken = strings.TrimSpace(l[i+1:])
			}
		}
	}
	return nil
}

func DisablePF() (err error) {
	err = os.WriteFile(pfAnchorFile, nil, 0o644)
	if err != nil {
		return err
	}
	bin := pfctlBin()
	err = exec.Command(bin, "-a", pfAnchor, "-F", "all").Run()
	_ = exec.Command(bin, "-a", DefaultPFAnchor, "-F", "all").Run()
	_ = exec.Command(bin, "-a", legacyPFAnchor, "-F", "all").Run()
	_ = exec.Command(bin, "-a", "com.apple/"+legacyPFAnchor, "-F", "all").Run()
	if pfToken != "" {
		err = exec.Command(bin, "-X", pfToken).Run()
		pfToken = ""
	}
	return err
}
