# P20-R：现有 Browser Delegate 的安全合同收敛与资格验证

日期：2026-10-16，状态更新2026-10-17。**A+B隔离工程PASS；C真实指定DeepSeek隔离资格PASS；D-a synthetic-memory PASS；D-b PARTIAL（真实冷/暖测量完成，非WITH/WITHOUT）；生产未授权、未修改。** 最新事实见[原生DeepSeek证据](../evidence/phase3-p20-deepseek-native-20261017.md)、本文7.3与[D分轨状态](../p20-phase-d-readiness-20261017.md)。用户明确允许现有models.yml绑定，历史credential事件仍OPEN；累计30/30请求、失败保留。旧A+B/C/价格/凭证停止证据按历史保留，不覆盖后来真实模型验收，不等于生产enable、真实Keychain或C-widget通过。

## 1. 决策摘要

**推荐优先推进 P20-R，而不是重新实现 P20。** 现有 `browser_executor` 已贯穿 MCP → Policy → Run → Provider → 受限 Browser callback。下一阶段最有价值的交付是使这条链具备可解释的权限终止、有限生命周期、用户可控取消和真实浏览器运行证据。

本提案仅取代 [原 P20 草案](2026-10-05-fast-execution-architecture.md) 对角色表、默认模型及 inherited budget 的下一阶段建议，不改变已冻结的 F1–F19、P21–P27 或 Provider port。不把现有代码视为 P20 已获产品发布批准。

- 保留一个角色、一份 operator-owned binding、同一个 RunManager / Policy / Approval / Journal / Browser broker。
- 不新增模型驱动 Daemon loop、TaskGraph、通用角色表、自动模型路由、父子 Run 调度器或新的 MCP 工具。
- 第一可交付范围：**单 Session、单 Project、单 BrowserSession、单 exact site、无凭证委派；一个新鲜原生 Provider 会话执行一个有限子任务**。
  资格验证先使用全新 ephemeral、未登录 profile 与非敏感受控站点；`credential_ids=[]` 不等于没有 cookies/登录权限，故不借用既有 named 身份。后续保留同一隔离 BrowserSession 运行新任务，不引入原生 resume。named 身份/已有 cookies 与 vault 属于后续独立 release scope。
- 完整复杂任务规划继续属于上层 Provider/调用者。CodeBridge 管理生命周期和权限，不接管模型推理。
- 真实 Browser 资格验证、真实人类权限与生产部署分别设门；提案当日未开展，后续隔离执行状态见文首更新，不追改当日事实。

## 2. 事实基线与成熟度

| 层 | 当前事实 | 不得推导的结论 |
|---|---|---|
| Core | schema6；Session/Run/ProviderSession；事务 Journal；幂等准入；持久 cancel；恢复时处置原执行身份并转 interrupted | Daemon 重启后原生进程无缝继续、任意 Run 自动重放 |
| 客户端 | Runtime Only 提供 Approvals、Inspector、完成收件箱；原生历史是可信 ProviderSession 只读绑定 | Runtime Inspector 已能发起或取消委派、配置模型、显示委派权限 |
| ModelPolicy | `ModelPolicy.BrowserExecutor` 单一结构；operator flags；未知 role 拒绝；角色默认 disabled | 已有通用 role table、动态模型选择、token/cost BudgetPolicy |
| 委派 | exact six-tool registry、私有 UDS、Run-owned lease、site/profile/credential 约束、终态前 callback 清理 | OS sandbox、模型不会被站点内容诱导、真正父子 Run 预算继承 |
| Provider | OMP 18.10.0 SDK/source pins；真实 native registry/dispatch；受控 DOM + 真实模型 Run 证据 | 真实 Chromium / 有效登录 / 业务 POST / 性能提升已通过 |
| 生产 | 集成版 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`；C-core、D-R PASS | P20 已启用或具备 Browser 生产资格 |
| 外部门 | C-widget BLOCKED；OS Banner、远程 CI、ACL 等有独立 OPEN 记录 | 可借 P20 名义宣布这些门通过或必须先重复它们 |

主要证据：[P20 原生验收](../evidence/phase3-p20-omp-acceptance.md)、[独立审查](../evidence/phase3-independent-review.md)、[集成生产](../evidence/phase3-integrated-production-20261016.md)。源码定位及本轮实际安全 smoke 见 [本轮证据](../evidence/phase3-p20-architecture-decision-20261016.md)。

### 2.1 真实阻塞，不是缺一个 Executor

历史 Chromium 两次现场启动失败与 Renderer CodeRange/JIT 有关；遗漏的 Aperitif Renderer 后来补齐签名，但操作者选择停止，**最终修正没有运行验收**。Keychain 曾获 Allow，不能据此将重复点击当成修复。此前授权不续用；不切换 mock_keychain、修改 ACL/TCC 或重启生产来“解锁”。

已有真实模型结果针对受控 DOM，不是 Chromium。七目标 WITH/WITHOUT 表仍未实测；115/46 历史调用数不能作为 P20 加速结论。`local/<model>` 是 Provider catalog selector，不保证本地推理或物理上游身份；网页内容可能离机。历史凭证泄露记录须在选择该 transport 前由操作员核查处置，文档不复制凭证。

原生 OMP 还有集成差异：`prepareOMPBrowser` 未显式配置 StateDir 时仅从操作员 `~/.omp/agent` 读取 model catalog/credential storage；空 HOME 不代表不使用该 transport 身份。生产 main 未传 BrowserEvidenceDir，不应承诺有基准 counters。资格测试必须记录实际 transport 来源与可观测字段，证据目录仅在隔离环境显式配置；不复制整个用户配置、Token 或 transcript，也不为 benchmark 擅自改变生产启动参数。

## 3. 推荐 ADR 提案

### R1 — ModelPolicy 只绑定角色执行合同，不授予能力

保留 `BrowserExecutorPolicy`；**没有第二个真实角色前不引入通用 table/map**。有效绑定包含 provider、精确模型 selector、thinking、browser-only、task/wall limits 和 adapter 资格。operator 显式配置，客户端仅选择已知 role；请求值缺省则由服务端填充，若提供必须精确相等，否则拒绝。接口以真实 `agent_start` Schema 的必填字段为准，不承诺省略字段一定有效。

启用角色必须显式给定 provider/model/thinking；禁用状态保留现有配置默认值以避免无关切换。不得把源码 `local/deepseek-v4.1-flash/off` 或历史 `local/deepseek-v4-flash` 当成已选定生产模型。OMP reasoning 合法，不恢复零推理门；OpenCode off-only 仍是该 adapter 的现有约束。缺失、模型下线、SDK pins 漂移、流中 identity 不符均 fail closed；不 fallback，不修改全局 Provider 配置或凭证。

ModelPolicy 与 Policy 分工：前者选择如何执行；后者决定谁可执行什么。browser-only 是独立能力集合，**不是** read-only/workspace-write/host-full 的大小排序；不可绕过 operator role enabled 或 Browser/TCC/Policy gates，也不把 Browser 能力混入文件 autonomy ceiling。

### R2 — 两层准入；角色不能借普通 Agent 的 allow 获得许可

继续调用现有 `agent_start`，不新增 MCP 表面。role-less `agent.start` 保留现有 v1 selector。browser_executor 使用 versioned v2 selector（原 project/provider/autonomy 加 role）；旧普通 allow/grant 不静默匹配新角色。已有全局/旧规则 deny 仍优先，再计算 v2 deny/allow/ask，禁止版本升级绕过 deny。

ModelPolicy enabled 不是 Policy allow。角色准入与后续 Browser 能力分别验证；Ask 使用现有 Approval，等待人类后**不自动重试**。本阶段不允许 `agent_internal` 创建 Run；不暴露 child-start。remote_ai/local_mcp 各自的 Session ownership 不变。

### R3 — 委派权限是不可扩大的快照，仍需实时验证

当前每次 callback 从 live grants 重新选等价授权；重新授予相同 selector 可能使旧 lease 再次可用。这符合 selector-authority 的一种解释，不是已证实漏洞；本提案选择更易解释的 **monotonic delegated authority**：

1. durable admission 时选择当前满足 exact site 的一个 browse GrantID；第一范围 `credential_ids=[]`，无 wildcard、Once 或 Run-bound grant 继承。
   BrowserSite 沿用冻结的 scheme/PSL-host/effective-port 分组，可能覆盖同组子域；不是 exact HTTPS origin 或网络 sandbox。UI 必须显示实际广度，不得把“exact selector”写成只授权一个 hostname。
2. 将选定授权身份、原 scope、有效期与规范化 browser binding 固定入 versioned `AuthorityDescriptor`；启动、导航、每次 callback 和 secure-fill 最终效果边界均只验证这些身份，不重新选同等新 grant。
3. Session 必须 open，Project、BrowserSession、profile、site 必须仍相符；Run running、非 cancel/terminal；原 Grant 未撤销/到期，Policy 无 deny。任何条件失效后 latch lease closed 并取消该 Run；旧 Run 不因重新授予而复活。
4. revocation 与 callback 准入使用同一 broker/持久化序列化边界；已准入且进行中的页面效果不能宣称可撤回。cancel/revoke 返回可用终态前须等待相关回调退场，结果不确定则明确报告，不自动重试。

   **取消调用栈合同：** callback 已计入 `lease.active`，不能从 validator/HTTP handler/效果回调中同步调用 `Manager.Cancel` 或等待 cleanup（它们反过来等待本 callback）。失效时仅 latch closed、发出一次 Run-owned 生命周期通知并返回拒绝；由该 Run 的生命周期路径在 callback、broker/lease 锁与 Store 事务之外持久化非等待式 cancel 请求/发停止信号，最后等待退出。合并到现有 Run 生命周期，不新增常驻 supervisor，也不为每次拒绝产生无限 goroutine。相同失效只通知一次；必须用真实 callback 并发取消回归证明无自等待/锁反转。

当前 Session-state 检查缺口是防御纵深事项：生产没有 archive/close Session 写入路径，不能称为已证实可利用漏洞。现有 caller-owned admission 检查 Session open，但 `SessionProject` / delegate live-grant 查询不检查；隔离回归应明确覆盖这条内部 callback 路径，不能顺便增加 Session 生命周期功能。

实际 schema6 对 `AuthorityDescriptor` 存在 **512-byte SQLite CHECK**。A+B 保留该上限与 Schema，以 canonical compact v2 envelope 保存固定授权身份、规范 scope、binding revision、admitted-at/deadline；展开逻辑合同另限 **4096 bytes**。超过任一上限明确 `oversized_descriptor`，不截断、不丢权限字段。旧/未知 envelope 仅用于状态识别，不能执行或扩大控制权限。指纹包括完整不可变合同；同一 key 改 scope/config 必须冲突或拒绝，不能开启新执行。初稿“4096 raw bytes 且不改 Schema”的建议由实际 SQLite 证据修正。

**幂等顺序：** 先验证 caller ownership 和 canonical caller intent，以 Session/key 查已有 Run，再为新 key 选择授权、计算 admitted-at/deadline。已有 key 从原记录恢复完整 descriptor/deadline/binding，再比对原始 task/timeout/scope/continuation 与当前适用的静态 operator binding；不可重新挑 GrantID、更新时间或延长期限。配置漂移可明确冲突/拒绝，已有状态另由只读 status 获取；原 grant 失效不允许把 replay 变成新准入。新 key 的授权选择与撤销在 Store/broker 的同一序列化边界校验并提交，重复并发准入返回持久 winner 或 conflict，不产生第二个执行。当前 prepare→Lookup 顺序须针对 role 调整；不改变 role-less 幂等语义。

第一阶段没有新 credential grant 语义；以后最多 4 个 exact credential IDs，须 pin revision、origin 和原 local_ui secret.read Grant，并在 Keychain 读取前后使用现有 Gate。不能通过 remote_human、Files 授权或网页内容获得 secret.read。

### R4 — 有限生命周期从 durable admission 起算

当前 timeout 在取得并发 semaphore 后才开始，故“120 秒”不包含排队。角色范围修正为：

- task ≤4096 bytes，operator wall ceiling ≤120 秒；请求可缩短不能延长。
- durable `run.queued` 时持久化绝对 deadline：`min(admitted_at + min(request_timeout, operator_wall_ceiling), pinned_grant_expires_at)`；无到期值的 grant 只取前项。排队、准备、执行共享剩余窗口；取队列前/后均检查，不启动已过期 Provider。
- 排队等待本身监听绝对 deadline，不能等 semaphore 释放才发现超时。保持冻结状态机：仍 queued 时到期选择 **queued→cancelled**，`error_category=deadline_before_execution`，同事务写唯一 `run.cancelled` Journal；不伪造 running，也不调用当前不合法的 queued→timeout。已 running 时仍走 running→timeout。与用户 cancel 并发按既有终态/持久 cancel 优先规则，不将正常队列到期升级为 Manager 全局失败；role-less 行为不变。
- timeout/cancel 立即停止新 dispatch，并等待已拥有进程及 callback 清理；**清理可能超出 wall deadline**，不能承诺 120 秒内必有安全终态。无法证明身份/退出则 fail closed、报告 cleanup unknown，不删除 ownership 行制造成功。
- 本阶段无 token/cost ceiling；未知 usage 为 unavailable/null，不写 0。wall limit 不是计费上限，无法限制不合作上游的最终账单；供应商侧限额由操作员控制。需要硬 token/cost cap 时先补可信 adapter usage/abort 合同，再立项。
- Daemon 重启：旧 lease 不恢复，旧 Run 依现有机制 interrupted；新鲜新 Run 才可继续浏览任务，不自动重放 click/submit。

### R5 — Provider 负责推理，Daemon 负责能力边界

保留 Provider port。Daemon 可以生成简短、确定性的 **binding/security prefix**（IDs、site、允许工具、停止条件），但不编写规划循环、不管理模型内心历史。task 是调用者提供的有界目标，网页内容不被当作提高权限的指令。

保留六个 callback：`browser_observe`、`browser_act`、`browser_navigate`、`browser_status`、`browser_stop`、`browser_auth_required`。清单与 `browserOnlyToolNames` 一致，资格测试逐项比对；不开放 browser_start、文件、shell、Computer、agent_start。OMP 新鲜 native 会话，不 resume；同一 BrowserSession 的下一任务是新 Run，不偷偷复用原生历史。

同 UID Provider 限制只是注册/发现/dispatch 边界，不是 OS sandbox；HOME/XDG 空目录不收回 OS 文件权限。不能承诺页面内任务意图安全、恶意 native 进程隔离或 process-group 无逃逸。若未来需要抵御恶意 Provider executable，单独进入 OS sandbox 阶段，不能包装为本轮已有保证。

### R6 — 用现有 Runtime Only 承载观察与取消，不启用 Computer Host

Runtime Only 保留 Approvals、Inspector、完成收件箱。P20 最小客户端增量：

- Inspector 增加角色、effective provider/model/thinking、canonical site/profile/BrowserSession、授权截止、remaining wall、终止原因；权限摘要经过 allowlist，不含 bearer/Token/绝对 Provider 原始路径。
- `run_inspect` 增加可选 `delegated_authority` allowlist：pinned `grant_id`、verb、canonical selector、原 scope/Session/Project、expiry，以及最多 100 个受影响 nonterminal role Run IDs、总数与 truncated 标记，供 Revoke **提交前**确认；只读来源是持久 descriptor/Grant，不是 Once-only approval_status。不得返回完整 AuthorityDescriptor。截断或 stale/未知范围时禁用确认并要求重新读取；控制请求仍由服务端重新验证，读响应不授予权限。
- `runtime.command` 增加只读 `model_policy_status`（configured/disabled/metadata-checked/runtime-qualified 分开）和明确的 `run_cancel`。沿用 live signed-app peer、RoleApp/CapRuntime、服务端 lookup 与 local_ui 人类操作审计；不能让客户端任意传 caller_class 伪装原发请求。
- 取消由服务端已有 Manager.Cancel 完成，不直接发 OS signal；重复取消幂等、终态不重复 Journal。取消自己拥有的本机观察范围以外 Run 的 operator 权限必须服务端明确验证，UI 隐藏按钮不构成授权。
- 同步 Go DTO、Host IPC JSON Schema、Swift Codable 与 UI，新增可选字段不破坏旧客户端只读；未知命令旧 Daemon 明确 unsupported。
- 不新增聊天窗口、通用任务编辑器、模型设置页或 Browser 登录 UI；完整 Computer App 与 Runtime Only 实例互斥保持。不得为了进入 P20 迫使开启 ComputerEngine/tap/Reporter。

**父授权的撤销面是生产门。** 当前 `approval_revoke` 仅支持 approval-bound Once，不能声称能撤销非 Once browse/secret grant。第一开发范围可在隔离夹具中验证 pin+cancel；生产启用前必须提供现有签名 IPC 内 exact GrantID 的受限撤销入口（复用 Grant/Journal，服务端验证类型/来源/作用域，不做通用任意 SQL），或批准严格短期、可取消且不能再开 Run 的等价范围。推荐前者；不将旧 Once API 静默扩大为所有 grant。凭证分阶段仍须本机专属 Gate。

### R6.1 — 最小 IPC 合同与 operator predicate（提案）

沿用 `{command,args}` / `{command,ok,detail}`；args 严格拒绝未知字段，ID 使用现有校验，所有请求仍必须通过当前 live signed-app RoleApp/CapRuntime、同 OS 用户与目标 daemon/store 身份验证。三条命令均不接受 caller_class、路径、selector 文本或 executable：

| command | args | detail / 服务端权限 |
|---|---|---|
| `model_policy_status` | `{}` | role、enabled、精确 binding、limits、配置 revision；metadata 与实际 qualification 分开。无可核验运行证据时 qualification=unknown，不自动启动 Provider/Browser 探测 |
| `run_cancel` | `{run_id}` | **仅本阶段 browser_executor Run**；服务端 lookup role/Run 所属当前 store、签名用户为该 daemon 的本机 operator 后允许跨 remote_ai/local_mcp Session 取消。返回 run_id/status/cancel_requested/cleanup_complete；不声称扩展普通 Agent 管理权限 |
| `browser_delegate_revoke` | `{run_id,grant_id}` | 仅允许撤销该 role Run 已 pin 的非 Once `browser.browse` grant；服务端核对 descriptor、GrantID、verb/selector/scope/Project/Session。禁止 secret.read 和任意无关联 grant。返回 grant_id/revoked/affected_run_ids/cleanup_complete |

非 Once grant 可能影响其他 Session/Run：确认 UI 显示完整 scope 与已知受影响委派，不能只写“停止此任务”。受影响集合从持久 descriptor 查 **所有 nonterminal Run，含 queued/preparing 而未安装 lease 的 Run**，不能只遍历 `d.delegates`。撤销、Journal 与相关 Run 的 cancel 请求在同一既有 Store 事务提交；复用/抽出事务级逻辑，不嵌套调用公开 RequestRunCancel，也不持有事务调用 Manager.Cancel。新 admission 在同一序列化边界验证 grant。提交后关闭相关 leases，再调用 Manager cancellation 清理；重复操作无重复 revoke/cancel 事件。存储或清理失败显示 failed/unknown、禁止继续 dispatch，不恢复 lease。该命令不授予新权限，未来凭证撤销不默认纳入。

Inspector 的 Cancel/Revoke 仅在真人明确操作后发这两条命令；`run_inspect` 不带控制副作用。签名及服务端 operator predicate 是安全边界，按钮不是。隔离测试必须验证未签名、RoleHarness、错误 UID/store、非 browser_executor、未 pin GrantID 与 token 误用均失败。

## 4. 一次任务的完整交互

```mermaid
sequenceDiagram
    participant U as 用户/上层调用者
    participant M as 现有 MCP 与 Policy
    participant R as RunManager/Store
    participant P as 原生 Provider
    participant B as Browser broker
    participant A as Runtime Only
    U->>M: agent_start(role=browser_executor, scope, task, key)
    M->>M: ownership + operator binding + v2 Policy + exact grants
    alt 需要授权或条件不满足
        M-->>U: approval_required / 拒绝；不启动 Provider
    else 准入
        M->>R: 固定 authority + deadline，事务 run.queued
        R-->>A: Journal / Inspector / 完成事件
        R->>R: 剩余 deadline 内排队、再校验
        R->>P: 新鲜会话 + 仅六 callback + 受限 root
        P->>B: 规范化 scope 的 callback
        B->>B: pinned grant + Session open + live lease + Policy
        B-->>P: 有界结果 / auth_required / 拒绝
        A->>R: 已验证签名用户请求取消
        R->>P: cancel owned execution
        R->>B: 关闭 lease，等待 callback 退场
        R-->>A: 事务终态 + 独立错误/不确定原因
    end
```

auth_required 不是隐式新 Run 状态：使用现有 BrowserSession 状态和有界结果，Run 终态/原因明确。不得后台轮询模型等用户授权，不承诺自动恢复已提交动作。BrowserSession 是独立资源：Run 完成不自动摧毁用户 profile；清理该 Run 的 lease/进程/root，Browser 的停止只通过原有合法拥有者路径。持有 profile 的其他 Run 不被误杀。

## 5. 可执行阶段与退出条件

| 阶段 | 修改范围 | 验收与停止条件 |
|---|---|---|
| A：休眠合同收敛 | R1–R4；v2 role selector/authority；pin、Session-open、queue-inclusive deadline；旧路径兼容 | role-less 行为不变；角色仍默认 off；无新 MCP/Schema；未知/超长 envelope fail closed；旧普通 allow 不放大；旧 deny 不丢失 |
| B：操作面闭环 | R6 Inspector/readiness/cancel/exact-grant revoke；同步 IPC/Swift | 真实签名 Runtime Only + 隔离 Daemon/store；无 ComputerEngine/tap/Reporter/Installer；状态不是浅层 health；错误不伪装空列表 |
| C：真实运行资格 | 独立专用 Chromium 包及 OMP pins/transport；无 vault、无登录、受控 single-site fixture | 新授权受控窗口；真实 Renderer 两变体、CDP/build/identity/TCC；fixture 外网隔离；原生 Run 真实 DOM/POST Oracle；失败只保留证据，不动生产 |
| D：可选凭证/性能/发布 | 本地工程已授权；synthetic-memory + controlled Provider + 签名Chromium PASS；指定DeepSeek冷/暖测量完成 | 不等于真实Keychain/账号/P27；D-b严格WITH/WITHOUT仍PARTIAL，30/30请求已满；credential事件OPEN但现有绑定已获用户明确使用批准；D-c生产另批 |

每阶段不引入 run-tree/预算继承。第二个真实角色或明确 child-run 用例出现后，才评审 Phase4。若真实 Browser 资格仍失败，先解决该故障，不以新执行器掩盖失败；签名候选不得暗中启用未验收角色。

### 5.1 回归矩阵（开发授权后的行为测试，不是本轮已通过项）

- 准入：role v2 allow/deny/ask、旧 deny、旧 allow 不匹配；跨 caller/Session/Project；未知角色与 model/thinking/provider/autonomy override；相同 key 不同 binding；禁用/下线/pins 漂移。
- 幂等：时间推进后的相同 replay、等价 regrant、原授权已撤销/到期及终态、scope/config 变化、并发相同 key；原 deadline/GrantID 不变，且最多一个 Provider 执行。
- 生命周期：真实队列占满时 deadline；过期不得启动 Provider；取消与成功并发；journal 失败；进程身份缺失；断开调用者不取消 Run；Daemon 重启旧执行 interrupted、不自动重放。
- 权限：revoke→regrant 不恢复旧 Run；Session archive + running Run；grant expiry；Policy deny；site 改变、profile 复用、额外 credential、Once/run grant、跨源 frame；callback 与 revoke 并发按准入顺序断言，不能用一个空输出冒充阻断。
- 浏览器：observe→act 的 stale ref、目标页面未提交、auth_required、timeout 后有无真实效果；独立服务端 POST 计数。Task 内提示注入不得扩大 tools/scope；不保证授权站内动作意图正确。
- 客户端：真实签名 Runtime Only 状态/取消/撤销；role-less 兼容；旧 Daemon unsupported；断连显示未知不显示成功；私有数据不入模型/日志。
- 清理：所有测试 Run 终态，无 live lease/callback/provider 子进程/temp socket；无残留测试 grant；隔离 profile 可归属。不得通过真实生产能力消耗授权证明清理。

### 5.2 证据分层

配置/线级 → 受控 browser engine → 真实原生 Provider → 真实专用 Chromium → 签名客户端 → 受控生产，每层分别标记。fixture 模拟模型不能代替真实模型，真实模型 + fake DOM 不能代替 Chromium。性能记录 matched task/site/model/thinking、总时长、callbacks、失败与人类等待；缺失字段 null。现有已通过测试复用，仅对变更/新边界重跑及必要一次集成回归。

## 6. 失败、恢复与发布边界

提案当日仅文档和 metadata-only 配置 smoke，无生产或 Provider 执行；这是历史范围，后续 C+D 隔离授权与执行见文首新证据。operator ModelPolicy 仍默认 disabled，生产未改动。任何候选都保留原 B.plist/Tunnel/共享身份、schema6 与 Files 未授权状态；不调用 Installer、不修改 D-R。生产升级需精确 manifest/SHA/签名与单独审批。

新 role selector/authority 版本不要求新表。降级时新 role 不得由旧二进制自动重启或恢复；先取消并证实无 active P20 Run/lease/未终止授权，角色配置禁用后才切回。历史记录可读不等于可执行。无法确认 grant、Provider 身份或 callback 退出则停止降级并 fail closed，不删数据制造恢复。

## 7. 原始批准建议与后续授权状态

**2026-10-16 原始建议（历史，非当前待审批项）：**整体批准 A+B 的隔离工程实施：R1–R6（含 role v2 deny 保留、pin+不可复活、含排队期限、签名取消与 exact-grant 撤销），不附带真实 Browser/Keychain/生产权限。C 的专用 Browser 实际运行及可能的系统提示、D 的凭证与生产 enable 分别另批。模型 selector/thinking 由操作员在 catalog 与 egress 风险判断后精确绑定。

**2026-10-17 后续状态：**A+B 已通过，C+D 本地工程已授权，无需再次请求本地 D 批准。真实 StepFun `step-3.7-flash` / thinking `low` 的 4 次 HTTP 200、3 个 callback（status/observe/act）、Run completed 和恰好 1 次 POST 已观察；literal trace 测试断言在独立 final DOM 前中止，故历史运行 FAIL、final DOM unknown、C PARTIAL。已纠正验收断言，未付费重跑；剩余 1/5 请求不足完整重跑，不追认 PASS。D-a synthetic-memory 凭证/身份、controlled Provider 与真实签名 Chromium PASS，仅为既有产品的资格验收，不证明真实 Keychain/login_keychain、真实账号或 P27。D-b matched comparison NOT RUN、无匹配样本预算；D-c 生产未授权。已通过的 callback 崩溃清理和两 Renderer 门不重复列为任务。C-widget 保持 BLOCKED，远程 CI、OS Banner、真人授权与额外 analyzer 限制独立；operator ModelPolicy 默认 disabled、生产不变。

### 7.1 最新指定模型裁决（2026-10-17）

上述 StepFun 和1/5余量是历史，不再是后续资格的模型或预算。用户最新授权指定 `omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions`，最多30次推理、累计USD3，计费须提前核定。固定SDK解析default thinking为medium，本轮夹具精确绑定medium；不换模型或fallback。key级GET只证明alias可见与倍率1，不能证明当前account/channel物理上游、映射和基础tariff；admin只读门仍不可达。真实DeepSeek推理0次、ledger未armed，C整体PARTIAL、指定模型资格BLOCKED、D-b BLOCKED/0samples。模拟HTTP上的原生SDK reasoning历史回放测试是基础设施合同，不是模型或性能资格。凭证工具会话暴露按potential compromise保留OPEN，未轮换或完整隔离；不通过继续原始会话来补证。详见 [指定DeepSeek资格与事件证据](../evidence/phase3-p20-deepseek-qualification-20261017.md)。

### 7.2 执行纠偏与独立凭证停止（2026-10-17，取代7.1价格门）

用户明确：物理上游、价格、倍率仅为参考，缺失记UNKNOWN；标准 `/v1/models` 和同次精确请求/响应合同足以进入真实小规模资格，不再调查admin/内部DB，不开发美元预算组件。固定DeepSeek/medium/fallback-disabled和最多30次真实请求，串行、有界tokens、保留失败证据。原价格门已取消，不作为继续工作的外部请求。

独立安全事实未被豁免：local凭证字段已进入工具记录、轮换/记录隔离未完成；先前GET200只证明last-known-functional绑定，不证明当前有效值身份。按本轮明确“有效凭证泄露风险阻止进一步使用”的条款，停止复用该绑定，不为证明风险而再次探活、读取原秘密或轮换生产凭证。需要干净的已授权测试entitlement，不是新的模型选择或价格导出。

验收只在现有native runner的evidence opt-in边界增加最多5次实际fetch、redirect拒绝、错误abort、最大2048输出、medium wire校验与无内容计时/usage。独立复审最初误读global SDK并声称`maxHttpAttempts`有效；真实503/redirect回归推翻该结论，实际固定SDK硬编码6次重试。最终以实际fetch边界和owned abort修正，保留失败及修复后证据，不采用无效参数。没有第二executor/通用role/计费引擎，未改生产。

D-b最小真实测量可先比较同一既有native链的冷/暖条件，不等于WITH/WITHOUT-delegation；后者当前脚本基线不能替代相同模型，不能通过扩大host-full权限或复制生命周期来凑比较臂。当前fixture仍为单cold，暖样本/性能均未执行。详见 [执行纠偏证据](../evidence/phase3-p20-execution-correction-20261017.md)。

### 7.3 现有绑定获批后的真实指定模型验收（2026-10-17，取代7.2执行停止）

用户明确“models.yml你用这个没事”，仅在本机Provider内存使用精确既有绑定，不再要求所有者新建key；不等于凭证事件已轮换或排除外泄。标准models发现200，私有catalog显式thinking ladder/default medium消除SDK medium→low归一差异，产品guard未放宽。三个最终Run全部通过真实DeepSeek→既有RunManager→六工具broker→签名Chromium→独立POST/DOM，同次ProviderSession/Journal/Inspector、模型可见提交、唯一action/终态和资源清理均一致，C隔离资格PASS。

累计30/30真实fetch，最终cold/warm/warm各5次；历史失败不追认。修复live验收oracle、分页、warm watermark、observer同步和三样本总超时；独立复审finding关闭，全CI/race及固定SDK wire反证通过。cold/warm terminal为12.363/14.799/12.940秒，不宣称warm更快；D-b仅描述性同模型测量，非WITH/WITHOUT。请求上限已满，不自动追加。无第二executor、计费框架或生产部署。精确证据、失败与安全边界见[真实验收](../evidence/phase3-p20-deepseek-native-20261017.md)。

### 7.4 集成发布准备裁决（2026-10-17）

在已有架构内形成精确 `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e` 本地签名候选，无新executor/Schema/角色/路由。默认disabled代码升级与role启用是不同授权：真实DeepSeek C资格不自动修改生产ModelPolicy。空authority下旧4f0a6c6→候选→旧4f0a6c6在同一个schema6 DB保留Project/Session/Journal的实际签名二进制验证通过，不外推为活跃authority降级保证。降级必须先候选侧冻结/取消/drain和精确撤销、审计保留，新旧role均off；Cancel不等于Revoke，旧v1 wildcard不能依赖新v2 deny防护。

独立复审发现并修复P27已接受短凭证未登记过滤器的真实缺陷；最长优先、单pass、缓存替换，不改凭证准入和授权。全CI/race及真实Core合成反射回归通过；现有vault不需要重建。P27 Developer ID外部Daemon/LaunchAgent与真实Keychain资格仍独立OPEN，Runtime Only也不是新的服务端OS身份或模式沙箱。D-b严格匹配优化不阻塞默认disabled候选；C-widget保持BLOCKED。完整身份、失败记录、系统门及下一步见[发布证据](../evidence/phase3-p20-release-readiness-20261017.md)、[发布恢复合同](../p20-integrated-release-plan-20261017.md)与[P27裁决](../p27-release-readiness-20261017.md)。生产未变，无额外推理。

