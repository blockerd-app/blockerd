package sysdns

import (
	"errors"
	"strings"
	"testing"
)

func TestEnablePFOnPort53NeedsNoRedirect(t *testing.T) {
	f := useFakeRunner(t, nil)
	if err := EnablePF(53, ""); err != nil {
		t.Fatal(err)
	}
	if f.count() != 0 {
		t.Errorf("ran %v, want nothing", f.lines())
	}
}

func TestEnablePFWritesTheLocalRedirect(t *testing.T) {
	f := useFakeRunner(t, nil)
	if err := EnablePF(5300, ""); err != nil {
		t.Fatal(err)
	}
	c := f.last()
	if c.line != "nft -f -" {
		t.Errorf("command = %q", c.line)
	}
	for _, want := range []string{
		"table ip blocker\ndelete table ip blocker\n", // idempotent replace
		"hook output priority -100",
		"ip daddr 127.0.0.1 udp dport 53 redirect to :5300",
		"ip daddr 127.0.0.1 tcp dport 53 redirect to :5300",
	} {
		if !strings.Contains(c.stdin, want) {
			t.Errorf("script is missing %q:\n%s", want, c.stdin)
		}
	}
	if strings.Contains(c.stdin, "prerouting") {
		t.Errorf("no LAN interface was requested:\n%s", c.stdin)
	}
}

func TestEnablePFAddsALANChain(t *testing.T) {
	f := useFakeRunner(t, nil)
	if err := EnablePF(5300, "lo"); err != nil { // lo exists on every Linux box
		t.Fatal(err)
	}
	s := f.last().stdin
	for _, want := range []string{"hook prerouting", `iifname "lo" udp dport 53 redirect to :5300`, `iifname "lo" tcp dport 53 redirect to :5300`} {
		if !strings.Contains(s, want) {
			t.Errorf("script is missing %q:\n%s", want, s)
		}
	}
}

func TestEnablePFRejectsBadInterfaceNames(t *testing.T) {
	f := useFakeRunner(t, nil)
	for _, name := range []string{
		`eth0"; flush ruleset; #`, "eth 0", "eth0\nflush ruleset", `a\b`, "doesnotexist0",
	} {
		if err := EnablePF(5300, name); err == nil {
			t.Errorf("%q must be rejected", name)
		}
	}
	if f.count() != 0 {
		t.Errorf("nft must never run for a rejected name, ran %v", f.lines())
	}
}

func TestEnablePFReportsNftFailure(t *testing.T) {
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("nft: not found") })
	if err := EnablePF(5300, ""); err == nil {
		t.Error("want an error")
	}
}

func TestDisablePF(t *testing.T) {
	f := useFakeRunner(t, nil)
	if err := DisablePF(); err != nil {
		t.Fatal(err)
	}
	if got := f.last().line; got != "nft delete table ip blocker" {
		t.Errorf("command = %q", got)
	}

	for _, msg := range []string{"Error: No such file or directory", "table does not exist"} {
		useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New(msg) })
		if err := DisablePF(); err != nil {
			t.Errorf("%q means the rules were already gone, got %v", msg, err)
		}
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("permission denied") })
	if err := DisablePF(); err == nil {
		t.Error("a real failure must be reported")
	}
}

func TestPFRuleActive(t *testing.T) {
	table := "table ip blocker {\n chain output {\n  ip daddr 127.0.0.1 udp dport 53 redirect to :5300\n }\n}\n"
	useFakeRunner(t, func(cmdRecord) (string, error) { return table, nil })
	if !PFRuleActive(5300) {
		t.Error("rule for 5300 should be active")
	}
	if PFRuleActive(5400) {
		t.Error("rule for another port must not count")
	}
	useFakeRunner(t, func(cmdRecord) (string, error) { return "", errors.New("no such table") })
	if PFRuleActive(5300) {
		t.Error("no table means no rule")
	}
}

// Even if an interface with a hostile name really existed, it must never reach nft.
func TestEnablePFFiltersNamesEvenForRealInterfaces(t *testing.T) {
	old := interfaceExists
	interfaceExists = func(string) bool { return true }
	t.Cleanup(func() { interfaceExists = old })
	f := useFakeRunner(t, nil)

	for _, name := range []string{`a"b`, "a b", `a\b`, "a\nb"} {
		if err := EnablePF(5300, name); err == nil {
			t.Errorf("%q must be rejected by the character filter", name)
		}
	}
	if f.count() != 0 {
		t.Errorf("nft ran for a rejected name: %v", f.lines())
	}
	if err := EnablePF(5300, "br-0a1b2c"); err != nil { // ordinary names still pass
		t.Errorf("a normal name was rejected: %v", err)
	}
}
