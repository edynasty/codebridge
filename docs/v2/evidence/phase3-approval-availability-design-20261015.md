# 审批可用性收口：调查与隔离验证（2026-10-15）

## 结果

**设计裁决完成；现有生产入口不满足可靠审批准入，最小补丁待实现/签名/真人验收。**

完整实施合同、Once 状态图、七项问题答案、验收与 C/D 门槛见 [本机审批可用性设计](../approval-availability.md)。本报告只记录证据和验证边界，不把设计建议写成已发布功能。

本轮：没有修改永久产品源码/Schema，没有启动生产 App，没有读写生产 socket/数据库，没有创建/决定生产审批，没有执行 Browser/Computer/Agent，没有新建应用/Tunnel、刷新元数据、重启、改变授权、执行 D 或 push。仅临时源码在隔离环境编译运行；已归档并删除。

## 1. 源码核查

| 结论 | 实际源码依据 |
|---|---|
| 可复用菜单 → 原服务/存储 | CodeBridgeApp/MenuBarController.swift:187-268；DaemonClient.swift:94-150；internal/daemon/approvalipc.go:45-61；approvalservice.go:294-418 |
| 普通 App 启动不是审批专用 | AppDelegate.swift:9-22 在 launch callback 前已构造 observer/engine/reporter；:39-45 启动 monitor/reporter；TapMonitor.swift:55-86 尝试 listen-only tap；HostStateReporter 还注册 computer handlers/上报状态 |
| 摘要/显示不足 | ApprovalSummary 有 Session 而无来源；CodeBridgeIPC/ApprovalWire.swift:126-165 不解码 Session/来源；菜单 header/确认框缺少来源与完整 Session；错误被 DaemonClient.pendingApprovals 的 catch 转成 [] |
| 当前权限按决定渠道检查 | approvalservice.go:253 请求渠道写入，:367 决定时覆盖；:387-396 对 decision channel 而非原 pending channel 检查 scope/verb |
| 本机到期校验依赖清扫 | approvalservice.go:340-342 对 remote token 精确检查；local 只有 :353 sweep 和 :359 status；:503-505 节流 1 分钟 |
| Once 没有期限 | approvalservice.go:402-415 只有 session 设置 ExpiresAt；policy_ops.go:370-372 把 expires_at=0 当无期限 |
| 消费有原子性，不是撤销 API | runtime/policy_ops.go:402-427；runtime/run_policy.go:30-69；runtime/browser_profile_ops.go:314-338 都在事务内消费 Once，但没有统一 Grant 终止审计；ApprovalStore 没有用户撤销入口 |
| 不可假设 Session 已结束就失效 | Session 只有 open/archived；liveGrants 不检查 status；没有当前生产 session_close/archive 命令。消费前 broker 可能另有校验，不能把底层现象当所有能力可绕过 |
| 复用既有安全 command 可行 | runtimecommand.go:50-56 app role + 签名 + runtime capability + live signature recheck；switch 为窄类型命令。schema/hostipc/v1/runtime.json 的 command enum 需要同步增项；不需要新 method、minor 或服务 |
| 本机专属敏感 gate 不可误伤 | browsersecurefill.go:182-210 明确用 local_ui 申请 secret.read，即使 Session 可能 remote_ai；不能按 Session 所属直接改成 remote_human。原请求审批路由、会话角色、决定渠道必须分开 |
| 不能直接用 PutGrant 做产品撤销 | policy_ops.go:120-137 upsert 可覆盖 revoked_at；候选需 guarded UPDATE + journal，同一事务终态不可复活 |

上述路径来自目标工作树 `/Users/tangxingpeng/IdeaProjects/me/codebridge-phase-3`，不是另一同名旧 checkout。两项并行只读审查分别覆盖 native UI/启动和 Grant/store/兼容合同；最终采用父审查的权威路由与 Session 所属分离裁决，保留 secure-fill 既有 local-only Gate，未直接照搬“一律按 Session 类型限制所有 local_ui”的建议。

## 2. 临时真实 store 程序

命令：`go run ./cmd/approval-availability-design-smoke`。

使用代码仓库真实 `internal/runtime.Store`；`os.MkdirTemp` 创建全新 SQLite，schema6，完成后 RemoveAll。没有调用任何 engine、服务 socket 或生产路径。grant 直接由 store API 种入，是存储原语调查；它不是 Approval Service 创建流程的替代验收。

2026-10-15T10:40:56.573049Z 开始，2.055072s，exit=0。

| 检查 | 观察结果 | 正确解释 |
|---|---|---|
| 无期限 Once → close/reopen → 在 +7 天时消费 | 成功 | 当前 store 不自动结束 Once；显式传入未来 server-time 参数，不是等待了 7 天 |
| 显式有限 expires_at 的 Grant，在截止瞬间消费 | 被拒绝 | 既有期限谓词可复用；不是当前产品已给 Once 写 TTL |
| 外 Session 消费 | 被拒绝 | Session 绑定仍有效 |
| 16 个消费者争用同一 Once | 只有 1 个成功 | 原子消费成立 |
| 消费前后 JournalHead | 不变 | ConsumeGrant 自身未审计终止，不推断所有上层业务事件都不存在 |
| Tx 中先修改 revoked_at 后追加非法空 kind | 整个 Tx 回滚，Grant 未撤销 | 状态/审计原子性原语可用 |
| Tx 中撤销 + policy.grant.revoked | 一起提交，后续消费拒绝，唯一事件 | 手工事务原型，不是产品 revoke 端点 PASS；候选不能使用可复活 row 的 upsert 实现 |
| Session 标记 archived 后，底层 store 消费 | 仍成功 | 需显式 Session 生命周期/入场校验；不代表真实 Browser 已执行或所有 broker 绕过 |

程序第一次编译错误为调查脚手架使用不存在的 `SessionClosed`；源码实际为 open/archived。仅更正脚手架为 SessionArchived 后运行成功；初次错误原样保留在受限日志，不涉及产品缺陷或生产重试。

## 3. 隔离服务复现与回归

命令：

```text
go test ./internal/daemon -count=1 -v -run '^TestApproval(AvailabilityInvestigationCurrentBehavior|TokenRejections|ExpiredTokenRejected|WrongSessionRejected|RemoteScopeWideningRejected|GrantKeepsStoredVerbAndSelector|LocalDecideViaHostIPCAppRoleOnly|FreshTokenCannotDecideAnotherSessionRequest|StartupExpiresPendingFailClosed|JournalRecordsPolicyEvents)$'
```

2026-10-15T10:40:58.629314Z 开始，9.026757s，exit=0。`TMPDIR=/tmp` 仅限子进程；各 fixture 使用真实临时 runtime store/daemon，不接生产。Browser engine 为现有 fixture，未调用实际启动/输入/捕获；Host IPC 签名核验使用现有 test seam，不声称真实签名 UI 已验收。测试日志中的开发宿主 TCC guard 提示不是生产权限变化。

### 两个新临时行为复现

1. remote_ai Session → requestApproval → `decideLocal(allow, always)`：当前成功；Grant scope=always、decision channel=local_ui，原 verb/selector/Session 未变。**这是当前更强本机渠道的事实，非修复后应保留的回归断言。**
2. 请求 T0；T0+9m50s 拉取 pendingCount 触发清扫；T0+10m1s `decideLocal(allow, once)`：当前成功，生成 ExpiresAt=0 的 Once。重复本机决定被拒绝。

两者均没有执行 capability。临时测试以“复现当前行为”通过，**不表示这些行为满足安全准入**；没有把它们固定成永久期望。

### 九项既有回归通过

- TokenRejections：错误/空/他审批 token、重放拒绝。
- ExpiredTokenRejected：远程 token 精确到期拒绝。
- WrongSessionRejected：跨 Session 不获权/不消费。
- RemoteScopeWideningRejected：原远程决定不能 Always/Project。
- GrantKeepsStoredVerbAndSelector：决定不改原资源。
- LocalDecideViaHostIPCAppRoleOnly：App-role 路径成功，diagnostics 不能决定。
- FreshTokenCannotDecideAnotherSessionRequest：新 token 跨 Session/Approval 不能决定。
- StartupExpiresPendingFailClosed：启动过期 pending/token；不代表 Grant 已清空。
- JournalRecordsPolicyEvents：审批事件与 token 保密。

没有全套重跑 Widget/架构测试，没有真实 UI/ChatGPT 试验。未来修复必须把两个不安全行为反转为拒绝，并补 TTL、revoke/race/审计、模式启动等回归；本轮不提交会令套件失败的产品测试。

## 4. 场景裁决

| 场景 | 当前风险 | 已选最小行为 |
|---|---|---|
| App 未启动/不可用 | pending 只有 token TTL，用户无可靠入口；错误可能被误报空队列 | 受限模式可明确启动；加载/不可达/旧数据分开，Allow fail closed；无自动批准 |
| App 退出/IPC EOF | 不能误当全部授权清理，因为 client 每次请求后关闭连接 | 不绑定短连接撤销；已批准 Once 由有限 TTL/显式 revoke/启动失效结束 |
| Daemon 重启 | 只清 pending，旧 Once 保留 | ready 前结束所有 approval-bound Once，审计失败阻断审批/入场；不触碰 Files/credential 项目授权 |
| Pending 到期 | local 有小于一轮 sweep 的窗口 | 所有决定精确 deadline；列表同步过滤；状态/expiry journal 同步 |
| 重复点击/RPC 超时 | 后端拒重复，但 UI 在途/刷新不足 | 按 ID 禁按钮；超时仅重查，绝不自动重发 Allow；一个决定/Grant |
| 未用 Once 残留 | 永不过期、无产品 revoke | 固定 5 分钟 + 逐 Grant 减权撤销；不通过能力执行或 SQL 删除清理 |
| Consume/Revoke 并发 | UI 判断无法成为原子保证 | 原 store transaction 决出唯一终态；撤销先提交则无入场，消费先提交不能声称已阻止执行 |
| source/channel 不同 | 易误把远程请求当本机高权限；也可能误伤 local-only secure-fill | 展示 Session 所属与审批路由/决定渠道；普通 remote_human 请求保留其上限；本机专属 gate 不转远程 |

本轮设计选 5 分钟 Once 使用窗口，是保守产品决策，不是已有规范强制值。schema6 已有 expires_at/revoked_at/events，可以不迁移 DB。对历史零期限 Once 的启动失效属于下一轮发布明确变更，不能在本轮提前“清理”。

## 5. Widget、C/D 与实施交接

- 当前 Widget HTML、resource URI、app-only 工具、IsError 与生产签名版本全部保持。
- 本轮没有新增安全可取的平台缓存/连接详情；如实记未取得。没有重复 E1、没有提示词绕过 functions.exec，没有把此项作为本机设计阻塞。
- 建议 C 分轨：C-core 包含真实本机审批闭环；C-widget 保留 OPEN。需要用户明确接受发布验收口径变化；本轮不擅自改总体 C 为 PASS。
- D 必须等补丁实现/正式签名/生产真人 Deny + Allow Once + 非执行 Revoke 与独立 Oracle 通过，确认无测试残留授权和旧服务依赖，并另获 D 授权。本轮不具备。
- 具体最小改动/顺序/字段/故障处理与真人操作见设计文档，不再积累 Widget 同类失败请求。

## 6. 归档

受限目录：
`~/Library/Application Support/CodeBridgeReleaseSnapshots/approval-availability-design-20261015T103514Z/`

含：`store-smoke.json`、`service-probe-and-regression.json`、`isolated-observations.json`、`initial-smoke-compile-error.json`、临时 main/test 源码与 SHA；设计/报告/结构化裁决副本和最终 hash 索引。目录0700，文件0600。临时数据库已删除，工作树临时 main/test 与空目录已删除；仅设计/证据文档保留。不记录 token、bearer 或凭证正文。

检索 Experience 时服务不可用，本轮继续以当前源码、实际隔离输出和用户边界为准；未依赖记忆替代证据。
