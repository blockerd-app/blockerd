#Requires -RunAsAdministrator
<#
.SYNOPSIS
    Uninstalls BlockerD on Windows and restores system DNS & firewall defaults.
.PARAMETER Purge
    Also deletes saved rules, categories, database, and config in C:\ProgramData\BlockerD.
.PARAMETER RestoreOnly
    Reverts the Windows Service, DNS settings, and firewall rules while keeping installed binaries and data.
#>
param(
    [switch]$Purge,
    [switch]$RestoreOnly
)

$ErrorActionPreference = 'SilentlyContinue'
$dataDir = Join-Path $env:ProgramData 'BlockerD'

Write-Host "=== BLOCKERD WINDOWS UNINSTALLER ===" -ForegroundColor Cyan

# 1. Stop client app & blockerd Windows Service
Get-Process -Name 'blockerd-client' | Stop-Process -Force
if (Get-Service -Name 'blockerd') {
    Write-Host "Stopping and removing blockerd Windows Service..."
    Stop-Service -Name 'blockerd' -Force
    Start-Sleep -Milliseconds 600
    & sc.exe delete blockerd | Out-Null
}
Get-Process -Name 'blockerd' | Stop-Process -Force

# 2. Reset DNS to automatic (DHCP) on all active network adapters
Write-Host "Resetting active network adapters to automatic (DHCP) DNS..."
Get-NetAdapter | Where-Object { $_.Status -eq 'Up' } | ForEach-Object {
    Write-Host "  - $($_.Name)"
    Set-DnsClientServerAddress -InterfaceAlias $_.Name -ResetServerAddresses
}
Clear-DnsClientCache
& ipconfig.exe /flushdns | Out-Null

# 3. Remove any Blocker Windows Firewall rules
Get-NetFirewallRule -DisplayName 'Blocker*' | Remove-NetFirewallRule

if ($RestoreOnly) {
    Write-Host "`nSystem defaults restored. You can re-enable BlockerD anytime from the app." -ForegroundColor Green
    exit 0
}

# 4. Remove installed service files, logs, event log source, and Program Files installation
Remove-Item -Path (Join-Path $dataDir 'bin') -Recurse -Force
Remove-Item -Path (Join-Path $dataDir '*.log') -Force
if ([System.Diagnostics.EventLog]::SourceExists('blockerd')) {
    [System.Diagnostics.EventLog]::DeleteEventSource('blockerd')
}

foreach ($dir in @(
    (Join-Path $env:ProgramFiles 'BlockerD'),
    (Join-Path ${env:ProgramFiles(x86)} 'BlockerD'),
    (Join-Path $env:LOCALAPPDATA 'Programs\BlockerD')
)) {
    if ($dir -and (Test-Path $dir)) {
        Remove-Item -Path $dir -Recurse -Force
    }
}

if ($Purge) {
    Remove-Item -Path $dataDir -Recurse -Force
    Remove-Item -Path (Join-Path $env:APPDATA 'blockerd-client') -Recurse -Force
    Remove-Item -Path (Join-Path $env:APPDATA 'BlockerD') -Recurse -Force
    Write-Host "Deleted $dataDir and client settings." -ForegroundColor Yellow
} else {
    Write-Host "Data kept in $dataDir (re-run with -Purge to delete)."
}

Write-Host "`nWindows uninstall complete." -ForegroundColor Green
