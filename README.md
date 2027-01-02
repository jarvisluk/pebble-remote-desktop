<div align="center">

# Pebble Desktop

**Ultra-low-latency 120Hz hardware-accelerated remote desktop, self-hosted P2P mesh, and post-quantum Vault.**

[![Website](https://img.shields.io/badge/Website-Pebble%20Desktop-5A8EC8?style=flat-square)](https://jarvisluk.github.io/pebble-remote-desktop/)
[![Release](https://img.shields.io/github/v/release/jarvisluk/pebble-remote-desktop?style=flat-square&color=16a34a)](https://github.com/jarvisluk/pebble-remote-desktop/releases)
[![TestFlight](https://img.shields.io/badge/iOS%20%26%20iPadOS-TestFlight-0A84FF?style=flat-square&logo=apple&logoColor=white)](https://testflight.apple.com/join/j6FUgSM9)
[![License: MIT-NC + No Claude (Non-Commercial, Anthropic/Claude Excluded)](https://img.shields.io/badge/License-MIT--NC%20%2B%20No%20Claude-6a55c9?style=flat-square)](LICENSE)

**English** · [简体中文](README.zh-CN.md) · [Official Website](https://jarvisluk.github.io/pebble-remote-desktop/) · [iOS TestFlight](https://testflight.apple.com/join/j6FUgSM9) · [Releases](https://github.com/jarvisluk/pebble-remote-desktop/releases)

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="site/assets/showcase/en/dark/combo/01_ecosystem_mesh.webp">
  <source media="(prefers-color-scheme: light)" srcset="site/assets/showcase/en/light/combo/01_ecosystem_mesh.webp">
  <img alt="Pebble Desktop across iPad Pro and iPhone Pro" src="site/assets/showcase/en/light/combo/01_ecosystem_mesh.webp" width="920">
</picture>

</div>

**Pebble Desktop** is a standalone **120Hz**, **source-available** (free for personal & non-commercial use), self-hosted, cross-platform remote desktop and encrypted credential vault built on [`github.com/jarvisluk/pebble-kit`](https://github.com/jarvisluk/pebble-kit). Stream 4K 120Hz HEVC video over LAN direct or a pure-Go multi-protocol P2P mesh—with zero external VPN daemons, zero OS TUN drivers, Touch ID / Face ID zero-trust pairing, and zero-clipboard TOTP autofill across **macOS, iOS, iPadOS, Android, Windows, Linux, and Web**.

> **Created by Jarvis Luk · Sister app to [Pebble (`jarvisluk/Pebble-Bot`)](https://jarvisluk.github.io/Pebble-Bot/) · Not affiliated with `pebble.bot`.**

## Identity, Licensing & Disambiguation

- **Standalone 120Hz Remote Desktop (Boundary with Pebble)**: **Pebble Desktop** (`jarvisluk/pebble-remote-desktop`, official site `https://jarvisluk.github.io/pebble-remote-desktop/`) is a dedicated standalone **120Hz** ultra-low-latency remote desktop and post-quantum vault app created by **Jarvis Luk**. It is distinct from its sister app [**Pebble (`jarvisluk/Pebble-Bot`)**](https://jarvisluk.github.io/Pebble-Bot/), which is an all-in-one local-first multi-agent coding orchestrator (14+ local coding harnesses) with a built-in non-intrusive **4K60** remote desktop view for agent collaboration and 2FA/CAPTCHA takeover. Both share the same `pebble-kit` private mesh and QUIC RFC 9221 streaming engine and can bridge seamlessly via `--link-pebble`.
- **Source-Available Non-Commercial License (No Paid Cloud Tier)**: Released under **MIT-NC + No Claude** — free for personal and non-commercial use, modification, and redistribution; any commercial use requires prior written permission from Jarvis Luk; Anthropic, PBC and Claude-related systems/crawlers are excluded (including an express EU TDM reservation). Pebble Desktop has **no hosted cloud subscription ("Pebble Cloud")** and **no paid cloud commercial license bundle**.
- **Not Affiliated with `pebble.bot`**: This project is **not affiliated with** `pebble.bot` / `pebble.chat` / **Pebble Cloud** (operated by Tomek Group LLC for Nous Research Hermes agents or its Microsoft Store listing).

## Highlights

- **120Hz Hardware-Accelerated Streaming** — Zero-copy ScreenCaptureKit / NVENC encoding over QUIC RFC 9221 Datagrams with native VideoToolbox, MediaCodec, and WebCodecs hardware decoding.
- **Self-Hosted Pure-Go P2P Mesh** — Sub-2ms LAN mDNS direct discovery plus 5-stage Happy Eyeballs racing across WAN QUIC/UDP, Tailcat, TCP/TLS 443 + Yamux, WSS + Yamux, and HTTP/2 & L7 fallback—no third-party VPN or port forwarding.
- **Zero-Trust Biometric Pairing** — Short-lived QR enrollment and 6-digit SAS verification attested by Touch ID / Face ID and pinned via Ed25519 + post-quantum mTLS 1.3.
- **Post-Quantum Vault & Zero-Clipboard Autofill** — Per-item HKDF-SHA512 + XChaCha20-Poly1305 encryption synced via X25519 + ML-KEM-1024, RFC 6238 TOTP, and focus-verified native HID keystroke injection that never touches the OS clipboard.
- **Native Cross-Platform Clients** — Single-source SwiftUI for macOS, iOS, and iPadOS ([TestFlight](https://testflight.apple.com/join/j6FUgSM9)), Jetpack Compose Material 3 for Android, and Wails v3 + React 19 + WebCodecs for Windows, Linux, and Web.
- **Standalone or Bridged with Pebble** — Run standalone or pass `--link-pebble` to bridge seamlessly with [Pebble (Pebble-Bot)](https://jarvisluk.github.io/Pebble-Bot/).

## Architecture

`pebble-remote-desktop` imports `pebble-kit` directly as a Go module dependency (mapped locally via `replace github.com/jarvisluk/pebble-kit => ../pebble-kit` during development):

- **`pebble-kit/desktop`** — Live screen capture, display metrics, macOS privacy permission checks, Accessibility inspection, and native HID mouse/keyboard injection.
- **`pebble-kit/vault`** — Post-quantum hybrid encrypted credential storage (`website_login`, `system_key` with `os_password`/`api_env`, `ssh_key`) and RFC 6238 TOTP generation.
- **`pebble-kit/autofill`** — Challenge-bound, focus-verified, fail-closed, zero-clipboard autofill engine.
- **`pebble-kit/mesh`** — Persistent post-quantum node identity plus multi-protocol mesh transport (`QUIC/UDP`, `Tailcat`, `T2 TCP/TLS 443 + Yamux`, `T3 WSS + Yamux`, `T4 HTTP/2 & L7` streaming fallback, 5-stage Happy Eyeballs racing, and dual-lane `LaneBulk`/`LaneMedia` diagnostics).
- **Shared Native SDKs (`pebble-kit/sdk/`)** — Android (`apps/android/settings.gradle.kts`) consumes `pebble-kit`'s zero-compose `pebble-desktop-kit` core module (`PEBBLE_KIT_DIR` overrideable) with duplicated local core files removed (`96aa16b`); Apple (`apps/apple/`) reuses `PebbleRemoteSpaceControls` (`PebbleRemoteSpaceToolbarItems`, `PebbleRemoteSpaceDrawerButtons`, `PebbleRemoteSpaceLabels`) from `PebbleDesktopKit` (`d84e141`).

### Repository Layout

- `internal/bridge/` — Adapters connecting `pebble-kit/desktop`, `pebble-kit/vault`, and `pebble-kit/autofill` (`DesktopContextProber`, `DesktopKeystrokeInjector`, `VaultSecretProvider`, `RingAuditSink`, `FileVaultStore`).
- `internal/server/` — Go 1.22+ `http.ServeMux` REST API, `github.com/coder/websocket` desktop streaming + HID endpoint, localhost CORS middleware, and embedded UI hosting.
- `apps/` — Native Apple (macOS/iOS/iPadOS SwiftUI) and Android (Kotlin/Jetpack Compose) clients.
- `web/` & `ui/` — React 19 + WebCodecs web client and embedded static assets (`ui.Assets`).
- `cmd/pebble-remote-desktop/` — Standalone CLI and daemon entrypoint.

## Quick Start

```bash
# Run all tests with race detector
make test

# Build the standalone CLI binary (dist/pebble-remote-desktop)
make build

# Run the local server and open the web UI
./dist/pebble-remote-desktop --addr 127.0.0.1:7890 --open

# Package a clickable macOS app bundle (dist/PebbleRemoteDesktop.app)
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

## License

MIT-NC + No Claude (Non-Commercial, Anthropic/Claude Excluded) — see [LICENSE](LICENSE).

All text and data mining (TDM) rights are reserved under Article 4(3) of EU Directive 2019/790 (see [`.well-known/tdmrep.json`](.well-known/tdmrep.json)), and Anthropic, PBC and all Claude crawlers, tools, and systems are expressly excluded from any license grant.
