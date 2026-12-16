APP_NAME := Pebble Remote Desktop
BIN_NAME := pebble-remote-desktop
VERSION ?= 0.1.0
DIST_DIR := dist
APP_BUNDLE := $(DIST_DIR)/$(APP_NAME).app
MACOS_DIR := $(APP_BUNDLE)/Contents/MacOS
RESOURCES_DIR := $(APP_BUNDLE)/Contents/Resources
APPLE_PROJ := apps/apple/PebbleRemoteDesktop.xcodeproj
IOS_SCHEME := PebbleRemoteDesktop-iOS
MACOS_SCHEME := PebbleRemoteDesktop-macOS
IOS_DERIVED := $(DIST_DIR)/ios-derived
MACOS_DERIVED := $(DIST_DIR)/macos-derived
IOS_DEVICE ?=

.PHONY: build app test clean ios-install ios-archive ios-export ios-testflight macos-native android-apk

build:
	@mkdir -p $(DIST_DIR)
	go build -ldflags "-s -w -X main.version=$(VERSION)" -o $(DIST_DIR)/$(BIN_NAME) ./cmd/pebble-remote-desktop

app: build
	@rm -rf "$(APP_BUNDLE)"
	@mkdir -p "$(MACOS_DIR)" "$(RESOURCES_DIR)"
	@cp "$(DIST_DIR)/$(BIN_NAME)" "$(MACOS_DIR)/$(BIN_NAME)"
	@chmod +x "$(MACOS_DIR)/$(BIN_NAME)"
	@printf '%s\n' \
		'#!/usr/bin/env bash' \
		'set -euo pipefail' \
		'DIR="$$(cd "$$(dirname "$$0")" && pwd)"' \
		'ADDR="0.0.0.0:7890"' \
		'URL="http://127.0.0.1:7890"' \
		'DATA_DIR="$${HOME}/.pebble-remote-desktop"' \
		'mkdir -p "$${DATA_DIR}"' \
		'if ! curl -sf "$${URL}/api/health" >/dev/null 2>&1; then' \
		'  nohup "$${DIR}/pebble-remote-desktop" --addr "$${ADDR}" --data-dir "$${DATA_DIR}" >>"$${DATA_DIR}/daemon.log" 2>&1 &' \
		'  for _ in $$(seq 1 30); do' \
		'    if curl -sf "$${URL}/api/health" >/dev/null 2>&1; then break; fi' \
		'    sleep 0.1' \
		'  done' \
		'fi' \
		'open "$${URL}"' \
		> "$(MACOS_DIR)/pebble-remote-desktop-launcher"
	@chmod +x "$(MACOS_DIR)/pebble-remote-desktop-launcher"
	@printf '%s\n' \
		'<?xml version="1.0" encoding="UTF-8"?>' \
		'<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
		'<plist version="1.0">' \
		'<dict>' \
		'  <key>CFBundleDevelopmentRegion</key>' \
		'  <string>en</string>' \
		'  <key>CFBundleDisplayName</key>' \
		'  <string>Pebble Remote Desktop</string>' \
		'  <key>CFBundleExecutable</key>' \
		'  <string>pebble-remote-desktop-launcher</string>' \
		'  <key>CFBundleIdentifier</key>' \
		'  <string>com.jarvisluk.pebble-remote-desktop</string>' \
		'  <key>CFBundleInfoDictionaryVersion</key>' \
		'  <string>6.0</string>' \
		'  <key>CFBundleName</key>' \
		'  <string>Pebble Remote Desktop</string>' \
		'  <key>CFBundlePackageType</key>' \
		'  <string>APPL</string>' \
		'  <key>CFBundleShortVersionString</key>' \
		'  <string>$(VERSION)</string>' \
		'  <key>CFBundleVersion</key>' \
		'  <string>$(VERSION)</string>' \
		'  <key>LSMinimumSystemVersion</key>' \
		'  <string>13.0</string>' \
		'  <key>LSUIElement</key>' \
		'  <true/>' \
		'  <key>NSHighResolutionCapable</key>' \
		'  <true/>' \
		'</dict>' \
		'</plist>' \
		> "$(APP_BUNDLE)/Contents/Info.plist"
	@echo "Built $(APP_BUNDLE)"

test:
	go test -race -count=1 ./...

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

macos-native:
	xcodebuild -project "$(APPLE_PROJ)" -scheme "$(MACOS_SCHEME)" -configuration Release -derivedDataPath "$(MACOS_DERIVED)" build

android-apk:
	cd apps/android && ./gradlew assembleDebug
