# Pebble Remote Desktop

Standalone remote desktop, encrypted credential vault, and zero-clipboard autofill application powered by [`github.com/jarvisluk/pebble-kit`](https://github.com/jarvisluk/pebble-kit).

## Architecture

`pebble-remote-desktop` imports `pebble-kit` directly as a Go module dependency (mapped locally via `replace github.com/jarvisluk/pebble-kit => ../pebble-kit` during development):

- **`pebble-kit/desktop`** — Live screen capture, display metrics, macOS privacy permission checks, Accessibility inspection, and native HID mouse/keyboard injection.
- **`pebble-kit/vault`** — Post-quantum hybrid encrypted credential storage (`website_login`, `system_key` with `os_password`/`api_env`, `ssh_key`) and RFC 6238 TOTP generation.
- **`pebble-kit/autofill`** — Challenge-bound, focus-verified, fail-closed, zero-clipboard autofill engine.
- **`pebble-kit/mesh`** — Persistent post-quantum node identity plus multi-protocol mesh transport (`QUIC/UDP`, `Tailcat`, `T2 TCP/TLS 443 + Yamux`, `T3 WSS + Yamux`, `T4 HTTP/2 & L7` streaming fallback, 5-stage Happy Eyeballs racing, and dual-lane `LaneBulk`/`LaneMedia` diagnostics).

### Repository Layout

- `internal/bridge/` — Adapters connecting `pebble-kit/desktop`, `pebble-kit/vault`, and `pebble-kit/autofill` (`DesktopContextProber`, `DesktopKeystrokeInjector`, `VaultSecretProvider`, `RingAuditSink`, `FileVaultStore`).
- `internal/server/` — Go 1.22+ `http.ServeMux` REST API, `github.com/coder/websocket` desktop streaming + HID endpoint, localhost CORS middleware, and embedded UI hosting.
- `ui/` — Embedded static web frontend (`ui.Assets`).
- `cmd/pebble-remote-desktop/` — Standalone CLI and daemon entrypoint.

## Quick Start

```bash
# Run all tests with race detector
make test

# Build the standalone CLI binary (dist/pebble-remote-desktop)
make build

# Run the local server and open the web UI
./dist/pebble-remote-desktop --addr 127.0.0.1:7890 --open

# Package a clickable macOS app bundle (dist/Pebble Remote Desktop.app)
make app
```

### CLI Flags

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--addr` | `127.0.0.1:7890` | HTTP/WebSocket listen address |
| `--data-dir` | `~/.pebble-remote-desktop` | Directory for encrypted vault store and mesh identity |
| `--open` | `false` | Automatically open the web UI in the default browser |
| `--version` | `false` | Print version information and exit |

## HTTP & WebSocket API

- `GET /api/health` — Health check (`ok`, `app`, `version`).
- `GET /api/info` — Hostname, OS/arch, node ID, macOS permissions, and displays.
- `GET /api/desktop/displays` — Active display list.
- `GET /api/desktop/frame?display=<id>` — Live JPEG screenshot (`503` with `permissionRequired` if Screen Recording is missing).
- `WS /ws/desktop?display=<id>&fps=<int>` — Binary JPEG frame stream + JSON HID input (`mouse_move`, `mouse_down`, `mouse_up`, `mouse_wheel`, `key_down`, `key_up`, `type_text`).
- `GET /api/vault/items` — Redacted vault metadata list (never returns secrets).
- `POST /api/vault/items` — Create an encrypted vault item (`201`).
- `DELETE /api/vault/items/{id}` — Soft-delete a vault item.
- `GET /api/vault/items/{id}/totp` — Live 6-digit TOTP code and remaining seconds.
- `POST /api/autofill/probe` — Probe live foreground AX focus and focus hash.
- `POST /api/autofill/match` — Rank matching vault candidates for a focus context.
- `POST /api/autofill/challenge` — Issue a single-use, TTL-bounded fill challenge.
- `POST /api/autofill/execute` — Execute zero-clipboard autofill after explicit confirmation.
- `GET /api/autofill/audit` — Recent autofill audit events.
