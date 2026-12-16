#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

VERSION=""
OUT_DIR=""

while [ $# -gt 0 ]; do
  case "$1" in
    --version)
      VERSION="${2:-}"
      shift 2
      ;;
    --out-dir)
      OUT_DIR="${2:-}"
      shift 2
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

if [ -z "$VERSION" ]; then
  VERSION="$(python3 scripts/version.py show --field version)"
fi
if [ -z "$OUT_DIR" ]; then
  OUT_DIR="$ROOT/dist/release/$VERSION"
fi
mkdir -p "$OUT_DIR"

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/pebble-rd-ios-ipa.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

ARCHIVE_PATH="$WORK_DIR/PebbleRemoteDesktop-iOS-${VERSION}.xcarchive"
STAGE_DIR="$WORK_DIR/stage"
IPA_PATH="$OUT_DIR/PebbleRemoteDesktop_${VERSION}_ios_unsigned.ipa"

xcodebuild archive \
  -project "$ROOT/apps/apple/PebbleRemoteDesktop.xcodeproj" \
  -scheme PebbleRemoteDesktop-iOS \
  -configuration Release \
  -destination 'generic/platform=iOS' \
  -archivePath "$ARCHIVE_PATH" \
  CODE_SIGNING_ALLOWED=NO \
  CODE_SIGNING_REQUIRED=NO \
  CODE_SIGN_IDENTITY="" \
  DEVELOPMENT_TEAM=""

APP_SRC="$ARCHIVE_PATH/Products/Applications/PebbleRemoteDesktop.app"
if [ ! -d "$APP_SRC" ]; then
  echo "ERROR: expected iOS app bundle not found at $APP_SRC" >&2
  exit 1
fi

mkdir -p "$STAGE_DIR/Payload"
cp -R "$APP_SRC" "$STAGE_DIR/Payload/PebbleRemoteDesktop.app"
find "$STAGE_DIR/Payload/PebbleRemoteDesktop.app" \( -name '_CodeSignature' -o -name 'embedded.mobileprovision' \) -exec rm -rf {} +

rm -f "$IPA_PATH"
(cd "$STAGE_DIR" && COPYFILE_DISABLE=1 zip -qry "$IPA_PATH" Payload)

if [ ! -s "$IPA_PATH" ]; then
  echo "ERROR: failed to create non-empty IPA at $IPA_PATH" >&2
  exit 1
fi
echo "Created $IPA_PATH"
