# 本机审批可用性：最小设计裁决

状态：**C-core工程验收PASS并收口，44a4fd5生产运行检查PASS；真人授权与C-widget分别OPEN，不重新打开已验证工程项。2026-10-16获批的五文件D-R可逆退役已实际完成并PASS，未重启服务；不包含永久删除或平台身份退役。见[工程收口](evidence/phase3-C-core-engineering-closeout-20261015.md)及[D-R执行验收](evidence/phase3-production-D-R-20261016.md)。**

2026-10-17 补充：范围合同对齐（原生 Session 档补 secret.read/cloud.upload）、审批后继续执行（browser/agent 同调用原子续行）、原生主动通知 ApprovalMonitor 与死代码清理已工程收口并经独立审查，见[体验对齐证据](evidence/phase3-approval-ux-alignment-20261017.md)。未部署生产、未新建签名候选。

日期：2026-10-15（2026-10-16补充Widget隔离修复）。初期调查基线为生产签名版本 `13fda230b1e818c25d350ba542995dca8aad3725`；当前生产仍为 `44a4fd568cd0ef524fee467b64d22794cae0b4b6`、Widget v2，未部署新候选。2026-10-16在隔离浏览器复现并修复Widget提交状态与传输不确定性问题，源码资源升为v3；原生ChatGPT未挂载的故障边界仍未证实，见[集成调查与修复](evidence/phase3-C-widget-integration-20261016.md)。初期隔离证据见[调查与验证](evidence/phase3-approval-availability-design-20261015.md)，不改写历史证据或远程Widget验收状态。

## 1. 七项决策

| 问题 | 决定 |
|---|---|
| 现有本机审批是否足够 | **修复后的签名App本机入口具备经验证的工程可用性。** 来源/Session、不可达状态、approvals-only、精确deadline和Once结束/审计均已验证；不等同于真人已授予任何权限 |
| 最少修改 | 现有 App 增加 approvals-only 启动分支和审批详情/状态；现有服务补来源约束、精确 deadline、Once 有限 TTL；在现有 runtime.command 下增窄类型状态/撤销命令，复用存储事务和 Journal |
| Once 如何结束 | 设固定 **5 分钟未使用有效期**；一次消费、用户显式撤销、到期、Daemon 重启失效、Session 不再 open 均终止再次入场；不删除记录，不执行能力来“清理” |
| 是否要 approval-only | **要。** 现有普通启动会尝试输入监测并上报 Host 状态；审批不应要求启用这些能力。只加同一个签名 App 的启动模式，不新建 App/服务 |
| 哪些现在可验证 | 签名原生AppKit、真实IPC、Policy/Grant/Journal、长时审阅和异常自动化，以及精确版本生产检查均PASS；不再要求重复生产真人点击来关闭工程项 |
| C 是否调整 | 已按用户最新口径分开：C-core工程PASS、真实人类授权OPEN、C-widget OPEN。后两项不把已完成的工程测试重新打开，也不能伪报为真人或远程Widget通过 |
| D状态 | 五文件D-R已获独立授权并完成归档、烟测和独立核验，PASS；共享key/YAML、原Tunnel、ChatGPT连接、数据库与恢复材料保留。永久删除及原广义平台退役仍未执行，须另行授权 |

不新建 Web UI、代理、Tunnel、审批数据库或授权机制；不将 approval_decide 暴露给模型；不迁移 token/grant；不新增 MCP 工具或改变 IsError。2026-10-16已授权的隔离Widget修复仅改变HTML提交生命周期与版本化资源URI，不部署生产、不改变服务端审批安全模型。

Widget客户端每个Approval在同一iframe内只提交一次；宿主globals更新不得重启正在提交或已终态的按钮。传输失败视为“结果未知，可能已提交”，不自动重试，不声称没有授权；提示用户通过现有签名App核对并撤销不需要的未消费Once。回调必须返回匹配的Approval ID及对应approved/denied状态才显示已确认结果，任意返回内容和token不进入DOM。页面重新创建不构成服务端重试保证，最终防重放/期限/Session/Scope裁决仍由服务端负责。回归命令：`node --test internal/daemon/approvalwidget.test.cjs`（Node内置测试，无新增依赖）；真实浏览器烟测与真实ChatGPT验收分开记录。

## 2. 为什么不能直接复用后宣布通过

现有 App 菜单 → `DaemonClient.decide` → 签名 App Host IPC `approval.decision` → `approvalService.decideLocal` → 原 Approval/Grant/Journal 的链条已经存在。Host IPC 核验 app role 与签名；模型没有此决定权。

但本轮隔离复现确认：

- 对 remote_ai 来源请求，现有 local_ui 决定可选择 Always。这符合当前“按决定渠道赋予更强本机权限”的实现，但不符合本轮“避免跨来源误批准”的收口要求；不能只改按钮而不改服务端来源上限。
- 本机决定没有独立的精确审批 deadline 检查，依赖最多每分钟一次的 sweep。请求后 9m50s 触发一次列表清扫，在 10m1s 本机 Allow 仍成功；它不是 Widget 协议问题。
- 新建 Once 不设置 expires_at。真实 store 在 reopen 后、以 7 天后的时间消费仍成功。pending/token 的 10 分钟 TTL 不等于已签发 Grant 的 TTL。
- `ConsumeGrant` 原子防重复，但该底层路径本身不生成 Grant 终止事件；Session archived 本身也不是底层 live predicate 的条件。后者不能直接推断所有 broker 都可绕过 Session 验证，但不能作为 Grant 失效保证。
- 审批列表失败被转换为空数组；菜单可能显示“No pending approvals”。现有摘要虽含 Session，菜单/确认框没有充分呈现它，也没有来源与实际允许范围。

因此这是一个**范围受限的审批可用性/生命周期补丁**，不是重构审批架构，也不是以未经证实的 Widget 根因为由修改协议。

## 3. approvals-only 启动合同

命令标志：`--approvals-only`。已实现并经独立授权部署；当前签名生产App以该模式运行。本轮仅只读核对，不重新启动或切换模式。

- 在 `main.swift` 解析并选择启动路径，**早于 AppDelegate/ComputerEngine/HostEnvironmentObserver/HostStateReporter 的实例化**。
- 复用同一 App、签名身份、Host socket、MenuBarController 的审批视图和 DaemonClient；普通 Computer 模式保留，不能混合 flags 后悄悄退回普通模式。
- 该模式不构造/启动 Computer engine、tap、屏幕采集、输入注入、HostStateReporter 或 Computer/credentials capability；不请求 TCC，不注册 Computer handler，不上报 computer.state。
- 仅保留审批列表、详情、刷新、Once/Deny、未使用 Once 撤销、连接状态和退出。隐藏 Installer/卸载/权限 probe/凭证/Computer 操作入口；没有后台部署动作。
- App IPC 只请求 host/runtime 所需能力；仍使用现有 app 签名验证，不增加新 role 或把进程 flag 当认证凭据。
- 退出时只关闭该模式自己的连接/视图。**不得调用普通模式 engine.handleConnectionLoss 或发送 Host reset/suspended 状态**，不得扰动另一活动 Computer host。
- 模式必须在 UI 标题明确显示。若普通 App 已运行，LaunchServices 的 `open --args` 不能被假定能切换其模式；应报告当前模式并要求受控窗口切换，不启动第二个互相争用的 host，不擅自退出旧 App。
- 不新增 login item/LaunchAgent/长驻监控框架。可用性依靠明确的 App 启动入口、启动/菜单打开时刷新和手动 Refresh；不承诺自动弹窗。需要自动启动时另行授权，不暗中配置。

### 同签名 App 的 Runtime Only 入口（候选实现，未部署）

`--runtime-only` 是独立、显式启动模式，不扩大 `--approvals-only` 合同。三种模式使用同一 App/签名/现有 IPC；flag 不构成认证边界：

| 启动参数 | 审批 UI | 只读 Runtime Inspector / Runtime status | Completion inbox / monitor | Computer / 凭证 / Installer / probes |
|---|---|---|---|---|
| 无模式 flag | 保留 | 保留 | 保留 | 保留原普通模式行为 |
| `--approvals-only` | 保留 | 无 | 无，不创建 monitor | 无 |
| `--runtime-only` | 保留 | 有 | 有 | 无 |

- `AppLaunchMode` 在任何普通 delegate、ComputerEngine、observer、tap 或 reporter 构造前解析；两个受限模式均走 `RestrictedAppDelegate`。Runtime Only 只增加既有只读 Inspector 与 CompletionMonitor，不创建新服务、不注册 Computer handlers、不上报 Host 状态，退出仅停止 completion feed/计时器并关闭自己的窗口/菜单。
- 受限模式只能搭配自身 flag 和 LaunchServices 的 `-psn_*` 参数；与另一模式、脚本化 runtime CLI、probe、permission、output、未知参数混用均 exit 2，不能落回普通 host。普通及既有 CLI 行为不变。
- 菜单/状态项明确显示 **Runtime Only (no Computer host)**；只列 Approvals、Completions、Runtime status、只读 Inspector 和 Quit。不显示 Computer、Credentials、Installer、handshake diagnostics 或权限 probe。
- CompletionMonitor 仍沿用只读签名连接和 socket/store-bound replay；不请求通知权限，无 OS 通知权限仍可读 inbox。默认 inbox 位于 `HostIPCPaths.applicationSupportDirectory`，与 socket 使用相同 HOME 解析并保留 socket hash 隔离。已有普通 HOME 下路径不变。
- 不自动切模式、不退出另一个实例、不新增 login item/LaunchAgent。已有同 bundle identity 实例时直接启动返回 exit 2；LaunchServices reopen 仅提示当前模式及先显式退出，绝不当作切换成功。

父级最终签名 UI 烟测应记录（本实现切片未执行 build/tests/App 启动）：

1. 在获准的隔离环境中核对同一正式签名 App 与 daemon，记录精确版本、签名、HOME/socket/inbox 路径；生产实例存在时最终 App 入口应按现有互斥合同拒绝，不退出生产 App 来制造条件。
2. 经明确退出隔离的旧实例后，以 `CodeBridge --runtime-only` 启动一个实例；核对状态项/菜单/reopen 文案，Approvals、只读 Inspector 与 Completions 可用，所有保护面不存在。
3. 从隔离数据核对 Inspector 的 Run/Session、Journal/native-history 显式状态；完成事件到达 inbox 后可查看完整标识和终态，断线显示 stale，重连 replay 不重复；系统 banner 未实际展示则不可宣称通过。
4. 核对该 PID 的 event tap 为 0、无 Computer HostStateReporter/host instance/Computer state 上报、无权限请求/Installer/凭证/probe 副作用；退出后 monitor/feed/窗口关闭，不调用普通 host teardown。
5. 核对混合 flags exit 2、重复启动拒绝、reopen 不改模式；单独回归 approvals-only 仍无 Inspector/Completions/monitor，普通模式不受影响。签名临时驱动调用真实 delegate 可隔离验证 UI，但不得冒充最终 App 完整入口或真人权限验收。

## 4. 人机上下文与防误批准

### 4.1 服务端权威摘要

复用现有 token-free ApprovalSummary/Session 与 Grant 投影，增加以下人机字段；不信任调用参数自报的来源、scope、selector、expiry。

| 字段 | 权威来源与 UI 要求 |
|---|---|
| approval_id、grant_id | 完整 ID 在详情中可核对；grant_id 仅在创建 Grant 后出现 |
| session_caller_class | 持久 Session 的 CallerClass（ownership 不可改）；这是会话所属角色，委托/本机专属 gate 下不冒充精确的发起者身份 |
| request_channel / decision_channel | 服务器为该请求选定的审批路由与实际决定渠道分开。remote_ai 会话不等于真人身份，也不必然等于 remote_human 路由 |
| verb / resource selector | 来自存储的原请求；确认框显示完整、可读的资源和原始 selector，不能只给摘要或短 ID；控制字符需安全呈现，不执行/解释内容 |
| Session / Project / Run | 完整 Session 为必显；Project/Run 在记录存在时附带，不编造关联 |
| deadline | 绝对 UTC/本地时间及剩余时间；pending deadline 与批准后 Grant 的使用期限必须分开 |
| allowed_scopes / effect | 服务端计算；受限菜单只提供 Once/Deny。明确“一次入场尝试，5 分钟内；不会自动执行” |
| status / observed_at | 正在加载、已获取、不可达、过期、已决定、Grant 已结束明确区分；不能用空列表代替失败 |

请求说明/Session 标题是数据，不是可信指令。不可把任意远程来源标为“已认证的某个 ChatGPT 用户/应用”，因为现有会话没有提供这种个人身份合同。token 仍不进入摘要、DOM 文本、模型、剪贴板、通知或日志。

### 4.2 权限约束

`effective authority = 原请求 verb/selector/Session ∩ 服务器请求审批策略上限 ∩ 当前 Policy/调用角色/父级 Grant 上限 ∩ 决定渠道上限`。Session 所属角色用于来源呈现和审计，不能独自覆盖服务器明确要求本机人类确认的既有 gate。

- 请求时被服务器归入 `remote_human` 的审批，即使通过 local_ui 决定也不可 Always/Project，不可获得 remote_human 禁止的 secret.read/cloud.upload。后端在覆盖渠道之前对原请求渠道和实际决定渠道分别检查；不能只隐藏按钮。
- **保留现有本机专属 gate：** `browsersecurefill.go:182-210` 明确为 secure-fill 的 secret.read 创建 local_ui 审批（callerClass 传空），即使 Session 属于 remote_ai。这是既有本机人类确认路径，不是远程 Widget 授予 secret 权限。UI 必须同时标出远程 Session 所属、local-only 审批路由、具体 credential ID 与敏感权限；绝不能将它改成 remote_human/token 决定，或仅据 Session 类型一刀切拒绝合法本机流程。生产敏感凭证操作不在本轮/拟议无能力验收中。
- 新 approvals-only 菜单对所有请求只发 Once/Deny，是更窄的人类操作面；现有 Widget 的 once/session 与正常本机明确管理流程不在此处重构。普通菜单也必须遵守原 remote_human 请求上限。
- 原请求审批路由缺失/非法、Session 查不到或数据冲突时 Allow fail closed，不把未知自动当作 local_ui。`session_caller_class=remote_ai` 与明确 local-only gate 组合本身不是数据冲突；不要根据二值 pendingChannel 猜造 local_mcp/agent_internal 的精确发起者。
- **最小存储裁决：** 新候选不再用决定渠道覆盖 `approvals.channel`，使它保留服务器在请求时选定的审批路由；`grants.channel` 仍是实际决定渠道，保持 Grant CHECK 含义。决定/Grant 事件分别记录 request_channel、session_caller_class、decision_channel。历史终态行仍可能存决定渠道，必须标记历史含义，不能反推请求来源；历史 requested journal 是独立证据。发布时 pending 全部过期、旧 approval-bound Once 全部失效，因此不回填旧记录、不为此升 schema。
- 本机 peer 签名 + 明确人类动作仍是既有 local_ui 信任边界，不声称已有 Touch ID/LAContext 强用户在场认证。新启动模式不是新认证边界。

### 4.3 点击与错误行为

确认框完整重复来源、Session、操作、资源和 Once 效果；不提供默认 Allow/回车即批准。点击后禁用同一审批按钮，等待决定结果。若 RPC 超时，刷新同一 ID 的真实状态，**不得自动重发 Allow 或重新创建请求**。重复决定只返回已终态，不再写 Grant。

列表失败显示不可达/原因；旧缓存明确过时并禁用 Allow。每次从缓存进入确认前刷新/核对请求；最终仍以服务端同一事务内的 pending/deadline/Session/来源校验为准。UI 时间只用于展示，绝不是授权校验依据。

列表缓存的30秒新鲜度不能充当真人审阅期限。打开确认框前仍读取权威状态；确认框捕获完整上下文及服务端时间，用包含系统休眠时间的连续时钟计算剩余期限，真正到期时禁用决定/撤销按钮。点击后重新获取并验证服务端状态，要求完整记录与所审阅值相同，同时检查捕获时钟和最新服务端截止时间，再最多发送一次操作。状态变化、失联或到期均明确不发送，不自动重试；不延长10分钟 pending 或300秒 Once 的服务端期限。

## 5. Once 生命周期

仅治理**Approval Service 产生、具有 approval_id 的 Once Grant**。不删除或批量撤销 Keychain/凭证录入产生的 Project Grant、Files 内存授权或其他业务授权。

### 5.1 期限与状态

- pending/token 原 10 分钟保留。每次决定（包括 local_ui）都精确检查 `now < requested_at + approvalTTL`，不依赖节流 sweep。到期在原事务终态为 expired + journal，再拒绝决定。
- 新 Once 在 Allow 时写 `expires_at = decided_at + 5 minutes`；期限由服务端常量控制，UI/模型不能传值延长。这是**使用入场窗口**，不是已启动 Browser/Computer/Agent 的运行期限。
- 到期判断复用 `expires_at > server_now`：到期瞬间及以后不再可消费，不依赖 App 在线、timer 或清扫已运行。UI 显示清楚的 Grant 截止时间。
- 一次入场事务成功后视为 consumed；后续能力启动失败也不自动退款。撤销未使用 Grant 不等于中止已经入场/运行的能力，不新增“撤销即 kill”的隐藏行为。
- 状态投影为 live / consumed / revoked / expired / invalidated。保留原批准事实；Grant 终止不把 Approval 改为 denied，也不删除记录。

```mermaid
stateDiagram-v2
    [*] --> Pending
    Pending --> Denied: 真人拒绝
    Pending --> RequestExpired: 截止或重启
    Pending --> UnusedOnce: 真人允许一次
    UnusedOnce --> Consumed: 原子入场
    UnusedOnce --> Revoked: 真人撤销
    UnusedOnce --> GrantExpired: 使用期限到达
    UnusedOnce --> Invalidated: 重启或Session不再open
```

### 5.2 撤销与审计

新增的是现有 signed-app-only `runtime.command` 的窄类型命令，不新增 Host IPC method、不复用方向相反的 approval.cancel、不把撤销混入 approval.decision。

- `approval_status`：返回 pending 摘要与 approval-bound Once 的活动/最近终态、server time、TTL 和支持安全管理的版本；不返回 token。不支持该合同的旧 Daemon，受限 App 显示不兼容，不回退到不完整列表假装可用。
- `approval_revoke`：参数只定位 grant_id + approval_id；服务端核对绑定并读取真实 Session/verb/selector/scope，不接受新的权限字段。仅签名 app + runtime capability，沿用 runtime.command 的实时 peer 签名复核。
- store 事务内读取、核对未消费/未撤销、条件更新 revoked_at，并在**同一事务**追加 `policy.grant.revoked`；审计失败整笔回滚。重复撤销返回原终态，不多写事件；已消费时明确“已使用，不能撤回已入场操作”。
- `policy.grant.consumed` 与 Once 的消费状态改变在同一 store transaction，不能在返回后补记。到期/启动失效等事件同理记录 grant_id、approval_id、Session、verb/selector、原来源、决定渠道、原因和截止/观察时间，不记录 token。
- 单一 `revoked_at` 可继续作为“不可再使用”的存储 tombstone，终止原因由现有 Journal 事件/期限解释；不新增 Grant 表/状态机框架。终态行与批准行保留。
- 目前 ConsumeGrant 自身无 Grant journal；后续必须覆盖 Browser store admission 等实际消费路径，不只在 UI revoke helper 补事件。
- 消费与撤销必须在原数据库事务中串行化。撤销先提交则消费失败；消费先提交则撤销报告 consumed，不能声称已阻止能力。仅服务级 mutex 不足以替代 store 事务。
- 新增 Grant 撤销使用专门的 guarded UPDATE，禁止读旧对象后通过通用 PutGrant upsert 写回：当前 upsert 可覆盖 revoked_at，可能复活终态。前述临时程序只证明事务回滚/提交原语，不能当作候选 revoke 已实现。签名 CLI 也能调用 runtime.command；撤销是减权操作，不把此通道声称为硬件证明的真人点击。
- 无需新常驻 sweeper：到期立即由查询/消费谓词拒绝；现有入口/状态读取及启动时补齐终止审计。App 离线时可能延后写“观察到到期”事件，事件同时保留实际 expires_at 与 observed_at，不能伪造准时事件。审计写失败不得重新开放已到期权限。

### 5.3 重启、旧 Grant、Session、回滚

- Daemon 启动继续过期 pending；同时在接受工作/ready 前事务失效所有尚未终止的 approval-bound Once（包括历史 expires_at=0）。记录原因 daemon_restart / legacy_unbounded；启动清理失败应阻断审批/能力 ready，不能仅日志后继续接受旧授权。
- 新的消费/readiness 路径拒绝历史 approval-bound Once 的空 expires_at；不得把 legacy 期限改成“从现在起重新给 5 分钟”。部署前列出受影响 ID/数量供核对，操作归下一轮发布授权。
- Session 必须仍为 open。失效谓词/原子消费核对其真实状态；若归档路径存在，与归档事务一并终止关联未用 Once，并记 Session 结束原因；本轮不新增 Session close/archive API。
- 不把 App 的短连接断开、退出或暂时不可达当作消费/全局撤销；当前 client 每次请求会关闭连接，错误绑定会让刚批准的 Grant 立即失效。App 离线后仍只能在已经明确批准的 5 分钟窗口内使用。
- 新 TTL、revoked_at 与 Journal 均可用 schema 6 存储；**本方案不要求 schema bump**。实现时必须证明所有 admission 路径使用同一终止判断，不能只修 LiveGrants 查询。
- 下一轮候选回滚前通过新服务终止候选遗留 Once，再隔离/恢复签名发行物和原 B 配置；旧 binary 本就尊重 finite expiry/revoked_at，不重新初始化 DB、不撤销无关授权。回滚后不把旧审批菜单继续宣称已安全验收；绝不为回滚恢复 grant/token。

## 6. 最小改动顺序与文件边界

| 顺序 | 现有位置 | 必须完成的内容 |
|---|---|---|
| 1 后端不变量 | internal/daemon/approvalservice.go、store.go、store_runtime.go；internal/runtime/policy_ops.go 和实际 broker admission | 精确 pending deadline；来源上限；Once TTL；原子消费/撤销/结束审计；startup/session 失效与错误传播 |
| 2 安全管理合同 | runtimecommand.go、store_runtimecommand.go、approvalipc.go/既有 Host IPC 客户端类型；schema/hostipc/v1/runtime.json、methods.json、README.md | 窄类型 approval_status/revoke；更新现有 command enum/合同；签名/role/capability/绑定校验；错误不转空列表；无新 MCP/IPC method 或 minor bump |
| 3 最小 App 模式 | desktop/macos/Sources/CodeBridgeApp/main.swift、AppDelegate.swift、MenuBarController.swift、DaemonClient.swift 和既有 PendingApproval 类型 | 真正跳过 Computer 构造/报告的 approvals-only；完整详情；Once/Deny/Revoke；可达/过时/在途 UI |
| 4 证明与发行 | 既有 Go/Swift 测试、现有签名发行脚本、受控 B 更新手册 | 新不变量回归、模式实际启动 proof、正式签名候选；下一轮获批才部署/启动生产 UI |

不修改 ComputerEngine/Runtime 的能力模型，不把 approval-only 当新的 backend role，不为本任务增加通用命令执行器或配置框架。必要的跨端 DTO 是原合同的增量；不保留第二套旧审批客户端作为兼容 shim。

## 7. 验收和授权点

### 初期调查（历史，不覆盖当前工程PASS）

真实临时 SQLite store 程序（go run）与现有服务隔离回归，覆盖当前问题和可复用事务基础；详细输出见本轮证据。它证明当前行为/原语，**不是修复后 PASS，也不是实际签名 App UI PASS**。临时源已受限归档并从工作树删除。

### 已关闭的工程项（复用有效证据，不重复制造生产测试）

1. 已覆盖精确deadline、取得事务锁后计时、原remote_human渠道防扩权和secure-fill本机专属gate；未读取真实凭证或执行填充。
2. 已覆盖Once固定300秒、不可复活、重启/Session失效、消费/revoke并发唯一终态及审计失败原子回滚。
3. 已覆盖App受限模式、不可达/过期/未知来源、完整Session/selector、重复点击/超时不重试、普通模式互斥及无Computer副作用。
4. 已使用真实签名进程/Host IPC验证身份、Runtime/TCC、MCP32/29、Widget不漂移，并完成精确候选44a4fd5生产安装检查；不是仅用verifier seam。
5. 已通过自身真实AppKit控件自动化Deny、Allow Once、Revoke、30/60/90秒审阅及610秒实际到期，独立Oracle闭环；不等同于生产真人授权，不再为工程checklist重复这些点击。

### 独立授权与人工观察（不阻塞本次工程收口）

- 44a4fd5生产更新已获批准并完成，原B/schema6/Tunnel保留；本轮无需再次部署或启动。未来代码更新须先准备签名候选并另获生产批准。
- 真实人类是否愿意授予某项受保护权限不能由夹具或Agent替代。该观察保持独立OPEN；不为收口创建新审批，不要求用户在线或反复点击。以后真实使用时按完整来源、Session、资源和期限自行作决定，不允许Agent自我批准。
- 若用户主动选择生产人工观察，再按有效的新合法Session顺序进行Deny、Allow Once后Revoke，每个原始能力请求只调用一次且不重试执行。它不是工程PASS的前置任务，不自动安排。
- 当前Files双类别未授权；只有用户实际需要广泛Files能力时才在可信Mac本机亲自授予remote_ai，local_mcp保持false。未授权是安全且如实报告的产品限制，不自动恢复。
- 历史Session/profile/Journal保留，open Session不代表Run或Grant；没有活动授权时不靠删除生产数据或执行能力消耗授权来制造“清理完成”。
- C-widget保持OPEN，不做E1或提示词绕过exec，不刷新/重建应用，不将隔离UI自动化冒充远程Widget或真人PASS。

## 8. C/D 发布口径

建议将总体目标从“唯一依靠 ChatGPT Widget 审批”调整为：

- **C-core：** 已通过的签名/MCP/Tunnel/Files + 本机安全可靠审批 + Once 生命周期闭环 + 明确远程 pending 的使用说明。
- **C-widget：** 原生宿主路由、实际缓存/资源、iframe、app-only 回调、真人 Allow/Deny、普通结果 UI；继续 OPEN，不再靠无判别力实验追赶。

已按用户本轮明确验收口径完成 **C-core工程PASS / 生产运行PASS**；真人授权、C-widget分别保留独立OPEN。缺少重复真人点击不重新打开已完成的工程测试，也不能把总体远程Widget改写PASS。

用户已明确批准[2026-10-16精确D-R方案](evidence/phase3-production-D-preflight-20261016.md)及其有限准入/恢复合同；五个旧专有启动文件已同卷移入0700受限归档，生产烟测与独立核验PASS，见[实际执行记录](evidence/phase3-production-D-R-20261016.md)。原路径五件不存在，归档SHA/inode/元数据保持，无永久删除；主B仍依赖的CodeBridgeNativeFiles凭证和YAML原路径保留，override仍absent，无服务重启/旧服务恢复。真人/C-widget仍OPEN；本次有限分轨批准不等同原广义D平台身份退役或总体远程验收完成。归档无限期保留，后续永久清理/旧服务接管均须另行授权。

## 9. 实现裁决（2026-10-15）

- 不增加 schema、MCP 工具、IPC method 或服务。`approval_status` / `approval_revoke` 使用既有 signed-app `runtime.command`；决定额外要求 runtime capability 和实时签名复核。
- 决定时间在获得数据库写事务后采样；请求来源保留，决定来源单独审计。消费在服务锁/清扫后重新取时，并计入数据库锁等待；原子终态与审计不能因等待越过截止仍放行。
- 新 Once 使用服务器固定 300 秒。所有三条消费路径、撤销、重启、Session 归档及凭证删除均覆盖终止审计。凭证删除只新增 approval-bound Once 的逐 Grant 终态，不改其他 Project grant 的既有处理。
- 历史无期限 Once 不补发期限；在候选 ready 前失效。历史非法 JSON 日志不能阻断启动清理，未知来源明确返回 unknown。新审批审计使用 JSON 编码，不拼接未转义 selector。
- `revoked_at` 为单向 tombstone；旧 smoke 中“撤销后恢复原 Grant”的路径已删除，另一个验收阶段必须通过既有请求路径取得新的真人审批，不能复活原记录。
- App 在创建普通 delegate/Computer engine/tap/reporter 前分流。受限模式只有审批与退出，无 Installer、凭证、probe 或 Computer 入口。详情完整显示服务器上下文；不可见控制字符及 Unicode 行/段分隔符转义，防止伪造来源行。回车默认取消。
- 状态不支持、加载失败、缓存过期、重复点击和 RPC 超时不转换为“无请求”，不自动重放决定。历史已终止零期限 Grant 可显示，但不能撤销/使用或恢复。
- 全量 Go `-count=1`、Swift clean suite 和 race 回归属于隔离工程证据；签名候选、真实本机 IPC/UI、旧二进制同库兼容性及生产真人验收必须单独记录。隔离 UI 自动化不等于真人或远程 Widget PASS。

初次正式候选与恢复流程见 [正式发布证据](evidence/phase3-approval-availability-release-20261015.md)；当前44a4fd5生产状态以[生产更新记录](evidence/phase3-approval-review-production-20261015.md)和[自主收口证据](evidence/phase3-C-core-engineering-closeout-20261015.md)为准。原B配置、schema6和Tunnel保留；当前Files双类别均未授权，本轮不改变。

