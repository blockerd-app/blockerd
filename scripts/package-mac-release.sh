#!/usr/bin/env bash
# Builds a universal (arm64 + x86_64) macOS BlockerD.app + DMG + SHA256SUMS.txt
# and generates a ready-to-publish Homebrew Cask formula (Casks/blockerd.rb).
#
# Signing modes:
#   - Production (Apple $99 Developer ID): set DIST_SIGN_ID and NOTARY_PROFILE
#   - Beta / Free (no $99 cert): leave DIST_SIGN_ID unset -> uses ad-hoc signing (-)
#
# Usage:
#   VERSION=1.0.0 make package-mac-release
#   BLOCKER_LICENSE_SERVER=https://license.blockerd.app BLOCKER_LICENSE_PUBKEY=<hex> VERSION=1.0.0 make package-mac-release
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

VERSION="${VERSION:-$(tr -d '[:space:]' < VERSION 2>/dev/null || echo 1.0.0)}"
DNS_PORT="${DNS_PORT:-5300}"
WEB_PORT="${WEB_PORT:-8553}"
DEPLOY_TARGET="${DEPLOY_TARGET:-14.0}"
DOWNLOAD_BASE_URL="${DOWNLOAD_BASE_URL:-https://downloads.blockerd.app}"
BUILD_DIR="${BUILD_DIR:-build.noindex}"
OUT_DIR="${OUT_DIR:-$BUILD_DIR/releases/v${VERSION}}"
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

APP="$BUILD_DIR/BlockerD.app"
DMG_NAME="BlockerD-macos-universal.dmg"
DMG="$OUT_DIR/$DMG_NAME"
ENTITLEMENTS="macos/Blocker.entitlements"

mkdir -p "$BUILD_DIR" "$OUT_DIR/Casks"

notarize() {
    local out
    out=$(xcrun notarytool submit "$1" --keychain-profile "$NOTARY_PROFILE" --wait 2>&1 | tee /dev/stderr)
    echo "$out" | grep -q "status: Accepted" || { echo "error: notarization of $1 failed" >&2; exit 1; }
}

echo "==> [1/6] Building embedded Web UI"
(cd web && ([ -d node_modules ] || npm ci) && npm run build)

echo "==> [2/6] Building universal blockerd (${EDITION}, darwin arm64 + amd64)"
LDFLAGS="-s -w -X github.com/blockerd-app/blockerd/internal/api.Version=${VERSION}"
if [ "$EDITION" = "pro" ]; then
    [ -n "${BLOCKER_LICENSE_PUBKEY:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=${BLOCKER_LICENSE_PUBKEY}"
    [ -n "${BLOCKER_LICENSE_SERVER:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=${BLOCKER_LICENSE_SERVER}"
    [ -n "${BLOCKER_PURCHASE_URL:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=${BLOCKER_PURCHASE_URL}"
fi

for arch in arm64 amd64; do
    GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 go build ${GO_BUILD_TAGS[@]+"${GO_BUILD_TAGS[@]}"} -trimpath -ldflags "$LDFLAGS" \
        -o "$BUILD_DIR/blockerd-$arch" ./cmd/blockerd
done
lipo -create -output "$BUILD_DIR/blockerd" "$BUILD_DIR/blockerd-arm64" "$BUILD_DIR/blockerd-amd64"

echo "==> [3/6] Building universal BlockerD.app (Xcode)"
rm -rf "$BUILD_DIR/dd/Build/Products/Release/Blocker.app" "$BUILD_DIR/dd/Build/Products/Release/BlockerD.app"
(cd macos && xcodegen generate)
xcodebuild -project macos/Blocker.xcodeproj -scheme Blocker -configuration Release \
    -derivedDataPath "$BUILD_DIR/dd" \
    ARCHS="arm64 x86_64" ONLY_ACTIVE_ARCH=NO \
    MACOSX_DEPLOYMENT_TARGET="$DEPLOY_TARGET" \
    CODE_SIGNING_ALLOWED=NO build

echo "==> [4/6] Assembling BlockerD.app bundle"
rm -rf "$APP"
cp -R "$BUILD_DIR/dd/Build/Products/Release/BlockerD.app" "$APP"
# Remove intermediate Xcode build product so LaunchServices never opens it instead of /Applications/BlockerD.app
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -u "$BUILD_DIR/dd/Build/Products/Release/BlockerD.app" 2>/dev/null || true
rm -rf "$BUILD_DIR/dd/Build/Products/Release/BlockerD.app"
BUNDLE_BUILD_VERSION="${VERSION%%-*}"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${VERSION}" "$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion ${BUNDLE_BUILD_VERSION}" "$APP/Contents/Info.plist"
# Build a complete multi-resolution AppIcon.icns (16..1024px) alongside Assets.car
# so Finder, Dock, and Spotlight always render the crisp icon on every macOS version.
if [ -d macos/Blocker/Assets.xcassets/AppIcon.appiconset ]; then
    ICONSET="$BUILD_DIR/AppIcon.iconset"
    rm -rf "$ICONSET"
    mkdir -p "$ICONSET"
    cp macos/Blocker/Assets.xcassets/AppIcon.appiconset/icon_*.png "$ICONSET/" 2>/dev/null || true
    iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"
    rm -rf "$ICONSET"
fi
mkdir -p "$APP/Contents/Library/LaunchDaemons"

cp "$BUILD_DIR/blockerd" "$APP/Contents/MacOS/blockerd-daemon"
chmod 755 "$APP/Contents/MacOS/blockerd-daemon"

sed -e "s/__DNS_PORT__/${DNS_PORT}/g" -e "s/__WEB_PORT__/${WEB_PORT}/g" \
    deploy/app.blockerd.service.plist.template \
    > "$APP/Contents/Library/LaunchDaemons/app.blockerd.service.plist"
sed -e "s/__DNS_PORT__/${DNS_PORT}/g" -e "s/__WEB_PORT__/${WEB_PORT}/g" \
    deploy/app.blockerd.pf.plist.template \
    > "$APP/Contents/Library/LaunchDaemons/app.blockerd.pf.plist"
chmod 644 "$APP/Contents/Library/LaunchDaemons/"*.plist
plutil -lint "$APP/Contents/Library/LaunchDaemons/"*.plist >/dev/null
find "$APP" -name '._*' -delete
xattr -cr "$APP"

echo "==> [5/6] Signing & creating DMG"
SIGN_ID="${DIST_SIGN_ID:--}"
case "$SIGN_ID" in
    "Developer ID Application:"*)
        echo "    Mode: Developer ID signing ($SIGN_ID)"
        SIGN_FLAGS=(--force --options runtime --timestamp)
        ;;
    "-")
        echo "    Mode: ad-hoc signing (free beta — set DIST_SIGN_ID='Developer ID Application: ...' & NOTARY_PROFILE for Apple notarization)"
        SIGN_FLAGS=(--force)
        ;;
    *)
        echo "    Note: ignoring non-distribution cert '$SIGN_ID' (Apple Development certs cannot be notarized or run on other Macs); using ad-hoc signing (-)"
        SIGN_ID="-"
        SIGN_FLAGS=(--force)
        ;;
esac

codesign "${SIGN_FLAGS[@]}" --identifier app.blockerd.daemon --sign "$SIGN_ID" "$APP/Contents/MacOS/blockerd-daemon"
APP_SIGN_ARGS=()
[ -f "$ENTITLEMENTS" ] && APP_SIGN_ARGS=(--entitlements "$ENTITLEMENTS")
codesign "${SIGN_FLAGS[@]}" ${APP_SIGN_ARGS[@]+"${APP_SIGN_ARGS[@]}"} --sign "$SIGN_ID" "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

if [ "$SIGN_ID" != "-" ] && [ -n "${NOTARY_PROFILE:-}" ]; then
    ditto -c -k --keepParent "$APP" "$BUILD_DIR/Blocker.zip"
    notarize "$BUILD_DIR/Blocker.zip"
    xcrun stapler staple "$APP"
    spctl -a -vv "$APP"
fi

STAGE="$BUILD_DIR/dmg-stage"
rm -rf "$STAGE" "$DMG"
mkdir -p "$STAGE"
cp -R "$APP" "$STAGE/"
ln -s /Applications "$STAGE/Applications"
hdiutil create -volname "BlockerD" -srcfolder "$STAGE" -ov -format UDZO "$DMG"
rm -rf "$STAGE"

if [ "$SIGN_ID" != "-" ]; then
    codesign --force --timestamp --sign "$SIGN_ID" "$DMG"
    if [ -n "${NOTARY_PROFILE:-}" ]; then
        notarize "$DMG"
        xcrun stapler staple "$DMG"
    fi
fi

echo "==> [6/6] Computing SHA-256 checksum & generating Homebrew Cask"
DMG_SHA256="$(shasum -a 256 "$DMG" | awk '{print $1}')"
(cd "$OUT_DIR" && shasum -a 256 "$DMG_NAME" > SHA256SUMS.txt)

if [ -n "${GPG_KEY_ID:-}" ] && command -v gpg >/dev/null 2>&1; then
    gpg --batch --yes --default-key "$GPG_KEY_ID" --armor --detach-sign "$OUT_DIR/SHA256SUMS.txt"
fi

cat >"$OUT_DIR/Casks/blockerd.rb" <<EOF
cask "blockerd" do
  version "${VERSION}"
  sha256 "${DMG_SHA256}"

  url "${DOWNLOAD_BASE_URL}/v#{version}/${DMG_NAME}"
  name "BlockerD"
  desc "High-performance DNS ad, tracker, and AI threat blocker"
  homepage "https://blockerd.app"

  depends_on macos: ">= :sonoma"

  app "BlockerD.app"

  postflight_steps do
    run "/usr/bin/xattr",
        args:         ["-dr", "com.apple.quarantine", "{{appdir}}/BlockerD.app"],
        must_succeed: false
  end

  uninstall quit:      ["app.blockerd", "com.local.dnsfilter"],
            launchctl: ["app.blockerd.service", "com.local.dnsfilter.service"],
            delete:    [
              "/Library/LaunchDaemons/app.blockerd.service.plist",
              "/Library/LaunchDaemons/com.local.dnsfilter.service.plist",
            ]

  zap trash: [
    "~/Library/Preferences/app.blockerd.*",
    "~/Library/Preferences/com.local.dnsfilter.*",
    "~/Library/Application Support/BlockerD",
    "~/Library/Application Support/Blocker",
  ]

  caveats <<~EOS
    BlockerD.app has been installed to /Applications.
    Open BlockerD from Applications or Spotlight to start DNS protection.
    If macOS shows a security prompt on first launch (pre-notarization beta),
    allow it under System Settings -> Privacy & Security -> Open Anyway.
  EOS
end
EOF

cat >"$OUT_DIR/latest.json" <<EOF
{
  "version": "${VERSION}",
  "base_url": "${DOWNLOAD_BASE_URL}/v${VERSION}",
  "files": {
    "macos_dmg": {
      "name": "${DMG_NAME}",
      "url": "${DOWNLOAD_BASE_URL}/v${VERSION}/${DMG_NAME}",
      "sha256": "${DMG_SHA256}"
    }
  }
}
EOF

echo
echo "=== Release artifacts ready in $OUT_DIR ==="
ls -lh "$OUT_DIR/$DMG_NAME" "$OUT_DIR/SHA256SUMS.txt" "$OUT_DIR/Casks/blockerd.rb"
echo "SHA-256: $DMG_SHA256"
