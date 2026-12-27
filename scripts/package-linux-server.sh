#!/usr/bin/env bash
set -euo pipefail

VERSION="${VERSION:-$(tr -d '[:space:]' < "$(dirname "$0")/../VERSION" 2>/dev/null || echo 1.0.0)}"
ARCHES="${ARCHES:-amd64 arm64}"
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT_DIR="${OUT_DIR:-$REPO_ROOT/build.noindex/linux-server}"
if [ -f "$REPO_ROOT/.env" ]; then
    while IFS='=' read -r k v; do
        [[ -z "$k" || "$k" == \#* ]] && continue
        k="$(echo "$k" | tr -d '[:space:]')"
        v="${v#\"}"; v="${v%\"}"; v="${v#\'}"; v="${v%\'}"
        if [ -z "${!k:-}" ]; then
            export "$k=$v"
        fi
    done < "$REPO_ROOT/.env"
fi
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

echo "=== Packaging BlockerD DNS Server v${VERSION} (${EDITION}) for Linux (${ARCHES}) ==="
if [ "$EDITION" = "pro" ]; then
    echo "  License config: server=${BLOCKERD_LICENSE_SERVER:-<none>} pubkey=$([ -n "${BLOCKERD_LICENSE_PUBKEY:-}" ] && echo set || echo '<none>')"
fi

# 1. Build embedded Web Console once (shared across all server arches)
echo "[1/3] Building embedded Web Console (web/dist)..."
(cd "$REPO_ROOT/web" && ([ -d node_modules ] || npm install) && npm run build)

run_nfpm() {
    if command -v nfpm >/dev/null 2>&1; then
        nfpm "$@"
    else
        go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.41.1 "$@"
    fi
}

mkdir -p "$OUT_DIR"

for ARCH in $ARCHES; do
    STAGE_DIR="$REPO_ROOT/build.noindex/linux-server-stage"
    rm -rf "$STAGE_DIR"
    mkdir -p "$STAGE_DIR"

    echo "[2/3] Cross-compiling blockerd (linux/${ARCH})..."
    LDFLAGS="-s -w -X github.com/blockerd-app/blockerd/internal/api.Version=${VERSION}"
    if [ "$EDITION" = "pro" ]; then
        [ -n "${BLOCKERD_LICENSE_PUBKEY:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=${BLOCKERD_LICENSE_PUBKEY}"
        [ -n "${BLOCKERD_LICENSE_SERVER:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=${BLOCKERD_LICENSE_SERVER}"
        [ -n "${BLOCKERD_PURCHASE_URL:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=${BLOCKERD_PURCHASE_URL}"
    fi
    (cd "$REPO_ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build ${GO_BUILD_TAGS[@]+"${GO_BUILD_TAGS[@]}"} -trimpath -ldflags "$LDFLAGS" -o "$STAGE_DIR/blockerd" ./cmd/blockerd)

    echo "[3/3] Packaging .deb, .rpm, and .tar.gz for linux/${ARCH}..."
    export VERSION ARCH
    (
        cd "$REPO_ROOT"
        run_nfpm package --config deploy/linux-server/nfpm.yaml --packager deb --target "$OUT_DIR/BlockerD-Server-linux-${ARCH}.deb"
        run_nfpm package --config deploy/linux-server/nfpm.yaml --packager rpm --target "$OUT_DIR/BlockerD-Server-linux-${ARCH}.rpm"
    )

    # Also produce a universal .tar.gz with an install.sh for any Linux distro
    TAR_ROOT="$REPO_ROOT/build.noindex/linux-server-tar/$ARCH"
    TAR_STAGE="$TAR_ROOT/blockerd-server-${VERSION}-linux-${ARCH}"
    rm -rf "$TAR_ROOT"
    mkdir -p "$TAR_STAGE"
    cp "$STAGE_DIR/blockerd" "$TAR_STAGE/"
    cp "$REPO_ROOT/deploy/linux-server/blockerd.service" "$TAR_STAGE/"
    cp "$REPO_ROOT/deploy/linux-server/99-blocker.conf" "$TAR_STAGE/"
    cp "$REPO_ROOT/deploy/linux-server/postinstall.sh" "$TAR_STAGE/setup.sh"
    cp "$REPO_ROOT/deploy/linux-server/preremove.sh" "$TAR_STAGE/uninstall.sh"
    cat >"$TAR_STAGE/install.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ "$(id -u)" -ne 0 ]; then exec sudo "$0" "$@"; fi
DIR="$(cd "$(dirname "$0")" && pwd)"
install -Dm755 "$DIR/blockerd" /usr/local/bin/blockerd
install -Dm644 "$DIR/blockerd.service" /etc/systemd/system/blockerd.service
install -Dm644 "$DIR/99-blocker.conf" /etc/sysctl.d/99-blocker.conf
sh "$DIR/setup.sh"
EOF
    chmod +x "$TAR_STAGE/install.sh" "$TAR_STAGE/setup.sh" "$TAR_STAGE/uninstall.sh"
    tar -C "$TAR_ROOT" -czf "$OUT_DIR/BlockerD-Server-linux-${ARCH}.tar.gz" "blockerd-server-${VERSION}-linux-${ARCH}"
done

echo
echo "Success! Created Linux Server packages in $OUT_DIR:"
ls -lh "$OUT_DIR"/BlockerD-Server-linux-*
