# 2026-10-04 执行模型评审 / Execution Model Review

状态：**评审完成；决策记录为 F18/F19 并写入 [Architecture](../architecture.md) §5.8；实现基础随同一变更集落地（见 §6）。**

评审人：首席产品/系统架构师，以对抗方式挑战所给产品假设后再实施。

范围：产品问题"CodeBridge 是否应从前台 Computer-Use 模式演进为 background-first + 需要时交互 + 自动升级"，以及后台浏览器模型、原生 Client UI 范围、安装器生命周期与统计 —— 依据当前代码（`b1891cb`）、已冻结的 Phase 0/1 保证与既有 V2 文档判断，而非假设自身的表述。

英文版为权威记录：[2026-10-04-execution-model-review.md](2026-10-04-execution-model-review.md)。本文件为其镜像。

## 1. 当前系统重建

- `codebridged`（外部 launchd LaunchAgent）是权威：Unix socket 上的 MCP ingress、持久 store（`runtime.db`，schema v2）、Computer broker、Host IPC server、TCC guard。
- `CodeBridge.app` 是原生 host adapter：Computer 引擎（SCK/AX/CGEvent/InputArbiter），唯一持有 Computer TCC 权限的进程，唯一的 `computer.state` 上报者。
- 交互式执行已经端到端存在（Phase 1 LOCAL 引擎）：`computer_start/observe/action/status/stop`，经 policy gate → 持久 ComputerSession → Host IPC → App 引擎，所有负路径 fail-closed。
- 后台执行**作为无名的 capabilities 已经存在**：`host.native_host_smoke` 从 daemon 在真实主机上执行固定 argv；runtime store、journal、policy 模型是 daemon 级而非 computer 级。Phase 3 的 AgentProviders（harness 子进程）天然是后台的。
- `internal/` 与 store schema 中**没有任何**执行环境/通道/模式概念（已盘点验证）。最接近的轴是 CallerClass、RunKind、Run autonomy、ControllerChannel 与 host environment 枚举。

## 2. 假设与裁决

| 假设 | 裁决 | 核心原因 |
| --- | --- | --- |
| H1：演进为 "background-first + 需要时交互 + 自动升级" | **REVISED** —— 方向对，机制错 | 产品需求真实（长时 agent 不应占用可见桌面），但不应通过模式/路由器/第二 runtime 实现，而应通过 capability 通道 + 既有 policy gate 实现 |
| H2：AUTO 是一等模式 | **REJECTED** | 见 §3.1 |
| H3：BACKGROUND/INTERACTIVE 是用户选择的模式/环境 | **作为模式 REJECTED；作为 capability 的派生属性 ACCEPTED** | 见 §3.2 |
| H4：需要后台浏览器 | **ACCEPTED**（带特定信任模型） | 见 §4 |
| H5：需要安装器/首启、原生 Client UI、runtime 可见性、统计 | **部分 ACCEPTED** —— 可见性与生命周期设计需要；仪表盘广度不需要 | 见 §5、§7 |
| H6：跨通道共用一套 Run/Session/Policy/Journal | **CONFIRMED** | 结构上已成立；基础实现不得分叉 |

## 3. 执行模型

### 3.1 AUTO 不是模式 —— 升级就是既有 policy gate

AUTO 模式会成为一个隐藏路由器，决定工作在哪里执行。这带来：用户无法审计的非确定性；与 Policy 竞争的第二决策权威；抢屏路径（自动 background→interactive 升级意味着 agent 可以无门禁地取得可见桌面）。

正确机制已存在：**通道是 capability 的属性，门禁是既有 Policy**。`computer.*` 是唯一的交互式 capability 族；获取它即 `computer_start`，默认 `ask` 策略下已 fail-closed 为 `approval_required`。"自动升级"因此发生在 **agent 自己的工具选择**上：journal 可见、Policy 门禁、人类可抢占 —— 完全不需要路由器组件。Background-first 同样不是模式：它是工具面的默认形态（后台 capability 存在且廉价；桌面昂贵且有门禁）。

决策（F18）：**两个执行通道 —— `background` 与 `interactive` —— 定义为 capability 的属性，逐 journal 事件记录；无 AUTO 模式、无路由组件、无 per-run 通道状态。** 一个 Run 可并发使用两个通道（如一个浏览器会话 + 一个 ComputerSession）；Run 身份、Session、Policy、Journal、artifacts 与 recovery 均与通道无关。

### 3.2 定义

- **BACKGROUND** —— 在 daemon 自身进程域（其子进程）内执行、无 Computer TCC 权限、无 InputArbiter、不占用可见桌面的 capabilities：host shell（今日为 smoke，Phase 3 随文件/policy 工作泛化）、受管后台浏览器（本变更集）、agent harness（Phase 3）。
- **INTERACTIVE** —— 既有 Phase 1 LOCAL Computer 引擎：经 CodeBridge.app 的真实桌面、frame 引用动作、controller epoch、抢占、HUMAN_HOLD。**不变。**

### 3.3 转换与共存规则

- **background → interactive** = `computer_start`：默认策略 `ask`（approval_required，fail closed）、显式本地 opt-in `allow`、Client 面落地后在菜单栏可见、任意时刻可被抢占。升级绝不静默。
- **interactive → background** = `computer_stop`，或任何既有自动挂起（锁屏、睡眠、显示变化、IPC 断开、人类抢占）。降级总是自动的、从不需要审批：交还桌面是安全的。
- **HUMAN_HOLD 范围**：ComputerSession（桌面租约），绝不是 Run。人类抢占暂停桌面控制并需要人类恢复；同一 Run 的后台工作继续。这已是实现行为，现为明文规则。
- **桌面所有权**保持既有真相：持久 ComputerSession 投影 + App arbiter，经 `computer.state` 对账。不引入新所有权概念。
- **并发**：无跨通道互斥。同一 Run 可同时开浏览器会话与 ComputerSession；各自流式写自己的 journal stream。

### 3.4 因此拒绝

- `BackgroundAgentRuntime` / `InteractiveAgentRuntime` 成对出现（生命周期、策略、历史重复）；
- 带 per-run 模式状态的 `ExecutionChannel` 路由器抽象（保留的通道词汇只是事件与工具元数据上的两值枚举）；
- 面向用户的模式选择器（用户选择 capabilities 与策略，而非 runtime）；
- 应用级路由表（capability→channel 是声明式且完备的：非 `computer.*` 即后台）。

## 4. 后台浏览器

需求：不占用、不继承用户前台浏览器的浏览器工作。

| 选项 | 裁决 | 原因 |
| --- | --- | --- |
| 附着到用户运行中的 Chrome（CDP） | **REJECTED** | agent 控制的上下文将持有用户的已认证会话 —— 无同意边界的凭据外泄面。附着用户 profile 是安全边界，不是便利细节 |
| 导入/复制用户 profile cookies 到受管 profile | **REJECTED** | 同样的泄漏，只是隔了一步；且脆弱（加密绑定 keychain） |
| 用户浏览器内的扩展 | **REJECTED（deferred）** | 用户日常浏览器内的第二信任面；当前无需求支付其成本 |
| Playwright 式依赖树 | **REJECTED** | 为 raw CDP 可达的能力（导航、读取）引入大安装/更新足迹 |
| **受管 Chromium/Chrome、专用 profile、CDP over `--remote-debugging-pipe`** | **ACCEPTED** | daemon 子进程、headless、profile 在 daemon data dir 下；daemon 死亡时 pipe EOF 使 Chrome 退出（无孤儿）；无新网络监听（pipe 而非端口）；CDP 面保持最小 |

决策（F19）：后台浏览器是 **daemon 内部引擎**，不是跨进程 provider：无 Host IPC、无新 TCC 面（headless Chromium 不需要 Screen/AX/Input）、无 capability 协商。信任模型：

- 受管 profile 是**独立信任域**：积累自己的登录；绝不读取、导入或附着用户日常浏览器状态；
- 导航是网络出口 + 内容读取；policy gate 沿用 computer 模式（默认 `ask` fail-closed，`allow` 显式本地 opt-in），直至 Policy v2 落地；
- 允许的 URL scheme：`http`、`https`、`about`、`data`。`file:` 默认拒绝（否则是文件系统读取旁路）；
- 受管 profile 内的人类登录（SSO/MFA）是 **deferred** 能力（同一 profile 的可见登录窗口）；登录时升级到 INTERACTIVE 是变通方案，与任何桌面使用一样受策略门禁；
- 下载、上传、剪贴板、文件选择器、反爬/指纹强化：**deferred**，成本已记录。

## 5. 原生 Client（CodeBridge.app）范围

App 保留其安全/运行时职责，并成为**观察/控制面**，绝非权威：

- 用真实数据回答：daemon 是否可达/健康；host 是否在上报；什么在运行（runs、通道）；谁控制桌面；是否有会话处于 HUMAN_HOLD；权限/guard 是否安全（含 daemon-TCC SECURITY CONFLICT 状态）；最近发生了什么。
- 已规划的控制：紧急停止、审批（后续）、daemon 安装/卸载。
- **拒绝**：为仪表盘而仪表盘、provider/token/成本核算面（Phase 3 由 provider 供给）、任何 Client 侧 run 状态（store 是唯一权威；App 拉取 `host.health` / `runtime.health`）。

本次落地的基础：`runtime.health` 扩展为通道感知摘要（非终结 ComputerSession 含 controller/hold、浏览器会话、guard 状态、host 上报）+ 菜单栏 "Runtime status" 项。

## 6. 安装器 / 产品生命周期

设计（记录于此；既有 `DaemonInstaller` 之外的代码刻意 deferred）：

- **Install**：拖入 App → `DaemonInstaller` 校验并原子安装签名外部 payload → launchd 接管。绝不自动化或绕过 TCC。
- **首启**：引导权限 —— App 通过真实 macOS 提示解释并触发其所需的三个授权（Screen Recording、Accessibility、Input Monitoring）；daemon 的 `DAEMON_COMPUTER_TCC_MUST_BE_NONE` guard 以"预期状态"呈现，而非缺陷。
- **Upgrade**：一个产品版本；daemon payload 同身份替换；store 迁移 forward-only 带备份；app/daemon 不匹配按 capability fail-closed。
- **Repair**：重跑安装（幂等）+ `ctl health` 诊断；guard 将误授予的 daemon Computer 权限变为 fail-closed 的 **SECURITY CONFLICT** 并给出修复指引（已实现）。
- **Uninstall**：既有外部 daemon 卸载 + 退出；默认保留 store（用户数据）。
- Deferred：自动更新通道、store 回滚（RR13 维持）。

## 7. 统计

- **持久**：journal（每事件带 `channel`）与实体表。别无其他。
- **派生**：计数（runs、各通道动作数、经会话区间的 computer 时间、经 controller 变更事件的抢占数）按需 SQL 派生，供 `runtime.health`/UI。
- **临时**：核心内没有。
- **拒绝**：metrics 管道、核心内 provider 专属 token/成本核算（Phase 3 可在 Run 记录上附加 provider 供给的用量元数据）。

## 8. 自我攻击登记

- *"第二个浏览器自动化产品？"* —— 否：浏览器是与 computer 工具同一 Bridge kernel、Policy gate、journal、错误模型后面的一个 capability 族；其引擎为 daemon 内部、最小 CDP 面。
- *"后台重复 agent/工具基础设施？"* —— 否：只有一份实现（daemon 侧）；V1 client 侧工具是遗留面，未触碰。
- *"非确定性路由？"* —— 由拒绝 AUTO 消除（§3.1）。
- *"模式切换丢 Run 状态？"* —— 无模式切换；per-event 通道标注不会丢状态。
- *"升级抢屏？"* —— 升级受策略门禁、可见、可抢占；绝不静默。
- *"认证泄漏进 agent 上下文？"* —— 用户浏览器附着与 cookie 导入被拒绝；受管 profile 是独立信任域。
- *"ExecutionChannel 是多余抽象？"* —— 保留为事件/工具元数据上的两值枚举，用于 journal 真相、统计与 UI；作为 runtime 组件被拒绝。
- *"Client UI 变成权威？"* —— 它经 Host IPC 拉取只读健康数据；store 仍是唯一权威。
- *"统计污染 runtime？"* —— 事件上一个可空列；计数按需派生。
- *"安装器复杂度？"* —— 推迟到设计；冻结的 guard/installer 行为不变。
- *"以过高复杂度解决罕见桌面争用？"* —— 方案是移除复杂度（无路由器、无模式），只加一个 capability 族与一个列。
- *"显式桌面租约？"* —— 已存在：`controller=agent` 的活动 ComputerSession 即租约；按此记录，不重新实现。
- *"没有 AUTO 产品能工作吗？"* —— 能；这就是设计。

## 9. 本变更集落地的实现

1. Store schema **v3**：`events.channel`、`browser_sessions` 表；forward-only 迁移。
2. journal 事件上的 `ExecutionChannel`；computer 会话事件标注 `interactive`；浏览器事件 `background`。
3. 后台浏览器：CDP-pipe 引擎 + broker（策略门禁、持久记录、启动恢复、关停）+ `browser_start/navigate/status/stop` MCP 工具。
4. `runtime.health` 通道感知摘要；App 菜单栏 runtime 状态。
5. 测试：store 迁移/往返、fake 引擎的 broker 流程、策略 fail-closed、工具注册、wire 测试。

Deferred：浏览器的 Policy v2 动词（此前沿用 computer 式开关）、受管 profile 人类登录、下载/上传/剪贴板、预览（Phase 2）、agent providers（Phase 3）、token/成本元数据、安装器自动更新。

## 10. 残余风险

| ID | 风险 | 方向 |
| --- | --- | --- |
| ER1 | 受管 profile 积累 agent 可用的登录；授予的 `browser.start` 是存储凭据面 | 已记录；profile 在 daemon 控制下按会话目录；不存在导入路径 |
| ER2 | headless Chrome 反爬/指纹检测限制部分站点 | 接受成本；升级到 INTERACTIVE 是兜底 |
| ER3 | Chrome 二进制更新可能改变 CDP pipe 行为 | 最小 CDP 面（Target/Page/Runtime）；smoke 把关 |
| ER4 | `data:` URL 允许向观测注入页面内容 | 无害（无本地读取）；`file:` 仍被拒绝 |
