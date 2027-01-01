# Live E2E Smoke Testing

`scripts/e2e/live-smoke.sh` verifies a running `pebble-remote-desktop` host end-to-end against real HTTP endpoints without mutating persistent user settings.

It is **skipped by default** (`PEBBLE_LIVE_E2E!=1`) so fast-path CI stays isolated from live devices and network topology.

## Usage

```bash
# Default dry/CI invocation (exits 0 immediately)
./scripts/e2e/live-smoke.sh

# Direct LAN / Pebble Mesh run
PEBBLE_LIVE_E2E=1 \
PEBBLE_E2E_HOST="http://192.168.1.10:7890" \
PEBBLE_E2E_TOKEN="<bearer-token>" \
./scripts/e2e/live-smoke.sh
```

## Environment Variables

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `PEBBLE_LIVE_E2E` | Yes (to run) | `0` | Must be `1` to execute live probes; otherwise exits `0` with a skip notice. |
| `PEBBLE_E2E_HOST` | Yes (when enabled) | — | Base URL of the target host (e.g. `http://192.168.1.10:7890`). |
| `PEBBLE_E2E_TOKEN` | No | empty | Optional bearer token sent as `Authorization: Bearer <token>`. |
| `PEBBLE_E2E_PEER_HOST` | No | empty | Optional paired peer base URL for cross-peer `GET /api/sync/settings` verification. |
| `PEBBLE_E2E_NON_TAILSCALE_HOST` | No | empty | Non-Tailscale comparison host logged when `PEBBLE_E2E_HOST` uses `100.64.0.0/10` or `*.ts.net`. |
| `PEBBLE_E2E_TIMEOUT` | No | `5` | Per-request timeout in seconds. |
| `PEBBLE_E2E_REQUIRE_INPUT` | No | `0` | Set to `1` to treat non-2xx scroll wheel responses (e.g., disabled peer control policy) as hard failures. |
| `PEBBLE_E2E_OFFLINE_URL` | No | `http://127.0.0.1:1` | Unreachable endpoint used to verify fast failure before re-probing `/healthz`. |

## Stages

1. **Health Probe (`GET /healthz`)**: verifies HTTP 200 and records latency.
2. **First Frame & TTFF (`GET /api/desktop/frame?maxWidth=640&quality=60`)**: verifies HTTP 200 with a non-empty frame payload and measures TTFF.
3. **Scroll Wheel Input (`POST /api/desktop/input`)**: sends a single `mouse_wheel` event (`deltaY=-120`). Logs a warning on policy denial unless `PEBBLE_E2E_REQUIRE_INPUT=1`.
4. **Settings Sync Roundtrip (`GET` + `POST /api/sync/settings`)**: fetches the current envelope, posts it back unchanged, and asserts `ok: true` with `applied: false` (idempotent and non-destructive). Optionally probes `PEBBLE_E2E_PEER_HOST`.
5. **Offline Recovery Probe**: verifies fast failure against an unreachable endpoint, then re-probes `GET /healthz` on the live host.
