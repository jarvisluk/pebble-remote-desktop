APP_NAME := Pebble Remote Desktop
BIN_NAME := pebble-remote-desktop
VERSION ?= 0.1.0
DIST_DIR := dist
APP_BUNDLE := $(DIST_DIR)/$(APP_NAME).app
MACOS_DIR := $(APP_BUNDLE)/Contents/MacOS
RESOURCES_DIR := $(APP_BUNDLE)/Contents/Resources

.PHONY: build app test clean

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
