# CodeBridge V2 设计

状态（2026-10-18）：**架构冻结；统一生产 A/B、C-core 工程及生产 PASS；D-R 可逆退役 PASS。原生 Pi `read/write/edit/bash/grep/find/ls`、schema 8 与中英双语“完整开发权限”统一授权界面已按精确版本 `f5a618c` 部署；隔离签名授权/重启/撤销、`zh-Hans-CN` 自动中文选择、稳定态进度显示及生产健康检查 PASS。生产已有匹配的 Files+Shell 授权对；最终 ChatGPT 原生验收只需在挂载生产 MCP 的会话中刷新连接器。C-widget 真实宿主验收仍独立 BLOCKED。** 旧 Phase 0/1 文档保留各自日期的证据和独立门槛。

CodeBridge V2 通过三个一等领域（domain）把 AI client 连接到用户的真实开发环境：

1. **Bridge** —— 入口（ingress）、调用方身份、能力、项目授权、policy/approval 与密钥。
2. **Runtime** —— 持久化的 session、run、provider session、事件 Journal、artifact 与恢复。
3. **Computer** —— 对真实桌面的观察与控制，具备独占控制权与人工接管。

> **Bridge-first architecture，Computer-first roadmap。**

Computer Use 是最高功能优先级，并且它与 files、shell 和 agents 使用同一套 Bridge、Policy 与 Journal。

## 文档

当前状态：

- [M2 计算机使用候选版 — 2026-10-18](evidence/computer-use-m2-20261018.md) —— 持久、绑定主体的桌面授权（schema v10）对所有 computer 动词强制关门；中英双语桌面访问窗口；实机运行发现并修复抢占监听缺陷（专用运行循环线程）。真机受信门控的 观察→操作→再观察、物理接管抢占与授权撤销关门在 `ca5e1a7` PASS。尚未部署；生产仍是 `f5a618c`/schema 8，ChatGPT 原生验收需连接器已挂载的会话。
- [M3 实时桌面候选版 — 2026-10-18](evidence/live-desktop-m3-20261018.md) —— Phase 2 实时预览：daemon 持有 WebRTC 传输（pion），App 持有 ScreenCaptureKit+VideoToolbox H.264 与 arbiter；UI-only MCP 信令（能力仅入 `_meta`）；中英双语实时桌面组件。真机隔离验收：独立对端收到 2.4 MB H.264 / 2132 个 RTP 采样，Pause/接管（controller=human remote）/恢复/停止 全链路 PASS。尚未部署；生产仍是 `f5a618c`/schema 8；真实 ChatGPT 组件宿主、浏览器解码、STUN/TURN 与桌面/移动端仍为外部门槛。
- [集成发布候选版 — 2026-10-18](evidence/integrated-release-rc-20261018.md) —— 完整 Go/Swift/race/vet/build 验证、37 项 MCP 发现面（Pi 七件套不变）、v8→v10 迁移与恢复式回滚演练全部在 `2f01c0a` PASS。严格签名候选已构建（Team `HXAV5ALQQG`，strict/deep 验证通过）。**2026-10-19 经操作者批准部署**：schema 8→10 迁移（含已验证备份）、tunnel 运行、guard safe、Pi 七件套 7/7 与全部 40 个工具在线，端到端 MCP health/ping/project_list PASS。真实 ChatGPT 连接器刷新到新会话仍是最后的外部门槛。
- [M1 项目管理候选版 — 2026-10-18](evidence/project-management-m1-20261018.md) —— 已认证的项目发现/登记、调用方绑定的会话管理、schema v9 生命周期、精简 MCP 目录及中英双语原生 AppKit 管理界面；签名真机 IPC 与恢复式回滚在 `53c4e89` PASS。尚未部署；生产仍是 `f5a618c`/schema 8，ChatGPT 原生验收需连接器已挂载的会话。
- [原生 Pi 七工具生产发布与统一授权 UX — 2026-10-18](evidence/phase3-native-pi-tools-20261018.md) —— 精确 `read/write/edit/bash/grep/find/ls`、schema v8、身份绑定的持久 Files/Shell 授权、原子“完整开发权限”授予/撤销、紧凑双语 App 界面，以及签名 Darwin MCP、重启和撤销验证均 PASS。精确生产源码 `f5a618c`；生产健康，`zh-Hans-CN` 自动中文选择和稳定态进度显示已验证，已有一对匹配的 Files+Shell 授权。最终 ChatGPT 原生验收需在挂载生产 MCP 的会话中刷新连接器。
- [C-widget正式应用裁决与OpenAI支持工单 — 2026-10-16](evidence/phase3-C-widget-formal-app-20261016.md) —— 现有Native Files health可用，审批结果进入UI宿主尚未证明；本轮本机只读确认精确4f0a6c6/schema6、安全空闲、Files两类false。不新建Probe、生产请求、协议修改或候选；正式应用工单与有条件的单次真人Deny合同取代临时Probe计划。[历史入口调查](evidence/phase3-C-widget-tool-entry-verdict-20261016.md)保留，不作为新测试授权。
- [最终集成版生产升级 — 2026-10-16](evidence/phase3-integrated-production-20261016.md) —— 精确签名`4f0a6c6`部署PASS；实际Runtime Only检查器/收件箱、schema6、MCP32/29、v2/v3/v4及唯一原Tunnel通过。Files两类false，Docker/D-R保留，未回滚。下方准备记录保留各自历史，不代表当前未部署；独立外部门槛不变。
- [最终集成发布门禁 — 2026-10-16](evidence/phase3-final-release-gate-20261016.md) —— 新签名 `4f0a6c6` 可申请本机受控发布；精确旧 URI 读取修复已证明的 v2 缓存缺失。`2a6de82` 不再作为切换目标。未部署，C-widget 保持 BLOCKED。
- [集成正式签名候选 — 2026-10-16](evidence/phase3-integrated-release-20261016.md) —— 精确 `2a6de82`，安全 `--runtime-only` 入口，Inspector/历史/完成通知/Follow-up 与安全补丁同构建；隔离签名 PASS，未部署。[生产升级及受限回滚合同](integrated-release-plan-20261016.md)。C-widget 保持 BLOCKED，Darwin ACL 分析与远程 CI 门槛继续 OPEN。
- [只读原生 Runtime 检查器与本机 CI 门槛 — 2026-10-16](evidence/phase3-runtime-inspector-20261016.md) —— 源码与隔离签名 IPC/AppKit PASS，未部署；展示持久化请求/最终结果和脱敏元数据，不冒充完整原生对话历史。
- [固定版本安全门槛与源码补丁基线 — 2026-10-16](evidence/phase3-security-gates-20261016.md) —— Go 1.26.9 / x/net 0.60.0，可达 advisory 19→0、精确审查 Secret 例外和全量 race PASS；Darwin ACL API 迁移仍 OPEN。生产二进制未变。
- [本机完成通知、客户端 Follow-up 与中间对话合同 — 2026-10-16](evidence/phase3-runtime-delivery-20261016.md) —— 源码/隔离签名 IPC/AppKit 与本地浏览器 PASS，未部署；不新增 MCP 工具，真实宿主继续 BLOCKED。其中历史 reader/UI 的原 OPEN 状态已由下方可信读取证据取代，不保证完整原生内容覆盖。
- [可信原生历史读取与 Runtime Inspector — 2026-10-16](evidence/phase3-native-history-20261016.md) —— Run-bound 签名 IPC、source revision 游标、原生角色/工具关联和明确 partial/unavailable；三种真实 adapter + 隔离签名 AppKit PASS，未执行 Provider、未部署生产。
- [C-core 工程收口](evidence/phase3-C-core-engineering-closeout-20261015.md) —— approvals-only、生命周期、审计与独立真人授权观察。
- [D-R 可逆退役](evidence/phase3-production-D-R-20261016.md) —— 五文件归档，共享凭证/YAML 与生产身份保留。
- [C-widget 试验收口](evidence/phase3-C-widget-ChatGPT-trial-20261016.md) —— 真实 ChatGPT 宿主 BLOCKED；保留 `8ea14cf` 候选，用户准备好前不重开临时入口。
- [Run Core 验收](evidence/phase3-run-core-result.md) —— 持久化 provider/session/journal 实现与既有验收。
- [单机统一 Daemon 工程收敛](evidence/phase3-unified-daemon.md) —— 工程历史，其分阶段发布状态以上方生产 A/B/C-core 与 D-R 记录为准。
- [Phase 3 原生文件 MCP](evidence/phase3-native-files.md) —— 原独立服务工程历史，不代表当前生产拓扑。
- [Phase 0 最终收尾](evidence/phase0-final-closeout.zh-CN.md) —— 带日期基线及独立外部/环境门槛。
- [架构收口本地 smoke —— 2026-10-04](evidence/architecture-closure-local-20261004.json) —— 历史已执行验证及明确限制。
- [2026-10-04 架构收口评审](reviews/2026-10-04-architecture-closure-review.zh-CN.md) —— 对抗性论证（权威/崩溃/重放/IPC 安装/远程）、被接受/否决/修订/新增的发现、残余风险登记、验证记录。

设计：

- [总体架构](architecture.zh-CN.md) —— 边界、进程拓扑、领域模型、Computer 安全模型、安全、决策登记。
- [Shell 访问与能力授权](trusted-execution.zh-CN.md) —— 绑定主体的 Shell 授权、独立的 Files/桌面入口、Agent/Browser 审批、schema 11 兼容与回滚。**后端已按 `unattended-20261025-632435e`（schema 11）部署；App 已不再提供可信执行配置窗口。**
- [无人值守远程桌面](unattended-remote-desktop.md) —— 息屏采集健康、锁屏安全边界、Apple 认证远程图形会话、有界电源断言、诊断、回滚及真实设备阻塞 gate。**实现候选，尚未部署。**
- [Provider 接口](provider-contracts.zh-CN.md) —— 冻结（Frozen）、内部与延后（Deferred）的接口；Host IPC。
- [开发路线](roadmap.zh-CN.md) —— Phase 0 技术验证（spike）、Phase 1 本地/远程 gate、Computer-first 的各阶段。
- [迁移方案](migration.zh-CN.md) —— V1 代码处置、CodexBridge 复用流程、数据迁移。

评审（历史；与 2026-10-04 评审冲突时以后者为准）：

- [Kimi K3 架构审查记录 — 2026-10-02](reviews/2026-10-02-kimi-k3-architecture-audit.zh-CN.md) —— 独立 P0/P1 Challenge 与整改记录。
- [GLM 5.3 最终 Freeze Gate — 2026-10-02](reviews/2026-10-02-glm-5.3-freeze-gate.zh-CN.md) —— 最终 Gate：`READY_TO_FREEZE`，P0=0，P1=0。

历史证据（原文保留、不改写；其中的 `PHASE_0_BLOCKED` / `F2 NOT CLOSED` 表述描述的是各自那一次运行）：

- [Phase 0 实施收尾](evidence/phase0-closeout.zh-CN.md) —— 实际检查、逐项结果、缺失前提与完整文件清单。
- [Phase 0B 阻塞关闭 / 真实签名原生验收](evidence/phase0b-closeout.zh-CN.md) —— 2026-10-03 已修复真实签名并通过 signed SMAppService 生命周期；已被外部 daemon 拓扑取代。

英文版：

- [Architecture](architecture.md)
- [Provider Contracts](provider-contracts.md)
- [Roadmap](roadmap.md)
- [Migration](migration.md)

## 关键决策

- **`codebridged`（Go，per-user LaunchAgent）是唯一权威**：MCP 入口（ingress）、Bridge 内核、Policy、Runtime 与持久化 store。它从 `Contents/Resources/DaemonPayload/` 的已签名载荷安装到 App bundle **之外**，由 launchd 拥有；daemon 绝不得持有任何 Computer TCC 授权（`DAEMON_COMPUTER_TCC_MUST_BE_NONE`）。
- **CodeBridge.app（Swift）是原生宿主适配层**：computer engine 与 InputArbiter、审批 UI、通知、preview 媒体、updater。只有该 App 持有 Computer 相关 macOS TCC 授权；外部 daemon 拓扑与被动 daemon 守卫确保 daemon / harness 进程不会被归属到这些授权。
- **`computer.state` 是狭窄的、带确认的 App→daemon 上报**：只报告已观察到的 host/session 状态，经能力协商、按 `arbiter_instance` 有序、单一上报连接、丢失即挂起。它绝不命令输入，也绝不构成授权。
- **`TWO_CLASS_INPUT_TRUST_MODEL`**：只有 selfSynthetic（engine PID + per-session 标记）受信任；其余输入一律抢占并 Fail Closed。该标记只是防混淆，不是对同用户伪装提供密码学保护。
- **`DISPLAY_OFF_AWAKE` 与系统睡眠不同**：Run 与 daemon 继续；旧 frame 与控制权 Fail Closed，只有 ScreenCaptureKit 返回带状态验证的新非空白帧时观察才可恢复。环境回到 `available` 前输入保持关闭。
- **Secure MCP Tunnel 是 [OI] 的 `tunnel-client`**，由 daemon 托管；没有 Manager，也没有公网 MCP 入口（ingress）。
- **领域模型**：Project、Session、Run、ProviderSession、ComputerSession、Event、Artifact。Turn 是一个关联字段，而不是实体。
- **Computer 输入安全**：每个 action 都引用它规划时所用的帧（frame）；arbiter 在同一进程内完成校验与注入；用户的物理输入会抢占 agent；只有人才能恢复 agent。
- **桌面访问是一次持久的所有者决定，不是逐操作审批**：它绑定已认证端点，跨 ComputerSession 复用直到撤销，并继续独立受 macOS TCC、显示器/app 范围、新鲜帧、宿主状态、人工接管与紧急停止约束。
- **任何模型可见的路径都不能授予权限。**
- **Phase 1 有两个 gate**：`PHASE_1_LOCAL_E2E`（本地 MCP/UI，走同一套 Computer 安全语义）与强制性的最终 `PHASE_1_REMOTE_E2E`（真实 ChatGPT → Tunnel → daemon → App → 在持久桌面访问授权下执行操作）。本 checkpoint 不声称达成其中任何一个。
- **CodexBridge 是位于 adapter 之后的实现来源**；已审计 `win` / `v1.3.4`，commit `7844bb608a9a4e96ed09c084589b7825db77aa3e`（[上游证据](evidence/phase0-upstream.md)）。未将上游类型或源码引入 CodeBridge domain、Host IPC 或 store。

## 架构规则

决策登记（[总体架构](architecture.zh-CN.md) §19）中的边界在实现演进过程中保持稳定。新增能力通常是一个 provider 实现或一个新工具，而不是对 Bridge 内核或领域模型的修改。
