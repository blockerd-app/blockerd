#!/usr/bin/env bash
set -euo pipefail

VERSION="${VERSION:-1.0.0}"
ARCH="${ARCH:-amd64}"
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STAGE_DIR="$REPO_ROOT/build.noindex/win-stage"

echo "=== Cross-packaging Blocker v${VERSION} for Windows (${ARCH}) ==="

if [ -z "${EDITION:-}" ]; then
    if [ -f "$REPO_ROOT/pro/plugin.go" ]; then EDITION=pro; else EDITION=community; fi
fi
GO_BUILD_TAGS=()
if [ "$EDITION" = "pro" ]; then
    GO_BUILD_TAGS=(-tags pro)
    export VITE_EDITION=pro
else
    export VITE_EDITION=community
fi

# 1. Build embedded Web Console (web/dist)
echo "[1/5] Building Web Console (${EDITION})..."
(cd "$REPO_ROOT/web" && ([ -d node_modules ] || npm install) && npm run build)

# 2. Cross-compile blockerd.exe (pure Go)
echo "[2/5] Cross-compiling blockerd.exe (${EDITION}, windows/${ARCH})..."
rm -rf "$STAGE_DIR"
mkdir -p "$STAGE_DIR"
LDFLAGS="-s -w"
if [ "$EDITION" = "pro" ]; then
    [ -n "${BLOCKERD_LICENSE_PUBKEY:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=${BLOCKERD_LICENSE_PUBKEY}"
    [ -n "${BLOCKERD_LICENSE_SERVER:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=${BLOCKERD_LICENSE_SERVER}"
    [ -n "${BLOCKERD_PURCHASE_URL:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=${BLOCKERD_PURCHASE_URL}"
fi
(cd "$REPO_ROOT" && CGO_ENABLED=0 GOOS=windows GOARCH="$ARCH" go build ${GO_BUILD_TAGS[@]+"${GO_BUILD_TAGS[@]}"} -trimpath -ldflags "$LDFLAGS" -o "$STAGE_DIR/blockerd.exe" ./cmd/blockerd)

# 3. Generate Wails v3 bindings, build frontend, and cross-compile blocker-client.exe (pure Go on Windows!)
echo "[3/5] Cross-compiling Wails desktop client (blocker-client.exe)..."
(
    cd "$REPO_ROOT/windows/app"
    if command -v wails3 >/dev/null 2>&1; then
        wails3 generate bindings -ts
    else
        go run github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0 generate bindings -ts
    fi
    (cd frontend && ([ -d node_modules ] || npm install) && npm run build)
    CGO_ENABLED=0 GOOS=windows GOARCH="$ARCH" go build -tags production -trimpath \
        -ldflags "-H=windowsgui -s -w" -o "$STAGE_DIR/blocker-client.exe" .
)

# 4. Generate 256x256 blocker.ico from assets/icon.png & copy installer scripts
echo "[4/5] Generating blocker.ico and staging scripts..."
PNG_256="$STAGE_DIR/icon-256.png"
if command -v sips >/dev/null 2>&1; then
    sips -z 256 256 "$REPO_ROOT/assets/icon.png" --out "$PNG_256" >/dev/null
else
    cp "$REPO_ROOT/assets/icon.png" "$PNG_256"
fi
python3 - "$PNG_256" "$STAGE_DIR/blocker.ico" <<'PY'
import struct, sys
png = open(sys.argv[1], "rb").read()
# Standard 256x256 PNG-in-ICO header (Windows Vista+)
hdr = struct.pack("<HHHBBBBHHII", 0, 1, 1, 0, 0, 0, 0, 1, 32, len(png), 22)
open(sys.argv[2], "wb").write(hdr + png)
PY
rm -f "$PNG_256"

cp "$REPO_ROOT/deploy/windows/postinstall-windows.ps1" "$STAGE_DIR/"
cp "$REPO_ROOT/scripts/uninstall-windows.ps1" "$STAGE_DIR/"

ZIP_OUT="$REPO_ROOT/Blocker-windows-${ARCH}.zip"
rm -f "$ZIP_OUT"
(cd "$STAGE_DIR" && zip -q -r "$ZIP_OUT" .)

# 5. Build native Windows .exe installer via NSIS if makensis is installed
echo "[5/5] Building Windows .exe installer (NSIS)..."
EXE_OUT="$REPO_ROOT/BlockerInstaller-windows-${ARCH}.exe"
if command -v makensis >/dev/null 2>&1; then
    makensis -V2 \
        -DAPP_VERSION="$VERSION" \
        -DSOURCE_DIR="$STAGE_DIR" \
        -DOUT_FILE="$EXE_OUT" \
        "$REPO_ROOT/deploy/windows/blocker.nsi"
    echo "Success! Created:"
    echo "  - $EXE_OUT"
    echo "  - $ZIP_OUT"
else
    echo "Note: 'makensis' not found — skipped .exe setup wizard."
    echo "Install NSIS on macOS to also build BlockerInstaller-windows-${ARCH}.exe:"
    echo "  brew install makensis"
    echo "Created portable Windows bundle:"
    echo "  - $ZIP_OUT"
fi
