# 原生客户端开发规范与静态门禁（pebble-remote-desktop）

> **触发条件**：**仅在修改 `apps/apple` 或 `apps/android` 时阅读与生效。**
>
> **范围区分**：若改动仅涉及单端非 UI 底层能力（网络、发现、Keystore/Keychain、编解码、日志或编译优化），且**零布局、零样式、零页面结构与交互变动**，只需完成该端编译、单测及对应能力验证，**不触发**双端同步与视觉回归。

## 1. 双端一致与布局覆盖

- 对 Apple 原生客户端（`apps/apple/PebbleRemoteDesktop`）或 Android 原生客户端（`apps/android`）的页面结构、顶栏/按钮样式、导航入口、设置页或字号/间距变更，**严禁单端提交**，必须在同一次任务中对照另一端同步更新。
- 原生端必须同时覆盖**手机窄屏**（iPhone / Android 手机竖屏）与**宽屏**（macOS / iPadOS / Android 平板横屏）两种布局，只按视口尺寸 / `horizontalSizeClass` 分支，不按设备类型硬编码业务视图分支。

## 2. 6 档语义字号规范

严格遵循 `DESIGN.md` 第 3 节的 6 档语义字号，禁止在业务视图中散落硬编码点值或绕过系统字号缩放：

- **iOS / iPadOS 原生**：对齐 Apple iOS HIG Dynamic Type 标尺（`.caption` / `.subheadline` / `.body` / `.headline` / `.title3` / `.title2`）。
- **macOS 原生**：对齐 Apple macOS HIG 标尺（`11 / 12 / 13 / 13 / 15 / 17 pt`）。
- **Android 原生**：对齐 Google Material 3 Type Scale（`12 / 14 / 16 / 16 / 20 / 22 sp`），统一通过 `MaterialTheme.typography` / `PebbleTheme` 语义档位引用。
- 确需例外的纯图标尺寸或特殊数字徽标须在行尾标注 `nativecheck:allow` 并注明理由。

## 3. 原生写法优先与 Apple 三端单源边界

- **Apple 三端单源（`apps/apple/PebbleRemoteDesktop/`）**：
  - 业务视图（`Views/*.swift`）**禁止出现 UI 级 `#if os(macOS)` / `#if os(iOS)`**，仅按 `horizontalSizeClass` 分支；操作系统能力差异统一收口在 `Core/`、`Design/Platform.swift`、`Design/PebblePrimitives.swift`、`PebbleRemoteDesktopApp.swift`。
  - 优先使用原生 `NavigationSplitView`、`.toolbar`（`ToolbarItem`）、`.sheet` / `.popover`、`.confirmationDialog` / `.alert`、`Form`、`LabeledContent`、`Toggle`、`Picker`、`.swipeActions`、`ContentUnavailableView`。
  - 禁止用 `.buttonStyle(.plain)` + 手绘 `Capsule` 伪造原生按钮；纯图标按钮须补齐 `.accessibilityLabel(...)`。
- **Android 原生（`apps/android/`）**：
  - 严格使用 Material 3 原生 `NavigationRail` / `NavigationBar`、`TopAppBar`、`ModalBottomSheet`、`AlertDialog`、`DropdownMenu`、`Button` / `TextButton`、`Switch`、`OutlinedTextField`。
  - 交互控件严格遵守 `48×48 dp` 最小触控热区，禁止给 `IconButton` 或可点击 `Box` 外层叠加 `<48.dp` 的尺寸约束，禁止覆盖 `LocalMinimumInteractiveComponentSize`。
  - 禁止使用已弃用的 `LocalClipboardManager` 与 M2 `Divider(`（统一使用 `HorizontalDivider` 与 `ClipboardManager` 辅助函数）。
  - 图标统一经 `PebbleIcons` 语义常量引用，严禁语义错配（如扫码须用 `QrCodeScanner`、Vault 须用 `Lock`、SSH 密钥须用 `Code`）或留存未使用的死图标资源。

## 4. 提交前静态门禁

```bash
make check-ui
```

`make check-ui` 串联执行 `make check-native`、`make check-web`、`make check-i18n`：

- **`make check-native`**：校验 Apple Bundle ID、业务视图零 `#if os(...)`、无硬编码字号、纯图标按钮无障碍标签、Android M3 废弃 API 与 `48dp` 触控热区。
- **`make check-web`**：校验无外部字体、无未定义 CSS `var(--*)`、非 `tokens.css` 零硬编码 hex/`px` 字号、WCAG AA `>= 4.5:1` 对比度、`:focus-visible` 与 `prefers-reduced-motion`、HTML5/WAI-ARIA 语义。
- **`make check-i18n`**：校验 `i18n/en.json` 与 `i18n/zh-CN.json` 结构与键集对齐、无客户端/后端硬编码中文泄漏、英文资源零 CJK、静态 `t("...")` 引用键全部存在。
