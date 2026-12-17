# 本地开发、构建入口与发版规范（pebble-remote-desktop）

> **触发条件**：当需要初始化隔离 Worktree、按模块编译/运行单测、校验 Wails/图标/版本，或准备正式发版时阅读本文件。

## 1. 按改动范围选择构建与单测入口

只构建和验证与当前任务直接相关的模块，不要为无关改动跑全端编译：

| 改动模块 | 构建与单测命令 |
|---|---|
| 新建 Git Worktree 环境初始化 | `make worktree-bootstrap`（在隔离 worktree 中复用/安装 `web/node_modules` 并校验 `../pebble-kit` 可达） |
| Go 后端 / 协议 / 静态门禁（`cmd/`、`internal/`） | `make vet && make test`；单跑门禁：`make check-arch`、`make check-i18n`、`make check-web`、`make check-native` |
| Web 前端（`web/`） | `make web`、`make test-web`、`make check-web`、`make check-web-layout` |
| Wails v3 桌面壳（`cmd/pebble-remote-desktop-wails/`） | `make verify-wails`（验证 `-tags wails` 编译与测试，及 `GOOS=windows` 交叉编译）；完整 Windows GUI：`make windows-gui` |
| 图标单一事实源（`scripts/generate-icons.swift`、`scripts/sync_icons.py`） | macOS 重新生成：`python3 scripts/sync_icons.py`；全平台纯 Python 校验：`make check-icons` |
| macOS 原生应用（`apps/apple`） | `make app`（编译 Go sidecar + `xcodebuild` 构建原生 `dist/PebbleRemoteDesktop.app` 并嵌入 sidecar 与签名） |
| iOS / iPadOS 原生应用（`apps/apple`） | `make ios-install`（真机安装）；归档与 TestFlight：`make ios-archive`、`make ios-export`、`make ios-testflight` |
| Android 原生应用（`apps/android`） | `make android-apk`；单测：`cd apps/android && ./gradlew testDebugUnitTest` |

## 2. 隔离 Worktree 与上游 `pebble-kit` 协作

- 所有并行功能开发与审查修复必须在独立 `git worktree` 中进行，严禁直接在主工作区混改或跨分支污染状态。
- 核心桌面采集、V2 视频流、输入控制、Mesh 与 Vault 协议统一来自上游 `../pebble-kit`；修改共享协议后执行 `../pebble-kit/scripts/sync-consumers.sh --test` 确认无漂移。
- `go.work` / `go.work.sum` 已列入 `.gitignore`，本地联调可按需使用但禁止提交。

## 3. 版本号单一事实源与 Apple `Version.xcconfig`

- 全仓版本号与构建号由根目录 [`version.json`](../../version.json) 统一管理，通过 `make version-check` / `make version-sync` 同步至各端。
- Apple Xcode 工程（`apps/apple/PebbleRemoteDesktop.xcodeproj/project.pbxproj`）通过 `apps/apple/Config/Version.xcconfig` 继承 `MARKETING_VERSION` 与 `CURRENT_PROJECT_VERSION`，禁止在 `project.pbxproj` 中写入硬编码版本覆盖。

## 4. 正式发版与签名门禁

- 完整发版流程、SemVer 递增与自动发版阈值见 [`docs/rules/release-and-versioning.md`](release-and-versioning.md)。
- **零静默降级**：非 Draft 的正式 Release（`.github/workflows/release.yml`）中：
  - `build-desktop-linux-win` 必须先完成 `web/` 前端构建（`npm ci && npm run build`）再编译 `PebbleRemoteDesktop.exe`，确保 Wails 嵌入最新静态资源；
  - macOS Developer ID 签名/公证凭据缺失或 Android Release Keystore 凭据缺失时，非 Draft 正式发版必须显式失败，严禁静默降级为 ad-hoc 或 debug 签名。
