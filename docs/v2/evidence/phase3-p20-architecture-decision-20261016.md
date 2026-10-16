# P20 架构调查、裁决与验证 — 2026-10-16

状态：**架构提案完成；P20 功能开发/真实 Browser/生产启用未获本轮授权**。生产基线沿用已验收 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，本轮未接触生产。C-widget 保持 BLOCKED。

完整裁决：[P20-R implementation-ready 提案](../reviews/2026-10-16-p20-architecture-decision.md)。

## 1. 调查边界

读取 Roadmap、F1–F19、Provider port、P20 原草案、Browser 细节与验收、已部署 Runtime Only/Inspector/历史合同。审查源码并进行一项 **metadata-only 配置实际运行**。无生产进程控制、数据库读取、Browser/Provider 启动、模型请求、Keychain、TCC、Docker、Tunnel、授权或公网入口操作。

开始时工作树已有其他任务未提交文档：`phase3-production-widget-C-20261015.md` 已修改，以及四份 approval/C-widget 文档未跟踪。本任务保留原状，不纳入本地提交。不重跑既有 C-core、D-R、Widget 或全量 Provider 回归。

## 2. 源码证据索引

| 文件/符号 | 观察 |
|---|---|
| `internal/daemon/browserdelegate.go:24-58` ModelPolicy/effective | 只有 BrowserExecutor，默认 omp/local/deepseek-v4.1-flash/off；角色默认未启用，4096-byte task、120s ceiling |
| 同文件 `prepareBrowserDelegate` | 精确 operator binding；有界任务/timeout；真实 BrowserSession/engine/scope/grant 准入；不是新执行器 |
| 同文件 `delegateGrants` / `browserDelegateScopeLive` | non-once、non-Run-bound、exact selector，secret.read 限 local_ui；查询当前可用 grant，不 pin GrantID |
| 同文件 `prepareBrowserExecution` | 新鲜 root、Run-owned authenticated UDS、exclusive lease、六 callback、Journal、关闭/等待 callback 后终态 |
| `internal/daemon/agentshim.go:16` | 准确六工具为 observe / act / navigate / status / stop / auth_required；剥离 Meta |
| `internal/daemon/agentruntime.go:97-110` / `mcpagenttools.go` | Agent selector v1 不含 role；MCP prepare→idempotency→authorize→durable Run；只有 remote_ai/local_mcp 入口 |
| `internal/runengine/manager.go` Start/execute/recover | durable admission 与 Journal；semaphore 取得后才应用执行 timeout；重启 disposition + interrupted，不原进程续跑 |
| `internal/runtime/run_core.go` AdmitRun | Session open、Project、continuation/ProviderSession 与幂等同事务；没有 parent_run_id 赋值链 |
| `internal/runtime/browser_profile_ops.go:260-307,355-364` | LiveBrowserGrants 无 Session-state predicate；SessionProject 只读 project_id；非消费回调与消费准入路径不同 |
| `internal/runtime/approval_lifecycle.go` RevokeApprovalGrant | 当前撤销仅 approval-bound Once，不能当非 Once browse/secret 撤销面 |
| `internal/agentprovider/{browser.go,omp_browser.go,omp_browser_runner.ts}` | exact native restricted registry、OMP 18.10.0/source pins、thinking/model wire guard、新鲜会话；不是 OS sandbox |
| `internal/agentport/agent.go` | Frozen Provider port；没有通用 BudgetPolicy/token-cost cap、子 Run 工具或 OS sandbox port |
| `internal/daemon/config.go:265-279,417-427` | operator shim/provider/model/thinking flags；Validate 只检查 metadata，不验证真实 Browser/模型可用 |
| `internal/daemon/runtimecommand.go` | signed-app runtime.command；有 read-only Inspector/history、approval Once revoke，无 run_cancel/model_policy_status |
| `internal/runtime/inspector.go` / `desktop/macos/Sources/CodeBridgeIPC/RuntimeInspection.swift` | DTO 无 role/authority readiness；不能说现有 Inspector 已提供委派操作面 |
| `RestrictedAppDelegate.swift` / `MenuBarController.swift` | Runtime Only 不创建 Computer Host，有 Inspector/Approvals；credential menu gated full ComputerHost，不能强制 full mode 解锁 P20 |

审查同时核对了 caller-owned `OwnedSession`/grant consumption 的 Session-open gate。内部 delegate callback 尚未直接检查 Session open，但 **无生产 Session archive/close 写入路径**，是前向防御纵深缺口，不是已复现漏洞。新提案不新增 archive 功能。

## 3. 既有证据可复用范围

`phase3-p20-omp-acceptance.md` 记录真实 OMP SDK registry/dispatch 和真实模型+受控 DOM；使用独立 click Oracle。不能升级为真实 Chromium、POST、Keychain 或性能 PASS。七目标 matched benchmark 未执行，数据应 null；不从 115/46 历史脚本计数外推出模型加速。

历史 Chromium JIT 修正最后一个 Renderer variant 后没有现场重测；这是明确真实运行门。历史现场授权不续用。本轮不重建/重签浏览器，也不重新要求用户反复授权 Keychain。当前 Go 1.26.9、安全依赖与签名生产基线不意味着 Browser 已资格通过。

## 4. 本轮实际 smoke

命令：`go version` → `go version go1.26.9 darwin/arm64`。

命令：`go run ./p20_architecture_probe_tmp.go` → exit 0，5.76s。通过真实公开 `DefaultConfig`、`RegisterFlags`、`Config.Validate` 检查，而非源码字符串断言。

| 输入 | 实际 Validate |
|---|---|
| OMP / `local/operator-selected` / high | accepted |
| OMP / `ark/operator-selected` / off | rejected |
| OMP / `local/operator-selected` / auto | rejected |
| OpenCode / `provider/operator-selected` / off | accepted |
| OpenCode / `provider/operator-selected` / high | rejected |

实际输出另确认：`role_enabled_by_default=false`；ModelPolicy 结构只有 `BrowserExecutor`；默认 binding 为 omp / local/deepseek-v4.1-flash / off。

**限制：** probe 自身可执行文件仅供 `os.Stat` 路径检查，不作为已资格 callback shim。没有调用 Daemon constructor、Store 或 Provider。accepted 仅代表配置 metadata 合法，不代表 selector 可用、模型在本地运行或 native adapter 通过。未运行自动化回归；本次没有功能代码变更。

受限原始证据：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-architecture-20261016T221223+0800/`

- 目录 0700；`config-probe.go` 与 `config-probe-result.json` 0600。
- probe SHA-256：`14ec03278181b56b5f96ebe7a07a0650217d3910738f7756344bf1d86d95ea10`。
- throwaway 源文件运行后已从工作树移除；仅受限证据保留副本。

## 5. 技术裁决与本轮没有实现的事项

- 推荐现有角色安全收敛 + 客户端观察/取消 + 真实 Browser 资格验证，不建第二执行器。
- 提案新增语义：role-aware v2 Policy；pin 授权且不可复活；Session open 内部 gate；deadline 含排队；signed local operator cancel 与 exact-grant revoke。均是 **未来实施验收要求**，不是当前代码已满足项。
- 明确递延：角色表、Run Tree/child start、token/cost 硬上限、OS sandbox、TaskGraph、vault/自动登录、自动模型 fallback。
- 修正文档，不冻结 P20。生产无需动作；无新候选，因为本轮没有功能修复。
- 下一次集中批准建议：P20-R A+B 隔离工程实施。模型精确绑定/egress、真实 Chromium/系统提示、凭证与生产部署单独控制。

## 6. 独立复审与归档

本轮独立 source-only Runtime authority / Browser+Provider 审计完成；与主调查交叉验证。两份审计均明确未执行 tests/build/browser/provider/production。其发现包括 selector re-selection、Session-state latent gap、queue timeout 和缺乏非 Once 撤销操作面，已纳入提案与分阶段验收。

### 6.1 独立审查结果

| 审查 | 初审发现及处置 | 最终结果 |
|---|---|---|
| P20SecurityReview | admission 时间/GrantID 不能在 replay 时重算；明确先查 canonical intent，再恢复原 snapshot。revocation fanout 包含持久 queued/preparing Run；同事务取消请求，事务外清理 | 架构层 blocking findings `[]`；仅适合申请 A+B 隔离实施 |
| P20ArchitectureReview | 明确 queued deadline 的合法 cancelled 终态和唯一 Journal；callback 内不可同步 Cancel 自等待；run_inspect 提供撤销前所需有界 grant/scope/fanout 投影 | 修订后 overall_correctness=correct；三项原阻塞在合同层关闭，无剩余阻塞 |

这些是对 **提案** 的复审，不是代码实现、Browser 运行资格或生产批准。真实 callback 并发、queue expiry、replay/regrant、签名控制命令回归列入下一阶段，不伪称本轮执行。

新引入的 12 处相对文档引用已实际验证目标存在；受限原始证据权限实际核对为目录 0700、文件 0600；throwaway 工作树源文件已删除。原始 Runtime/Browser 审计与架构/安全复审记录另存于同一受限目录。架构/路线图中英文同步，旧 P20 草案仅加后续提案指引，不覆盖历史验收。

本地提交范围仅八份本任务文档：新增裁决/证据，中英文 architecture/roadmap 和旧提案指引。无功能源码、Schema、依赖、发行物或生产变更；无 push。本轮的 smoke 不取代未来行为回归或真实 Browser 资格门。
