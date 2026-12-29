<#
.SYNOPSIS
    Builds Blocker daemon + Wails desktop app and packages a Windows Installer (.exe) + portable .zip.
.EXAMPLE
    .\scripts\package-windows.ps1 -Version 1.0.0
#>
param(
    [string]$Version = "1.0.0",
    [string]$Arch = "amd64"
)

$ErrorActionPreference = 'Stop'
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$StageDir = Join-Path $RepoRoot 'build.noindex\win-stage'

Write-Host "=== Packaging BlockerD v$Version for Windows ($Arch) ===" -ForegroundColor Cyan

$Edition = $env:EDITION
if (-not $Edition) {
    if (Test-Path (Join-Path $RepoRoot 'pro\plugin.go')) { $Edition = 'pro' } else { $Edition = 'community' }
}
$env:VITE_EDITION = $Edition

# 1. Build embedded Web Console (web/dist)
Write-Host "[1/5] Building Web Console ($Edition)..." -ForegroundColor Yellow
Push-Location (Join-Path $RepoRoot 'web')
try {
    npm ci
    npm run build
} finally {
    Pop-Location
}

# 2. Build blockerd.exe
Write-Host "[2/5] Building blockerd.exe ($Edition)..." -ForegroundColor Yellow
New-Item -ItemType Directory -Force -Path $StageDir | Out-Null
Push-Location $RepoRoot
try {
    $env:GOOS = 'windows'
    $env:GOARCH = $Arch
    $env:CGO_ENABLED = '0'
    $ldflags = "-s -w -X github.com/blockerd-app/blockerd/internal/api.Version=$Version"
    $buildArgs = @('build', '-trimpath')
    if ($Edition -eq 'pro') {
        $buildArgs += @('-tags', 'pro')
        if ($env:BLOCKERD_LICENSE_PUBKEY) { $ldflags += " -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=$($env:BLOCKERD_LICENSE_PUBKEY)" }
        if ($env:BLOCKERD_LICENSE_SERVER) { $ldflags += " -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=$($env:BLOCKERD_LICENSE_SERVER)" }
        if ($env:BLOCKERD_PURCHASE_URL) { $ldflags += " -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=$($env:BLOCKERD_PURCHASE_URL)" }
    }
    $buildArgs += @('-ldflags', $ldflags, '-o', (Join-Path $StageDir 'blockerd.exe'), './cmd/blockerd')
    & go @buildArgs
} finally {
    Pop-Location
}

# 3. Generate Wails v3 bindings + build frontend + build blockerd-client.exe
Write-Host "[3/5] Building Wails desktop client (blockerd-client.exe)..." -ForegroundColor Yellow
$WailsDir = Join-Path $RepoRoot 'windows\app'
Push-Location $WailsDir
try {
    $SysoFile = "rsrc_windows_$Arch.syso"
    if (Get-Command wails3 -ErrorAction SilentlyContinue) {
        wails3 generate bindings -ts
        wails3 generate syso -arch $Arch -icon build\windows\icon.ico -manifest build\windows\wails.exe.manifest -info build\windows\info.json -out $SysoFile
    } else {
        go run github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0 generate bindings -ts
        go run github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0 generate syso -arch $Arch -icon build\windows\icon.ico -manifest build\windows\wails.exe.manifest -info build\windows\info.json -out $SysoFile
    }

    Push-Location (Join-Path $WailsDir 'frontend')
    try {
        npm install
        npm run build
    } finally {
        Pop-Location
    }

    $env:GOOS = 'windows'
    $env:GOARCH = $Arch
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    try {
        go build -tags production -trimpath -ldflags "-H=windowsgui -s -w -X app/backend.AppVersion=$Version" -o (Join-Path $StageDir 'blockerd-client.exe') .
    } finally {
        Remove-Item $SysoFile -ErrorAction SilentlyContinue
    }
} finally {
    Pop-Location
}

# 4. Generate Windows .ico from assets/icon.png & copy installer helper scripts
Write-Host "[4/5] Staging icon and installer scripts..." -ForegroundColor Yellow
$IconSrc = Join-Path $RepoRoot 'assets\icon.png'
$IconDst = Join-Path $StageDir 'blockerd.ico'

Add-Type -AssemblyName System.Drawing
$pngImg = [System.Drawing.Image]::FromFile($IconSrc)
try {
    $bmp = New-Object System.Drawing.Bitmap(256, 256)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $g.DrawImage($pngImg, 0, 0, 256, 256)
    $g.Dispose()

    $pngStream = New-Object System.IO.MemoryStream
    $bmp.Save($pngStream, [System.Drawing.Imaging.ImageFormat]::Png)
    $pngBytes = $pngStream.ToArray()
    $pngStream.Dispose()
    $bmp.Dispose()

    # Standard 256x256 PNG-in-ICO header (supported on Windows Vista+)
    $icoStream = [System.IO.File]::Create($IconDst)
    $writer = New-Object System.IO.BinaryWriter($icoStream)
    $writer.Write([UInt16]0)             # reserved
    $writer.Write([UInt16]1)             # type = ICO
    $writer.Write([UInt16]1)             # image count = 1
    $writer.Write([Byte]0)               # width 256 -> 0
    $writer.Write([Byte]0)               # height 256 -> 0
    $writer.Write([Byte]0)               # color palette
    $writer.Write([Byte]0)               # reserved
    $writer.Write([UInt16]1)             # planes
    $writer.Write([UInt16]32)            # bpp
    $writer.Write([UInt32]$pngBytes.Length)
    $writer.Write([UInt32]22)            # offset (6 + 16)
    $writer.Write($pngBytes)
    $writer.Close()
    $icoStream.Close()
} finally {
    $pngImg.Dispose()
}

Copy-Item (Join-Path $RepoRoot 'deploy\windows\postinstall-windows.ps1') $StageDir -Force
Copy-Item (Join-Path $RepoRoot 'scripts\uninstall-windows.ps1') $StageDir -Force

# Portable zip archive (always produced)
$ZipOut = Join-Path $RepoRoot "BlockerD-windows-$Arch.zip"
if (Test-Path $ZipOut) { Remove-Item $ZipOut -Force }
Compress-Archive -Path (Join-Path $StageDir '*') -DestinationPath $ZipOut

# 5. Compile Inno Setup installer (.exe)
Write-Host "[5/5] Building Windows Installer (.exe) via Inno Setup..." -ForegroundColor Yellow
$iscc = Get-Command ISCC.exe -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source
if (-not $iscc) {
    foreach ($candidate in @(
        'C:\Program Files (x86)\Inno Setup 6\ISCC.exe',
        'C:\Program Files\Inno Setup 6\ISCC.exe'
    )) {
        if (Test-Path $candidate) { $iscc = $candidate; break }
    }
}

if ($iscc) {
    & $iscc "/DAppVersion=$Version" "/DSourceDir=$StageDir" "/DOutputDir=$RepoRoot" (Join-Path $RepoRoot 'deploy\windows\blocker.iss')
    Write-Host "Success! Created:" -ForegroundColor Green
    Write-Host "  - $(Join-Path $RepoRoot "BlockerD-Installer-windows-$Arch.exe")" -ForegroundColor Green
    Write-Host "  - $ZipOut" -ForegroundColor Green
} else {
    Write-Warning "Inno Setup (ISCC.exe) not found. Install via: winget install JRSoftware.InnoSetup"
    Write-Host "Created portable zip at: $ZipOut" -ForegroundColor Green
}
