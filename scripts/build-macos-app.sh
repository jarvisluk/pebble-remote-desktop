#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
cd "$ROOT"

MODE="${1:-full}"
case "$MODE" in
  full|fast|ui) ;;
  -h|--help)
    cat <<'EOF'
Usage: scripts/build-macos-app.sh [full | fast | ui]

Modes:
  full  Release build (Go sidecar + macOS .app in parallel, incremental Release unless WHOLE_MODULE=1)
  fast  Debug build (Go sidecar + macOS .app in parallel, ONLY_ACTIVE_ARCH=YES, DSYM=0)
  ui    Debug SwiftUI-only rebuild (reuses existing embedded Go sidecar unless REBUILD_SIDECAR=1)

Environment variables:
  APP                     Output .app bundle path (default: dist/PebbleRemoteDesktop.app)
  APP_CONFIG              Release or Debug (default: Release for full, Debug for fast/ui)
  VERSION                 Version string embedded in Go sidecar (default: version.json)
  DSYM                    Set to 1 to emit dSYM (default: 0 -> dwarf)
  WHOLE_MODULE            Set to 1 for full Release WMO (default: 0 -> incremental -O)
  REBUILD_SIDECAR         Set to 1 to force sidecar rebuild in ui mode
  FORCE_REBUILD           Set to 1 to bypass warm no-op fastpath
  CODESIGN_IDENTITY       Explicit codesign identity (auto-detected if empty)
  PEBBLE_SPM_CACHE_DIR    Shared SwiftPM package cache (default: ~/.cache/pebble-remote-desktop-spm)
  PEBBLE_DERIVED_DATA_DIR DerivedData path (default: dist/macos-derived)
  PEBBLE_GO_JOBS          Optional Go build -p override (default: unset -> Go native)
  PEBBLE_XCODE_JOBS       Optional xcodebuild -jobs override (default: unset -> Xcode native)
  PEBBLE_BUILD_NICE       nice increment for build steps, 0 to disable (default: 0)
EOF
    exit 0
    ;;
  *)
    echo "ERROR: unknown mode '$MODE' (expected: full | fast | ui)" >&2
    exit 1
    ;;
esac

APP="${APP:-dist/PebbleRemoteDesktop.app}"

METRICS_CMD=()
if command -v pebble-build-stats >/dev/null 2>&1; then
  METRICS_CMD=(pebble-build-stats)
elif [ -x "$HOME/.local/bin/pebble-build-stats" ]; then
  METRICS_CMD=("$HOME/.local/bin/pebble-build-stats")
elif [ -f "$ROOT/../pebble-kit/scripts/build_metrics.py" ]; then
  METRICS_CMD=(python3 "$ROOT/../pebble-kit/scripts/build_metrics.py")
fi
metrics_ms_now() {
  echo $(( $(date +%s) * 1000 ))
}
metrics_load1() {
  local raw
  if [ -r /proc/loadavg ]; then
    read -r raw _ < /proc/loadavg
    printf '%s\n' "$raw"
  elif command -v sysctl >/dev/null 2>&1; then
    raw="$(sysctl -n vm.loadavg 2>/dev/null || true)"
    raw="${raw#\{ }"
    raw="${raw%% *}"
    [ -n "$raw" ] && printf '%s\n' "$raw"
  fi
}
METRICS_EMITTED=0
metrics_emit_build() {
  local rc="$1" forced_status="${2:-}"
  [ "$METRICS_EMITTED" -eq 1 ] && return 0
  METRICS_EMITTED=1
  [ "${#METRICS_CMD[@]}" -gt 0 ] || return 0
  local end_ms wall_ms status="$forced_status" load_end
  end_ms="$(metrics_ms_now)"
  wall_ms=$(( end_ms - BUILD_START_MS ))
  [ "$wall_ms" -lt 0 ] && wall_ms=0
  if [ -z "$status" ]; then
    case "$rc" in
      0) status="pass" ;;
      124) status="timeout" ;;
      137|143) status="killed" ;;
      *) status="fail" ;;
    esac
  fi
  load_end="$(metrics_load1)"
  local -a extra=()
  [ -n "$BUILD_LOAD1_START" ] && extra+=(--load1-start "$BUILD_LOAD1_START")
  [ -n "$load_end" ] && extra+=(--load1-end "$load_end")
  [ -n "${PEBBLE_LOCK_STAT_FILE:-}" ] && extra+=(--lock-stat-file "$PEBBLE_LOCK_STAT_FILE")
  "${METRICS_CMD[@]}" emit --type step --run-id "$BUILD_RUN_ID" \
    --repo pebble-remote-desktop --pipeline build --step build-macos-app \
    --status "$status" --exit-code "$rc" --wall-ms "$wall_ms" \
    ${extra[@]+"${extra[@]}"} >/dev/null 2>&1 &
}
BUILD_RUN_ID="${PEBBLE_RUN_ID:-}"
if [ -z "$BUILD_RUN_ID" ]; then
  BUILD_RUN_ID="prd-$(date -u +%Y%m%dT%H%M%SZ)-$$-$(od -An -tx1 -N2 /dev/urandom 2>/dev/null | tr -d ' \n')"
fi
BUILD_START_MS="$(metrics_ms_now)"
BUILD_LOAD1_START="$(metrics_load1)"
trap 'metrics_emit_build $?' EXIT
if [ -z "${APP_CONFIG:-}" ]; then
  if [ "$MODE" = "full" ]; then
    APP_CONFIG="Release"
  else
    APP_CONFIG="Debug"
  fi
fi
BUNDLE_ID="${BUNDLE_ID:-com.jarvislu.pebble-remote-desktop}"
DSYM="${DSYM:-0}"
WHOLE_MODULE="${WHOLE_MODULE:-0}"
REBUILD_SIDECAR="${REBUILD_SIDECAR:-0}"
FORCE_REBUILD="${FORCE_REBUILD:-0}"
CODESIGN_IDENTITY="${CODESIGN_IDENTITY:-}"
CODESIGN_RUNTIME="${CODESIGN_RUNTIME:-0}"
PEBBLE_GO_JOBS="${PEBBLE_GO_JOBS:-}"
PEBBLE_XCODE_JOBS="${PEBBLE_XCODE_JOBS:-}"
PEBBLE_BUILD_NICE="${PEBBLE_BUILD_NICE:-0}"
PEBBLE_CAS_LIMIT_MB="${PEBBLE_CAS_LIMIT_MB:-2048}"
PEBBLE_SPM_CACHE_DIR="${PEBBLE_SPM_CACHE_DIR:-$HOME/.cache/pebble-remote-desktop-spm}"
DERIVED_DATA="${PEBBLE_DERIVED_DATA_DIR:-$ROOT/dist/macos-derived}"
XCODE_SHARED_CACHE="${XCODE_SHARED_CACHE_DIR:-$HOME/Library/Caches/PebbleRemoteDesktop}"
ARCH="$(uname -m)"

if [ -z "${VERSION:-}" ]; then
  VERSION="$(sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' version.json 2>/dev/null | head -n 1 || true)"
  VERSION="${VERSION:-0.1.0}"
fi
GO_LDFLAGS="${GO_LDFLAGS:--s -w -X main.version=${VERSION}}"

STAMP_DIR="$ROOT/dist/.stamps"
APP_SLUG="$(printf '%s' "$APP" | tr '/ :' '___')"
FASTPATH_STAMP="$STAMP_DIR/macos-app-${MODE}-${APP_CONFIG}-${APP_SLUG}.stamp"
SIGN_STAMP="$STAMP_DIR/macos-sign-${APP_SLUG}.stamp"
SIDECAR_OUT="$ROOT/dist/pebble-remote-desktop"
RES_BIN="$APP/Contents/Resources/bin"

# Ultra-fast warm no-op check (<100ms): stat-fingerprint inputs + outputs without spawning xcodebuild/go.
FP_CUR="$(python3 - "$ROOT" "$APP" "$MODE" "$APP_CONFIG" "$VERSION" "$BUNDLE_ID" "$ARCH" "$DSYM" "$WHOLE_MODULE" "$CODESIGN_IDENTITY" "$CODESIGN_RUNTIME" "$REBUILD_SIDECAR" <<'PY'
import hashlib, os, sys
(root, app, mode, cfg, ver, bid, arch, dsym, wmo, ident, rt, rebuild_sc) = sys.argv[1:]
h = hashlib.sha256()
for v in (mode, cfg, ver, bid, arch, dsym, wmo, ident, rt, rebuild_sc):
    h.update(v.encode())
    h.update(b"\0")

def scan(base, skip_dirs=()):
    if not os.path.exists(base):
        return
    if os.path.isfile(base):
        st = os.stat(base)
        h.update(f"{base}:{st.st_size}:{st.st_mtime_ns}\n".encode())
        return
    entries = []
    for dp, dns, fns in os.walk(base):
        dns[:] = sorted(d for d in dns if d not in skip_dirs and not d.startswith("."))
        for fn in sorted(fns):
            if fn.startswith("."):
                continue
            p = os.path.join(dp, fn)
            try:
                st = os.lstat(p)
                entries.append(f"{os.path.relpath(p, root)}:{st.st_size}:{st.st_mtime_ns}\n")
            except OSError:
                pass
    for line in entries:
        h.update(line.encode())

scan(os.path.join(root, "apps/apple"), skip_dirs=("xcuserdata",))
kit_apple = os.path.normpath(os.path.join(root, "../pebble-kit/sdk/apple/PebbleDesktopKit"))
scan(kit_apple, skip_dirs=(".build",))
if mode != "ui" or rebuild_sc == "1":
    for rel in ("cmd/pebble-remote-desktop", "internal", "ui", "go.mod", "go.sum"):
        scan(os.path.join(root, rel))

# Include output sentinel stats so manual edits/deletions invalidate the stamp.
app_abs = app if os.path.isabs(app) else os.path.join(root, app)
out_ok = True
for rel in ("Contents/MacOS/PebbleRemoteDesktop", "Contents/Resources/bin/pebble-remote-desktop"):
    p = os.path.join(app_abs, rel)
    if not os.path.isfile(p):
        out_ok = False
        break
print(("1:" if out_ok else "0:") + h.hexdigest())
PY
)"

OUT_PRESENT="${FP_CUR%%:*}"
FP_HASH="${FP_CUR#*:}"
if [ "$FORCE_REBUILD" != "1" ] && [ "$OUT_PRESENT" = "1" ] && [ -f "$FASTPATH_STAMP" ] && [ "$(cat "$FASTPATH_STAMP" 2>/dev/null)" = "$FP_HASH" ]; then
  echo "Up-to-date (fastpath): $APP"
  metrics_emit_build 0 skipped
  exit 0
fi

mkdir -p "$ROOT/dist" "$STAMP_DIR" "$PEBBLE_SPM_CACHE_DIR" "$XCODE_SHARED_CACHE" "$XCODE_SHARED_CACHE/ModuleCache.noindex"

CAS_PATH="${XCODE_CAS_PATH:-}"
if [ -z "$CAS_PATH" ]; then
  dd="$(defaults read com.apple.dt.Xcode IDECustomDerivedDataLocation 2>/dev/null || true)"
  case "$dd" in
    /*) CAS_PATH="$dd/CompilationCache.noindex" ;;
    *) CAS_PATH="$XCODE_SHARED_CACHE/CompilationCache.noindex" ;;
  esac
fi

NEED_SIDECAR=1
if [ "$MODE" = "ui" ] && [ "$REBUILD_SIDECAR" != "1" ] && [ -x "$RES_BIN/pebble-remote-desktop" ]; then
  NEED_SIDECAR=0
fi

build_sidecar() {
  echo "Building Go sidecar (pebble-remote-desktop v${VERSION})..."
  local -a go_cmd=(go build)
  if [ -n "$PEBBLE_GO_JOBS" ]; then
    go_cmd+=(-p "$PEBBLE_GO_JOBS")
  fi
  go_cmd+=(-trimpath -ldflags "$GO_LDFLAGS" -o "$SIDECAR_OUT" ./cmd/pebble-remote-desktop)
  if [ "$PEBBLE_BUILD_NICE" != "0" ] && command -v nice >/dev/null 2>&1; then
    nice -n "$PEBBLE_BUILD_NICE" "${go_cmd[@]}"
  else
    "${go_cmd[@]}"
  fi
}

build_xcode() {
  local -a extra_args=()
  if [ "$DSYM" != "1" ]; then
    extra_args+=(DEBUG_INFORMATION_FORMAT=dwarf)
  fi
  if [ "$APP_CONFIG" = "Release" ] && [ "$WHOLE_MODULE" != "1" ]; then
    extra_args+=(SWIFT_COMPILATION_MODE=incremental SWIFT_OPTIMIZATION_LEVEL=-O)
  fi
  case "$ROOT" in
    *[[:space:]]*)
      # Xcode splits SWIFT_OTHER_PREFIX_MAPPINGS / CLANG_OTHER_PREFIX_MAPPINGS on spaces.
      extra_args+=(SWIFT_ENABLE_PREFIX_MAPPING=NO CLANG_ENABLE_PREFIX_MAPPING=NO)
      ;;
    *)
      extra_args+=(
        SWIFT_ENABLE_PREFIX_MAPPING=YES
        SWIFT_ENABLE_PROJECT_PREFIX_MAPPING=YES
        "SWIFT_OTHER_PREFIX_MAPPINGS=$ROOT=/^repo"
        CLANG_ENABLE_PREFIX_MAPPING=YES
        CLANG_ENABLE_PROJECT_PREFIX_MAPPING=YES
        "CLANG_OTHER_PREFIX_MAPPINGS=$ROOT=/^repo"
      )
      ;;
  esac
  echo "Building native macOS PebbleRemoteDesktop.app (${BUNDLE_ID}, config=${APP_CONFIG}, arch=${ARCH})..."
  local -a xcode_cmd=(xcodebuild)
  if [ -n "$PEBBLE_XCODE_JOBS" ]; then
    xcode_cmd+=(-jobs "$PEBBLE_XCODE_JOBS")
  fi
  xcode_cmd+=(
    -project "$ROOT/apps/apple/PebbleRemoteDesktop.xcodeproj" \
    -scheme PebbleRemoteDesktop-macOS \
    -configuration "$APP_CONFIG" \
    -derivedDataPath "$DERIVED_DATA" \
    -clonedSourcePackagesDirPath "$PEBBLE_SPM_CACHE_DIR" \
    -destination "platform=macOS,arch=$ARCH" \
    ONLY_ACTIVE_ARCH=YES \
    PRODUCT_BUNDLE_IDENTIFIER="$BUNDLE_ID" \
    ${extra_args[@]+"${extra_args[@]}"} \
    ENABLE_PREVIEWS=NO \
    COMPILER_INDEX_STORE_ENABLE=NO \
    SWIFT_ENABLE_BATCH_MODE=NO \
    COMPILATION_CACHE_ENABLE_CACHING=YES \
    COMPILATION_CACHE_CAS_PATH="$CAS_PATH" \
    COMPILATION_CACHE_LIMIT_SIZE="$PEBBLE_CAS_LIMIT_MB" \
    SDK_STAT_CACHE_DIR="$XCODE_SHARED_CACHE" \
    MODULE_CACHE_DIR="$XCODE_SHARED_CACHE/ModuleCache.noindex" \
    CODE_SIGNING_ALLOWED=NO \
    CODE_SIGNING_REQUIRED=NO \
    CODE_SIGN_IDENTITY="" \
    DEVELOPMENT_TEAM="" \
    build
  )
  if [ "$PEBBLE_BUILD_NICE" != "0" ] && command -v nice >/dev/null 2>&1; then
    nice -n "$PEBBLE_BUILD_NICE" "${xcode_cmd[@]}"
  else
    "${xcode_cmd[@]}"
  fi
}

# Overlap Go sidecar build and xcodebuild concurrently.
go_pid=""
xcode_pid=""
cleanup_children() {
  if [ -n "$go_pid" ]; then kill "$go_pid" 2>/dev/null || true; fi
  if [ -n "$xcode_pid" ]; then kill "$xcode_pid" 2>/dev/null || true; fi
}
trap cleanup_children INT TERM

if [ "$NEED_SIDECAR" = "1" ]; then
  build_sidecar &
  go_pid=$!
fi
build_xcode &
xcode_pid=$!

go_rc=0
xcode_rc=0
if [ -n "$go_pid" ]; then
  wait "$go_pid" || go_rc=$?
  go_pid=""
fi
wait "$xcode_pid" || xcode_rc=$?
xcode_pid=""
trap - INT TERM

if [ "$go_rc" != "0" ] || [ "$xcode_rc" != "0" ]; then
  echo "ERROR: build failed (go_rc=$go_rc, xcode_rc=$xcode_rc)" >&2
  exit 1
fi

BUILT_APP="$(find "$DERIVED_DATA/Build/Products/$APP_CONFIG" -maxdepth 1 -name '*.app' -print -quit)"
if [ -z "$BUILT_APP" ] || [ ! -d "$BUILT_APP" ]; then
  echo "ERROR: built macOS .app not found under $DERIVED_DATA/Build/Products/$APP_CONFIG" >&2
  exit 1
fi

SIGN_LINES="$(security find-identity -v -p codesigning 2>/dev/null || true)"
IDENTITY="$CODESIGN_IDENTITY"
if [ -z "$IDENTITY" ]; then
  IDENTITY="$(printf '%s\n' "$SIGN_LINES" | awk '/Developer ID Application:/ {print $2; exit}')"
fi
if [ -z "$IDENTITY" ]; then
  IDENTITY="$(printf '%s\n' "$SIGN_LINES" | awk '/Apple Development:/ {print $2; exit}')"
fi
if [ -z "$IDENTITY" ]; then
  IDENTITY="$(printf '%s\n' "$SIGN_LINES" | awk '/Pebble Local Signing/ {print $2; exit}')"
fi
if [ -z "$IDENTITY" ]; then
  IDENTITY="-"
  echo "WARNING: No code signing identity found; falling back to ad-hoc signing (-)." >&2
fi

RUNTIME_ARGS=()
if [ "$IDENTITY" != "-" ] && { [ "$CODESIGN_RUNTIME" = "1" ] || printf '%s' "$IDENTITY" | grep -q "^Developer ID Application:" || \
  printf '%s\n' "$SIGN_LINES" | grep -F -- "$IDENTITY" | grep -q "Developer ID Application:"; }; then
  RUNTIME_ARGS=(--options runtime --timestamp)
fi

# Hash-gated assembly & codesign: skip redundant re-signing if built binaries + identity are unchanged.
if [ "$NEED_SIDECAR" = "1" ]; then
  SIDECAR_SRC="$SIDECAR_OUT"
else
  SIDECAR_SRC="$RES_BIN/pebble-remote-desktop"
fi
APP_BIN_SHA="$(shasum -a 256 "$BUILT_APP/Contents/MacOS/PebbleRemoteDesktop" | awk '{print $1}')"
INFO_SHA="$(shasum -a 256 "$BUILT_APP/Contents/Info.plist" | awk '{print $1}')"
SIDECAR_SHA="$(shasum -a 256 "$SIDECAR_SRC" | awk '{print $1}')"
SIGN_KEY="${APP_BIN_SHA}|${INFO_SHA}|${SIDECAR_SHA}|${IDENTITY}|${RUNTIME_ARGS[*]:-}"

NEED_RESIGN=1
if [ "$FORCE_REBUILD" != "1" ] && [ -d "$APP" ] && [ -f "$SIGN_STAMP" ] && [ "$(cat "$SIGN_STAMP" 2>/dev/null)" = "$SIGN_KEY" ]; then
  if codesign --verify --deep --strict "$APP" 2>/dev/null; then
    NEED_RESIGN=0
    echo "Binary hashes unchanged; reusing existing signed bundle: $APP"
  fi
fi

if [ "$NEED_RESIGN" = "1" ]; then
  # In ui mode with reused sidecar, preserve existing sidecar across APFS clone.
  SAVED_SIDECAR=""
  if [ "$NEED_SIDECAR" = "0" ] && [ -x "$RES_BIN/pebble-remote-desktop" ]; then
    SAVED_SIDECAR="$(mktemp "${TMPDIR:-/tmp}/pebble-rd-sidecar.XXXXXX")"
    cp -c "$RES_BIN/pebble-remote-desktop" "$SAVED_SIDECAR" 2>/dev/null || cp "$RES_BIN/pebble-remote-desktop" "$SAVED_SIDECAR"
    SIDECAR_SRC="$SAVED_SIDECAR"
  fi

  rm -rf "$APP"
  mkdir -p "$(dirname "$APP")"
  cp -cR "$BUILT_APP" "$APP" 2>/dev/null || cp -R "$BUILT_APP" "$APP"
  mkdir -p "$RES_BIN"
  cp -c "$SIDECAR_SRC" "$RES_BIN/pebble-remote-desktop" 2>/dev/null || cp "$SIDECAR_SRC" "$RES_BIN/pebble-remote-desktop"
  chmod +x "$RES_BIN/pebble-remote-desktop"
  if [ -n "$SAVED_SIDECAR" ]; then
    rm -f "$SAVED_SIDECAR"
  fi

  codesign --force ${RUNTIME_ARGS[@]+"${RUNTIME_ARGS[@]}"} --sign "$IDENTITY" "$RES_BIN/pebble-remote-desktop"
  codesign --force --deep ${RUNTIME_ARGS[@]+"${RUNTIME_ARGS[@]}"} --sign "$IDENTITY" "$APP"
  codesign --verify --deep --strict "$APP"
  printf '%s\n' "$SIGN_KEY" > "$SIGN_STAMP"
fi

printf '%s\n' "$FP_HASH" > "$FASTPATH_STAMP"
echo "Built native macOS app with embedded sidecar: $APP"
