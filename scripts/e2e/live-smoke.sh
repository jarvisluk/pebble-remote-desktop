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
REQUIRE_V2_WS="${PEBBLE_E2E_REQUIRE_V2_WS:-0}"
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

# 2b. Desktop V2 WebSocket handshake & first message probe
ws_probe_out=""
ws_probe_status=0
set +e
ws_probe_out="$(python3 - "${HOST}" "${TOKEN}" "${TIMEOUT}" <<'PY'
import base64
import hashlib
import os
import socket
import ssl
import sys
import time
from urllib.parse import urlparse

raw_host, token, timeout_s = sys.argv[1], sys.argv[2], float(sys.argv[3])
parsed = urlparse(raw_host)
scheme = parsed.scheme.lower()
if scheme not in ("http", "https"):
    print(f"unsupported scheme: {scheme}", file=sys.stderr)
    sys.exit(2)
host = parsed.hostname
if not host:
    print(f"missing host in URL: {raw_host}", file=sys.stderr)
    sys.exit(2)
port = parsed.port or (443 if scheme == "https" else 80)
path = (parsed.path or "").rstrip("/") + "/api/desktop/v2/video/ws?codec=h264"

t0 = time.time()
sock = socket.create_connection((host, port), timeout=timeout_s)
try:
    if scheme == "https":
        ctx = ssl.create_default_context()
        sock = ctx.wrap_socket(sock, server_hostname=host)
    sock.settimeout(timeout_s)
    key = base64.b64encode(os.urandom(16)).decode("ascii")
    expected_accept = base64.b64encode(
        hashlib.sha1((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode("ascii")).digest()
    ).decode("ascii")
    headers = [
        f"GET {path} HTTP/1.1",
        f"Host: {host}:{port}",
        "Upgrade: websocket",
        "Connection: Upgrade",
        f"Sec-WebSocket-Key: {key}",
        "Sec-WebSocket-Version: 13",
    ]
    if token:
        headers.append(f"Authorization: Bearer {token}")
    req = "\r\n".join(headers) + "\r\n\r\n"
    sock.sendall(req.encode("ascii"))

    buf = b""
    while b"\r\n\r\n" not in buf and len(buf) < 16384:
        chunk = sock.recv(4096)
        if not chunk:
            break
        buf += chunk
    if b"\r\n\r\n" not in buf:
        print("incomplete HTTP upgrade response", file=sys.stderr)
        sys.exit(1)
    head, rest = buf.split(b"\r\n\r\n", 1)
    lines = head.decode("latin1").split("\r\n")
    status_line = lines[0] if lines else ""
    if " 101 " not in status_line:
        print(f"unexpected upgrade status: {status_line}", file=sys.stderr)
        sys.exit(1)
    resp_headers = {}
    for line in lines[1:]:
        if ":" in line:
            k, v = line.split(":", 1)
            resp_headers[k.strip().lower()] = v.strip()
    accept = resp_headers.get("sec-websocket-accept", "")
    if accept != expected_accept:
        print(f"invalid Sec-WebSocket-Accept: {accept}", file=sys.stderr)
        sys.exit(1)
    hs_ms = int((time.time() - t0) * 1000)

    # Best-effort read of first frame header (opcode) without requiring full payload.
    first_info = "none"
    sock.settimeout(min(timeout_s, 2.0))
    try:
        while len(rest) < 2:
            chunk = sock.recv(1024)
            if not chunk:
                break
            rest += chunk
        if len(rest) >= 2:
            opcode = rest[0] & 0x0F
            first_info = f"opcode={opcode}"
    except socket.timeout:
        first_info = "timeout"

    # Send masked close frame cleanly.
    mask = os.urandom(4)
    close_frame = bytes([0x88, 0x80]) + mask
    try:
        sock.sendall(close_frame)
    except OSError:
        pass
    print(f"handshake_ms={hs_ms} first_frame={first_info}")
finally:
    try:
        sock.close()
    except OSError:
        pass
PY
)"
ws_probe_status=$?
set -e
if [[ "${ws_probe_status}" -eq 0 ]]; then
  echo "[live-smoke] PASS: V2 WebSocket /api/desktop/v2/video/ws ${ws_probe_out}"
elif [[ "${REQUIRE_V2_WS}" == "1" ]]; then
  echo "[live-smoke] FAIL: V2 WebSocket probe failed (exit=${ws_probe_status}): ${ws_probe_out}" >&2
  exit 1
else
  echo "[live-smoke] WARN: V2 WebSocket probe failed (exit=${ws_probe_status}); set PEBBLE_E2E_REQUIRE_V2_WS=1 to fail."
fi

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
