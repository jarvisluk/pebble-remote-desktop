# Pebble Remote Desktop UI 设计规范

适用于全部客户端（Apple 三端单源 SwiftUI：iOS / iPadOS / macOS；Android Jetpack Compose；Web / Wails v3 桌面端）。**本文件只定义跨页面通用的视觉 Token、排版标尺、布局骨架与原生控件边界；调整视觉方向前先更新本文件再改代码。**

## 1. 方向

纯白底、浅灰卡片、圆润、安静。全局界面（主机列表、Vault、配对、设置、诊断与弹窗）保持黑白灰中性双色底，不设全局彩色主题色；浅底表达交互选中态（`--sel`），语义色（红/紫/绿/琥珀）仅用于状态提示与危险操作，不做装饰。深色模式采用纯黑页面（`#000000`）与中性深灰卡片（`#171717`），不直接压暗浅色彩色底。远程桌面画面严格收敛在独立深色舞台（`--stage`）内部；不放问候语、常驻连接噪音或装饰性 emoji；内置简体中文与英文，默认跟随系统。

## 2. 颜色 Token

代码中只引用语义 Token，不写死色值（二维码白底与 Pebble Remote Desktop 品牌钴蓝天石 `#5A8EC8` 浅色 / `#7CB0E4` 深色、眼睛 `#1C1917` 除外）。

- **主品牌 Pebble 形象一致性**：开屏/首次配对引导页、侧栏/顶栏品牌标识、配对/自动填充/空态等核心界面的主 Pebble（默认 `seed == nil`）统一锁定为与 App Icon（`PebbleSpec`）完全一致的固定几何轮廓与表情（4 边圆润鹅卵石、`-8°` 倾角、`-14°` 胶囊眼、眼心 `(54.5, 46.0)`），跨启动保持 100% 一致；仅界面内次级陪伴 Pebble（如离线主机预览卡片舞台上跳跃的多个小 Pebble，显式传入 `seed`）按启动会话生成有机随机轮廓。

| Token | 浅色 | 深色 | 用途 |
|---|---|---|---|
| `--page` | `#ffffff` | `#000000` | 页面纯白 / 纯黑底 |
| `--card` | `#f6f6f7` | `#171717` | 侧栏、分组卡片、主机卡片、设置卡片、Vault 卡片 |
| `--float` | `#ffffff` | `#171717` | 弹窗、Sheet、下拉菜单、详情面板 |
| `--s1` | `#ededef` | `#232323` | 搜索框、悬停、次级按钮、内嵌弱块 |
| `--s2` | `#e2e2e7` | `#303030` | 分隔线、细边框、按下态、代码底 |
| `--s3` | `#d1d1d8` | `#404040` | 焦点边框、激活描边 |
| `--text` / `--text-2` / `--mute` | `#171717` / `#52525b` / `#8e8e98` | `#f3f1ee` / `#ccc7c1` / `#948e88` | 正文 / 次要说明 / 弱化提示 |
| `--accent` / `--accent-text` / `--accent-soft` | `#171717` / `#ffffff` / `#e6e6eb` | `#f3f1ee` / `#171717` / `#2a2a2a` | 全局中性主操作、焦点环与激活态 |
| `--sel` | `#e6e6eb` | `#262626` | 宽屏列表选中行 |
| `--sage` / `--sage-ink` | `#e6f6ec` / `#16a34a` | `#14261c` / `#30d158` | 在线、已授权、连接健康 |
| `--busy` / `--busy-ink` | `#f59e0b` / `#92400e` | `#ff9f0a` / `#ff9f0a` | 连接中、待授权、待人工接管 |
| `--pink` / `--pink-ink` / `--danger` | `#feecec` / `#dc2626` / `#dc2626` | `#2c1616` / `#ff6961` / `#ff453a` | 异常、离线告警、删除与撤销操作 |
| `--lilac` / `--lilac-ink` | `#ebe7fe` / `#6a55c9` | `#24203a` / `#b7aaf5` | 设备角色标、Mesh 协议标 |
| `--stage` / `--stage-pill` / `--stage-text` / `--stage-mute` | `#111110` / `#1f1d1b` / `#f3f1ee` / `#a6a09a` | `#050505` / `#232323` / `#f3f1ee` / `#9b958f` | 远程桌面深色舞台与悬浮控制胶囊 |

## 3. 字体与 6 档语义字号

- **系统字体栈**：`-apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Hiragino Sans GB", "Segoe UI", "Microsoft YaHei", sans-serif`（不引入外部 Web 字体）；等宽：`ui-monospace, "SF Mono", Menlo, Consolas, monospace`。
- **字重**：仅使用 `700`（页面/空态标题）、`600`（导航、列表主名称、按钮）、`400`（正文、输入、说明、标签）。
- **6 档语义字号**（禁止在业务视图散落硬编码点值，各端严格遵循各自平台官方原生排版标尺并原生响应系统字号缩放）：

| 档位 / Token | iOS / iPadOS（Dynamic Type） | macOS（Apple HIG） | Android（Material 3） | Web（桌面 `>820px` / 移动 `≤820px`） | 用途 |
|---|---|---|---|---|---|
| `hero` / `--fs-xl` | `.title2` (`22pt`) | `.title2` (`17pt`) | `titleLarge` (`22sp`) | `1.25rem` (`20px`) / `1.375rem` (`22px`) | 引导页与空态主标题 |
| `title` / `--fs-lg` | `.title3` (`20pt`) | `.title3` (`15pt`) | `20sp` | `1.0625rem` (`17px`) / `1.25rem` (`20px`) | 顶栏主标题、弹窗标题、详情大名称 |
| `cardTitle` / `--fs-md` | `.headline` (`17pt`) | `.headline` (`13pt`) | `titleMedium` (`16sp`) | `0.9375rem` (`15px`) / `1rem` (`16px`) | 分区标题、卡片标题、诊断指标值 |
| `body` / `--fs-base` | `.body` (`17pt`) | `.body` (`13pt`) | `bodyLarge` (`16sp`) | `0.875rem` (`14px`) / `1rem` (`16px`) | 正文（行高 `1.45–1.6`）、列表主名称、输入框 |
| `secondary` / `--fs-sm` | `.subheadline` (`15pt`) | `.callout` (`12pt`) | `bodyMedium` / `labelLarge` (`14sp`) | `0.8125rem` (`13px`) / `0.875rem` (`14px`) | 次要说明、表单标签、等宽代码、按钮文字 |
| `caption` / `--fs-xs` | `.caption` (`12pt`) | `.subheadline` (`11pt`) | `bodySmall` / `labelMedium` (`12sp`) | `0.75rem` (`12px`) | 状态字、时间、协议微标、辅助提示 |

## 4. 4px 网格间距、圆角与 Web 四层 CSS

- **间距网格**：一律使用 `4px` 倍数（`4 · 8 · 12 · 16 · 20 · 24`）；靠 `--page` 与 `--card` 底色差分区，不用厚重描边套娃；阴影仅用于浮层。
- **Web 四层样式架构**：`web/src/styles/` 按 `tokens.css` → `primitives.css` → `layout.css` → `features.css` 四层组织；业务组件内禁止静默写死静态布局、颜色与字号内联 `style`。

| 变量 | 尺寸 | 用途 |
|---|---|---|
| `--gap` | `8px` | 窗口四边留白与分栏间距 |
| `--pad` | `12px` | 卡片标准内边距 |
| `--bar` | `40px` | 桌面顶栏行高 |
| `--side-w` | `280px` | 宽屏左侧栏宽度（`≤900px` 收敛至 `248px`） |
| `--r-card` | `24px` | 侧栏、分组卡片、对话框 |
| `--r-row` | `12px` | 列表行、输入框、代码块 |
| 触控目标 | iOS `≥44pt` / Android `≥48dp` / Web `≥36px` | 按钮、输入框与可点击行最小热区 |

## 5. 跨端同构骨架与远程桌面舞台

- **同构信息架构**：全端统一四个一级分区——**主机（Hosts）**、**密码库（Vault）**、**配对（Pairing）**、**设置与诊断（Settings & Diagnostics）**。
  - **宽屏（macOS / iPadOS / Android `≥600dp` / Web `>820px`）**：左侧导航栏（`--card` 底）+ 右侧主工作区（`--page` 底）。
  - **窄屏（iOS compact / Android `<600dp` / Web `≤820px`）**：原生底部标签栏或单栈推入导航，保留系统原生返回与侧滑手势。
- **远程桌面舞台（`--stage`）**：进入单机远程桌面时采用独立深色画布，画面 `contain` 保持原始纵横比不裁切变形；舞台零常驻顶栏、零常驻底栏，闲置时仅在右/左屏幕边缘贴边显示 `3px × 46px` 半透明极隐边缘条（Scheme B1，可切换贴边侧；悬停/内滑/轻点呼出 `296px` 浮层控制中心抽屉或移动端底部 Sheet），仅在观看模式/控制权被接管、画布缩放（`>1×`）或连接中时按上下文自动浮现单条提示；键盘辅助条保持纯粹按键与修饰键，不混入非键盘会话开关。
- **高危操作与只读状态**：只读状态（在线/离线、延迟、授权态）用无底框语义文字 + `6px` 语义圆点表达；Vault 删除凭据、撤销配对设备收纳进 `•••` 菜单并经含目标名称的二次确认弹窗执行。

## 6. 原生控件边界

- **Apple（iOS / iPadOS / macOS 单源 SwiftUI）**：优先使用 `NavigationSplitView`、`.toolbar`（`ToolbarItem` 承载原生 Liquid Glass / 系统按钮）、`.sheet` / `.popover`、`.confirmationDialog` / `.alert`、`Form`、`LabeledContent`、`Toggle`、`Picker`、`.swipeActions` 与 `ContentUnavailableView`。业务视图**零 `#if os(...)`**，仅按 `horizontalSizeClass` 分支。
- **Android（Jetpack Compose）**：严格使用 Material 3 原生 `NavigationRail` / `NavigationBar`、`TopAppBar`、`ModalBottomSheet`、`AlertDialog`、`DropdownMenu`、`Button` / `TextButton`、`Switch`、`OutlinedTextField`。
- **Web / Wails v3**：使用原生语义控件（`<button>`、`<input>`、`<select>`、`<dialog>`）与四层 CSS 原语；Wails 桌面壳通过原生标题栏拖拽与系统托盘融入宿主机。
- **允许自绘范围**：仅远程桌面视频画布与悬浮控制胶囊、Pebble 鹅卵石标识、二维码渲染与网络拓扑/延迟小图。

## 7. 动效

统一使用 `:root` / 跨端 `PebbleMotion` Token（与 `bot-hub` §8 对齐）：`--ease-out: cubic-bezier(.22, 1, .36, 1)`、`--ease-sheet-in: cubic-bezier(.16, 1, .3, 1)`、`--ease-sheet-out: cubic-bezier(.32, .72, 0, 1)`、`--dur-fast: 150ms`、`--dur-view: 220ms`、`--dur-panel: 250ms`、`--dur-sheet: 340ms`、`--dur-ambient: 1800ms`，并全面遵循 `prefers-reduced-motion: reduce` / `accessibilityReduceMotion` / `ANIMATOR_DURATION_SCALE`。窗口不可见、最小化或应用切入后台时立即暂停一切持续动画与实时预览流，确保闲置零占用。

| 场景 | 动效 |
|---|---|
| 远程桌面连接进度与首帧定影 | 深色舞台（`--stage`）内采用 3 节点连续进度条（`Handshake 34% → Decoding 78% → Ready 100%`，`4px` 细轨、`--stage-connect` `#5A8EC8`/`#7CB0E4` 填充与柔和流光，就绪切换绿锁态）；首帧到达时画面以 `--dur-sheet`（`340ms`，Apple `PebbleMotion.sheet`、Android `PebbleMotion.sheetTween`）从 `scale 0.975` 与轻模糊平滑聚焦至 `1`；减弱动效模式下退化为无缩放无模糊纯淡入 |
| 远程桌面舞台控制中心抽屉 | 遵循 Scheme B1 极隐边缘条与控制中心抽屉：Apple / Android 端经 `PebbleStageChromeLayout` 配合 `PebbleMotion.panel` 滑入淡出（宽屏 `296pt/dp` 侧抽屉，窄屏底部 Sheet），Web 端采用 `--dur-panel` `--ease-out` 过渡 |
| 密码库复制微反馈与动态数字 | 复制凭据/TOTP 触发 `--dur-fast`（`150ms`）绿勾/文案微反馈；TOTP 倒计时、码值与流遥测（FPS / RTT）在 Apple 端使用 `.pebbleNumericTransition()` 原生滚动过渡 |
| 配对审批 6 位 SAS 校验码 | 弹窗与引导页展示 6 位 SAS 校验码时按位错峰轻盈浮现（Web `var(--dur-view)` 逐位淡入微升，Apple `.pebbleNumericTransition()` + `PebbleMotion.fast`）；减弱动效模式下静态直出 |

## 8. 不要做

- **不要**在全局页面引入彩色主题色、渐变顶栏、霓虹发光或无节制玻璃拟态。
- **不要**在业务视图中按设备/操作系统写 `#if os(...)` 分支或硬编码字号、色值、间距。
- **不要**手绘假表单、假顶栏、假下拉菜单或假按钮（如 `.buttonStyle(.plain)` + 手绘胶囊、裸 `Surface` + `clickable` 替代原生按钮）。
- **不要**在界面文案中加入问候语、装饰性 emoji、`host:...` / `This Host` 等内部实现术语，或在后端硬编码中文。
- **不要**引入外部 Web 字体、图标库或重型 CSS 框架（Web 图标统一内联 SVG）。
- **不要**在删除凭据或撤销设备时提供无二次确认的一键删除。
