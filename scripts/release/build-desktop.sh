#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

VERSION=""
OUT_DIR=""
PLATFORMS="${PLATFORMS:-linux/amd64 linux/arm64 windows/amd64 windows/arm64}"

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

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/pebble-rd-desktop.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

for target in $PLATFORMS; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  EXT=""
  if [ "$GOOS" = "windows" ]; then
    EXT=".exe"
  fi
  STAGE="$WORK_DIR/pebble-remote-desktop_${VERSION}_${GOOS}_${GOARCH}"
  mkdir -p "$STAGE"
  echo "Building ${GOOS}/${GOARCH}..."
  CGO_ENABLED="${CGO_ENABLED:-0}" GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o "$STAGE/pebble-remote-desktop${EXT}" ./cmd/pebble-remote-desktop
  if [ "$GOOS" = "windows" ]; then
    echo "Building ${GOOS}/${GOARCH} Wails GUI..."
    CGO_ENABLED="${CGO_ENABLED:-0}" GOOS="$GOOS" GOARCH="$GOARCH" \
      go build -trimpath -tags wails -ldflags "-s -w -H=windowsgui -X main.version=${VERSION}" \
      -o "$STAGE/PebbleRemoteDesktop.exe" ./cmd/pebble-remote-desktop-wails
  fi
  cp LICENSE README.md "$STAGE/"

  if [ "$GOOS" = "windows" ]; then
    ARCHIVE="$OUT_DIR/pebble-remote-desktop_${VERSION}_${GOOS}_${GOARCH}.zip"
    rm -f "$ARCHIVE"
    (cd "$WORK_DIR" && zip -qry "$ARCHIVE" "pebble-remote-desktop_${VERSION}_${GOOS}_${GOARCH}")
  else
    ARCHIVE="$OUT_DIR/pebble-remote-desktop_${VERSION}_${GOOS}_${GOARCH}.tar.gz"
    rm -f "$ARCHIVE"
    (cd "$WORK_DIR" && COPYFILE_DISABLE=1 tar -czf "$ARCHIVE" "pebble-remote-desktop_${VERSION}_${GOOS}_${GOARCH}")
  fi
  echo "Created $ARCHIVE"
done
