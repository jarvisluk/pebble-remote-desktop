#!/usr/bin/env bash
# Path-aware local pre-push verification for pebble-remote-desktop.
# Mirrors key CI checks locally before code hits GitHub / Xcode builds.
# Set SKIP_PRE_PUSH=1 to bypass in emergencies.
set -euo pipefail

if [[ "${SKIP_PRE_PUSH:-0}" == "1" ]]; then
  echo "[pre-push] SKIP_PRE_PUSH=1 set; skipping local verification."
  exit 0
fi

export PATH="/opt/homebrew/bin:/usr/local/bin:$HOME/.local/bin:$PATH"
ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

# 1. Guard against sibling ../pebble-kit having unpushed commits or dirty tracked edits
#    (CI clones pebble-kit origin/main as ../pebble-kit, so local-only kit edits will break CI).
if [[ -d "$ROOT/../pebble-kit/.git" ]]; then
  kit_ahead="$(git -C "$ROOT/../pebble-kit" rev-list --count origin/main..HEAD 2>/dev/null || echo 0)"
  if [[ "$kit_ahead" -gt 0 ]]; then
    echo "[pre-push] ERROR: ../pebble-kit is $kit_ahead commit(s) ahead of origin/main. Push pebble-kit first so CI sees the same code!" >&2
    exit 1
  fi
  if ! git -C "$ROOT/../pebble-kit" diff --quiet 2>/dev/null; then
    echo "[pre-push] WARNING: ../pebble-kit has uncommitted local edits; make sure this push does not depend on them." >&2
  fi
fi

kit_sha="$(awk '/github\.com\/jarvisluk\/pebble-kit[[:space:]]+v/{print $2}' go.mod | head -n1 | awk -F- '{print $NF}')"
if [[ -n "$kit_sha" && "${#kit_sha}" -ge 12 && -d "$ROOT/../pebble-kit/.git" ]]; then
  if ! git -C "$ROOT/../pebble-kit" merge-base --is-ancestor "$kit_sha" origin/main 2>/dev/null; then
    git -C "$ROOT/../pebble-kit" fetch origin main --quiet 2>/dev/null || true
    if ! git -C "$ROOT/../pebble-kit" merge-base --is-ancestor "$kit_sha" origin/main 2>/dev/null; then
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

echo "[pre-push] pebble-remote-desktop: verifying changed paths..."

if has_match '^(version\.json|scripts/|icons/|Makefile)'; then
  echo "[pre-push] -> version & script tests"
  python3 scripts/version.py check
  python3 -m unittest discover -s scripts -p 'test_*.py'
fi

if has_match '(\.go$|^go\.mod$|^go\.sum$)'; then
  echo "[pre-push] -> arch check + go vet + race tests + Windows cross-compile"
  make check-arch
  go vet ./...
  go test -race -count=1 ./...
  GOOS=windows GOARCH=amd64 go build ./...
fi

if has_match '^apps/apple/' && [[ "$(uname -s)" == "Darwin" ]]; then
  echo "[pre-push] -> unsigned Xcode build (macOS + iOS)"
  xcodebuild -project apps/apple/PebbleRemoteDesktop.xcodeproj -scheme PebbleRemoteDesktop-macOS \
    -destination 'platform=macOS' CODE_SIGNING_ALLOWED=NO build -quiet
  xcodebuild -project apps/apple/PebbleRemoteDesktop.xcodeproj -scheme PebbleRemoteDesktop-iOS \
    -destination 'generic/platform=iOS' CODE_SIGNING_ALLOWED=NO build -quiet
fi

if has_match '^web/'; then
  echo "[pre-push] -> web checks"
  make check-web
  if [[ -d web/node_modules ]]; then
    npm --prefix web run build
  fi
fi

if has_match '^apps/android/' && [[ -x apps/android/gradlew ]]; then
  echo "[pre-push] -> Android unit tests"
  (cd apps/android && ./gradlew testDebugUnitTest --quiet)
fi

echo "[pre-push] pebble-remote-desktop: all checks passed."
