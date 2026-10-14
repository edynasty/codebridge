# CodeBridge V2 设计

状态：**ARCHITECTURE FROZEN —— 2026-10-02；2026-10-03 修订（F2 外部 daemon 安装）、2026-10-04 修订（Computer 状态上报、双类输入信任）。Phase 0 本地 gate PASS；外部 gate BLOCKED；Phase 1 NOT READY。**

CodeBridge V2 通过三个一等领域（domain）把 AI client 连接到用户的真实开发环境：

1. **Bridge** —— 入口（ingress）、调用方身份、能力、项目授权、policy/approval 与密钥。
2. **Runtime** —— 持久化的 session、run、provider session、事件 Journal、artifact 与恢复。
3. **Computer** —— 对真实桌面的观察与控制，具备独占控制权与人工接管。

> **Bridge-first architecture，Computer-first roadmap。**

Computer Use 是最高功能优先级，并且它与 files、shell 和 agents 使用同一套 Bridge、Policy 与 Journal。

## 文档

当前状态：

- [单机统一 Daemon 工程收敛](evidence/phase3-unified-daemon.md) —— 当前隔离进程证据、冻结 Browser ownership 修复、V2 插件兼容、分阶段发布/回滚；生产服务与 Native Files 授权不变。真实 App/Browser/ChatGPT 发布门槛仍未关闭。

- [Phase 3 原生文件 MCP](evidence/phase3-native-files.md) —— 本机 full grant、无 Project 的 `read/write/edit/list`、真实隔离 MCP 验收、独立签名 Native Files Only 服务及回滚；真实 ChatGPT 绑定仍等待账户接入。

- [Phase 0 最终收尾](evidence/phase0-final-closeout.zh-CN.md) —— **唯一的当前状态入口**：本地 gate PASS、F2 CLOSED、剩余外部/环境阻塞。
- [架构收口本地 smoke —— 2026-10-04](evidence/architecture-closure-local-20261004.json) —— 针对 `computer.state` / store v2 / 安装器 / 信任优先级的已执行验证，含明确的限制。
- [2026-10-04 架构收口评审](reviews/2026-10-04-architecture-closure-review.zh-CN.md) —— 对抗性论证（权威/崩溃/重放/IPC 安装/远程）、被接受/否决/修订/新增的发现、残余风险登记、验证记录。

设计：

- [总体架构](architecture.zh-CN.md) —— 边界、进程拓扑、领域模型、Computer 安全模型、安全、决策登记。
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
- **`DISPLAY_OFF_AWAKE` 是独立状态**，不是系统睡眠：Run 与 daemon 继续，Computer 仍然 Fail Closed。
- **Secure MCP Tunnel 是 [OI] 的 `tunnel-client`**，由 daemon 托管；没有 Manager，也没有公网 MCP 入口（ingress）。
- **领域模型**：Project、Session、Run、ProviderSession、ComputerSession、Event、Artifact。Turn 是一个关联字段，而不是实体。
- **Computer 输入安全**：每个 action 都引用它规划时所用的帧（frame）；arbiter 在同一进程内完成校验与注入；用户的物理输入会抢占 agent；只有人才能恢复 agent。
- **任何模型可见的路径都不能授予权限。**
- **Phase 1 有两个 gate**：`PHASE_1_LOCAL_E2E`（本地 MCP/UI，走同一套 Policy 与 Computer 语义）与强制性的最终 `PHASE_1_REMOTE_E2E`（真实 ChatGPT → Tunnel → daemon → App → 操作 → 真实远程人工审批）。本 checkpoint 不声称达成其中任何一个。
- **CodexBridge 是位于 adapter 之后的实现来源**；已审计 `win` / `v1.3.4`，commit `7844bb608a9a4e96ed09c084589b7825db77aa3e`（[上游证据](evidence/phase0-upstream.md)）。未将上游类型或源码引入 CodeBridge domain、Host IPC 或 store。

## 架构规则

决策登记（[总体架构](architecture.zh-CN.md) §19）中的边界在实现演进过程中保持稳定。新增能力通常是一个 provider 实现或一个新工具，而不是对 Bridge 内核或领域模型的修改。
