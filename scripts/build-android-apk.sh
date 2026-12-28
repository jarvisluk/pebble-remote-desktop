#!/usr/bin/env bash
set -euo pipefail

MODE="${1:-debug}"
case "$MODE" in
  debug)
    GRADLE_TASK=":app:assembleDebug"
    APK_SUBDIR="debug"
    OUT_APK_NAME="PebbleRemoteDesktop-debug.apk"
    ;;
  fast|fastRelease|fast-release)
    MODE="fastRelease"
    GRADLE_TASK=":app:assembleFastRelease"
    APK_SUBDIR="fastRelease"
    OUT_APK_NAME="PebbleRemoteDesktop-fastRelease.apk"
    PEBBLE_ABIS="${PEBBLE_ABIS:-arm64-v8a}"
    ;;
  release)
    GRADLE_TASK=":app:assembleRelease"
    APK_SUBDIR="release"
    OUT_APK_NAME="PebbleRemoteDesktop-release.apk"
    ;;
  -h|--help)
    cat <<'EOF'
Usage: scripts/build-android-apk.sh [debug|fastRelease|fast|release]

Builds PebbleRemoteDesktop Android APK with:
  - Auto-detected JAVA_HOME and ANDROID_HOME
  - L1 stat-fingerprint warm no-op skip (<100ms when unchanged)
  - L2 cross-worktree content-addressed APFS clonefile cache
  - Shared local Gradle build cache + configuration cache

Environment variables:
  PEBBLE_ABIS       Comma-separated ABI filter (default: arm64-v8a for fastRelease)
  FORCE_REBUILD=1   Bypass L1/L2 APK cache and force Gradle execution
  GRADLE_NO_DAEMON=1 Pass --no-daemon to Gradle (auto-enabled when CI=true)
EOF
    exit 0
    ;;
  *)
    echo "build-android-apk: unknown mode '$MODE' (expected: debug, fastRelease, fast, release)" >&2
    exit 1
    ;;
esac

ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
ANDROID_DIR="$ROOT/apps/android"
DIST_DIR="$ROOT/dist"
OUT_APK="$DIST_DIR/$OUT_APK_NAME"
STAMP_FILE="$DIST_DIR/.stamps/android-${MODE}.stamp"
KEY_FILE="$DIST_DIR/.stamps/android-${MODE}.key"

detect_java_home() {
  if [ -n "${JAVA_HOME:-}" ] && [ -x "${JAVA_HOME}/bin/java" ]; then
    printf '%s\n' "$JAVA_HOME"
    return 0
  fi
  local cand
  for cand in \
    /Volumes/WD_BLACK/Applications/temurin-*.jdk/Contents/Home \
    "/Applications/Android Studio.app/Contents/jbr/Contents/Home" \
    "$HOME"/Library/Java/JavaVirtualMachines/*/Contents/Home \
    /Library/Java/JavaVirtualMachines/*/Contents/Home \
    /opt/homebrew/opt/openjdk*/libexec/openjdk.jdk/Contents/Home; do
    if [ -x "$cand/bin/java" ]; then
      printf '%s\n' "$cand"
      return 0
    fi
  done
  if [ -x /usr/libexec/java_home ]; then
    cand="$(/usr/libexec/java_home 2>/dev/null || true)"
    if [ -n "$cand" ] && [ -x "$cand/bin/java" ]; then
      printf '%s\n' "$cand"
      return 0
    fi
  fi
  return 1
}

detect_android_sdk() {
  local cand
  for cand in "${ANDROID_HOME:-}" "${ANDROID_SDK_ROOT:-}" "/Volumes/WD_BLACK/dev/android-sdk" "$HOME/Library/Android/sdk"; do
    if [ -n "$cand" ] && [ -d "$cand" ]; then
      printf '%s\n' "$cand"
      return 0
    fi
  done
  return 1
}

JAVA_HOME_FOUND="$(detect_java_home || true)"
ANDROID_SDK_FOUND="$(detect_android_sdk || true)"

# --- L1 stat-fingerprint fastpath + L2 cross-worktree content-addressed cache ---
run_cache_helper() {
  local action="$1"
  python3 - "$action" "$ROOT" "$MODE" "$OUT_APK" "$STAMP_FILE" "$KEY_FILE" "${PEBBLE_ABIS:-}" "${JAVA_HOME_FOUND:-}" <<'PY'
import hashlib, json, os, random, shutil, subprocess, sys
from pathlib import Path

action, root_s, mode, out_s, stamp_s, key_s, abis, java_home = sys.argv[1:9]
root = Path(root_s)
out_path = Path(out_s)
stamp_path = Path(stamp_s)
key_path = Path(key_s)

if action == "fetch" and (os.environ.get("FORCE_REBUILD") == "1" or os.environ.get("PEBBLE_NO_BUILD_CACHE") == "1"):
    sys.exit(1)
if action == "store" and os.environ.get("PEBBLE_NO_BUILD_CACHE") == "1":
    sys.exit(0)

INPUT_PATHS = [
    "apps/android/app/src",
    "apps/android/app/build.gradle.kts",
    "apps/android/app/proguard-rules.pro",
    "apps/android/build.gradle.kts",
    "apps/android/settings.gradle.kts",
    "apps/android/gradle.properties",
    "apps/android/gradle/libs.versions.toml",
    "apps/android/gradle/wrapper/gradle-wrapper.properties",
    "apps/android/version.properties",
]
SKIP_DIRS = frozenset({".git", "build", ".gradle", ".DS_Store"})

def cache_root() -> Path:
    env = os.environ.get("PEBBLE_BUILD_CACHE_DIR", "").strip()
    if env:
        return Path(env)
    xdg = os.environ.get("XDG_CACHE_HOME", "").strip()
    base = Path(xdg) if xdg else Path.home() / ".cache"
    return base / "pebble-remote-desktop-build"

def signing_salt() -> str:
    ks = os.environ.get("PEBBLE_KEYSTORE_PATH", "").strip()
    if not ks:
        return "sign=debug"
    try:
        st = os.stat(ks)
        return f"sign=custom:{ks}:{st.st_size}:{st.st_mtime_ns}:{os.environ.get('PEBBLE_KEY_ALIAS','')}"
    except OSError:
        return f"sign=custom:{ks}"

def java_salt() -> str:
    if not java_home:
        return "java=none"
    jb = os.path.join(java_home, "bin", "java")
    try:
        st = os.stat(jb)
        return f"java={java_home}:{st.st_ino}:{st.st_size}:{st.st_mtime_ns}"
    except OSError:
        return f"java={java_home}"

def compute_l1_fp() -> str:
    h = hashlib.blake2b(digest_size=20)
    h.update(f"V:1|MODE:{mode}|ABIS:{abis}|{signing_salt()}|{java_salt()}\n".encode())
    for rel in INPUT_PATHS:
        target = root / rel
        try:
            st = os.lstat(target)
        except OSError:
            h.update(f"M:{rel}\n".encode())
            continue
        if (st.st_mode & 0o170000) != 0o040000:
            h.update(f"F:{rel}:{st.st_ino}:{st.st_size}:{st.st_mtime_ns}\n".encode())
            continue
        stack = [(str(target), rel)]
        while stack:
            cur_dir, cur_rel = stack.pop()
            try:
                with os.scandir(cur_dir) as it:
                    entries = sorted(it, key=lambda e: e.name)
            except OSError:
                continue
            subdirs = []
            for e in entries:
                if e.name in SKIP_DIRS:
                    continue
                r = f"{cur_rel}/{e.name}"
                try:
                    est = e.stat(follow_symlinks=False)
                except OSError:
                    continue
                if (est.st_mode & 0o170000) == 0o040000:
                    subdirs.append((e.path, r))
                else:
                    h.update(f"F:{r}:{est.st_ino}:{est.st_size}:{est.st_mtime_ns}\n".encode())
            for item in reversed(subdirs):
                stack.append(item)
    return h.hexdigest()

def compute_l2_key() -> str:
    h = hashlib.sha256()
    h.update(f"NS:android-{mode}|ABIS:{abis}|{signing_salt()}\n".encode())
    for rel in INPUT_PATHS:
        target = root / rel
        if not target.exists():
            h.update(f"M:{rel}\n".encode())
            continue
        if target.is_file():
            fh = hashlib.sha256(target.read_bytes()).hexdigest()
            h.update(f"F:{rel}:{fh}\n".encode())
            continue
        for dp, dns, fns in os.walk(target):
            dns[:] = sorted(d for d in dns if d not in SKIP_DIRS)
            for fn in sorted(fns):
                if fn in SKIP_DIRS:
                    continue
                p = Path(dp) / fn
                rp = p.relative_to(root).as_posix()
                fh = hashlib.sha256(p.read_bytes()).hexdigest()
                h.update(f"F:{rp}:{fh}\n".encode())
    return h.hexdigest()

def file_stat(p: Path):
    try:
        st = os.stat(p)
        return {"ino": st.st_ino, "size": st.st_size, "mtime_ns": st.st_mtime_ns}
    except OSError:
        return None

def clone_file(src: Path, dst: Path) -> str:
    dst.parent.mkdir(parents=True, exist_ok=True)
    tmp = dst.parent / f".{dst.name}.tmp.{os.getpid()}.{random.randint(100000,999999)}"
    method = "copy"
    try:
        if sys.platform == "darwin" and os.stat(src).st_dev == os.stat(dst.parent).st_dev:
            try:
                import ctypes
                lib = ctypes.CDLL("/usr/lib/libSystem.B.dylib")
                lib.clonefile.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_uint32]
                lib.clonefile.restype = ctypes.c_int
                if lib.clonefile(os.fsencode(src), os.fsencode(tmp), 0) == 0:
                    method = "APFS clonefile"
                else:
                    shutil.copy2(src, tmp)
            except Exception:
                shutil.copy2(src, tmp)
        else:
            shutil.copy2(src, tmp)
        os.replace(tmp, dst)
        return method
    except Exception:
        tmp.unlink(missing_ok=True)
        raise

def write_stamp(key: str, l1_fp: str):
    st = file_stat(out_path)
    if not st:
        return
    stamp_path.parent.mkdir(parents=True, exist_ok=True)
    tmp = stamp_path.parent / f".{stamp_path.name}.tmp.{os.getpid()}"
    tmp.write_text(json.dumps({"v": 1, "key": key, "l1_fp": l1_fp, "stat": st}) + "\n", encoding="utf-8")
    os.replace(tmp, stamp_path)

if action == "fetch":
    l1_fp = compute_l1_fp()
    if stamp_path.is_file():
        try:
            data = json.loads(stamp_path.read_text(encoding="utf-8"))
            if data.get("v") == 1 and data.get("l1_fp") == l1_fp and file_stat(out_path) == data.get("stat"):
                print(f"android-{mode}: up-to-date (L1 fastpath, {str(data.get('key',''))[:12]})")
                sys.exit(0)
        except Exception:
            pass
    key = compute_l2_key()
    if stamp_path.is_file():
        try:
            data = json.loads(stamp_path.read_text(encoding="utf-8"))
            if data.get("key") == key and file_stat(out_path) == data.get("stat"):
                write_stamp(key, l1_fp)
                print(f"android-{mode}: up-to-date ({key[:12]})")
                sys.exit(0)
        except Exception:
            pass
    cached = cache_root() / f"android-{mode}" / key / "app.apk"
    if cached.is_file():
        method = clone_file(cached, out_path)
        write_stamp(key, l1_fp)
        try:
            os.utime(cached.parent, None)
        except OSError:
            pass
        print(f"android-{mode}: restored from shared cache ({key[:12]}, {method})")
        sys.exit(0)
    key_path.parent.mkdir(parents=True, exist_ok=True)
    key_path.write_text(f"{key}\n{l1_fp}\n", encoding="utf-8")
    sys.exit(1)

if action == "store":
    if not out_path.is_file():
        sys.exit(0)
    key = ""
    l1_fp = ""
    if key_path.is_file():
        lines = [ln.strip() for ln in key_path.read_text(encoding="utf-8").splitlines() if ln.strip()]
        if len(lines) >= 1:
            key = lines[0]
        if len(lines) >= 2:
            l1_fp = lines[1]
    if not key:
        key = compute_l2_key()
    if not l1_fp:
        l1_fp = compute_l1_fp()
    write_stamp(key, l1_fp)
    ns_dir = cache_root() / f"android-{mode}"
    entry_dir = ns_dir / key
    entry_dir.mkdir(parents=True, exist_ok=True)
    clone_file(out_path, entry_dir / "app.apk")
    # LRU prune to 6 entries
    entries = []
    for p in ns_dir.iterdir():
        if p.name.startswith("."):
            continue
        try:
            entries.append((p.stat().st_mtime, p))
        except OSError:
            continue
    entries.sort(reverse=True)
    for _, old in entries[6:]:
        shutil.rmtree(old, ignore_errors=True)
    sys.exit(0)
PY
}

if run_cache_helper fetch; then
  exit 0
fi

if [ -z "$JAVA_HOME_FOUND" ]; then
  echo "ERROR: No JDK found. Set JAVA_HOME or install Temurin / Android Studio JBR." >&2
  exit 1
fi
export JAVA_HOME="$JAVA_HOME_FOUND"
export PATH="$JAVA_HOME/bin:$PATH"

if [ -n "$ANDROID_SDK_FOUND" ]; then
  export ANDROID_HOME="$ANDROID_SDK_FOUND"
  export ANDROID_SDK_ROOT="$ANDROID_SDK_FOUND"
fi

GRADLE_FLAGS=(--build-cache --parallel --configuration-cache)
if [ "${GRADLE_NO_DAEMON:-0}" = "1" ] || [ "${CI:-false}" = "true" ]; then
  GRADLE_FLAGS+=(--no-daemon)
fi
if [ -n "${PEBBLE_ABIS:-}" ]; then
  GRADLE_FLAGS+=("-PpebbleAbis=${PEBBLE_ABIS}")
fi

echo "Building Android APK (mode=$MODE, task=$GRADLE_TASK, JAVA_HOME=$JAVA_HOME)..."
"$ROOT/scripts/android-gradle.sh" "$GRADLE_TASK" "${GRADLE_FLAGS[@]}"

APK_SRC="$(find "$ANDROID_DIR/app/build/outputs/apk/$APK_SUBDIR" -maxdepth 1 -name '*.apk' -print -quit)"
if [ -z "$APK_SRC" ] || [ ! -f "$APK_SRC" ]; then
  echo "ERROR: built APK not found under $ANDROID_DIR/app/build/outputs/apk/$APK_SUBDIR" >&2
  exit 1
fi

mkdir -p "$DIST_DIR"
if [ "$(uname -s)" = "Darwin" ] && cp -c "$APK_SRC" "$OUT_APK" 2>/dev/null; then
  :
else
  cp "$APK_SRC" "$OUT_APK"
fi

run_cache_helper store
echo "Built Android APK: $OUT_APK"
