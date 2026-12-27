#!/usr/bin/env bash
set -euo pipefail

VERSION="${VERSION:-1.0.0}"
ARCH="${ARCH:-$(go env GOARCH)}"
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STAGE_DIR="$REPO_ROOT/build.noindex/linux-stage"

echo "=== Packaging Blocker v${VERSION} for Linux (${ARCH}) ==="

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
if [ "${SKIP_FRONTEND:-0}" = "1" ]; then
    echo "[1/5] Using pre-built Web Console (web/dist)..."
else
    echo "[1/5] Building Web Console (${EDITION})..."
    (cd "$REPO_ROOT/web" && npm ci && npm run build)
fi

# 2. Build blockerd daemon
echo "[2/5] Building blockerd (${EDITION})..."
mkdir -p "$STAGE_DIR"
LDFLAGS="-s -w"
if [ "$EDITION" = "pro" ]; then
    [ -n "${BLOCKERD_LICENSE_PUBKEY:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=${BLOCKERD_LICENSE_PUBKEY}"
    [ -n "${BLOCKERD_LICENSE_SERVER:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=${BLOCKERD_LICENSE_SERVER}"
    [ -n "${BLOCKERD_PURCHASE_URL:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=${BLOCKERD_PURCHASE_URL}"
fi
(cd "$REPO_ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build ${GO_BUILD_TAGS[@]+"${GO_BUILD_TAGS[@]}"} -trimpath -ldflags "$LDFLAGS" -o "$STAGE_DIR/blockerd" ./cmd/blockerd)

# 3. Generate Wails v3 bindings + build frontend + build blocker-client
echo "[3/5] Building Wails desktop client (blocker-client)..."
(
    cd "$REPO_ROOT/windows/app"
    if [ "${SKIP_FRONTEND:-0}" != "1" ]; then
        if command -v wails3 >/dev/null 2>&1; then
            wails3 generate bindings -ts
        else
            go run github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0 generate bindings -ts
        fi
        (cd frontend && npm ci && npm run build)
    fi
    go build -tags production -trimpath -ldflags "-s -w" -o "$STAGE_DIR/blocker-client" .
)

# 4. Build native .deb and .rpm installers via nFPM
echo "[4/5] Building .deb and .rpm installers..."
run_nfpm() {
    if command -v nfpm >/dev/null 2>&1; then
        nfpm "$@"
    else
        go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.41.1 "$@"
    fi
}

export VERSION ARCH
(
    cd "$REPO_ROOT"
    run_nfpm package --config deploy/linux/nfpm.yaml --packager deb --target "$REPO_ROOT/BlockerInstaller-linux-${ARCH}.deb"
    run_nfpm package --config deploy/linux/nfpm.yaml --packager rpm --target "$REPO_ROOT/BlockerInstaller-linux-${ARCH}.rpm"
)

# 5. Build universal .tar.gz bundle with install.sh for Arch/other Linux distros
echo "[5/5] Building portable .tar.gz bundle..."
TAR_STAGE="$REPO_ROOT/build.noindex/linux-tar/blocker-${VERSION}-linux-${ARCH}"
rm -rf "$REPO_ROOT/build.noindex/linux-tar"
mkdir -p "$TAR_STAGE"
cp "$STAGE_DIR/blockerd" "$STAGE_DIR/blocker-client" "$TAR_STAGE/"
cp "$REPO_ROOT/deploy/linux/blockerd-desktop.service" "$TAR_STAGE/blockerd.service"
cp "$REPO_ROOT/deploy/linux/blocker.desktop" "$TAR_STAGE/"
cp "$REPO_ROOT/assets/icon.png" "$TAR_STAGE/blocker.png"
cp "$REPO_ROOT/scripts/uninstall-linux.sh" "$TAR_STAGE/"

cat >"$TAR_STAGE/install.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ "$(id -u)" -ne 0 ]; then exec sudo "$0" "$@"; fi
DIR="$(cd "$(dirname "$0")" && pwd)"
install -Dm755 "$DIR/blockerd" /usr/local/bin/blockerd
install -Dm755 "$DIR/blocker-client" /usr/local/bin/blocker-client
install -Dm755 "$DIR/uninstall-linux.sh" /usr/local/share/blockerd/uninstall-linux.sh
install -Dm644 "$DIR/blockerd.service" /etc/systemd/system/blockerd.service
install -Dm644 "$DIR/blocker.desktop" /usr/share/applications/blocker.desktop
install -Dm644 "$DIR/blocker.png" /usr/share/icons/hicolor/256x256/apps/blocker.png

DATA_DIR="/var/lib/blockerd"
mkdir -p "$DATA_DIR" && chmod 755 "$DATA_DIR"
if [ ! -f "$DATA_DIR/config.json" ]; then
  cat >"$DATA_DIR/config.json" <<'CFG'
{
  "mode": "standalone",
  "dns": "127.0.0.1:5300",
  "http": "127.0.0.1:8553",
  "data": "/var/lib/blockerd",
  "upstream": ["1.1.1.1:53", "9.9.9.9:53"],
  "sysdns": true,
  "pf": true,
  "pf-port": 5300,
  "retain-days": 30,
  "list-refresh": "24h",
  "category-catalog-url": "",
  "advertise": false,
  "enroll": "auto"
}
CFG
fi
chmod 600 "$DATA_DIR/config.json"
systemctl daemon-reload
systemctl enable --now blockerd.service
echo "Blocker installed and started! Launch 'Blocker' from your app menu or run: blocker-client"
EOF
chmod +x "$TAR_STAGE/install.sh"

tar -C "$REPO_ROOT/build.noindex/linux-tar" -czf "$REPO_ROOT/BlockerInstaller-linux-${ARCH}.tar.gz" "blocker-${VERSION}-linux-${ARCH}"

echo
echo "Success! Created Linux installers:"
echo "  - $REPO_ROOT/BlockerInstaller-linux-${ARCH}.deb"
echo "  - $REPO_ROOT/BlockerInstaller-linux-${ARCH}.rpm"
echo "  - $REPO_ROOT/BlockerInstaller-linux-${ARCH}.tar.gz"
