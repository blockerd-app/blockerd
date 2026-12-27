#!/usr/bin/env bash
# Builds a universal, signed, notarized Blocker.app + DMG.
# Needs: Go, Node, xcodegen, Xcode, a "Developer ID Application" cert,
# and a notarytool keychain profile (xcrun notarytool store-credentials).
set -euo pipefail
cd "$(dirname "$0")/.."

: "${DIST_SIGN_ID:?e.g. DIST_SIGN_ID='Developer ID Application: Your Name (TEAMID)'}"
SIGN_ID="$DIST_SIGN_ID"
: "${NOTARY_PROFILE:?name of your notarytool keychain profile}"

# Keep in sync with BUILD_DIR in the Makefile. The .noindex suffix stops Spotlight
# from listing every Blocker.app that gets built here.
BUILD_DIR="${BUILD_DIR:-build.noindex}"
DEPLOY_TARGET="${DEPLOY_TARGET:-14.0}"
APP="$BUILD_DIR/BlockerD.app"
DMG="$BUILD_DIR/Blocker.dmg"
SERVICE_PLIST="app.blockerd.service.plist"
PLIST_TEMPLATE="deploy/app.blockerd.service.plist.template"
ENTITLEMENTS="macos/Blocker.entitlements" # optional; used only if the file exists

die() {
    echo "error: $*" >&2
    exit 1
}

# Submit a file to Apple and fail unless it was accepted.
notarize() {
    local out
    out=$(xcrun notarytool submit "$1" --keychain-profile "$NOTARY_PROFILE" --wait 2>&1 | tee /dev/stderr)
    echo "$out" | grep -q "status: Accepted" || die "notarization of $1 was not accepted"
}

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

echo "==> Web UI (${EDITION})"
(cd web && npm ci && npm run build)

echo "==> Daemon (universal, ${EDITION})"
mkdir -p "$BUILD_DIR"
LDFLAGS="-s -w"
if [ "$EDITION" = "pro" ]; then
    [ -n "${BLOCKERD_LICENSE_PUBKEY:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=${BLOCKERD_LICENSE_PUBKEY}"
    [ -n "${BLOCKERD_LICENSE_SERVER:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=${BLOCKERD_LICENSE_SERVER}"
    [ -n "${BLOCKERD_PURCHASE_URL:-}" ] && LDFLAGS="$LDFLAGS -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=${BLOCKERD_PURCHASE_URL}"
fi
for arch in arm64 amd64; do
    GOOS=darwin GOARCH=$arch CGO_ENABLED=0 go build ${GO_BUILD_TAGS[@]+"${GO_BUILD_TAGS[@]}"} -trimpath -ldflags "$LDFLAGS" \
        -o "$BUILD_DIR/blockerd-$arch" ./cmd/blockerd
done
lipo -create -output "$BUILD_DIR/blockerd" "$BUILD_DIR/blockerd-arm64" "$BUILD_DIR/blockerd-amd64"

echo "==> App (Xcode)"
(cd macos && xcodegen generate)
xcodebuild -project macos/Blocker.xcodeproj -scheme Blocker -configuration Release \
    -derivedDataPath "$BUILD_DIR/dd" \
    ARCHS="arm64 x86_64" ONLY_ACTIVE_ARCH=NO \
    MACOSX_DEPLOYMENT_TARGET="$DEPLOY_TARGET" \
    CODE_SIGNING_ALLOWED=NO build

echo "==> Assemble bundle"
rm -rf "$APP"
cp -R "$BUILD_DIR/dd/Build/Products/Release/BlockerD.app" "$APP"
mkdir -p "$APP/Contents/Library/LaunchDaemons"

# The plist's BundleProgram is Contents/MacOS/blockerd-daemon (distinct from BlockerD on case-insensitive APFS).
cp "$BUILD_DIR/blockerd" "$APP/Contents/MacOS/blockerd-daemon"
chmod 755 "$APP/Contents/MacOS/blockerd-daemon"

# SMAppService looks up this exact file name; the template has no placeholders any more.
cp "$PLIST_TEMPLATE" "$APP/Contents/Library/LaunchDaemons/$SERVICE_PLIST"
chmod 644 "$APP/Contents/Library/LaunchDaemons/$SERVICE_PLIST"

# Sanity checks: catch the mistakes that made SMAppService report "not found"
plutil -lint "$APP/Contents/Library/LaunchDaemons/$SERVICE_PLIST" >/dev/null
bundle_program=$(/usr/libexec/PlistBuddy -c 'Print :BundleProgram' "$APP/Contents/Library/LaunchDaemons/$SERVICE_PLIST")
[ -x "$APP/$bundle_program" ] || die "BundleProgram '$bundle_program' is missing or not executable in the bundle"
find "$APP" -name '._*' -delete
xattr -cr "$APP"

echo "==> Sign (inside-out: daemon first, then the app)"
codesign --force --options runtime --timestamp --identifier app.blockerd.daemon \
    --sign "$SIGN_ID" "$APP/Contents/MacOS/blockerd-daemon"

# bash 3.2 (macOS default) fails on an empty array under `set -u`, hence this idiom
APP_SIGN_ARGS=()
[ -f "$ENTITLEMENTS" ] && APP_SIGN_ARGS=(--entitlements "$ENTITLEMENTS")
codesign --force --options runtime --timestamp ${APP_SIGN_ARGS[@]+"${APP_SIGN_ARGS[@]}"} \
    --sign "$SIGN_ID" "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

echo "==> Notarize app"
ditto -c -k --keepParent "$APP" "$BUILD_DIR/Blocker.zip"
notarize "$BUILD_DIR/Blocker.zip"
xcrun stapler staple "$APP"
spctl -a -vv "$APP"

echo "==> DMG (with an Applications shortcut for drag-install)"
STAGE="$BUILD_DIR/dmg"
rm -rf "$STAGE" "$DMG"
mkdir -p "$STAGE"
cp -R "$APP" "$STAGE/"
ln -s /Applications "$STAGE/Applications"
hdiutil create -volname Blocker -srcfolder "$STAGE" -ov -format UDZO "$DMG"
rm -rf "$STAGE"
codesign --force --timestamp --sign "$SIGN_ID" "$DMG"
notarize "$DMG"
xcrun stapler staple "$DMG"

echo "Done: $DMG"
