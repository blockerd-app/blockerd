//go:build windows

package backend

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// runElevatedWindows writes a temporary PowerShell script and executes it via
// Windows UAC elevation (Start-Process -Verb RunAs -Wait) under a single prompt.
func runElevatedWindows(script string) error {
	f, err := os.CreateTemp("", "blocker-admin-*.ps1")
	if err != nil {
		return &APIError{Status: 0, Message: fmt.Sprintf("create temp script: %v", err)}
	}
	scriptPath := f.Name()
	defer os.Remove(scriptPath)

	// Prefix UTF-8 BOM so Windows PowerShell 5.1 reads UTF-8 scripts reliably.
	if _, err := f.WriteString("\ufeff" + script); err != nil {
		f.Close()
		return &APIError{Status: 0, Message: fmt.Sprintf("write temp script: %v", err)}
	}
	if err := f.Close(); err != nil {
		return &APIError{Status: 0, Message: fmt.Sprintf("close temp script: %v", err)}
	}

	launcher := fmt.Sprintf(
		`$p = Start-Process -FilePath 'powershell.exe' -Verb RunAs -Wait -PassThru -WindowStyle Hidden -ArgumentList @('-NoProfile','-ExecutionPolicy','Bypass','-File',%s); exit $p.ExitCode`,
		psQuote(scriptPath),
	)
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", launcher).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return &APIError{Status: 0, Message: msg}
	}
	return nil
}

// InstallLocalService installs blockerd.exe as a Windows Service under %ProgramData%\BlockerD,
// seeds config.json on first install, and starts the service under one UAC prompt.
func InstallLocalService(blockerExecutable string, dnsPort, webPort int) error {
	return runElevatedWindows(windowsInstallScript(blockerExecutable, dnsPort, webPort))
}

// UninstallLocalService stops and removes the blockerd Windows Service while keeping
// user configuration intact so the service can be re-enabled from the app.
func UninstallLocalService() error {
	const script = `$ErrorActionPreference = 'SilentlyContinue'
if (Get-Service -Name 'blockerd' -ErrorAction SilentlyContinue) {
  Stop-Service -Name 'blockerd' -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 600
  & sc.exe delete blockerd | Out-Null
}
Get-Process -Name 'blockerd' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
`
	return runElevatedWindows(script)
}

// RestoreSystemDefaults reverts every root/Administrator change on Windows: stops and
// deletes the blockerd service, resets all active adapters to automatic DHCP DNS,
// flushes the DNS cache, and clears Blocker firewall rules. Keeps the app installed
// so the user can re-enable Blocker anytime via Start service.
func RestoreSystemDefaults() error {
	return runElevatedWindows(windowsRootCleanupScript(false, false, ""))
}

// UninstallBlocker reverts every Administrator change on Windows, deletes installed
// binaries/logs/eventlog source, optionally purges %ProgramData%\BlockerD and client
// config, and removes the app directory if installed in Program Files / LocalAppData\Programs.
func UninstallBlocker(purgeData bool) error {
	appDir := ""
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		low := strings.ToLower(dir)
		if strings.Contains(low, `\program files\blockerd`) ||
			strings.Contains(low, `\program files (x86)\blockerd`) ||
			strings.Contains(low, `\appdata\local\programs\blockerd`) {
			appDir = dir
		}
	}
	if err := runElevatedWindows(windowsRootCleanupScript(true, purgeData, appDir)); err != nil {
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

// EmergencyRestoreDNS restores automatic DNS and stops the local service.
func EmergencyRestoreDNS() error {
	return RestoreSystemDefaults()
}
