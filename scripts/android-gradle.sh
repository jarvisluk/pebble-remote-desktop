#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
ANDROID_DIR="$ROOT/apps/android"

usage() {
  cat <<'EOF'
Usage:
  scripts/android-gradle.sh [gradlew args...]
  scripts/android-gradle.sh --run-locked -- <command> [args...]

Host-serialized wrapper around apps/android/gradlew that prevents concurrent
Android Gradle/Kotlin builds across multiple worktrees from thrashing memory or
deadlocking on shared daemons.

Locking environment variables:
  PEBBLE_ANDROID_LOCK_FILE       Shared lock path (default: /tmp/pebble-android-gradle.lock)
  PEBBLE_ANDROID_LOCK_SLOTS      Max concurrent builds on host (default: 1)
  PEBBLE_ANDROID_LOCK_TIMEOUT    Lock wait timeout in seconds, 0 = wait forever (default: 1800)
  PEBBLE_ANDROID_LOCK_BACKEND    auto | flock | mkdir (default: auto)
  PEBBLE_NO_GRADLE_LOCK=1        Bypass host lock (debugging / standalone opt-out)

Local standalone override environment variables (also readable from apps/android/local.properties):
  PEBBLE_GRADLE_DAEMON               1/true -> --daemon, 0/false -> --no-daemon (prop: pebble.gradle.daemon)
  PEBBLE_KOTLIN_EXECUTION_STRATEGY   in-process | daemon (prop: pebble.kotlin.execution.strategy)
  PEBBLE_GRADLE_WORKERS              Max Gradle workers (prop: pebble.gradle.workers.max)
  PEBBLE_GRADLE_JVMARGS              Override org.gradle.jvmargs (prop: pebble.gradle.jvmargs)
  PEBBLE_GRADLE_NICE                 nice increment, 0 to disable (default: 0)
EOF
}

RUN_LOCKED_CMD=0
if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  usage
  exit 0
fi
if [ "${1:-}" = "--run-locked" ]; then
  RUN_LOCKED_CMD=1
  shift
  if [ "${1:-}" = "--" ]; then
    shift
  fi
  if [ "$#" -eq 0 ]; then
    echo "[android-gradle] ERROR: --run-locked requires a command" >&2
    exit 2
  fi
fi

# Read optional local.properties key (only keys prefixed with pebble.*).
read_local_prop() {
  local key="$1"
  local prop_file="$ANDROID_DIR/local.properties"
  [ -f "$prop_file" ] || return 0
  awk -v k="$key" '
    /^[[:space:]]*#/ || /^[[:space:]]*!/ || /^[[:space:]]*$/ { next }
    {
      idx = index($0, "=")
      if (idx == 0) next
      lhs = substr($0, 1, idx - 1)
      rhs = substr($0, idx + 1)
      gsub(/^[[:space:]]+|[[:space:]]+$/, "", lhs)
      if (lhs == k) {
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", rhs)
        val = rhs
      }
    }
    END { if (val != "") print val }
  ' "$prop_file"
}

LOCK_FILE="${PEBBLE_ANDROID_LOCK_FILE:-/tmp/pebble-android-gradle.lock}"
LOCK_SLOTS="${PEBBLE_ANDROID_LOCK_SLOTS:-$(read_local_prop pebble.android.lock.slots)}"
LOCK_SLOTS="${LOCK_SLOTS:-1}"
LOCK_TIMEOUT="${PEBBLE_ANDROID_LOCK_TIMEOUT:-1800}"
LOCK_BACKEND="${PEBBLE_ANDROID_LOCK_BACKEND:-auto}"

case "$LOCK_SLOTS" in
  ''|*[!0-9]*|0)
    echo "[android-gradle] ERROR: PEBBLE_ANDROID_LOCK_SLOTS must be a positive integer (got '$LOCK_SLOTS')" >&2
    exit 2
    ;;
esac
case "$LOCK_TIMEOUT" in
  ''|*[!0-9]*)
    echo "[android-gradle] ERROR: PEBBLE_ANDROID_LOCK_TIMEOUT must be a non-negative integer (got '$LOCK_TIMEOUT')" >&2
    exit 2
    ;;
esac

detect_flock_bin() {
  if command -v flock >/dev/null 2>&1; then
    command -v flock
    return 0
  fi
  local cand
  for cand in /opt/homebrew/opt/util-linux/bin/flock /usr/local/opt/util-linux/bin/flock; do
    if [ -x "$cand" ]; then
      printf '%s\n' "$cand"
      return 0
    fi
  done
  return 1
}

FLOCK_BIN=""
if [ "$LOCK_BACKEND" = "auto" ] || [ "$LOCK_BACKEND" = "flock" ]; then
  FLOCK_BIN="$(detect_flock_bin || true)"
  if [ "$LOCK_BACKEND" = "flock" ] && [ -z "$FLOCK_BIN" ]; then
    echo "[android-gradle] ERROR: PEBBLE_ANDROID_LOCK_BACKEND=flock requested but flock not found" >&2
    exit 2
  fi
fi

LOCK_MODE="none"
LOCK_HOLDER_FILE=""
LOCK_MKDIR_PATH=""
LOCK_WAIT_MS=0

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

metrics_emit_step() {
  [ "${#METRICS_CMD[@]}" -gt 0 ] || return 0
  local rc="$1" wall_ms="$2" load_end="$3" cache_hits="${4:-}" cache_misses="${5:-}"
  local status="fail"
  case "$rc" in
    0) status="pass" ;;
    124) status="timeout" ;;
    137|143) status="killed" ;;
  esac
  local -a extra=(--lock gradle-write --lock-wait-ms "$LOCK_WAIT_MS")
  [ -n "$RUN_LOAD1_START" ] && extra+=(--load1-start "$RUN_LOAD1_START")
  [ -n "$load_end" ] && extra+=(--load1-end "$load_end")
  [ -n "$cache_hits" ] && extra+=(--cache-hits "$cache_hits")
  [ -n "$cache_misses" ] && extra+=(--cache-misses "$cache_misses")
  [ -n "${PEBBLE_LOCK_STAT_FILE:-}" ] && extra+=(--lock-stat-file "$PEBBLE_LOCK_STAT_FILE")
  "${METRICS_CMD[@]}" emit --type step --run-id "$GRADLE_RUN_ID" \
    --repo pebble-remote-desktop --pipeline build --step android-gradle \
    --status "$status" --exit-code "$rc" --wall-ms "$wall_ms" \
    "${extra[@]}" >/dev/null 2>&1 &
}

GRADLE_RUN_ID="${PEBBLE_RUN_ID:-}"
if [ -z "$GRADLE_RUN_ID" ]; then
  GRADLE_RUN_ID="prd-$(date -u +%Y%m%dT%H%M%SZ)-$$-$(od -An -tx1 -N2 /dev/urandom 2>/dev/null | tr -d ' \n')"
fi
RUN_START_MS="$(metrics_ms_now)"
RUN_LOAD1_START="$(metrics_load1)"

cleanup_lock() {
  if [ -n "$LOCK_HOLDER_FILE" ] && [ -f "$LOCK_HOLDER_FILE" ]; then
    if grep -q "^pid=$$\$" "$LOCK_HOLDER_FILE" 2>/dev/null; then
      rm -f "$LOCK_HOLDER_FILE" 2>/dev/null || true
    fi
  fi
  if [ -n "$LOCK_MKDIR_PATH" ] && [ -d "$LOCK_MKDIR_PATH" ]; then
    if [ -f "$LOCK_MKDIR_PATH/pid" ] && [ "$(cat "$LOCK_MKDIR_PATH/pid" 2>/dev/null || true)" = "$$" ]; then
      rm -rf "$LOCK_MKDIR_PATH" 2>/dev/null || true
    fi
  fi
  if [ "$LOCK_MODE" = "flock" ]; then
    exec 9>&- 2>/dev/null || true
  fi
}
trap cleanup_lock EXIT INT TERM

write_holder_info() {
  local target="$1"
  shift
  local args_preview="$*"
  {
    printf 'pid=%s\n' "$$"
    printf 'repo=%s\n' "$ROOT"
    printf 'started=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    printf 'args=%s\n' "${args_preview:0:200}"
  } >"$target" 2>/dev/null || true
}

format_holder_info() {
  local target="$1"
  if [ -f "$target" ]; then
    tr '\n' ' ' <"$target" 2>/dev/null | sed 's/[[:space:]]*$//'
  else
    printf 'unknown'
  fi
}

slot_lock_file() {
  local slot="$1"
  if [ "$LOCK_SLOTS" -eq 1 ]; then
    printf '%s' "$LOCK_FILE"
  else
    printf '%s.slot-%s' "$LOCK_FILE" "$slot"
  fi
}

acquire_flock_lock() {
  mkdir -p "$(dirname "$LOCK_FILE")"
  if [ "$LOCK_SLOTS" -eq 1 ]; then
    local lf="$LOCK_FILE"
    exec 9>>"$lf"
    if ! "$FLOCK_BIN" -n 9; then
      echo "[android-gradle] waiting for host lock $lf (held by: $(format_holder_info "${lf}.holder"))" >&2
      if [ "$LOCK_TIMEOUT" -eq 0 ]; then
        "$FLOCK_BIN" 9
      elif ! "$FLOCK_BIN" -w "$LOCK_TIMEOUT" 9; then
        echo "[android-gradle] ERROR: timed out after ${LOCK_TIMEOUT}s waiting for $lf (held by: $(format_holder_info "${lf}.holder"))" >&2
        exit 124
      fi
    fi
    LOCK_MODE="flock"
    LOCK_HOLDER_FILE="${lf}.holder"
    write_holder_info "$LOCK_HOLDER_FILE" "$@"
    return 0
  fi

  local start_ts now_ts logged=0 slot lf
  start_ts="$(date +%s)"
  while true; do
    for slot in $(seq 1 "$LOCK_SLOTS"); do
      lf="$(slot_lock_file "$slot")"
      exec 9>>"$lf"
      if "$FLOCK_BIN" -n 9; then
        LOCK_MODE="flock"
        LOCK_HOLDER_FILE="${lf}.holder"
        write_holder_info "$LOCK_HOLDER_FILE" "$@"
        return 0
      fi
      exec 9>&-
    done
    if [ "$logged" -eq 0 ]; then
      echo "[android-gradle] all ${LOCK_SLOTS} host lock slots busy under $LOCK_FILE; waiting..." >&2
      logged=1
    fi
    if [ "$LOCK_TIMEOUT" -gt 0 ]; then
      now_ts="$(date +%s)"
      if [ $((now_ts - start_ts)) -ge "$LOCK_TIMEOUT" ]; then
        echo "[android-gradle] ERROR: timed out after ${LOCK_TIMEOUT}s waiting for a lock slot under $LOCK_FILE" >&2
        exit 124
      fi
    fi
    sleep 0.5
  done
}

dir_age_seconds() {
  local d="$1"
  local now mtime
  now="$(date +%s)"
  if [ "$(uname -s)" = "Darwin" ]; then
    mtime="$(stat -f '%m' "$d" 2>/dev/null || echo "$now")"
  else
    mtime="$(stat -c '%Y' "$d" 2>/dev/null || echo "$now")"
  fi
  echo $((now - mtime))
}

acquire_mkdir_lock() {
  mkdir -p "$(dirname "$LOCK_FILE")"
  local start_ts now_ts logged=0 slot ld holder age
  start_ts="$(date +%s)"
  while true; do
    for slot in $(seq 1 "$LOCK_SLOTS"); do
      ld="$(slot_lock_file "$slot").d"
      if mkdir "$ld" 2>/dev/null; then
        printf '%s\n' "$$" >"$ld/pid" 2>/dev/null || true
        LOCK_MODE="mkdir"
        LOCK_MKDIR_PATH="$ld"
        LOCK_HOLDER_FILE="$ld/holder"
        write_holder_info "$LOCK_HOLDER_FILE" "$@"
        return 0
      fi
      # Reclaim stale lock directory if holder PID is no longer alive.
      if [ -f "$ld/pid" ]; then
        holder="$(cat "$ld/pid" 2>/dev/null || true)"
        if [ -n "$holder" ] && ! kill -0 "$holder" 2>/dev/null; then
          rm -rf "$ld" 2>/dev/null || true
          continue
        fi
      else
        age="$(dir_age_seconds "$ld")"
        if [ "$age" -ge 5 ]; then
          rm -rf "$ld" 2>/dev/null || true
          continue
        fi
      fi
    done
    if [ "$logged" -eq 0 ]; then
      local first_ld
      first_ld="$(slot_lock_file 1).d"
      echo "[android-gradle] waiting for mkdir lock $first_ld (held by: $(format_holder_info "$first_ld/holder"))" >&2
      logged=1
    fi
    if [ "$LOCK_TIMEOUT" -gt 0 ]; then
      now_ts="$(date +%s)"
      if [ $((now_ts - start_ts)) -ge "$LOCK_TIMEOUT" ]; then
        echo "[android-gradle] ERROR: timed out after ${LOCK_TIMEOUT}s waiting for mkdir lock under $LOCK_FILE" >&2
        exit 124
      fi
    fi
    sleep 0.5
  done
}

if [ "${PEBBLE_NO_GRADLE_LOCK:-0}" != "1" ] && [ "${PEBBLE_ANDROID_LOCK_HELD_PATH:-}" != "$LOCK_FILE" ]; then
  lock_t0="$(metrics_ms_now)"
  if [ -n "$FLOCK_BIN" ] && [ "$LOCK_BACKEND" != "mkdir" ]; then
    acquire_flock_lock "$@"
  else
    acquire_mkdir_lock "$@"
  fi
  lock_t1="$(metrics_ms_now)"
  LOCK_WAIT_MS=$(( lock_t1 - lock_t0 ))
  [ "$LOCK_WAIT_MS" -lt 0 ] && LOCK_WAIT_MS=0
  export PEBBLE_ANDROID_LOCK_HELD_PATH="$LOCK_FILE"
fi

if [ "$RUN_LOCKED_CMD" -eq 1 ]; then
  if [ "$LOCK_MODE" = "flock" ]; then
    "$@" 9>&-
  else
    "$@"
  fi
  exit $?
fi

# Auto-detect JAVA_HOME if unset or invalid.
if [ -z "${JAVA_HOME:-}" ] || [ ! -x "${JAVA_HOME}/bin/java" ]; then
  java_cand=""
  for cand in \
    "$HOME"/Applications/temurin-21*.jdk/Contents/Home \
    /Volumes/WD_BLACK/Applications/temurin-21*.jdk/Contents/Home \
    /opt/homebrew/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home \
    /usr/lib/jvm/java-21-openjdk* \
    /usr/lib/jvm/temurin-21-jdk* \
    "$HOME"/Applications/temurin-*.jdk/Contents/Home \
    /Volumes/WD_BLACK/Applications/temurin-*.jdk/Contents/Home \
    "/Applications/Android Studio.app/Contents/jbr/Contents/Home" \
    /opt/homebrew/opt/openjdk*/libexec/openjdk.jdk/Contents/Home \
    /Library/Java/JavaVirtualMachines/*/Contents/Home \
    /usr/lib/jvm/default-java; do
    if [ -x "$cand/bin/java" ]; then
      java_cand="$cand"
      break
    fi
  done
  if [ -z "$java_cand" ] && [ -x /usr/libexec/java_home ]; then
    java_cand="$(/usr/libexec/java_home 2>/dev/null || true)"
  fi
  if [ -n "$java_cand" ] && [ -x "$java_cand/bin/java" ]; then
    export JAVA_HOME="$java_cand"
  fi
fi
if [ -n "${JAVA_HOME:-}" ] && [ -d "${JAVA_HOME}/bin" ]; then
  case ":${PATH}:" in
    *":${JAVA_HOME}/bin:"*) ;;
    *) export PATH="${JAVA_HOME}/bin:${PATH}" ;;
  esac
fi

# Auto-detect ANDROID_HOME / ANDROID_SDK_ROOT if unset or invalid.
ANDROID_SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
if [ -z "$ANDROID_SDK" ] || [ ! -d "$ANDROID_SDK" ]; then
  for cand in \
    "/Volumes/WD_BLACK/dev/android-sdk" \
    "$HOME/Library/Android/sdk" \
    "/opt/homebrew/share/android-commandlinetools" \
    "$HOME/Android/Sdk" \
    "/usr/local/lib/android/sdk" \
    "/opt/android-sdk"; do
    if [ -d "$cand" ]; then
      ANDROID_SDK="$cand"
      break
    fi
  done
fi
if [ -n "$ANDROID_SDK" ] && [ -d "$ANDROID_SDK" ]; then
  export ANDROID_HOME="$ANDROID_SDK"
  export ANDROID_SDK_ROOT="$ANDROID_SDK"
fi

# Optional standalone dev overrides (env vars take precedence over apps/android/local.properties).
OVERRIDE_ARGS=()
OPT_DAEMON="${PEBBLE_GRADLE_DAEMON:-$(read_local_prop pebble.gradle.daemon)}"
case "$OPT_DAEMON" in
  1|true|TRUE|yes) OVERRIDE_ARGS+=(--daemon) ;;
  0|false|FALSE|no) OVERRIDE_ARGS+=(--no-daemon) ;;
  "") ;;
  *)
    echo "[android-gradle] ERROR: invalid PEBBLE_GRADLE_DAEMON value '$OPT_DAEMON'" >&2
    exit 2
    ;;
esac

OPT_KOTLIN_STRATEGY="${PEBBLE_KOTLIN_EXECUTION_STRATEGY:-$(read_local_prop pebble.kotlin.execution.strategy)}"
if [ -n "$OPT_KOTLIN_STRATEGY" ]; then
  OVERRIDE_ARGS+=("-Pkotlin.compiler.execution.strategy=$OPT_KOTLIN_STRATEGY")
fi

OPT_WORKERS="${PEBBLE_GRADLE_WORKERS:-$(read_local_prop pebble.gradle.workers.max)}"
if [ -n "$OPT_WORKERS" ]; then
  OVERRIDE_ARGS+=("--max-workers=$OPT_WORKERS")
fi

OPT_JVMARGS="${PEBBLE_GRADLE_JVMARGS:-$(read_local_prop pebble.gradle.jvmargs)}"
if [ -n "$OPT_JVMARGS" ]; then
  OVERRIDE_ARGS+=("-Dorg.gradle.jvmargs=$OPT_JVMARGS")
fi

GRADLE_NICE="${PEBBLE_GRADLE_NICE:-0}"
cd "$ANDROID_DIR"
gradle_cmd=(./gradlew ${OVERRIDE_ARGS[@]+"${OVERRIDE_ARGS[@]}"} "$@")
if [ "$GRADLE_NICE" != "0" ] && command -v nice >/dev/null 2>&1; then
  gradle_cmd=(nice -n "$GRADLE_NICE" "${gradle_cmd[@]}")
fi

gradle_rc=0
cache_hits=""
cache_misses=""
if [ "${#METRICS_CMD[@]}" -gt 0 ]; then
  gradle_log="$(mktemp "${TMPDIR:-/tmp}/pebble-gradle.XXXXXX")"
  set +e
  if [ "$LOCK_MODE" = "flock" ]; then
    "${gradle_cmd[@]}" 9>&- 2>&1 | tee "$gradle_log"
  else
    "${gradle_cmd[@]}" 2>&1 | tee "$gradle_log"
  fi
  gradle_rc="${PIPESTATUS[0]}"
  set -e
  cache_hits="$(grep -cE '^> Task .* (FROM-CACHE|UP-TO-DATE)$' "$gradle_log" 2>/dev/null || true)"
  task_total="$(grep -cE '^> Task ' "$gradle_log" 2>/dev/null || true)"
  cache_hits="${cache_hits:-0}"
  task_total="${task_total:-0}"
  if [ "$task_total" -gt 0 ]; then
    cache_misses=$(( task_total - cache_hits ))
    [ "$cache_misses" -lt 0 ] && cache_misses=0
  else
    cache_hits=""
    cache_misses=""
  fi
  rm -f "$gradle_log"
else
  set +e
  if [ "$LOCK_MODE" = "flock" ]; then
    "${gradle_cmd[@]}" 9>&-
  else
    "${gradle_cmd[@]}"
  fi
  gradle_rc=$?
  set -e
fi
end_ms="$(metrics_ms_now)"
wall_ms=$(( end_ms - RUN_START_MS ))
[ "$wall_ms" -lt 0 ] && wall_ms=0
metrics_emit_step "$gradle_rc" "$wall_ms" "$(metrics_load1)" "$cache_hits" "$cache_misses"
exit "$gradle_rc"
