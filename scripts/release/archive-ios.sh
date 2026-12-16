#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

MODE="archive"
EXPORT_OPTIONS=""
VERSION_OVERRIDE=""
BUILD_OVERRIDE=""

while [ $# -gt 0 ]; do
  case "$1" in
    --export)
      MODE="export"
      shift
      ;;
    --upload)
      MODE="upload"
      shift
      ;;
    --export-options)
      EXPORT_OPTIONS="${2:-}"
      shift 2
      ;;
    --version)
      VERSION_OVERRIDE="${2:-}"
      shift 2
      ;;
    --build)
      BUILD_OVERRIDE="${2:-}"
      shift 2
      ;;
    -h|--help)
      cat <<'EOF'
Usage: scripts/release/archive-ios.sh [--export | --upload] [--version <1.0.0>] [--build <1>] [--export-options <ExportOptions.plist>]

Creates a signed Release .xcarchive for Pebble Remote Desktop (iOS/iPadOS) and optionally exports an IPA or uploads directly to TestFlight / App Store Connect.

Environment variables:
  PEBBLE_DEVELOPMENT_TEAM   Apple Team ID (default: 9SK9K2BH23)
  PEBBLE_IOS_BUNDLE_ID      iOS Bundle ID (default: com.jarvislu.pebble-remote-desktop)
  APPLE_ASC_KEY_ID          App Store Connect API Key ID (optional; required for headless CI / Cloud Managed Distribution)
  APPLE_ASC_ISSUER_ID       App Store Connect API Issuer ID (required when APPLE_ASC_KEY_ID is set)
  APPLE_ASC_KEY_PATH        Path to AuthKey_<ID>.p8 (auto-detected under ~/.private_keys or ~/.appstoreconnect/private_keys if omitted)
EOF
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

TEAM_ID="${PEBBLE_DEVELOPMENT_TEAM:-9SK9K2BH23}"
BUNDLE_ID="${PEBBLE_IOS_BUNDLE_ID:-com.jarvislu.pebble-remote-desktop}"
PROJ="$ROOT/apps/apple/PebbleRemoteDesktop.xcodeproj"
SCHEME="PebbleRemoteDesktop-iOS"

# Auto-detect local AuthKey_<KEY_ID>.p8 if KEY_ID is given without KEY_PATH
if [ -n "${APPLE_ASC_KEY_ID:-}" ] && [ -z "${APPLE_ASC_KEY_PATH:-}" ]; then
  for candidate in \
    "$HOME/.private_keys/AuthKey_${APPLE_ASC_KEY_ID}.p8" \
    "$HOME/.appstoreconnect/private_keys/AuthKey_${APPLE_ASC_KEY_ID}.p8"; do
    if [ -f "$candidate" ]; then
      APPLE_ASC_KEY_PATH="$candidate"
      break
    fi
  done
fi

AUTH_ARGS=(-allowProvisioningUpdates)
if [ -n "${APPLE_ASC_KEY_PATH:-}" ] || [ -n "${APPLE_ASC_KEY_ID:-}" ] || [ -n "${APPLE_ASC_ISSUER_ID:-}" ]; then
  if [ -z "${APPLE_ASC_KEY_PATH:-}" ] || [ -z "${APPLE_ASC_KEY_ID:-}" ] || [ -z "${APPLE_ASC_ISSUER_ID:-}" ]; then
    echo "ERROR: APPLE_ASC_KEY_PATH, APPLE_ASC_KEY_ID, and APPLE_ASC_ISSUER_ID must all be set together" >&2
    exit 1
  fi
  if [ ! -f "$APPLE_ASC_KEY_PATH" ]; then
    echo "ERROR: App Store Connect API key not found at $APPLE_ASC_KEY_PATH" >&2
    exit 1
  fi
  AUTH_ARGS+=(
    -authenticationKeyPath "$APPLE_ASC_KEY_PATH"
    -authenticationKeyID "$APPLE_ASC_KEY_ID"
    -authenticationKeyIssuerID "$APPLE_ASC_ISSUER_ID"
  )
fi

VERSION_ARGS=()
if [ -n "$VERSION_OVERRIDE" ]; then
  VERSION_ARGS+=(MARKETING_VERSION="$VERSION_OVERRIDE")
fi
if [ -n "$BUILD_OVERRIDE" ]; then
  VERSION_ARGS+=(CURRENT_PROJECT_VERSION="$BUILD_OVERRIDE")
fi

DISPLAY_VERSION="${VERSION_OVERRIDE:-$(awk -F= '/MARKETING_VERSION/{gsub(/[ ;]/,"",$2); print $2; exit}' "$PROJ/project.pbxproj")}"
DISPLAY_BUILD="${BUILD_OVERRIDE:-$(awk -F= '/CURRENT_PROJECT_VERSION/{gsub(/[ ;]/,"",$2); print $2; exit}' "$PROJ/project.pbxproj")}"

OUT_DIR="$ROOT/dist/release"
ARCHIVE_PATH="$OUT_DIR/PebbleRemoteDesktop-iOS-${DISPLAY_VERSION}-b${DISPLAY_BUILD}.xcarchive"
EXPORT_DIR="$OUT_DIR/PebbleRemoteDesktop-iOS-${DISPLAY_VERSION}-b${DISPLAY_BUILD}-export"
mkdir -p "$OUT_DIR"

rm -rf "$ARCHIVE_PATH"
echo "Archiving $SCHEME ($BUNDLE_ID v${DISPLAY_VERSION} build ${DISPLAY_BUILD}, team ${TEAM_ID})..."
xcodebuild archive \
  -project "$PROJ" \
  -scheme "$SCHEME" \
  -configuration Release \
  -destination 'generic/platform=iOS' \
  -archivePath "$ARCHIVE_PATH" \
  ${AUTH_ARGS[@]+"${AUTH_ARGS[@]}"} \
  DEVELOPMENT_TEAM="$TEAM_ID" \
  PRODUCT_BUNDLE_IDENTIFIER="$BUNDLE_ID" \
  ${VERSION_ARGS[@]+"${VERSION_ARGS[@]}"}

APP_INFO="$ARCHIVE_PATH/Products/Applications/PebbleRemoteDesktop.app/Info.plist"
if [ -f "$APP_INFO" ]; then
  echo "Archive verified:"
  echo "  Path:      $ARCHIVE_PATH"
  echo "  Bundle ID: $(plutil -extract CFBundleIdentifier raw "$APP_INFO")"
  echo "  Version:   $(plutil -extract CFBundleShortVersionString raw "$APP_INFO") ($(plutil -extract CFBundleVersion raw "$APP_INFO"))"
  echo "  NonExempt: $(plutil -extract ITSAppUsesNonExemptEncryption raw "$APP_INFO" 2>/dev/null || echo 'missing')"
fi

if [ "$MODE" = "archive" ]; then
  echo "Open $ARCHIVE_PATH in Xcode Organizer to distribute, or re-run with --upload and ASC credentials."
  exit 0
fi

TMP_DIR=""
cleanup() {
  if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}
trap cleanup EXIT

if [ -z "$EXPORT_OPTIONS" ]; then
  TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/pebble-rd-ios-export.XXXXXX")"
  chmod 700 "$TMP_DIR"
  TMP_PLIST="$TMP_DIR/ExportOptions.plist"
  DEST_VAL="export"
  if [ "$MODE" = "upload" ]; then
    DEST_VAL="upload"
  fi
  cat > "$TMP_PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>method</key>
  <string>app-store-connect</string>
  <key>destination</key>
  <string>${DEST_VAL}</string>
  <key>signingStyle</key>
  <string>automatic</string>
  <key>teamID</key>
  <string>${TEAM_ID}</string>
</dict>
</plist>
EOF
  EXPORT_OPTIONS="$TMP_PLIST"
fi

rm -rf "$EXPORT_DIR"
xcodebuild -exportArchive \
  -archivePath "$ARCHIVE_PATH" \
  -exportPath "$EXPORT_DIR" \
  -exportOptionsPlist "$EXPORT_OPTIONS" \
  ${AUTH_ARGS[@]+"${AUTH_ARGS[@]}"}

echo "Completed iOS $MODE in $EXPORT_DIR"
