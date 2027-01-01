#!/usr/bin/env bash
set -euo pipefail

# Live E2E smoke script for pebble-remote-desktop.
# Disabled by default so fast-path CI never hits external hosts.
# Enable explicitly with PEBBLE_LIVE_E2E=1 and PEBBLE_E2E_HOST=<url>.

if [[ "${PEBBLE_LIVE_E2E:-0}" != "1" ]]; then
  echo "[live-smoke] SKIP: set PEBBLE_LIVE_E2E=1 to run live E2E probes."
  exit 0
fi

HOST="${PEBBLE_E2E_HOST:-}"
if [[ -z "${HOST}" ]]; then
  echo "[live-smoke] ERROR: PEBBLE_E2E_HOST is required when PEBBLE_LIVE_E2E=1 (e.g. http://192.168.1.10:7890)." >&2
  exit 2
fi
HOST="${HOST%/}"

PEER_HOST="${PEBBLE_E2E_PEER_HOST:-}"
PEER_HOST="${PEER_HOST%/}"
TOKEN="${PEBBLE_E2E_TOKEN:-}"
TIMEOUT="${PEBBLE_E2E_TIMEOUT:-5}"
REQUIRE_INPUT="${PEBBLE_E2E_REQUIRE_INPUT:-0}"
OFFLINE_URL="${PEBBLE_E2E_OFFLINE_URL:-http://127.0.0.1:1}"

AUTH_ARGS=()
if [[ -n "${TOKEN}" ]]; then
  AUTH_ARGS+=(-H "Authorization: Bearer ${TOKEN}")
fi

now_ms() {
  python3 -c 'import time; print(int(time.time() * 1000))'
}

is_tailscale_host() {
  local target="$1"
  [[ "${target}" =~ \.ts\.net([:/]|$) ]] || [[ "${target}" =~ ^https?://100\.(6[4-9]|[7-9][0-9]|1[0-1][0-9]|12[0-7])\. ]]
}

if is_tailscale_host "${HOST}"; then
  echo "[live-smoke] NOTE: primary host appears to use Tailscale (${HOST})."
  if [[ -n "${PEBBLE_E2E_NON_TAILSCALE_HOST:-}" ]]; then
    echo "[live-smoke] NOTE: non-Tailscale comparison host configured: ${PEBBLE_E2E_NON_TAILSCALE_HOST}"
  else
    echo "[live-smoke] WARN: non_tailscale: unavailable (set PEBBLE_E2E_NON_TAILSCALE_HOST for direct LAN/Mesh comparison)."
  fi
fi

tmp_dir="$(mktemp -d)"
trap 'rm -rf "${tmp_dir}"' EXIT

echo "[live-smoke] Target: ${HOST} (timeout=${TIMEOUT}s)"

# 1. /healthz probe
t0="$(now_ms)"
health_body="${tmp_dir}/healthz.json"
health_code="$(curl -sS -m "${TIMEOUT}" -o "${health_body}" -w "%{http_code}" "${HOST}/healthz")"
t1="$(now_ms)"
health_ms=$((t1 - t0))
if [[ "${health_code}" != "200" ]]; then
  echo "[live-smoke] FAIL: GET /healthz returned HTTP ${health_code}" >&2
  cat "${health_body}" >&2 || true
  exit 1
fi
echo "[live-smoke] PASS: /healthz HTTP 200 (${health_ms}ms)"

# 2. Desktop first frame capture & TTFF
frame_body="${tmp_dir}/frame.bin"
t0="$(now_ms)"
frame_code="$(curl -sS -m "${TIMEOUT}" "${AUTH_ARGS[@]}" -o "${frame_body}" -w "%{http_code}" "${HOST}/api/desktop/frame?maxWidth=640&quality=60")"
t1="$(now_ms)"
ttff_ms=$((t1 - t0))
frame_bytes="$(wc -c < "${frame_body}" | tr -d ' ')"
if [[ "${frame_code}" != "200" || "${frame_bytes}" -eq 0 ]]; then
  echo "[live-smoke] FAIL: GET /api/desktop/frame returned HTTP ${frame_code}, bytes=${frame_bytes}" >&2
  exit 1
fi
echo "[live-smoke] PASS: /api/desktop/frame TTFF=${ttff_ms}ms bytes=${frame_bytes}"

# 3. Scroll wheel input roundtrip
input_body="${tmp_dir}/input.json"
scroll_payload='{"kind":"mouse_wheel","nx":0.5,"ny":0.5,"deltaX":0,"deltaY":-120,"scrollUnit":"pixel"}'
t0="$(now_ms)"
input_code="$(curl -sS -m "${TIMEOUT}" "${AUTH_ARGS[@]}" -H "Content-Type: application/json" -X POST -d "${scroll_payload}" -o "${input_body}" -w "%{http_code}" "${HOST}/api/desktop/input")"
t1="$(now_ms)"
input_ms=$((t1 - t0))
if [[ "${input_code}" =~ ^2 ]]; then
  echo "[live-smoke] PASS: POST /api/desktop/input (scroll wheel) HTTP ${input_code} (${input_ms}ms)"
elif [[ "${REQUIRE_INPUT}" == "1" ]]; then
  echo "[live-smoke] FAIL: POST /api/desktop/input returned HTTP ${input_code} (${input_ms}ms)" >&2
  cat "${input_body}" >&2 || true
  exit 1
else
  echo "[live-smoke] WARN: POST /api/desktop/input returned HTTP ${input_code} (${input_ms}ms); set PEBBLE_E2E_REQUIRE_INPUT=1 to fail."
fi

# 4. settings_sync idempotent roundtrip
sync_env="${tmp_dir}/settings_env.json"
t0="$(now_ms)"
sync_get_code="$(curl -sS -m "${TIMEOUT}" "${AUTH_ARGS[@]}" -o "${sync_env}" -w "%{http_code}" "${HOST}/api/sync/settings")"
t1="$(now_ms)"
sync_get_ms=$((t1 - t0))
if [[ "${sync_get_code}" != "200" ]]; then
  echo "[live-smoke] FAIL: GET /api/sync/settings returned HTTP ${sync_get_code}" >&2
  cat "${sync_env}" >&2 || true
  exit 1
fi

sync_post_body="${tmp_dir}/settings_post.json"
t0="$(now_ms)"
sync_post_code="$(curl -sS -m "${TIMEOUT}" "${AUTH_ARGS[@]}" -H "Content-Type: application/json" -X POST -d @"${sync_env}" -o "${sync_post_body}" -w "%{http_code}" "${HOST}/api/sync/settings")"
t1="$(now_ms)"
sync_post_ms=$((t1 - t0))
if [[ "${sync_post_code}" != "200" ]]; then
  echo "[live-smoke] FAIL: POST /api/sync/settings returned HTTP ${sync_post_code}" >&2
  cat "${sync_post_body}" >&2 || true
  exit 1
fi
python3 - "${sync_post_body}" <<'PY'
import json, sys
with open(sys.argv[1], "r", encoding="utf-8") as f:
    data = json.load(f)
if not data.get("ok"):
    raise SystemExit(f"settings_sync POST ok=false: {data}")
if data.get("applied") is True:
    raise SystemExit(f"settings_sync idempotent POST unexpectedly mutated state: {data}")
PY
echo "[live-smoke] PASS: /api/sync/settings roundtrip GET=${sync_get_ms}ms POST=${sync_post_ms}ms (idempotent)"

if [[ -n "${PEER_HOST}" ]]; then
  peer_env="${tmp_dir}/peer_env.json"
  t0="$(now_ms)"
  peer_code="$(curl -sS -m "${TIMEOUT}" "${AUTH_ARGS[@]}" -o "${peer_env}" -w "%{http_code}" "${PEER_HOST}/api/sync/settings")"
  t1="$(now_ms)"
  peer_ms=$((t1 - t0))
  if [[ "${peer_code}" != "200" ]]; then
    echo "[live-smoke] FAIL: peer GET ${PEER_HOST}/api/sync/settings returned HTTP ${peer_code}" >&2
    exit 1
  fi
  echo "[live-smoke] PASS: peer /api/sync/settings HTTP 200 (${peer_ms}ms)"
fi

# 5. Offline failure probe & recovery check
t0="$(now_ms)"
if curl -sS -m 1 -o /dev/null "${OFFLINE_URL}/healthz" 2>/dev/null; then
  echo "[live-smoke] WARN: offline probe target ${OFFLINE_URL}/healthz unexpectedly responded"
else
  t1="$(now_ms)"
  echo "[live-smoke] PASS: offline probe failed fast ($((t1 - t0))ms)"
fi

t0="$(now_ms)"
rec_code="$(curl -sS -m "${TIMEOUT}" -o /dev/null -w "%{http_code}" "${HOST}/healthz")"
t1="$(now_ms)"
rec_ms=$((t1 - t0))
if [[ "${rec_code}" != "200" ]]; then
  echo "[live-smoke] FAIL: recovery GET /healthz returned HTTP ${rec_code}" >&2
  exit 1
fi
echo "[live-smoke] PASS: recovery /healthz HTTP 200 (${rec_ms}ms)"

echo "[live-smoke] DONE: healthz=${health_ms}ms ttff=${ttff_ms}ms input=${input_ms}ms sync_get=${sync_get_ms}ms sync_post=${sync_post_ms}ms recovery=${rec_ms}ms"
