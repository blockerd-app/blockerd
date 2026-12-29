#Requires -RunAsAdministrator
param(
    [Parameter(Mandatory = $true)]
    [string]$AppDir,
    [int]$DnsPort = 53,
    [int]$WebPort = 8553
)

$ErrorActionPreference = 'Stop'

$dataDir = Join-Path $env:ProgramData 'BlockerD'
$binDir  = Join-Path $dataDir 'bin'
$dstExe  = Join-Path $binDir 'blockerd.exe'
$srcExe  = Join-Path $AppDir 'blockerd.exe'
$cfgPath = Join-Path $dataDir 'config.json'

New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
New-Item -ItemType Directory -Force -Path $binDir  | Out-Null

# Create default standalone config on first install only; preserve settings on upgrade
if (-not (Test-Path $cfgPath)) {
    $cfg = [ordered]@{
        mode                   = 'standalone'
        dns                    = "127.0.0.1:$DnsPort"
        http                   = "127.0.0.1:$WebPort"
        data                   = $dataDir
        upstream               = @('1.1.1.1:53', '9.9.9.9:53')
        sysdns                 = $true
        pf                     = $false
        'pf-port'              = $DnsPort
        'retain-days'          = 30
        'list-refresh'         = '24h'
        'category-catalog-url' = ''
        advertise              = $false
        enroll                 = 'auto'
    } | ConvertTo-Json -Depth 4
    [System.IO.File]::WriteAllText($cfgPath, $cfg, (New-Object System.Text.UTF8Encoding $false))
}

# Replace existing service cleanly on reinstall/upgrade
if (Get-Service -Name 'blockerd' -ErrorAction SilentlyContinue) {
    Stop-Service -Name 'blockerd' -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 600
    & sc.exe delete blockerd | Out-Null
    Start-Sleep -Milliseconds 600
}
Get-Process -Name 'blockerd' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

Copy-Item -Path $srcExe -Destination $dstExe -Force
& $dstExe service install
& $dstExe service start
