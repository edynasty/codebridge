# CodeBridge V2 开发路线

当前执行状态（2026-10-16）：生产A/B、C-core工程及生产PASS，D-R可逆退役PASS。C-widget仍 **BLOCKED于正式Native Files应用接收端/UI宿主证据**，不是普通工具不可用：health可用，历史包装browser_start审批缺同次iframe/Bridge记录。[正式应用裁决与可提交工单](evidence/phase3-C-widget-formal-app-20261016.md)取代临时Probe后续计划。本轮本机只读实测精确4f0a6c6、Daemon10019/Tunnel10022、schema6、TCC安全、active Run/Pending0、Files两类false，不冒充ChatGPT调用。不再创建Probe、生产审批、候选、刷新或部署；Probe零调用仅属于历史试验。Run Core/P20/媒体/真人门槛独立。

原生检查器、完成通知/Follow-up、可信原生历史及安全基线已有源码/隔离工程验收，现集成到下文已部署签名版本。真实宿主、OS banner与远程CI保持独立验收，原生source EOF不证明完整对话覆盖。

集成生产升级 **PASS**：精确签名`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`已安装；实际Runtime Only检查器/收件箱、schema6、MCP32/29及v2/v3/v4读取通过（[生产证据](evidence/phase3-integrated-production-20261016.md)）。验收Daemon/Tunnel/App为10019/10022/10185，Files两类false。原B/Tunnel、Docker、D-R保留，未回滚；[受限恢复合同](integrated-release-plan-20261016.md)继续有效。C-widget/真实Follow-up、Darwin ACL/远程CI、OS banner及真人观察不豁免；P20仍DRAFT。

发布历史：`2a6de82`隔离通过后发现缓存v2读取失败；`4f0a6c6`补齐精确v2/v3兼容，经[最终门禁](evidence/phase3-final-release-gate-20261016.md)后另获本次生产授权。原回归按源码等价证据复用，不冒充外部门槛PASS。

P20-R 更新（2026-10-17，指定DeepSeek真实执行）：**A+B PASS；C隔离工程资格PASS；D-a合成PASS；D-b PARTIAL（真实cold/warm/warm描述性测量，非WITH/WITHOUT）；D-c生产未批。** 所有者明确允许现有models.yml绑定，历史凭证事件仍OPEN，不冒充已轮换或排除外泄。精确 `omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions / medium`，fallback disabled：最终三个Run各自completed、POST1、模型可见提交、独立final DOM、ProviderSession/Journal/Inspector一致并完成清理。累计30/30次请求，失败保留、无预约未结算，不再推理；上游/费用UNKNOWN仅作参考。[最新证据](evidence/phase3-p20-deepseek-native-20261017.md)、[D分轨](p20-phase-d-readiness-20261017.md)。生产不变；C-widget BLOCKED。

发布准备更新（2026-10-17）：精确本地签名候选 **`09c39ea2bc963f88950c5bf1ec4560b4ec8e080e` 默认disabled代码更新评审资格通过，未部署、未启用**。修复已证实的P27短凭证反射缺口，采用缓存/单次过滤；全量非缓存Go CI/race、签名AppKit/IPC控制及真实旧→新→旧同schema6DB资格通过。初始`1d693e5`候选已被替代，不是生产获批发行物。[证据](evidence/phase3-p20-release-readiness-20261017.md)、[受控发布恢复计划](p20-integrated-release-plan-20261017.md)、[P27身份系统门](p27-release-readiness-20261017.md)明确区分代码可交付、真实凭证资格与role启用。D-b是独立优化资格；C-widget和凭证事件独立OPEN。本轮无新增推理或生产变更。

P20最终代码发布门：**原B不变/default-disabled范围READY**，候选和manifest原样保留；[本机精确操作/恢复卡](evidence/phase3-p20-production-release-gate-20261017.md)包含全部重启权限失效、排他切换和同current DB回滚，不授权部署/启用。[P27准备](p27-keychain-qualification-plan-20261017.md)完成fixture安全修复与纯内存race PASS，真实Keychain fixtures保持SKIP；Developer ID外部Daemon/restart及未来受审acceptance harness仍OPEN。[Jenkins事件整改](evidence/phase3-jenkins-diagnostic-containment-20261017.md)增加已实跑metadata-only诊断，不读取/探活凭证，账户处置由所有者独立完成。无新产品变更、无重复模型/Chromium资格。

下方长状态段是 2026-10-04 历史 checkpoint，不代表上方当前生产状态。

状态：**实现路线 —— Phase 0 BLOCKED（仅外部门槛）；Phase 1 LOCAL E2E PASS（2026-10-04，观察 → 一次无害移动 → 再观察）；Phase 1.5 执行模型基础已实现并已在生产运行（2026-10-04，store v1→v3 迁移、后台浏览器生产冒烟 PASS）；远程工程 READY（2026-10-04：审批集成 LIVE_LOCAL PASS、token 仅经 `_meta` 投递、UI-only 远程决策、tunnel-client v0.0.15 已获取并受监管、RR10 对已暴露动作面关闭（实测发现并修复越屏注入缺陷）、RR12 监控已实现并部署 —— [远程审批证据](evidence/remote-approval-e2e-20261004.json)、[tunnel 就绪](evidence/remote-readiness-20261004.json)、[RR10/RR12](evidence/rr10-rr12-20261004.json)）。** `PHASE_1_REMOTE_E2E` 仍为 **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS_OR_UI**（无 tunnel 凭证、无已认证 developer-mode 界面）。本地工程 PASS；FUS 环境阻塞；外部 ChatGPT 门槛阻塞。

架构是 Bridge-first，采用 **Background-by-default execution 与 Desktop-on-demand**（[总体架构](architecture.zh-CN.md) §5.8）。Computer Use 是第一个重大 interactive 功能；background 通道（受管浏览器、host shell）是它的对应面，使长时间运行的 agent 默认不占用可见桌面。

每个阶段只构建它所需的长期骨架，不多做。Phase 1 构建 Computer Use 自身所依赖的 daemon、Policy 和 Journal 基础，因此 Computer Use 永远不会通过临时架构发布。

## Phase 0 — 基线、决策与技术验证

目标：在编写功能代码之前，关闭架构所依赖的证据缺口。

文档：

- [x] V2 架构基线。
- [x] Provider 接口。
- [x] 迁移方案。
- [x] 架构评审与修订（2026-10-02）。

上游（upstream）：

- [x] 定位 CodexBridge 上游：`Fanch-hui/codex-bridge`，公开 `win` 开发主线，Apache-2.0。
- [x] 固定准确的上游 commit，并审计语言/技术栈/模块边界：`win` / `v1.3.4`，`7844bb608a9a4e96ed09c084589b7825db77aa3e`（[审计](evidence/phase0-upstream.md)）。
- [x] 记录每种计划复用的 Apache-2.0 LICENSE / NOTICE 义务；Phase 0 未导入上游模块。
- [x] 原样构建上游：SwiftPM core + 原生 service smoke PASS；`.app` Xcode 构建停滞，**未验证**；文档中的测试命令返回没有 test target。
- [x] 填写能力矩阵（[迁移方案](migration.zh-CN.md) §4.2），并为每个模块选择复用模式（[完整实测矩阵](evidence/phase0-upstream.md)）。
- [x] 已记录上游决策：Phase 0 未导入源码；逐模块记录 package/copy/vendor/不复用选择；没有任何 Phase 1 条目依赖上游。

技术验证（spike）：

- [ ] 入口（ingress）：`tunnel-client` → Streamable HTTP MCP over Unix-domain socket → `codebridged` → 在一个真实的 ChatGPT developer-mode 会话中应答的 `ping` 工具。
- [x] 生命周期：带 `KeepAlive` 的 `SMAppService` LaunchAgent；退出 App 后 daemon 仍在运行；daemon 崩溃后自动重启 —— **真实签名验收 PASS**（[生命周期](evidence/phase0b-launchagent.md)）。这是 bundle 内拓扑的证据，现为 **HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY**；生产生命周期是外部 `DaemonInstaller` + launchd LaunchAgent（[生产 F2](evidence/phase0c-production-f2.md)）。2026-10-03 顺带复核：App register 启动了 launchd 持有的 daemon PID 38655。
- [x] TCC 归属 —— **已通过独立 daemon 拓扑 CLOSED**：生产 daemon 安装在 App bundle 之外、由 launchd 拥有，在自身路径 TCC subject 下被三个 Computer 服务全部拒绝，而 App 持有授权；D（daemon 子进程）同样被拒绝。完整生命周期 + 干净 A/C/D 矩阵 + persistence PASS（[生产 F2](evidence/phase0c-production-f2.md)、[记录](evidence/phase0c-production-f2-20261003T104731270Z.json)）。
- [x] Daemon 受保护 Root TCC —— **SUPPORTED**：生产外部 daemon（launchd 持有、自身 TCC subject）以归属 daemon 自身的 `Allowed (User Consent)` 授权读取 ~/Documents、~/Desktop、~/Downloads；SIGKILL 重启与同身份更新后保持可读；已定义 `permission_denied: host_permission_required` 指引（[保护目录](evidence/phase0b-protected-roots.md)、[记录](evidence/phase0c-protected-roots-20261003T125243Z.json)）。
- [x] 原生宿主：真实 launchd daemon 执行 shell、git、Docker Desktop **Server**、SSH 和 kubectl（[父进程冒烟证据](evidence/phase0-parent-smoke.json)）；cwd `/`，记录真实 PATH/HOME，未经过 Manager 或容器执行。
- [x] 锁定状态行为 —— **已执行场景全部 PASS**（2026-10-03）：LOCK_UNLOCK PASS、SCREEN_SAVER PASS_AS_LOCK_COUPLED、DISPLAY_OFF_AWAKE 作为独立 awake 状态建模（Run/daemon 不中断；Computer 经 lock 路径 fail-closed）、SYSTEM_SLEEP PASS（willSleep/didWake + pmset 交叉证据，daemon 跨睡眠存活，wake 后须 fresh frame）、FAST_USER_SWITCH **BLOCKED_NO_SECOND_USER**（单用户主机；on_console=false fail-closed 路径在每个窗口经模型验证）。所有场景下 stale-frame 失效、pending action 不重放、controller epoch 与 geometry 重验证均 PASS（[状态转换结果](evidence/phase0b-lock-input.md)）。FUS 因环境阻塞，未自行 waiver。
- [ ] Widget 审批可行性（只作为 Phase 1 远程审批的门槛）：在支持的 ChatGPT surface 上完成 UI-only 审批工具往返，并通过 tool-result `_meta` 下发审批 token；不要求 WebRTC。
- [ ] widget 媒体可行性（仅作为 Phase 2 门槛）：**2026-10-11 整体 BLOCKED**，不是 WebRTC FAIL。真实 ChatGPT Web 渲染/本地 DataChannel/UI-only 回显 PASS 保留；**真实 Web Widget 到独立 Mac peer 的完整 gathering 后双向 SDP/ICE、ICE/DTLS、DataChannel、sentinel/ACK 和 Widget 关闭确认 PASS**。未测 Trickle ICE。STUN、forced TURN、实际 sandbox/CSP/Permissions-Policy、Desktop/Mobile、真实跨 Widget capability 负向验证仍独立 OPEN。[真实结果及恢复](evidence/phase2-independent-mac-peer.md#real-chatgpt-web-to-independent-mac-peer-pass-and-restoration)。**Independent Mac Peer Acceptance + Cleanup PASS / 已完成**：验收进程已回收、原配置/13 个工具已恢复，native 与恢复后真实 ChatGPT health PASS（PID 24249、schema 3、remote_ai、tunnel running）。OAuth readiness 独立保持 503/GET-405。未开发媒体系统、未选择 fallback；Phase 1.6 FROZEN。

- Phase 2 网络/安全补充：[STUN 与实际宿主证据](evidence/phase2-network-host-security.md)。公开 STUN UDP Binding 与配置 STUN 的**本地**独立 peer 诊断 PASS，不等于真实 ChatGPT/跨网络覆盖。真实 Web DevTools 直接验证 Skybridge CSP 响应头/指令存在、子 Widget sandbox/allow、内层 RTC/bridge/callTool 可用性及 Permissions-Policy API 结果；这些子项 PASS，完整内层/祖先策略、Report-Only 与违规日志结论仍 OPEN。Render-only 进程/产物已清理，原配置/13 个工具恢复，native health PASS（PID 46695、Tunnel 46701、schema 3）。**清理后真实 ChatGPT Remote Health PASS**，由操作员独立复核：status ok、daemon 46695、remote_ai、Tunnel running、schema 3。本轮临时宿主安全取证/清理 COMPLETE，不等于整体门槛通过。Forced TURN、真实跨网络、Desktop/Mobile、真实跨 Widget 负向测试仍 OPEN/BLOCKED。整体 **BLOCKED**，未选择 fallback；Phase 1.6 FROZEN。未测 Trickle ICE 不额外构成门槛，除非出现相反证据。

定义：

- [x] App 身份：稳定的 bundle/signing identifier 与真实 Team ID；开发优先 Apple Development，也接受 Developer ID Application。签名已按用户确认的 Team `HXAV5ALQQG` 验证通过（[签名验收](evidence/phase0b-signing.md)）。**F2 persistence PASS（2026-10-03）：** App 重建、daemon SIGKILL 重启与同身份 daemon 更新后，App 授权与 daemon 拒绝均保持（[生产 F2](evidence/phase0c-production-f2.md)）。**2026-10-03 已建立 A 正向 Computer 基线**：真实 SCK 截图（1800×1169）、经 NSWorkspace frontmost 的 application-scoped AX 真实读取（TEST_GATE_REFINEMENT）、1488 个真实硬件输入事件 —— [基线证据](evidence/phase0b-tcc.md)。
- [x] Host IPC v1 schema：`host`、`computer`、`approval`、`notify`；真实 Go/Swift UDS 握手及版本/安全负路径通过（[IPC](evidence/phase0-ipc.md)）；Phase 0 只实现 hello/health 最小面。
- [x] Store schema v1：projects、sessions、runs、provider_sessions、computer_sessions、events（`stream`、`seq`、`pos`）、artifacts、policy rules、grants、approvals、`schema_version`（[事务与重启冒烟证据](evidence/phase0-store.md)）。
- [x] Phase 1 工具的能力描述符（[Schema 冒烟证据](evidence/phase0-capabilities.md)）；仅完成定义，Phase 0 不提供 Computer 工具。

**Phase 0 结果（当前，2026-10-04）：** 本地可执行 gate 全部 PASS —— 上游审计、原生宿主、Host IPC、store schema、能力定义、签名、外部 daemon 安装器与 launchd 生命周期、peer 认证、`DAEMON_COMPUTER_TCC_MUST_BE_NONE`、App TCC 基线、**F2 CLOSED** 及其持久性、保护 Root SUPPORTED、锁定 / screen saver / DISPLAY_OFF_AWAKE / 睡眠，以及带 `TWO_CLASS_INPUT_TRUST_MODEL` 的输入抢占安全。`FAST_USER_SWITCH` 实测为 `BLOCKED_NO_SECOND_USER`；Secure Input 实测启用为 `NOT_RUN_BY_DESIGN`（会系统级抑制事件投递）。Phase 0 整体仍 **BLOCKED**，仅剩外部 gate：真实 Secure MCP Tunnel / ChatGPT 凭证与真实审批 widget 需要已认证的人工界面。生产级 `computer.input` 与 `computer.observe`/`computer.act` 仍**未实现**；输入保持 Fail-Closed 不可用。Widget 媒体仅因 **Phase 2 门槛**而 DEFERRED。唯一当前状态入口：[Phase 0 最终收尾](evidence/phase0-final-closeout.zh-CN.md)。

**历史（Phase 0/0B，已被取代）：** 以下段落保留为那几次运行的记录；其中的 `PHASE_0_BLOCKED`、`F2 NOT CLOSED`、`ARCHITECTURE_AMENDMENT_REQUIRED` 已被外部 daemon 生产拓扑解决，不再是当前状态。

**历史（2026-10-02 结果）：** 上游审计、原生宿主、IPC、Store 和能力定义通过。手动 LaunchAgent 重启及本地 MCP/widget 冒烟**不能**替代签名 SMAppService 或真实 ChatGPT 验收。F2 当时是架构阻塞：真实 daemon harness 已在 daemon 归属的 TCC 授权下截图；原始 App 授权因果关系未知（[TCC](evidence/phase0-tcc.md) §7）。签名受保护目录授权保持、真实 lock/saver/sleep/FUS 切换及可靠物理输入抢占当时仍未验证；输入保持 unavailable。Widget 媒体仅因 **Phase 2 门槛**而 DEFERRED，不阻塞 Phase 1。见[完整逐项结果与前置条件](evidence/phase0-closeout.zh-CN.md)。

**历史（Phase 0B，2026-10-03）：** **PHASE_0_BLOCKED**，F2 **NOT CLOSED**，Phase 1 **NOT READY**。导入 Apple 官方 WWDR G3 中间证书后，原 Apple Development identity 已 valid；签名 App/daemon/probe 和真实 SMAppService 生命周期验收按用户确认的 Team `HXAV5ALQQG` 通过。真实 A/B/C/D/E 矩阵已执行，但 App ScreenCaptureKit 被拒绝，AX 返回 `kAXErrorCannotComplete`，listen-only 输入事件交付未证实。C/D 请求的 TCC subject 为 `com.codebridge.app`；不同签名 identifier 不代表独立授权主体。未观察到签名 daemon/harness 的 Computer API 成功，故尚未成立签名授权泄漏或 **ARCHITECTURE_AMENDMENT_REQUIRED**。有效的 App-only 授权及其持久性仍阻塞；真实 ChatGPT/Tunnel 验收仍为 **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**。未重新设计架构，也未实现 responsibility disclaimer。[当前证据与后续验收步骤](evidence/phase0b-closeout.zh-CN.md) 保留历史 daemon 截图发现，但不把它当作真实签名下 App 授权继承的证明。

**历史（2026-10-03，连续执行收尾）：** APP_TCC_BASELINE **PASS** —— Screen（真实 1800×1169 截图，`Allowed`，authValue=2）、Accessibility（**TEST_GATE_REFINEMENT**：NSWorkspace frontmost → application-scoped AXRole/AXTitle 读取 3/3；SystemWide AXFocusedApplication 在完全可信时仍间歇 −25204/−25212，属 instrumentation 生命周期与 API 路径特异问题，非授权失败）、Input Monitoring（listen-only tap，1488 个物理硬件事件，0 注入，preflight true）。F2 矩阵：**观察到 C daemon 泄漏** → **ARCHITECTURE_AMENDMENT_REQUIRED**；bundle 内 daemon（位于 CodeBridge.app 内，签名 identifier `com.codebridge.daemon`，launchd 持有，parent 1）获得 ScreenCapture `Allowed (System Set)`，授权 **subject 为 com.codebridge.app**，并完成真实截图。AX trusted 与 Input listen preflight 同样泄漏。persistence 矩阵、受保护目录、lock/input 切换与 Phase 1 **全部暂停，等待用户架构决策**。外部门槛：tunnel 未配置（二进制缺失，token 文件存在但无已认证 ChatGPT surface）→ BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS。未 commit、未 push；证据只追加不覆盖。

**生产 F2（2026-10-03）：F2 CLOSED。** 已实现并验收 `INDEPENDENT_DAEMON_PRODUCTION`：载荷签名安装（SecStaticCode 校验、原子）、`com.codebridge.daemon` LaunchAgent 位于 `~/Library/Application Support/CodeBridge/bin/codebridged`（PPID 1）、SIGKILL/重启/更新/卸载生命周期 PASS、`DAEMON_COMPUTER_TCC_MUST_BE_NONE` 守卫在 daemon health 中生效（仅被动、Fail Closed）、生产 debug gate 已验证、peer 认证拒绝 bundle 内拓扑 daemon。干净矩阵：A ALLOW/ALLOW/ALLOW；C DENY/DENY/DENY（自身路径 subject）；**D DENY/DENY/DENY（干净 Screen-DENY 恢复）**。持久性：App 重建 + daemon 更新 + 重启后拒绝/授权均保持。SMAppService 验收保留为 HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY。当时仍开放的 gate（保护 Root、lock/saver/sleep/FUS、input preemption）随后均已关闭；剩余为 `FAST_USER_SWITCH`（环境）与外部 ChatGPT/Tunnel + 审批 widget gate（**BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**）。检查点 commit `83d2419`。

**受保护目录（2026-10-03）：SUPPORTED。** Documents/Desktop/Downloads 三项均可被外部 daemon 读取（逐 root Files & Folders 授权，归属 daemon 自身）；重启与更新后保持；`DAEMON_COMPUTER_TCC_MUST_BE_NONE` guard 在 gate 期间真实捕获到一次用户误授的 Screen 权限（用户已移除），并暴露其缓存显示 bug——已修复并重新部署（health 现每次执行全新 passive 边界检查）。这些剩余本地 gate 随后均已执行并通过（lock-state、input preemption）；外部门槛仍为 **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**。

**Lock-state gate（2026-10-03）：已执行场景 PASS；FAST_USER_SWITCH BLOCKED_NO_SECOND_USER。** 生产拓扑上真实人工触发转换；无断言 observer；每个窗口 pending fixture P0 均被 discard（无重放）；转换后均要求并取得 fresh frame；daemon guard 全程 safe。DISPLAY_OFF_AWAKE 已成为与 SYSTEM_SLEEP 区分的一等状态（用户 AC 不自动睡眠策略与 agent idle 断言分别识别——两者均不阻止 Apple 菜单显式睡眠）。随后由下方的 input preemption gate 关闭；外部 ChatGPT/Tunnel 门槛仍在。

**输入抢占安全（2026-10-03）：PASS。** 决策：**TWO_CLASS_INPUT_TRUST_MODEL** —— selfSynthetic（自身 PID + 每 session `kCGEventSourceUserData` marker）对比 nonSelfInput（其余全部抢占/fail closed）；在 `InputTrustModel.swift` 实现（9 个单元测试）并接入 live tap observer。实测：1279 个物理事件全部抢占；4 个同进程 marker 事件被信任（未抢占），同窗口内 2 个并存真实物理事件被正确抢占；跨 PID 无 marker helper 事件 fail closed。Human-only resume、tap 失效、Secure Input、无重放、frontmost/focus/hit-test 重验证、protected-surface 与 IPC 断连 fail-closed 全部 PASS。*（这些重验证结果是 fixture 级与实时读取级的；生产 injector 内的逐事件重校验是 Phase 1 gate，不由此满足 —— 见[收口评审](reviews/2026-10-04-architecture-closure-review.zh-CN.md) R5。）*首次 synthetic 注入仅在用户明确同意后执行；一次性 helper 已删除；未记录任何输入内容。`computer.input` 保持 **UNAVAILABLE_IN_PHASE_0**（[gate 结果](evidence/phase0b-lock-input.md)）。Phase 0 本地仅剩 FAST_USER_SWITCH 环境阻塞；外部门槛 BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS。

完成标准：

- ChatGPT → Secure MCP Tunnel → `codebridged` 原生运行一条真实宿主命令，无需 Manager 或 Docker。
- App 退出后 daemon 依然存活；Host IPC 握手可用。
- 上游决策已被记录，即使结论是“未采用”。

## Phase 1 — Computer Use MVP（**最高功能优先级**）

目标：ChatGPT 能安全地观察和控制真实的 Mac。

### Phase 1 的两个 gate —— 本地 vs 远程

Phase 1 是一个里程碑，但有两个分别报告的 gate。**本 checkpoint 不声称达成其中任何一个。**

- **`PHASE_1_LOCAL_E2E`**（工程 gate）：`local_mcp` 与 `local_ui` 调用方走与远程路径完全相同的 Policy 和 Computer 语义 —— 在真实 Mac 上经 daemon 与 CodeBridge.app 完成 observe → act → observe，所有负路径 Fail Closed。它不需要 ChatGPT 凭证，是工程推进所依据的 gate。
- **`PHASE_1_REMOTE_E2E`**（强制性的最终验收 gate）：真实 ChatGPT 会话经 Secure MCP Tunnel 到达 daemon，并完成 `computer_observe` → `computer_action` → `computer_observe`，其中包含一次 policy-ask，由真实远程人工通过需显式启用的、仅用于审批的 widget 批准，并恢复原始操作。**该 gate 不能用本地替代品满足，也不能被本地 PASS 免除。**

当前状态：`PHASE_1_LOCAL_E2E` **NOT READY** —— 生产级 `observe`/`act` 尚不存在（只有狭窄的 host 状态上报器）。`PHASE_1_REMOTE_E2E` **BLOCKED** —— `tunnel-client` 二进制与 ChatGPT 凭证/已认证界面缺失，审批 widget 需要人工 UI。`FAST_USER_SWITCH` 实测仍为 `BLOCKED_NO_SECOND_USER`；该环境阻塞已记录，绝不得被弱化或静默跳过。

同样仍未关闭：**生产 host 监控覆盖**（RR12）—— 被动 observer 使用的公开通知本身不能建立完整的屏幕锁定 / screen saver / fast user switch 判别，因此这些转换的生产监控器是 Phase 1 gate。

### 1A. Daemon 基础（只做 Computer Use 需要的部分）

- [ ] `codebridged` 骨架与 Bridge 内核：入口（ingress）、调用方类别、能力注册表、分发、审计事件。
- [ ] Runtime store 与 Journal：Application Support 中的 V2 schema；状态 + 事件的事务性写入；按流的 `seq` 与全局 `pos`（复用 V1 的 journal 代码）。
- [ ] Policy v2 最小集：verbs + selectors、allow/deny/ask、`once` / `session` / `always` 作用域，审批由 CodeBridge.app 呈现，并提供需显式启用、仅用于审批的 `remote_human` widget 路径（仅 `once` / `session`）。没有模型可调用的 grant 工具。
- [ ] Project 注册时探测 TCC 保护 Root，缺权限时明确返回 `permission_denied: host_permission_required`，而不是不透明的 I/O 失败。
- [ ] Session 解析。
- [ ] `tunnel-client` 托管。

### 1B. 原生 computer engine（CodeBridge.app）

- [ ] 生产 `CodeBridgeComputer` 模块：把纯 `SuspensionModel` / `InputTrustModel` / `InputClassifier` 原语连同其测试移出 Spike target，且不保留兼容性 re-export；`ProbeReport` 与 tap/AX 注入 observer 保持仅验收。*（已在[收口 smoke](evidence/architecture-closure-local-20261004.json) 中验证。）*
- [ ] 被动 host observer + `computer.state` 上报器：只使用 `NSWorkspace`/`NSApplication` 通知加 `kCGSessionOnConsoleKey`（不使用私有 key；初始 console presence 为 `unknown`），进入有界 FIFO 128 队列且不合并，溢出 → disconnect/reset；上报 `sessions: []`（绝不捏造 session；不撤销本地输入，因为不存在注入路径）—— 不请求新权限、不安装输入 tap、不注入 —— 串行上报、有序回执、丢失即挂起。*（已在[收口 smoke](evidence/architecture-closure-local-20261004.json) 中验证。）*
- [ ] 菜单栏 App 骨架与 Host IPC client。
- [ ] 权限检测：屏幕录制、辅助功能、输入监控；在使用时重新检查。
- [ ] 显示器枚举与几何信息；`geometry_generation` 由显示器重配置、睡眠和锁屏驱动。
- [ ] 使用 ScreenCaptureKit 做静态截图，排除 CodeBridge 窗口；限制尺寸与字节大小。
- [ ] 帧（frame）标记：`frame_id`、`arbiter_instance`、`controller_epoch`、`geometry_generation`；图像空间 → 逻辑 → 全局坐标映射（Retina）。
- [ ] InputArbiter：controller 状态机、epoch、租约（lease）、每个宿主只有一个输入持有者。
- [ ] 单一串行化的 CGEvent 注入器，逐事件重新校验并释放已持有的输入。
- [ ] 本地物理输入抢占（listen-only event tap）；如果监听器无法运行，`computer.input` 不可用。
- [ ] 紧急停止：菜单栏与全局快捷键。
- [ ] App 作用域强制：指针事件逐事件重新命中测试，键盘事件逐 key 重新检查 focused/frontmost App；受保护界面（CodeBridge 窗口、OS 安全界面、已配置 App）在真正注入前重新校验。

### 1C. 工具与端到端

- [ ] `computer_start`、`computer_observe`、`computer_action`、`computer_status`、`computer_stop`。
- [ ] 观测结果以 MCP image content 加 frame metadata 的形式返回。
- [ ] Action 原语：move、click、double_click、drag、scroll、type、keypress、wait；有序批次在首个失败处停止；每个批次都引用 `frame_id`。
- [ ] Journal 中只记录 metadata 的 computer 事件。

必须通过的真实 E2E（真实 ChatGPT 通过 tunnel）—— 这些即 `PHASE_1_REMOTE_E2E` 标准：

- [ ] 在真实 Mac 上 observe → act → observe。
- [ ] permission denied 与 approval-required 路径；审批只能来自本地 UI 的显式操作，或需显式启用的 `remote_human` widget；模型不能审批。
- [ ] 远程启动的 session 不依赖 WebRTC，即可通过纯审批 widget 获得 `once` / `session` 授权。
- [ ] controller 变更后，陈旧 frame 被拒绝。
- [ ] 分辨率/排列变化使 frame 失效。
- [ ] 物理鼠标/键盘操作立即抢占 agent。
- [ ] 指针或键盘输入落到受保护界面、越权 App 或越权焦点时会被拒绝。
- [ ] screen lock / screen saver / fast user switching 的行为符合 Phase 0 决策，且返回后不会重放排队输入。
- [ ] App 退出和 daemon 重启后 `controller = none`。

完成标准：

> 一个真实的 ChatGPT 会话能够通过 Secure MCP Tunnel 在用户的 Mac 上观察、点击、输入、滚动和拖拽 —— 无需 Manager、Docker Client 或公网 MCP 基础设施 —— 并且上述每一条负面路径都 Fail Closed（失败即关闭）。

Phase 1 退出评审：对照第一方 ChatGPT Computer Use 重新检查定位（[总体架构](architecture.zh-CN.md) §1.1）。

## Phase 1.5 — 执行模型基础（background 通道、Client 可见性）

目标：在不分叉 Runtime 的前提下，把 background / interactive 执行模型落成事实。决策记录：[执行模型评审](reviews/2026-10-04-execution-model-review.zh-CN.md)；规则：[总体架构](architecture.zh-CN.md) §5.8。

已实现（2026-10-04）：

- [x] Store schema v3：`events.channel`（`background` | `interactive`）与 `browser_sessions`；forward-only migration。
- [x] 按 channel 标注的 Journal：ComputerSession 事件为 `interactive`，浏览器事件为 `background`；没有 per-Run channel 状态。
- [x] 后台浏览器：daemon 内部 CDP-pipe engine（专用受管 profile，拒绝 `file:`）、默认 `ask` fail-closed policy gate 的 broker、`browser_start/navigate/status/stop` MCP 工具、启动恢复与关闭清理。
- [x] `runtime.health` 按 channel 区分的摘要（带 controller/hold 的非终态 ComputerSession、browser session、guard、host 上报）+ App 菜单栏 Runtime 状态。

延后：

- [ ] Policy v2 verbs（`browser.browse`），取代 computer 式的 `ask`/`allow` 标志 gate。提案以 (profile, site) 为 selector：Phase 1.6（P23）。
- [ ] 受管 profile 的人工登录（可见登录窗口），用于 SSO/MFA。提案：Phase 1.6（P24）。
- [ ] 浏览器下载/上传/剪贴板/文件选择器处理；反爬/指纹问题。
- [ ] Client 中受管 profile 的数据保留/清除控制。提案为显式删除 profile：Phase 1.6（P23）。
- [ ] 安装器首启权限引导 UI（设计记录在评审中；TCC 绝不自动化）。
- [ ] 超出 Journal 派生计数的使用统计（provider 提供的 token/cost 元数据随 Phase 3 落地）。

完成标准：

> Agent 可以通过 daemon、使用其独立受管 profile 在后台 headless 浏览，同时同一 Run 上的 ComputerSession 仍遵守全部 Phase 1 安全规则 —— 一个 Run、一份 Journal、一套 Policy、两个 channel。

## Phase 1.6 — 浏览器快速执行与持久受管身份（**契约 FROZEN；发布门槛仍 OPEN**）

已交付目标：减少常规 Main Agent 浏览器 round trip、维持受管身份连续性、复用获准凭证；不在 daemon 放模型、不引入第二 runtime、不削弱 Policy。[修正的 B15.5 基线](reviews/2026-10-05-b155-omp-session-latency-audit.md) 与[输出安全的最终 matched A20](evidence/phase1.6-p21-boundary-final-result.md) 支持架构冻结。已撤回的 Fast Execution Plane 不恢复；P20/browser_executor 仍属于 Phase 3，不在本次冻结范围。

契约权威：[2026-10-06 浏览器契约](reviews/2026-10-06-browser-contract-detailed-design.zh-CN.md)。P21–P27 已实现契约/架构 FROZEN；P24/P25 正确性 CLOSED，P26 验收 PARTIAL。生产 Keychain 与 TCC/Local Network/prompt 发布/环境证明仍 OPEN；冻结不代表可生产发布。

冻结范围：

- [x] P21 FROZEN：紧凑、可限定范围的 observation 与精确 observation-bound ref；excerpt/name/context 基于来源排除 editable 内容，无原始 HTML、默认截图、输入或密码值。
- [x] P22 FROZEN：类型化目标引用 batch，逐动作 identity/eligibility/origin/Policy 复核，stale/transition 即停止；guarded native/contenteditable fill 与 observed custom combobox flow；显式不确定 effects，不接受 caller selector/JS/坐标。
- [x] P23 FROZEN：临时/named profile lifecycle、一个 nonterminal owner、规范 BrowserSite Policy、request 拦截加独立 output gate；无 named wildcard、network-sandbox/rollback 保证。
- [x] P24 Slice 5 正确性 CLOSED：`auth_required`/`login`、local_ui Open Login 在同一 profile 交接、login/starting 期间关闭 caller access、正常 close 经 headless blank 初始化与新 epoch/正常 Policy gate 恢复。真实合格 Chromium 证明 cookie 连续性、进程互斥及原生 headed 窗口（A16 PASS）；见[设计验收证据](reviews/2026-10-06-browser-contract-detailed-design.zh-CN.md#slice-5-原生窗口验收)。生产 Keychain 证明仍为 OPEN RELEASE gate。
- [x] 凭证 vault（P27）实现：store v5 元数据、install-id Keychain 命名空间、本地凭证 IPC、带精确 origin 祖先检查与 isolated-world guard 的 `secure_fill`、已知密钥遮蔽。Slice 4 正确性在 `996c97a` 关闭（实现门槛与合并门槛 CLOSED，可以合并）。生产签名的外部 codebridged Keychain 证明是发布门槛，不是合并阻塞：在 Developer ID Application 身份经 `build-app.sh` / `DaemonInstaller` 构建并安装当前 Slice 4 daemon、且该进程在 LaunchAgent 重启后对隔离条目完成静默读/改/删之前，它保持 OPEN。Apple Development 签名不是该证明。
- [ ] Spike：headed 受管浏览器的 TCC 归属，所有受管 profile 浏览器拒绝页面权限请求，两种 launch mode 都不产生 background Keychain/Local Network prompt，每个 profile 一个 browser identity 与 OSCrypt key mode 以使 headed login cookie 在 headless 重启后仍可用，以及生产签名 daemon 的 Keychain 访问（P26、P27、F2）。
- [x] P25 FROZEN / Slice 5 正确性 CLOSED：仅验收用 CoreGraphics 按 PID 证明 background navigate/observe/act 无屏上原生窗口、显式 local Open Login 有一个、正常 close 移除、headless resume 后为零。不新增 Accessibility、不使用 AX/UI scripting/图像捕获、不声称通用 macOS 焦点保证。P26 仍 PARTIAL，外部门槛 OPEN。
- [x] A20 PASS / FREEZE（2026-10-11）：[输出边界修复后最终 matched 复测](evidence/phase1.6-p21-boundary-final-result.md)，7/7 完成，46 个 semantic caller turns / 46 次 browser calls，对照历史 115 次 eval（call round trip 减少 60.0%）；editable 内容暴露与 wrong-target effects 均为 0。P21/P22/P23/P24/P25/P27 契约及 P26 架构 FROZEN；P26 验收 PARTIAL，生产 Keychain OPEN / RELEASE，TCC/Local Network/prompt 分类 OPEN。未复测可选 worker，未进入 Phase 2/3。
- 历史 control 修复后 A20：[7/7、45-call FAIL](evidence/phase1.6-a20-final-result.md) 因 P21 输出泄漏而保留。独立输出修复 `0466555` 与真实运行发现的 resumed PID 修复 `fb7dc1c` 在最终安全有效复测前提交；不覆盖旧 benchmark 记录。
- 修复前 A20 匹配检查点（2026-10-11）：**FAIL**，完成 2/7，普通 contenteditable/custom-trigger 动作不可用。[原始结果](evidence/phase1.6-a20-matched-result.md) 保留；`893fbb7` 的[control-completeness 修复](evidence/phase1.6-control-completeness.md) 已使这些控件可执行。下面较早诊断仍作为历史证据保留。
- A20 实测检查点（2026-10-11）：**INCONCLUSIVE / NOT_READY_TO_FREEZE**。[证据](evidence/phase1.6-a20-benchmark.md)：本地 Main Agent 诊断 39 turns，外部 worker 未完成；修正后的 B15.5 为 219 次 browser-driving 调用，不是 653。不声称匹配工作流性能结论。P24/P25 Slice 5 正确性仍 CLOSED；P26 PARTIAL、release gates OPEN。P21–P27 保持 implemented/DRAFT，尚未冻结。

顺序：支持事件的 pipe 与输出 gate → BrowserSite/Policy 与 profile lifecycle → ref/batch 契约 → vault 与人工 login handoff。Policy/输出 gate 不完整时不暴露 named profile。`browser_executor` 切片随后在 Phase 3 只依赖 run 核心落地。

提案完成标准：

> 50–80 semantic turns 是未验证的 benchmark 目标，不是从 650 缩减的实测结果（B15.5 分类器包含非浏览器工具）；named identity 在 BrowserSite 权限下跨 session 保留；credential injection 限定精确 origin、不直接 echo Secret/value，显式说明 trusted-page 保密限制；permission prompt 不触达 daemon TCC 主体；background 不显示受管浏览器窗口；codebridged 没有模型。发布需要详细 A01–A20 矩阵、migration recovery、headed TCC/Keychain spike 与受支持 build 拦截覆盖。

## Phase 2 — 实时预览与远程接管

目标：用户可以从 ChatGPT widget 观看并安全地接管控制。

前置条件：真实受支持 surface 的 widget-media gate 通过。仅当实际证明 Widget WebRTC 或 tool-based signaling 不可行时，才在功能实现前评估冻结的无状态 rendezvous fallback（Architecture §12）。缺少已登录 UI、凭证或未执行测试只使 gate BLOCKED，不构成 fallback 的依据。当前入口状态：**BLOCKED**（[2026-10-11 调查](evidence/phase0-webrtc.md#phase-2-entry-gate-investigation--2026-10-11)）。

**2026-10-12 安全 checkpoint：** 隔离 harness 的首次使用 Widget host 绑定与严格私有 ICE 文件校验缺陷已修复，具备修复前失败/修复后通过的复现、MCP 负向/race 检查及编译后独立 Mac 进程/Widget 本地 smoke。这不是真实跨 Widget 验收。完整有效宿主策略/Report-Only/违规日志、真实 Widget STUN/跨网络、合法 forced TURN 与 Desktop/Mobile 仍为 BLOCKED/OPEN；见[精确依赖与 operator 前置条件](evidence/phase2-network-host-security.md#principal-engineer-entry-review--2026-10-12)。上一轮临时暴露已结束，任何新的生产/Tunnel 改动均须新的明确授权。未实现功能/fallback；Phase 1.6 维持 FROZEN。

- [ ] computer engine 中的预览能力（复用同一套捕获流水线）。
- [ ] 由 daemon 签发的查看/控制授权（grant），通过 tool-result `_meta` 下发，绑定到 ComputerSession 与 widget 实例。
- [ ] 通过 tunnel 的 UI-only signaling 工具。
- [ ] STUN；TURN 使用本地签发的限时凭证。
- [ ] 自适应分辨率 / FPS / 码率；widget 隐藏时暂停。
- [ ] ChatGPT Computer widget：Pause、Take over、Resume agent、Stop。
- [ ] 远程人工输入经 data channel 进入 arbiter（`controller = human(remote)`）。
- [ ] 复用 Phase 1 的 `remote_human` 审批通道；增加实时预览/控制后不得扩大它的 scope 或信任级别。
- [ ] 人工链路丢失 → `controller = none`，绝不回到 agent。
- [ ] 恢复（Resume）需要人工操作；旧 frame 因 epoch 而失效。

完成标准：

> 人工与 agent 永远不会并发注入输入，预览故障永远不会影响模型控制，并且不涉及 Manager 或有状态的公共服务。

## Phase 3 — V2 上的 Runtime 与 agent

目标：长时间的 agent 工作运行在 `codebridged` 之下，使用与 Computer Use 相同的 Session、Policy 和 Journal。

从 V1 迁移：

- [x] V2 RunManager 状态机、并发、取消、超时。
- [x] 基于 V2 Journal 的后端订阅与游标重放；宿主/客户端完成投递体验仍见下方。
- [x] OMP、Codex 和 OpenCode 作为 AgentProvider（启动代码 + session adapter 合并）；保留普通 provider/continuation 验收证据。
- [x] 位于 Project 之下的敏感路径、patch 和检查点（checkpoint）文件工具。

新增：

- [x] 从实时输出绑定 ProviderSession；在同一 ProviderSession 上以新 Run 的形式恢复。
- [x] 进程身份与孤儿进程处理；当前三种 provider 明确 reattach=false（D10）。
- [x] 按 provider 设置 autonomy 模式；`agent.start` 按 autonomy 上限授予。
- [x] `agent_start`、`agent_status`、`agent_result`、`agent_cancel`、`runs_list`；UI-only 的 `events_wait` 后端。
- [x] 浏览器executor隔离资格（P20-R C）：精确DeepSeek/medium原生Provider→RunManager→broker→签名Chromium→独立DOM/POST PASS；最终cold/warm/warm各恰好一个效果，绑定/重放/Inspector/资源清理正确。复用物理SIGKILL、生命周期和授权证据，不代表生产enable。D-a合成PASS；D-b PARTIAL（同模型冷/暖描述性数据，不声称委派加速），D-c未批，凭证事件OPEN。累计30/30次请求、失败保留。[证据](evidence/phase3-p20-deepseek-native-20261017.md)、[分轨](p20-phase-d-readiness-20261017.md)。不新增executor/RBAC/自动路由；C-widget BLOCKED。
- [x] 完成投递工程PASS并随`4f0a6c6`部署，实际生产空收件箱通过；retention/cursor replay保留隔离证据。真实ChatGPT events_wait/Follow-up与OS banner仍独立OPEN（[工程](evidence/phase3-runtime-delivery-20261016.md)、[生产](evidence/phase3-integrated-production-20261016.md)）。
- [x] 只读Runtime检查器：签名App IPC/隔离UI PASS；随`4f0a6c6`部署，真实生产菜单及成功空Run快照通过。Conversation/Activity/Artifacts/Computer/Raw均为本机持久化数据检查，不执行能力（[工程](evidence/phase3-runtime-inspector-20261016.md)）。
- [x] 可信原生历史已部署、实际Inspector控件可达；生产无Run，有数据的OMP/Codex/OpenCode分页仍依据隔离签名IPC/AppKit证据，不伪造生产历史。ProviderSession投影有界、revision-fenced，明确partial/unavailable/stale，不保证完整或精确单Run，排除隐藏推理（[证据](evidence/phase3-native-history-20261016.md)）。
  - [x] 上轮原生数据合同/adapter 投影已由可信只读 reader/UI 接入，不新增 Runtime transcript store 或远程历史端点（[合同](provider-contracts.md#native-intermediate-conversation-presentation)）。
- [x] 本机 Raw 事件保留上限（7天、4096条、16 MiB；不保存隐藏推理）。
- [x] 一次性只读导入 V1 的 `runs.db`，不导入权限和进程所有权。
- [x] 评估 Codex `app-server` 审批路由（D7）；评估完成，在证明权限语义前明确不支持映射。

完成标准：

> 长任务可跨 ChatGPT/tunnel/UI 断连继续；daemon 重启恢复持久状态并核对孤儿执行为 interrupted，不透明续跑旧进程；续接须以受支持的新 Run 进行。模型不轮询。

## Phase 4 — 编排（最小化）

目标：实现跨 provider 的工作，而不需要 CodeBridge 重新实现 multi-agent 协议。

- [ ] Run 树：`parent_run_id`、`role`；由 `agent_internal` 调用方创建的子节点自动建立关联。
- [ ] 沿整棵树进行权限衰减（attenuation）与预算继承。
- [ ] 多个真实 role 的 ModelPolicy；通用 role 表延后到第二个已证实角色出现，不作为单角色 P20 的前置条件。
- [ ] BudgetPolicy：wall-clock、token 与成本上限。
- [ ] Journal 中的跨 provider 关联。
- [ ] OMP-first 的 orchestrator，通过 CodeBridge 工具工作。
- [ ] 只有在有证据时才决定采用 CodeBridge 原生的 TaskGraph / ReviewLoop（D4）。

完成标准：

> 一个项目能够把 planner / coder / reviewer / operator 角色路由到不同的 provider 和 model，而无需修改 Bridge 内核。

## Phase 5 — 本地 ↔ 云端接力

目标：笔记本睡眠期间工作仍能继续，同时不让 CodeBridge 变成云平台。

- [ ] 基于 Git 的检查点（checkpoint），存放在私有 ref 上，在设备在线时增量准备。
- [ ] 未跟踪文件白名单；排除敏感路径。
- [ ] 从第一个真实集成出发定义 CloudProvider（D1）。
- [ ] Codex Cloud 路径：推送 checkpoint 分支 → `codex cloud exec` → 查看状态 → 把 `codex apply` 得到的 diff 作为 artifact。
- [ ] 接续链：新的 Run `kind = cloud`、`continues_run_id`、单一写入者。
- [ ] 显式地在本地应用到新的 branch/worktree；冲突必须暴露出来，绝不静默解决。

完成标准：

> 一个 Run 接力到一个真实的云 provider，并返回一个 diff，用户可以在本地应用它而不覆盖本地改动。

## Phase 6 — 其他平台

- [ ] Windows 和 Linux 上的 `codebridged`。
- [ ] Windows ComputerProvider。
- [ ] Linux X11/Wayland ComputerProvider。
- [ ] 把各平台的权限模型映射到同一套 verbs。

## Phase 7 — 可选沙箱执行

- [ ] 沙箱作为 agent 和 shell 工具的一项 autonomy/环境能力。
- [ ] Docker / VM 隔离，并明确与原生宿主的 capability 差异。
- [ ] 永远不作为个人开发者的默认环境。

## Phase 8 — Fleet（仅在需求得到证实后）

- [ ] 可选的出站 fleet connector。
- [ ] Inventory、健康状态、版本 metadata。
- [ ] 只能收紧权限的托管 policy 层。
- [ ] 永远不在请求数据路径上。

## 明确停止投入的主线工作

- 公网 Manager MCP 入口（ingress）；
- 强制 VPS；
- Caddy/Nginx MCP 路由；
- 为个人路径自建 OAuth 入口（ingress）；
- 把 Docker Client 作为 Mac 默认执行环境；
- 把 Manager→Client gRPC 路由作为个人执行路径；
- 模型可调用的权限授予；
- 重复实现已固定的上游已经提供的成熟 desktop/updater/credential 功能；
- 仅仅为了增加 adapter 数量而添加 agent adapter。

## 优先级规则

当优先级冲突时：

1. 正确性与安全；
2. [总体架构](architecture.zh-CN.md) §19 中边界的长期可维护性；
3. 上游（upstream）可同步性；
4. Computer Use；
5. Runtime 持久性；
6. 编排；
7. 云端接力；
8. 其他平台；
9. Fleet。

## 验证

父级验证已记录在 [architecture-closure-local-20261004.json](evidence/architecture-closure-local-20261004.json)（2026-10-04；临时签名 App + 隔离的外部 LaunchAgent；**生产服务未改动**）。

已执行 PASS：

- `make fmt-check`；`go test ./...`（17 个 package + 9 个无测试）；`go vet ./...`；`go build ./...`；`make build-daemon`；`go run ./cmd/store-smoke`（v2 + 上报/去重/丢失）；`go test -race ./internal/hostipc ./internal/daemon ./internal/runtime`。
- `swift test` —— 35 个 IPC + 30 个 Computer = 65 个测试，零失败；显式 `swift build -c release` 与 `build-app.sh` release 构建 PASS；签名 App + 载荷（Apple Development，Team `HXAV5ALQQG`）strict/deep 校验；`bash -n` 脚本。（仍存在两个既有的 `AXBaselineDiagnostic` 警告。）
- 隔离安装器：全新安装与更新 PASS，daemon `PPID 1` 且位于真实外部路径；在 binary/plist 交换**之后**注入 logs 路径为普通文件的失败，清理了 binary、plist 与 job —— PASS。（**未执行：** 旧版本回滚、bootstrap 失败、崩溃时多文件原子安装。）
- 签名 App 携带敌意环境身份覆盖（`hostile.invalid`/`BADTEAM`）—— 覆盖被忽略，真实 App 上报被接受并持久化（RR11 运行时已解决）。
- EOF → host 挂起且 permissions 为 `unknown`；App 重启 → 新 UUID、`seq 1`；自身外部 daemon SIGKILL → launchd `KeepAlive` 重启且 App EOF/重连 → 新 UUID、`seq 1`；外部 daemon 三项 TCC preflight 在多次重启间均为 false。
- Host Journal 连续（3 个上报 UUID + disconnect/recovery）；state 参数以真实 Swift 上报按 Draft 2020-12 + UUID 格式校验通过。
- 本地 MCP 通过 Unix HTTP socket 以 `local_mcp` 身份实际完成 initialize / tools/list / health —— PASS。**这不是 `PHASE_1_LOCAL_E2E`。**
- 清理：本次运行自有的验收 App/helper/脚本/db/日志/基线复现物已移除；提交的 JSON 保留实际证据。生产服务/job 未改动。

明确**未**执行：输入、截屏、权限请求、TCC-db 变更、锁定/睡眠/切换用户、远程 ChatGPT。临时 App 的被动 Screen 检查被拒绝，而 AX 与 Input 已授权 —— **不是**完整的 App 三项全允许复验，也未回退历史 F2 证据。实时 smoke 中不存在 ComputerSession。未做菜单栏视觉检查。本记录**未运行** `git diff --check`；最终 staging 只包含任务文件。

仍待完成（未覆盖）：Phase 1 注入作用域 gate（RR10）—— **2026-10-04 已对已暴露动作面（move/wait）关闭：实测活动发现缺陷 RR10-D1（越屏指针事件被接受并注入）并以修复前后实测证明修复；键盘类动作仍未按设计暴露**；host 监控覆盖（RR12）—— **已实现、单元验证并部署到生产 App；实测 lock/saver 迁移观察是仅剩的人工动作**；生产 `observe`/`act` —— 由 live acceptance 与生产 ask-gate 冒烟覆盖；**远程 E2E 仍阻塞于外部 ChatGPT 凭证/UI；审批 widget 路径等待真实界面（[远程审批证据](evidence/remote-approval-e2e-20261004.json)）**。
