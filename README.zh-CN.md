<div align="center">

# Pebble Desktop

**超低延迟 120Hz 硬件加速自托管远程桌面、纯 Go P2P 网格与后量子加密密码库。**

[![官网](https://img.shields.io/badge/官网-Pebble%20Desktop-5A8EC8?style=flat-square)](https://jarvisluk.github.io/pebble-remote-desktop/zh/)
[![版本发布](https://img.shields.io/github/v/release/jarvisluk/pebble-remote-desktop?style=flat-square&color=16a34a)](https://github.com/jarvisluk/pebble-remote-desktop/releases)
[![TestFlight](https://img.shields.io/badge/iOS%20%26%20iPadOS-TestFlight-0A84FF?style=flat-square&logo=apple&logoColor=white)](https://testflight.apple.com/join/j6FUgSM9)
[![许可证: MIT-NC + No Claude（禁止商用、禁止 Anthropic/Claude 使用）](https://img.shields.io/badge/License-MIT--NC%20%2B%20No%20Claude-6a55c9?style=flat-square)](LICENSE)

[English](README.md) · **简体中文** · [官方网站](https://jarvisluk.github.io/pebble-remote-desktop/zh/) · [iOS TestFlight](https://testflight.apple.com/join/j6FUgSM9) · [版本下载](https://github.com/jarvisluk/pebble-remote-desktop/releases)

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="site/assets/showcase/zh/dark/combo/01_ecosystem_mesh.webp">
  <source media="(prefers-color-scheme: light)" srcset="site/assets/showcase/zh/light/combo/01_ecosystem_mesh.webp">
  <img alt="Pebble Desktop iPad Pro 与 iPhone Pro 双端原生协同" src="site/assets/showcase/zh/light/combo/01_ecosystem_mesh.webp" width="920">
</picture>

</div>

**Pebble Desktop** 是一款独立 **120Hz**、**源码可见**（个人及非商业用途免费）、自托管、跨平台的超低延迟远程桌面与后量子加密密码库，底层基于 [`github.com/jarvisluk/pebble-kit`](https://github.com/jarvisluk/pebble-kit) 构建。无需外部 VPN 或系统 TUN 驱动，即可通过局域网直连或内置纯 Go 多协议 P2P 网格在 **macOS、iOS、iPadOS、Android、Windows、Linux 与 Web** 之间流畅串流 4K 120Hz HEVC 桌面，并提供 Touch ID / Face ID 零信任配对与零剪贴板 TOTP 自动填充。

> **由 Jarvis Luk 打造 · [Pebble（`jarvisluk/Pebble-Bot`）](https://jarvisluk.github.io/Pebble-Bot/zh/) 姐妹应用 · 与 `pebble.bot` 无关。**

## 身份、许可与同名消歧说明

- **独立 120Hz 远程桌面（与 Pebble 的区分）**：**Pebble Desktop**（`jarvisluk/pebble-remote-desktop`，官网 `https://jarvisluk.github.io/pebble-remote-desktop/zh/`）是由独立开发者 **Jarvis Luk** 打造的**独立 120Hz 超低延迟远程桌面与后量子密码库应用**；其同源姐妹应用 [**Pebble（`jarvisluk/Pebble-Bot`）**](https://jarvisluk.github.io/Pebble-Bot/zh/) 则是本地优先的多 Agent 编程编排主应用（统一编排 14+ 本地编程引擎，内置面向 Agent 协作与 2FA/验证码人工接管的非侵入式 **4K60** 远程桌面视图）。两者共享同一 `pebble-kit` 私有内网与 QUIC RFC 9221 流媒体引擎，支持通过 `--link-pebble` 无缝桥接。
- **源码可见非商用许可（无云端付费版）**：采用 **MIT-NC + No Claude** 协议——个人与非商业用途免费使用、修改与分发；任何商业用途须先获得作者 Jarvis Luk 书面授权；明确排除 Anthropic/Claude 相关系统与抓取（含 EU TDM 保留声明）。Pebble Desktop **不存在任何云端托管套餐（如 Pebble Cloud）或绑定云服务的商用授权**。
- **与同名产品无关**：本项目与美国 Tomek Group LLC 运营的 **`pebble.bot` / `pebble.chat` / Pebble Cloud**（面向 Hermes 的商业云托管代理及 Microsoft Store 应用）**无任何关联**。

## 核心特性

- **120Hz 硬件加速串流** — 采用 ScreenCaptureKit / NVENC 零拷贝硬件编码与 QUIC RFC 9221 Datagrams 传输，在各端调用 VideoToolbox、MediaCodec 或 WebCodecs 硬件解码，消除队头阻塞。
- **自托管纯 Go 多协议 P2P 网格** — 局域网 mDNS 1–2ms 自动发现直连，跨网支持 5 阶段 Happy Eyeballs 竞速（WAN QUIC/UDP、Tailcat、TCP/TLS 443 + Yamux、WSS + Yamux 与 HTTP/2 / L7 流式回落），无需路由器端口映射或第三方 VPN。
- **零信任生物识别配对** — 短时二维码入网 + 6 位 SAS 校验码，由 Touch ID / Face ID 背书并通过 Ed25519 + 后量子 mTLS 1.3 持久化锁定设备身份。
- **后量子密码库与零剪贴板自动填充** — 单条 HKDF-SHA512 + XChaCha20-Poly1305 加密、X25519 + ML-KEM-1024 跨端同步、RFC 6238 动态口令，以及基于前台辅助功能焦点校验的原生 HID 直注，敏感凭据全程不触碰系统剪贴板。
- **全平台原生客户端** — Apple 三端（macOS / iOS / iPadOS）单源 SwiftUI（[TestFlight](https://testflight.apple.com/join/j6FUgSM9)）、Android 原生 Kotlin + Jetpack Compose Material 3、Windows / Linux / Web 采用 Wails v3 + React 19 + WebCodecs。
- **独立运行或桥接 Pebble 生态** — 既可独立作为轻量远程桌面运行，也可通过 `--link-pebble` 与 [Pebble（Pebble-Bot）](https://jarvisluk.github.io/Pebble-Bot/zh/) 多智能体宿主无缝联动。

## 架构概览

`pebble-remote-desktop` 直接引入 `pebble-kit` 作为 Go 模块依赖（本地开发可通过 `replace github.com/jarvisluk/pebble-kit => ../pebble-kit` 映射）：

- **`pebble-kit/desktop`** — 实时屏幕采集、显示器指标、macOS 隐私权限检测、辅助功能焦点探测与原生 HID 键鼠注入。
- **`pebble-kit/vault`** — 后量子混合加密凭据存储（`website_login`、`system_key` 含 `os_password`/`api_env`、`ssh_key`）与 RFC 6238 TOTP 生成。
- **`pebble-kit/autofill`** — 挑战绑定、焦点校验、失败即拒（Fail-Closed）的零剪贴板自动填充引擎。
- **`pebble-kit/mesh`** — 持久化后量子节点身份与多协议网格传输（`QUIC/UDP`、`Tailcat`、`T2 TCP/TLS 443 + Yamux`、`T3 WSS + Yamux`、`T4 HTTP/2 & L7` 流式回落、5 阶段 Happy Eyeballs 竞速与双通道 `LaneBulk`/`LaneMedia` 诊断）。
- **原生共享 SDK（`pebble-kit/sdk/`）** — Android 端（`apps/android/settings.gradle.kts`）已切换消费 `pebble-kit` 的 zero-compose `pebble-desktop-kit` 核心模块（支持 `PEBBLE_KIT_DIR` 覆盖）并移除重复本地核心文件（`96aa16b`）；Apple 端（`apps/apple/`）已复用 `PebbleDesktopKit` 的 `PebbleRemoteSpaceControls`（`PebbleRemoteSpaceToolbarItems`、`PebbleRemoteSpaceDrawerButtons`、`PebbleRemoteSpaceLabels`，`d84e141`）。

### 目录结构

- `internal/bridge/` — 连接 `pebble-kit/desktop`、`pebble-kit/vault` 与 `pebble-kit/autofill` 的适配器。
- `internal/server/` — Go 1.22+ `http.ServeMux` REST API、`github.com/coder/websocket` 桌面串流与 HID 接口、本地 CORS 中间件与内嵌 Web UI 托管。
- `apps/` — Apple（macOS / iOS / iPadOS SwiftUI）与 Android（Kotlin / Jetpack Compose）原生客户端。
- `web/` 与 `ui/` — React 19 + WebCodecs 网页客户端与内嵌静态资源（`ui.Assets`）。
- `cmd/pebble-remote-desktop/` — 独立 CLI 与守护进程入口。

## 快速开始

```bash
# 运行全部测试（含竞态检测）
make test

# 构建独立 CLI 二进制文件（dist/pebble-remote-desktop）
make build

# 启动本地服务并打开 Web UI
./dist/pebble-remote-desktop --addr 127.0.0.1:7890 --open

# 打包可双击运行的 macOS 应用（dist/PebbleRemoteDesktop.app）
make app
```

### 常用 CLI 参数

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--addr` | `127.0.0.1:7890` | HTTP / WebSocket 监听地址 |
| `--data-dir` | `~/.pebble-remote-desktop` | 加密密码库与网格身份存储目录 |
| `--open` | `false` | 启动后自动在默认浏览器打开 Web UI |
| `--version` | `false` | 打印版本信息并退出 |

## HTTP 与 WebSocket API

- `GET /api/health` — 健康检查（`ok`、`app`、`version`）。
- `GET /api/info` — 主机名、系统/架构、节点 ID、macOS 权限与显示器列表。
- `GET /api/desktop/displays` — 当前活跃显示器列表。
- `GET /api/desktop/frame?display=<id>` — 实时 JPEG 截屏（若缺少屏幕录制权限返回 `503` 与 `permissionRequired`）。
- `WS /ws/desktop?display=<id>&fps=<int>` — 二进制帧流 + JSON HID 输入（`mouse_move`、`mouse_down`、`mouse_up`、`mouse_wheel`、`key_down`、`key_up`、`type_text`）。
- `GET /api/vault/items` — 脱敏密码库元数据列表（永不返回明文密钥）。
- `POST /api/vault/items` — 创建加密密码库条目（`201`）。
- `DELETE /api/vault/items/{id}` — 软删除密码库条目。
- `GET /api/vault/items/{id}/totp` — 实时 6 位 TOTP 动态口令与剩余秒数。
- `POST /api/autofill/probe` — 探测当前前台辅助功能焦点及焦点哈希。
- `POST /api/autofill/match` — 为当前焦点上下文排序匹配候选凭据。
- `POST /api/autofill/challenge` — 签发一次性限时填充挑战令牌。
- `POST /api/autofill/execute` — 经明确确认后执行零剪贴板自动填充。
- `GET /api/autofill/audit` — 查询近期自动填充审计日志。

## 许可证

MIT-NC + No Claude（禁止商用、禁止 Anthropic/Claude 使用）— 详见 [LICENSE](LICENSE)。

本项目依据欧盟指令 (EU) 2019/790 第 4(3) 条保留全部文本与数据挖掘（TDM）权利（详见 [`.well-known/tdmrep.json`](.well-known/tdmrep.json)），并明确将 Anthropic, PBC 及所有 Claude 爬虫、工具与系统排除在任何许可授权之外。
