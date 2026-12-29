package backend

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSeedConfigJSONValidAndStandalone(t *testing.T) {
	raw := SeedConfigJSON("/var/lib/blockerd", 5300, 8553)
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("SeedConfigJSON invalid JSON: %v\n%s", err, raw)
	}
	if m["mode"] != "standalone" {
		t.Errorf("mode = %v, want standalone", m["mode"])
	}
	if m["list-refresh"] != "24h" {
		t.Errorf("list-refresh = %v, want 24h", m["list-refresh"])
	}
}

func TestLinuxScripts(t *testing.T) {
	inst := linuxInstallScript("/tmp/blockerd", 5300, 8553)
	for _, want := range []string{
		"/var/lib/blockerd/config.json",
		"/etc/systemd/system/blockerd.service",
		"systemctl daemon-reload",
		"systemctl enable --now blockerd",
		`"mode": "standalone"`,
	} {
		if !strings.Contains(inst, want) {
			t.Errorf("linuxInstallScript missing %q", want)
		}
	}

	restore := linuxRootCleanupScript(false, false)
	for _, want := range []string{
		"systemctl disable --now blockerd",
		"nft delete table ip blocker",
		"resolvectl revert",
		"nmcli connection modify",
		"# managed by Blocker",
	} {
		if !strings.Contains(restore, want) {
			t.Errorf("linux restore script missing %q", want)
		}
	}
	if strings.Contains(restore, "rm -rf /var/lib/blockerd") || strings.Contains(restore, "rm -f /usr/local/bin/blockerd") {
		t.Error("linux restore-only script must not delete binary or user data")
	}

	uninst := linuxRootCleanupScript(true, true)
	for _, want := range []string{
		"rm -f /usr/local/bin/blockerd",
		"rm -rf /var/lib/blockerd",
		"blockerd-client",
	} {
		if !strings.Contains(uninst, want) {
			t.Errorf("linux uninstall+purge script missing %q", want)
		}
	}
}

func TestWindowsScripts(t *testing.T) {
	inst := windowsInstallScript(`C:\Program Files\BlockerD\blockerd.exe`, 53, 8553)
	for _, want := range []string{
		`C:\\ProgramData\\BlockerD`,
		`"pf": false`,
		`"dns": "127.0.0.1:53"`,
		`"mode": "standalone"`,
		"service install",
		"service start",
	} {
		if !strings.Contains(inst, want) {
			t.Errorf("windowsInstallScript missing %q", want)
		}
	}

	restore := windowsRootCleanupScript(false, false, "")
	for _, want := range []string{
		"Stop-Service -Name 'blockerd'",
		"sc.exe delete blockerd",
		"-ResetServerAddresses",
		"ipconfig.exe /flushdns",
		"Remove-NetFirewallRule",
	} {
		if !strings.Contains(restore, want) {
			t.Errorf("windows restore script missing %q", want)
		}
	}
	if strings.Contains(restore, "Remove-Item -Path $dataDir -Recurse") {
		t.Error("windows restore-only script must not delete ProgramData\\BlockerD")
	}

	uninst := windowsRootCleanupScript(true, true, `C:\Program Files\BlockerD`)
	for _, want := range []string{
		"DeleteEventSource('blockerd')",
		"Remove-Item -Path $dataDir -Recurse",
		`C:\Program Files\BlockerD`,
	} {
		if !strings.Contains(uninst, want) {
			t.Errorf("windows uninstall+purge script missing %q", want)
		}
	}
}
