# CodeBridge V2 总体架构

状态：**ARCHITECTURE FROZEN —— 2026-10-02；2026-10-03 修订（F2 外部 daemon 安装）、2026-10-04 修订（Computer 状态上报、双类输入信任；Phase 1 LOCAL engine 已实现；执行模型 F18/F19 —— background/interactive 通道与后台浏览器，见[执行模型评审](reviews/2026-10-04-execution-model-review.zh-CN.md)）。Phase 0 本地 gate PASS；外部 gate BLOCKED；Phase 1 LOCAL live acceptance PASS（observe -> 一次无害移动 -> 再 observe，2026-10-04，[验收证据](evidence/phase1-live-acceptance-20261004.json)）。2026-10-05 的浏览器快速执行提案（2026-10-06 修订：daemon 内不放决策模型）仅记录为 DRAFT P20–P27，不改变已冻结的 F1–F19（[提案](reviews/2026-10-05-fast-execution-architecture.zh-CN.md)）。**

代码基线：`d251a3c Build durable runtime and harness session foundation`。文档基线：`8bcc5ba Define CodeBridge V2 architecture and migration plan`。

当前架构评审、对抗性论证与残余风险登记：[2026-10-04 架构收口评审](reviews/2026-10-04-architecture-closure-review.zh-CN.md)。Phase 0 当前状态入口：[Phase 0 最终收尾](evidence/phase0-final-closeout.zh-CN.md)。

对于 V2，本文档取代 [`docs/runtime.md`](../runtime.md) 与 [`docs/computer-use.md`](../computer-use.md) 中相冲突的表述。这些文件仍是 V1 的设计记录；特别是其中的 Manager/gRPC 控制面以及由 Manager 持有的信令，都不属于 V2。

## 1. 产品定义

CodeBridge 把 AI 客户端连接到用户真实的开发环境。它既是一个 **Bridge**，也是一个 **Persistent Runtime**，还是一个 **Computer 控制层**。

三个地位相同的一级核心域：

- **Bridge** —— 请求如何进入、谁在调用以及允许调用什么：入口（ingress）、调用方身份、能力注册表、项目授权、策略/审批与密钥。
- **Runtime** —— 对工作的持久所有权：Session、Run、ProviderSession、事件 Journal、Artifact、恢复与通知。
- **Computer** —— 作为受控资源的真实桌面：观察、输入、独占控制、实时预览与人工接管。

> **Bridge-first architecture，Background-by-default execution，Desktop-on-demand。**

Bridge 是架构的长期中枢。capability 默认在 **background 通道**上执行（host shell、受管后台浏览器、agent harness）；可见桌面是按需经 Policy 获取的租用资源。Runtime 为 agent、浏览器与 computer session 以及未来的云端接续提供可靠的生命周期。

执行模型 —— 通道、转换以及为什么没有 AUTO mode —— 在 §5.8 中规定，由 [2026-10-04 执行模型评审](reviews/2026-10-04-execution-model-review.zh-CN.md)决定。

CodeBridge V2 **不是**：

- **一个 Computer 应用** —— 原生 macOS 应用只是宿主适配层；权威仍在 Bridge/Runtime daemon 中；
- **一个 CodexBridge 插件** —— 上游（upstream）代码在 CodeBridge 自有的适配层之后被消费；CodeBridge 从不把自己的领域注册进上游的工具注册表或会话模型；
- **一个云平台** —— 云是接续目标，而非权威记录系统；
- **一个 fleet 管理器** —— 个人路径上没有任何强制性的中心服务。

### 1.1 相对于第一方 Computer Use 的定位

2026-10-02 观察到：ChatGPT 桌面应用为 macOS 和 Windows 提供了第一方 Computer Use 插件，并支持按应用审批（[Codex Computer Use docs](https://developers.openai.com/codex/computer-use)）。因此，“模型能点击我的 Mac”本身并不构成差异化。

CodeBridge Computer Use 的正当性只来自第一方功能没有同时具备的性质：

- 可以从任意 ChatGPT 界面经由 Secure MCP Tunnel 触达这台机器，而不只是从运行在同一台机器上的桌面应用；
- 与文件、shell 和本地 agent 共用同一套 Session / Policy / Journal；
- 一份可被非 OpenAI 的 agent provider 使用的 ComputerSession 契约；
- 在 ChatGPT widget 内提供实时预览与人工接管。

Phase 1 的退出评审必须重新核查这一定位。

## 2. 设计目标

V2 必须做到：

- 默认运行在原生宿主之上；
- 对外暴露真实的开发环境，而不是 Docker 中的近似环境；
- 让面向 AI 的接口不依赖 OMP、Codex、OpenCode、macOS 以及任何单一 tunnel；
- 在 ChatGPT、tunnel 与 UI 断开期间保持本地工作存活，且不需要模型轮询；
- 让 Computer Use 与其他所有能力一样，通过同一套 Bridge、Policy 和 Journal 交付；
- 保证当人类控制或触碰机器时绝不注入 agent 输入；
- 为云端接续留下正确的接缝，但不绑定 Codex Cloud；
- 在能省力的地方复用 CodexBridge 的实现，但不让它拥有 CodeBridge 的领域；
- 为 Windows、Linux、更多 AI 客户端以及可选的未来 fleet 留出空间。

## 3. 证据基础

评审是拿代码和外部事实来检验设计的，而不只是拿 V2 文档本身。

### 3.1 在本仓库中已验证（`d251a3c`）

- `internal/agentops` 里有一个可用的 `RunManager`（状态机 `queued → running → completed | failed | cancelled | timeout | interrupted`、并发上限、取消、超时）、一个 SQLite `runStore`，以及按 Run 组织的 `RunEvent` journal，带 `SubscribeEvents` / `EventsAfter`。重启时，非终态 Run 会变为 `interrupted`；没有 reattach 或 resume。
- `agentops` 只导入 `internal/protocol` 和 `modernc.org/sqlite`。gRPC/Manager 的耦合只存在于 `cmd/client`（`run_event` / `run_heads` / `run_replay`）和 `internal/manager`（`RunEventBroker`、registry、OAuth）中。
- Harness 以 CLI 子进程方式启动，带各自的自动审批标志（`omp --auto-approve`、`codex exec --full-auto`、`opencode run --auto`）。
- OMP、Codex 和 OpenCode 的 `HarnessSessionAdapter` 实现已经存在并有测试，但**没有接入** Run；Run 不记录 provider 原生的 session id。
- 代码中不存在 Project、Session、Turn 或 Artifact 实体。
- Run 数据库位于 `os.UserCacheDir()`（macOS 上为 `~/Library/Caches/codebridge`）之下，这是一个可能被操作系统清理的位置。
- Run 行与 run event 是分两条语句写入的，而不是一个事务。
- V1 的 `permission_grant` 是一个模型可调用的 MCP 工具，被声明为只读，却能持久化 `always` 允许规则。模型可以批准自己的权限请求。
- Computer Use 没有代码，只有设计文档。
- CodexBridge 在本仓库中没有代码或 vendored 副本。目标上游现已从外部明确定位为 `Fanch-hui/codex-bridge`（默认开发主线 `win`，Apache-2.0）；但 CodeBridge 还没有固定具体 commit，也没有在本仓库中完成上游原样构建验证。

#### 3.1.1 Phase 0 实施更新

上面的基线保留为 `d251a3c` 时的 V1 记录。Phase 0 新增独立 Go daemon、最小 Swift App/probe、语言中立的 Host IPC/能力/Store 契约，以及 Application Support 下的 SQLite WAL Store。V1 保持不变。

**Phase 0 当前状态**（[最终收尾](evidence/phase0-final-closeout.zh-CN.md)，2026-10-04）：本地可执行 gate 全部 PASS —— 代码签名、外部 daemon 安装器、launchd 生命周期、peer 认证、`DAEMON_COMPUTER_TCC_MUST_BE_NONE` 守卫、App TCC 基线、**F2 CLOSED**（外部 daemon 在自身路径 subject 下被三个 Computer 服务全部拒绝，只有 App 持有授权）及其持久性、保护 Root SUPPORTED，以及锁定 / screen saver / DISPLAY_OFF_AWAKE / 睡眠 / 输入抢占安全 PASS，`TWO_CLASS_INPUT_TRUST_MODEL` 冻结。Phase 0 仍 **BLOCKED**，仅剩外部 gate：真实 Secure MCP Tunnel / ChatGPT 开发者模式界面与真实审批 widget 需要凭证和人工 UI；`FAST_USER_SWITCH` 实测为 `BLOCKED_NO_SECOND_USER`（其 Fail-Closed 模型路径已有单元证明）。生产级 `computer.input`、`computer.observe`、`computer.act` **尚未实现**；**Phase 1 NOT READY**。

此前的 [Phase 0 收尾](evidence/phase0-closeout.zh-CN.md) 与 [Phase 0B 收尾](evidence/phase0b-closeout.zh-CN.md) 属于历史记录。其中的 `PHASE_0_BLOCKED`、`F2 NOT CLOSED`、`ARCHITECTURE_AMENDMENT_REQUIRED` 结论已被外部 daemon 拓扑（F2 CLOSED）取代，原文不改写、仅标注历史。

### 3.2 外部验证（2026-10-02）

- Secure MCP Tunnel 是 OpenAI 的 [`tunnel-client`](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels)：它向 OpenAI 发起出站 HTTPS long-poll，并把 MCP JSON-RPC 转发给本地 MCP server，传输方式为 **stdio 或 HTTP**；支持流式结果。它服务的是私有 / 开发者模式连接，而不是公开的插件分发。
- Apps SDK（[reference](https://developers.openai.com/plugins/reference)）：tool-result `_meta` 只投递给 widget，对模型隐藏；`_meta.ui.visibility` 可以让某个工具只能从 UI 调用；widget 通过 `window.openai.callTool` 调用工具；widget CSP 的 `connectDomains` 管控 fetch/XHR。
- Codex Cloud（[docs](https://developers.openai.com/codex/ide/cloud-tasks)）在由 GitHub 仓库构建的已发布环境中运行任务。CLI 提供 `codex cloud exec`、`codex cloud list` 和 `codex apply`（通过 `git apply` 应用云端 diff，冲突时报错失败）。完全可脚本化的环境/任务生命周期仍是一个未决请求（[openai/codex#24777](https://github.com/openai/codex/issues/24777)）。
- 第一方 ChatGPT Computer Use 已存在于 macOS/Windows 桌面应用中（§1.1）。
- 目标 CodexBridge 上游是 `Fanch-hui/codex-bridge`。Phase 0 已对 `win` / `v1.3.4`、commit `7844bb608a9a4e96ed09c084589b7825db77aa3e` 的实际源码、LICENSE/NOTICE、模块边界、原样构建和 smoke 做审计；[capability/reuse matrix](evidence/phase0-upstream.md) 明确记录失败与限制，不把文档描述当成实现证明。

### 3.3 证据缺口

| 缺口 | 阻塞 | 关闭方式 |
| --- | --- | --- |
| CodexBridge 上游 commit 与模块边界 | 具体上游复用 | **CLOSED**：[Phase 0 源码/构建审计与 capability/reuse matrix](evidence/phase0-upstream.md)；未导入上游源码或类型 |
| ChatGPT widget 沙箱（web、桌面、移动端）内的 WebRTC 及其 CSP 交互 | Phase 2 | Phase 0 本地 HTML 界面 spike PASS；真实 ChatGPT 界面的媒体能力属于 **Phase 2 gate**（[媒体证据](evidence/phase0-webrtc.md)） |
| launchd daemon 及其 harness 子进程的 TCC 归属；它们**不得**继承 CodeBridge.app 的授权（grant） | Phase 1 安全 | **CLOSED** —— daemon 安装在 App bundle 之外、由 launchd 拥有，在自身路径 subject 下被屏幕录制、辅助功能与输入监控三项全部拒绝；harness 子进程同样被拒绝（[生产 F2](evidence/phase0c-production-f2.md)） |
| daemon 对受 TCC 保护项目 Root 的稳定按用户 Files-and-Folders 授权 | Phase 1 Project | **CLOSED —— SUPPORTED**：外部 daemon 持有自身名下的 Documents/Desktop/Downloads 授权，重启与同身份更新后仍然有效；缺权限时映射为 `permission_denied: host_permission_required`（[保护 Root](evidence/phase0b-protected-roots.md)） |
| `tunnel-client` 在 Streamable HTTP + Unix-domain socket MCP 目标模式下的受监管生命周期与重启行为 | Phase 1 入口（ingress） | **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**：本地 UDS 监管与 MCP 往返 PASS；缺少真实 ChatGPT 开发者模式会话与 Tunnel 凭证（[tunnel/widget](evidence/phase0b-tunnel-widget.md)） |
| 以编程方式进行的 Codex Cloud 交接 | Phase 5 | 在 Phase 5 重新评估 |

本文档中没有任何架构规则依赖于未经验证的 CodexBridge 内部实现。

**历史（Phase 0B，已被取代）：** responsibility disclaimer 备用方案当时被判定为 **CONTINGENCY_NOT_PUBLICLY_SUPPORTED**（[公开 API 调研](evidence/phase0b-responsibility.zh-CN.md)）—— launch environment constraints 只能校验 responsible process，不能声明免责，`ppid = 1` 也不是 TCC 隔离证明；未实现私有 API/SPI 或 entitlement 绕过。实际泄漏改由 §5.3 的拓扑修订（外部 daemon 安装）解决，这才是当前采用的 F2 机制；disclaimer 备用方案不属于当前设计。

## 4. 领域分解

此前的 "CodeBridge Core" 拥有八项职责：能力路由、项目/工作区、session、权限/审批、身份/凭证、skills/工具、事件总线与扩展注册表。这是一个 god-core：它把无状态的请求流水线与各自拥有不变量的有状态领域混在了一起。V2 把它拆开。

```text
Bridge kernel (stateless request pipeline)
  ingress adapter -> caller identity -> capability registry
  -> policy decision -> dispatch -> result shaping + audit event
        |
        v
Domain services (own state and invariants)
  Project      Policy          Secret       Runtime              Computer broker
  roots,       rules,          refs ->      sessions, runs,      computer sessions,
  writable,    approvals,      Keychain     provider sessions,   lease mirror,
  sensitive    grants,                      journal, artifacts,  engine link
  paths        caller ceilings              recovery
        |                                        |
        v                                        v
Provider ports
  AgentProvider (OMP / Codex / OpenCode)    ComputerProvider (native engine over Host IPC)
```

| 组件 | 拥有 | 不得 |
| --- | --- | --- |
| Bridge kernel | 请求信封、调用方解析、能力注册表、分发、审计事件发送 | 持有领域状态；按具体 provider 分支；自行决定策略 |
| Project | project id、已授权的根目录、可写标志、敏感路径规则 | 执行任何东西 |
| Policy | 规则、审批请求、授权（grant）、调用方上限 | 渲染 UI；接受源自模型的决策 |
| Secret | 密钥引用与 Keychain 访问 | 把密钥返回给远程调用方，或写入 Journal |
| Runtime | Session、Run、ProviderSession、Journal、Artifact 元数据、恢复、通知游标 | 把 provider 的会话内容当作 CodeBridge 生命周期事实 |
| Computer broker | ComputerSession 记录、policy 绑定、到 engine 的路由、controller 变更的 Journal 记录 | 抓取像素或注入输入 |
| Native host adapter (CodeBridge.app) | Computer engine（capture、input、InputArbiter）、审批呈现、通知、预览媒体、更新器 | 持有持久领域状态；决定策略 |

从 Core 概念中移除：

- **Event Bus** —— Runtime Journal 是唯一的事件骨架。进程内扇出是 Journal 的一个特性：先提交，再通知。瞬时信号（预览统计、打字进度）不是事件。
- **Extension Registry** —— Go provider 在 daemon 启动时注册；进程外 provider 通过 Host IPC 以能力握手方式接入。V2 没有动态插件加载。
- **Skills** —— 由 agent harness 拥有（OMP skills、Codex skills、`SKILL.md`）。在出现具体消费者之前，CodeBridge 不对 skills 做归一化。
- **Identity / Credential** —— 拆分为调用方身份（Bridge kernel）与密钥（Secret 服务）。

## 5. 进程拓扑

```text
ChatGPT (web / desktop / mobile)              local MCP clients (opt-in)
        |                                              |
OpenAI Secure MCP Tunnel (OpenAI-hosted)               |
        | outbound HTTPS long-poll                     |
tunnel-client (OpenAI binary, supervised by daemon)    |
        | Streamable HTTP over Unix-domain socket      |
        +----------------------------+                 |
                                     |                 | optional local adapter
                                     v                 v
                              Unix-domain MCP ingress
+-------v---------------------------------------------------------------+
| codebridged — Go, per-user LaunchAgent — AUTHORITY                     |
|   Bridge kernel | Project | Policy | Secret | Runtime | Computer broker |
|   AgentProviders -> harness subprocesses (omp / codex / opencode)      |
|   runtime.db (SQLite WAL) in Application Support                      |
+-------^---------------------------------------------------------------+
        | Host IPC v1 (Unix domain socket, versioned JSON-RPC + binary attachments)
+-------+---------------------------------------------------------------+
| CodeBridge.app — Swift, menu-bar login item — NATIVE HOST ADAPTER      |
|   Computer engine: ScreenCaptureKit, CGEvent, Accessibility, InputArbiter |
|   approval presenter, notifications, runtime views, updater           |
|   preview media (WebRTC, Phase 2)                                     |
|   upstream-derived modules behind CodeBridge-owned adapters           |
+-----------------------------------------------------------------------+
```

### 5.1 为什么是两个进程

**决策：** 两个 CodeBridge 进程 —— `codebridged`（权威）与 `CodeBridge.app`（原生宿主适配层）。

原因按优先级排序：

1. **生命周期。** Run 必须在 UI 退出、崩溃和更新后存活。用户随时可能退出应用；由 launchd 拥有的 daemon 满足“UI 重启不结束工作”。
2. **TCC 隔离。** 屏幕录制、辅助功能和输入监控是独立的 macOS 隐私边界，与应用/进程责任归属有关。Agent 会执行任意 shell 命令，因此启动 harness 的进程绝不能被归属到 CodeBridge.app 的 Computer 权限。把所有受 TCC 约束的操作保留在 CodeBridge.app 中，并由独立管理的 daemon 启动 harness，可以形成我们需要的权限边界。Phase 0 已实证这条边界是**物理层面的，而不仅是签名标识层面的**：位于 App bundle 内的 daemon 会被归属到 App 的 TCC subject，并以 App 的授权真实截屏；因此生产 daemon 安装在外部路径、由 launchd 拥有，macOS 会为其分配自身路径的独立 subject 并拒绝全部 Computer 服务（§5.3）。daemon 还在启动时与每个运行边界强制执行 `DAEMON_COMPUTER_TCC_MUST_BE_NONE`。
3. **平台划分。** Go daemon 跨平台，并且已经承载了 Runtime；computer engine 天然是按操作系统区分的（macOS 上用 Swift）。

被否决的替代方案：

| 替代方案 | 否决原因 |
| --- | --- |
| 用 cgo 调用 ScreenCaptureKit/CGEvent 的单一 Go 进程 | 把 TCC 授权放进启动 agent shell 的那个进程（违反 2）；ScreenCaptureKit 的异步 API 从 Go 调用很别扭；原生 UI 仍然必不可少 |
| 单一 Swift 进程（重写 Runtime） | 丢弃可用的 Go runtime 与 harness 代码；使 Windows/Linux 回退 |
| 把 Go runtime 作为库嵌入 Swift 应用 | 把崩溃域与生命周期耦合在一起（违反 1 和 2） |
| 由 Swift 应用以子进程方式监管 Go（此前 V2 的表述） | 退出 UI 会结束 Run，并把 Agent 进程树与持有 TCC 权限的 App 耦合，使我们要求的权限隔离难以证明和长期维护（违反 1 和 2） |

已接受的代价：一套带版本的 Host IPC 以及第二条工具链。缓解措施：Host IPC 的面积很小，而且**它本身就是** ComputerProvider 契约加上 UI 服务（[Provider 接口](provider-contracts.zh-CN.md) §7）。

### 5.2 职责

- **codebridged**：为每个 CodeBridge 工具提供 MCP 入口（ingress）；Bridge 内核；Project、Policy、Secret、Runtime 与 Computer broker；AgentProvider 与 harness 子进程；`tunnel-client` 监管；持久存储；恢复；通知游标。
- **CodeBridge.app**：computer engine；审批呈现；通知；runtime 视图；预览媒体；更新器；向 launchd 注册 daemon；派生自上游的桌面模块。
- **不属于 CodeBridge 的代码**：`tunnel-client`（OpenAI）与 harness CLI（第三方）。

### 5.3 生命周期归属

- **launchd 拥有 `codebridged`，且安装在 CodeBridge.app 之外**（2026-10-03 修订，Phase 0C spike 已实证）：daemon 是独立安装、独立签名的按用户 LaunchAgent，路径物理上位于 App bundle 外。修订依据（实测，非理论风险）：bundle 内拓扑中，TCC 把 daemon 的 Computer 权限授权 subject 解析为 `com.codebridge.app`，daemon 因此能以 App 的授权真实截屏（[Phase 0C 证据](evidence/phase0c-independent-daemon-tcc.zh-CN.md)）；daemon 位于外部路径且由 launchd 持有时，TCC 为其分配自身路径的独立 subject，默认拒绝全部 Computer 服务（[spike](evidence/phase0c-independent-daemon-tcc.zh-CN.md)）。原 `SMAppService.agent` 生命周期验收保留为 **HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY**；外部拓扑需要重新验收生命周期。与 App 保持同一产品版本、同一发布事务；不再要求“同一物理 bundle”。App 自身的登录项注册仍可使用 `SMAppService`。
- **daemon 以安装载荷（install payload）而非 bundle 内可执行文件的形式发布**：CodeBridge.app 在 `Contents/Resources/DaemonPayload/` 下携带已签名的 `codebridged`；`DaemonInstaller` 用 `SecStaticCode`/`SecCodeCheckValidity` 校验载荷、暂存副本与目标文件，原子安装并可回滚，写入 `~/Library/LaunchAgents/com.codebridge.daemon.plist` 并通过 `launchctl` bootstrap。旧的 bundle 内可执行文件与 daemon `SMAppService` 生命周期已移除；launchd 从外部路径（`~/Library/Application Support/CodeBridge/bin/codebridged`）拥有执行权。
- **`DAEMON_COMPUTER_TCC_MUST_BE_NONE`**（冻结不变量）：daemon 绝不得持有屏幕录制、辅助功能或输入监控授权。它只使用被动 preflight API 检查（绝不请求、绝不弹窗），在启动时与每个运行边界执行，违规即 Fail Closed，并在 `host.health` 中上报 `computer_tcc.safe`。Host IPC peer 认证还会拒绝可执行文件仍位于 App bundle 内的、签名有效的 daemon。
- **`codebridged` 监管 `tunnel-client`**，因为 tunnel 必须比 UI 活得更久。
- **CodeBridge.app 是一个登录项。** 退出它会移除 Computer 与审批 UI 能力（Fail Closed），但 Run 不受影响。
- **开发模式**：`codebridged` 可以在前台终端中运行，使用同一个存储与 IPC。

### 5.4 数据权威

| 数据 | 权威 |
| --- | --- |
| projects、sessions、runs、provider-session 绑定、computer-session 记录、events、artifact 元数据、policy 规则、授权（grant）、审批 | 排他地归 `codebridged` 存储（`runtime.db`） |
| host 安全读模型（最近上报的环境、权限状态、会话安全投影）及其回执（receipt） | `codebridged` 存储，且只能由已确认的 App `computer.state` 上报写入（§5.7）；App 负责观察，daemon 拥有持久投影 |
| 密钥 | Keychain；存储中只保存引用 |
| 当前谁可以注入输入 | CodeBridge.app 内的 InputArbiter；易失；任何重启后都以 `controller = none` 开始 |
| harness 会话的对话内容 | provider 原生存储（OMP JSONL、Codex rollouts、OpenCode DB）；CodeBridge 只保留 locator 与投影 |
| TCC 权限状态 | 操作系统；使用时查询，绝不缓存为真值 |

CodeBridge.app 只保存 UI 偏好设置。

### 5.5 故障与重启矩阵

| 事件 | Run | Computer | 恢复 |
| --- | --- | --- | --- |
| `codebridged` 崩溃 | harness 进程失去监管者；重启后非终态 Run 变为 `interrupted`；孤儿进程组通过记录下来的进程身份被找到并终止，或在 provider 支持时进行 reattach（Phase 3） | IPC 断开时 engine 放弃 agent 控制（`controller = none`） | launchd 重启 daemon；调用方从 Journal 游标处继续 |
| CodeBridge.app 崩溃或退出 | 不受影响 | 上报连接关闭（read EOF）；daemon 立即把 host 标记为不可用，并把所有非终态 ComputerSession 置为 `suspended` —— controller 为 `none`、human hold 为真、清空帧与租约 —— 且不臆造新的 arbiter epoch | App 重启后重新握手，恢复已持久化的 hold 或保守地重置；agent 必须重新观察 |
| tunnel 或 `tunnel-client` 挂掉 | 不受影响 | 进行中的模型动作失败；agent 租约（lease）按 policy 过期 | 监管者重启 `tunnel-client`；调用方查询状态 |
| ChatGPT 关闭 | 不受影响 | 租约过期 → controller 为 `none` | — |
| 更新 | 更新器请求 daemon 做准备；只要还有活跃 Run 就推迟重启，除非用户强制重启（强制 → `interrupted`，Phase 3 可恢复） | 会话结束；升级后未协商到的能力即不可用（Fail Closed），绝不假定其存在 | 只向前的存储迁移，并自动备份 |
| 屏幕锁定 / screen saver / fast user switching | Run 行为跟随 OS / provider；Phase 0 已记录 | 进入 `suspended`、`controller = none`、使 frame/geometry 失效并丢弃排队输入；fast user switch 会挂起非 console 会话拥有的 session，且绝不自动恢复 | 返回后必须重新观察；恢复是人工动作；不得重放排队输入 |
| 显示器关闭但仍唤醒（`DISPLAY_OFF_AWAKE`） | 不受影响 —— Run 与 daemon 继续 | 一个**不同于系统睡眠**的独立状态：Computer 仍然 Fail Closed（在显示器关闭与锁定耦合的机器上走锁定路径，否则走 arbiter 的 display/geometry 检查） | 显示器重新点亮后必须重新观察；不得重放 |
| 系统睡眠 | Run 行为跟随 OS / provider；Phase 0 已记录 | 进入 `suspended`、`controller = none`、使 frame/geometry 失效并丢弃排队输入 | 唤醒后必须重新观察；不得重放 |

### 5.6 版本偏差

- Daemon 与 App 使用同一产品版本和同一发布事务；daemon 作为独立签名组件安装在 App bundle 之外、由 launchd 独立拥有，以维持 Computer TCC responsibility boundary（2026-10-03 修订，见 §5.3）。
- Host IPC 握手携带协议 `major.minor` 与能力标志。主版本不匹配会禁用 Computer 与 UI 服务（Fail Closed）。次版本 N 与 N-1 可互操作，以覆盖更新窗口期。**能力协商按特性 Fail Closed**：未协商到 `computer_state`（或次版本低于 1）的对端，`computer.state` 返回 `unsupported`；未协商到 `computer`/`approval` 的对端则失去对应服务。绝不根据版本或角色臆断能力。
- 存储携带 `schema_version`；迁移只向前，且迁移前先做备份；不支持降级。
- 在 V2 内部，MCP 工具只做增量变更；破坏性变更会得到一个新的工具名。

### 5.7 Computer 状态上报（App → daemon）

`computer.state` 是唯一的**反向** Host IPC 路径：一个 App→daemon 的 JSON-RPC **请求**，daemon 在提交后才确认。它不是通知总线，也不是命令通道：它只上报 App 已经在本地观察并应用的状态，绝不命令输入、绝不授予权限。

- **权威归属。** App 拥有易失的 controller、校验与注入；daemon 拥有持久 ComputerSession 投影、host 安全读模型与 Journal。上报是*对账输入*，绝非授权：上报中清除 human hold 仅允许作为 App 的原生观察，daemon 绝不得把任何上报当作某次操作的人工授权。
- **协商。** 需要 `computer_state` 能力且协商次版本 ≥ 1，否则 `unsupported`；只接受已认证的 `app` 角色。
- **归属。** 在第一条有效 `reset` 上报时绑定唯一的上报连接；并发的第二个 owner 会被拒绝（在被拒绝期间，需等待前一个 owner 的断开钩子释放该路径并提交挂起）。归属由连接身份界定，绝不采信对端自报的 PID；实例复用围栏位于持久 store，而不是内存列表。
- **顺序与回执。** 上报携带 `arbiter_instance`（每次 App engine/连接重启都新建、绝不复用）与从 1 开始、连续的 `sequence`。daemon 拒绝缺口、拒绝更旧或同序号但内容不同的载荷，对字节等价的重复可返回原 ACK 而不重复写 Journal。每条被接受的上报都在**一个事务**中提交读模型、回执与 Journal 条目，并返回 `{arbiter_instance, sequence, journal_pos}`。
- **Reset 与断开。** 一个实例的第一条上报是 `reset`，所有 session 的 `controller = none` 且非 active。连接关闭（read EOF）时，以及 daemon 启动恢复时，daemon 立即撤销/挂起持久 Computer 投影：host 不可用、每个非终态 ComputerSession `suspended`、controller `none`、human hold 为真、清空帧与租约 —— 且不臆造新的 arbiter epoch。上报的 environment 与三项 permission 状态也一并置为 `unknown`，因为听不到的宿主没有可验证的姿态。空闲长连接靠 read EOF 检测，不靠租约轮询。
- **Hold。** `human_hold` 被持久化，绝不因重启或 reset 被清除；终态 session 不能复活，未知 session id 不能创建持久记录。
- **跨崩溃不承诺 exact-once。** 重启与重连只对账一个安全快照；被丢弃的易失转换可以由 disconnect/reset 的 Journal 事件表示。
- **故障锁存。** 断开或关闭时若持久挂起失败，会被锁存而不是只记日志：读模型报告 degraded，每条上报都被拒绝（`computer_state_faulted`）直到某次挂起成功提交；启动恢复失败会停止 daemon 启动。安全投影未能提交的宿主，绝不视为安全。
- **Observer 范围。** App 的被动 observer 只使用公开 API（`kCGSessionOnConsoleKey` 加 `NSWorkspace`/`NSApplication` 通知；不使用私有 `kCGSSession*` key），并把初始 console presence 视为 `unknown`。条件变化进入有界 FIFO（128）队列且不做合并；溢出强制 disconnect/reset。它上报 `sessions: []`，因为尚不存在生产 engine —— 绝不捏造 session，也不撤销本地输入（不存在注入路径；未来 engine 会在上报前于本地撤销）。由公开通知建立完整的屏幕锁定 / screen saver / fast user switch 判别仍是 Phase 1 gate。
- **契约边界。** 这条路径不携带像素、frame id、actor、grant 或审批 token。载荷有界（≤128 个完整 session 快照），未知字段忽略。持久回执是那一行 head；`host.health` 的 `computer` 块仅用于诊断，绝不构成权威。参数/结果详见 [Provider 接口](provider-contracts.zh-CN.md) §6。

### 5.8 执行模型：background 与 interactive 通道

决策来源：[2026-10-04 执行模型评审](reviews/2026-10-04-execution-model-review.zh-CN.md)；本节陈述规则。

- **两个执行通道，是 capability 的属性而不是模式。** `interactive` 是经 Computer engine 的 `computer.*` capability 族；**其余全部是 `background`** —— 在 daemon 自身进程域内执行、不持有 Computer TCC 权限、不经 arbiter、不占用可见桌面的 capability（host shell、受管后台浏览器、agent harness）。capability 的 channel 是声明式且全覆盖的；不存在按应用的路由。
- **没有 AUTO mode，也没有 router。** 所谓“自动升级”就是 agent 自己选择工具，并记录在 Journal 中。`computer_start` 由签名所有者 App 创建的一次持久、绑定主体的桌面访问授权准入；它绝不创建或消费逐操作审批。background-first 是工具面的默认形态，而不是运行时状态。
- **没有 per-Run channel 状态。** 一个 Run 可以同时使用两个 channel（例如一个 browser session 与一个 ComputerSession）。channel **按 Journal event** 记录（schema v3）；Run、Session、Policy、Journal、artifact 与 recovery 都与 channel 无关。只有一套 runtime —— 没有 `BackgroundAgentRuntime`。
- **转换。** background → interactive 是 `computer_start`（已持久委派、可见、可被抢占）。interactive → background 是 `computer_stop` 或任何既有的自动挂起（锁屏、睡眠、显示变化、IPC 断开、人类抢占）；降级总是自动发生，从不需要审批。
- **HUMAN_HOLD 的作用域。** human hold 作用于 ComputerSession（桌面 lease），绝不作用于 Run：桌面控制被 hold 时，同一 Run 中的 background 工作继续。桌面所有权仍是持久 ComputerSession 投影 + App arbiter，经 `computer.state` 对账 —— `controller = agent` 的活动 ComputerSession **就是**桌面 lease；不存在单独的 lease 概念。
- **后台浏览器（daemon 内部 engine）。** daemon 启动 qualified headless Chromium，独立受管 profile，经 CDP pipe 驱动，绝不导入/attach 日常浏览器。冻结的 §5.9 契约以 profile/BrowserSite Policy 与独立 output gate 取代早期四工具/flag 检查点。仅人工显式 local Open Login 可让受管浏览器 headed；它不是 ComputerSession，也不是静默升级 interactive。daemon 死亡关闭 pipe 并退出浏览器子进程。
- **Client 可见性。** App 拉取只读的 `host.health` / `runtime.health`（按 channel 区分的摘要：带 controller/hold 的非终态 ComputerSession、browser session、guard 状态、host 上报）；它绝不成为第二个权威。

### 5.9 浏览器快速执行与受管身份（P21–P27 FROZEN；发布门槛 OPEN）

提案：[2026-10-05 快速执行提案（2026-10-06 修订）](reviews/2026-10-05-fast-execution-architecture.zh-CN.md)。2026-10-05 的 Fast Execution Plane（daemon 内决策模型）已撤回；B15.5 的延迟问题改由浏览器 capability 契约与委派 Run 解决。提案编号 P20–P27；F1–F19 不变。

A20 历史（2026-10-11）：诊断 INCONCLUSIVE → control 修复前 matched FAIL（2/7）→ control 修复 `893fbb7` → control 修复后 7/7、因 editable 输出泄漏 FAIL → 输出修复 `0466555` 与有真实证据的 resumed PID 修复 `fb7dc1c` → [不改变工作负载的最终 matched 复测](evidence/phase1.6-p21-boundary-final-result.md) **PASS / FREEZE**。7/7 完成，46 caller turns / 46 browser calls 对照历史 115 eval（call round trip 减少 60.0%）；editable 内容暴露与 wrong-target effects 为 0。P21–P27 已实现契约/架构 FROZEN；P24/P25 正确性 CLOSED、P26 验收 PARTIAL；生产 Keychain OPEN / RELEASE、P26 TCC/Local Network/prompt 分类 OPEN。架构冻结不等于生产发布就绪；P20/browser_executor 仍属 Phase 3。

- **权威内不放决策模型；常规决策可以委派（P20）。** `codebridged` 不承载 LLM。浏览器动作由调用方或其委派的 Run 决定；常规语义步骤不必回到 Main Agent。标准 `browser_executor` ModelPolicy role（§14）以普通 AgentProvider Run 运行，只拿到有界子任务、当前 observation 与浏览器工具 —— 没有长期记忆，也不在子任务之外做规划 —— grant 衰减为父级指名的 (profile, site) browse grant 与凭证 grant，受继承的预算、取消与 Journal 约束，遇到子任务之外的任何情况即返回父级。它的默认绑定 DeepSeek v4.1 Flash、thinking off 是 ModelPolicy 配置，不是架构。
- **引用目标的动作（P21）。** `observe` 返回紧凑有界的授权元数据、ref 与按来源剪枝的页面文本；excerpt、DOM 派生 name/context 与 editing-host option label 排除 native/editable/password 内容。独立非编辑业务结果仍可读。private read-only isolated-world capture、generation check 与 frame/output gate 保持权威。不暴露原始 HTML、默认截图、caller selector/坐标/JavaScript。
- **带逐动作复核的批量（P22）。** 一次调用可携带基于同一 observation 的有序批量。daemon 在每个动作前复核 document、精确 target identity、role/name、enabled/visible、origin 与 Policy；首个 mismatch、navigation、dialog、popup 或 origin change 停止后缀。机械步骤与有界 wait 融合；结果报告 completed/refused/unknown/skipped effects，仅 state/output gate 允许时附 fresh observation，否则显式 observation_unavailable。不 rollback 或 retry 不确定 effects。
- **受管身份与按站点限定的权限（P23）。** 临时 profile 在 session end/recovery 时删除；持久身份是本地创建/删除的用户级命名 profile，归 daemon 所有、不归 Project，metadata 在 store、文件在 daemon 数据目录（`0700`）。一个 nonterminal BrowserSession 独占一个 profile，包括 login handoff。权限为对 (profile, BrowserSite) 的 `browser.browse` grant；BrowserSite 是 CodeBridge 自己的 scheme + 固定 PSL host 分组 + effective port，不是 cookie scope。named profile 无通配。request-stage Fetch 与暂停式 Target attachment 拒绝已安装拦截的未授权 HTTP(S) Document 请求；独立输出 gate 挡住所有未授权文档内容。取消可能替换旧 page；不承诺 rollback、自动 OAuth replay、transit 豁免或全局无 egress。未授权 frame 不透明。第三方 cookie deny 是纵深防御。
- **人工专属认证（P24）。** 密码元数据可有 ref，值绝不返回；仅 P27 注入受保护凭证。`auth_required` 写 Journal，不打开窗口。trusted local_ui Open Login 在同一 profile 将 headless 替换为 headed；整个 login/starting 关闭 observe/act/navigate。正常 close 恢复至新的 headless blank、新 engine epoch、持久 live PID、正常 site gate 与新 ref。close 不证明认证成功。Phase 2 前需在 Mac 本地操作；此规则取代 §5.8 历史上延后 interactive login 的描述。
- **受管浏览器原生窗口边界（P25）。** background 执行不显示受管浏览器窗口；仅显式 local Open Login 显示它。PID-scoped native 验收证明 background 0 → headed 1 → closed/resumed 0。不推断通用 macOS focus/frontmost 保证。
- **凭证与数据边界（P26）。** profile 的 cookie 与存储绝不经由 CodeBridge 离开 daemon：没有工具返回它们，Journal 既不记录它们也不记录输入值或页面文本，不导入/导出，没有调用方 JavaScript。这约束的是 CodeBridge 接口，不是同 uid 主机进程：在可选沙箱执行（§13.4）之前，同 uid 进程可以复制 profile 目录。一个 (profile, site) grant，就是对该站点已登录身份的 grant（ER1）。所有受管 profile 浏览器都拒绝页面权限请求（摄像头、麦克风、屏幕捕获……），使 daemon 子进程不会成为 Computer TCC 主体（F2）；可见登录上线前须以 spike 验证 headed 实例的 TCC 归属，以及两种 launch mode 都不产生 background Keychain/Local Network prompt。本版本拒绝文件选择器与下载。
- **凭证 vault 与 secure fill（P27）。** 网站凭证是 Keychain Secret 条目（§13.5），仅本地录入、绑定一个精确 HTTPS origin；store 只存 reference，模型只得 id/label/origin metadata。secure_fill 需要 local_ui 授予的 secret.read、browse 权限与同 form 中两个已观察 native input ref。在绑定 execution context 的 guard 中，于 write boundary 复核 top/frame 精确 origin 与 target identity；dispatch 前 mismatch 零写入。observation、Journal、MCP 不直接 echo credential/value；页面派生输出经过过滤，但受信目的地 origin 收到凭证，不声称对其脚本的信息流保密。dispatch 后 partial/unknown effects 被报告，不 replay。

本提案延后（附触发条件）：daemon 内决策模型、从登录窗口录入 vault、一次性验证码与 passkey、受管浏览器内的视觉动作、文件上传/下载。

## 6. 入口（ingress）与调用方身份

每个请求都会变成一个与传输无关的信封：

```text
Request
  request_id
  caller        {class, principal, ingress, hints}
  capability    tool name
  args
  session_id?   project_id?
  idempotency_key?
```

| 调用方类别 | 来源 | 上限 |
| --- | --- | --- |
| `remote_ai` | Secure MCP Tunnel —— ChatGPT 模型或 widget | 本地配置的远程上限；模型永不审批；widget 只能通过需显式启用的 `remote_human` 通道、凭借仅经 `_meta` 下发的审批 token 进行审批（§13.2） |
| `local_ui` | 通过 Host IPC 的 CodeBridge.app；审批必须由用户在原生审批 UI 中显式操作 | 可以审批；v1 信任“已验证签名的 App + 显式 UI 手势”，不把它描述成生物识别级的人在场证明 |
| `local_mcp` | 经由 stdio shim 的本地 MCP 客户端 | 需要显式启用；默认禁用 `computer.*` |
| `agent_internal` | 由 CodeBridge 启动的 agent run 用 run 作用域的 token 回调 | 最多不超过父 Run 的授权（grant） |

规则：

- **没有未认证的 loopback TCP 监听。** 默认绑定是一个 stdio shim，连接到 `0700` 按用户目录下的 Unix domain socket，并做 peer-UID 校验。如果真的启用 loopback HTTP 绑定，则要求 bearer secret 以及 Host/Origin 校验（DNS rebinding）。
- **Tunnel 是远程认证边界。** 只把它关联到用户自己的 ChatGPT workspace 与 Platform organization。可以固定 `openai/subject` 作为纵深防御；它只是一个提示，不是认证。V1 内嵌的 OAuth 授权服务器不属于个人路径。
- **在传输层，widget 调用与模型调用无法区分。** 它们经由同一个 tunnel 到达。唯一的区分方式，是持有随 tool-result `_meta` 投递的授权（grant），而模型永远看不到它（§12）。
- **不做 TCC 的 confused deputy。** 同用户的本地进程本来就拥有用户的文件与 shell 能力，但没有授予 CodeBridge.app 的屏幕录制 / 辅助功能授权。本地入口（ingress）不得把这些授权发放出去：`computer.*` 只通过 daemon 监管的 tunnel 入口提供给 `remote_ai`（以每次启动的 secret 认证），以及提供给 `local_ui`；`local_mcp` 需要显式启用。这缩小了同用户风险，但并未消除它；残余风险已被记录在案。

## 7. 领域模型

```text
Project            authorization boundary for files, shell and agents
Session            durable working context; groups work; scope for "session" grants; never completes
 ├─ Run            one execution with a state machine and a terminal result
 ├─ ProviderSession harness-native conversation binding (OMP session, Codex thread, OpenCode session)
 └─ ComputerSession leased control of one computer target
Event              journal entry on a stream
Artifact           metadata for a durable output
```

### 7.1 实体

以下为概念性字段；确切的 schema 在 Phase 0 定义。

**Project** —— `prj_…`；name；roots；可写标志；敏感路径策略。

**Session** —— `ses_…`；零个或一个 `project_id`；title；origin（调用方类别、外部会话（external conversation）提示）；status 为 `open | archived`。Session 没有运行态，也没有结果。它把 Run 与 ComputerSession 分组在一起，并且是 `session` 授权（grant）的作用域。

**Run** —— `run_…`（保留 V1 的 id 格式）；`session_id`；`project_id`；kind 为 `agent | cloud`；executor（provider、model、autonomy mode）；可选的 `role`、`parent_run_id`、`continues_run_id`、`provider_session_id`；status（V1 状态机不变）；运行期间的进程身份（pid、启动时间、进程组）；最终输出引用；错误类别；`last_seq`。

**ProviderSession** —— `psn_…`；provider；原生 id；locator（仅本地，绝不导出）；`project_id`；capabilities（resume、history）。每个 ProviderSession 至多有一个活跃 Run。

**ComputerSession** —— `cmp_…`；`session_id`；当由 agent run 驱动时的可选 `run_id`；target；state；controller `{kind: agent | human | none, holder, channel: local | remote}`；`controller_epoch`；租约（lease）`{holder, expires_at}`；已授予的 verbs 与应用选择器；`last_frame_id`；`geometry_generation`；capabilities。ComputerSession 是一个被租用的资源，而不是带结果的目标，因此它**不是** Run。

**Artifact** —— `art_…`；producer（run 或 computer session）；kind；reference（path、git ref、provider URI）；digest；size；sensitivity；retention class。只为持久输出创建：patch、commit、branch ref、报告、测试结果、云端结果，或用户显式保存的截图。观察帧（frame）不是 Artifact。

### 7.2 有意不做成实体的东西

- **Turn。** 各 harness 对 turn 的定义不同（Codex turns、OMP `turn_end`、一次性 `exec`），而 computer use 用的是 action batch。存储 Turn 只会重复 provider 原生状态。Turn 是事件上的可选 `turn_ref` 加上一个 UI 投影。
- **AgentContext / ComputerContext / CloudContext。** 由类型化记录取代：ProviderSession、ComputerSession 与 `kind = cloud` 的 Run。通用的 context 袋子终将变成什么都能塞的垃圾场。

### 7.3 命名规则

不加限定的 **Session** 一词永远指 CodeBridge 的 Session。另外两个永远带限定词：**ProviderSession** 与 **ComputerSession**。ChatGPT 的一次对话是一个**外部会话（external conversation）**。

### 7.4 共享契约，各自独立的状态机

此前的规则“agent、computer 与 cloud 共用一个生命周期模型”被取代：各领域共享 ID、Journal、policy 与 Artifact 契约，但它们**不**共享状态机。Run（目标 → 终态结果）与 ComputerSession（带 controller 的租用资源）是不同的东西。

### 7.5 关系

- 恢复一个中断或已完成的 agent run，会在同一个 `provider_session_id` 上创建一个带 `continues_run_id` 的新 Run。
- 编排产生的子节点是一个带 `parent_run_id` 的 Run。
- 云端接续是一个 `kind = cloud` 且带 `continues_run_id` 的 Run。
- Run 绝不在 executor 之间迁移。

### 7.6 Session 解析

显式给出的 `session_id` 必须属于调用方的 principal。否则 Bridge 使用外部会话（external conversation）提示加上 project 来寻找一个打开的 Session，或者创建一个。仅有 session id 本身绝不构成任何授权。

### 7.7 V1 兼容性

`agent_runs` 映射为 `kind = agent` 的 Run 加上新列；`agent_run_events` 映射为流 `run:<id>` 上的事件，并沿用它们现有的 `seq`。RunStatus 状态机以及 RunManager 的并发、取消与超时语义保持不变。

## 8. 事件 Journal

```text
RuntimeEvent
  pos           global monotonic journal position (local subscription cursor)
  stream        run:<id> | computer:<id> | session:<id> | host | system
  seq           contiguous per stream (gap detection, idempotent replay)
  at
  session_id    project_id?
  source        bridge | runtime | agent | computer | policy | system
  kind
  channel?      background | interactive — the execution channel of the
                capability the event records (schema v3); lifecycle and host
                safety events carry none
  turn_ref?     correlation_id?
  payload       bounded, metadata first
  raw_ref?      local locator of a provider raw record
```

序号决策：

- **按流的 `seq`** 泛化了 V1 按 Run 的 `seq`；V1 事件保留原有编号；
- **全局 `pos`** 用一个游标（而不是每个 Run 一个）服务“X 之后的所有内容”这类订阅（UI、通知）；
- **没有按 session 的序号**：Session 长期存活并且并发运行工作；按 session 的计数器只会把不相关的写入者串行化，却带不来任何额外保证。

权威性与持久性：

- Journal 对 CodeBridge 的生命周期事实具有权威：Run 状态、审批与授权（grant）、controller 变更、host 安全上报、Artifact 创建。
- 状态变更与其事件在**一个事务**中提交（V1 是分开写的）。`computer.state` 上报只有在读模型更新、回执与 Journal 条目一起提交之后才会被确认。
- Run 的终态转换与审批决策在被确认之前就已持久化。
- 实时投递只是提交之后的通知；订阅者通过游标恢复。
- 对话内容的权威仍然是 provider 原生历史。

绝不写入 Journal：像素、视频、密钥、完整文件内容、隐藏的模型推理。Computer 事件携带帧（frame）元数据（id、尺寸、digest、display、epoch），绝不携带图像。

保留策略：生命周期与 policy 事件予以保留；`harness.raw` 与啰嗦的 provider 事件受保留上限约束（V1 会永远保留它们）。

初始 kind：`run.*`、`agent.message`、`agent.tool.*`、`provider_session.bound`、`policy.approval.requested`、`policy.approval.decided`、`computer.session.*`、`computer.observed`、`computer.action`、`computer.controller.changed`、`computer.state.reported`、`computer.state.disconnected`、`computer.state.recovered`、`computer.state.updated`、`computer.session.suspended`、`browser.session.*`、`browser.page.navigated`、`artifact.created`、`host.health`。

## 9. Provider

本节为摘要；细节见 [Provider 接口](provider-contracts.zh-CN.md)。

- **现在冻结（Frozen）**（已有实现，或属于 Phase 1）：AgentProvider、ComputerProvider（Host IPC 的 `computer` 服务）、capability descriptor 与事件发射契约。
- **内部端口**，不是公开扩展点：ingress adapter、SecretStore、ApprovalPresenter、Notifier、TunnelSupervisor。
- **延后（Deferred），有意不定义**：CloudProvider、workspace 检查点（checkpoint）（原 SnapshotProvider）、独立的 MediaProvider、SkillProvider、ControlPlane/Fleet 与沙箱执行。只写下了对它们的约束条件。

依赖规则：

- Provider 只依赖它实现的端口、事件发射契约和错误模型。
- **Provider 绝不调用其他 provider。** 组合发生在领域服务中（由 Runtime 协调 checkpoint 与 cloud），或者通过 Bridge 请求发生（需要 computer 的 agent 以 `agent_internal` 身份调用 CodeBridge 工具）。
- Bridge 内核绝不导入具体的 provider。

## 10. Runtime 可靠性

- 一旦 Run 启动，它就归 `codebridged` 所有，而绝不归发起它的那个请求。
- ChatGPT、tunnel 与 UI 的断开不会结束 Run（§5.5）。
- 恢复：启动时，非终态 Run 变为 `interrupted`（沿用 V1 行为）。记录下来的进程身份用于定位孤儿 harness 进程组；除非 provider 支持 reattach，否则它们会被终止。Resume 会在同一个 ProviderSession 上创建一个新 Run。
- **无需模型轮询的通知。** 在 Secure MCP Tunnel 之上，ChatGPT 侧只会收到由它自己发起的请求所对应的数据。因此：
  - 模型永不轮询；
  - 可见的 widget 可以维持一个有界 long-poll（`events_wait(cursor, timeout)`，一个仅 UI 可用的工具），并在终态事件发生时发送后续消息；
  - CodeBridge.app 发送本地通知；
  - 存在状态工具，供用户显式检查和恢复。
- 不需要 Manager、SSE 中继或公开推送服务。
- 存储从 `~/Library/Caches` 迁移到 `~/Library/Application Support/CodeBridge/`。

## 11. Computer

### 11.1 组件

- **Computer broker**（daemon）：ComputerSession 记录、policy 绑定、MCP 工具、Journal 记录。
- **Computer engine**（CodeBridge.app）：ScreenCaptureKit 采集、CGEvent 注入、Accessibility 查询，以及 **InputArbiter**。engine 是唯一会投递输入事件的组件。

### 11.2 目标

| 目标 | 状态 |
| --- | --- |
| `display` | Phase 1 的输入与观察目标 |
| `window`、`application` | 目前用作观察过滤器与输入作用域；以后作为主要目标（窗口移动与遮挡会使窗口相对的输入在不做额外检查时变得不安全） |
| `browser` | 未来独立的 target/provider，带 `browser.*` 权限，因为 DOM 访问会暴露 cookie 与凭证 |
| `virtual` | 未来的隔离桌面或 VM |

### 11.3 帧（frame）与坐标

- 每一次观察都会产生一个**帧（frame）**：`frame_id`、display id、图像尺寸、display 逻辑尺寸、缩放因子、display 原点在全局坐标中的位置、采集时间、`arbiter_instance`、`controller_epoch`、`geometry_generation`、被排除的窗口。
- 模型坐标位于**所引用帧的图像空间**中。engine 负责把图像 → display 逻辑点 → 全局 CoreGraphics 坐标做映射。Retina 缩放与面向模型的降采样对模型不可见。
- 图像在尺寸与字节数上都有上限；降采样会记录在帧中。

### 11.4 Controller 状态机

ComputerSession 的状态：`starting → active ⇄ suspended → closed`，或 `failed`。

`controller ∈ {agent, human, none}`；`human` 携带 channel，为 `local` 或 `remote`；`holder` 标识持有控制权的 ComputerSession 与调用方。

- **每个宿主 GUI 登录会话只有一个输入持有者。** 键盘焦点是宿主全局的；多显示器不会产生相互独立的输入通道。仅观察的 session 可以并发运行。
- 每一次 controller 变更都会递增 `controller_epoch`，它在同一个 `arbiter_instance` 内单调递增。重启会创建一个新的 instance。
- **初始获取** `none → agent` 需要 `computer.input` 授权（grant）和一个租约（lease）。
- `agent → human`（接管）是立即的。
- `agent → none` 发生在暂停、租约过期、本地输入抢占、紧急停止、权限撤销、目标 display 变更或 IPC 丢失时。
- 当人工链路丢失时 `human → none` —— 绝不 `human → agent`。
- **人工保持（human hold）。** 任何由人发起的转换（接管、暂停、本地输入抢占、紧急停止）以及任何人工链路的丢失，都会把 session 置于人工保持（human hold）。要脱离人工保持转向 `agent`，需要人工显式 Resume；模型无法重新夺回控制权。其他转向 `none` 的转换（租约过期、display 变更）允许在授权（grant）仍然有效的前提下重新获取控制。
- IPC 丢失、应用重启或 daemon 重启会结束所有 session 的 agent 控制；工作只能在一个新打开或重新激活的 session 中、基于全新观察继续进行。

### 11.5 输入有效性 —— 为何仅靠 `controller_epoch` 还不够

只做 epoch 检查会漏掉：已经在执行中的动作、基于过时屏幕规划的输入、几何变化，以及在与注入不同的进程中所做的检查。因此每个 action batch 都会引用它规划所依据的 `frame_id`，并且 engine 仅在下列条件满足时才执行：

1. ComputerSession 处于 active、持有输入且 `controller = agent`；
2. 该帧的 `arbiter_instance` 与 `controller_epoch` 等于当前值 —— 这也会强制在任何 controller 变更（包括 Resume）之后做一次全新的观察；
3. 该帧的 `geometry_generation` 等于当前值（分辨率、排列或缩放变化都会使其失效）；
4. 该帧的年龄在 policy 上限之内；
5. 当前输入目标位于已授予的应用作用域内，且不是受保护界面（§11.7）：指针事件重新命中测试该坐标下的窗口/应用；键盘事件重新检查当前获得焦点/最前台的应用与焦点目标。

在单一串行化的 injector 上，检查 1–5 会在每次提交底层事件之前立即重做。因此指针命中测试和键盘焦点检查发生在注入时，而不是只在 batch 开始时做一次。batch 执行中途发生变化会中止剩余部分。中止或被抢占时，engine 会释放它所持有的每一个按键与鼠标键。batch 按顺序执行，并在第一次失败时停止。

macOS 仍可能在最后一次 OS 查询与 CGEvent 真正投递之间改变焦点或窗口层级。CodeBridge 无法在存在并发/对抗性窗口变化时证明事件一定落到最初预期的窗口；这是明确记录的残余竞态。只要能够观察到焦点、作用域或受保护界面发生变化，就必须立即中止。

**Phase 0 对该规则的验证属于 fixture 级，不是生产注入验收。** 指针 hit-test 重校验、受保护界面拒绝与 IPC 丢失挂起是通过状态 fixture 演练的，最前台/焦点检查验证的是一条实时读取路径 —— 都不是生产 injector 内部的逐事件检查。`geometry_generation` 关闭了 stale-frame 的 TOCTOU，但不能证明投递瞬间最前台/窗口顺序未变。把这些结果提升为生产注入验收被明确否决；真实串行 injector 内的逐事件作用域重校验仍是 **Phase 1 安全 gate**（见[收口评审](reviews/2026-10-04-architecture-closure-review.zh-CN.md) R5/N5）。

校验与注入在同一进程内完成。如果在 daemon 中校验、在 app 中注入，就会留下一个跨进程的检查时刻/使用时刻（time-of-check/time-of-use）窗口。

### 11.6 人工/agent 互斥

不变量：**当人类控制机器或正在物理使用机器时，CodeBridge 绝不注入 agent 输入。**

- **本地输入抢占。** 一个只监听的事件 tap 检测并非由 engine 发起的输入。当 `controller = agent` 时，它会在下一个 agent 事件之前抢占为 `none`（epoch++）。如果无法安装该监控（缺少权限），`computer.input` 不可用 —— Fail Closed。
- **`TWO_CLASS_INPUT_TRUST_MODEL`（冻结）。** macOS 公开 API 可以证明事件*由哪个进程*投递，并能在 engine 注入的事件上携带按 session 的自有标记（self marker），但无法可靠区分真实硬件与第三方 synthetic 来源。因此生产模型只有两类：**selfSynthetic**（本 engine 的 PID 加当前 per-session 标记）受信任；**nonSelfInput**（其余一切 —— 硬件、第三方 synthetic、被剥离标记的自身事件、来源未知）一律抢占并 Fail Closed。来源未知绝不视为安全。
  - **明确说明的限制：** self marker 是防混淆信号，不是密码学保护。能读取该标记并伪装成 App 投递 PID 的同用户恶意进程，不在本模型能证明的范围内；这类进程本身已需要相同的 TCC 授权，并由 §13.2/§13.5 的同用户残余风险覆盖。本模型刻意选择“宁可误抢占，不可误信任”。
- **紧急停止。** 菜单栏控制项与全局快捷键，由 arbiter 在进程内处理。
- **远程人工输入**（Phase 2）仅在 `controller = human(remote)` 时通过预览数据通道进入 engine。

### 11.7 受保护界面

采集会排除 CodeBridge 自己的窗口（审批提示、授权（grant））。输入被拒绝投递给 CodeBridge 自己的窗口、操作系统的安全界面（系统设置中的隐私面板、认证与安全代理、Keychain 访问），以及用户配置的应用（如密码管理器）。受保护界面与 App 作用域检查必须在每一次注入指针或键盘事件之前重新执行。agent 绝不能通过点击来批准自己的权限。

### 11.8 权限与隐私

- `computer.observe` —— 截图会离开本机发送给 AI provider；这一点会告知用户。
- `computer.input` —— 始终携带应用选择器。
- `computer.preview` —— Phase 2。

授权（grant）受 ComputerSession 租约（lease）约束。TCC 权限在 session 启动时以及每次使用时都会检查，因为它们随时可能被撤销。帧（frame）只存在于内存中，默认不持久化。

### 11.9 多显示器、分辨率与应用切换

- Phase 1 把 session 绑定到单个 display；落在它之外的输入会被拒绝。
- Display 重新配置会递增 `geometry_generation`；如果目标 display 消失，session 会被挂起。
- 在应用作用域内允许切换应用或窗口；会落到作用域之外的输入会被拒绝。
- 锁屏、屏保、非 console 会话或系统睡眠会挂起本地桌面 session。锁屏后的图形访问必须使用经过显式配置与认证的 macOS Screen Sharing / Remote Management 会话；CodeBridge 绝不注入锁屏密码或绕过本地会话保护。
- **`DISPLAY_OFF_AWAKE` 与系统睡眠不同。** 物理显示器关闭不会停止 Run 或 daemon，但状态转换会使旧 frame、controller 与排队动作全部失效。只有 ScreenCaptureKit 返回带像素的新 `.complete` / `.started` 帧时，观察才可恢复；blank、suspended、stopped、状态缺失及超时全部失败。该环境下输入仍关闭，避免观察路径点亮物理显示器。详见 [无人值守远程桌面 ADR](unattended-remote-desktop.md)。

### 11.10 动作模型

**原语（已冻结）：** `move`、`click`、`double_click`、`drag`、`scroll`、`type`、`keypress`、`wait`。线上格式是带能力协商的 tagged union；未知 kind 会以 `unsupported` 被拒绝。`type` 与 `keypress` 在每一个实际发送的 key event 前都必须重新检查当前焦点/最前台 App 是否仍在授权作用域内；一旦焦点切到越权或受保护目标，立即中止剩余输入。

不属于 computer 动作：

- `script`（AppleScript、由 shell 驱动的 UI 自动化）属于 shell/自动化能力，归 `shell.execute` 类 policy 管，因为它会绕过帧（frame）与应用作用域检查。
- `browser_script` 属于未来的 browser target/provider，带 `browser.*` 权限。
- `workflow` 是 Runtime 关注的事（一个 Run 或编排），由原语组合而成。

未来的观察模式可能返回 accessibility tree（`observe.ax_tree` 能力）。

### 11.11 Host 状态上报

engine 是唯一能够观察真实宿主环境与权限状态的组件。它通过狭窄的 `computer.state` 请求（§5.7）上报给 daemon，daemon 在提交回执后才确认。规则：

- 上报只能 App→daemon，需要协商到 `computer_state` 能力，且只接受已认证的 `app` 角色；
- 它绝不命令输入、绝不授予，也绝不携带像素、frame id、grant 或审批 token；
- App 先在本地应用状态转换，再通过串行后台队列发送；daemon 不把轮询 App 当作权威；
- 上报失败或连接断开时，daemon 挂起持久投影，而不是假定最后状态仍然成立；
- daemon 绝不得把任何上报当作人工授权；`human_hold` 被清除只是一次原生观察，要把控制权交还 agent，daemon 仍要求显式的人工 Resume。

本 checkpoint 实现了被动 host observer 与上报客户端、带有序回执的持久投影以及 suspend-on-loss；**已在隔离收口 smoke 中验证**（[记录](evidence/architecture-closure-local-20261004.json)；限制见[收口评审](reviews/2026-10-04-architecture-closure-review.zh-CN.md) §6）。上报器当前上报 `sessions: []`，因为尚不存在生产 engine；它绝不捏造 session，也不撤销本地输入 —— 撤销是未来 engine 在上报前于本地应用的行为。**尚未实现：** 生产级 `observe`/`act` 以及任何输入注入 —— 见 [Provider 接口](provider-contracts.zh-CN.md) §6。

## 12. 数据面

- **模型面（MCP）：** 观察以 MCP image content 加帧元数据的形式呈现；action batch；状态。
- **人工面（WebRTC，Phase 2）：** 从同一采集流水线到 ChatGPT widget 的实时视频；远程人工输入经由 data channel。

规则：

- 实时视频绝不进入模型上下文；
- 模型控制绝不依赖 WebRTC；
- 媒体故障绝不改变 ComputerSession 状态，唯一例外是失去远程人工控制者时会把 `controller = none`；
- 预览默认绝不录制。

最小基础设施 —— **没有 Manager**：

- **信令：** 经由同一个 tunnel 的仅 UI 可用的 MCP 工具（`_meta.ui.visibility = ["app"]`）；携带已收集候选的 SDP。默认没有公开的信令服务。
- **授权（grant）：** daemon 签发绑定到某个 ComputerSession 的短时 view/control 授权，随 tool-result `_meta` 投递（仅 widget 可见，对模型隐藏）；在可用时绑定到 widget 实例（`openai/widgetSessionId`），停止时撤销。
- **STUN：** 可选运维配置放在绝对路径的私密（`0600`）JSON 文件中，通过 `CODEBRIDGE_PREVIEW_ICE_CONFIG_FILE` 或 `-preview-ice-config-file` 选择；符号链接、不安全权限、错误 URL 或未知字段都会使 daemon 启动时 Fail Closed。
- **TURN：** 直连 ICE 失败时唯一必需的公开组件。优先使用 `turnRest`：CodeBridge 只在 daemon 私密配置中保留 coturn 长期共享密钥，为每个 viewer 签发随机用户名、60–600 秒到期时间及 HMAC-SHA1 凭据，仅将短时凭据放入 `preview_view` 结果 `_meta`。不支持 TURN REST 的第三方服务仍可使用静态 `iceServers` 凭据。模型可见输出、日志和持久化 Store 均不接收上述凭据；中继只能看到 DTLS-SRTP 密文。
- **私密文件示例：** `{"iceServers":[{"urls":["stun:stun.example.net:3478"]}],"turnRest":[{"urls":["turn:turn.example.net:3478?transport=udp","turn:turn.example.net:3478?transport=tcp"],"sharedSecret":"<coturn static-auth-secret>","ttlSeconds":300,"usernamePrefix":"codebridge"}],"iceTransportPolicy":"all"}`。`relay` 强制 TURN；`all` 先允许直连/STUN，再回退 TURN。受限网络仍需能访问 TURN 监听端口及 relay 端口；已部署 TLS relay 时可配置 `turns:`。
- **回退方案：** 如果 widget WebRTC 或基于工具的信令被证明不可行（Phase 0 技术验证（spike）），就使用无状态的 rendezvous 中继 —— 一个以不可猜测的 grant id 为键的邮箱，没有账号，也没有 session 状态。它绝不能演变成一个 Manager。

## 13. 安全模型

### 13.1 权限

Permission = **verb + resource selector**。

- Verbs：`filesystem.read`、`filesystem.write`、`shell.execute`、`agent.start`、`agent.cancel`、`computer.observe`、`computer.input`、`computer.preview`、`git.push`、`cloud.upload`、`cloud.execute`、`network.connect`、`secret.read`。
- Selectors：project 与 path glob；命令前缀；app bundle id；host 与 port；secret id；provider 与 autonomy mode。
- Effects：`allow`、`deny`、`ask`。Deny 永远优先。未匹配即 `ask`。
- 授权（grant）作用域：`once`、`session`、`project`、`always`。Computer 授权还受租约（lease）约束；`project` 作用域不适用于 computer verbs。

### 13.2 审批通道

| 通道 | 允许的作用域 | 说明 |
| --- | --- | --- |
| `local_ui` | all | 最强；每一次决策都要求用户在 CodeBridge.app 中显式操作 |
| `remote_human`（widget，需显式启用） | `once`、`session` | 从 Phase 1 起用于纯审批流程；绝不 `project` / `always`；绝不 `secret.read` 或 `cloud.upload`；需要一个只在 `_meta` 中投递的审批 token |
| model | none | 没有任何模型可见的工具能创建或放宽授权（grant）；V1 的 `permission_grant` 不再沿用 |

**本地人工信任边界：** v1 把“代码签名已验证的 CodeBridge.app + 前台审批 UI 中的显式用户手势”视为 `local_ui`。v1 不要求每次审批都通过 LAContext / Touch ID。App 进程被攻陷仍是明确记录的残余风险；未来可对特定高影响授权增加更强的人在场认证，而不改变 Policy 模型。

**权限衰减（attenuation）：** 有效权限 = 本地 policy ∩ 调用方类别上限 ∩ 父 Run 的授权（grant）。远程调用方不能放宽本地权限；子 Run 不能超过其父级。

### 13.3 Shell 访问与能力授权

**独立的所有者入口。** 签名 App 为每种能力分别授权；没有策略编辑器，也没有可信执行窗口。主菜单 **Shell Access…** 为已认证主体创建一条 Native Shell 授权，以 daemon 的 macOS 用户身份非交互执行，跨 Session 和 daemon 重启保留，并在同一菜单项撤销（撤销会停止活动的受管进程组）。**Files Access…**（设置与诊断 → 高级权限）与 **Desktop Access…** 是各自独立的持久授权。Agent 与 Browser 使用自己的审批与授权。任何入口都不隐含另一个。

**不会自动扩大范围。** Shell 授权绝不授权 Files、Agent、Browser 或 Computer；Files 或桌面授权也绝不授权 `bash`。没有活动授权时，`bash` 以 `native_shell_grant_required` 关门拒绝；在所有者于本机改变之前，该拒绝是终局。`secret.read`、凭据使用、macOS TCC、人工接管与 Computer 紧急停止保持独立。**Stop Agent Control Immediately** 是输入停止，不是授权撤销。

**Schema 11 兼容性。** daemon 保留可信无人值守的执行路径。`trusted_execution_policies` 行、绑定主体的 Session 所有权，以及项目范围的 Native Shell 授权（`scope=project`、确切 roots、可选网络位、`sandbox-exec` 加隔离 HOME/TMP）仍在每次请求时评估，包括过期检查。移除 App 窗口没有新增迁移，也没有删除数据：既有策略继续按配置的上限生效，直到过期或撤销；普通 UI 不再创建新的策略行。`runtime.command trusted_execution_status` 与 `trusted_execution_revoke` 仍对签名 App 和运维工具可用；`trusted_execution_apply` 保留路由以兼容，但没有 App 入口。新授权只来自上述 Shell、Files 与桌面入口。

**Shell 隔离。** 历史或已存在的项目范围 Shell 授权在 `sandbox-exec` 下运行固定的非交互 `/bin/bash`：可读系统与工具链路径，只可读写 Project roots 加隔离的 HOME/TMP，除非策略允许否则无网络。`cwd` 必须解析到 roots 内；符号链接逃逸会被拒绝。由 **Shell Access…** 创建的授权明确是全用户范围：`cwd` 不是沙箱，网络可达，子进程继承 daemon 的权限。它不授予也不绕过 TCC。

**Browser、Agent 与 Computer。** Browser 准入在创建审批前，按父 Session 的 Project 与规范化站点/配置文件查询；命名配置文件必须已持久且就绪。Agent 准入按 Project、provider、模型、自主性、超时和低于并发上限的活跃运行数查询；`agent_cancel` 不重复检查模型或超时。Computer 独立准入：存活且绑定主体的桌面访问授权必须覆盖观察/输入、显示器与 app 范围。它跨 Session、跨操作复用直到撤销；任何临时审批或其他授权都不能替代它。

**生命周期。** 授权与策略持久化在 SQLite（schema 11）并跨 daemon 重启保留。桌面访问有自己的持久生命周期与显式撤销入口。策略过期在每次读取时检查；远程审批 token 绑定到请求它的已认证主体，一次性、受 TTL 限制，跨主体尝试会消耗该 token 而不会做出决定。Schema 11 只能前向：降级前撤销活动授权，并恢复 store 备份或前向修复。

### 13.4 Harness 自主性

V1 的 harness 带着各自的自动审批标志运行，因此 `agent.start` 实际已经授权了 harness 的完全自主。V2 把这一点显式化：provider 声明 autonomy mode（例如只读、workspace-write、full host），Policy 按 autonomy 上限授予 `agent.start`。把 harness 原生的审批请求路由进 Policy 是后续的 provider 能力。

### 13.4 执行限制

明确说明，而非隐藏：

- 命令前缀规则是 UX 过滤器，不是沙箱；
- `network.connect` 只对 CodeBridge 发起的出站流量（上传、TURN、云端 API）生效，对原生宿主上的 agent 子进程流量不生效；
- 真正的隔离需要可选的沙箱执行（Phase 7）。

### 13.5 密钥、保留与 IPC

- 密钥存放在 Keychain 中；存储只保存引用。密钥绝不进入 Journal、MCP 结果或模型上下文，并且只注入到拥有它们的那一个 provider。
- 帧（frame）只存在于内存；预览绝不录制；原始 harness 事件受保留上限约束；每个 Artifact 都有 retention class。
- Host IPC 使用 `0700` 按用户目录下的 socket，校验 peer UID，验证声明为 app 角色的对端代码签名，并协商版本。它还会拒绝可执行文件仍位于 App bundle 内、签名有效的 daemon，因为该拓扑会共享 App 的 TCC subject。**peer 信任来自封装的已签名 App 元数据**（identifier + Team）；环境提供的身份覆盖仅供诊断/开发，**生产环境绝不得采用**，socket 路径覆盖仍由同一签名检查围栏。
- `computer.state` 上报不是授权：daemon 绝不从中推导 grant、审批或输入命令（§5.7）。上报连接由连接身份界定，其丢失会挂起持久 Computer 投影。
- 位于 macOS TCC 保护目录下的 Project Root 绝不默认可访问。Phase 0 已确立 `codebridged` **可以**持有稳定的按用户 Files-and-Folders 授权：外部 daemon 在自身名下的授权下可读取 `~/Documents`、`~/Desktop`、`~/Downloads`，且重启与同身份更新后仍然有效（[保护 Root](evidence/phase0b-protected-roots.md)）。注册 Project 时仍会探测 Root：授权缺失或被撤销时返回 `permission_denied`，reason 为 `host_permission_required`。

### 13.6 Computer Fail Closed

出现以下任一情况时输入即停止：TCC 权限缺失或被撤销；IPC 丢失；daemon 重启；租约过期；arbiter 状态未知；本地输入监控失败；display 变更；命中受保护界面；host 环境不是 `available`；所需权限不是 `granted`；host 状态上报不可用或过期；App 上报连接关闭。

### 13.7 上游代码

派生自上游的代码在 CodeBridge.app 内运行，并携带其 TCC 授权。每一次上游同步都是一次安全评审。

## 14. 编排

**CodeBridge 拥有：** run 树的记账（`parent_run_id`、`role`）、沿整棵树进行权限衰减（attenuation）与预算约束、provider/model 路由（ModelPolicy）、跨 provider 关联、持久状态。

**Provider 拥有：** 它们内部的多 agent 协议（OMP subagents、Codex subagents、OpenAI Agents SDK handoffs）、提示与规划。

**最小抽象：** orchestrator 就是任何以 `agent_internal` 身份通过 CodeBridge 工具启动子 run 的 AgentProvider run；CodeBridge 自动把它们关联起来。ModelPolicy 把 role 映射到 (provider, model, autonomy)。BudgetPolicy 定义 wall-clock、token 与成本上限，由子级继承。

**延后（Deferred）：** CodeBridge 原生的 TaskGraph 与 ReviewLoop 引擎。只有当以 OMP 为先、通过工具进行编排被证明不够用时，才重新考虑。

## 15. Local ↔ Cloud 交接

- 一次交接会创建一个**新的 Run**（`kind = cloud`、`continues_run_id`）。Run 绝不迁移。
- **单一写入者：** 每条接续链上恰好只有一个活跃 run。
- **本地权威：** 对于本地文件，本地工作区是权威。云端结果以 Artifact（patch 或 branch）的形式返回。应用这些结果是一次显式的本地操作，落到新分支或 worktree 上并做冲突检测 —— 绝不静默地应用到脏工作树。
- 链的元数据留在本地 Journal 中；云端状态以事件镜像进来。
- **检查点（checkpoint）**基于 git：base commit 加上私有 ref（`refs/codebridge/checkpoints/…`）上的一个 WIP commit。它们在机器处于唤醒状态时，于 Run 里程碑和空闲点增量准备，因为睡眠通知留下的上传时间太少。未跟踪文件仅通过 allowlist 纳入；敏感路径被排除（复用 V1 的敏感路径规则）。
- 上传需要单独的权限（`git.push` / `cloud.upload`，并指定明确的目的地）。
- **Codex Cloud 的现实：** 环境在服务端由 GitHub 仓库配置；任务用 `codex cloud exec` 提交；diff 通过 `codex apply` 返回。CodeBridge 不得假设 SSH、VM 语义、任意快照上传或上传环境 manifest。因此一次 Codex Cloud 交接意味着：推送 checkpoint 分支 → 提交一个引用它的任务 → 把 diff 作为 Artifact 取回。
- 在集成第一个真实 provider 之前（Phase 5），CloudProvider 与 checkpoint 契约保持不定义。

## 16. 上游策略

CodexBridge 是实现来源，而不是拥有者。Phase 0 已固定 `7844bb608a9a4e96ed09c084589b7825db77aa3e`（`win`、`v1.3.4`），并记录逐模块复用决策（[审计](evidence/phase0-upstream.md)）；未导入上游源码。复用模式、适配层、补丁队列与同步流程在 [迁移方案](migration.zh-CN.md) §4 中定义。约束性规则：

- CodeBridge 拥有 MCP 接口面、Policy、Runtime 与 Computer 契约；上游代码绝不注册或路由 CodeBridge 工具。
- 上游代码由 CodeBridge 自有的适配层包裹；上游类型绝不进入 CodeBridge 领域代码或 Host IPC，CodeBridge 类型也绝不进入上游代码。
- CodeBridge.app 有自己的 bundle id 与签名身份；TCC 授权绝不与上游应用共享。

## 17. Fleet

- **没有 ControlPlaneProvider。** "LocalControlPlane" 就只是那个 daemon，而且不存在第二份实现。
- **Manager 不属于 V2。** V1 的 Manager/Client 在冻结的检查点（checkpoint）处保持可构建。
- 未来的 fleet 以可选出站连接器的形式从 `codebridged` 接入：向外发送清单、健康与版本元数据；向内接收受管 policy。受管 policy 只能收紧（deny 优先的分层）。Fleet 绝不位于请求数据路径上。
- 届时值得重新审视的 V1 代码：设备注册与轮换（`authstore`）、JWT 校验器（`oauthresource`）、审计格式、`RunEventBroker` 的重放逻辑以及 registry 背压。

## 18. 存储

- 位置：`~/Library/Application Support/CodeBridge/`（`runtime.db`、`artifacts/`）；日志在 `~/Library/Logs/CodeBridge/`。
- 可以持久化：project、session、run 与 provider-session 元数据；有序事件；provider locator；Artifact 元数据与显式保留的 payload；终态结果；policy 规则与授权（grant）；checkpoint 元数据；UI 索引。
- 默认绝不持久化：屏幕视频、截图、密钥、用于遥测的源码副本、隐藏的模型推理。

## 19. 决策登记

### 19.1 冻结（Frozen）

| ID | 决策 |
| --- | --- |
| F1 | `codebridged` 是唯一权威；CodeBridge.app 是不持有持久领域状态的宿主适配层 |
| F2 | 两个进程；launchd 拥有安装在 app bundle **之外**的 daemon；只有 app 持有 Computer TCC 授权；daemon 及其子进程绝不继承它们，由 `DAEMON_COMPUTER_TCC_MUST_BE_NONE` 强制 |
| F3 | MCP 入口（ingress）终止于 daemon；`tunnel-client` 只是传输；没有未认证的 loopback TCP |
| F4 | 调用方类别、审批通道与权限衰减（attenuation）；没有任何模型可见的路径能创建或放宽授权（grant） |
| F5 | 实体：Project、Session、Run、ProviderSession、ComputerSession、Event、Artifact；Turn 不是实体 |
| F6 | Journal：按流连续的 `seq` + 全局 `pos`；状态变更与事件在同一事务中 |
| F7 | Computer：动作引用帧（frame）；arbiter 与 injector 在同一进程；每个宿主只有一个输入持有者；本地输入抢占；仅人工可恢复；受保护界面；Fail Closed |
| F8 | 原语动作集；`script` / `browser_script` / `workflow` 不是 computer 动作 |
| F9 | MCP/WebRTC 分离；没有 Manager；TURN 是唯一必需的公开组件 |
| F10 | AgentProvider、ComputerProvider、capability descriptor、事件发射与错误契约（v1） |
| F11 | 交接 = 新 Run + 接续关系；本地权威；显式应用 |
| F12 | 没有 ControlPlane 接口；未来的 fleet 只能收紧 |
| F13 | 上游位于 CodeBridge 自有的适配层之后；上游绝不导入 CodeBridge，CodeBridge 领域绝不导入上游类型 |
| F14 | 外部 daemon 生产拓扑：App 只携带 `Contents/Resources/DaemonPayload/` 下的已签名安装载荷，`DaemonInstaller` 校验并原子安装，外部 launchd LaunchAgent 拥有执行权；不再有 bundle 内 daemon 可执行文件，也没有 daemon `SMAppService` 生命周期 |
| F15 | `computer.state`：狭窄、经能力协商、带确认的 App→daemon 上报，只报告已观察到的 host/session 状态；绝不命令输入、绝不授予、绝不构成授权；按 `arbiter_instance` 有序，且只有一个上报连接 |
| F16 | `TWO_CLASS_INPUT_TRUST_MODEL`：只有 selfSynthetic（engine PID + per-session 标记）受信任；其余输入一律抢占并 Fail Closed，并明确记录“标记非密码学保护”的限制 |
| F17 | Phase 1 有两个 gate：`PHASE_1_LOCAL_E2E`（本地 MCP/UI，走同一套 Computer 安全语义）与强制性的 `PHASE_1_REMOTE_E2E`（真实 ChatGPT → Tunnel → daemon → App → 在持久桌面访问授权下执行）；本 checkpoint 不声称达成其中任何一个 |
| F18 | 执行模型：两个 channel（`background`、`interactive`）是 capability 的属性并按 Journal event 记录；没有 AUTO mode、router 或 per-Run channel state；HUMAN_HOLD 只作用于 ComputerSession，不作用于 Run |
| F19 | 后台浏览器：daemon 内部 CDP-pipe engine + 专用 managed profile；profile 是独立 trust domain，绝不读取/导入/attach 用户日常浏览器；拒绝 `file:`；Policy 默认 ask |

### 19.2 延后（Deferred）

| ID | 决策 | 触发条件 |
| --- | --- | --- |
| D1 | CloudProvider 与 checkpoint 契约 | 第一次真实的云端集成（Phase 5） |
| D2 | 独立的 MediaProvider | 除 computer preview 之外出现第二个媒体来源 |
| D3 | SkillProvider | 出现需要跨 harness 归一化 skills 的具体消费者 |
| D4 | CodeBridge 原生的 TaskGraph / ReviewLoop | 以 OMP 为先、通过工具进行编排被证明不够用 |
| D5 | 把 window / application / browser / virtual 作为主要输入目标 | display MVP 得到验证 |
| D6 | 独立的 Swift computer 辅助进程 | UI 崩溃对 computer 可靠性的损害达到可测量程度 |
| D7 | 把 harness 原生审批路由进 Policy | 按 provider 逐个推进，Phase 3 及以后 |
| D8 | 通过 tunnel 做 OAuth 以实现多用户访问 | 一个 tunnel 必须服务不止一个人 |
| D9 | 沙箱执行 | Phase 7 |
| D10 | 孤儿进程是 reattach 还是终止 | 按 provider 逐个推进，Phase 3 |
| D11 | 每个上游模块的复用模式 | 已由 [Phase 0 审计](evidence/phase0-upstream.md) 关闭；实际导入仍需遵循适配层与署名流程 |

### 19.3 提案（未冻结）

| ID | 提案 | 评审状态 |
| --- | --- | --- |
| P20 | daemon 不承载决策模型，复用已实现的单一 `browser_executor` role 与普通 Run。[P20-R 提案](reviews/2026-10-16-p20-architecture-decision.md)：operator 绑定、pin 且持续有效的权限、从准入起算的有限期限、签名观察/取消/撤销，再验证真实浏览器。未批准树预算继承、通用 role 表或生产默认模型。 | DRAFT — 等待功能实施批准 |
| P21 | 浏览器动作引用紧凑、可限定范围的 observation 中的目标；调用方不得提供 selector、坐标或 JavaScript | DRAFT |
| P22 | F7 式批量，逐动作复核 document/target/origin/Policy；首个 mismatch/transition 即停止；融合机械步骤与有界 wait；仅 state/output gate 允许时带 fresh observation，否则显式 withheld | DRAFT |
| P23 | 默认临时、显式本地用户级命名身份；browse 权限限定 (profile, BrowserSite)，scheme/PSL-host/port，不是 cookie scope；Document 请求在 continue 前拦截，独立 caller-output gate；不保证全局无 egress 或保留旧 page | DRAFT |
| P24 | caller 不观察或键入 password value；auth_required 只通知并按 cursor 等待；只有 local Open Login 以 headed 打开 profile、禁止 caller access；正常 close 重新初始化 headless 并检查 Policy，不证明 auth | DRAFT |
| P25 | background capability 绝不创建、抬升或激活窗口，也不改变最前台应用 | DRAFT |
| P26 | profile 凭证绝不离开 daemon；受管浏览器拒绝页面权限请求（F2）；本版本没有文件选择器与下载 | DRAFT |
| P27 | 网站凭证是绑定到精确 `https` origin 的 Keychain Secret 条目，只能本地录入，绝不从页面捕获；模型只看到元数据；daemon 在仅限 `local_ui` 的 `secret.read` grant 与站点 grant 下执行 secure fill，并在最终边界检查精确 origin | DRAFT |

同一提案延后：daemon 内决策模型、从登录窗口录入 vault、一次性验证码与 passkey、受管浏览器内的视觉动作、文件上传/下载 —— 触发条件见提案 §6。

权威提案文本：[2026-10-05 快速执行提案（2026-10-06 修订）](reviews/2026-10-05-fast-execution-architecture.zh-CN.md)。

详细检查点：[2026-10-06 浏览器契约](reviews/2026-10-06-browser-contract-detailed-design.zh-CN.md)，包含 schema、状态机、迁移与验收矩阵。其 real-pipe 证据显式细化 DRAFT P23/P27 保证；不修订 frozen decision。

## 20. 架构不变量

1. Bridge 内核与领域服务绝不依赖具体的 agent、操作系统、传输、媒体或云端 provider。
2. 每一次能力使用都经由 Bridge 内核与 Policy 进入；provider 绝不调用 provider。
3. `codebridged` 存储是 CodeBridge 状态的唯一持久权威。
4. 各领域共享 ID、Journal、policy 与 Artifact 契约；在语义不同的地方，它们保留各自独立的状态机。
5. 原生宿主是默认的执行环境。
6. 没有任何模型可见的路径能创建或放宽权限。
7. 当人类控制或触碰机器时绝不注入 agent 输入；Computer Fail Closed。
8. 模型观察与人工媒体保持为相互分离的平面。
9. agent 子进程绝不持有 app 的 TCC 授权，daemon 也绝不持有任何 Computer TCC 授权（`DAEMON_COMPUTER_TCC_MUST_BE_NONE`）。
10. CodexBridge 是位于适配层之后的实现来源，绝不是 CodeBridge 领域或 MCP 接口面的拥有者。
11. Fleet、cloud 与媒体基础设施保持可选；只有 TURN 中继可以位于默认个人路径上，且仅在直连媒体失败时使用。
12. host 状态上报只是观察，绝不是授权；daemon 绝不从中推导输入、grant 或审批。
13. 能力协商 Fail Closed：未协商到的能力或不受支持的次版本只会禁用该特性，绝不静默降级。
14. `DISPLAY_OFF_AWAKE` 与系统睡眠是不同状态；Fail Closed 转换之后，任何一方都不得被用来让 agent 租约继续存活。
15. 执行通道是 capability 的属性；唯一的 interactive capability 族是 `computer.*`，获取它总要经过 Policy。background capability 绝不获取 Computer TCC 权限或桌面所有权，任何组件都不得代表 agent 绕过这一点。
16. 门槛类别是结论的一部分。实现门槛在开发环境验证代码行为。合并门槛决定该实现能否进入集成分支。发布门槛覆盖依赖生产凭证、生产签名身份、公证或同等发布基础设施的证据。OPEN 的发布门槛可以与可合并的实现并存。发布门槛证据绝不用开发身份近似或伪造。

## 21. 对抗性评审与残余风险

2026-10-04 的[架构收口评审](reviews/2026-10-04-architecture-closure-review.zh-CN.md)从权威归属、崩溃/重启、重放、IPC/安装与远程入口五个方面挑战当前设计，记录被接受/被否决/被修订/新增的发现，并列出残余风险及其归属。它是记录的权威登记处；本文档只陈述由此得出的规则，不复述论证过程。

2026-10-04 的[执行模型评审](reviews/2026-10-04-execution-model-review.zh-CN.md)是 background/interactive 执行模型、后台浏览器信任模型、Client 范围、安装器生命周期与统计的对抗性登记处。
