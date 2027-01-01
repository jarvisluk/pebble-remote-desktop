#!/usr/bin/env bash
# Path-aware fast local pre-push verification for pebble-remote-desktop.
# Environment knobs:
#   SKIP_PRE_PUSH=1       Bypass all checks in emergencies.
#   PEBBLE_FULL_PREPUSH=1 Run full local suite (alias: PRE_PUSH_FULL=1): Go -race ./..., cross-compile, xcodebuild, Android tests, Web browser audit.
set -euo pipefail

if [[ "${SKIP_PRE_PUSH:-0}" == "1" ]]; then
  echo "[pre-push] SKIP_PRE_PUSH=1 set; skipping local verification."
  exit 0
fi

FULL_PREPUSH=0
if [[ "${PEBBLE_FULL_PREPUSH:-0}" == "1" || "${PRE_PUSH_FULL:-0}" == "1" ]]; then
  FULL_PREPUSH=1
fi

export PATH="$HOME/.local/bin:$HOME/.cargo/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"
ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"
# Git hooks invoked from worktrees export GIT_DIR/GIT_WORK_TREE/etc., which break
# nested git commands (sibling repo checks and temp-repo unit tests).
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_COMMON_DIR

resolve_pebble_kit_dir() {
  if [[ -e "$ROOT/../pebble-kit/.git" ]]; then
    printf '%s\n' "$ROOT/../pebble-kit"
    return 0
  fi
  local common_dir parent_dir
  common_dir="$(git rev-parse --git-common-dir 2>/dev/null || true)"
  if [[ -n "$common_dir" ]]; then
    parent_dir="$(cd "$common_dir/../.." 2>/dev/null && pwd || true)"
    if [[ -n "$parent_dir" && -e "$parent_dir/pebble-kit/.git" ]]; then
      printf '%s\n' "$parent_dir/pebble-kit"
      return 0
    fi
  fi
  return 1
}

# 1. Guard against sibling pebble-kit having unpushed commits or dirty tracked edits
#    (CI clones pebble-kit origin/main as ../pebble-kit, so local-only kit edits will break CI).
#    Unset GIT_DIR/GIT_WORK_TREE/GIT_COMMON_DIR because git hooks export them for worktrees.
kit_git() {
  env -u GIT_DIR -u GIT_WORK_TREE -u GIT_COMMON_DIR git -C "$KIT_DIR" "$@"
}

KIT_DIR="$(resolve_pebble_kit_dir || true)"
kit_local_link=0
if [[ -f "$ROOT/go.work" ]] || grep -Eq '^[[:space:]]*replace[[:space:]]+.*github\.com/jarvisluk/pebble-kit' "$ROOT/go.mod"; then
  kit_local_link=1
fi
if [[ -n "$KIT_DIR" ]]; then
  kit_ahead="$(kit_git rev-list --count origin/main..HEAD 2>/dev/null || echo 0)"
  if [[ "$kit_ahead" -gt 0 ]]; then
    if [[ "$kit_local_link" -eq 1 ]]; then
      echo "[pre-push] ERROR: $KIT_DIR is $kit_ahead commit(s) ahead of origin/main and local replace/go.work is active. Push pebble-kit first so CI sees the same code!" >&2
      exit 1
    else
      echo "[pre-push] WARNING: $KIT_DIR is $kit_ahead commit(s) ahead of origin/main, but go.mod does not enable local replace or go.work; continuing push." >&2
    fi
  fi
  if ! kit_git diff --quiet 2>/dev/null; then
    echo "[pre-push] WARNING: $KIT_DIR has uncommitted local edits; make sure this push does not depend on them." >&2
  fi
fi

kit_sha="$(awk '/github\.com\/jarvisluk\/pebble-kit[[:space:]]+v/{print $2}' go.mod | head -n1 | awk -F- '{print $NF}')"
if [[ -n "$kit_sha" && "${#kit_sha}" -ge 12 && -n "$KIT_DIR" ]]; then
  if ! kit_git merge-base --is-ancestor "$kit_sha" origin/main 2>/dev/null; then
    kit_git fetch origin main --quiet 2>/dev/null || true
    if ! kit_git merge-base --is-ancestor "$kit_sha" origin/main 2>/dev/null; then
      echo "[pre-push] ERROR: go.mod pins pebble-kit commit '$kit_sha' which is not on pebble-kit origin/main. Push pebble-kit first!" >&2
      exit 1
    fi
  fi
fi

if [[ -n "$KIT_DIR" && -x "$KIT_DIR/scripts/bump-consumers-gomod.sh" ]]; then
  if ! BOTHUB_ROOT="/nonexistent-skip-bothub" PRD_ROOT="$ROOT" bash "$KIT_DIR/scripts/bump-consumers-gomod.sh" --check --ref origin/main; then
    if [[ "${PEBBLE_STRICT_KIT_PIN:-0}" == "1" ]]; then
      echo "[pre-push] ERROR: go.mod pebble-kit pin lags behind origin/main (PEBBLE_STRICT_KIT_PIN=1)." >&2
      exit 1
    fi
    echo "[pre-push] WARNING: go.mod pebble-kit pin lags behind origin/main. Run $KIT_DIR/scripts/bump-consumers-gomod.sh to update." >&2
  fi
fi

changed_files=""
if [[ ! -t 0 ]]; then
  while read -r local_ref local_sha remote_ref remote_sha; do
    [[ -z "${local_ref:-}" ]] && continue
    [[ "$local_sha" =~ ^0+$ ]] && continue
    if [[ "$remote_sha" =~ ^0+$ ]]; then
      base="$(git merge-base origin/main "$local_sha" 2>/dev/null || git rev-parse "${local_sha}~1" 2>/dev/null || true)"
    else
      base="$remote_sha"
    fi
    if [[ -n "$base" ]]; then
      diff_out="$(git diff --name-only "$base...$local_sha" 2>/dev/null || true)"
      changed_files+=$'\n'"$diff_out"
    fi
  done
fi

if [[ -z "${changed_files//[$'\n\r ']/}" ]]; then
  changed_files="$(git diff --name-only origin/main...HEAD 2>/dev/null || git diff --name-only HEAD~1...HEAD 2>/dev/null || true)"
fi

changed_files="$(printf '%s\n' "$changed_files" | sed '/^$/d' | sort -u)"
if [[ -z "$changed_files" ]]; then
  echo "[pre-push] pebble-remote-desktop: no changed files to verify."
  exit 0
fi

has_match() {
  printf '%s\n' "$changed_files" | grep -qE "$1"
}

resolve_pil_python() {
  local cand
  for cand in python3 /usr/bin/python3 /opt/homebrew/bin/python3; do
    if command -v "$cand" >/dev/null 2>&1 && "$cand" -c "import PIL" >/dev/null 2>&1; then
      printf '%s\n' "$cand"
      return 0
    fi
  done
  return 1
}

echo "[pre-push] pebble-remote-desktop: verifying changed paths..."

if has_match '^(version\.json|CHANGELOG\.md|scripts/|icons/|Makefile$|apps/apple/Config/Version\.xcconfig$|apps/android/version\.properties$|cmd/pebble-remote-desktop-wails/assets/|web/public/favicon\.ico$|\.github/workflows/ci\.yml$)'; then
  echo "[pre-push] -> version, syso, icons & script tests"
  python3 scripts/version.py check
  pil_py="$(resolve_pil_python || true)"
  if [[ -n "$pil_py" ]]; then
    "$pil_py" scripts/generate-win-syso.py --check
  else
    echo "[pre-push] -> skipping generate-win-syso.py --check (Pillow/PIL not installed)"
  fi
  cmp -s cmd/pebble-remote-desktop-wails/assets/app_icon.ico web/public/favicon.ico
  python3 scripts/sync_icons.py --check
  python3 -m unittest discover -s scripts -p 'test_*.py'
fi

guard_pkgs=()
if has_match '^(apps/apple/|apps/android/|web/|internal/nativecheck/|Makefile$|\.github/workflows/ci\.yml$)'; then
  guard_pkgs+=("./internal/nativecheck")
fi
if has_match '^(apps/apple/|apps/android/|web/|i18n/|internal/i18ncheck/|Makefile$|\.github/workflows/ci\.yml$)'; then
  guard_pkgs+=("./internal/i18ncheck")
fi
if has_match '^(web/|internal/webcheck/|Makefile$|\.github/workflows/ci\.yml$)'; then
  guard_pkgs+=("./internal/webcheck")
fi
if (( ${#guard_pkgs[@]} > 0 )); then
  echo "[pre-push] -> static guards (${guard_pkgs[*]})"
  go test "${guard_pkgs[@]}"
fi

ui_race_ran=0
if has_match '(\.go$|^go\.mod$|^go\.sum$|^internal/archcheck/)'; then
  echo "[pre-push] -> arch check + go vet + changed package tests"
  make check-arch
  go_test_timeout="${PRE_PUSH_GO_TEST_TIMEOUT:-120s}"
  go_count_flag=()
  if [[ "${PRE_PUSH_NO_CACHE:-0}" == "1" ]]; then
    go_count_flag=(-count=1)
  fi
  if [[ "$FULL_PREPUSH" == "1" ]]; then
    go_test_timeout="${PRE_PUSH_GO_TEST_TIMEOUT:-180s}"
    go vet ./...
    go test -race ${go_count_flag[@]+"${go_count_flag[@]}"} -timeout="$go_test_timeout" ./...
    ui_race_ran=1
  elif has_match '(^go\.mod$|^go\.sum$|^internal/archcheck/)'; then
    go vet ./...
    go test -short ${go_count_flag[@]+"${go_count_flag[@]}"} -timeout="$go_test_timeout" ./...
  else
    go_pkgs="$(printf '%s\n' "$changed_files" | grep -E '\.go$' | xargs -n1 dirname 2>/dev/null | sort -u | awk '{print "./"$0}' || true)"
    if [[ -n "$go_pkgs" ]]; then
      # shellcheck disable=SC2086
      go vet $go_pkgs
      # Fast diff-aware -short tests locally (-race runs in CI verify-go; set PEBBLE_FULL_PREPUSH=1 for local -race ./...).
      # shellcheck disable=SC2086
      go test -short ${go_count_flag[@]+"${go_count_flag[@]}"} -timeout="$go_test_timeout" $go_pkgs
    fi
  fi

  # Windows/Wails cross-compile is covered by CI verify-go.
  if [[ "$FULL_PREPUSH" == "1" ]]; then
    echo "[pre-push] -> Windows/Wails cross-compile (parallel)"
    (CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet -tags wails ./cmd/pebble-remote-desktop-wails) &
    P_VET=$!
    (CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags wails -o /dev/null ./cmd/pebble-remote-desktop-wails) &
    P_WAILS=$!
    (CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/pebble-remote-desktop) &
    P_DESK=$!
    wait "$P_VET" && wait "$P_WAILS" && wait "$P_DESK"
  else
    echo "[pre-push] -> skipping Windows/Wails cross-compile (covered by CI verify-go; set PEBBLE_FULL_PREPUSH=1 to run locally)"
  fi
fi

if printf '%s\n' "$changed_files" | grep -E '^apps/apple/' | grep -vqE '\.(md|txt)$|/\.gitignore$'; then
  if [[ "$FULL_PREPUSH" != "1" ]]; then
    echo "[pre-push] -> skipping Xcode build (covered by CI verify-apple; set PEBBLE_FULL_PREPUSH=1 to run locally)"
  elif [[ "$(uname -s)" != "Darwin" ]]; then
    echo "[pre-push] -> skipping Xcode build (non-Darwin host: $(uname -s))"
  elif ! command -v xcodebuild >/dev/null 2>&1; then
    echo "[pre-push] -> skipping Xcode build (xcodebuild not installed)"
  else
    xcode_cache_args=(ONLY_ACTIVE_ARCH=YES)
    # Reuse a persistent per-repo DerivedData & SPM clone dir across worktrees when
    # serialized by the local build queue (compile.lock) so worktrees build incrementally.
    if [[ "${BUILD_QUEUE_DISABLE:-0}" != "1" && "${XCODEBUILD_NO_QUEUE:-0}" != "1" ]]; then
      dd_root="${PRE_PUSH_DERIVED_DATA:-$HOME/Library/Developer/Xcode/DerivedData.noindex/PebbleRemoteDesktop-PrePush}"
      spm_root="${PRE_PUSH_SPM_CLONE_DIR:-$HOME/Library/Developer/Xcode/DerivedData.noindex/PebbleRemoteDesktop-PrePush-SPM}"
      xcode_cache_args+=(-derivedDataPath "$dd_root" -clonedSourcePackagesDirPath "$spm_root")
    fi
    apple_platforms="${PRE_PUSH_APPLE_PLATFORMS:-all}"
    echo "[pre-push] -> unsigned Xcode build (${apple_platforms}, incremental cache)"
    if [[ "$apple_platforms" == "all" || "$apple_platforms" == "macos" ]]; then
      xcodebuild -project apps/apple/PebbleRemoteDesktop.xcodeproj -scheme PebbleRemoteDesktop-macOS \
        -destination 'platform=macOS' CODE_SIGNING_ALLOWED=NO "${xcode_cache_args[@]}" build -quiet
    fi
    if [[ "$apple_platforms" == "all" || "$apple_platforms" == "ios" ]]; then
      xcodebuild -project apps/apple/PebbleRemoteDesktop.xcodeproj -scheme PebbleRemoteDesktop-iOS \
        -destination 'generic/platform=iOS' CODE_SIGNING_ALLOWED=NO "${xcode_cache_args[@]}" build -quiet
    fi
  fi
fi

if has_match '^(web/|ui/|scripts/web-layout-audit\.mjs$)'; then
  if [[ "$FULL_PREPUSH" == "1" ]]; then
    echo "[pre-push] -> web build, layout audit & embedded UI tests"
    if [[ -d web/node_modules ]] && command -v npm >/dev/null 2>&1; then
      npm --prefix web run build
    fi
    if [[ -f scripts/web-layout-audit.mjs ]] && command -v node >/dev/null 2>&1; then
      node scripts/web-layout-audit.mjs
    fi
    if [[ "$ui_race_ran" != "1" ]]; then
      PEBBLE_REQUIRE_WEB_DIST=1 go test -race ./ui
    else
      echo "[pre-push] -> skipping duplicate ./ui -race test (already ran in go-test phase)"
    fi
  else
    echo "[pre-push] -> skipping full Web build, browser layout/FPS audit & PEBBLE_REQUIRE_WEB_DIST -race tests (covered by CI verify-web; set PEBBLE_FULL_PREPUSH=1 to run locally)"
  fi
fi

if has_match '^apps/android/' && [[ -x apps/android/gradlew ]]; then
  if [[ "$FULL_PREPUSH" == "1" ]]; then
    echo "[pre-push] -> Android unit tests"
    ./scripts/android-gradle.sh :app:testDebugUnitTest --quiet
  else
    echo "[pre-push] -> skipping Android unit tests (covered by CI android-test; set PEBBLE_FULL_PREPUSH=1 to run locally)"
  fi
fi

if [[ -x scripts/check-generated-sync.sh ]] && has_match '^(apps/apple/|apps/android/|web/|site/|scripts/version\.py$|scripts/sync_i18n\.py$|scripts/release/|scripts/check-generated-sync\.sh$)'; then
  echo "[pre-push] -> generated pebble-kit mirror sync guard"
  ./scripts/check-generated-sync.sh --push
fi

echo "[pre-push] pebble-remote-desktop: all checks passed."
