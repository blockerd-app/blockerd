#!/usr/bin/env bash
set -euo pipefail

VERSION="${VERSION:-1.0.0}"
ARCH="${ARCH:-amd64}"
IMAGE="blocker-linux-pkg:${ARCH}"
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"

echo "=== Cross-packaging Blocker v${VERSION} for Linux (${ARCH}) via container ==="

# Build platform-independent web assets natively on the host first (fast & avoids
# overwriting macOS host node_modules with Linux binaries).
echo "[host] Building Web Console (web/dist)..."
(cd "$REPO_ROOT/web" && ([ -d node_modules ] || npm install) && npm run build)

echo "[host] Generating Wails v3 bindings & building desktop frontend..."
(
    cd "$REPO_ROOT/windows/app"
    if command -v wails3 >/dev/null 2>&1; then
        wails3 generate bindings -ts
    else
        go run github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0 generate bindings -ts
    fi
    (cd frontend && ([ -d node_modules ] || npm install) && npm run build)
)

if command -v container >/dev/null 2>&1; then
    echo "Using Apple container CLI..."
    container build --arch "$ARCH" -t "$IMAGE" -f "$REPO_ROOT/deploy/linux/Dockerfile.pkg" "$REPO_ROOT/deploy/linux"
    container run --rm --arch "$ARCH" \
        -e "VERSION=$VERSION" \
        -e "ARCH=$ARCH" \
        -e "SKIP_FRONTEND=1" \
        -e "BLOCKERD_LICENSE_SERVER=${BLOCKERD_LICENSE_SERVER:-}" \
        -e "BLOCKERD_LICENSE_PUBKEY=${BLOCKERD_LICENSE_PUBKEY:-}" \
        -e "BLOCKERD_PURCHASE_URL=${BLOCKERD_PURCHASE_URL:-}" \
        -v "$REPO_ROOT:/src" \
        -w /src \
        "$IMAGE" \
        ./scripts/package-linux.sh
elif command -v docker >/dev/null 2>&1; then
    echo "Using Docker..."
    docker build --platform "linux/${ARCH}" -t "$IMAGE" -f "$REPO_ROOT/deploy/linux/Dockerfile.pkg" "$REPO_ROOT/deploy/linux"
    docker run --rm --platform "linux/${ARCH}" \
        -e "VERSION=$VERSION" \
        -e "ARCH=$ARCH" \
        -e "SKIP_FRONTEND=1" \
        -e "BLOCKERD_LICENSE_SERVER=${BLOCKERD_LICENSE_SERVER:-}" \
        -e "BLOCKERD_LICENSE_PUBKEY=${BLOCKERD_LICENSE_PUBKEY:-}" \
        -e "BLOCKERD_PURCHASE_URL=${BLOCKERD_PURCHASE_URL:-}" \
        -v "$REPO_ROOT:/src" \
        -w /src \
        "$IMAGE" \
        ./scripts/package-linux.sh
else
    echo "Error: neither Apple 'container' nor 'docker' is installed." >&2
    echo "Run 'make packagelinux' on a Linux host, or push a git tag (v*) to build via GitHub Actions." >&2
    exit 1
fi
