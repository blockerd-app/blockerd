package backend

import (
	"fmt"
	"os/exec"
	"strings"
)

// macOS install/uninstall for the local blockerd service, as a plain Go port
// of scripts/dev-install.sh / scripts/dev-uninstall.sh's manual launchctl path
// (SMAppService itself has no Go binding and no scriptable equivalent of its
// Login-Items approval flow, so this uses one admin-password prompt instead,
// via the same `osascript ... with administrator privileges` idiom already
// used by the macOS app's emergency DNS restore).

const (
	launchdLabel     = "com.local.dnsfilter"
	launchdPlistPath = "/Library/LaunchDaemons/" + launchdLabel + ".plist"
	installedBinPath = "/usr/local/libexec/blockerd"
	macDataDir       = "/Library/Application Support/BlockerD"
	macConfigPath    = macDataDir + "/config.json"
)

func macLaunchdPlist(dnsPort, webPort int) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array>
    <string>%s</string>
    <string>-config</string>
    <string>%s</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/var/log/blockerd.log</string>
  <key>StandardErrorPath</key><string>/var/log/blockerd.log</string>
</dict></plist>
`, launchdLabel, installedBinPath, macConfigPath)
}

// runElevated runs one shell script as root via a single AppleScript
// "administrator privileges" prompt, so the user is asked only once even
// though the script does several root-owned steps.
func runElevated(script string) error {
	// AppleScript double-quoted strings: backslash and " must be escaped.
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(script)
	src := fmt.Sprintf(`do shell script "%s" with administrator privileges`, escaped)
	out, err := exec.Command("osascript", "-e", src).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return &APIError{Status: 0, Message: msg}
	}
	return nil
}

// InstallLocalService copies blockerExecutable to /usr/local/libexec/blockerd,
// seeds config.json on first install only, writes and loads the LaunchDaemon
// plist. Mirrors scripts/dev-install.sh "serve" mode + scripts/postinstall's
// first-install config seeding, both run under one elevation prompt.
func InstallLocalService(blockerExecutable string, dnsPort, webPort int) error {
	plist := macLaunchdPlist(dnsPort, webPort)
	config := SeedConfigJSON(macDataDir, dnsPort, webPort)

	script := fmt.Sprintf(`set -e
mkdir -p %s
chown root:wheel %s
chmod 755 %s
if [ ! -f %s ]; then
  cat > %s <<'BLOCKERD_CFG'
%s
BLOCKERD_CFG
fi
chown root:wheel %s
chmod 600 %s
install -d /usr/local/libexec
install -m 755 %s %s
cat > %s <<'BLOCKERD_PLIST'
%s
BLOCKERD_PLIST
chown root:wheel %s
chmod 644 %s
launchctl bootout system/%s 2>/dev/null || true
launchctl bootstrap system %s
`,
		shQuote(macDataDir), shQuote(macDataDir), shQuote(macDataDir),
		shQuote(macConfigPath), shQuote(macConfigPath), config,
		shQuote(macConfigPath), shQuote(macConfigPath),
		shQuote(blockerExecutable), shQuote(installedBinPath),
		shQuote(launchdPlistPath), plist,
		shQuote(launchdPlistPath), shQuote(launchdPlistPath),
		launchdLabel,
		shQuote(launchdPlistPath),
	)
	return runElevated(script)
}

// UninstallLocalService stops and removes the LaunchDaemon. Mirrors
// AppModelExt.stopLocalService()'s svc.unregister() (the caller should call
// SetNetwork(false, false) first, same as stopLocalService does, before this).
func UninstallLocalService() error {
	script := fmt.Sprintf(`set -e
launchctl bootout system/%s 2>/dev/null || true
rm -f %s
`, launchdLabel, shQuote(launchdPlistPath))
	return runElevated(script)
}
