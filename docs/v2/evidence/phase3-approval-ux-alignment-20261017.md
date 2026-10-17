# 本机审批体验补强：范围对齐、原生通知与继续执行（2026-10-17）

状态：**工程 PASS（隔离回归）；独立安全/并发审查 PASS，1 项 P3 死代码已清理。未部署生产、未新建签名候选、未执行 D、未 push。**

## 范围与不变量

本链路在前一轮 approvals/Once 生产收口（`0689776`、生产 `b6a78d5`）之上，仅做四类最小修改，不新增 MCP 工具、Host IPC method、schema、信任角色或服务：

1. **服务端范围合同成为唯一权威**：`approvalAllowedScopes` 按资源与决定渠道计算——`site:null` 启动、通配符与不可解码 selector 只允许 Once；remote_human 决定只允许 Once/Session；secret.read/cloud.upload 只允许签名本机决定；agent.start 上限 Once/Session。`approval_status` 对原生 App 以 local_ui 决定渠道投影 `allowed_scopes`。
2. **原生端对齐**：`ManagedApproval.canDecide` 的 Session 档补上 `secret.read`/`cloud.upload`（与服务端合同逐字一致），修复本机 UI 误禁合法 Session 授权；Once/Project/Always 逐项复验 exact selector 与 project 绑定。
3. **审批后继续执行**：本机 `browser_start`/`browser_navigate`/`agent_start` 在 `waitForDecision` 后原子复验并消费 Grant（`admit(false)`/`admitBrowserGrant`），签名本机批准后同一调用直接继续，无需模型重试；失败不退款、不二次创建审批。
4. **原生主动通知**：新增 `ApprovalMonitor`（专属签名 App 连接，10 秒读 + `notify.post` 唤醒，计数/横幅/深链复核全部来自权威 `approval_status`；通知只携带 `apr_` ID，从不携带 selector/Session/token）。无 `.app` bundle 的进程（xctest runner）自动退化为无横幅 presenter，状态读与菜单计数不受影响。

monitor 挂接在 `install()` 之前完成（`AppDelegate`/`RestrictedAppDelegate`），保证首帧即有权威计数；死代码（`markApprovalsUnseen`、`HostStateReporter.setApprovalNotificationListener`、`approvalsUnseen`）随本链路删除，HostStateReporter 会话不再注册通知消费者。

## 独立审查结论（reviewer 代理，全 diff 追踪）

**无安全或并发缺陷。** 核验的不变量：

- remote 渠道任何路径不能铸造 project/always；store 层 `DecideApproval` 事务内二次强制，daemon 缺陷也无法持久化越权 Grant。
- 签名本机提升 remote 来源 exact site 到 project/always 是唯一有意扩权，三重独立闸门（daemon 解码检查、store `persistentApprovalBrowserSelector` 严格形状、消费时 caller-class 绑定 EXISTS 子句），分歧处 store 恒更严。
- once/session/session-closed/restart 终态谓词原样保留；并发决定单 Grant 单事务，token 单次使用；复用 pending 的 token 轮换不触及 remote 渠道，Widget 在途决定不受影响。
- `UnavailableApprovalNotificationPresenter` 无任何决定能力；`ApprovalMonitor` 从不调用 decide；深链点击仅在权威重读确认仍 pending 时才打开人工确认面板。
- 新测试全部为真不变量回归，无同义反复。

P3 发现（死代码）已按最小修复删除并回归。

## 真实回归证据

| 检查 | 结果 |
|---|---|
| `go test ./... -count=1`（全仓非缓存） | 22 包全部 ok（daemon 31.8s、runtime 4.3s） |
| `go test ./internal/daemon ./internal/runtime -count=1`（清理后重跑） | ok / ok |
| `swift test`（全目标） | IPC 94 + Computer 66 + App 52 全部通过 |
| `node --test internal/daemon/approvalwidget.test.cjs` | 13 pass / 0 fail |

新增回归（选摘）：

- `TestApprovalAllowedScopesMatchResourceAndDecisionChannel`：范围矩阵（site:null→[once]、remote→∅ for local-only verbs、exact site 本机四档）。
- `TestApprovalWaitUsesDurableTerminalState`：approved/denied/caller-cancelled 三态均以持久记录为准，取消等待不改变 pending。
- `TestLocalBrowserApprovalContinuesAndPersistentSiteAvoidsRepeatPrompt`：全 MCP 集成——start 审批仅 once、exact-site `always` 提升后同站点再次导航零审批（journal 计数=2）。
- `TestP20LocalAgentStartContinuesAfterSignedApproval`：签名决定后 agent_start 原子继续、provider 启动、持久 Run 保留。
- Swift `ApprovalMonitorTests`：横幅去重、点击重读复核、断线显式 stale、通知拒绝回落菜单文案。
- Widget cjs 新增：服务端 scope 渲染（project/always 不出按钮）、确认后单次重放围栏 follow-up、deny/未确认不 follow-up、持久围栏抑制生命周期重放。

## 边界

- 真实签名 AppKit 驱动的 P20 验收链（`CODEBRIDGE_P20_SIGNED_UI_DRIVER`）未重跑：本链路原生改动由运行真实 `MenuBarController`/`ApprovalMonitor`/`RestrictedAppDelegate` 的 AppKit 测试覆盖，签名身份路径不变。
- 生产仍为 `b6a78d5` 运行中角色关闭态；本轮零生产 socket/DB/服务操作（延续 2026-10-17 activation 取消收口后的角色关闭状态）。
- C-widget 仍 BLOCKED（ChatGPT host 交付）；C-core 真人授权仍 OPEN；D 未申请。
