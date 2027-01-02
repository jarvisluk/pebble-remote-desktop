# 版本号管理与发版流程（Release Runbook）

> **触发条件**：当需要调整 Pebble Remote Desktop 版本号、检查多端版本一致性、打发版 tag 或执行本地/CI 打包发布时阅读本文件。

## 1. 版本号规范（SemVer + 单调构建号）

全仓统一使用 **Semantic Versioning 2.0.0**、单调递增整数 `build`（从 `1` 起步）以及**互联兼容下限 `compat`**，单一真源为根目录 [`version.json`](../../version.json)：

```json
{
  "version": "1.0.0",
  "build": 1,
  "compat": {
    "minPeerVersion": "1.0.0",
    "minNodeVersion": "1.0.0",
    "minClientVersion": "1.0.0"
  }
}
```

- **正式版**：`X.Y.Z`（例如 `1.0.0`、`1.1.0`），对应 Git Tag `vX.Y.Z`。
- **预发布通道**：`X.Y.Z-alpha.N`、`X.Y.Z-beta.N`、`X.Y.Z-rc.N`（例如 `1.1.0-rc.1`），对应 Git Tag `vX.Y.Z-rc.1`；发布到 GitHub Release 时自动标记为 `prerelease`。
- **互联兼容下限（`compat`）**：
  - `minPeerVersion`：对等 Mesh 节点允许互通与配对的最低版本。
  - `minNodeVersion`：远端主机节点允许连接与桌面流调度的最低版本。
  - `minClientVersion`：Web / Apple / Android 客户端的最低推荐兼容版本。
  - **发版抬升策略**：
    - `patch`（`X.Y.Z`）：默认不抬升 `compat`，保持向后兼容；
    - `minor`（`X.Y.0`）：无跨机协议破坏性变更时保持兼容窗口；存在不兼容协议变更时，通过 `python3 scripts/version.py bump minor --min-peer X.Y.0 --min-node X.Y.0` 或 `--raise-compat` 显式抬升；
    - `major`（`X.0.0`）：破坏性大版本默认随发版抬升 `compat`；
    - CI 的 `make version-check` 强制校验三项下限均 `<= version` 且全端版本零漂移。
- **Apple 适配规则**：App Store / TestFlight 不允许 `CFBundleShortVersionString` / `MARKETING_VERSION` 携带 `-rc.1` 等预发布后缀，因此 [`scripts/version.py`](../../scripts/version.py) 会自动将 `<base>`（`X.Y.Z`）写入 `MARKETING_VERSION`（Bundle ID 统一 `com.jarvislu.pebble-remote-desktop`），并通过递增 `CURRENT_PROJECT_VERSION`（`build`）区分同一版本的不同构建包。

## 2. 单一真源同步目标

执行 `python3 scripts/version.py sync`（或 `make version-sync`）会自动同步以下文件，禁止手动分散修改：

| 目标文件 | 同步字段 | 来源字段 |
|---|---|---|
| [`web/package.json`](../../web/package.json) & [`web/package-lock.json`](../../web/package-lock.json) | `version` | `version` |
| [`apps/apple/PebbleRemoteDesktop.xcodeproj/project.pbxproj`](../../apps/apple/PebbleRemoteDesktop.xcodeproj/project.pbxproj)（或 `apps/apple/Config/Version.xcconfig`） | `MARKETING_VERSION` / `CURRENT_PROJECT_VERSION` | `base` / `build` |
| [`apps/android/version.properties`](../../apps/android/version.properties) | `VERSION_NAME` / `VERSION_CODE` | `version` / `build` |
| `build/darwin/Info.plist`（存在时） | `CFBundleShortVersionString` / `CFBundleVersion` | `base` / `build` |

> Go 服务端与 Wails 壳通过 `Makefile` 与 `scripts/release/build-desktop.sh` 的 `-ldflags "-X main.version=$(VERSION)"` 注入版本号。

## 3. 日常版本命令

```bash
# 查看当前版本与构建号
make version
python3 scripts/version.py show --json

# 校验所有端版本是否与 version.json 一致（CI 必检）
make version-check

# 仅同步 version.json 到各端文件
make version-sync

# 根据 Conventional Commits 预览下一次应升的版本号与自动发版进度（不修改文件）
make version-plan
python3 scripts/version.py plan --auto-release-threshold 30 --json

# 仅在显式人工发版需要时手动递增版本号（日常本地合入 main 不再执行 make bump）
make bump
make bump BUMP=minor BUMP_ARGS="--raise-compat"

# 预览手动升级结果与 Changelog（不修改文件）
./scripts/release/prepare.sh minor --dry-run
```

## 4. 自动发版规则与流程（远端节奏发版 + 滚动 Release PR）

### 4.0 本地合入 `main` 不执行 `make bump` 与全端重装

- **发版与版本号跟随远端节奏**：本地合入 `main` 不再执行 `make bump` 或触发全端发版打包/重装，发版与版本号统一交由远端 GitHub Actions（`.github/workflows/release-pr.yml` / `release.yml`）与 Xcode Cloud 节奏完成。
- **按需单端增量构建**：仅在用户显式要求真机/本机体验某端时才按需增量编该单一端；Apple worktree 验证必须复用预热 `DerivedData`（`--warm-xcode`），禁止空白 `/tmp/*-dd`；遵循构建并发 v2.0 规范（**三层原生配置** + **4 把层 A 正确性互斥锁**，高配开发机 MBP 48GB 不设全局算力槽位锁）。
- **幂等保护**：仅在显式人工发版提前运行过 `make bump` 时，`version.py plan` 会检测到 `version.json` 已高于上一个 `v*` tag，自动返回 `bump: "current"`（`reason: "already_bumped"`），**绝不二次递增版本号**。

### 4.1 阈值自动发版与滚动 Release PR 流程

日常向 `main` 推送时，[`.github/workflows/release-pr.yml`](../../.github/workflows/release-pr.yml) 会根据上次 `v*` tag 至 `HEAD` 的 Conventional Commits 计算最高升级级别（若 `version.json` 已在本地单调递增，则沿用当前版本不重复跳号）与**累计可发布提交数**（`releasableCount = breaking + feat + fix`，含 `perf` / `revert`；不含 `docs`/`chore`/`refactor`/`test`/`ci`/`build`/`[skip release]` 与本地版本 bump 提交）：

| 提交类型 / 标记 | `0.x.y` 早期阶段 | `1.0.0+` 稳定期 | 计入自动发版次数 | 说明 |
|---|---|---|---|---|
| `feat!:` / `fix!:` / `BREAKING CHANGE:` | **Minor**（不自动跳 `1.0.0`） | **Major** | **是** | 破坏性变更 |
| `feat:` / `feat(scope):` | **Minor** | **Minor** | **是** | 新功能、UI 变更、对外能力 |
| `fix:` / `perf:` / `revert:` | **Patch** | **Patch** | **是** | 缺陷修复、性能优化、回滚 |
| `docs:` / `chore:` / `refactor:` / `style:` / `test:` / `ci:` / `build:` | **不触发** | **不触发** | **否** | 静默跳过，不计入自动发版次数 |
| 提交含 `[skip release]` / `[no-release]` | **跳过该提交** | **跳过该提交** | **否** | 显式排除触发发版与计数 |

- **达阈值自动发版（默认 `30` 次）**：
  - 当 `releasableCount >= AUTO_RELEASE_THRESHOLD`（默认 `30`，可在 GitHub 仓库 `Settings → Secrets and variables → Actions → Variables` 配置 `AUTO_RELEASE_THRESHOLD` 覆盖；设为 `0` 可关闭自动发版、仅保留人工合并 Release PR）时，工作流自动在 `main` 上同步版本号与 `CHANGELOG.md`、提交 `chore(release): vX.Y.Z`、先推送 `main` 再推送附注 tag `vX.Y.Z`（若检测到并发推送则让位给队列中最新 run，绝不推孤儿 tag；若受分支保护拒绝直推则自动回退到 Release PR），自动关闭旧的 `release-pr/main` PR，并直接通过 `workflow_call` 调用 [`.github/workflows/release.yml`](../../.github/workflows/release.yml) 完成多端打包、TestFlight 上传、GitHub Release 发布与 `update-manifest` 更新。
- **未达阈值维护滚动 Release PR（支持提前手动合并）**：
  - 当 `releasableCount < AUTO_RELEASE_THRESHOLD` 时，工作流维护唯一滚动 PR（分支 `release-pr/main`，标题 `chore(release): vX.Y.Z`），在 PR 描述中展示当前累计进度；如需提前发版，直接合并该 PR（或在 GitHub Actions 手动运行 `Auto Release` 并勾选 `auto_release: true`）即可立即打 tag 并触发全端发布。
- **前置仓库开关（一次性配置）**：需在 GitHub 仓库 `Settings → Actions → General → Workflow permissions` 勾选 **Allow GitHub Actions to create and approve pull requests**。

### 4.2 手动在 `main` 分支准备发布提交与 Tag

在工作区干净的 `main` 分支运行：

```bash
# 常规版本发布（patch / minor / major / current）
make release-prepare BUMP=minor
make release-prepare BUMP=current   # 已通过 make bump 提前递增时直接按当前版本打 tag

# 同步抬升互联兼容下限
make release-prepare BUMP=minor RELEASE_ARGS="--raise-compat"

# 预发布通道（默认基于下一个 minor 生成 X.Y.0-rc.1；可通过 RELEASE_ARGS="--base patch" 覆盖）
make release-prepare BUMP=rc
make release-prepare BUMP=patch     # 从 X.Y.0-rc.N 毕业为正式版 X.Y.0

# 仅递增 build 号（例如热修复重传 TestFlight）
make release-prepare BUMP=build
```

`prepare.sh` 会自动完成：工作区洁净检查 → `version.py check` → 更新 `version.json` 与所有目标文件 → 基于 Conventional Commits 更新 `CHANGELOG.md` → 创建 `chore(release): vX.Y.Z` 提交 → 创建附注 tag `vX.Y.Z`。

确认无误后推送分支与 tag，即可触发 `.github/workflows/release.yml` 自动构建并发布 GitHub Release，同时将静态更新清单 `update.json` 推送到独立 orphan 分支 `update-manifest`（在 GitHub UI 中将草稿发布、编辑或删除 Release 时也会由 `.github/workflows/update-manifest.yml` 自动同步）：

- **Latest 保护守卫**：`.github/workflows/release.yml` 仅当目标版本为正式版且高于所有已发布正式版时才标记为 GitHub `Latest`（`--latest=true`），重跑旧 tag 显式传入 `--latest=false` 避免抢占最新标签。
- **CI 幂等性**：若某 tag 已正式发布且包含 `SHA256SUMS.txt`，tag 推送触发的 `release.yml` 会检测到 `already_published=true` 并优雅跳过。

```bash
git push origin main v1.0.1
```

### 4.3 发版产物矩阵

| 产物 | 生成入口 | 说明 |
|---|---|---|
| `pebble-remote-desktop_<ver>_linux_amd64.tar.gz`<br>`pebble-remote-desktop_<ver>_linux_arm64.tar.gz`<br>`pebble-remote-desktop_<ver>_windows_amd64.zip`<br>`pebble-remote-desktop_<ver>_windows_arm64.zip`<br>`pebble-remote-desktop_<ver>_darwin_arm64.tar.gz` | `make release-desktop` | 跨平台独立 `pebble-remote-desktop` 二进制压缩包 |
| `PebbleRemoteDesktop_<ver>_macos_arm64.app.zip` | `make app` | macOS 原生 `PebbleRemoteDesktop.app`（内嵌 Go sidecar） |
| `PebbleRemoteDesktop_<ver>_android.apk` | `make release-android` | Android Release APK |
| `PebbleRemoteDesktop_<ver>_ios_unsigned.ipa` | `make release-ios-ipa` | iOS / iPadOS 无签名 Release IPA（随 GitHub Releases 附带） |
| `PebbleRemoteDesktop-iOS-<ver>.xcarchive` | `make release-ios` / `make ios-testflight` | 签名版 Xcode Archive / TestFlight 分发（CI 在配置 `APPLE_ASC_KEY_*` 且非草稿发版时自动上传 TestFlight） |
| `SHA256SUMS.txt` | `make release-checksums` | 全量发布产物 SHA-256 校验清单 |

## 5. GitHub Secrets 与 Variables 配置

| 名称 | 类型 | 用途 |
|---|---|---|
| `PEBBLE_KIT_DEPLOY_KEY` | Secret（必配） | 拉取私有依赖 `jarvisluk/pebble-kit` 的 SSH Deploy Key |
| `AUTO_RELEASE_THRESHOLD` | Repository Variable（可选，默认 `30`） | 距上次 `v*` tag 累计多少次可发布提交后自动发布 GitHub Release；设为 `0` 可关闭自动发版、仅保留 Release PR |
| `ANDROID_KEYSTORE_BASE64` / `ANDROID_KEYSTORE_PASSWORD` / `ANDROID_KEY_ALIAS` / `ANDROID_KEY_PASSWORD` | Secret（可选） | Android Release APK 签名密钥库（未配置时回退 debug 签名） |
| `APPLE_TEAM_ID` / `APPLE_IOS_BUNDLE_ID` | Repository Variable（可选） | 覆盖 iOS TestFlight 上传默认的 Apple Developer Team ID（`9SK9K2BH23`）与 Bundle ID（`com.jarvislu.pebble-remote-desktop`） |
| `APPLE_ASC_KEY_BASE64` / `APPLE_ASC_KEY_ID` / `APPLE_ASC_ISSUER_ID` | Secret（可选） | iOS TestFlight 上传专用 App Store Connect API Key（未配置时跳过 TestFlight，仍发布无签名 IPA） |
