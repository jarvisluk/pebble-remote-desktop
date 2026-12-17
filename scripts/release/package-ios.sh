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

XCODE_SHARED_CACHE="${XCODE_SHARED_CACHE_DIR:-$HOME/Library/Caches/PebbleRemoteDesktop}"
CAS_PATH="${XCODE_CAS_PATH:-$XCODE_SHARED_CACHE/CompilationCache.noindex}"
SPM_CACHE_DIR="${PEBBLE_SPM_CACHE_DIR:-$HOME/.cache/pebble-remote-desktop-spm}"
XCODE_JOBS="${PEBBLE_XCODE_JOBS:-6}"
CAS_LIMIT_MB="${PEBBLE_CAS_LIMIT_MB:-2048}"
mkdir -p "$XCODE_SHARED_CACHE" "$XCODE_SHARED_CACHE/ModuleCache.noindex" "$SPM_CACHE_DIR"

nice -n 10 xcodebuild -jobs "$XCODE_JOBS" archive \
  -project "$ROOT/apps/apple/PebbleRemoteDesktop.xcodeproj" \
  -scheme PebbleRemoteDesktop-iOS \
  -configuration Release \
  -destination 'generic/platform=iOS' \
  -clonedSourcePackagesDirPath "$SPM_CACHE_DIR" \
  -archivePath "$ARCHIVE_PATH" \
  CODE_SIGNING_ALLOWED=NO \
  CODE_SIGNING_REQUIRED=NO \
  CODE_SIGN_IDENTITY="" \
  DEVELOPMENT_TEAM="" \
  ENABLE_PREVIEWS=NO \
  COMPILER_INDEX_STORE_ENABLE=NO \
  COMPILATION_CACHE_ENABLE_CACHING=YES \
  COMPILATION_CACHE_CAS_PATH="$CAS_PATH" \
  COMPILATION_CACHE_LIMIT_SIZE="$CAS_LIMIT_MB" \
  SWIFT_ENABLE_PREFIX_MAPPING=YES \
  SWIFT_ENABLE_PROJECT_PREFIX_MAPPING=YES \
  SWIFT_OTHER_PREFIX_MAPPINGS="$ROOT=/^repo" \
  CLANG_ENABLE_PREFIX_MAPPING=YES \
  CLANG_ENABLE_PROJECT_PREFIX_MAPPING=YES \
  CLANG_OTHER_PREFIX_MAPPINGS="$ROOT=/^repo" \
  SDK_STAT_CACHE_DIR="$XCODE_SHARED_CACHE" \
  MODULE_CACHE_DIR="$XCODE_SHARED_CACHE/ModuleCache.noindex"

APP_SRC="$ARCHIVE_PATH/Products/Applications/PebbleRemoteDesktop.app"
if [ ! -d "$APP_SRC" ]; then
  echo "ERROR: expected iOS app bundle not found at $APP_SRC" >&2
  exit 1
fi

mkdir -p "$STAGE_DIR/Payload"
cp -cR "$APP_SRC" "$STAGE_DIR/Payload/PebbleRemoteDesktop.app" 2>/dev/null || cp -R "$APP_SRC" "$STAGE_DIR/Payload/PebbleRemoteDesktop.app"
find "$STAGE_DIR/Payload/PebbleRemoteDesktop.app" \( -name '_CodeSignature' -o -name 'embedded.mobileprovision' \) -exec rm -rf {} +

rm -f "$IPA_PATH"
(cd "$STAGE_DIR" && COPYFILE_DISABLE=1 zip -qry "$IPA_PATH" Payload)

if [ ! -s "$IPA_PATH" ]; then
  echo "ERROR: failed to create non-empty IPA at $IPA_PATH" >&2
  exit 1
fi
echo "Created $IPA_PATH"
