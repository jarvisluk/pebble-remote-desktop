#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd -P)"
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

if [ -x "$ROOT/scripts/build-android-apk.sh" ]; then
  "$ROOT/scripts/build-android-apk.sh" release
  APK_SRC="$ROOT/dist/PebbleRemoteDesktop-release.apk"
else
  GRADLE_FLAGS=(--build-cache --parallel --configuration-cache)
  if [ "${GRADLE_NO_DAEMON:-0}" = "1" ] || [ "${CI:-false}" = "true" ]; then
    GRADLE_FLAGS+=(--no-daemon)
  fi
  (cd "$ROOT/apps/android" && ./gradlew :app:assembleRelease "${GRADLE_FLAGS[@]}")
  APK_SRC="$(find "$ROOT/apps/android/app/build/outputs/apk/release" -maxdepth 1 -name '*.apk' -print -quit)"
fi

if [ -z "$APK_SRC" ] || [ ! -f "$APK_SRC" ]; then
  echo "ERROR: release APK not found" >&2
  exit 1
fi

APK_OUT="$OUT_DIR/PebbleRemoteDesktop_${VERSION}_android.apk"
if [ "$(uname -s)" = "Darwin" ] && cp -c "$APK_SRC" "$APK_OUT" 2>/dev/null; then
  :
else
  cp "$APK_SRC" "$APK_OUT"
fi
echo "Created $APK_OUT"
