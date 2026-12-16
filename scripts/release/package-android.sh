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

(cd "$ROOT/apps/android" && ./gradlew --no-daemon assembleRelease)

APK_SRC="$(find "$ROOT/apps/android/app/build/outputs/apk/release" -maxdepth 1 -name '*.apk' -print -quit)"
if [ -z "$APK_SRC" ] || [ ! -f "$APK_SRC" ]; then
  echo "ERROR: release APK not found under apps/android/app/build/outputs/apk/release" >&2
  exit 1
fi

APK_OUT="$OUT_DIR/PebbleRemoteDesktop_${VERSION}_android.apk"
cp "$APK_SRC" "$APK_OUT"
echo "Created $APK_OUT"
