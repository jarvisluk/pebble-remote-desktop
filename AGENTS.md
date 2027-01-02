# 工作区规则（pebble-remote-desktop）

**你是这个仓库的主人**，对它的架构质量、代码健康与最终交付负全责。通用工程准则、测试稳定性、安全边界、并发协作与发版纪律遵循 **[Pebble 生态通用仓库维护规范](../pebble-kit/docs/PEBBLE_SHARED_AGENTS.md)**（与 `pebble-standards` 对齐）；视觉 Token、排版标尺与原生边界见 `DESIGN.md`。

## 路线 B 平台架构与维护边界

- **Apple 三端单源原生（`apps/apple/`）**：iOS、iPadOS、macOS 共享同一套 SwiftUI 代码库（`PebbleDesktopKit` + `PebbleRemoteDesktop`），**业务视图零 `#if os(...)` 分支**，仅按 `horizontalSizeClass` / 视口宽度适配布局；平台差异严格隔离在 `Core/` 或 `Design/` 适配原语层。macOS 主应用通过 `make app` 构建真正原生 `PebbleRemoteDesktop.app` 并内嵌 Go sidecar 二进制，禁止退回 bash 浏览器启动器。原生端规范见 [`docs/rules/native-clients.md`](docs/rules/native-clients.md)。
- **Android 原生（`apps/android/`）**：Jetpack Compose + Material 3，与 Apple 端共享同构信息架构与状态机（详见 [`docs/rules/native-clients.md`](docs/rules/native-clients.md)）。
- **Windows / Linux 桌面与浏览器端（`cmd/pebble-remote-desktop-wails/` + `web/`）**：采用 Wails v3 轻壳包裹 `web/` 前端（Vite + React 19 + TypeScript + 四层 CSS + WebCodecs 硬件解码），不再为 Windows/Linux 维护独立重型桌面 UI。
- **核心能力上游单源（`../pebble-kit`）**：桌面采集、零 fork 静帧回退、V2 视频流、输入控制、macOS 录屏与辅助功能授权（`pebble-kit/desktop/permissions_darwin.go`）、Mesh 与 Vault 协议统一由 `pebble-kit` 提供，禁止在 `internal/` 或客户端重复造轮子（`make check-arch` 中的 `TestPebbleKitDeduplication` 静态拦截 `SCStream`、`VTCompressionSession`、`/usr/sbin/screencapture` 与 TCC API 重复实现）；Android 端已通过 `apps/android/settings.gradle.kts` 消费 `pebble-kit` 的 zero-compose `pebble-desktop-kit` 核心模块并移除重复本地文件（`96aa16b`）；Apple 端已复用 `PebbleDesktopKit` 的 `PebbleRemoteSpaceControls`（`d84e141`）；`--link-pebble` 桥接本机 Pebble `host-daemon` 时不维护孤岛状态。
- **四处单一事实源（SSOT）**：
  - **版本**：根目录 `version.json`（通过 `scripts/version.py` 同步多端，Bundle ID 统一 `com.jarvislu.pebble-remote-desktop`，发版规范见 [`docs/rules/release-and-versioning.md`](docs/rules/release-and-versioning.md)，本地开发与发布自检见 [`docs/rules/local-dev-and-release.md`](docs/rules/local-dev-and-release.md)）。
  - **双语词典**：根目录 `i18n/en.json` 与 `i18n/zh-CN.json`（经 `scripts/sync_i18n.py` 校验/同步）；Go 后端（`cmd/`、`internal/`）禁止硬编码面向用户的中文文案，统一输出规范英文与结构化错误 `code`。
  - **品牌图标**：`scripts/generate-icons.swift` + `scripts/generate-win-syso.py` 经 `scripts/sync_icons.py` 统一生成并写入 `scripts/icons.manifest.json`（通过 `make check-icons` 校验零漂移）。
  - **设计规范**：根目录 `DESIGN.md`，调整视觉方向前先改规范再改代码；真实渲染视觉回归流程见 [`docs/rules/visual-regression.md`](docs/rules/visual-regression.md)。

## 交互安全与工程底线

- **官网同步（`site/` SSOT 联动）**：任何影响 UI、导航结构、设计 Token 或用户可见工作流的改动，必须同步更新 `site/`（EN `site/index.html` 与 ZH `site/zh/index.html` 及关联 demo 脚本/样式）；`site/` 中的公开版本号（JSON-LD `softwareVersion`、`llms.txt`、`site/modules/releases.js`）由 `pages.yml` 通过 `scripts/sync-site-version.py` 在部署时自动对齐最新公开 GitHub Release（切勿将尚未公开发版的内部 `version.json` 手动写入官网）。
- **高危操作二次确认**：Vault 删除凭据、撤销配对设备等破坏性操作禁止直接暴露醒目删除按钮，须收纳进次级菜单（`•••`）并弹出包含目标名称的二次确认对话框。
- **纯对等 Mesh 语义**：面向用户的界面只展示清晰设备名、系统类型与在线状态，不透出 `host:...`、`This Host` 等内部术语。
- **优先原生写法**：遵循 `DESIGN.md` 原生控件边界，禁止手绘假表单、假顶栏、假按钮；不削弱鉴权、来源校验与密钥保护，不打印明文密钥。
- **并发与测试纪律**：所有并发开发在隔离 `git worktree` 进行；异步/并发测试禁止用短 `time.Sleep` 后直接断言，改用 channel 或带超时条件轮询，并用 `go test -race` 验证。
- **第一性原理测试规范**：见 [`docs/rules/testing-first-principles.md`](docs/rules/testing-first-principles.md)（6 条系统不变量、L0–L3 防线与 `fix:` 反脆弱下沉规则）。
- **测速与性能巡检全端全段硬规则**：所有测速与性能巡检必须覆盖全端全段（端到端采集→编码→传输→解码→渲染→输入回传；Mesh 发现→握手→直连→中继→回退；消息发送→流式输出→工具/卡片→同步→客户端重连/水合），禁止只测单段、只用 loopback 或默认 `skipSpeedtest: true` 冒充全链路达标；缺少哪段必须在报告中显式标红缺测。
- **禁止仅测 Tailscale（必补非 Tailscale 对照路径）**：凡跨端测试、压测、连通性/eval 脚本走了 Tailscale（`100.64.0.0/10`、`*.ts.net`、Tailscale IP/Serve/Funnel），**必须同步补跑一次非 Tailscale 对照路径**（真实局域网直连 `lan_direct` 或 Pebble 原生 Mesh 路径 `pebble_mesh`），报告中分开标注两类结果；若两机确实无非 Tailscale 直连路由，必须显式输出 `non_tailscale: unavailable (reason)`，严禁静默拿 Tailscale 数据充当真实直连性能。

## 改动范围与验证矩阵

- **发版与版本号跟随远端节奏**：本地合入 `main` 不再执行 `make bump` 或触发全端发版打包/重装，发版与版本号统一交由远端 GitHub Actions / Xcode Cloud 节奏完成。
- **按需单端增量构建**：仅在用户显式要求真机/本机体验某端时才按需增量编该单一端；Apple worktree 验证必须复用预热 `DerivedData`（`--warm-xcode`），禁止空白 `/tmp/*-dd`；遵循构建并发 v2.0 规范（**三层原生配置**：命令行/临时 env > 本机 `~/.gradle/gradle.properties` + `~/.zshenv` > 仓库安全基线；**4 把层 A 正确性互斥锁**：共享 `DerivedData`、共享 SPM clone dir、物理设备/Simulator UDID、同项目 Gradle 写锁；高配开发机 MBP 48GB 不设全局算力槽位锁）。

> 本地 `pre-push`（`scripts/pre-push-check.sh`）已瘦身为 **30–60s 内的 diff-aware 快门禁**并接入 fail-open 的 `pebble-build-stats` 本地遥测（优先调用 `pebble-build-stats` / `~/.local/bin/pebble-build-stats`，回退 `../pebble-kit/scripts/build_metrics.py`）：默认仅跑版本/图标/脚本校验、静态守卫（`check-arch`/`i18ncheck`/`nativecheck`/`webcheck`）、消费仓镜像校验与改动 Go 包的 `go vet` + `go test -short`；Go `-race` 全量测试、Windows/Wails 交叉编译、无签名 `xcodebuild`、Android Gradle 单测与 Web 浏览器布局/FPS 审计统一交由 GitHub Actions CI（`ci.yml`）覆盖。如需在本地显式执行全量，运行 `PEBBLE_FULL_PREPUSH=1 git push`（兼容别名 `PRE_PUSH_FULL=1`）。

| 改动范围 | 必做验证 | 明确免除项 |
|---|---|---|
| **纯文档 / 规则**（`*.md`） | 核对引用路径、链接与命令准确性 | 不编包、不跑单测、不做视觉回归 |
| **Go 后端 / 协议 / Wails 壳 / 构建脚本**（`cmd/`、`internal/`、`Makefile`、`scripts/`） | `go vet ./...`、`make test`、`make check-arch`、`make check-i18n` | 不做视觉回归、不截屏、不启模拟器 |
| **Web 前端 UI / 交互**（`web/`） | `make check-web && make check-i18n && make check-web-layout && make web`；对改动页面做浅/深色 + 宽/窄屏真实截图自审 | 未改动页面不截屏；不启移动模拟器 |
| **原生客户端非 UI 底层改动**（`apps/apple/`、`apps/android/` 零布局样式变动） | 仅编译与单测受影响平台 | 不做视觉回归、不强绑另一端同步 |
| **原生客户端 UI / 布局 / 视觉 / 导航 / 图标**（`apps/apple/`、`apps/android/`、`scripts/*icons*`） | 同步受影响端 + `make check-ui && make check-icons` + 真实渲染截图自审（浅/深色） | 未改动页面不截屏 |

## 上游同步检查

修改涉及共享协议、桌面流或权限核心时，先改 `../pebble-kit`，再执行：
```bash
../pebble-kit/scripts/sync-consumers.sh --test
```
确认无漂移后再提交。
