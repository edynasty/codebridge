# 2026-10-05 Fast Execution 架构提案（2026-10-06 修订）

状态：**DRAFT / 待评审 —— 2026-10-06 经首席架构评审修订：撤回 2026-10-05 的 Fast Execution Plane（daemon 内决策模型）；本文陈述提案设计 P20–P27。只涉及架构：不实施、不冻结、不改变 F1–F19。**

2026-10-16 状态更正：browser delegate 已有源码与部分验收证据。[P20-R 架构裁决提案](2026-10-16-p20-architecture-decision.md)取代本文对 P20 下一阶段的通用 role 表、默认模型与继承预算建议；仍是提案，不是功能实施授权。已冻结 P21–P27 契约不变；下方历史 benchmark 与门槛声明保留为历史证据。

范围：浏览器 capability 权限与委派决策归属，依据 [B15.5 延迟审计](2026-10-05-b155-omp-session-latency-audit.md)、[总体架构](../architecture.zh-CN.md) §19.1 冻结登记、[执行模型评审](2026-10-04-execution-model-review.zh-CN.md)与当前代码。schema、tool contract、observation 格式与 migration 已由下方链接的详细设计规定。“总体架构 §N”指总体架构文档。

实现细节：[2026-10-06 浏览器契约](2026-10-06-browser-contract-detailed-design.zh-CN.md)。它定义 Phase 1.6 首个切片，并优先于经真实 CDP spike 修正的 DRAFT 声明：BrowserSite 是 CodeBridge 自己的 scheme/PSL-host/port 授权分组，不是 cookie scope；保证调用方内容隔离，不保证全局无 egress 或保留旧 page。P20–P27 仍为 DRAFT。

## 1. 证据

### 1.1 B15.5 会话的时间花在哪里

| 实测（B15.5） | 数值 |
| --- | --- |
| 墙钟时间 | 15.18 h |
| 人工等待 | 未单独测量；历史 ≈495 min 余量包含未归因间隔 |
| 模型等待 | 173 min，19%；平均每轮 15.0 s，其中 TTFT 14.9 s；上下文 152K → 352K |
| 浏览器调用 | 219 次 browser-driving eval；3,057 个内部 status event；原 653/1.53 s 桶包含非浏览器工具 |
| 相邻两次浏览器动作之间的模型轮数 | 中位数 1.0 |
| 连续同意图 eval 重复 | 206/219 |

各个杠杆能收回多少：

1. **减少 round trip 仍是假设，不是实测节省。** 修正后的 B15.5 基线为 219 次浏览器调用；50–80 semantic turns 尚未验证，撤回 650 动作/节省 2.4 h 的计算。
2. **决策 latency 独立重要。** 有界委派可以降低 context/prefill 成本，无需在 daemon 放模型。A20 单独测量，不把整段 session 的模型时间归因于浏览器。
3. **人工等待不是浏览器执行。** 登录和审批中断仍显式计数。历史余量不能当作精确人工等待时长，持久身份和游标等待不能被记上虚构的节省。
4. **上下文隔离确有价值，但它是委派的性质。** 让 observation 不进入 300K 的 Main Agent 上下文，可以降低后续轮次的 TTFT。任何拥有独立上下文的委派对象都能提供这一点 —— harness subagent 或 CodeBridge agent Run —— 并不特指 daemon 内的模型。

### 1.2 仓库事实

- 浏览器 capability 只有 `browser_start` / `browser_navigate`（可选文本摘录）/ `browser_status` / `browser_stop`，只使用 CDP 的 `Target`、`Page`、`Runtime` 与 `Browser` 域（`internal/daemon/browserengine.go`、`internal/daemon/mcpbrowsertools.go`）。它没有元素级动作；B15.5 会话是通过任意 JavaScript cell 驱动浏览器的。
- 每次 `browser_start` 都新建一个 profile `<data>/browser/profiles/<bws_id>`（`browserbroker.go:103`、`browserengine.go:511-515`），且没有任何生产代码删除它：没有任何登录能跨 session 保留，而每个 session 的 cookie 却都留在磁盘上。
- gate 是审批 verb `browser.browse`，selector 为空（`approvalservice.go:54`、`mcpbrowsertools.go:103`）；浏览器的 Policy v2 selector 已延后（路线图 Phase 1.5）。
- `codebridged` 中没有任何模型客户端，也没有 Secret/Keychain 实现。

## 2. 结论

2026-10-05 草案对问题的诊断是正确的 —— Main Agent round trip、由代码负责校验、封闭的候选集合 —— 却把模型放进 daemon，去获取架构本就能通过委派 Run 获得的收益。它的 Fast Execution Plane（goal、可选 plan、步数与截止时间限制、终止状态、loop guard、生命周期事件以及 daemon 内的模型 provider）除了名字以外就是一个 agent run，却游离于 Run、ModelPolicy、BudgetPolicy、权限衰减与取消机制之外。它会把一个概率性执行者、模型凭证以及把已登录页面内容发往第三方的出口放进唯一权威（F1），并让 CodeBridge 拥有 prompting —— 而总体架构 §14 把 prompting 归于 provider。

下面的设计把草案中站得住的内核保留为**浏览器 capability 的性质**，不增加任何不属于浏览器事实的东西：

- 决策留在调用方或其委派的 Run 中，绝不在 daemon 中（P20）；
- 动作引用 observation 中的目标，并由代码复核（P21、P22）；
- 显式的受管身份消除重复登录，并由 Policy 按站点限定每个身份（P23）；
- 认证只由人完成，以通知而非轮询驱动，且绝不占据前台（P24、P25）；
- profile 凭证与页面权限请求绝不触达模型或 daemon 的 TCC 主体（P26）；
- 可复用的网站密码存放在既有的 Keychain 支撑的 Secret 服务中，由 daemon 只填入其精确 origin（P27）。

## 3. 提案设计

### 3.1 P20 —— `codebridged` 内不放决策模型；常规浏览器决策可以委派

daemon 不承载任何 LLM；每一个浏览器动作都由调用方或持有浏览器 grant 的 Run 决定。P20 并不要求常规语义步骤回到 Main Agent：

- **标准 `browser_executor` role。** 一个 ModelPolicy role（总体架构 §14），与 planner/coder/reviewer/operator 并列，经 provider harness 以普通 AgentProvider Run 运行 —— 由调用方通过 `agent_start` 启动，或作为 `agent_internal` 子 Run —— 绝不在 daemon 内运行。
- **由契约限定。** 它的上下文只有父级交给它的有界浏览器子任务（指令或简短 plan、成功条件、profile）、当前 observation 与浏览器工具 —— 没有 Main Agent 对话记录、仓库上下文或长期记忆，也不在子任务之外做规划。子任务之外的任何情况 —— 意外页面、有歧义的选择、带业务含义的判断、`auth_required` —— 都以原因和最后一个 observation 结束该 Run，由父级决定。
- **继承的控制。** grant 衰减为父级指名的 (profile, site) `browser.browse` grant 与 P27 凭证 grant（没有 shell、文件或 Computer）；wall-clock 上限从一开始就生效，token 与成本上限在 BudgetPolicy 落地后生效；与任何 Run 一样可取消；它的动作记录在它自己的 Run 下，该 Run 记录 provider 与 model。
- **模型绑定是配置。** 默认 ModelPolicy 绑定：DeepSeek v4.1 Flash，thinking off —— 用户可见、可修改的出厂默认值，绝不硬编码。prompt 与最小工具配置归 provider 所有（§14）。
- **可用时间。** 作为 Phase 3 的一个切片：它需要 Phase 3 的 run 核心、`agent_internal` 回调、ModelPolicy 的 role 表以及 Run 启动时的 role grant 上限 —— 不需要 Phase 2，也不需要 Phase 4 的 run 树或 orchestrator。在此之前，调用方用自己的 subagent 获得同样的分工；Phase 1.6 的 benchmark 用这样的 subagent 提前测量 executor 的延迟。

这是把既有编排模型应用到一个 role 上，而不是一个 plane：没有 daemon 循环，没有新的结果状态，没有新的通道。读取已登录页面内容的模型，就是 ModelPolicy 为这个 role 绑定、并按 Run 记录的模型。

### 3.2 P21 —— 引用目标的动作

- `observe` 返回有界快照：仅规范 origin 的 URL display、title、origin、dialog、可操作 target role/name/state/context，可限定到 container ref 或 literal text/role query。没有 raw HTML、默认 screenshot 或 input value。获准 frame 有标注 origin 的 scope，未授权 frame 为标注 site 的 opaque scope。具体预算与 capture isolation 见详细设计 §4。
- 每个目标带有绑定到该 observation 的 ref（文档、节点、记录下的 role 与 name）。动作只能指名 ref。任何调用方都不能提供 CSS/XPath selector、坐标或 JavaScript：在已登录 profile 的页面上下文中执行脚本，等同于读取它的 cookie 与 token。
- 导航与动作结果只在 state 与输出 Policy 允许时带 fresh observation；否则显式报告 observation_unavailable。因此很少需要单独 `observe`。
- 这是对 B15.5 复合原语（`ui_fill_and_submit(selector, …)`）的细化：绑定到 observation 的 ref 使目标集合封闭、可做新鲜度校验。
- 代价：engine 需要 CDP 的 `Accessibility`、`DOM` 与 `Input` 域；ER3 的冒烟 gate 随之扩大。

### 3.3 P22 —— 带逐动作复核的批量（F7 语义）

一次调用可以携带基于同一 observation 规划的有序批量，与 Computer 动作批量引用同一 frame 完全一致（F7，总体架构 §11.5）。每个动作执行前，daemon 立即检查：仍是同一文档；目标仍存在、enabled 且可见；role 与 accessible name 自所引用的 observation 以来未变；origin 未变且已授权；Policy。第一个失败、导航、新对话框或标签页、或 origin 变化都会终止剩余动作。机械步骤 —— 滚动到可见、聚焦、清空、输入、选择、settle —— 与有界等待（文本、目标或 URL 出现，受截止时间约束）融合在每个动作内部；任何重试都不超过其上限，也不会重新规划。结果报告每个动作的效果（已导航、打开了对话框、值已改变、无可观察变化），调用方因此能看到 no-op，而不是重复它。

草案的“每个 observation 只选一个语义动作”作为规则被否决：在普通表单上它让每个字段都付出一次 round trip —— 正是 B15.5 的模式 —— 而逐动作复核已经提供了它想换取的防陈旧安全性。

### 3.4 P23 —— 受管身份与按站点限定的权限

- **默认是临时的。** 不指定 profile 的 `browser_start` 得到一个全新 profile，在 session 结束时以及启动恢复时删除。它不跨 session 携带任何身份，并取代当前从不删除的按 session 目录。
- **只有命名的持久 profile 才是持久身份。** 用户级、daemon 拥有的 profile（“work”、“personal”、“client-x”）只能通过 CodeBridge.app 中的本地动作创建与删除；删除会移除数据目录。不存在隐式创建的持久 profile，也没有 profile 归属于某个 Project，因此一个身份可服务多个项目而无需重新登录；需要隔离的用户为此另建一个 profile。元数据（id、标签、创建时间、最近使用）存于 store；Chromium user-data 目录仍在 daemon 数据目录下，`0700`。profile 绝不读取、导入或 attach 用户的日常浏览器（F19）。
- **BrowserSession** 是某个 profile 上的一个 headless engine；现有的 `bws_` 记录增加一个 profile 引用。Chromium 的 profile 锁使每个 profile 只能有一个活动 engine；在忙碌的 profile 上再次 start 会 fail closed。
- **权限是 (profile, BrowserSite) grant。** BrowserSite v1 是 CodeBridge 自己的分组：scheme + 固定 PSL 可注册域名（含 PRIVATE 规则；IP/localhost/不可注册名称使用精确规范 host）+ effective port。它不是 cookie scope；grant 覆盖该 scheme/port 下归入分组的子域。grant 使用既有作用域；项目只在获准 site 上取得命名身份。只有临时 profile 可以接受显式批准的通配。详细规范化、start-only 权限与 once 消费见详细设计 §2。
- **请求拦截加调用方输出隔离。** 已安装拦截的 HTTP(S) Document 请求、每次 redirect 与 attached popup 经 request-stage Fetch、暂停式递归 Target attachment 检查。未授权请求在 continue 前失败并产生 approval_required；输出 gate 独立挡住所有未授权/未知文档内容。取消可能把旧文档替换为 error page。CDP 无法全面阻止非网络 commit 与 browser/background egress；不回滚、不自动 replay、不豁免 OAuth transit。见详细设计 §3 与 real-pipe 证据。
- **其他站点不进入调用方 observation。** 未授权 frame 是按 site 标注的不透明 scope，拒绝动作。第三方 cookie deny 是纵深防御，不证明已授权页面脚本无法在其他站点使用或泄露身份/数据；browser.browse 不是网络 sandbox。

### 3.5 P24 —— 仅由人完成认证，与可见登录

- 密码输入框对调用方关闭：observation 绝不包含其值，调用方向其中键入填写会被拒绝；只有 P27 secure fill 会写入它们。无论在 headless session 还是登录窗口中，daemon 都绝不读取密码值。
- 当流程需要人工登录 —— 密码填写被拒绝，或调用方声明需要登录 —— BrowserSession 进入 `auth_required`：写入 Journal，由 App 以通知呈现，绝不以窗口呈现。调用方按 Journal 游标等待（总体架构 §10），而不是用模型轮次轮询。
- 只有 `local_ui` 的 **Open Login** 停止 headless engine，并以 headed 方式打开同一 profile。`login` 期间调用方不能 observe/act/navigate；人可自由访问身份提供方。正常人工关闭窗口是 resume 信号，不证明认证成功：reap headed，经 `starting`，在 blank 以新 gate/epoch 启动 headless，再对仅在内存中的 resume location 检查 Policy 后输出。最终 site 未授权则继续挡住。force quit 或 reopen 失败则 session failed；restart 不自动开窗口。
- App 只发出请求；profile、engine 与 headed 实例都归 daemon 所有（F1、F19）。
- 在 Phase 2 接管能够触达登录窗口之前，登录需要人在 Mac 前。可见登录是人的动作，不是 agent capability，因此没有执行通道（F18）。
- 冻结后，它取代总体架构 §5.8 中延后的“为登录升级到 INTERACTIVE”——后者本来也无法让 headless 受管 profile 登录。

~~~text
caller --act--> daemon：复核 -> 执行 -> 新 observation
                  |
       需要密码，或调用方声明需要登录
                  v
   BrowserSession auth_required --> Journal + App 通知（不开窗口）
                  |   调用方按 Journal 游标等待
   人：在 CodeBridge.app 中点击 Open Login（local_ui）
                  v
   daemon 停止 headless engine，以 headed 方式打开同一 profile
   （状态 login：调用方无访问；页面权限请求被拒绝）
                  |   人完成登录并关闭窗口
                  v
   daemon 以 headless 重新打开 profile -> active -> 调用方重新 observe
~~~

### 3.6 P25 —— background 永不占据前台

background capability 绝不创建、抬升或激活窗口，也不改变最前台应用。由 agent 驱动的浏览器始终是 headless；唯一的受管浏览器窗口是人请求打开的登录窗口。通知是 background 通往人的唯一信号。冻结后，它扩展总体架构 §20 的第 15 条不变量。

### 3.7 P26 —— 凭证与数据边界

- profile 的 cookie 与存储绝不离开 daemon：没有工具返回它们；Journal 绝不记录它们、输入值或页面文本；不导入也不导出；没有调用方 JavaScript（P21）。
- 一个 (profile, site) grant，就是对该站点已登录身份的 grant。ER1 仅对命名 profile 从“按 session 的 profile”扩大为“持久的已登录身份”；缓解手段是按站点限定的 grant、持久 profile 不接受通配、屏蔽第三方 cookie、默认 `ask`、`remote_human` 仅限 `once`/`session`（总体架构 §13.2）、Client 可见性与显式删除。
- 所有受管 profile 浏览器都拒绝页面权限请求（摄像头、麦克风、屏幕捕获……），使 daemon 子进程不会成为 Computer TCC 主体（F2）。可见登录上线前，须以 spike 验证 headed 实例的 TCC 归属与启动方式。
- 本版本拒绝文件选择器与下载；`file:` 继续拒绝（F19）。
- 网站密码只以 P27 vault 条目的形式存在；daemon 绝不从页面中读出密码。

### 3.8 P27 —— 凭证 vault 与 secure fill

持久 profile 保存的是 session，而不是可复用的凭证。网站凭证属于既有的 Secret 服务（总体架构 §4、§13.5：Keychain，store 只保存引用），其唯一的去向是 browser broker。

- **条目。** 网站凭证是一个 Secret 条目：绑定到一个精确 origin（`https`、host、port）的用户名与密码，外加一个标签。它只能在 CodeBridge.app 中经显式本地录入来创建、编辑与删除。不从页面捕获任何东西：daemon 绝不读取密码值，因此人的登录绝不会被静默保存。
- **Keychain。** item 归 daemon 所有，访问限定为已签名的 `codebridged`；不能导出，`runtime.db` 中也没有副本。
- **模型看到什么。** 凭证 id、标签与 origin —— 绝不包括用户名或密码。调用方（Main Agent 或 `browser_executor`）只能在 `secure_fill` 动作中指名一个凭证 id，作用于 observation 中的用户名与密码 ref。
- **授权。** 以凭证 id 为 selector 的 `secret.read`，只能经 `local_ui` 授予（绝不经 `remote_human`，总体架构 §13.2）—— 通常在录入时以 project 作用域授予 —— 外加该 session 的 (profile, site) browse grant。
- **在最终边界注入。** 写入前，在 P22 复核之上，daemon 还要求顶层文档与目标 frame 都恰好位于该凭证的 origin 且使用 `https`，并要求目标是同一表单中的密码输入框及其用户名输入框。任何不匹配 —— 仿冒或 `http` origin、跨 origin frame、自所引用的 observation 以来发生过重定向 —— 都会拒绝且不写入任何内容。只有此时 daemon 才从 Keychain 读取 item，并经 CDP 写入页面。
- **不直接回显。** 已填写 field value 与 Secret material 不进入 observation、Journal 或 MCP 结果。全部 input value 被遮蔽，页面派生输出中的 known-secret 精确字符串被过滤。获准 origin 必然收到 secret，可以编码/反射/泄露它：不保证对该 origin 的信息流保密；细节与 partial-write 语义见详细设计 §7。

否决：模型可见的密码；捕获人键入的内容；Chromium 内置的密码管理器（对 Policy 与 Journal 不透明、没有逐次 grant、在 headless 自动化下不可靠）；按 site 匹配填写（导航权限按 site，但填写是对钓鱼最敏感的点，保持精确 origin）。残余风险：一旦填入，页面及其脚本就持有该密码，这与任何密码管理器相同；精确 origin 加 `https` 把它限定在预期站点。

### 3.9 Journal

记录事实，而不是微步骤。`browser.session.*` 增加 `auth_required`、`login` 以及回到 `active` 的转换；`browser.action` 记录一个已执行的动作（种类、所引用的 observation、origin、结果 —— 绝不记录输入值或页面文本），secure fill 只记录凭证 id 与 origin；在未授权站点被阻止的导航与其审批请求一起记录；`browser.profile.*` 记录 profile 的创建与删除。capability 事件携带 `channel = background`。

## 4. 与冻结决策的一致性

| 决策 | 影响 |
| --- | --- |
| F1 | 不变：profile、engine、headed 登录实例与全部状态都在 daemon 中；App 只请求 Open Login。删除草案中 App 侧的“visible-login launcher”。 |
| F2 | 仅在 P26 的权限请求拒绝与 headed 实例 TCC spike 成立时保持；headed 的 daemon 子进程是新情况。 |
| F5 / 总体架构 §7 | 不出现影子 Run：删除草案中带生命周期事件的 ExecutionIntent。BrowserSession（自 schema v3 起即为持久记录）与 BrowserProfile 尚不是 F5 实体 —— 待决（§8）。 |
| F7 / F8 | 浏览器批量采用 F7 的引用批量语义；没有 script 或 workflow 动作；删除草案中的“Computer adapter later”。 |
| F10 / 总体架构 §14 | prompting 仍归 provider；更快的模型以 ModelPolicy 下的 AgentProvider run 接入，绝不是由 CodeBridge 编写 prompt 的循环。 |
| F18 | 不变：没有新通道；可见登录是人的动作。 |
| F19 | 细化而非修订：专用受管 profile 默认仍按 session 创建（现在在关闭时删除），只有作为显式命名身份时才持久；由 agent 驱动的 engine 仍经 CDP pipe 以 headless 运行；拒绝 `file:`；默认 `ask`。 |
| 总体架构 §13.2 | secure fill（P27）是 `secret.read`，而 `remote_human` 永远不能授予它。 |
| 总体架构 §13.5 | 细化而非修订：网站凭证是 Keychain 中的 Secret 条目，store 只保存引用；它们唯一的去向是 browser broker 在所绑定 origin 上的 secure fill。 |

## 5. 从 2026-10-05 草案撤回的内容

| 草案元素 | 处置 | 理由 |
| --- | --- | --- |
| Fast Execution Plane、Fast Executor | 撤回 | 位于唯一权威之内、游离于 Run/ModelPolicy/BudgetPolicy 之外的 agent run；它的延迟收益由 `browser_executor` role 提供（§3.1） |
| `FastDecisionProvider`；默认 DeepSeek v4.1 Flash、thinking OFF | 移入配置 | 该模型保留为 `browser_executor` role 的默认 ModelPolicy 绑定（§3.1），按 Run 可见、可修改；绝不在 daemon 内运行 |
| `ExecutionIntent`（goal、plan、inputs、constraints、max steps） | 删除 | 只有 daemon 内循环需要它；origin 限制属于 Policy selector，而不是调用方提供的 intent |
| WHAT / WHICH / MAY；`DONE` / `BLOCKED` / `NEEDS_REASONING` / `NEEDS_HUMAN` / `AUTHENTICATION_REQUIRED` | 删除 | 归并为已有的分工（调用方决定、Policy 授权、Runtime 校验并执行），外加 `auth_required` 与 `approval_required` |
| 作为组件的 Observation Adapter、Execution Guard、Capability Executor | 删除 | 它们就是 browser broker 的 observe、校验与执行函数 |
| loop guard（振荡、重复 WAIT、惰性目标撤除……） | 删除 | daemon 内没有循环；逐动作效果让任何调用方都能识别 no-op |
| 由代码检测付款、不可逆删除、授权同意 | 作为安全声明被否决 | 在任意页面上无法由代码判定；边界是 (profile, site) grant 与人工审批者 |
| 每个 observation 只选一个语义动作 | 由 P22 取代 | §3.3 |
| profile 归属于 Project | 由 P23 取代 | 身份要么是临时的，要么是用户级命名 profile；权限是 (profile, site) grant（§3.4） |
| 以 Keychain secure fill 网站凭证 | 保留为 P27 | 去掉 Fast Executor：由 daemon 从 Secret 服务按精确 origin 填写（§3.8） |
| `fast_execution.*`、`fast_action.*`、`credential.used`、调试 trace | 删除 | §3.9 |
| `browser_execute(intent)` | 删除 | 它是 plane 的入口 |
| “Interactive Computer 不应抬升窗口” | 移除 | Computer 不在范围内；F7 不变 |

Jev/Laya 一类系统贡献的思路已作为浏览器 capability 的规则保留下来（封闭候选集合、类型化动作、由代码负责校验）。CodeBridge 不依赖它们，也不依赖 Stagehand 或任何 workflow DSL。

## 6. 延后项及触发条件

| 项目 | 触发条件与现已确定的约束 |
| --- | --- |
| daemon 内决策模型 | 在已交付的 P21–P22 契约上运行 B15.5 形态的 benchmark，表明常规浏览器步骤上的 Main Agent 等待仍主导模型时间，**并且** `browser_executor` role（§3.1）无法达到目标。届时按总体架构 §14 设计为 AgentProvider run，而不是一个 plane。 |
| 从登录窗口录入 vault；一次性验证码与 passkey | 录入成本被实测为真实负担。保存人的登录需要逐次显式同意，且是 daemon 唯一会读取键入值的路径；TOTP 种子与 passkey 会把第二因素交给 agent，因此 MFA 仍由人完成（`auth_required`）。 |
| 受管浏览器内的视觉（截图 + 坐标）动作 | 某个必需站点没有可用的 accessibility 目标（canvas 应用）。像 F7 一样引用帧；使用注入页面的 CDP 输入，绝不使用 OS 输入。 |
| 文件上传与下载 | 有具体任务需要。上传是对精确路径的 `filesystem.read`；下载只有在显式要求时才成为 artifact。 |

## 7. 冻结门槛

P20 的“不放模型”规则由既有规则（F1、总体架构 §14）推出，不需要新证据。它的 `browser_executor` role 与默认绑定，以及 P21–P27，只在以下条件满足后冻结：

1. 在已实现契约上运行 B15.5 形态 benchmark，预先定义 turns/actions/observations，记录 latency、stale/wrong-target、human wait 和 login continuity；50–80 是目标，不是从 650 缩减的实测结果。外部 caller worker 单独测量，不实现 Phase 3。最初 [A20 诊断](../evidence/phase1.6-a20-benchmark.md) 为 INCONCLUSIVE；随后[匹配实测](../evidence/phase1.6-a20-matched-result.md) 因 contenteditable input 不可执行、仅完成 2/7 matched leaf 而 FAIL。P21–P27 尚未冻结；benchmark pass 不修复/重设计契约；
2. 一个 spike，证明 headed 实例的 TCC 归属以及页面权限请求被拒绝（F2）；
3. 实测负路径：陈旧 ref、批量中途 origin 变化、密码填写被拒绝、`login` 期间的动作、忙碌 profile 上的第二个 engine、background 工作不抬升任何窗口、重定向或弹出窗口指向未授权站点、未授权 frame 被挡住、持久 profile 上的通配 grant 被拒绝、secure fill 在仿冒、`http`、跨 origin frame 或重定向后的 origin 上被拒绝且不写入任何内容，以及已填写的值不出现在 observation、Journal 与 MCP 结果中。

## 8. 待决问题

详细设计已解决 observation scope/bound、frame/ref 语义、首版 action set 与 batch limit、auth_required signal，并否决 OAuth transit 豁免。剩余待决：

1. 受支持 Chromium build 范围与更新/重新资格验证策略；完整拦截/输出 gate 覆盖尚未证明。
2. headed daemon-child TCC/permission 行为与 signed Keychain access；上线前需 spike，不以削弱 F2 的 fallback 代替。
3. BrowserSession 与 BrowserProfile 是否加入 F5 实体列表。
4. `browser_executor` 默认值：budget ceiling 与 provider/model binding 首次使用确认。
5. 对高价值凭证的可选 Touch ID/user presence；基线为显式 local grant，不强制 background prompt。

## 9. 本轮不做

不实施、不迁移 store、不改变 MCP 接口面、不改变 Tunnel 或远程 E2E、不改变 Computer/TCC/HUMAN_HOLD、不依赖 Jev/Laya/Stagehand、不 push。
