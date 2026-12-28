APP_NAME := PebbleRemoteDesktop
BIN_NAME := pebble-remote-desktop
WAILS_BIN := pebble-remote-desktop-wails
BUNDLE_ID := com.jarvislu.pebble-remote-desktop
VERSION ?= $(shell sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' version.json 2>/dev/null | head -n 1)
ifeq ($(strip $(VERSION)),)
VERSION := 0.1.0
endif
DIST_DIR := dist
STAMP_DIR := $(DIST_DIR)/.stamps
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
FORCE_REBUILD ?= 0
PEBBLE_GO_JOBS ?=
GO_JOBS_FLAG := $(if $(strip $(PEBBLE_GO_JOBS)),-p "$(PEBBLE_GO_JOBS)",)
PEBBLE_ABIS ?=
FAST_ABIS := $(or $(strip $(PEBBLE_ABIS)),arm64-v8a)
PEBBLE_KIT_EXTRA := $(if $(wildcard ../pebble-kit/go.mod),--extra-path ../pebble-kit,)

.PHONY: worktree-bootstrap ensure-web-deps build web test-web desktop-wails windows-gui verify-wails app app-fast app-ui macos-native vet test test-fast check-arch check-i18n check-web check-native check-icons check-web-layout check-ui clean ios-install ios-archive ios-export ios-testflight android-apk android-fast android-test version version-check version-sync version-plan bump release-prepare release-desktop release-android release-ios release-ios-ipa release-checksums

worktree-bootstrap:
	./scripts/worktree-bootstrap.sh $(BOOTSTRAP_ARGS)

ensure-web-deps:
	@set -euo pipefail; \
	if [ ! -f web/package.json ]; then \
		echo "Error: web/package.json not found. Route B web app is required for 'make web'." >&2; \
		exit 1; \
	fi; \
	lock_hash=""; \
	if [ -f web/package-lock.json ]; then \
		if command -v shasum >/dev/null 2>&1; then \
			lock_hash=$$(shasum -a 256 web/package-lock.json | awk '{print $$1}'); \
		elif command -v sha256sum >/dev/null 2>&1; then \
			lock_hash=$$(sha256sum web/package-lock.json | awk '{print $$1}'); \
		fi; \
	fi; \
	stamp="web/node_modules/.pebble-lock.sha256"; \
	need_install=0; \
	if [ ! -d web/node_modules ] || [ ! -f web/node_modules/.package-lock.json ]; then \
		need_install=1; \
	elif [ -n "$$lock_hash" ] && [ -f "$$stamp" ] && [ "$$(cat "$$stamp" 2>/dev/null)" != "$$lock_hash" ]; then \
		need_install=1; \
	elif [ ! -f "$$stamp" ] && [ -f web/package-lock.json ] && [ web/package-lock.json -nt web/node_modules/.package-lock.json ]; then \
		need_install=1; \
	fi; \
	if [ "$$need_install" = "1" ]; then \
		if [ ! -d web/node_modules ] && [ -x ./scripts/worktree-bootstrap.sh ]; then \
			./scripts/worktree-bootstrap.sh --web-only; \
		fi; \
		if [ ! -d web/node_modules ] || [ ! -f web/node_modules/.package-lock.json ] || \
		   { [ -n "$$lock_hash" ] && [ -f "$$stamp" ] && [ "$$(cat "$$stamp" 2>/dev/null)" != "$$lock_hash" ]; } || \
		   { [ ! -f "$$stamp" ] && [ -f web/package-lock.json ] && [ web/package-lock.json -nt web/node_modules/.package-lock.json ]; }; then \
			echo "web/node_modules missing or out of sync with web/package-lock.json; installing via 'cd web && npm ci'..." >&2; \
			(cd web && npm ci); \
		fi; \
	fi; \
	if [ -n "$$lock_hash" ] && [ -d web/node_modules ] && [ "$$(cat "$$stamp" 2>/dev/null)" != "$$lock_hash" ]; then \
		printf '%s\n' "$$lock_hash" > "$$stamp"; \
	fi

build:
	@set -euo pipefail; \
	stamp="$(STAMP_DIR)/go-desktop.stamp"; \
	key_file="$(STAMP_DIR)/go-desktop.key"; \
	if FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py fetch \
		--namespace go-desktop \
		--git-path cmd/pebble-remote-desktop --git-path internal --git-path ui/embed.go --git-path go.mod --git-path go.sum \
		--extra-path ui/dist $(PEBBLE_KIT_EXTRA) \
		--tool-env go --salt "ldflags=$(GO_LDFLAGS)" \
		--output "$(DIST_DIR)/$(BIN_NAME)" --stamp "$$stamp" --executable --key-out "$$key_file"; then \
		exit 0; \
	fi; \
	mkdir -p "$(DIST_DIR)"; \
	go build $(GO_JOBS_FLAG) -trimpath -ldflags "$(GO_LDFLAGS)" -o "$(DIST_DIR)/$(BIN_NAME)" ./cmd/pebble-remote-desktop; \
	FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py store \
		--namespace go-desktop --key-file "$$key_file" \
		--git-path cmd/pebble-remote-desktop --git-path internal --git-path ui/embed.go --git-path go.mod --git-path go.sum \
		--extra-path ui/dist $(PEBBLE_KIT_EXTRA) \
		--tool-env go --salt "ldflags=$(GO_LDFLAGS)" \
		--output "$(DIST_DIR)/$(BIN_NAME)" --stamp "$$stamp" --max-entries 8

web:
	@set -euo pipefail; \
	if [ ! -f web/package.json ]; then \
		echo "Error: web/package.json not found. Route B web app is required for 'make web'." >&2; \
		exit 1; \
	fi; \
	stamp="$(STAMP_DIR)/web-dist.stamp"; \
	key_file="$(STAMP_DIR)/web-dist.key"; \
	if FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py fetch \
		--namespace web-dist \
		--git-path web \
		--tool-env node \
		--output ui/dist --stamp "$$stamp" --sentinel index.html --key-out "$$key_file"; then \
		exit 0; \
	fi; \
	$(MAKE) ensure-web-deps; \
	(cd web && npm run build); \
	FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py store \
		--namespace web-dist --key-file "$$key_file" \
		--git-path web \
		--tool-env node \
		--output ui/dist --stamp "$$stamp" --sentinel index.html --max-entries 6

desktop-wails:
	@set -euo pipefail; \
	stamp="$(STAMP_DIR)/go-desktop-wails.stamp"; \
	key_file="$(STAMP_DIR)/go-desktop-wails.key"; \
	if FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py fetch \
		--namespace go-desktop-wails \
		--git-path cmd/pebble-remote-desktop-wails --git-path internal --git-path ui/embed.go --git-path go.mod --git-path go.sum \
		--extra-path ui/dist $(PEBBLE_KIT_EXTRA) \
		--tool-env go --salt "tags=wails" --salt "ldflags=$(GO_LDFLAGS)" \
		--output "$(DIST_DIR)/$(WAILS_BIN)" --stamp "$$stamp" --executable --key-out "$$key_file"; then \
		exit 0; \
	fi; \
	mkdir -p "$(DIST_DIR)"; \
	go build $(GO_JOBS_FLAG) -trimpath -tags wails -ldflags "$(GO_LDFLAGS)" -o "$(DIST_DIR)/$(WAILS_BIN)" ./cmd/pebble-remote-desktop-wails; \
	FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py store \
		--namespace go-desktop-wails --key-file "$$key_file" \
		--git-path cmd/pebble-remote-desktop-wails --git-path internal --git-path ui/embed.go --git-path go.mod --git-path go.sum \
		--extra-path ui/dist $(PEBBLE_KIT_EXTRA) \
		--tool-env go --salt "tags=wails" --salt "ldflags=$(GO_LDFLAGS)" \
		--output "$(DIST_DIR)/$(WAILS_BIN)" --stamp "$$stamp" --max-entries 8

windows-gui: web
	@set -euo pipefail; \
	win_arch="$(or $(GOARCH),amd64)"; \
	stamp="$(STAMP_DIR)/go-windows-gui-$${win_arch}.stamp"; \
	key_file="$(STAMP_DIR)/go-windows-gui-$${win_arch}.key"; \
	if CGO_ENABLED=0 GOOS=windows GOARCH="$$win_arch" FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py fetch \
		--namespace go-windows-gui \
		--git-path cmd/pebble-remote-desktop-wails --git-path internal --git-path ui/embed.go --git-path go.mod --git-path go.sum \
		--extra-path ui/dist $(PEBBLE_KIT_EXTRA) \
		--tool-env go --salt "tags=wails" --salt "ldflags=$(GO_LDFLAGS) -H=windowsgui" --salt "target=windows/$$win_arch" \
		--output "$(DIST_DIR)/$(APP_NAME).exe" --stamp "$$stamp" --key-out "$$key_file"; then \
		exit 0; \
	fi; \
	mkdir -p "$(DIST_DIR)"; \
	CGO_ENABLED=0 GOOS=windows GOARCH="$$win_arch" \
		go build $(GO_JOBS_FLAG) -trimpath -tags wails -ldflags "$(GO_LDFLAGS) -H=windowsgui" \
		-o "$(DIST_DIR)/$(APP_NAME).exe" ./cmd/pebble-remote-desktop-wails; \
	CGO_ENABLED=0 GOOS=windows GOARCH="$$win_arch" FORCE_REBUILD="$(FORCE_REBUILD)" python3 scripts/build-cache.py store \
		--namespace go-windows-gui --key-file "$$key_file" \
		--git-path cmd/pebble-remote-desktop-wails --git-path internal --git-path ui/embed.go --git-path go.mod --git-path go.sum \
		--extra-path ui/dist $(PEBBLE_KIT_EXTRA) \
		--tool-env go --salt "tags=wails" --salt "ldflags=$(GO_LDFLAGS) -H=windowsgui" --salt "target=windows/$$win_arch" \
		--output "$(DIST_DIR)/$(APP_NAME).exe" --stamp "$$stamp" --max-entries 6

test-web: ensure-web-deps
	(cd web && npx tsc --noEmit && npm run build)

verify-wails: web
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet -tags wails ./cmd/pebble-remote-desktop-wails
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build $(GO_JOBS_FLAG) -tags wails -o /dev/null ./cmd/pebble-remote-desktop-wails

app:
	@set -euo pipefail; \
	if [ -x ./scripts/build-macos-app.sh ]; then \
		APP_NAME="$(APP_NAME)" BIN_NAME="$(BIN_NAME)" BUNDLE_ID="$(BUNDLE_ID)" VERSION="$(VERSION)" \
			DIST_DIR="$(DIST_DIR)" APP_BUNDLE="$(APP_BUNDLE)" APP_CONFIG="$(APP_CONFIG)" \
			CODESIGN_IDENTITY="$(CODESIGN_IDENTITY)" APPLE_PROJ="$(APPLE_PROJ)" \
			MACOS_SCHEME="$(MACOS_SCHEME)" MACOS_DERIVED="$(MACOS_DERIVED)" \
			GO_LDFLAGS="$(GO_LDFLAGS)" FORCE_REBUILD="$(FORCE_REBUILD)" PEBBLE_GO_JOBS="$(PEBBLE_GO_JOBS)" \
			./scripts/build-macos-app.sh full; \
	else \
		$(MAKE) build; \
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
		echo "Built native macOS app with embedded sidecar: $(APP_BUNDLE)"; \
	fi

app-fast:
	$(MAKE) app APP_CONFIG=Debug

app-ui:
	@set -euo pipefail; \
	if [ -x ./scripts/build-macos-app.sh ]; then \
		APP_NAME="$(APP_NAME)" BIN_NAME="$(BIN_NAME)" BUNDLE_ID="$(BUNDLE_ID)" VERSION="$(VERSION)" \
			DIST_DIR="$(DIST_DIR)" APP_BUNDLE="$(APP_BUNDLE)" APP_CONFIG=Debug \
			CODESIGN_IDENTITY="$(CODESIGN_IDENTITY)" APPLE_PROJ="$(APPLE_PROJ)" \
			MACOS_SCHEME="$(MACOS_SCHEME)" MACOS_DERIVED="$(MACOS_DERIVED)" \
			GO_LDFLAGS="$(GO_LDFLAGS)" FORCE_REBUILD="$(FORCE_REBUILD)" PEBBLE_GO_JOBS="$(PEBBLE_GO_JOBS)" \
			./scripts/build-macos-app.sh ui; \
	else \
		$(MAKE) app APP_CONFIG=Debug; \
	fi

macos-native: app

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

test-fast:
	go test $(GO_JOBS_FLAG) ./...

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

check-ui:
	@set -eu; \
	go test $(GO_JOBS_FLAG) ./internal/nativecheck ./internal/webcheck ./internal/i18ncheck & \
	P_GO=$$!; \
	python3 scripts/sync_icons.py --check & \
	P_ICONS=$$!; \
	wait $$P_GO && wait $$P_ICONS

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
	@set -euo pipefail; \
	if [ -x ./scripts/build-android-apk.sh ]; then \
		PEBBLE_ABIS="$(PEBBLE_ABIS)" FORCE_REBUILD="$(FORCE_REBUILD)" ./scripts/build-android-apk.sh; \
	else \
		./scripts/android-gradle.sh assembleDebug; \
	fi

android-fast:
	@set -euo pipefail; \
	if [ -x ./scripts/build-android-apk.sh ]; then \
		PEBBLE_ABIS="$(FAST_ABIS)" FORCE_REBUILD="$(FORCE_REBUILD)" ./scripts/build-android-apk.sh fast; \
	else \
		./scripts/android-gradle.sh assembleDebug; \
	fi

android-test:
	./scripts/android-gradle.sh :app:testDebugUnitTest $(ANDROID_GRADLE_ARGS)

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
