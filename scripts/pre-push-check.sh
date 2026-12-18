#!/usr/bin/env bash
# Path-aware local pre-push verification for pebble-remote-desktop.
# Mirrors key CI checks locally before code hits GitHub / Xcode builds.
# Set SKIP_PRE_PUSH=1 to bypass in emergencies.
set -euo pipefail

if [[ "${SKIP_PRE_PUSH:-0}" == "1" ]]; then
  echo "[pre-push] SKIP_PRE_PUSH=1 set; skipping local verification."
  exit 0
fi

export PATH="/opt/homebrew/bin:/usr/local/bin:$HOME/.local/bin:$HOME/.cargo/bin:$PATH"
ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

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
if [[ -n "$KIT_DIR" ]]; then
  kit_ahead="$(kit_git rev-list --count origin/main..HEAD 2>/dev/null || echo 0)"
  if [[ "$kit_ahead" -gt 0 ]]; then
    echo "[pre-push] ERROR: $KIT_DIR is $kit_ahead commit(s) ahead of origin/main. Push pebble-kit first so CI sees the same code!" >&2
    exit 1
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

if has_match '^(apps/apple/|apps/android/|web/|internal/nativecheck/|Makefile$|\.github/workflows/ci\.yml$)'; then
  echo "[pre-push] -> native static guard"
  make check-native
fi

if has_match '^(apps/apple/|apps/android/|web/|i18n/|internal/i18ncheck/|Makefile$|\.github/workflows/ci\.yml$)'; then
  echo "[pre-push] -> i18n static guard"
  make check-i18n
fi

if has_match '^(web/|internal/webcheck/|Makefile$|\.github/workflows/ci\.yml$)'; then
  echo "[pre-push] -> web static guard"
  make check-web
fi

if has_match '(\.go$|^go\.mod$|^go\.sum$|^internal/archcheck/)'; then
  echo "[pre-push] -> arch check + go vet + race tests + Windows/Wails cross-compile"
  make check-arch
  go vet ./...
  go test -race -count=1 ./...
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet -tags wails ./cmd/pebble-remote-desktop-wails
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags wails -o /dev/null ./cmd/pebble-remote-desktop-wails
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/pebble-remote-desktop
fi

if has_match '^apps/apple/'; then
  if [[ "$(uname -s)" != "Darwin" ]]; then
    echo "[pre-push] -> skipping Xcode build (non-Darwin host: $(uname -s))"
  elif ! command -v xcodebuild >/dev/null 2>&1; then
    echo "[pre-push] -> skipping Xcode build (xcodebuild not installed)"
  else
    echo "[pre-push] -> unsigned Xcode build (macOS + iOS)"
    xcodebuild -project apps/apple/PebbleRemoteDesktop.xcodeproj -scheme PebbleRemoteDesktop-macOS \
      -destination 'platform=macOS' CODE_SIGNING_ALLOWED=NO build -quiet
    xcodebuild -project apps/apple/PebbleRemoteDesktop.xcodeproj -scheme PebbleRemoteDesktop-iOS \
      -destination 'generic/platform=iOS' CODE_SIGNING_ALLOWED=NO build -quiet
  fi
fi

if has_match '^(web/|ui/|scripts/web-layout-audit\.mjs$)'; then
  echo "[pre-push] -> web build, layout audit & embedded UI tests"
  if [[ -d web/node_modules ]] && command -v npm >/dev/null 2>&1; then
    npm --prefix web run build
  fi
  if [[ -f scripts/web-layout-audit.mjs ]] && command -v node >/dev/null 2>&1; then
    node scripts/web-layout-audit.mjs
  fi
  PEBBLE_REQUIRE_WEB_DIST=1 go test -race -count=1 ./ui
fi

if has_match '^apps/android/' && [[ -x apps/android/gradlew ]]; then
  echo "[pre-push] -> Android unit tests"
  (cd apps/android && ./gradlew testDebugUnitTest --quiet)
fi

echo "[pre-push] pebble-remote-desktop: all checks passed."
