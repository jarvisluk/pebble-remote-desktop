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

# Reuse a shared Go build cache across parallel target builds.
if [ -z "${GOCACHE:-}" ]; then
  GOCACHE="$(go env GOCACHE)"
  export GOCACHE
fi

GO_JOBS="${PEBBLE_GO_JOBS:-}"
GO_JOBS_ARGS=()
if [ -n "$GO_JOBS" ]; then
  GO_JOBS_ARGS=(-p "$GO_JOBS")
fi
MAX_JOBS="${PEBBLE_RELEASE_JOBS:-4}"
HAVE_PIGZ=0
if command -v pigz >/dev/null 2>&1; then
  HAVE_PIGZ=1
fi

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/pebble-rd-desktop.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

build_target() {
  local target="$1"
  local goos="${target%/*}"
  local goarch="${target#*/}"
  local ext=""
  if [ "$goos" = "windows" ]; then
    ext=".exe"
  fi

  local pkg_name="pebble-remote-desktop_${VERSION}_${goos}_${goarch}"
  local stage="$WORK_DIR/$pkg_name"
  mkdir -p "$stage"

  echo "Building ${goos}/${goarch}..."
  if [ "$goos" = "windows" ]; then
    # Build CLI and Wails GUI concurrently within the target worker (sharing GOCACHE).
    CGO_ENABLED="${CGO_ENABLED:-0}" GOOS="$goos" GOARCH="$goarch" \
      go build ${GO_JOBS_ARGS[@]+"${GO_JOBS_ARGS[@]}"} -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o "$stage/pebble-remote-desktop${ext}" ./cmd/pebble-remote-desktop &
    local cli_pid=$!

    echo "Building ${goos}/${goarch} Wails GUI..."
    CGO_ENABLED="${CGO_ENABLED:-0}" GOOS="$goos" GOARCH="$goarch" \
      go build ${GO_JOBS_ARGS[@]+"${GO_JOBS_ARGS[@]}"} -trimpath -tags wails -ldflags "-s -w -H=windowsgui -X main.version=${VERSION}" \
      -o "$stage/PebbleRemoteDesktop.exe" ./cmd/pebble-remote-desktop-wails &
    local gui_pid=$!

    wait "$cli_pid"
    wait "$gui_pid"
  else
    CGO_ENABLED="${CGO_ENABLED:-0}" GOOS="$goos" GOARCH="$goarch" \
      go build ${GO_JOBS_ARGS[@]+"${GO_JOBS_ARGS[@]}"} -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o "$stage/pebble-remote-desktop${ext}" ./cmd/pebble-remote-desktop
  fi

  cp LICENSE README.md "$stage/"

  local archive
  if [ "$goos" = "windows" ]; then
    archive="$OUT_DIR/${pkg_name}.zip"
    rm -f "$archive"
    (cd "$WORK_DIR" && zip -qry -6 "$archive" "$pkg_name")
  else
    archive="$OUT_DIR/${pkg_name}.tar.gz"
    rm -f "$archive"
    if [ "$HAVE_PIGZ" = "1" ]; then
      (cd "$WORK_DIR" && COPYFILE_DISABLE=1 tar -I "pigz -6" -cf "$archive" "$pkg_name")
    else
      (cd "$WORK_DIR" && COPYFILE_DISABLE=1 GZIP=-6 tar -czf "$archive" "$pkg_name")
    fi
  fi
  echo "Created $archive"
}

pids=()
fail=0
for target in $PLATFORMS; do
  while [ "${#pids[@]}" -ge "$MAX_JOBS" ]; do
    new_pids=()
    for pid in "${pids[@]}"; do
      if kill -0 "$pid" 2>/dev/null; then
        new_pids+=("$pid")
      else
        if ! wait "$pid"; then
          fail=1
        fi
      fi
    done
    pids=("${new_pids[@]}")
    if [ "${#pids[@]}" -ge "$MAX_JOBS" ]; then
      sleep 0.2
    fi
  done
  build_target "$target" &
  pids+=("$!")
done

for pid in "${pids[@]}"; do
  if ! wait "$pid"; then
    fail=1
  fi
done

if [ "$fail" != "0" ]; then
  echo "ERROR: one or more desktop release builds failed" >&2
  exit 1
fi
