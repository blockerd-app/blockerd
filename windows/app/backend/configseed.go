package backend

import (
	"fmt"
	"strings"
)

// SeedConfigJSON builds the default config.json content for a freshly installed
// local service, mirroring deploy/config.json.template's shape (kept as a Go
// string here since this module can't go:embed a file outside its own tree).
// Callers should only write this when config.json does not already exist, so
// an upgrade never clobbers the user's settings.
func SeedConfigJSON(dataDir string, dnsPort, webPort int) string {
	return SeedConfigJSONWithOptions(dataDir, dnsPort, webPort, true, true)
}

// SeedConfigJSONWithOptions allows platform installers to pick OS-appropriate
// defaults (e.g. pf=false on Windows where blockerd binds 127.0.0.1:53 directly).
func SeedConfigJSONWithOptions(dataDir string, dnsPort, webPort int, usePF, sysDNS bool) string {
	return fmt.Sprintf(`{
  "mode": "standalone",
  "dns": "127.0.0.1:%d",
  "http": "127.0.0.1:%d",
  "data": %q,
  "upstream": ["1.1.1.1:53", "9.9.9.9:53"],
  "sysdns": %t,
  "pf": %t,
  "pf-port": %d,
  "retain-days": 30,
  "list-refresh": "24h",
  "category-catalog-url": "",
  "advertise": false,
  "enroll": "auto"
}
`, dnsPort, webPort, dataDir, sysDNS, usePF, dnsPort)
}

// shQuote wraps a path in single quotes for safe use inside elevated POSIX shell scripts.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// psQuote wraps a value in single quotes for safe use inside PowerShell scripts.
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// ---- Cross-platform script builders (unit-tested on every OS) ----

const (
	linuxServiceName = "blockerd"
	linuxUnitPath    = "/etc/systemd/system/blockerd.service"
	linuxBinPath     = "/usr/local/bin/blockerd"
	linuxDataDir     = "/var/lib/blockerd"
	linuxConfigPath  = linuxDataDir + "/config.json"
)

func linuxSystemdUnit() string {
	return fmt.Sprintf(`[Unit]
Description=BlockerD DNS Filter
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=%s -config %s
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
`, linuxBinPath, linuxConfigPath)
}

func linuxInstallScript(blockerExecutable string, dnsPort, webPort int) string {
	if dnsPort <= 0 {
		dnsPort = 5300
	}
	if webPort <= 0 {
		webPort = 8553
	}
	usePF := dnsPort != 53
	cfg := SeedConfigJSONWithOptions(linuxDataDir, dnsPort, webPort, usePF, true)
	unit := linuxSystemdUnit()
	return fmt.Sprintf(`#!/bin/bash
set -e
mkdir -p %s
chmod 755 %s
if [ ! -f %s ]; then
  cat > %s <<'BLOCKERD_CFG'
%s
BLOCKERD_CFG
fi
chmod 600 %s
install -d /usr/local/bin
install -m 755 %s %s
cat > %s <<'BLOCKERD_UNIT'
%s
BLOCKERD_UNIT
chmod 644 %s
systemctl daemon-reload
systemctl enable --now %s
`,
		shQuote(linuxDataDir), shQuote(linuxDataDir),
		shQuote(linuxConfigPath), shQuote(linuxConfigPath), cfg,
		shQuote(linuxConfigPath),
		shQuote(blockerExecutable), shQuote(linuxBinPath),
		shQuote(linuxUnitPath), unit,
		shQuote(linuxUnitPath),
		linuxServiceName,
	)
}

func linuxRootCleanupScript(uninstallAll, purgeData bool) string {
	var b strings.Builder
	b.WriteString(`#!/bin/bash
set -u

# 1. Stop and disable systemd service & any lingering blockerd processes
systemctl disable --now blockerd >/dev/null 2>&1 || true
rm -f /etc/systemd/system/blockerd.service
systemctl daemon-reload >/dev/null 2>&1 || true
pkill -x blockerd >/dev/null 2>&1 || true
sleep 1
pkill -9 -x blockerd >/dev/null 2>&1 || true

# 2. Remove Blocker nftables NAT redirect table (if present)
if command -v nft >/dev/null 2>&1; then
  nft delete table ip blocker >/dev/null 2>&1 || true
fi

# 3. Restore system DNS across systemd-resolved, NetworkManager, and /etc/resolv.conf
if command -v resolvectl >/dev/null 2>&1 && systemctl is-active --quiet systemd-resolved 2>/dev/null; then
  for link in $(resolvectl dns 2>/dev/null | sed -n 's/^Link [0-9]* (\([^)]*\)):.*/\1/p'); do
    [ "$link" = "lo" ] && continue
    resolvectl revert "$link" >/dev/null 2>&1 || true
    networkctl reconfigure "$link" >/dev/null 2>&1 || true
    nmcli device reapply "$link" >/dev/null 2>&1 || true
  done
  resolvectl flush-caches >/dev/null 2>&1 || true
fi

if command -v nmcli >/dev/null 2>&1 && [ "$(nmcli -t -f RUNNING general 2>/dev/null)" = "running" ]; then
  nmcli -t -f UUID,DEVICE,TYPE connection show --active 2>/dev/null | while IFS=: read -r uuid dev typ; do
    [ -z "$uuid" ] || [ "$dev" = "lo" ] || [ "$typ" = "loopback" ] && continue
    cur=$(nmcli -g ipv4.dns connection show uuid "$uuid" 2>/dev/null || true)
    if echo "$cur" | grep -q '127\.0\.0\.1'; then
      nmcli connection modify uuid "$uuid" ipv4.dns "" ipv4.ignore-auto-dns no ipv6.ignore-auto-dns no >/dev/null 2>&1 || true
      nmcli device reapply "$dev" >/dev/null 2>&1 || nmcli connection up uuid "$uuid" >/dev/null 2>&1 || true
    fi
  done
fi

if [ -f /etc/resolv.conf ] && [ ! -L /etc/resolv.conf ] && grep -q '# managed by Blocker' /etc/resolv.conf 2>/dev/null; then
  sed -i '/# managed by Blocker/d; /^nameserver[[:space:]]\+127\.0\.0\.1$/d' /etc/resolv.conf 2>/dev/null || true
fi

if command -v nscd >/dev/null 2>&1; then
  nscd -i hosts >/dev/null 2>&1 || true
fi
`)
	if uninstallAll {
		b.WriteString(`
# 4. Remove installed daemon binary, logs, and system desktop integration
rm -f /usr/local/bin/blockerd /var/log/blockerd.log /usr/share/applications/blockerd.desktop /usr/share/icons/hicolor/256x256/apps/blockerd.png
`)
		if purgeData {
			b.WriteString(`rm -rf /var/lib/blockerd
`)
		}
		b.WriteString(`if [ -f /usr/local/bin/blockerd-client ]; then
  nohup /bin/sh -c 'sleep 1.5; rm -f /usr/local/bin/blockerd-client' </dev/null >/dev/null 2>&1 &
fi
`)
	}
	return b.String()
}

func windowsInstallScript(blockerExecutable string, dnsPort, webPort int) string {
	if dnsPort <= 0 {
		dnsPort = 53
	}
	if webPort <= 0 {
		webPort = 8553
	}
	// Windows has no pf port redirect: always bind 127.0.0.1:53 directly with pf=false.
	cfg := SeedConfigJSONWithOptions(`C:\ProgramData\BlockerD`, dnsPort, webPort, false, true)
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$dataDir = Join-Path $env:ProgramData 'BlockerD'
$binDir  = Join-Path $dataDir 'bin'
$dstExe  = Join-Path $binDir 'blockerd.exe'
$cfgPath = Join-Path $dataDir 'config.json'

New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
New-Item -ItemType Directory -Force -Path $binDir  | Out-Null

if (-not (Test-Path $cfgPath)) {
$cfgText = @'
%s
'@
[System.IO.File]::WriteAllText($cfgPath, $cfgText, (New-Object System.Text.UTF8Encoding $false))
}

# Stop existing service before replacing executable
if (Get-Service -Name 'blockerd' -ErrorAction SilentlyContinue) {
  Stop-Service -Name 'blockerd' -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 600
  & sc.exe delete blockerd | Out-Null
  Start-Sleep -Milliseconds 600
}
Get-Process -Name 'blockerd' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

Copy-Item -Path %s -Destination $dstExe -Force
& $dstExe service install
& $dstExe service start
`, cfg, psQuote(blockerExecutable))
}

func windowsRootCleanupScript(uninstallAll, purgeData bool, appInstallDir string) string {
	var b strings.Builder
	b.WriteString(`$ErrorActionPreference = 'SilentlyContinue'
$dataDir = Join-Path $env:ProgramData 'BlockerD'

# 1. Stop and delete the blockerd Windows Service + any stray processes
if (Get-Service -Name 'blockerd' -ErrorAction SilentlyContinue) {
  Stop-Service -Name 'blockerd' -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 600
  & sc.exe delete blockerd | Out-Null
}
Get-Process -Name 'blockerd' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

# 2. Reset DNS to automatic (DHCP) on every active network adapter & flush DNS cache
Get-NetAdapter | Where-Object { $_.Status -eq 'Up' } | ForEach-Object {
  Set-DnsClientServerAddress -InterfaceAlias $_.Name -ResetServerAddresses -ErrorAction SilentlyContinue
}
Clear-DnsClientCache -ErrorAction SilentlyContinue
& ipconfig.exe /flushdns | Out-Null

# 3. Remove any Windows Firewall rules created for Blocker
Get-NetFirewallRule -DisplayName 'Blocker*' -ErrorAction SilentlyContinue | Remove-NetFirewallRule -ErrorAction SilentlyContinue
`)
	if uninstallAll {
		b.WriteString(`
# 4. Remove installed service binary, logs, and event log source
Remove-Item -Path (Join-Path $dataDir 'bin') -Recurse -Force -ErrorAction SilentlyContinue
Remove-Item -Path (Join-Path $dataDir '*.log') -Force -ErrorAction SilentlyContinue
if ([System.Diagnostics.EventLog]::SourceExists('blockerd')) {
  [System.Diagnostics.EventLog]::DeleteEventSource('blockerd')
}
`)
		if purgeData {
			b.WriteString(`Remove-Item -Path $dataDir -Recurse -Force -ErrorAction SilentlyContinue
`)
		}
		if appInstallDir != "" {
			fmt.Fprintf(&b, `
# 5. Remove installed desktop app directory shortly after exit
Start-Process -FilePath 'cmd.exe' -WindowStyle Hidden -ArgumentList ('/c timeout /t 2 /nobreak >nul & rmdir /s /q ' + '"' + %s + '"')
`, psQuote(appInstallDir))
		}
	}
	return b.String()
}
