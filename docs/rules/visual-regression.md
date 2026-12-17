# UI 改动截图自审与视觉回归规范（pebble-remote-desktop）

> **触发条件**：**仅当改动涉及 `web/` 或原生客户端（`apps/apple` / `apps/android`）的 UI、布局、样式、主题、导航、弹窗或可见交互，或涉及 Wails 桌面壳时，按受影响端与改动范围执行。**
>
> **免除范围**：纯后端、协议、构建脚本、静态门禁、纯文档改动，以及零布局/样式/交互变动的单端底层改动，**一律不做视觉回归，也不生成截图报告**。

## 1. 总原则

- **只截改动部分**：单页、单组件或局部交互改动，仅截取受影响页面与状态（浅/深色、宽/窄屏边界），不顺手截取未改动页面。
- **隔离运行**：所有本地回归必须在临时数据目录与随机空闲端口运行，严禁污染宿主机默认配置、配对凭证或常驻服务。
- **零带病交付**：提交前必须打开真实渲染截图目视自审，重点核对：
  1. 浅/深色背景与卡片层次（`--page` / `--card` / 中性灰边界），无全局误染彩色；
  2. 6 档字号符合 `DESIGN.md` 标尺，无异常放大/缩小或溢出；
  3. 窄屏（`375pt` / `390×844` / `≤820px`）下零文字截断、零水平溢出；
  4. 系统状态栏、底部手势条、macOS 红绿灯安全区及远程桌面深色舞台悬浮胶囊无遮挡；
  5. 高危操作（删除凭据、撤销配对设备、退出网络）收纳于 `•••` 菜单并经二次确认弹窗执行。

## 2. Web 与 Wails 桌面壳自审

- 静态与布局门禁：
  ```bash
  make check-web
  make check-web-layout
  make web
  ```
- 真实浏览器截图自审：使用隔离无头浏览器分别在桌面宽屏（`1440×900`）与移动窄屏（`390×844`）下覆盖浅色与深色主题，核对主机列表、远程桌面深色舞台、Vault 与设置页。
- Wails 桌面壳改动：额外执行 `make verify-wails`，在临时数据目录启动窗口核对原生标题栏拖拽、系统托盘图标与 Windows/macOS 窗口控制按钮。

## 3. Apple 与 Android 原生客户端自审

- **macOS 原生**：执行 `make app` 构建内嵌 Go sidecar 的 `dist/PebbleRemoteDesktop.app`，在隔离环境启动后核对 `NavigationSplitView` 侧栏、工具栏、浅/深色主题与菜单栏模板图标（桌面屏幕 + Pebble 剪影）。
- **iOS / iPadOS**：通过 `xcodebuild` 编译模拟器包并用 `xcrun simctl io <udid> screenshot` 覆盖 iPhone 窄屏与 iPad 宽屏的浅/深色界面；收尾时关闭本会话新拉起的模拟器。
- **Android**：通过 `make android-apk` 或 Release 变体安装到测试设备/模拟器，经 `adb exec-out screencap -p` 核对手机竖屏与平板横屏布局、状态栏图标及 Material 3 触控热区。

## 4. 图标一致性门禁

任何修改 App Icon、菜单栏模板图标、Android 状态栏矢量图标、Web Favicon 或 Windows `.ico`/`.syso` 的任务，必须通过单一事实源脚本重新生成并校验：

```bash
python3 scripts/sync_icons.py
make check-icons
```
