# 第一性原理测试规范（pebble-remote-desktop）

## 核心公理

测试不是验证“代码按我写的跑了”，而是用最低成本证明**系统核心不变量在所有真实边界与状态跃迁下不被破坏**。

## 6 条不可妥协的系统不变量

1. **安全与隔离**：未配对、撤销、过期或越权会话绝不能通过 WS Proxy、Daemon 或 Guest Assist 越界访问控制平面或宿主机桌面；认证失败（401/403）必须单次关闭响应体并阻断凭据泄漏。
2. **连接连续性**：切网、休眠唤醒、LAN / Relay / Control Plane 切换、mDNS 重启失败与多端并发连接时，必须干净失效或平滑故障转移，禁止残留陈旧缓存（如 `lanAdvMeshID`）或僵死重连环。
3. **控制权与输入保真**：键鼠事件、拖拽/滚动、窗口尺寸与多端接管（takeover）必须语义一致、顺序可预测，禁止因重连或会话切换产生幽灵输入或状态撕裂。
4. **媒体恢复与资源底线**：重连/切流/断开后旧 `generation` 或旧 `stream epoch` 的异步解码回调绝不回写覆盖新流；Apple / Android 解码器、still-JPEG executor、bitmap 回收及 goroutine/定时器在 `Close` 后无泄漏且并发安全。
5. **跨仓与跨端同构**：来自 `pebble-kit` 的生成镜像（`GENERATED FROM pebble-kit/`）、协议契约、i18n 与原生端能力必须在 Go、Apple、Android 与 CI 之间保持一致，禁止单端静默漂移。
6. **状态持久与崩溃恢复**：`dataDir` 排他锁、配对信息、mesh peer 持久化定时器与 `singleflight` 二次检查缓存必须满足并发互斥与崩溃安全，优雅关闭时完成停止与 flush。

## L0–L3 四层正交防线

| 层级 | 目标耗时 | 职责与仓库代表防线 |
| --- | --- | --- |
| **L0 静态 / 契约守卫** | < 15s | `scripts/check-generated-sync.sh --all`、`go vet`、`actionlint`、`internal/archcheck`、`i18ncheck`、`nativecheck`、`webcheck` 及 CI `verify-apple` 全量 Swift 测试接线守卫。 |
| **L1 无头确定性单测** | < 30s | 纯逻辑与状态机仿真：Go `-race -count=5`（禁止 `time.Sleep` 凑同步）、Apple Swift epoch/generation 与 `statsLock` 并发单测（TSan）、Android 纯 JVM 解码器/epoch/队列淘汰单测（`testDebugUnitTest`）。 |
| **L2 故障注入 / 集成冒烟** | 1–3 min | WS Proxy 401/403/503 响应体单次关闭与 token 轮换、mDNS 重启失败清理缓存、Daemon `Server.Close` flush 与 goroutine 泄漏检查、双 App 协议对齐冒烟。 |
| **L3 真机 Golden Journeys** | 按发版 | 真实 Mac / iOS / Android 跨网端到端关键旅程（含非 Tailscale 对照路径），结合 `lagGuard` 等运行时遥测回流校准阈值与回归基线。 |

## 反脆弱下沉规则

每次 `fix:` 提交必须强制追问并回答两个问题：

1. **破坏了哪条核心不变量？**（对应上述 1–6）
2. **为什么 L0 或 L1 没有在 30 秒内拦住？**

执行原则：
- 按故障类别将回归防线优先下沉到 **L0（静态/契约守卫）** 或 **L1（无头确定性单测）**；
- 仅当故障必须依赖真实传输、系统调度或外部时序时才上提到 **L2**；
- 新增并发测试必须确定性同步（channel / latch / 条件轮询）并通过 `-race -count=5` 验证零 flake；
- 禁止直接手改 `GENERATED FROM pebble-kit/` 镜像文件以迁就单测，应测其现有契约或先改上游 `pebble-kit`；
- 持续跟踪并压低无测试 `fix:` 提交比例。

## 相关入口

- 通用仓库规范：[`../../../pebble-kit/docs/PEBBLE_SHARED_AGENTS.md`](../../../pebble-kit/docs/PEBBLE_SHARED_AGENTS.md)
- 原生端规范：[`native-clients.md`](native-clients.md)
- 真实渲染视觉回归：[`visual-regression.md`](visual-regression.md)
- 本地开发与发布自检：[`local-dev-and-release.md`](local-dev-and-release.md)
