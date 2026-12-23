#!/usr/bin/env bash
# Builds the Swift menu-bar app ad-hoc signed (runs on this Mac only) and opens it.
# The app just shows the dashboard; the daemon comes from dev-install.sh.
set -euo pipefail
cd "$(dirname "$0")/.."
(cd macos && xcodegen generate)
xcodebuild -project macos/Blocker.xcodeproj -scheme Blocker -configuration Debug \
  -derivedDataPath build/dd CODE_SIGN_IDENTITY="-" build
open build/dd/Build/Products/Debug/BlockerD.app
