package sysdns

import (
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"
)

// Linux equivalent of the macOS pf redirect: an nftables NAT table that sends
// 127.0.0.1:53 to the daemon's unprivileged port. It is optional: blockerd runs
// as root, so on Linux the simpler setup is dns "127.0.0.1:53" and no redirect.

const nftTable = "blocker"

var interfaceExists = func(name string) bool {
	_, err := net.InterfaceByName(name)
	return err == nil
}

func withStdin(s string) cmdOpt {
	return func(c *exec.Cmd) { c.Stdin = strings.NewReader(s) }
}

// EnablePF redirects local port 53 to port (and, if lanIf is set, port 53 arriving
// on that interface). It replaces any earlier rules, so it is safe to repeat.
func EnablePF(port int, lanIf string) error {
	if port == 53 {
		return nil // listening on 53 directly, nothing to redirect
	}
	if lanIf != "" {
		if strings.ContainsAny(lanIf, "\"\\ \n") {
			return fmt.Errorf("invalid interface name %q", lanIf)
		}
		if !interfaceExists(lanIf) {
			return fmt.Errorf("unknown interface %q", lanIf)
		}
	}

	var b strings.Builder
	// "table" creates it if missing so the following delete never fails
	fmt.Fprintf(&b, "table ip %s\ndelete table ip %s\n", nftTable, nftTable)
	fmt.Fprintf(&b, "table ip %s {\n", nftTable)
	b.WriteString("  chain output {\n    type nat hook output priority -100; policy accept;\n")
	for _, p := range []string{"udp", "tcp"} {
		fmt.Fprintf(&b, "    ip daddr 127.0.0.1 %s dport 53 redirect to :%d\n", p, port)
	}
	b.WriteString("  }\n")
	if lanIf != "" {
		b.WriteString("  chain prerouting {\n    type nat hook prerouting priority -100; policy accept;\n")
		for _, p := range []string{"udp", "tcp"} {
			fmt.Fprintf(&b, "    iifname %q %s dport 53 redirect to :%d\n", lanIf, p, port)
		}
		b.WriteString("  }\n")
	}
	b.WriteString("}\n")

	_, err := run(8*time.Second, "nft", []string{"-f", "-"}, withStdin(b.String()))
	return err
}

// DisablePF removes the rules. Missing rules are not an error.
func DisablePF() error {
	_, err := out("nft", "delete", "table", "ip", nftTable)
	if err != nil && (strings.Contains(err.Error(), "No such file") || strings.Contains(err.Error(), "does not exist")) {
		return nil
	}
	return err
}

// PFRuleActive reports whether the redirect to port is loaded in the kernel.
func PFRuleActive(port int) bool {
	o, err := out("nft", "list", "table", "ip", nftTable)
	return err == nil && strings.Contains(o, fmt.Sprintf(":%d", port))
}
