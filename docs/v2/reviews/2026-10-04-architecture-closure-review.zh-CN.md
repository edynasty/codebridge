# 2026-10-04 架构收口评审 / Architectural Closure Review

状态：**评审已完成；发现项已落入 `docs/v2`；父级验证记录见 §6。**

评审人：ArchitectureTruth（文档所有者），以独立视角挑战给定的收口假设。
范围：`docs/v2` 的架构 / Provider 接口 / 路线图 / README / 迁移方案、Phase 0 证据集，以及 Host IPC、daemon 与 macOS 应用的当前代码状态。

本文档是收口决策的权威登记处：它陈述论证；[总体架构](../architecture.zh-CN.md) 陈述由此得出的规则。它不替代、也不改写任何原始证据。

## 1. 方法

1. 通读完整架构、Provider 接口、路线图、迁移方案与两份 2026-10-02 评审。
2. 通读 Phase 0/0B/0C 证据集与当前状态收尾（[phase0-final-closeout.md](../evidence/phase0-final-closeout.zh-CN.md)）。
3. 盘点当前代码：Host IPC 方法表与版本常量、daemon 服务注册与生命周期钩子、Store schema/迁移、macOS package 目标、安装器与守卫。
4. 用这两个来源逐条挑战给定的假设，而不是直接接受：下面每条结论要么 **CONFIRMED**（证据与代码一致）、**REJECTED**（假设错误或夸大）、**REVISED**（方向对，措辞/契约错），要么 **NEW**（此前未记录）。

本次评审未执行任何构建、测试、格式化或运行时探测；父级的验证记录见 §6。

## 2. 已确认的论断

| 论断 | 结论 | 依据 |
| --- | --- | --- |
| F2 要求 daemon 位于外部、物理安装；bundle 内的 daemon 会共享 App 的 TCC subject | **CONFIRMED** | bundle 内 daemon 以 `com.codebridge.app` subject 真实截屏（[bundle 矩阵](../evidence/phase0b-f2-matrix-20261003T083256604Z.json)）；外部 daemon 在自身路径 subject 下被三项服务全部拒绝，harness 子进程同样被拒绝（[生产 F2](../evidence/phase0c-production-f2.md)） |
| daemon 不得持有任何 Computer TCC 授权，被动检查且 Fail Closed | **CONFIRMED** | `DAEMON_COMPUTER_TCC_MUST_BE_NONE` 已在 `internal/daemon/guard.go` + 被动原生检查中生效；启动与运行边界均执行；`host.health.computer_tcc.safe`；该守卫在保护 Root gate 中抓到过一次用户误授的 daemon 权限 |
| 输入信任是双类模型，不存在第三类“受信任” | **CONFIRMED** | `TWO_CLASS_INPUT_TRUST_MODEL` 决策与实测（[输入抢占](../evidence/phase0b-lock-input.md)）：1279 条物理事件 → 抢占；4 条带标记的自身事件 → 受信任；跨 PID 无标记事件 → 抢占 |
| `DISPLAY_OFF_AWAKE` 与系统睡眠是不同状态 | **CONFIRMED** | AC 供电合盖：无 `Entering Sleep`，daemon 与 Run 继续，控制经共存的锁定路径 Fail Closed（[display-off 记录](../evidence/phase0c-display-off-awake-20261003.json)） |
| `computer.state` 必须是狭窄的、带确认的 App→daemon 上报，而不是通用总线 | **CONFIRMED（契约），已运行时验证** | 方法登记为 `app_to_daemon`、角色 `app`、能力 `computer_state`、minor `1`，并有 `OnDisconnect` 生命周期钩子；handler、能力广播、持久投影、store `v2` 与 Host IPC schema 已落地并通过收口 smoke（[记录](../evidence/architecture-closure-local-20261004.json)，§6） |
| Phase 1 需要独立的本地与远程 gate | **CONFIRMED** | 远程入口与审批 widget 仍为 `BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS`，本地无法替代（[tunnel/widget](../evidence/phase0b-tunnel-widget.md)） |

## 3. 发现

### 3.1 接受（Accepted）

- **A1 —— 外部 daemon 安装是本质要求，而非装饰。** F2 是安装拓扑的属性，而不是签名标识的属性：在 bundle 内拓扑中，仅靠独立签名标识并不能产生独立 subject。已记为冻结决策 F14。
- **A2 —— daemon 守卫是一等安全不变量**，不是健康展示：仅被动、启动时与每个运行边界执行、Fail Closed。已写入 §5.3/§13.5 与不变量 9。
- **A3 —— 输入抢占宁可误抢占，不可误信任。** 来源未知的输入按设计落入 Fail-Closed 类。
- **A4 —— `DISPLAY_OFF_AWAKE` 绝不能并入 `system_sleep`**（否则会误报 Run 是否继续），也绝不能成为让 agent 租约继续存活的原因。
- **A5 —— `computer.state` 需要显式 ACK + 回执**，因为 App 的易失状态必须在一个事务中与持久投影对账，而不是从旁边流过。

### 3.2 否决（Rejected）

- **R1 —— “`computer.state` 是通用通知总线 / 事件流。”** 否决。通知没有顺序契约、没有回执、没有拒绝语义。`computer.state` 是一个**请求**：按实例连续序号、有缺口/重复规则、唯一 owner、提交回执；把它当总线会静默允许缺口并重复写 Journal。已在 [Provider 接口](../provider-contracts.zh-CN.md) §6/§9 与 [总体架构](../architecture.zh-CN.md) §5.7 修正。
- **R2 —— “self marker 能对同用户恶意 App 伪装提供密码学保护。”** 否决。macOS 公开 API 能证明投递 PID 并携带 per-session 标记，但该标记是防混淆信号，不是认证。能读取该标记并以 engine 身份投递的同用户进程不在本模型能证明的范围内，而且这类进程本身已需要 App 的 TCC 授权。该限制现已明确写出（§11.6），而不是被含糊带过。
- **R3 —— “daemon 的 SMAppService 生命周期验收仍然有效。”** 否决。它只是 `HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY`；daemon 不再以 bundle 内可执行文件形式发布，daemon 的 `SMAppService` 路径已移除。
- **R4 —— “安装器已经原子且完整。”** **审计时**按原文否决。全新安装会在不存在的 remove 路径上抛错，生成的外部 LaunchAgent 缺少 App 签名信任配置。修复后，全新安装、更新及交换后失败清理已实测 PASS（§6、[路线图](../roadmap.zh-CN.md#验证)）；既有版本回滚、bootstrap 失败恢复及多文件崩溃原子性仍未验证。
- **R5 —— “Phase 0 的 fixture 级注入检查就是生产注入验收。”** 否决。指针 hit-test 重校验、受保护界面拒绝与 IPC 丢失挂起是通过**状态 fixture** 演练的（`STATE-FIXTURE PASS`），最前台/键盘焦点检查验证的是一条**实时读取路径**（`LIVE_API PASS`）—— 都不是生产串行 injector 内部的逐事件检查。`geometry_generation` 关闭了 stale-frame 的 TOCTOU，但不能证明 CGEvent 投递瞬间最前台/窗口顺序未变。把这些结果提升为生产注入验收被明确否决；真实 injector 内的逐事件作用域重校验仍是 **Phase 1 安全 gate**（RR10）。历史 PASS 保留，原始证据不改写。
- **R6 —— “如注释所称，封装的已签名 App 元数据已是唯一的 peer 信任来源。”** **审计时**否决。`HostIPCPaths.expectedDaemonSignature` 当时允许环境提供的 identifier/Team **覆盖**封装的已签名 App 元数据。父级已修复优先级，并以回归测试及真实签名 App 的恶意环境覆盖 smoke 验证（RR11）；生产信任只采用封装元数据，socket 路径覆盖仍由同一签名检查围栏。实际验证见 §6。

### 3.3 修订（Revised）

- **V1 —— 过期的当前状态表述已移除或标注历史**，涉及 [README](../README.zh-CN.md)、[总体架构](../architecture.zh-CN.md) §3.1.1/§3.3 与[路线图](../roadmap.zh-CN.md)。`PHASE_0_BLOCKED` / `F2 NOT CLOSED` / `ARCHITECTURE_AMENDMENT_REQUIRED` 仅在带显式 HISTORICAL 标注时保留；原始证据文档未改动。
- **V2 —— 契约修正（非能力）。** ComputerSession 契约在 runtime 枚举为 `starting | active | suspended | closed | failed` 处误用了 `open`，且 `geometry_generation` 在字符串与整数之间不一致。已改为 runtime 类型；这修复的是 schema 矛盾，不实现任何新能力。
- **V3 —— `provider-contracts.md` §12 的 `reattalse` 拼写错误**（应为 `reattach=true`），且缺少 `state_report` 标志。两者均已修正。
- **V4 —— `computer.state` 的归属界定**明确为连接身份，绝不采信对端自报 PID，与服务端实现一致。

### 3.4 新增（New）

- **N1 —— 冻结决策 F14–F17**（外部 daemon 拓扑；`computer.state` 上报；`TWO_CLASS_INPUT_TRUST_MODEL`；Phase 1 本地/远程 gate）与不变量 12–14。
- **N2 —— 总体架构 §5.7** 端到端定义状态上报契约（权威归属、协商、归属、顺序/回执、reset/断开、hold、不承诺 exact-once、边界）。
- **N3 —— `host` Journal 流**，含 `computer.state.reported` / `computer.state.disconnected` / `computer.state.recovered` 与按 session 的 `computer.state.updated` / `computer.session.suspended`。
- **N4 —— 路线图中的 Verification 章节**，记录父级已执行的证据及其明确限制；本评审自身不写任何 PASS。
- **N5 —— Phase 1 注入作用域安全 gate** 被显式记录（R5/RR10）：生产串行 injector 必须**逐事件**重校验指针 hit-test、键盘焦点/最前台与受保护界面；Phase 0 的状态 fixture 与实时 AX 读取路径不满足该要求，不得被引作注入验收。
- **N6 —— 信任优先级现已成为明文规则**（R6）：`app` 角色的 peer 信任来自**封装的已签名 App 元数据**（identifier + Team）；环境提供的身份覆盖仅供诊断/开发，**生产环境绝不得采用**。socket 路径覆盖仍由同一签名检查围栏。优先级修复与 `PeerIdentity.describe` 修复（N8）已在收口 smoke 中运行时验证。
- **N7 —— 发现均以“审计时”为准。** §2 与 §5 的源码断言描述的是本次评审读到的那棵树。父级随后落地了 `computer.state` handler/schema、store `v2`、安装器与信任修复，以及上报器（仅公开 API 的 observer、`sessions: []`、FIFO 128、不捏造 session、不撤销本地输入，因为不存在注入路径）。这些记为**已落地并经收口 smoke 验证**（§6）—— 既不是当前缺陷，也不是本评审给出的 PASS。
- **N8 —— 运行时发现的 peer 身份缺陷（已修复，记录而非隐瞒）。** `PeerIdentity.describe` 返回 `executablePath: nil`，导致更严格的外部 daemon 策略拒绝**每一个** daemon。父级改用同一已校验代码对象的公开 `SecCodeCopyPath` 修复，并随后实证了真实 App 验收。这正是收口 smoke 应当捕捉的那类缺陷；它只有在真实签名拓扑下运行才会被发现。

## 4. 对抗性设计论证

每项给出威胁、当前设计与仍然存在的残余风险。除非写明缓解措施，残余风险均被接受。

### 4.1 权威归属

- **威胁：** 两个写入者 —— App 的易失 arbiter 与 daemon 的持久投影 —— 发生分歧，agent 因此基于过期信念行动。
- **设计：** App 先在本地应用状态转换，之后才上报；daemon 把上报当作对账输入，绝不当作权威。上报有序、回执提交、路径由单一连接拥有。
- **残余：** daemon 视图可能滞后 App 一个上报周期。失败方向是保守的 —— 上报过期或缺失只会挂起，不会恢复。

### 4.2 崩溃与重启

- **威胁：** 崩溃让控制权复活或清掉 human hold。
- **设计：** 连接关闭与 daemon 启动恢复会挂起每个非终态 session，controller 为 `none`、human hold 为真、清空帧与租约，且不臆造新的 arbiter epoch。`human_hold` 持久化，绝不因重启或 reset 被清除。终态 session 不能复活；未知 session id 不能创建记录。
- **残余：** 崩溃瞬间已在执行的 agent 动作无法撤销。这对真实机器是固有的，已明确记录而非掩盖。跨崩溃**不承诺 exact-once**。

### 4.3 重放与重复

- **威胁：** 重放或重复的上报破坏 Journal，或重新打开已关闭 session。
- **设计：** 按实例从 1 开始的连续 `sequence`；拒绝缺口与更旧/同序号但内容不同的载荷；字节等价的重复可返回原 ACK 而不重复写 Journal；`arbiter_instance` 每次 App engine/连接重启都新建、绝不复用。
- **残余：** 序号按设计不跨实例全局唯一 —— 由实例 id 提供围栏。同用户进程重放旧实例的上报会被拒绝，因为该实例已不再绑定到活跃连接。

### 4.4 IPC 与安装

- **威胁：** 被篡改或被替换的 daemon 二进制，或签名校验与安装之间的 TOCTOU。
- **设计：** 载荷、暂存副本与目标文件各自签名校验；暂存目录每次安装重建为 `0700`；安装原子并可回滚；LaunchAgent 位于外部、由 launchd 拥有；peer 认证固定 Apple 锚定的 identifier + Team 要求，并拒绝仍在 App bundle 内的 daemon。
- **信任优先级：** `app` 角色的 peer 信任必须来自封装的已签名 App 元数据。环境提供的 identifier/Team 覆盖仅供诊断/开发，**生产环境绝不得采用**；socket 路径覆盖仍由同一签名检查围栏。断言“封装信任”的代码注释不构成保证 —— 优先级必须被强制执行并测试（R6/N6）。
- **残余：** 外部路径用户可写，同用户进程可以替换二进制。该进程本就拥有用户的权限，但它**不会**因此获得 App 的 TCC 授权：守卫与 TCC 仍拒绝 daemon 的 Computer 服务，App 的 peer 校验固定身份与位置。记录在案，不消除。
- **待修（父级）：** 全新安装、更新与交换后失败清理已观测 PASS（[记录](../evidence/architecture-closure-local-20261004.json)）；旧版本回滚、bootstrap 失败与崩溃时多文件原子安装仍未证实（RR7）。

### 4.5 远程入口与审批

- **威胁：** 模型或同用户进程批准自己的请求。
- **设计：** tunnel 是远程认证边界；没有任何模型可见路径能创建或放宽 grant；`remote_human` 通道需显式启用、仅 `once`/`session`，其 token 只在 tool-result `_meta` 中投递，模型永远看不到。`local_ui` 要求已签名 App 加显式前台手势。
- **残余：** 若 `openai/widgetSessionId` 不可用，审批绑定退化为持有 token；作用域保持狭窄，并在 Phase 1 退出时复查。App 进程被攻陷仍是明确记录的残余风险。
- **残余：** 同用户本地进程风险被收窄（本地入口不得分发 Computer 授权），但未消除。

### 4.6 TCC 与同用户

- **威胁：** 过期的 TCC 条目或用户误授重新造出 daemon 授权。
- **设计：** 守卫检测到 daemon 的任何 Computer 权限即 Fail Closed；已删除路径的过期条目无害（路径已不存在）且用户可手动移除。
- **残余：** 用户可以通过系统设置给 daemon 授予 Computer 权限；守卫会把它变成 Fail-Closed 状态，而不是静默能力。

## 5. 资产分类：已实证 vs 仅验收 vs 未实现

| 类别 | 资产 | 依据 |
| --- | --- | --- |
| **已实证的纯安全原语**（已提升到生产模块） | `SuspensionModel`、`InputTrustModel`、`InputClassifier` 及其单元测试 | Phase 0 锁定/输入 gate；9+ 输入信任测试 |
| **已实证的运行时资产** | 外部 daemon 安装器（全新/更新/交换后失败清理）+ launchd 生命周期、peer 认证、`DAEMON_COMPUTER_TCC_MUST_BE_NONE`、store schema v1、Host IPC 信封 | [最终收尾](../evidence/phase0-final-closeout.zh-CN.md)、[收口 smoke](../evidence/architecture-closure-local-20261004.json) |
| **仅验收** | `ProbeReport`、只监听 tap observer、AX 读取诊断、self-synthetic injector、Phase 0B 验收钩子 —— 包括 fixture 级的指针 hit-test / 受保护界面 / IPC 丢失检查与实时 AX 读取路径；这些都不是生产注入验收 | 已在[迁移方案](../migration.zh-CN.md) §2.4 标注；证据标签为 `STATE-FIXTURE PASS` / `LIVE_API PASS` |
| **已落地并验证（收口 smoke）** | 已提升的 `CodeBridgeComputer` 模块；仅公开 API 的被动 observer（`kCGSessionOnConsoleKey` + `NSWorkspace`/`NSApplication`、FIFO 128、无私有 key、不捏造 session、`sessions: []`）+ `computer.state` 上报器；handler + 能力广播 + `OnDisconnect` 接线；持久 `host_state` 读模型/回执 + store `v2` 迁移；Host IPC `computer-state.json` + minor `1`；稳定错误原因；故障锁存挂起；`host.health` 的 `computer` 诊断块 | [收口 smoke](../evidence/architecture-closure-local-20261004.json)；限制见 §6 |
| **未实现** | 生产级 `computer.observe`、`computer.act`、任何输入注入 | Phase 0 收尾：`UNAVAILABLE_IN_PHASE_0` |

本 checkpoint 提升的是**纯安全原语**，不是生产 injector，也不是完整 engine。任何文档都不得写成其他样子。

## 6. 验证

父级验证已记录在 [architecture-closure-local-20261004.json](../evidence/architecture-closure-local-20261004.json)（2026-10-04；临时签名 App + 隔离的外部 LaunchAgent；生产服务未改动）。

- **已执行 PASS：** `make fmt-check`、`go test ./...`（17 个 package + 9 个无测试）、`go vet ./...`、`go build ./...`、`make build-daemon`、`go run ./cmd/store-smoke`（v2 + 上报/去重/丢失）、`go test -race ./internal/hostipc ./internal/daemon ./internal/runtime`；`swift test` 35 个 IPC + 30 个 Computer = 65 个测试零失败，显式 `swift build -c release` 与 `build-app.sh` release 构建，签名 App + 载荷 strict/deep 校验（Team `HXAV5ALQQG`），`bash -n`。仍存在两个既有的 `AXBaselineDiagnostic` 警告；上报器的隐式强捕获警告已用显式 `[self]` 消除。
- **安装器（RR7）：** 全新安装与更新在真实外部路径 PASS（`PPID 1`）；在交换后注入 logs 路径失败，清理了 binary、plist 与 job —— PASS。**未执行：** 旧版本回滚、bootstrap 失败、崩溃时多文件原子安装。
- **信任优先级（R6/N6，RR11）：** 签名 App 携带敌意环境身份覆盖（`hostile.invalid`/`BADTEAM`）时覆盖被忽略，真实上报被接受并持久化 —— **运行时已解决**。
- **生命周期与状态：** EOF → host 挂起、permissions `unknown`；App 重启与 daemon SIGKILL/launchd `KeepAlive` 重启各自产生新 UUID 且 `seq 1`；host Journal 连续（3 个上报 UUID + disconnect/recovery）；外部 daemon 三项 TCC preflight 在多次重启间均为 false。
- **入口：** 旧客户端 `1.0` hello 在 minor `0`、host-only 下被接受；major `2` 被 `-32000` 拒绝；本地 MCP initialize/list/health 以 `local_mcp` 身份 PASS（非 Phase 1 E2E）。
- **清理：** 本次运行自有的验收 App/helper/脚本/db/日志/基线复现物已移除；提交的 JSON 保留实际证据；生产服务/job 未改动。
- **限制（未执行）：** 输入、截屏、权限请求、TCC-db 变更、锁定/睡眠/切换用户、远程 ChatGPT；临时 App 的被动 Screen 检查被拒绝而 AX/Input 已授权（不是三项全允许复验，未回退历史 F2）；实时 smoke 中无 ComputerSession；未做菜单栏视觉检查；未运行 `git diff --check`（最终 staging 只含任务文件）。

仍待完成：Phase 1 注入作用域 gate（RR10）；host 监控覆盖（RR12）；生产级 `observe`/`act`。

父级基线备注（2026-10-04，仅为观察）：一个隔离的前台 daemon 二进制复现了 “notification ignored, socket retained”，前台守卫上报 `ax/input=true` 属于**预期的 shell 上下文归属** —— 不是生产 F2 失败。

## 7. 残余风险登记

| ID | 风险 | 方向 | 归属 |
| --- | --- | --- | --- |
| RR1 | daemon 投影滞后 App 一个上报周期 | 保守（挂起） | 架构 |
| RR2 | 崩溃瞬间正在执行的 agent 动作无法撤销 | 固有 | 架构，已记录 |
| RR3 | self marker 对同用户伪装不具密码学强度 | 已记录 | 架构；§11.6 |
| RR4 | 外部二进制路径用户可写 | 由 TCC + peer 身份/位置收窄 | 架构；§13.5 |
| RR5 | widget 实例绑定可能退化为持有 token | 作用域狭窄，Phase 1 退出复查 | Phase 1 远程 gate |
| RR6 | 被攻陷的 App 进程在 `local_ui` 下受信任 | 已记录；更强的人在场校验可作为后续选项 | 架构；§13.2 |
| RR7 | 安装器：旧版本回滚、bootstrap 失败、崩溃时多文件原子安装未证实 | 全新/更新/交换后失败清理已观测 PASS；其余路径未证实 | 父级 |
| RR8 | 单用户主机从未实测 `FAST_USER_SWITCH` | 模型路径有单元证明；**不免除** | 环境 |
| RR9 | 真实 ChatGPT/Tunnel 与审批 widget E2E 缺失 | 强制远程 gate | 外部凭证 + 人工 UI |
| RR10 | 生产 injector 逐事件作用域重校验未证实（仅有 Phase 0 fixture 与实时 AX 读取） | Fail-Closed 设计；强制 Phase 1 gate | Phase 1 |
| RR11 | 环境身份覆盖可能取代封装的已签名 App 元数据用于 peer 信任 | **运行时已解决** —— 敌意覆盖被忽略，真实签名 App 上报被接受并持久化 | 已关闭（R6/N6/N8） |
| RR12 | 公开通知不能建立完整的屏幕锁定 / screen saver / fast user switch 判别 | Phase 1 gate；本 checkpoint 不声称 | Phase 1 |
| RR13 | 二进制回滚无法降级只向前的已迁移 store | 已记录；用 store 备份回滚或向前修复 | 迁移 |
