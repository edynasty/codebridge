# Phase 1.6 浏览器契约 —— 详细设计（2026-10-06）

状态：**P21–P27 已实现契约 / 架构 FROZEN（2026-10-11）。P26 验收 PARTIAL；外部发布门槛 OPEN。** [总体架构 §5.9](../architecture.zh-CN.md)、[P20–P27 提案](2026-10-05-fast-execution-architecture.zh-CN.md)。本文为已实现浏览器契约的权威；F1–F19 不变。契约冻结不等于生产发布就绪；P20/browser_executor 不在本切片范围。[English](2026-10-06-browser-contract-detailed-design.md)。

## 1. 交付范围与权威

Phase 1.6 的首个完整切片是浏览器 capability，而不是决策循环：observation → 调用方选择类型化批量 → 代码校验 → 效果与有界 observation。按此顺序实现：支持事件的 pipe 与输出 gate；BrowserSite/Policy 与 profile 生命周期；observation/ref/action；本地凭证录入与 secure fill；人工登录交接。不得在 Policy/输出 gate 不完整时暴露持久 profile。下文每个阶段都有具体契约，不是占位 API。

只有 `codebridged` 拥有 engine、profile 文件、target 映射、Policy 决策、secret 与 Journal 事务。CodeBridge.app 请求本地 profile/凭证操作与 Open Login。调用方负责业务含义与规划。`browser_executor` 仍是 daemon 外的 AgentProvider/Run role；DeepSeek v4.1 Flash + thinking OFF 仍是可编辑的 ModelPolicy 配置，不是本切片的依赖。不增加 provider 家族、Run、执行通道或 Fast Execution Plane。

仓库事实：pipe reader 丢弃事件（`internal/daemon/browserengine.go:217–241`），`Navigate` 轮询就绪并返回标题（`403–432`）；`NewPage` 在创建后才 attach（`375–401`）。broker 只在 start 时 gate，接收 browser id 时不检查 principal，且从不删除 profile（`internal/daemon/browserbroker.go:72–253`）。四个 MCP 工具没有 observe/act 契约（`internal/daemon/mcpbrowsertools.go`）。store 当前为 v3，状态为 `starting | active | closed | failed`（`internal/runtime/entities.go:128–160`、`browser_ops.go`、`schema/store/v3/schema.sql`）。Policy 按 selector 精确匹配，尚未正确实现 project/always 匹配（`internal/runtime/policy_ops.go:363–425`）。SecretStore 是文档中的内部 port，并非已实现的 Keychain 服务。这些是迁移义务，不是已交付能力。

性能基线：[B15.5 修正](2026-10-05-b155-omp-session-latency-audit.md) 为浏览器工作流中的 219 次 eval 和 3,057 个内部 status event，不是 653 次 UI 调用；[逐目标重建](../evidence/phase1.6-a20-original-objectives.json) 区分 201 个携带 browser event 的轮次和 18 次无 event 的 eval。平均 TTFT 约 14.9 s；历史墙钟余量并非单独测量的人工等待。50–80 目标尚未验证。最初 [A20 诊断](../evidence/phase1.6-a20-benchmark.md) 为 INCONCLUSIVE；随后[匹配实测](../evidence/phase1.6-a20-matched-result.md) 因必要 contenteditable input 不可执行、仅完成 2/7 leaf 而 FAIL。不冻结或重设计契约。

修复后检查点：`893fbb7` 恢复普通 contenteditable/custom-trigger 能力。[未改变预注册工作负载的最终复测](../evidence/phase1.6-a20-final-result.md) 完成 7/7 matched 目标，45 个 caller turns / 45 次 browser calls，对照历史 115 次 eval；但 A20 仍 **FAIL / NOT_READY_TO_FREEZE**：输入的 contenteditable 内容出现在 `text_excerpt`，违反 §4 输出排除规则。本测量任务仅记录缺陷，不修复、不放宽排除规则；Phase 1.6 仍 NOT_FROZEN。

当前冻结检查点：[输出边界修复后 matched A20](../evidence/phase1.6-p21-boundary-final-result.md) **PASS / FREEZE**，在独立 P21 输出修复 `0466555` 后测量 `fb7dc1c`。七目标预注册工作负载未改变：7/7、46 caller turns / 46 browser calls 对照历史 115 eval，editable 内容暴露与 wrong-target effects 为 0。P24/P25 正确性 CLOSED、P26 验收 PARTIAL；生产 Keychain OPEN / RELEASE、TCC/Local Network/prompt 分类 OPEN。上面的旧结论为保留的历史检查点，不是当前状态。

## 2. BrowserSite v1 与 Policy selector

**BrowserSite 是 CodeBridge 的授权分组，不是 cookie scope、origin 或网络沙箱。** 规范 key 为 `(scheme, authority_host, effective_port)`，序列化为 `scheme://authority_host:port`（IPv6 加方括号）。这显式细化 d644946 的 DRAFT scheme/domain 分组，保留端口。grant 覆盖该 scheme/port 下归入 `authority_host` 的全部子域，而不只是输入 host。审批 UI 必须呈现这个范围。这个范围是真实的：PSL 未按租户拆分的 identity provider 或 SaaS registrable domain 是一个 BrowserSite，grant 会覆盖其下所有服务与租户。v1 没有更窄的 host selector；未来的 exact-host selector 是增量的 selector version，不改变 v1 grant。

请求与 grant 使用同一规范化算法：

1. 按兼容浏览器的 URL 语义解析绝对 URL；拒绝 URL 中的凭证、错误 authority、非法端口与有歧义的数字 host。只有 `http`、`https` 能取得 BrowserSite 权限。绝不按字符串包含或后缀猜测匹配。
2. scheme 小写；DNS host 使用 IDNA ASCII 规范形式（`golang.org/x/net/idna`）、小写并去掉一个根域末尾点；拒绝非法/空 label。与 Chromium 解析得到的已提交 origin 交叉检查；不一致则 fail closed。
3. IP 字面量使用 `net/netip` 的精确规范地址（无 zone id）；单 label 名称、`localhost`、`*.localhost` 与没有可注册域名的名称使用精确规范 host。
4. 其他 host 使用**固定版本、包含 PRIVATE 规则的 Public Suffix List**（`golang.org/x/net/publicsuffix`）计算 eTLD+1。`a.example.co.uk` → `example.co.uk`；`alice.github.io` 与 `bob.github.io` 保持独立。不可注册的 public suffix 是精确 host 分组，不是该 suffix 下的通配。
5. effective port 为显式端口，或 `80`/`443`；默认端口也保留。`http` 不等于 `https`；`https://example.com:443` 不等于 `https://example.com:8443`。

selector 为规范紧凑 JSON，只有以下 key，并保持顺序：

```json
{"v":1,"profile_id":"bpr_example","site":"https://example.com:443"}
```

`site:"*"` 只允许用于经显式批准的临时 profile；命名 profile 没有通配或默认身份。start 不带目的地时使用 `site:null`：它只授权在内部 `about:blank` 上分配一个 profile engine，**不授权浏览任何站点**。选择命名 profile 本身需要批准；临时 id 在启动前的 pending request 中分配，使审批指向稳定资源。selector 不含路径或可变 label。命名 profile grant 可以是 `once | session | project | always`；remote_human 仍只允许 once/session，绝不能授予 secret.read。`project` 要求非空且匹配的 Project；`always` 仅限本地，仍受 principal/role ceiling 限制。临时 grant 不得超出其 browser session 生命周期。

Start approval 返回已分配的 ephemeral profile_id；重试 browser_start 时带该 id，不重新分配。只有同 principal/Session 在批准后可使用该 pending resource；过期/取消删除 staged metadata，不启动 Chrome。named profile 已在本地存在。这避免每次重试产生无法匹配的新 selector。

`once` 指一次准入的 API 调用（一次导航、observation 或批量），不是一个 engine 生命周期或一个动作。每个所需 grant 在 operation 准入事务中只保留/消费一次；reservation 仅对该 operation 有效，到其 deadline 为止，不能被后续后台 timer 使用。每个动作与每个暂停的 Document 请求都重新检查 deny、撤销、过期与父级 ceiling。准入后或 dispatch 不确定时不退款。只读 status 与 owner stop 不需要 browse grant。批量可以引用多个 origin 的目标，但需要它们的 frame site 与当前顶层 site 的 browse 权限。新的 redirect 目的地不被准入覆盖：请求失败并针对该 pair 询问，绝不扩张旧 reservation。session grant 与 once 不同，可以在 active session 中覆盖后续页面发起的请求。deny 优先；缺少权限则 ask；无法求值 Policy 则 deny。

把 PSL/IDNA 行为固定为 selector version 1，在 policy 元数据中记录 dataset revision。未来 dataset 更新若改变分组，则使受影响 grant 失效并要求本地重新批准；绝不静默扩张已有 grant。Cookie 的 Domain/Path/Secure/SameSite/partitioning 规则与此不同。拒绝第三方 cookie 是纵深防御，不能证明页面无法把凭证、token 或数据发往其他站点。

## 3. 导航隔离：保证与限制

**保证：**未授权文档的页面派生内容、目标、标题、完整 URL 或 dialog 文本绝不返回调用方。对于已安装拦截的 HTTP(S) Document 请求，在 request-stage 继续请求之前拒绝未授权目的地。这不是保留旧文档、回滚、全局无 egress、或隔离已授权 origin 中恶意脚本的承诺。

当前 engine 无法保证拦截或调用方隔离。`Page.frameNavigated`、`Network.requestWillBeSent`、导航后 URL 检查与 `Page.stopLoading` 是通知/清理，不是请求前授权。最小新机制是 **Fetch 请求暂停 + 暂停式 target attach + 独立 broker 输出 gate**。不增加代理或第二个浏览器 runtime。

### 3.1 Pipe 初始化与事件控制

所有 NUL 分隔写入经一个 writer 串行化；response 仍按 command id 路由。event 按 flattened CDP session id 路由到有序控制队列。reader 不等待需要自身交付的 command；拦截不得排在调用方的 readiness wait 后面。队列有界；溢出、错误的 policy-critical event、detach、pipe 丢失或控制暂停超过 control-pause limit（初始 2 s，§12）未解决时，关闭对应 engine，把 session 标记 failed。未知 target 进入隔离，不乐观准入。

暴露任何 page 前：在 browser 层启用 `Target.setAutoAttach(autoAttach=true, waitForDebuggerOnStart=true, flatten=true)`；只创建 `about:blank`。每个 attach 的 page/iframe 在 `Runtime.runIfWaitingForDebugger` 前配置：`Page.enable`、`Network.enable`、`Network.setBypassServiceWorker(bypass=true)`、`Network.setCacheDisabled(cacheDisabled=true)`，以及 `Fetch.enable`，参数 `patterns:[{urlPattern:"*",resourceType:"Document",requestStage:"Request"}]`、`handleAuthRequests:true`。恢复后代前安装递归 auto-attach；必须显式处理受支持 build 的 tab-container target 拓扑。启用 DOM/Accessibility 收集，启用 Page lifecycle/dialog event 进行失效管理。headed/headless 均拒绝 download/file chooser 与页面权限。background 模式没有 `Target.activateTarget`。

收集 executionContextCreated 前启用 `Runtime.enable`；以 `Page.createIsolatedWorld` 创建 broker 拥有的 isolated world，不授予 universal access。使用 `Browser.setDownloadBehavior(behavior:"deny")`、`Page.setInterceptFileChooserDialog(enabled:true)`，拒绝/处理 chooser event 而不选文件。Page lifecycle 使用 `Page.setLifecycleEventsEnabled(enabled:true)`；permission-denial 设置必须在受支持 browser 的两种 launch mode 下实测，不能从 command 成功推导。未知非 page/iframe target type 不成为 caller surface；worker traffic 不在本切片 Document authority 保证内。worker target（dedicated、shared、service）attach 后立即 resume，不设 Fetch rule、无 caller surface；让其保持暂停会挂起已授权页面，且不增加任何 Document 保证。

每次 engine launch（headless 或 headed）先依据 profile 记录的合格 build 范围（§8）校验 browser bundle 的 code-signing identity 与 `Browser.getVersion` product/protocol。未合格或已变化的 build 在任何 page 存在前以 unavailable/interception_unavailable fail closed。因此自动更新的安装可能使 profile 在重新资格验证前不可用；绝不静默运行未合格 build。

收到 `Fetch.requestPaused`，从实际 request URL 计算 BrowserSite，绑定 frame/target/operation，重新求值 Policy，只有获准才 continue。每个 redirect 都重新检查；不从 initiator 或之前的 `redirectedRequestId` 继承权限。缺少权限时立即用 `Fetch.failRequest(BlockedByClient)` 使请求失败；持久创建/去重审批，在下一个调用方边界返回 approval_required。绝不为等待人工审批而保持网络请求暂停。未知 frame/不支持 scheme 拒绝，不 continue。HTTP auth challenge 使用 `Fetch.continueWithAuth(CancelAuth)` 并进入 auth_required；不向 Basic/Proxy auth 发送 vault 凭证。

### 3.2 Popup、frame 与非网络路径

Popup target 初始被隔离并暂停；恢复之前先安装拦截。任何 popup 都终止原批量，即使目的地已授权。已获准 popup 得到新的不透明 `page_id`，绝非 CDP id；不隐式切换。未获准 popup 在使请求失败后关闭。同进程 frame 使用父级 Fetch；OOPIF 需要自己的 attached session。未知或未授权 frame 是按 site 标注的不透明项，没有后代文本或可操作 ref。

Fetch 不是通用导航节流器。`about:blank`、`srcdoc`、`data:`、`blob:`、同文档导航、BFCache 恢复、prerender activation 与已运行 worker，无论是否触发 request event，都需要输出 gate。首版 typed surface 拒绝调用方 data/blob 导航；F19 scheme allowlist 是外层上限，不要求实现每种 scheme。内部 blank 无身份；继承 origin 的 blank/srcdoc 只有其解析后的 security origin 与 creator 均获准后才可观察。sandboxed/opaque origin 没有目标。始终拒绝 `file:` 与外部协议启动。支持时禁用 speculation/prerender；意外 activation 在 origin/generation 明确前被隔离。每个 attached frame 都使用 service-worker bypass/cache disabling，但这不构成完整 egress firewall。

返回任何 observation/元数据前，broker 再次检查 principal、state、engine epoch、当前 frame tree 与已提交 security origin。capture 期间发生变化则丢弃快照。未经授权/未知 commit 使全部 ref 失效、挡住内容并关闭对应 page（映射不可信则关闭 engine）。只返回被挡住的 BrowserSite 与清洗后的 error，不返回 Chrome error-page 标题。缓冲的 lifecycle event 与 `TargetInfo.title/url` 不直接进入 MCP/Journal。即使拦截测试通过，输出 gate 仍是必需的。

通过 `Runtime.evaluate.uniqueContextId`（或解析到该 context 的对象），将每个 collector/guard 绑定到 `Runtime.executionContextCreated.context.uniqueId`。在同一次 capture 中获取 payload 与 location/security-origin 证据，再与 `Page.Frame.securityOrigin`、`urlFragment`/`unreachableUrl` 分类及未变的 frame epoch 比较。不得在单独 origin 检查后进行 default-context evaluate。`document.open`/context clear 即使不产生新 loader id 也使快照失效。CORS preflight、browser 发起/后台 load，以及非 Document 的 fetch/beacon/WebSocket/worker 流量，不在本 Document 拦截保证内；授权页面就信任其脚本的 egress。这是有意限定：对所有资源实施 Fetch 站点规则会破坏普通 CDN 页面，且仍不是完整 firewall。网络隔离需要另行设计的 sandbox，而不是夸大的 browser.browse 承诺。

### 3.3 OAuth/SSO 与证据

没有 transit 豁免：身份提供方 site 即使只重定向，也需要同样的 grant。302/303/307/308 chain 按实际 Document 请求逐一检查，包括 POST 目的地。被挡住的 chain 已经执行早先获准请求；那些副作用无法撤销。daemon 不重放 POST、consent、OAuth code 或 callback URL。批准后调用方取得新状态，显式重新启动安全入口流程；code/nonce 已过期或需要交互时，auth_required → 人工登录。批准不自动恢复已经失败的请求。

人工登录刻意分离：login 期间人可以不受 agent site grant 限制访问身份提供方；调用方内容访问全部关闭。回到 headless 时先加载内部 blank；任何 resume URL 都检查 Policy，最终 site 未授权则继续挡住。含 OAuth code/state/fragment 的 URL 仅在内存中，不写入 Journal，也不作为 error 回显。

[实测 pipe spike](../evidence/browser-navigation-design-spike-20261006.json)：Chrome/154.0.8037.98、protocol 1.3、临时 profile 与 loopback fixture。无 gate 的 302→307 返回 DENIED_SENTINEL。Fetch Document Request pause 阻止末次 redirect 与 window.open popup；被拒绝 endpoint 收到 **零请求**。直接拦截后变成 `chrome-error://chromewebdata/`，证伪“页面停留原处”。它只证明这些 fixture 路径，不证明真实 OAuth、OOPIF、worker 或所有 build。受支持 build 覆盖是发布 gate（§12），不是已通过声明。

独立 form-POST fixture 向已获准入口发送 17-byte synthetic body，入口返回 307 指向未授权 host。下一次 Document pause 带 redirectedRequestId，并被拒绝；拒绝 endpoint 再次收到零请求。这验证保留 POST 的 redirect 拒绝，不是真实 OAuth 账号或 replay 实现。

协议一手资料：[Fetch requestPaused/enable](https://chromedevtools.github.io/devtools-protocol/tot/Fetch/)、[Target autoAttach 定义](https://raw.githubusercontent.com/ChromeDevTools/devtools-protocol/master/json/browser_protocol.json)、[CDP 支持限制](https://chromedevtools.github.io/devtools-protocol/)。redirect 是新的 paused request；auto-attachment 本身不是全局网络 firewall。

## 4. Observation 与 ref 契约

以下 version 1 wire shape 使用 TypeScript 表达；判别 union 封闭，拒绝全部未知字段，`?` 表示可选。时间均为整数毫秒；公开 id 为不透明字符串。selector、JavaScript、CDP id、Keychain reference 或 profile path 均不公开。

```ts
type BrowserSite = string; // canonical §2 key, never a page-provided label
type Scope = {kind:"page"} | {kind:"container", ref:string}
  | {kind:"query", role?:string, text?:string}; // literal substring, no regex
interface ObserveRequest {
  browser_session_id:string; page_id:string; scope:Scope;
  max_targets?:number; max_bytes?:number;
}
interface Observation {
  v:1; observation_id:string; browser_session_id:string; page_id:string;
  engine_epoch:number; document_epoch:number; captured_at_ms:number;
  origin:string; site:BrowserSite; url_display:string; title:string;
  scopes:Array<{frame_ref:string, origin?:string, blocked_site?:BrowserSite}>;
  targets:Array<{ref:string, frame_ref:string, role:string, name:string,
    context:string, enabled:boolean, visible:boolean, editable:boolean,
    checked?:boolean, selected?:boolean, input_kind?:string,
    allowed_actions:Action["kind"][], options?:Array<{ref:string, label:string}>}>;
  text_excerpt:string; dialog?:{ref:string, kind:"alert"|"confirm"|"prompt", message:string};
  truncated:boolean; omissions:string[]; // limits/opaque frames/unsupported controls
}
```

初始 daemon 默认值（可调，§12）：80 targets、序列化 observation 总量 16 KiB；调用方可降低 max_targets（≥1）与 max_bytes（≥1024），不得超过 daemon 配置上限。excerpt ≤4096 UTF-8 bytes，name ≤160、context ≤256；只在 UTF-8 边界截断，为满足总量限制丢弃末尾整项。dialog 文本共享同一预算。query text ≤256 bytes；必须有 role 或 text。v1 无 pagination token：发生 truncated 时以 query/container 缩小范围。scope ref 同样绑定 observation；失败返回 stale_ref，绝不 fallback 到全页。

按获准 frame 收集 DOM-backed AX target 与有界 visible-text excerpt。隐藏/disabled target 无动作资格，但允许只报告状态；option 属于已观察的 native select，不是任意页面字符串。open shadow root 参与；closed root 中的 AX node 只有能解析并复核具体 DOM node 才支持，否则 omissions 标注 unsupported。canvas/custom control 无可解析 target 则 unsupported_surface，不 fallback 到坐标。已获准跨 origin frame 有独立 origin/frame scope；未授权/opaque frame 无后代。没有原始 HTML、截图、input value、contenteditable 内容、cookie/storage/network body 或 password value。密码**元素元数据**可以有 ref，用于 secure_fill；没有 value 或普通 fill action。页面派生字符串是不可信数据，不是工具指令。

普通 `fill` 资格来自真实 native editability 或 DOM `isContentEditable`，不由 textbox role 单独推断。支持显式 editing host 及继承 editability 的可访问 textbox target；disabled/read-only/inert 或隐藏 control 仍不可操作，native password 仍必须使用 `secure_fill`。可见且 enabled 的 custom combobox trigger 与已观察的 custom `option` node 使用精确 ref 的 `click`；native `<option>` 仍只能通过所属 native select 选择。打开 custom popup 后必须重新 observation，才能选择新出现的 option；不构造 hidden-select 抽象、不猜 option index、不执行框架专用 handler。

输出捕获在收集 DOM 文本前排除 input/textarea、editing host 祖先链（包括继承与 plaintext-only 内容）及 textbox 内容子树。同一基于来源的排除规则适用于 excerpt、DOM 派生的 accessible name/context 与 native option label；独立的非编辑标签和业务结果仍可读取，即使其文本与输入相同。只读 observation probe/excerpt 在 broker-owned isolated world 中执行，不修改页面、不进入子 frame 文档；遍历工作与文本均有界，无法确定安全来源时 fail closed。显式 observation 与 Result 内嵌 observation 共享此捕获路径。

每个 page/principal 仅保留一个 live observation，内存按 idle TTL 保留（初始默认 120 s，§12）；新 observation 替换旧的。时长只约束内存，不证明新鲜度：stale-state 保证来自 generation 与逐动作 identity check（§6）。B15.5 模型 turn 的 p90 为 28.9 s、最大 73 s，30 s TTL 会让相当比例的普通决策过期。TTL 在准入时检查；已准入 operation 在自身 deadline 前保留其引用的 ref。**browser_act 准入即消费其引用的 observation；browser_act 或 browser_navigate 准入使该 page 所有 live observation 失效；**只有返回的 Result observation 成为 live。收到 observation_unavailable 或任何没有 Result observation 的已准入调用后，调用方必须重新 browser_observe，因此无法针对仍匹配的 ref replay 同一 batch。preflight refusal 不是准入，observation 保持 live。ref 是随机 128-bit handle，内部映射为 `(principal, Session, optional Run, bws, page, engine_epoch, frame, document_epoch, loader/context identity, backendNodeId, role, name, input_kind, form owner, eligibility)`。绝不搜索相似元素来解析旧 ref。engine 更换、detach、origin/document 变化、auth/login/terminal 转换、policy 撤销或过期均使其失效。scoping 可以引用仍有效 observation；产生 scoped observation 后旧 observation 失效。

## 5. Typed action、批量与结果

保留 browser_start/navigate/status/stop 名称；增加 browser_observe、browser_act 与 browser_auth_required。`browser_navigate` 接收 `(browser_session_id,page_id,url,deadline_ms?)`，返回与 act 相同的 Result envelope；删除旧 read_text/text_excerpt 绕过路径。所有调用在接触 engine 前解析经认证的 principal 与持久 Session/Run 绑定。id 不是 authority；browser_start 接收 session_id、可选 profile_id，仅在 §2 start 权限下于 blank 分配 engine。模型调用方不能创建/删除持久 profile、管理 secret 或打开可见窗口。

principal 为 `(host uid, authenticated ingress identity, caller class)`，由 daemon 分配；绝不是请求字段或 external-conversation hint。当前按 class 的 MCP server 本身不能证明 conversation identity：同一已认证 tunnel identity 下的全部客户端共享 principal。没有独立认证绑定时不声称跨 conversation 隔离。Run callback 使用 daemon 绑定的 Run 与衰减后的父级 principal，而非调用方提交的 run_id。显式 Session 必须符合该绑定；local_ui 可以管理资源，但不会把猜到的 browser id 变为模型 grant。

Start 请求：`{session_id, profile_id?}`；start 结果：`{v:1,browser_session_id,profile_id,state,page_ids,journal_cursor,error?,approval?}`。新 page 获得随机不透明 id；已获准 page id 可出现在 status，未知/未授权 target 不列出。准入前的 observe/act error 没有 operation_id；准入后的 Result 必有 operation_id。Auth declaration 请求：`{browser_session_id,page_id,reason:"caller_declared"}`；结果是带 journal_cursor 的安全 status，不是页面内容。status/stop 输入为 `{browser_session_id}`，principal 隐式绑定。本地 profile create 输入 `{label}`；delete 为 `{profile_id}`；输出 metadata/status。本地 credential create/update 接收 `{label,origin,username,password}`，update 额外接收 `{credential_id,expected_revision}`；delete 接收 `{credential_id,expected_revision}`。这些 IPC 输入绝不是 MCP 输入，绝不记录日志。grant 请求/决策沿用既有 approval API，不是凭证录入的默认授权。

```ts
type Action =
  | {kind:"click", ref:string}
  | {kind:"fill", ref:string, text:string}
  | {kind:"select", ref:string, option_refs:string[]}
  | {kind:"press", ref:string, key:"Enter"|"Tab"|"Escape"}
  | {kind:"dialog", ref:string, decision:"accept"|"dismiss", text?:string}
  | {kind:"secure_fill", credential_id:string, username_ref:string, password_ref:string};
type Wait = {kind:"target_state", ref:string, state:"visible"|"hidden"|"enabled"}
  | {kind:"text_present", text:string}
  | {kind:"navigation"};
interface ActRequest {
  browser_session_id:string; page_id:string; observation_id:string;
  actions:Action[]; wait?:Wait; deadline_ms?:number;
}
interface Result {
  v:1; browser_session_id:string; state:string; operation_id?:string; // iff admitted
  actions:Array<{index:number, status:"completed"|"refused"|"unknown"|"skipped",
    effects:Array<"value_changed"|"navigated"|"dialog_opened"|"popup_opened"|"no_observable_change">}>;
  observation?:Observation;
  observation_unavailable?:"policy"|"auth"|"login"|"terminal"|"capture_failed";
  error?:{category:string, reason:string, action_index?:number,
    dispatch:"none"|"started"|"unknown", retry:"fresh_observation"|"approval_then_replan"|"human"|"new_session"|"none"};
  approval?:{approval_id:string, verb:string, selector:string};
  journal_cursor:number;
}
```

初始默认值（可调，§12）：批量 1–16 个动作；fill ≤8192 UTF-8 bytes，完整请求 ≤64 KiB；select 的 1–16 options 必须属于同一 select；dialog text 仅用于 prompt。默认 deadline 10 s、最大 15 s，从准入开始计时；最终 capture 单独最多 5 s。可选 terminal wait ≤3 s，计入批量 deadline：无中途 replan、调用方 polling 或重复点击。没有 key chord、upload、paste、evaluate、selector、坐标或 auto-submit action。fill 把 scroll/focus/clear/type 融为一次操作；Enter/click 必须显式。secure_fill 不 submit，遵守 §7；一个 batch 中不能有第二个 secure_fill。

Preflight 在效果发生前校验**整个** shape、ref membership、动作资格与初始权限。随后顺序执行。第一个 stale/permission failure、document navigation（包括同文档 URL 转换）、origin change、新 dialog/popup、auth boundary 或 deadline 都停止剩余动作。secure fill 的 guard 检测到变化时，停止后续动作。无 rollback；已完成前缀保留，剩余项 skipped。dispatch 后绝不自动重试。success/no-op/refused 仅在输出/state gate 允许时带 fresh observation；withheld 结果显式说明缺失。dialog accept/dismiss 自身是引用新 observation 的动作；prompt text 不写 Journal。

engine port 变为支持事件、类型化的接口：start/stop、attach control、collect、validate-and-act 与 navigation。Evaluate 仅用于 broker 拥有的固定 isolated-world collector/guard；调用方字符串不成为代码。不得把凭证字符串拼成 evaluated source expression。

纯文本 contenteditable fill 复用既有 wire action 和 broker-owned isolated guard：dispatch 前以及 focus 后再次检查精确 node/document/origin、实时资格与 hit test。qualified Chromium 的 editing command 以 literal text 替换被引用 node 的内容，并产生 native input notification；change notification 更新普通应用状态。不接受 caller code、不赋值 HTML、不支持 rich-text formatting，editing command 不支持时也不 fallback 到直接 DOM 写入。dispatch 后的 transport/exception/unparsed outcome 保持 unknown。创建 auxiliary isolated world 不替换 default document context；default-context replacement 与 context clearing 仍使 ref 失效。

## 6. 新鲜度与 race 边界

按 BrowserSession 串行操作，不全局串行；login/stop/revocation 可打断该 lane。每个动作前：处理更早控制 event；检查 principal、Session/Run ceiling、grant reservation、state、deadline、observation age、engine/page/frame/document/context generation；解析精确 backend node；重算 role/name/form/type、enabled/visibility 与动作资格。scroll 后再复核。click 在 CDP mouse dispatch 前立即检查 layout/hit-test point 与 overlay；坐标由 engine 计算，不由调用方提交。fill/select 使用 guarded isolated-world function，在同一次同步调用中检查 node identity 与 document/origin；argument 是数据。detached node 被拒绝。

前序动作引起的预期 value/checked/selected 变化是 effects，不是新 ref；role/name/form/type 变化仍属 stale。填写 A 不因任意 DOM mutation 就使 B 失效；替换 B 的 re-render 则使其失效。单调 frame document epoch 由 loader/context 更换、detach、navigation 推进，不由每个 mutation 推进；BFCache 返回即使复用 loader id 也产生新 epoch。capture 前后读取 generation，拒绝混合快照。不重新匹配 stale node。

CDP command 与 renderer 不是事务。恶意/动态页面可以在 hit test 与 mouse dispatch 之间改变；即时检查降低风险，**不证明 click target 原子性**。dispatch 已开始而 acknowledgment/event 丢失，则报告 unknown，绝不报告“未执行”。dispatch 后的转换即使是预期效果也停止后缀。无法复核 identity/hit test 的复杂 surface 被拒绝，不猜测。验收必须量化 wrong-target action，不能只验证没有 exception。

## 7. 凭证流程与保密边界

本地 IPC 操作为 `credential.create | update | delete`、`profile.create | delete`；只有 signature-verified local_ui 经显式 gesture 可调用。metadata 操作不返回 secret material。Credential record：`(sec_id, label, canonical_exact_https_origin, keychain_ref, revision, created_ms, updated_ms, lifecycle)`；Keychain payload 包含 username/password。没有页面捕获、浏览器 password manager、export 或模型注册 API。拒绝无效 TLS/certificate override。origin 为 scheme + **完整** host + effective port，不是 BrowserSite。要求同一 form/frame 中真实 native username/password field；分阶段 password-only flow 在 v1 不支持，使用人工登录。

流程：调用方引用两个 ref 与 sec_id → 校验 browse/secret.read（local_ui 授予，衰减到该 Run）→ 不读 value 地检查 credential revision 与 target → reservation 准入并 Journal started → Keychain 读入短期 daemon 内存 → 在精确 execution context 中执行一次 guarded isolated-world call → 在同一次调用中复核 top/frame origin、node connectivity、form owner 与 type → 以 data argument 写入 username/password → 只返回 boolean/effect code → Journal outcome → 有界、遮蔽后的 capture。调用前 navigation/context replacement 意味着零写入。准入后的 revoke/update 停止后续 dispatch。Keychain deny/lock 在写入前取消并请求人工操作；background 不发起 OS prompt。

写入 guard 要求 top document、**每一级 ancestor frame** 与 target frame 都等于 credential origin：invocation 前对照 frame tree 检查，并在同一次调用中用 `location.ancestorOrigins` 检查；中间存在 cross-origin ancestor 时以 dispatch none 拒绝。Keychain item 只属于生产签名的外部 daemon，使用带 store install id 的 daemon 专属 service name。裸 LaunchAgent 可执行文件没有 provisioning profile，因此 Keychain spike 必须选定并证明 item 类别（ACL 绑定 daemon designated requirement 的 login file keychain；仅当 entitlement 实际可用时才用 data-protection keychain）：daemon 创建的 item 在重启与同身份更新后无 prompt 读取；关闭 user interaction，使不匹配、ad-hoc 或开发身份得到 keychain_unavailable 而非 prompt；App 与 harness 进程不能静默读取。同 uid 进程仍可触发用户可见的 Keychain prompt；是否允许是人的决定，不是 daemon 保证。

native value setter 与 input/change event 可能在两个写入之间触发页面脚本。发送 event 前先写完两个 field；某次写入后执行失败则报告 partial/unknown。dispatch 开始后不声称 secure fill 全有或全无。guard 前发现 origin mismatch 始终报告 dispatch none。凭证 source 或原始 CDP exception 不进入 log/MCP，Journal operation args 不含 plaintext。尽可能清理 transient buffer；不能承诺 Go/renderer copy 被安全擦除。

observation 遮蔽全部 input value，包括 username field；所有页面派生 title/text/name/URL display/error 在进入模型前做 known-secret 精确字符串过滤。`url_display` 仅为规范 origin，绝不含 path/query/fragment/userinfo；callback URL 仅在内存中。Journal 没有页面字符串（§10）。拒绝页面控制的 exception text 与任意截图。**保密限制：**受信目的地 origin 及其脚本必然收到凭证，可以编码、反射或 exfiltrate。redaction 无法证明对该 origin 的信息流保密，尤其是变换后的字符串。P27 表示 CodeBridge 不直接披露 Secret/CDP value，不是针对恶意已授权页面的保证。要求后者的产品不能同时允许 secret fill 与任意页面 observation；必须关闭模型访问，由人完成。精确 origin、HTTPS 与显式本地批准才是 trust boundary，不是 DLP sandbox。

## 8. Profile 与 session 生命周期

BrowserProfile 是 resource，BrowserSession 是 capability session，均不是 objective/Run。profile 公共 id 为 `bpr_`（随机 128 bits）；label 不是 authority。Profile metadata：`(id, kind:ephemeral|named, label, lifecycle:ready|deleting|deleted|unavailable, browser_identity, oscrypt_mode, created_ms, last_used_ms)`。Session metadata：`(bws_id, session_id, owner_principal, run_id?, profile_id, state, reason_code?, engine_epoch, pid, created_ms, updated_ms)`。文件位于 `<data>/browser/profiles/<bpr_id>`，0700。调用方不提供 path。

一个 nonterminal session 独占一个 profile，覆盖 starting/active/auth_required/login/closing，即使 handoff 期间 engine 停止也不释放。同时以 store 原子唯一 reservation 与 Chromium lock 约束。profile busy 返回 invalid_state/profile_busy，不创建第二 engine；绝不盲目删除 Chromium lock file。持久身份 grant 不意味着并发共享或访问其他 session。每次 launch 前探测 Chromium profile lock；存在活跃持有者时 profile 为 unavailable。Chrome 的 process-singleton 转发到既有实例属于 launch 失败，绝不视为已启动 engine。

每个 profile 在创建时记录 browser identity（bundle id、签名 Team ID、合格 build 范围）与 OSCrypt key mode；该 profile 的每次 headless 与 headed launch 使用相同 identity、key mode 与加固 launch 基线。[实测](../evidence/browser-oscrypt-keymode-spike-20261006.json)：Chrome 154 `--headless=new` 在当前 flag 下用非 mock key 加密 cookie（推断：该 bundle 的 login-Keychain Safe Storage item，与用户日常 Chrome 共用），`--use-mock-keychain` 则使用公开 mock key；混用模式会使人工 login 写入的 cookie 在 headless 中不可读。因此 engine launch 属于 background Keychain 使用，适用 §7 同一 no-prompt gate；mock mode 只能靠文件权限保护静态 profile 数据。[2026-10-06 生产拓扑 spike 实测](../evidence/browser-spike-20261006/README.md)：生产 engine 使用**CodeBridge 自有、以生产签名身份签名的专用 Chromium bundle**，绝不使用用户自动更新的 Chrome（与其共用 Safe Storage key 与 LaunchServices identity；实测存在活跃 Keystone/GoogleUpdater agent）。专用 bundle 需要**按合格 build identity 的一次性本地人工 Keychain 授权**：首次启动出现两次提示（XARA team-id 校验与 Safe Storage item 密钥，各选一次 Always Allow）；此后同一签名的全部 background/headless/headed 启动跨 daemon 重启均无提示；每次改变代码签名的浏览器更新恰好需要一次新的本地授权——这是显式 local_ui 步骤，绝不由 background 发起。bundle 必须整体（framework、helper、Libraries dylib 等嵌套代码）一致签名；部分重签会在首次使用时崩溃（已实测、修复并复验）。一次性 Allow（非 Always）不会跨进程持久。每次 l…

**同 uid 限制：** profile 文件位于用户自己的账户下。在可选 sandbox execution（总体架构 §13.4）之前，任何同 uid 进程（包括带 shell 的 harness Run）都能复制 profile 并用同一浏览器使用它。P23/P26 约束的是 CodeBridge 浏览器接口与调用方 grant，不是同 uid 主机进程。

Profile delete：本地确认 → 拒绝新 reservation/撤销其 grant → deleting + event → 打断/关闭 owner session、验证进程退出 → 只按校验后的 id 删除 daemon 拥有、非 symlink 的目录 → deleted + event。失败保留 deleting/unavailable，禁止复用；清理在重启后可恢复。临时 stop/crash cleanup 使用同一路径；session end 绝不删除 named profile。不承诺 SSD/backup 上安全擦除。另一个 Run 不得强占忙碌持久 profile。

Auth/login 在**同一** profile 上停止一个 engine、启动另一个，递增 engine_epoch、丢弃所有 ref。Session id 不变；headed/headless 不并发。启动恢复将所有旧 nonterminal session 置为 failed/daemon_restart，使 pending approval 过期，丢弃内存 reservation/ref，进程退出后删除 owned ephemeral profile。绝不复活 session，不把 stale pid 当身份；依赖 process exit/pipe ownership 与 Chromium profile lock。named profile 保持 ready，除非 exit/lock/cleanup 不确定，此时 unavailable。Run cancellation/Session archive 关闭绑定 browser session；顶层调用方必须显式 stop 或触发 Session close policy。MCP disconnect 本身不终止工作（总体架构 §5.5）。

## 9. 状态机与登录序列

```text
BrowserSession:
starting --initialized and journaled--> active
active --password fill refused / caller declares / HTTP auth / Keychain lock--> auth_required
active --local Open Login--> login
 auth_required --local Open Login--> login
login --last human window closed--> starting --headless gates ready--> active
starting/active/auth_required/login --owner stop or cancellation--> closing --> closed
any nonterminal --engine/pipe/interception/journal failure or restart--> failed
closed/failed are terminal; restart means a NEW bws id

BrowserProfile:
ready --local delete or ephemeral owner end--> deleting --files removed--> deleted
ready/deleting --uncertain process/lock/removal--> unavailable
unavailable --verified local/recovery repair--> ready or deleting
```

`auth_required` 不是站点已登出的证明：reason 为 password_input_refused、caller_declared、http_auth、keychain_locked；没有启发式 CAPTCHA/payment/consent classifier。engine 可以仍 headless，但等待期间调用方不能 observe/act/navigate。status/stop 与 cursor event 仍可用。具有有效 grant 的 secure_fill 可在 active 完成；普通 password fill 写入前失败并触发 auth_required。调用方无法解决的 WebAuthn/CAPTCHA 由调用方声明，不自动处理。

Open Login 序列：local_ui gesture → 持久化 login（立即 gate 调用方、使 ref 失效）→ 取消当前 operation、关闭/reap headless → 以同一 profile、browser identity、key mode 与加固基线（§8）启动 headed，保持 permission/file/download guard，但没有 agent site restriction → 人操作 → 最后 login window 关闭 → 验证 headed process exit → 持久化 starting/递增 epoch → 重新校验基线，headless 在 blank 启动且不 session restore、安装 gate → active → 对内存保留的 resume location 检查 Policy → 调用方拿到 fresh observation 或 approval_required。完整 resume URL 不进入 store、event 或调用方 error。关闭窗口表示人完成操作，**不证明已认证**。launch/reopen 失败则 failed；重启不重新打开可见窗口。

全部转换的权威留在 daemon。login 期间 App disconnect 不授权 resume；engine window lifecycle 决定 close。人 force-quit 不算成功 close：session failed。Phase 2 之前需要人在 Mac 前。提议采用 headed daemon-child launch；不自动 fallback 到 App-owned Chrome。TCC/prompt spike 未通过 F2 前不能上线。该 spike 还须证明两种 launch mode 都不产生 background Keychain 或 Local Network 隐私 prompt（允许 IP literal 与 LAN BrowserSite），且 headed login 写入的 cookie 在 headless 重启后可读。[2026-10-06 实测](../evidence/browser-spike-20261006/README.md)：生产拓扑上 headed daemon-child launch、双向 cookie 连续性、provisioning 后的免提示 Keychain 使用均通过；"无 background prompt" 的范围限定为 §8 一次性本地 provisioning 之后的启动；且屏幕采集必须在 engine 层面拒绝——CDP `Browser.setPermission(display-capture, denied)` 后 `getDisplayMedia` 仍会挂起，同时 Chrome 以约 1 Hz 轮询 ScreenCapture TCC。

## 10. Journal 与 error 语义

使用既有 Event envelope/seq/pos 与 `browser:<bws_id>` stream，source runtime、session_id/project_id、可选 Run correlation，channel background；profile lifecycle 使用 system stream、附 profile_id。login event 描述浏览器 capability 转换，不是 interactive Computer channel。token 只在既有 approval `_meta`；模型可见结果携带 approval id/selector，绝不带 token。state/event 同事务提交。没有 `fast_execution.*` 或 CDP raw-event stream。

| Event | Payload（仅有界元数据） |
| --- | --- |
| browser.session.opened / active / closed / failed | profile_id、old/new state、epoch、稳定 reason |
| browser.session.auth_required / login / closing | old/new state、reason、epoch |
| browser.profile.created / deleting / deleted / unavailable | profile_id、kind、lifecycle、reason |
| browser.action | operation_id、index、kind、observation_id、适用时 credential_id、origin、phase started/completed/unknown、effect code |
| browser.page.navigated | page_id、document_epoch、origin、site；没有 title 或 URL path/query/fragment |
| browser.navigation.blocked | 有则 operation_id、page_id、blocked_site、reason、有则 approval_id |
| policy.approval.requested / decided / expired | 既有、已清洗的 stored selector 与 decision metadata |

effect dispatch 前，准入写 browser.action started，消费/保留 grant。completion 写 effect/outcome；crash 后未完成 started 条目为 unknown，不自动 replay。批量后缀拒绝是 outcome，不伪造 execution event。observation 内容/ref/typed string、任意 page text、cookie/storage、带 path 的 URL、protocol error 与凭证都不进 Journal。profile label 与 credential label 是本地 metadata，不是 event payload。

沿用既有 error envelope category；增加稳定 reason，不另建 exception 框架：

| Category | Reasons | 调用方动作 |
| --- | --- | --- |
| invalid_state | invalid_params、stale_ref、profile_busy、session_state、unsupported_surface | 修正输入或 fresh observation；不隐式重试 |
| permission_denied | session_not_owned、policy_deny、origin_mismatch、daemon_tcc_unsafe | dispatch 前无 effects；本地 policy/人工修正 |
| approval_required | site_not_granted、credential_not_granted | 批准后 fresh state/replan；不恢复失败请求 |
| unavailable | engine_failed、interception_unavailable、capture_failed、journal_unavailable、keychain_unavailable | terminal 则新 session；dispatch 开始则 unknown |
| invalid_state | auth_required、deadline_exceeded、effect_unknown | 人工或 fresh state；不重复 unknown effect |

外部对缺失/伪造 id 统一返回 permission_denied/session_not_owned，避免泄露存在性。不从 record state 或模型提交的 principal 推导权限。dispatch 前 Journal failure 阻止 effects；dispatch 后失败则挡住页面输出、销毁 engine，返回 unknown/journal_unavailable；store recovery 对 started 条目进行恢复判定。SQLite 与浏览器效果不可能原子提交，因此不声称 exactly-once effect。只读 status 仅包含安全 state/liveness/profile_id/page id；没有文件路径、任意 title、URL 或缺少对应 grant 的 secret metadata。

## 11. 迁移与干净切换

规划下一次 forward-only store migration（没有中间迁移则为 v4）：新增 browser_profiles 与 credential metadata 表；重建 browser_sessions，增加 profile_id/owner/run/epoch/reason，扩展 state CHECK；保留 session id 与 event position。用 FK/partial unique index 约束 Session/profile 关系及唯一 nonterminal owner。不修改 v1–v3 schema。既有 grant/approval 表已有 verb/selector/scope 列；实现正确 scope/principal matching，而不是另建 policy store。

升级时终止/恢复 legacy session，为识别出的 owned `bws_` 旧目录创建 ephemeral profile metadata 并安排删除；旧 profile 不静默提升为 durable identity。校验 managed canonical path、拒绝 symlink；未知 path 隔离给本地 review，不递归删除。旧 terminal record 留作 audit，引用 retired profile metadata，不保留 active engine attachment。清除 legacy empty-selector browser grant/使 pending browser approval 过期；不将其解释为 all-site grant。不迁移无关 Computer grant。持久化 selector version；PSL revision 绝不静默扩权。

回滚遵循生产 rollout 模型：自动 backup 后 forward-only migration，不支持 downgrade，优先 forward-fix。文件系统与 Keychain 效果（删除 legacy `bws_` 目录、创建 named profile 目录或 credential item）只在 store commit 之后发生，且重启幂等。协调恢复 migration 前 backup 会使之后创建的 Keychain item 与 `bpr_` 目录成为孤儿；restore runbook 枚举没有 store 引用的 daemon 专属 item 与 profile 目录并删除或隔离；之后的升级绝不将其收养为 identity 或 credential。

MCP 切换删除 read_text/body.innerText/title echo 路径，browser_navigate 改为 Result；增加 observe/act/auth_required 与安全 pages/status。同时更新所有 tool registration、daemon/store port、runtime adapter、IPC health/App projection、provider/tool consumer、migration 与行为测试。不并存旧/新 surface，named profile 没有 `-browser-policy allow` bypass；任何本地开发 wildcard rule 只用于显式 ephemeral profile。提升对应 protocol/tool capability revision，使旧 consumer 拒绝不兼容 shape。无 compatibility shim。网站 Secret service 是新实现：以 staged metadata/keychain entry 与 cleanup tombstone 恢复被打断的 create/update/delete；Keychain 与 SQLite 不构成共同事务。secret revision 变化使 pending fill 失效，删除撤销 secret grant。profile grant 不隐含 account secret grant。

## 12. 验收矩阵与 gate

除标注 observed spike 外，下表全部是**未来实现必须通过的验收**。本设计检查点不声称通过生产测试/验收。

| ID | 场景 | 必须可观察的结果 |
| --- | --- | --- |
| A01 | IDNA/case/root dot、private PSL、IP/localhost、scheme/port 差异 | selector 确定；不向同级 private tenant 或其他 port 扩权 |
| A02 | named wildcard、旧 PSL mapping、project mismatch、wrong principal | engine/content access 前拒绝；旧 empty-selector grant 不匹配 |
| A03 | 长 DOM/query/container/frame/shadow/canvas observation | 有界有效 UTF-8、显式 omissions；无 value/raw HTML；unsupported 不转坐标 |
| A04 | expired/ref 来自别的 observation/session/page/Run 或 node 被替换；复用已被准入 act 消费的 observation | stale/ownership refusal；已消费 observation 被拒绝；不重匹配相似 target |
| A05 | fill A 然后 click B；无关 mutation 与 B replacement/rename | 有效前缀成功；替换则在 B 前停止、后缀 skipped |
| A06 | 伪造 action/过大 batch/错误 option/password 普通 fill | 整体 preflight refusal；password 进入 auth_required；无 plaintext effect |
| A07 | 首动作后 navigation/dialog/popup；动作中 timeout/transport loss | 停止后缀；区分 completed/unknown；不 replay |
| A08 | direct GET、JS/meta navigation、302/303/307/308 GET/POST 跨 site chain | 已拦截的未授权 Document request 在 continue 前失败；无 content/URL/token echo；不声称保留旧 page/rollback |
| A09 | paused popup、跨 site OOPIF、同进程 iframe、nested popup、noopener | managed resume 前装好拦截；未授权 target opaque/closed；无后代文本泄露 |
| A10 | worker/cache/BFCache/prerender/srcdoc/blob/data/unknown target/scheme | unsupported 被隔离；无 Fetch event 时输出 gate 仍挡住未授权内容 |
| A11 | 获准 A fetch B / third-party cookie / 恶意获准脚本 | 测量 residual egress；不伪称网络沙箱；cookie deny 单独验证 |
| A12 | 已批准 IdP OAuth roundtrip；未授权 IdP；已消耗 code/POST | 无 transit 豁免；阻断后 ask/replan 或人工 login，不自动 replay |
| A13 | secure fill 错 origin/port/form/frame、invalid TLS、stale context/secret revision | dispatch none、零写入；授权前不读 Keychain |
| A14 | valid fill、Keychain lock、input event 在写入间导航、reflected secret | 无直接 secret/value/error echo；lock 人工；报告 partial/unknown；记录恶意 origin 限制 |
| A15 | 双 start/delete busy/lock orphan/活跃 lock 持有者与 singleton 转发/crash/close/Run cancel/legacy migration/backup restore 孤儿 | 一个 profile owner；绝不在活跃持有者上 launch；只自动删除 ephemeral；孤儿不被收养；terminal session 不复活 |
| A16 | login window、期间 caller access、close/reopen、App disconnect/force quit、人工设置漂移与恢复 tab | 无 caller content；同 profile、新 epoch；headed login cookie 在 headless 可读；基线重新应用；gate 就绪前无恢复 tab/请求；只有正常人工 close 才 resume、不假定 auth |
| A17 | page permission prompt、headed TCC、两种模式下的 Keychain 与 Local Network prompt、file chooser/download、foreground app | F2 成立；无 background 发起的 OS prompt；background 不 activate；只有 local Open Login 创建 window |
| A18 | action 与 idle navigation 中 deny/revoke/once/session/project/always | 每次准入只消费一次；正确 scope check；撤销后缀不 dispatch |
| A19 | effect 前后 Journal failure 与 daemon restart | 准入失败前无 effects；started 变 unknown；event/error 无 token/page/value |
| A20 | B15.5 形态 workflow，使用/不使用外部 worker | **PASS / FREEZE（输出安全最终复测）：**不改变 matched 七目标，7/7 完成，46 calls 对照历史 115 eval（call round trip 减少 60.0%）；editable 输出暴露/wrong-target effects 为 0，stale/Policy/auth/profile 连续性保持。保留旧 INCONCLUSIVE/FAIL；worker 不复测；最终证据见 §1。发布/环境门槛仍 OPEN。 |
| S01 | real CDP pipe 的 302→307 redirect fixture 与 popup | **实测 spike：**拒绝 endpoint 零请求、无 gate 标题泄露、error page 替换旧文档；证据见 §3.3 |

### Slice 5 原生窗口验收

2026-10-11：P24/P25 Slice 5 正确性 CLOSED；A16 真实 headed-window 用例 PASS。`TestFixtureSlice5LoginHandoff` 通过 app-role credentials IPC 的 Open Login handler（沿用测试 peer-verification 接缝，不改变生产 gate），运行真实合格 Chromium 与一次性本地 profile。仅验收用 `internal/daemon/testdata/native_windows.c` 使用 `CGWindowListCopyWindowInfo(OnScreenOnly | ExcludeDesktopElements)`，匹配 owner PID、on-screen 标志、layer 0 和正宽高 bounds。只读元数据：不依赖 title，不捕获图像，不用 AX，不新增 Accessibility/Computer-TCC 授权。缺失必要元数据即失败。fixture 沿用 shell-TCC guard/signature 测试接缝，不是生产 daemon TCC 归属复测。

| 阶段 | Browser PID | 屏上原生窗口 |
| --- | ---: | ---: |
| Background blank，随后 navigate/observe/act | 22130 | 0 |
| 可信 local Open Login | 22164 | 1 |
| 正常 close，headed 进程已回收 | 22164 | 0 |
| Headless resume blank，随后 navigate/observe | 22187 | 0 |

进程参数只是辅助证据，不替代窗口证明。Headless/headed 使用同一 profile，旧 PID 在 headed launch 前退出，正常 `Browser.close` 是既有验收机制中人工 close 的表示。channel gate 无 sleep 地暴露持久 `starting`；login/starting 期间 observe/act/navigate/secure_fill 均拒绝。恢复 active 时为新 blank、新 PID/epoch/page，拒绝旧 ref，合成 cookie 保持连续。close 不等于认证成功。

A17 新增真实原生窗口边界证据：background execution 不显示受管浏览器窗口，只有显式 Open Login 显示。窗口 readiness 使用有界状态轮询，不以 sleep 作断言。未测量通用 frontmost-app/focus 保证。沿用 2026-10-06 daemon-child/TCC spike 证据，不声称复测。P26 仍 PARTIAL：caller page/cookie/password isolation 及既有 permission/download/file-chooser guard 保持；生产 Keychain 仍是 OPEN RELEASE gate，TCC/Local Network/prompt 分类仍 OPEN。A20 独立，P21–P27 仍 DRAFT、未冻结。

发布 gate：A01–A19 对交付其接口的切片全部是 release-blocking；任何一行不因后续行而豁免。受支持 build 通过 A08–A12（包括 OOPIF/worker/非网络覆盖与 fail-closed fault），且每次 launch 强制该合格 build（§3.1）；visible login 通过 A16–A17；secure fill 通过 A13–A14 与生产签名 Keychain 证明（§7）；migration backup/restore 与回滚清理通过 A15/A19。确定性 fixture 要求 wrong-target dispatch 为零；敌意 hit-test race fixture 报告实测比率，因为不声称 click targeting 原子性（§6）。A20 是 P21–P27 与 B15.5 benchmark 一起的 freeze gate，不是逐发布功能 gate。A01–A20 证明 capability 行为，不验证 source text 或 mock。在这些 gate 与 A20 通过前不冻结 P21–P27。pipe 与 OSCrypt spike 不关闭这些 gate。

数值限制是可调默认值，依据 A20 测量（按原因的 stale_ref、截断、capture bytes/time、deadline 过期）调整。修改它们是配置，不是 contract version，除非破坏不变量列：

| 参数 | 初始默认值 | 不变量（不可调） |
| --- | --- | --- |
| observation 大小 | 80 targets、16 KiB；excerpt 4096 B、name 160、context 256、query 256 | daemon 上限有限；调用方只能降低；有效 UTF-8、整项丢弃、显式截断 |
| observation idle TTL | 120 s | 准入时检查；被已准入 act 消费；新鲜度靠 generation/identity，绝不靠时长 |
| batch | 1–16 动作、fill 8192 B、请求 64 KiB、1–16 options | 整批 preflight；顺序执行；首个转换即停止；不 replay |
| deadline | 默认 10 s、最大 15 s；capture 5 s；terminal wait 3 s | 从准入计时；capture 计入 deadline；dispatch 后过期为 unknown |
| control-pause limit | 2 s | 暂停的请求绝不等待人工审批；超时关闭 engine |

## 13. 剩余待决问题

1. ~~受支持 Chromium build 范围与更新/重新资格验证策略~~ **已由 2026-10-06 spike 解决**（§8）：CodeBridge 自有、生产身份签名的专用 Chromium bundle；每次 launch 按 profile 的合格 build 范围校验 DR 与 `Browser.getVersion`；每次签名更新需重新资格验证并一次新的本地 Keychain 授权。否决用户自装的自动更新 Chrome。
2. ~~headed daemon-child 的 TCC/Local Network/permission 行为与免 background prompt 可行性~~ **已由 2026-10-06 spike 解决**（§9）：在 §8 一次性 provisioning 之后于生产拓扑可行；无 background prompt，LAN BrowserSite 可用，headed 窗口仅经 local Open Login 出现。屏幕采集在 engine 层面拒绝。不削弱 F2。
3. 是否把 BrowserProfile/BrowserSession 加入 F5 已冻结 core list；无论如何本切片需要具体 resource record，不出现 shadow Run。
4. 外部 browser_executor budget 默认值与首次使用 provider confirmation；本切片范围之外，P20 不变。
5. 对高价值 credential fill 的可选 Touch ID/user presence；基线仍为显式 local grant，不强制 background prompt。

经实现证明与最终 matched A20 已解决并冻结：BrowserSite 不等于 cookie scope 且保留 port；无 OAuth transit 豁免；基于来源的输出排除、observation scope/ref 与准入消费；类型化 action set/guarded control 语义与有界默认值；客观 auth_required signal；不保留旧 page/自动 replay redirect；每个 profile 一个 browser identity/key mode。P26 验收仍 PARTIAL；生产 Keychain 与 TCC/Local Network/prompt 门槛仍 OPEN。
