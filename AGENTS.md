# 工作区规则（pebble-remote-desktop）

通用工程准则、测试稳定性、安全边界、并发协作、模拟器常驻策略与改动验证矩阵统一遵循 **[Pebble 生态通用仓库维护规范](../pebble-kit/docs/PEBBLE_SHARED_AGENTS.md)**（与主仓 `bot-hub/AGENTS.md` 全面对齐）。

## 平台架构与维护边界

- **桌面端与网页端统一（`ui/static/`）**：macOS、Windows、Linux 桌面端与浏览器**统一维护 `ui/static/` 这一套前端**（由 Go 守护进程内嵌提供服务），**不再单独维护原生 macOS SwiftUI 桌面界面**。
- **移动端保持双端原生**：
  - 原生 iOS：`apps/apple/`（SwiftUI + `PebbleDesktopKit`）
  - 原生 Android：`apps/android/`（Jetpack Compose）
- **核心能力一律复用 `pebble-kit`**：
  - 桌面采集、V2 视频流、输入控制、**macOS 录屏与辅助功能授权流程（`pebble-kit/desktop/permissions_darwin.go`）**、Mesh 与 Vault 协议统一由 `../pebble-kit` 提供，禁止在 `internal/server/` 或客户端重复造轮子。
  - 当通过 `--link-pebble` 关联本机 Pebble `host-daemon` 时，直接桥接本机 Pebble 的 Mesh 节点、Vault 凭据、桌面画面预览与权限接口，不维护割裂的孤岛状态。

## 交互安全与体验底线

- **高危操作二次确认**：Vault 删除凭据、撤销配对设备等破坏性操作禁止直接暴露醒目删除按钮，须收纳进次级菜单（如 `•••`）并弹出明确包含目标名称的二次确认对话框后方可执行。
- **纯对等 Mesh 语义**：面向用户的界面只展示清晰的设备名称、系统类型与在线状态，不透出 `host:...`、`This Host` 等内部实现术语。
- **视觉自审必做**：凡改动 `ui/static/`、`apps/apple/` 或 `apps/android/` 的 UI，必须通过真实渲染截图自审（iOS 使用 `iPhone Air` 模拟器并按需装机验证），命令中串联管道构建时必须使用 `set -o pipefail`。

## 上游同步检查

修改涉及共享协议、桌面流或权限核心时，先改 `../pebble-kit`，再执行：
```bash
../pebble-kit/scripts/sync-consumers.sh --test
```
确认无漂移后再提交。
