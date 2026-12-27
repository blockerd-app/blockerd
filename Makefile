# Dev ports. 5353 is NOT usable on macOS (mDNSResponder owns it).
-include .env
HTTP_PORT ?= 8553
WEB_PORT  ?= $(HTTP_PORT)
DNS_PORT  ?= 5300
NAME      ?= dev-blocker

# Open-core edition selection:
# - Private monorepo (pro/plugin.go present): defaults to EDITION=pro
# - Public open-source repo (no pro/): automatically defaults to EDITION=community
# Override at any time: EDITION=community make build
HAS_PRO := $(wildcard pro/plugin.go)
EDITION ?= $(if $(HAS_PRO),pro,community)
ifeq ($(EDITION),pro)
GO_TAGS      := -tags pro
VITE_EDITION := pro
else
GO_TAGS      :=
VITE_EDITION := community
endif
export EDITION VITE_EDITION

# Optional build-time license locking for Pro builds (set in gitignored .env or pass on CLI):
#   BLOCKERD_LICENSE_SERVER=http://127.0.0.1:9090 BLOCKERD_LICENSE_PUBKEY=<64-hex> make allmac
BLOCKERD_LICENSE_SERVER ?=
BLOCKERD_LICENSE_PUBKEY ?=
BLOCKERD_PURCHASE_URL   ?=
export BLOCKERD_LICENSE_SERVER BLOCKERD_LICENSE_PUBKEY BLOCKERD_PURCHASE_URL

LICENSE_LDFLAGS :=
ifeq ($(EDITION),pro)
ifneq ($(strip $(BLOCKERD_LICENSE_PUBKEY)),)
LICENSE_LDFLAGS += -X github.com/blockerd-app/blockerd/pro/license.DefaultPublicKeyHex=$(strip $(BLOCKERD_LICENSE_PUBKEY))
endif
ifneq ($(strip $(BLOCKERD_LICENSE_SERVER)),)
LICENSE_LDFLAGS += -X github.com/blockerd-app/blockerd/pro/license.DefaultLicenseServerURL=$(strip $(BLOCKERD_LICENSE_SERVER))
endif
ifneq ($(strip $(BLOCKERD_PURCHASE_URL)),)
LICENSE_LDFLAGS += -X github.com/blockerd-app/blockerd/pro/license.DefaultPurchaseURL=$(strip $(BLOCKERD_PURCHASE_URL))
endif
endif
# Variables
BINARY_NAME=blocker
PKG_ID=app.blockerd.pkg
VERSION ?= $(strip $(shell cat VERSION 2>/dev/null || echo 1.0.0))
VERSION_LDFLAGS := -X github.com/blockerd-app/blockerd/internal/api.Version=$(VERSION)
BUILD_DIR=build.noindex
PAYLOAD_DIR=$(BUILD_DIR)/payload
SCRIPTS_DIR=scripts
CLIENT_DIR=windows/app

# Signing identity: exported SIGN_ID wins; otherwise use the first Apple Development
# certificate in the keychain. Nothing is hardcoded.
ifeq ($(origin SIGN_ID),undefined)
SIGN_ID := $(shell security find-identity -v -p codesigning | awk -F'"' '/Apple Development/ {print $$2; exit}')
endif

APP_DST  = $(PAYLOAD_DIR)/Applications/BlockerD.app

PRETTY  := $(shell command -v xcbeautify >/dev/null 2>&1 && echo xcbeautify || echo cat)

APP_DIR    = macos
APP_PROJ   = $(APP_DIR)/Blocker.xcodeproj
APP_SCHEME = Blocker
XCB        = xcodebuild -project $(APP_PROJ) -scheme $(APP_SCHEME)

.PHONY: run-local check-discovery docker-up docker-down \
	install-relay server-linux help tidy web build run \
	test bench bench-live dev-web install uninstall dev-app logs \
	dns-status app clean icons clean-icons \
	allmac cleanmac buildmac buildapp stagemac packagemac \
	packagewin packagelinux packagewin-cross packagelinux-cross packagelinux-server \
	package-mac-release package-release upload-r2 upload-downloads-page sync-lists-r2 update-embedded-list \
	export-oss sync-oss push-all test-community test-pro \
	client-run-mac client-run-windows client-run-linux


.PHONY: check-sign
check-sign:
	@test -n "$(SIGN_ID)" || { \
	  echo 'No signing identity found. Add to ~/.zshrc:  export SIGN_ID="Apple Development: Name (TEAMID)"'; \
	  exit 1; }
	@echo "Signing with: $(SIGN_ID)"


# Regenerate the Xcode project from project.yml
appgen:
	cd $(APP_DIR) && xcodegen generate

# Give sourcekit-lsp the real build settings (writes macos/buildServer.json)
applsp: appgen
	cd $(APP_DIR) && xcode-build-server config -project Blocker.xcodeproj -scheme $(APP_SCHEME)

# Debug build for development. Default DerivedData, so the LSP index store is found.
appdev: appgen
	@bash -o pipefail -c '$(XCB) -configuration Debug \
	  CODE_SIGNING_ALLOWED=YES CODE_SIGN_IDENTITY="$(SIGN_ID)" build | xcbeautify'

# Build and launch the Debug app
apprun: appdev
	@open "$$($(XCB) -configuration Debug -showBuildSettings 2>/dev/null | awk '/ BUILT_PRODUCTS_DIR =/{print $$3}')/BlockerD.app"

appclean:
	$(XCB) clean
	rm -rf ~/Library/Developer/Xcode/DerivedData/Blocker-* $(APP_DIR)/buildServer.json

allmac: cleanmac buildmac buildapp packagemac

cleanmac:
	@echo "Cleaning build directory..."
	@rm -rf $(BUILD_DIR)
	@rm -f BlockerInstaller.pkg BlockerDInstaller.pkg

# 2. Compile the Go binary for macOS
buildmac: tidy web
	@echo "Building Go binary..."
	@if [ -n "$(strip $(BLOCKERD_LICENSE_SERVER))$(strip $(BLOCKERD_LICENSE_PUBKEY))" ]; then \
		echo "  License config: server=$(or $(strip $(BLOCKERD_LICENSE_SERVER)),<none>) pubkey=$(if $(strip $(BLOCKERD_LICENSE_PUBKEY)),set,<none>)"; \
	fi
	@mkdir -p $(PAYLOAD_DIR)/usr/local/bin
	GOOS=darwin GOARCH=arm64 go build $(GO_TAGS) -trimpath -ldflags "-s -w $(VERSION_LDFLAGS) $(LICENSE_LDFLAGS)" -o $(PAYLOAD_DIR)/usr/local/bin/$(BINARY_NAME) ./cmd/blockerd

# 2b. Build the macOS native app
buildapp: check-sign
	@echo "Building macOS native app BlockerD.app..."
	cd macos && xcodegen generate
	@bash -o pipefail -c 'xcodebuild -project macos/Blocker.xcodeproj -scheme Blocker \
	    -configuration Release -derivedDataPath $(BUILD_DIR)/dd \
	    MACOSX_DEPLOYMENT_TARGET=14.0 \
	    CODE_SIGNING_ALLOWED=YES CODE_SIGN_IDENTITY="$(SIGN_ID)" build | $(PRETTY)'

stagemac: buildmac buildapp
	@echo "Staging BlockerD.app..."
	@mkdir -p $(PAYLOAD_DIR)/Applications
	@mkdir -p $(PAYLOAD_DIR)/usr/local/share/blockerd
	@mkdir -p $(PAYLOAD_DIR)/etc

	@rm -rf $(APP_DST)
	@if [ -d "$(BUILD_DIR)/dd/Build/Products/Release/BlockerD.app" ]; then \
		cp -R "$(BUILD_DIR)/dd/Build/Products/Release/BlockerD.app" $(PAYLOAD_DIR)/Applications/; \
		/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -u "$(BUILD_DIR)/dd/Build/Products/Release/BlockerD.app" 2>/dev/null || true; \
		rm -rf "$(BUILD_DIR)/dd/Build/Products/Release/BlockerD.app"; \
	elif [ -d "$(BUILD_DIR)/dd/Build/Products/Debug/BlockerD.app" ]; then \
		cp -R "$(BUILD_DIR)/dd/Build/Products/Debug/BlockerD.app" $(PAYLOAD_DIR)/Applications/; \
	else \
		echo "Error: BlockerD.app not found in expected build paths!" && exit 1; \
	fi

	# Daemon binary goes in Contents/MacOS/blockerd-daemon (distinct from BlockerD on case-insensitive APFS!)
	@cp $(PAYLOAD_DIR)/usr/local/bin/$(BINARY_NAME) $(APP_DST)/Contents/MacOS/blockerd-daemon
	@chmod 755 $(APP_DST)/Contents/MacOS/blockerd-daemon

	# Daemon plists go INSIDE the app bundle for SMAppService
	@mkdir -p $(APP_DST)/Contents/Library/LaunchDaemons
	sed -e "s/__DNS_PORT__/$(DNS_PORT)/g" -e "s/__WEB_PORT__/$(WEB_PORT)/g" \
		deploy/app.blockerd.service.plist.template > $(APP_DST)/Contents/Library/LaunchDaemons/app.blockerd.service.plist
	sed -e "s/__DNS_PORT__/$(DNS_PORT)/g" -e "s/__WEB_PORT__/$(WEB_PORT)/g" \
		deploy/app.blockerd.pf.plist.template > $(APP_DST)/Contents/Library/LaunchDaemons/app.blockerd.pf.plist

	@chmod 644 $(APP_DST)/Contents/Library/LaunchDaemons/*.plist
	@plutil -lint $(APP_DST)/Contents/Library/LaunchDaemons/*.plist
	@if grep -qE '__DNS_PORT__|__WEB_PORT__' $(APP_DST)/Contents/Library/LaunchDaemons/*.plist; then \
		echo "Error: unsubstituted port placeholders remain in LaunchDaemons plists!" >&2; exit 1; \
	fi

	# Other files (only templates used by scripts/postinstall)
	@rm -rf $(PAYLOAD_DIR)/usr/local/share/blockerd/*
	@cp deploy/config.json.template deploy/pf-blockerd-anchor.conf.template $(PAYLOAD_DIR)/usr/local/share/blockerd/
	sed "s/__DNS_PORT__/$(DNS_PORT)/g" deploy/pf-blockerd-anchor.conf.template > $(PAYLOAD_DIR)/etc/pf-blockerd-anchor.conf
	@chmod 644 $(PAYLOAD_DIR)/etc/pf-blockerd-anchor.conf

	# Stamp version (short version may include -beta.N; CFBundleVersion stays strictly numeric) and ensure full multi-resolution AppIcon.icns before signing
	/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $(VERSION)" $(APP_DST)/Contents/Info.plist
	/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $(firstword $(subst -, ,$(VERSION)))" $(APP_DST)/Contents/Info.plist
	@if [ -d macos/Blocker/Assets.xcassets/AppIcon.appiconset ]; then \
		rm -rf $(BUILD_DIR)/AppIcon.iconset && mkdir -p $(BUILD_DIR)/AppIcon.iconset; \
		cp macos/Blocker/Assets.xcassets/AppIcon.appiconset/icon_*.png $(BUILD_DIR)/AppIcon.iconset/ 2>/dev/null || true; \
		iconutil -c icns $(BUILD_DIR)/AppIcon.iconset -o $(APP_DST)/Contents/Resources/AppIcon.icns; \
		rm -rf $(BUILD_DIR)/AppIcon.iconset; \
	fi

	# Re-sign AFTER all bundle modifications: nested binary first, then the app
	codesign --force --options runtime --sign "$(SIGN_ID)" --timestamp=none $(APP_DST)/Contents/MacOS/blockerd-daemon
	codesign --force --options runtime --sign "$(SIGN_ID)" --timestamp=none --preserve-metadata=entitlements $(APP_DST)
	codesign --verify --deep --strict --verbose=2 $(APP_DST)
	@find $(PAYLOAD_DIR) -name "._*" -delete 2>/dev/null || true


# 4. Build the macOS installer package using pkgbuild and productbuild
packagemac: stagemac
	@echo "Creating macOS installer package..."
	@mkdir -p $(BUILD_DIR)/scripts
	@cp $(SCRIPTS_DIR)/postinstall $(BUILD_DIR)/scripts/postinstall
	@chmod 755 $(BUILD_DIR)/scripts/postinstall

	# Disable bundle relocation so installer always installs /Applications/BlockerD.app
	# instead of overwriting a legacy /Applications/Blocker.app with the same bundle ID.
	@pkgbuild --analyze --root $(PAYLOAD_DIR) $(BUILD_DIR)/components.plist >/dev/null
	@/usr/libexec/PlistBuddy -c "Set :0:BundleIsRelocatable false" $(BUILD_DIR)/components.plist 2>/dev/null || true

	# Build component package using staged scripts directory
	@pkgbuild --root $(PAYLOAD_DIR) \
	         --component-plist $(BUILD_DIR)/components.plist \
	         --scripts $(BUILD_DIR)/scripts \
	         --identifier $(PKG_ID) \
	         --version $(firstword $(subst -, ,$(VERSION))) \
	         --install-location / \
	         --ownership recommended \
	         $(BUILD_DIR)/BlockerComponent.pkg 2> $(BUILD_DIR)/pkgbuild.err || (cat $(BUILD_DIR)/pkgbuild.err >&2 && exit 1)
	@grep -v "write: Permission denied" $(BUILD_DIR)/pkgbuild.err >&2 || true
	@rm -f $(BUILD_DIR)/pkgbuild.err

	# Build final distribution package (stamp live VERSION into distribution.xml copy)
	@sed '/<pkg-ref/s/version="[^"]*"/version="$(firstword $(subst -, ,$(VERSION)))"/g' distribution.xml > $(BUILD_DIR)/distribution.xml
	productbuild --distribution $(BUILD_DIR)/distribution.xml \
	             --package-path $(BUILD_DIR) \
	             BlockerDInstaller.pkg
	@echo "Success! Package v$(VERSION) created at BlockerDInstaller.pkg"

packagewin: ## build Windows installer (.exe via Inno Setup + portable .zip; run on Windows)
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/package-windows.ps1 -Version $(VERSION)

packagewin-cross: ## cross-build Windows amd64 bundle (.zip + NSIS .exe if makensis installed) from macOS/Linux
	VERSION=$(VERSION) ARCH=amd64 ./scripts/package-windows-cross.sh

packagelinux: ## build Linux installers (.deb, .rpm, .tar.gz; run on Linux)
	VERSION=$(VERSION) ./scripts/package-linux.sh

packagelinux-cross: ## cross-build Linux amd64 installers (.deb, .rpm, .tar.gz) from macOS via container/docker
	VERSION=$(VERSION) ARCH=amd64 ./scripts/package-linux-cross.sh

packagelinux-server: ## cross-build headless Linux DNS Server packages (.deb, .rpm, .tar.gz for amd64 & arm64 — runs directly on macOS/Linux)
	VERSION=$(VERSION) ./scripts/package-linux-server.sh

package-mac-release: ## build universal macOS DMG + SHA256SUMS.txt + Homebrew Cask (ad-hoc free or Developer ID notarized)
	VERSION=$(VERSION) ./scripts/package-mac-release.sh

package-release: package-mac-release packagelinux-server ## build macOS universal DMG + Linux/Pi server packages + combined SHA256SUMS.txt
	@cp $(BUILD_DIR)/linux-server/BlockerD-Server-linux-* $(BUILD_DIR)/releases/v$(VERSION)/
	@(cd $(BUILD_DIR)/releases/v$(VERSION) && shasum -a 256 BlockerD-macos-universal.dmg BlockerD-Server-linux-* > SHA256SUMS.txt)
	@echo "All v$(VERSION) release artifacts ready in $(BUILD_DIR)/releases/v$(VERSION)/"

upload-r2: ## upload build.noindex/releases/v$(VERSION) to Cloudflare R2 (default bucket: blockerd-downloads)
	VERSION=$(VERSION) ./scripts/upload-r2.sh

upload-downloads-page: ## upload deploy/downloads-site/index.html to R2 bucket root
	./scripts/upload-r2.sh --index-only

sync-lists-r2: ## fetch, normalize, validate & upload all blocklists + catalog.json to Cloudflare R2
	./scripts/sync-lists-r2.sh

update-embedded-list: ## refresh embedded offline starter blocklist (internal/blocklist/default_hosts.txt.gz)
	UPLOADER=none ./scripts/sync-lists-r2.sh --update-embedded

help:           ## list targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/ -/'

go.sum: go.mod $(shell find cmd internal pro web -name '*.go' 2>/dev/null)
	go mod tidy

tidy: go.sum    ## fetch Go dependencies (miekg/dns, sqlite, pgx)

web/node_modules: web/package.json
	cd web && npm install
	@touch web/node_modules

web: web/node_modules  ## build React UI into web/dist (embedded by go:embed)
	cd web && VITE_EDITION=$(VITE_EDITION) npm run build

build: tidy web  ## build UI + Go binary -> $(BUILD_DIR)/blockerd (EDITION=$(EDITION))
	@mkdir -p $(BUILD_DIR)
	go build $(GO_TAGS) -trimpath -ldflags "$(VERSION_LDFLAGS) $(LICENSE_LDFLAGS)" -o $(BUILD_DIR)/blockerd ./cmd/blockerd

test: tidy      ## run Go tests (EDITION=$(EDITION))
	go test $(GO_TAGS) ./...

test-community: ## run pure open-source Community Go tests
	go test ./...

test-pro:       ## run full Pro Go tests (requires pro/)
	go test -tags pro ./...

OSS_DIR ?= ../blockerd

push-all:       ## commit (if needed) & push blockerd-pro, then sync, test & push public blockerd (MSG="...")
	./scripts/push-all.sh "$(MSG)"

sync-oss:       ## incrementally sync Community changes into $(OSS_DIR) (preserves git history; pass MSG="..." PUSH=1)
	./scripts/export-oss.sh "$(OSS_DIR)" "$(MSG)"

export-oss:     ## export fresh single-commit OSS snapshot to build.noindex/oss-export
	FRESH=1 ./scripts/export-oss.sh build.noindex/oss-export

bench:          ## run in-process DNS & Threat Intel Go benchmarks (QPS, latency, allocs)
	go test $(GO_TAGS) -run=^$$ -bench=. -benchmem -benchtime=2s ./internal/dns/... $(if $(filter pro,$(EDITION)),./pro/intel/...)

bench-live:     ## load-test a running blockerd DNS server (override TARGET=host:port MODE=mixed PROTO=udp)
	go run ./cmd/dnsbench -target $(or $(TARGET),127.0.0.1:$(DNS_PORT)) -proto $(or $(PROTO),udp) -mode $(or $(MODE),mixed) -ramp

run: tidy web   ## dev server visible on the LAN: DNS :$(DNS_PORT), portal :$(HTTP_PORT), Bonjour advert (token in ./.data/api-token)
	go run $(GO_TAGS) ./cmd/blockerd -dns :$(DNS_PORT) -http 0.0.0.0:$(HTTP_PORT) -advertise -name $(NAME) -data ./.data

run-local: tidy web  ## dev server on loopback only: not advertised, not reachable from other devices
	go run $(GO_TAGS) ./cmd/blockerd -debug -dns 127.0.0.1:$(DNS_PORT) -http 127.0.0.1:$(HTTP_PORT) -data ./.data -page-count-cap 100000

check-discovery:  ## what a client sees from this machine (also try: dns-sd -B _blocker._tcp local.)
	@curl -s http://127.0.0.1:$(HTTP_PORT)/api/discovery; echo

dev-web: web/node_modules  ## dev: Vite hot-reload UI proxying /api to the Go backend
	cd web && npm run dev

install: build  ## local Mac: install root LaunchDaemon (pf intercepts port 53, system DNS untouched)
	./scripts/dev-install.sh

install-relay: build  ## local Mac: install as CLIENT of a Blocker server (relay 127.0.0.1:53 -> server)
	./scripts/dev-install.sh relay

server-linux: tidy web  ## standalone server binaries for Linux (amd64 + arm64)
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build $(GO_TAGS) -trimpath -ldflags "-s -w $(VERSION_LDFLAGS) $(LICENSE_LDFLAGS)" -o $(BUILD_DIR)/blockerd-linux-amd64 ./cmd/blockerd
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build $(GO_TAGS) -trimpath -ldflags "-s -w $(VERSION_LDFLAGS) $(LICENSE_LDFLAGS)" -o $(BUILD_DIR)/blockerd-linux-arm64 ./cmd/blockerd

build-container: ## Build the container image locally
	container build -t blocker .
	@echo "stop the build engine..."
	container builder stop

run-container: build-container ## Build and run the native container service
	@# Stop and remove any existing container with the same name to avoid conflicts
	-container stop blocker
	-container rm blocker
	# Run the container in detached mode with port mappings
	container run -d --name blockerd -p 8553:8553  -p 5300:53/tcp -p 5300:53/udp -e BLOCKERD_PAGE_COUNT_CAP=100000 -v ./.data:/data blockerd

run-container-debug: build-container ## Build and run the native container service
	@# Stop and remove any existing container with the same name to avoid conflicts
	-container stop blocker
	-container rm blocker
	# Run the container in detached mode with port mappings
	container run -d --name blockerd -p 8553:8553  -p 5300:53/tcp -p 5300:53/udp -e BLOCKERD_DEBUG=true -e BLOCKERD_PAGE_COUNT_CAP=100000 -v ./.data:/data blockerd


stop-container: ## Stop the running container service
	container stop blocker

logs-container: ## Stream container logs
	container logs -f blocker

clean-container: ## Stop and remove the container
	-container stop blocker
	-container rm blocker

docker-up:      ## run the server as a container (see docker-compose.yml)
	docker compose up -d --build

docker-down:    ## stop the container (data volume is kept)
	docker compose down

uninstall:      ## local Mac: stop daemon, restore DNS, remove files
	./scripts/dev-uninstall.sh

dev-app:        ## local Mac: build + open ad-hoc-signed menu-bar app
	./scripts/dev-app.sh

client-run-mac:        ## cross-platform client (Wails v3): build + run on this Mac (must be run on macOS)
	cd $(CLIENT_DIR) && wails3 package && open bin/blocker-client.app

client-run-windows:    ## cross-platform client (Wails v3): build + run on this Windows machine (must be run on Windows; wails cannot cross-compile or launch a Windows build from another OS)
	cd $(CLIENT_DIR) && wails3 build && ./bin/blocker-client.exe

client-run-linux:      ## cross-platform client (Wails v3): build + run on this Linux machine (must be run on Linux; wails cannot cross-compile or launch a Linux build from another OS)
	cd $(CLIENT_DIR) && wails3 build && ./bin/blocker-client

logs:           ## tail daemon log
	tail -f /var/log/blockerd.log

dns-status:     ## show DNS servers per network service
	@networksetup -listallnetworkservices | tail -n +2 | grep -v '^\*' | while read -r s; do echo "$$s: $$(networksetup -getdnsservers "$$s" | tr '\n' ' ')"; done

app:            ## release: signed + notarized .app/.dmg (needs Developer ID + notary profile)
	./scripts/package.sh

clean:          ## remove build output and dev data
	rm -rf build .data web/dist/assets

icons: Blocker.icns ## Generate native macOS .icns app icon from icon.png

Blocker.icns: assets/icon.png
	@echo "Generating macOS app icon bundle..."
	@mkdir -p Blocker.iconset
	sips -z 16 16     assets/icon.png --out Blocker.iconset/icon_16x16.png
	sips -z 32 32     assets/icon.png --out Blocker.iconset/icon_16x16@2x.png
	sips -z 32 32     assets/icon.png --out Blocker.iconset/icon_32x32.png
	sips -z 64 64     assets/icon.png --out Blocker.iconset/icon_32x32@2x.png
	sips -z 128 128   assets/icon.png --out Blocker.iconset/icon_128x128.png
	sips -z 256 256   assets/icon.png --out Blocker.iconset/icon_128x128@2x.png
	sips -z 256 256   assets/icon.png --out Blocker.iconset/icon_256x256.png
	sips -z 512 512   assets/icon.png --out Blocker.iconset/icon_256x256@2x.png
	sips -z 512 512   assets/icon.png --out Blocker.iconset/icon_512x512.png
	sips -z 1024 1024 assets/icon.png --out Blocker.iconset/icon_512x512@2x.png
	@echo "Compiling into Blocker.icns..."
	iconutil -c icns Blocker.iconset
	@rm -rf Blocker.iconset
	@echo "Done! Blocker.icns created successfully."

clean-icons: ## Remove generated icon assets
	rm -f Blocker.icns
	rm -rf Blocker.iconset
