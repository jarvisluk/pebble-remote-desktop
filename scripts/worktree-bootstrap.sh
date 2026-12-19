#!/usr/bin/env bash
set -euo pipefail

WEB_ONLY=0
WARM_XCODE=0

usage() {
  cat <<'EOF'
Usage: scripts/worktree-bootstrap.sh [--web-only] [--warm-xcode]

Bootstrap a git worktree from the main worktree without mutating it:
  - APFS zero-copy clone (clonefile / cp -cR) web/node_modules when lockfiles match
  - Copy apps/apple/Config/Signing.local.xcconfig when present
  - Copy apps/android/local.properties when present
  - Ensure shared cross-worktree build cache directory exists
  - With --warm-xcode, APFS-clone dist/macos-derived and dist/ios-derived when present
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --web-only)
      WEB_ONLY=1
      shift
      ;;
    --warm-xcode)
      WARM_XCODE=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "worktree-bootstrap: unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
MAIN_RAW="$(git -C "$ROOT" worktree list --porcelain 2>/dev/null | awk '/^worktree / && !found { sub(/^worktree /, ""); print; found=1 }')"
if [ -z "$MAIN_RAW" ] || [ ! -d "$MAIN_RAW" ]; then
  echo "worktree-bootstrap: unable to detect main worktree; skipping."
  exit 0
fi
MAIN_ROOT="$(cd "$MAIN_RAW" && pwd -P)"

CACHE_ROOT="${PEBBLE_BUILD_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/pebble-remote-desktop-build}"
mkdir -p "$CACHE_ROOT"

if [ "$ROOT" = "$MAIN_ROOT" ]; then
  echo "worktree-bootstrap: already in main worktree; shared cache ready at $CACHE_ROOT."
  exit 0
fi

LOCK_DIR="$ROOT/.worktree-bootstrap.lock"
LOCK_HELD=0
ACTIVE_TMP=""

cleanup() {
  if [ -n "$ACTIVE_TMP" ] && [ -e "$ACTIVE_TMP" ]; then
    rm -rf "$ACTIVE_TMP"
  fi
  ACTIVE_TMP=""
  if [ "$LOCK_HELD" = "1" ]; then
    rm -rf "$LOCK_DIR"
    LOCK_HELD=0
  fi
}
trap cleanup EXIT
trap 'cleanup; exit 130' INT
trap 'cleanup; exit 143' TERM

acquire_lock() {
  local waited=0
  local max_wait=300
  while ! mkdir "$LOCK_DIR" 2>/dev/null; do
    if [ -f "$LOCK_DIR/pid" ]; then
      local holder_pid=""
      holder_pid="$(cat "$LOCK_DIR/pid" 2>/dev/null || true)"
      if [ -n "$holder_pid" ] && ! kill -0 "$holder_pid" 2>/dev/null; then
        rm -rf "$LOCK_DIR" 2>/dev/null || true
        continue
      fi
    fi
    if [ "$waited" -ge "$max_wait" ]; then
      echo "worktree-bootstrap: timed out waiting for lock $LOCK_DIR" >&2
      exit 1
    fi
    sleep 0.2
    waited=$((waited + 1))
  done
  LOCK_HELD=1
  printf '%s\n' "$$" > "$LOCK_DIR/pid" 2>/dev/null || true
}

acquire_lock

OS_NAME="$(uname -s)"
CLONE_METHOD=""

hash_file_sha256() {
  local path="$1"
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$path" | awk '{print $1}'
  elif command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$path" | awk '{print $1}'
  fi
}

npm_lock_matches_installed() {
  local lockfile="$1" installed_lock="$2"
  if [ ! -f "$lockfile" ] || [ ! -f "$installed_lock" ]; then
    return 1
  fi
  if cmp -s "$lockfile" "$installed_lock"; then
    return 0
  fi
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$lockfile" "$installed_lock" <<'PY' >/dev/null 2>&1
import json, sys
try:
    with open(sys.argv[1], "r", encoding="utf-8") as f:
        lock = json.load(f)
    with open(sys.argv[2], "r", encoding="utf-8") as f:
        inst = json.load(f)
except Exception:
    sys.exit(1)

if lock.get("lockfileVersion") != inst.get("lockfileVersion"):
    sys.exit(1)
lp = lock.get("packages")
ip = inst.get("packages")
if not isinstance(lp, dict) or not isinstance(ip, dict) or not ip:
    sys.exit(1)

for k, meta in lp.items():
    if k == "" or not isinstance(meta, dict):
        continue
    if meta.get("optional"):
        continue
    im = ip.get(k)
    if not isinstance(im, dict):
        sys.exit(1)
    if meta.get("version") != im.get("version") or meta.get("integrity") != im.get("integrity"):
        sys.exit(1)

for k, im in ip.items():
    if k == "" or not isinstance(im, dict):
        continue
    meta = lp.get(k)
    if not isinstance(meta, dict):
        sys.exit(1)
    if meta.get("version") != im.get("version") or meta.get("integrity") != im.get("integrity"):
        sys.exit(1)

sys.exit(0)
PY
    return $?
  fi
  [ ! "$MAIN_ROOT/web/package-lock.json" -nt "$installed_lock" ]
}

clone_tree() {
  local src="$1" dst="$2" post_clean="${3:-}"
  local parent tmp src_dev dst_dev
  parent="$(dirname "$dst")"
  mkdir -p "$parent"
  if [ -e "$dst" ] || [ -L "$dst" ]; then
    return 1
  fi
  tmp="$parent/.bootstrap-tmp.$$.$RANDOM"
  ACTIVE_TMP="$tmp"
  rm -rf "$tmp"
  if [ "$OS_NAME" = "Darwin" ]; then
    src_dev="$(stat -f %d "$src" 2>/dev/null || true)"
    dst_dev="$(stat -f %d "$parent" 2>/dev/null || true)"
    if [ -n "$src_dev" ] && [ "$src_dev" = "$dst_dev" ] && command -v python3 >/dev/null 2>&1 \
      && python3 -c 'import ctypes,os,sys; lib=ctypes.CDLL("/usr/lib/libSystem.B.dylib"); lib.clonefile.argtypes=[ctypes.c_char_p,ctypes.c_char_p,ctypes.c_uint32]; lib.clonefile.restype=ctypes.c_int; sys.exit(0 if lib.clonefile(os.fsencode(sys.argv[1]),os.fsencode(sys.argv[2]),0)==0 else 1)' "$src" "$tmp" 2>/dev/null; then
      CLONE_METHOD="APFS clonefile"
    elif [ -n "$src_dev" ] && [ "$src_dev" = "$dst_dev" ] && cp -cRp "$src" "$tmp" 2>/dev/null; then
      CLONE_METHOD="APFS cp -cR"
    else
      rm -rf "$tmp"
      cp -Rp "$src" "$tmp"
      CLONE_METHOD="copy"
    fi
  elif [ "$OS_NAME" = "Linux" ]; then
    if cp -a --reflink=auto "$src" "$tmp" 2>/dev/null; then
      CLONE_METHOD="copy (reflink=auto)"
    else
      rm -rf "$tmp"
      cp -a "$src" "$tmp"
      CLONE_METHOD="copy"
    fi
  else
    cp -Rp "$src" "$tmp"
    CLONE_METHOD="copy"
  fi
  if [ -n "$post_clean" ]; then
    "$post_clean" "$tmp"
  fi
  if [ -e "$dst" ] || [ -L "$dst" ]; then
    rm -rf "$tmp"
    ACTIVE_TMP=""
    return 1
  fi
  mv "$tmp" "$dst"
  ACTIVE_TMP=""
  return 0
}

clean_web_node_modules() {
  local dir="$1"
  rm -rf "$dir/.tmp" "$dir/.vite" "$dir/.cache" "$dir/.pebble-lock.sha256"
  local lock_hash=""
  lock_hash="$(hash_file_sha256 "$ROOT/web/package-lock.json" || true)"
  if [ -n "$lock_hash" ]; then
    printf '%s\n' "$lock_hash" > "$dir/.pebble-lock.sha256"
  fi
}

if [ -d "$ROOT/web/node_modules" ] || [ -L "$ROOT/web/node_modules" ]; then
  echo "worktree-bootstrap: web/node_modules already present, skipped."
elif [ ! -d "$MAIN_ROOT/web/node_modules" ]; then
  echo "worktree-bootstrap: main worktree has no web/node_modules, skipped."
elif [ ! -f "$MAIN_ROOT/web/node_modules/.package-lock.json" ]; then
  echo "worktree-bootstrap: main worktree web/node_modules/.package-lock.json missing, skipped (run 'cd web && npm ci')."
elif [ ! -f "$ROOT/web/package-lock.json" ] || [ ! -f "$MAIN_ROOT/web/package-lock.json" ] \
  || ! cmp -s "$ROOT/web/package-lock.json" "$MAIN_ROOT/web/package-lock.json"; then
  echo "worktree-bootstrap: web/package-lock.json differs from main worktree, skipped (run 'cd web && npm ci')."
elif ! npm_lock_matches_installed "$ROOT/web/package-lock.json" "$MAIN_ROOT/web/node_modules/.package-lock.json"; then
  echo "worktree-bootstrap: main worktree web/node_modules is out of sync with package-lock.json, skipped (run 'cd web && npm ci')."
else
  if clone_tree "$MAIN_ROOT/web/node_modules" "$ROOT/web/node_modules" clean_web_node_modules; then
    echo "worktree-bootstrap: web/node_modules cloned from main worktree ($CLONE_METHOD)."
  else
    echo "worktree-bootstrap: web/node_modules already present, skipped."
  fi
fi

if [ "$WEB_ONLY" = "1" ]; then
  exit 0
fi

for LOCAL_REL in "apps/apple/Config/Signing.local.xcconfig" "apps/android/local.properties"; do
  if [ -f "$ROOT/$LOCAL_REL" ] || [ -L "$ROOT/$LOCAL_REL" ]; then
    echo "worktree-bootstrap: $LOCAL_REL already present, skipped."
  elif [ -f "$MAIN_ROOT/$LOCAL_REL" ]; then
    mkdir -p "$(dirname "$ROOT/$LOCAL_REL")"
    cp -p "$MAIN_ROOT/$LOCAL_REL" "$ROOT/$LOCAL_REL"
    echo "worktree-bootstrap: $LOCAL_REL copied from main worktree."
  else
    echo "worktree-bootstrap: $LOCAL_REL not found in main worktree, skipped."
  fi
done

if [ "$WARM_XCODE" = "1" ]; then
  for rel in dist/macos-derived dist/ios-derived; do
    if [ -d "$ROOT/$rel" ] || [ -L "$ROOT/$rel" ]; then
      echo "worktree-bootstrap: $rel already present, skipped."
    elif [ -d "$MAIN_ROOT/$rel" ]; then
      if clone_tree "$MAIN_ROOT/$rel" "$ROOT/$rel"; then
        echo "worktree-bootstrap: $rel cloned from main worktree ($CLONE_METHOD)."
      else
        echo "worktree-bootstrap: $rel already present, skipped."
      fi
    else
      echo "worktree-bootstrap: $rel not found in main worktree, skipped."
    fi
  done
fi

if [ ! -d "$ROOT/../pebble-kit" ]; then
  KIT_OVERRIDE="${PEBBLE_KIT_DIR:-$MAIN_ROOT/../pebble-kit}"
  if [ -f "$ROOT/go.work" ] || [ -L "$ROOT/go.work" ]; then
    echo "worktree-bootstrap: go.work already present, skipped."
  elif [ -f "$KIT_OVERRIDE/go.mod" ]; then
    KIT_ABS="$(cd "$KIT_OVERRIDE" && pwd -P)"
    cat > "$ROOT/go.work" <<EOF
go $(awk '/^go /{print $2; exit}' "$ROOT/go.mod")

use .

replace github.com/jarvisluk/pebble-kit => $KIT_ABS
EOF
    echo "worktree-bootstrap: generated gitignored go.work pointing pebble-kit -> $KIT_ABS."
  else
    echo "worktree-bootstrap: ../pebble-kit missing and no PEBBLE_KIT_DIR found, skipped go.work."
  fi
fi

echo "worktree-bootstrap: shared build cache ready at $CACHE_ROOT."
