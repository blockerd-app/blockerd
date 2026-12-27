#!/usr/bin/env bash
# Local-only install: builds blockerd and runs it as a root LaunchDaemon.
# No Apple Developer account, signing or notarization needed.
set -euo pipefail
cd "$(dirname "$0")/.."
MODE="${1:-serve}"   # serve = run the server on this Mac | relay = use a Blocker server on the network
case "$MODE" in
  serve) ARGS="<string>-pf</string>" ;;
  relay) ARGS="<string>-relay</string>" ;;
  *) echo "usage: $0 [serve|relay]"; exit 1 ;;
esac
LABEL=app.blockerd.service
PLIST=/Library/LaunchDaemons/$LABEL.plist

if [ -z "${EDITION:-}" ]; then
  if [ -f "pro/plugin.go" ]; then EDITION=pro; else EDITION=community; fi
fi
GO_BUILD_TAGS=()
if [ "$EDITION" = "pro" ]; then
  GO_BUILD_TAGS=(-tags pro)
  export VITE_EDITION=pro
else
  export VITE_EDITION=community
fi

go mod tidy
(cd web && npm install && npm run build)
LDFLAGS=""
if [ "$EDITION" = "pro" ]; then
  [ -n "${BLOCKERD_LICENSE_PUBKEY:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=${BLOCKERD_LICENSE_PUBKEY}"
  [ -n "${BLOCKERD_LICENSE_SERVER:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=${BLOCKERD_LICENSE_SERVER}"
  [ -n "${BLOCKERD_PURCHASE_URL:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=${BLOCKERD_PURCHASE_URL}"
fi
mkdir -p build && go build ${GO_BUILD_TAGS[@]+"${GO_BUILD_TAGS[@]}"} -ldflags "$LDFLAGS" -o build/blockerd ./cmd/blockerd

sudo install -d /usr/local/libexec
sudo install -m 755 build/blockerd /usr/local/libexec/blockerd

sudo tee "$PLIST" >/dev/null <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>$LABEL</string>
  <key>ProgramArguments</key><array>
    <string>/usr/local/libexec/blockerd</string>$ARGS
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/var/log/blockerd.log</string>
  <key>StandardErrorPath</key><string>/var/log/blockerd.log</string>
</dict></plist>
PL
sudo chown root:wheel "$PLIST"; sudo chmod 644 "$PLIST"

sudo launchctl bootout system/$LABEL 2>/dev/null || true
sudo launchctl bootstrap system "$PLIST"
echo "Running. Dashboard: http://127.0.0.1:8553   Logs: tail -f /var/log/blockerd.log"
