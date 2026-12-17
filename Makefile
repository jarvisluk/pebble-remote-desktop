APP_NAME := PebbleRemoteDesktop
BIN_NAME := pebble-remote-desktop
WAILS_BIN := pebble-remote-desktop-wails
BUNDLE_ID := com.jarvislu.pebble-remote-desktop
VERSION ?= $(shell sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' version.json 2>/dev/null | head -n 1)
ifeq ($(strip $(VERSION)),)
VERSION := 0.1.0
endif
DIST_DIR := dist
APP_BUNDLE := $(DIST_DIR)/$(APP_NAME).app
APP_CONFIG ?= Release
CODESIGN_IDENTITY ?=
APPLE_PROJ := apps/apple/PebbleRemoteDesktop.xcodeproj
IOS_SCHEME := PebbleRemoteDesktop-iOS
MACOS_SCHEME := PebbleRemoteDesktop-macOS
IOS_DERIVED := $(DIST_DIR)/ios-derived
MACOS_DERIVED := $(DIST_DIR)/macos-derived
IOS_DEVICE ?=
GO_LDFLAGS ?= -s -w -X main.version=$(VERSION)
AUTO_RELEASE_THRESHOLD ?= 30

.PHONY: build web test-web desktop-wails windows-gui verify-wails app macos-native vet test check-arch check-i18n check-web check-native check-icons check-web-layout check-ui worktree-bootstrap clean ios-install ios-archive ios-export ios-testflight android-apk version version-check version-sync version-plan bump release-prepare release-desktop release-android release-ios release-ios-ipa release-checksums

build:
	@mkdir -p $(DIST_DIR)
	go build -trimpath -ldflags "$(GO_LDFLAGS)" -o $(DIST_DIR)/$(BIN_NAME) ./cmd/pebble-remote-desktop

web:
	@set -euo pipefail; \
	if [ ! -f web/package.json ]; then \
		echo "Error: web/package.json not found. Route B web app is required for 'make web'." >&2; \
		exit 1; \
	fi; \
	if [ ! -d web/node_modules ]; then \
		(cd web && npm ci); \
	fi; \
	(cd web && npm run build)

test-web:
	@set -euo pipefail; \
	if [ ! -d web/node_modules ]; then \
		(cd web && npm ci); \
	fi; \
	(cd web && npx tsc --noEmit && npm run build)

desktop-wails:
	@mkdir -p $(DIST_DIR)
	go build -trimpath -tags wails -ldflags "$(GO_LDFLAGS)" -o $(DIST_DIR)/$(WAILS_BIN) ./cmd/pebble-remote-desktop-wails

windows-gui: web
	@mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=$(or $(GOARCH),amd64) \
		go build -trimpath -tags wails -ldflags "$(GO_LDFLAGS) -H=windowsgui" \
		-o $(DIST_DIR)/$(APP_NAME).exe ./cmd/pebble-remote-desktop-wails

verify-wails: web
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet -tags wails ./cmd/pebble-remote-desktop-wails
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags wails -o /dev/null ./cmd/pebble-remote-desktop-wails

app: build
	@set -euo pipefail; \
	echo "Building native macOS $(APP_NAME).app ($(BUNDLE_ID), config=$(APP_CONFIG))..."; \
	xcodebuild -project "$(APPLE_PROJ)" -scheme "$(MACOS_SCHEME)" -configuration "$(APP_CONFIG)" -derivedDataPath "$(MACOS_DERIVED)" PRODUCT_BUNDLE_IDENTIFIER="$(BUNDLE_ID)" CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO CODE_SIGN_IDENTITY="" DEVELOPMENT_TEAM="" build; \
	BUILT_APP="$$(find "$(MACOS_DERIVED)/Build/Products/$(APP_CONFIG)" -maxdepth 1 -name '*.app' -print -quit)"; \
	if [ -z "$${BUILT_APP}" ] || [ ! -d "$${BUILT_APP}" ]; then \
		echo "Error: built macOS .app not found under $(MACOS_DERIVED)/Build/Products/$(APP_CONFIG)" >&2; \
		exit 1; \
	fi; \
	rm -rf "$(APP_BUNDLE)"; \
	mkdir -p "$(DIST_DIR)"; \
	cp -R "$${BUILT_APP}" "$(APP_BUNDLE)"; \
	SIDECAR_DIR="$(APP_BUNDLE)/Contents/Resources/bin"; \
	mkdir -p "$${SIDECAR_DIR}"; \
	cp "$(DIST_DIR)/$(BIN_NAME)" "$${SIDECAR_DIR}/$(BIN_NAME)"; \
	chmod +x "$${SIDECAR_DIR}/$(BIN_NAME)"; \
	IDENTITY="$(CODESIGN_IDENTITY)"; \
	if [ -z "$${IDENTITY}" ]; then \
		IDENTITY="$$(security find-identity -v -p codesigning 2>/dev/null | awk '/Developer ID Application:/ {print $$2; exit}')"; \
	fi; \
	if [ -z "$${IDENTITY}" ]; then \
		IDENTITY="$$(security find-identity -v -p codesigning 2>/dev/null | awk '/Apple Development:/ {print $$2; exit}')"; \
	fi; \
	if [ -z "$${IDENTITY}" ]; then \
		IDENTITY="-"; \
		echo "WARNING: No code signing identity found; falling back to ad-hoc signing (-)." >&2; \
	fi; \
	codesign --force --sign "$${IDENTITY}" "$${SIDECAR_DIR}/$(BIN_NAME)"; \
	codesign --force --deep --sign "$${IDENTITY}" "$(APP_BUNDLE)"; \
	codesign --verify --deep --strict "$(APP_BUNDLE)"; \
	echo "Built native macOS app with embedded sidecar: $(APP_BUNDLE)"

macos-native: app

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

check-arch:
	go test -v ./internal/archcheck

check-i18n:
	go test -v ./internal/i18ncheck

check-web:
	go test -v ./internal/webcheck

check-native:
	go test -v ./internal/nativecheck

check-icons:
	python3 scripts/sync_icons.py --check

check-web-layout:
	node scripts/web-layout-audit.mjs

check-ui: check-native check-web check-i18n check-icons

worktree-bootstrap:
	@set -euo pipefail; \
	if [ ! -d ../pebble-kit ]; then \
		echo "Warning: ../pebble-kit not found relative to worktree; ensure go.work or symlink points to pebble-kit." >&2; \
	fi; \
	if [ ! -d web/node_modules ] && [ -f web/package-lock.json ]; then \
		(cd web && npm ci); \
	fi; \
	python3 scripts/version.py check; \
	python3 scripts/sync_icons.py --check; \
	echo "Worktree bootstrap OK."

clean:
	rm -rf $(DIST_DIR)

ios-install:
	@set -euo pipefail; \
	DEVICE_ID="$(IOS_DEVICE)"; \
	if [ -z "$${DEVICE_ID}" ]; then \
		DEVICE_ID="$$(xcrun devicectl list devices 2>/dev/null | awk '/iPhone/ && /connected|available/ { for (i=1; i<=NF; i++) if ($$i ~ /^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$$/) { print $$i; exit } }')"; \
	fi; \
	if [ -z "$${DEVICE_ID}" ]; then \
		echo "Error: no connected iPhone found. Connect a device or pass IOS_DEVICE=<UDID>." >&2; \
		exit 1; \
	fi; \
	echo "Building $(IOS_SCHEME) for device $${DEVICE_ID}..."; \
	xcodebuild -project "$(APPLE_PROJ)" -scheme "$(IOS_SCHEME)" -configuration Debug -destination "generic/platform=iOS" -derivedDataPath "$(IOS_DERIVED)" -allowProvisioningUpdates build; \
	APP_PATH="$$(find "$(IOS_DERIVED)/Build/Products/Debug-iphoneos" -maxdepth 1 -name '*.app' -print -quit)"; \
	if [ -z "$${APP_PATH}" ]; then \
		echo "Error: built iOS .app not found under $(IOS_DERIVED)/Build/Products/Debug-iphoneos" >&2; \
		exit 1; \
	fi; \
	echo "Installing $${APP_PATH} onto $${DEVICE_ID}..."; \
	xcrun devicectl device install app --device "$${DEVICE_ID}" "$${APP_PATH}"

ios-archive:
	./scripts/release/archive-ios.sh

ios-export:
	./scripts/release/archive-ios.sh --export

ios-testflight:
	./scripts/release/archive-ios.sh --upload

android-apk:
	cd apps/android && ./gradlew assembleDebug

version:
	python3 scripts/version.py show

version-check:
	python3 scripts/version.py check

version-sync:
	python3 scripts/version.py sync

version-plan:
	python3 scripts/version.py plan --auto-release-threshold "$(AUTO_RELEASE_THRESHOLD)"

bump:
	python3 scripts/version.py bump "$(or $(BUMP),patch)" $(BUMP_ARGS)

release-prepare:
	@if [ -z "$(BUMP)" ]; then \
		echo "Usage: make release-prepare BUMP=<patch|minor|major|alpha|beta|rc|build|current|X.Y.Z[-pre]>" >&2; \
		exit 1; \
	fi
	./scripts/release/prepare.sh "$(BUMP)" $(RELEASE_ARGS)

release-desktop:
	./scripts/release/build-desktop.sh

release-android:
	./scripts/release/package-android.sh

release-ios:
	./scripts/release/archive-ios.sh

release-ios-ipa:
	./scripts/release/package-ios.sh

release-checksums:
	./scripts/release/checksums.sh
