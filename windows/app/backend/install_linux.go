//go:build linux

package backend

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// runElevatedLinux runs a bash script as root via pkexec (PolicyKit GUI prompt)
// or directly if already running as root.
func runElevatedLinux(script string) error {
	f, err := os.CreateTemp("", "blocker-admin-*.sh")
	if err != nil {
		return &APIError{Status: 0, Message: fmt.Sprintf("create temp script: %v", err)}
	}
	scriptPath := f.Name()
	defer os.Remove(scriptPath)

	if _, err := f.WriteString(script); err != nil {
		f.Close()
		return &APIError{Status: 0, Message: fmt.Sprintf("write temp script: %v", err)}
	}
	if err := f.Close(); err != nil {
		return &APIError{Status: 0, Message: fmt.Sprintf("close temp script: %v", err)}
	}
	_ = os.Chmod(scriptPath, 0o700)

	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.Command("/bin/bash", scriptPath)
	} else if pkexec, err := exec.LookPath("pkexec"); err == nil {
		cmd = exec.Command(pkexec, "/bin/bash", scriptPath)
	} else {
		return &APIError{Status: 0, Message: "pkexec is required for root elevation on Linux (or run scripts/uninstall-linux.sh with sudo)"}
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return &APIError{Status: 0, Message: msg}
	}
	return nil
}

// InstallLocalService installs blockerd to /usr/local/bin/blockerd, seeds
// /var/lib/blockerd/config.json on first install, writes the systemd unit,
// and enables + starts blockerd.service under one elevation prompt.
func InstallLocalService(blockerExecutable string, dnsPort, webPort int) error {
	return runElevatedLinux(linuxInstallScript(blockerExecutable, dnsPort, webPort))
}

// UninstallLocalService stops and disables the blockerd systemd unit while
// leaving user data intact so it can be re-enabled from the app.
func UninstallLocalService() error {
	const script = `#!/bin/bash
set -u
systemctl disable --now blockerd >/dev/null 2>&1 || true
rm -f /etc/systemd/system/blockerd.service
systemctl daemon-reload >/dev/null 2>&1 || true
`
	return runElevatedLinux(script)
}

// RestoreSystemDefaults reverts every root-level Linux configuration: stops &
// disables blockerd.service, deletes BlockerD's nftables table, restores DNS across
// systemd-resolved / NetworkManager / /etc/resolv.conf, and flushes DNS caches.
// Keeps the app and /var/lib/blockerd intact so the user can re-enable via Start service.
func RestoreSystemDefaults() error {
	return runElevatedLinux(linuxRootCleanupScript(false, false))
}

// UninstallBlocker reverts every root-level Linux configuration, removes
// /usr/local/bin/blockerd, logs, desktop entry, optional /var/lib/blockerd and
// user config, and schedules removal of /usr/local/bin/blockerd-client if present.
func UninstallBlocker(purgeData bool) error {
	if err := runElevatedLinux(linuxRootCleanupScript(true, purgeData)); err != nil {
		return err
	}
	if purgeData {
		if cfgDir, err := os.UserConfigDir(); err == nil {
			_ = os.RemoveAll(filepath.Join(cfgDir, "blockerd-client"))
			_ = os.RemoveAll(filepath.Join(cfgDir, "BlockerD"))
		}
	}
	return nil
}

// EmergencyRestoreDNS reverts nftables rules, systemd service, and system DNS.
func EmergencyRestoreDNS() error {
	return RestoreSystemDefaults()
}
