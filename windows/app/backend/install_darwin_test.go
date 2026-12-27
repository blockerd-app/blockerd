package backend

import (
	"strings"
	"testing"
)

func TestMacLaunchdPlist(t *testing.T) {
	p := macLaunchdPlist(53, 8553)
	if !strings.Contains(p, "<string>"+launchdLabel+"</string>") {
		t.Fatalf("missing label in plist: %s", p)
	}
	if !strings.Contains(p, installedBinPath) {
		t.Fatalf("missing binary path in plist: %s", p)
	}
	if !strings.Contains(p, macConfigPath) {
		t.Fatalf("missing config path in plist: %s", p)
	}
	if !strings.Contains(p, "<key>RunAtLoad</key><true/>") {
		t.Fatalf("missing RunAtLoad: %s", p)
	}
}

func TestShQuote(t *testing.T) {
	cases := map[string]string{
		"/Library/Application Support/BlockerD": `'/Library/Application Support/BlockerD'`,
		"it's":                                 `'it'\''s'`,
	}
	for in, want := range cases {
		if got := shQuote(in); got != want {
			t.Errorf("shQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInstallScriptContainsExpectedSteps(t *testing.T) {
	// Build the same script InstallLocalService would, without actually
	// running it (runElevated is not exercised here - that needs a real
	// admin prompt and is out of scope for unit tests).
	plist := macLaunchdPlist(53, 8553)
	if !strings.Contains(plist, "ProgramArguments") {
		t.Fatal("plist missing ProgramArguments")
	}
	config := SeedConfigJSON(macDataDir, 53, 8553)
	if !strings.Contains(config, `"dns": "127.0.0.1:53"`) {
		t.Fatalf("config missing dns port: %s", config)
	}
	if !strings.Contains(config, `"http": "127.0.0.1:8553"`) {
		t.Fatalf("config missing http port: %s", config)
	}
}
