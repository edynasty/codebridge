# C-widget — 正式 Native Files 应用端到端裁决与支持材料（2026-10-16）

## 1. 本轮结论

**C-widget BLOCKED：正式应用工具调用可用，不等于其结果已进入ChatGPT组件宿主；当前缺少同次正式Widget调用的接收端/iframe证据。没有证实平台缺能力，也没有证实CodeBridge必须修改协议。**

本轮不再以临时Probe作为后续主要路径；不创建、更新或开放临时应用/HTTPS入口。[此前入口裁决](phase3-C-widget-tool-entry-verdict-20261016.md)的历史Probe测试计划由本文件替代。原trace及关闭证据原样保留，不重做basic-host、MCP Schema、资源或HTML基础测试。

正式身份保持：

- App：CodeBridge Native Files，`asdk_app_6acecc3b5d488191912cbdf8414eacf2`。
- Tunnel：`tunnel_6ace4001a774819190343c58e84f70c0`。
- 当前生产源码：`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`。

## 2. 本轮实际执行与当前可用能力

受限证据目录：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-formal-app-20261016T215448/`

目录0700，`readonly-observations.json`为0600，保存实际工具输出的选定非秘密字段及证据边界。未保存bearer、Token、Cookie、隐藏_meta正文或全站HAR。

实际命令均使用已安装binary，不启动新Daemon：

```text
codebridged ctl health -host-socket <production>/run/hostipc.sock -role diagnostics -timeout 10s
codebridged files status -control-socket <production>/run/files-control.sock -timeout 10s
```

| 检查 | 本轮实测 | 边界 |
|---|---|---|
| 主服务 | health=ok，PID10019，精确完整版本4f0a6c6，schema6 | 本机diagnostics，不冒充ChatGPT远程调用 |
| Tunnel | PID10022，running、supervised，restarts=0 | 进程监督状态，不冒充本轮真实远程交付/组件验收 |
| 执行/审批状态 | active Run0、Run总数0、ComputerSession open0、Pending0、Journal268 | open Runtime Session6不是活动任务；没有另查Grant表，不能据此宣布所有历史Grant为空 |
| Computer | reporting=false；TCC safe=true，Screen/AX/Input三项false | 不启动Computer host或输入/采集；未重新验签整个App |
| Files | remote_ai=false、local_mcp=false、generation0 | 未grant/revoke；历史read→edit→read PASS不代表目前仍有广泛权限 |
| Agent工具通道 | 当前108个mounted device中没有正式CodeBridge或Probe调用工具 | 不证明用户另一个ChatGPT会话没有应用工具 |
| 当前受管浏览器页 | browser.tabs()返回空列表 | 未取得可观测的登录宿主；不证明用户未登录，不重复relay/CDP/浏览器接管调查 |

diagnostics握手的signature_verified=false描述的是本次**diagnostics客户端身份**，不是Daemon签名错误；该角色为local_mcp，不伪装signed-app或remote_ai。本轮未重新完成strict签名、MCP32/29或Docker全套验收，沿用[已通过的集成生产验收](phase3-integrated-production-20261016.md)。

正式应用目前可以调用health是用户新增事实；本轮接受，不要求重复。模型可见工具与权限不同：32 remote_ai中3个app-only，29个模型工具；实际Files、Project、Agent、Browser、Computer调用仍由各自授权及依赖控制。不能将“工具已发现”写成“所有能力已授权”。

## 3. 为什么health可用仍不能判定审批Widget

本轮只审查与判别直接相关的源码分支：

| 源码位置 | 合同 | 对当前问题的意义 |
|---|---|---|
| `internal/daemon/mcpserver.go` registerHealth | 只读health，无approvalEntryMeta或Widget renderer | health成功只证明普通工具链，不触发组件 |
| `internal/daemon/mcpapprovaltools.go` approvalEntryMeta | 仅remote_ai且有durable store时，九业务入口指向approval-v4.html | 同名工具在local_mcp的行为不能代替remote_ai宿主 |
| 同文件 approvalRequiredResult | Go error=nil、CallToolResult.isError=true；token仅受保护_meta；structuredContent提供token-free提示 | MCP业务拒绝不等于传输错误；不能据外层RuntimeException改为伪成功 |
| 同文件 callbackMeta及已验收完整目录 | approval_decide、approvals_pending、events_wait仍app-only；私有工具不是renderer入口 | 不允许用私有工具暴露来补偿Widget不可用 |
| `internal/daemon/mcpbrowsertools.go` registerBrowserStart | Session/ownership/profile与Policy gate先行，required分支返回后才可能执行startBrowserSession | 已有request-only路径；但接口没有独立request_only参数，不能靠提示词强制其必为ask |
| `internal/daemon/approvalwidget.html` render | 有隐藏审批上下文才启用决定；普通success可requestClose，普通refusal显示无决定；生命周期与结果不确定性保护保留 | 普通成功卡片消失可能符合实现，不能把health无卡片或任意普通结果当作挂载失败 |

Project只读入口也不是无上下文的替代探针：project_read绑定owned Project/Session/Run并经过Policy。当前Run0，不为了渲染实验新建Agent执行链。无效参数/伪造Session只会验证普通拒绝，不验证审批隐藏_meta交付；本轮不制造该类请求。

### 事件级证据不得混用

- 2026-10-15版本13fda23上的正式browser_start，经`functions.exec → tools.mcp__CodeBridge_Native_Files__browser_start`只调用一次，创建`apr_55cd5f4f7719`。用户观察到INVALID_ARGUMENT/RuntimeException、无Widget；控制面交付有历史证据，未执行Browser。
- 那次没有保存接收端原始JSON-RPC、隐藏_meta存在性、iframe、Bridge或资源加载状态，不能只读重建。见[原始事件调查](phase3-chatgpt-widget-missing-20261015.md)。
- 当前4f0a6c6包含生命周期修复与v2/v3/v4读取兼容；没有对该版本重新发起正式审批来证明旧事件必然重现或已解决。
- 临时Probe真实会话tools/call=0只说明**Probe那轮**未进入执行，不能套用为正式Native Files“所有工具分派失败”；正式应用已有health和历史业务调用证据。

## 4. 官方接入及functions.exec边界

[官方连接指南](https://developers.openai.com/plugins/deploy/connect-chatgpt)支持已安装custom MCP插件在新ChatGPT应用会话使用`@`选择并请求具体工具，HTTPS与Secure MCP Tunnel均受支持。[MCP Apps UI指南](https://developers.openai.com/plugins/build/chatgpt-ui)规定ChatGPT组件iframe/Bridge，与工具调用是独立阶段；既有window.openai兼容别名仍可用。

这支持复用**当前正式应用及原Tunnel**，不要求新应用、公共发布、另一套代理或修改MCP。`@`/`+`选择不是承诺绕过functions.exec的开关；函数名可发现也不是原生UI宿主证明。

当前可证明的函数编排合同只有历史调用/包装的观察。公开资料未承诺functions.exec必保留或必丢弃renderer关联、隐藏_meta、iframe上下文，也没有公开“强制直接调用”开关。原生Widget应按宿主实际接管结果、创建组件和初始化桥接判定，不应仅按外层工具名字判定。

应用选择、model/surface差异、缓存和结果转交均未取得足够证据唯一归因。经验记忆中的Work选择器流程是核查方法，不作为本轮真实页面证据；不能推断某模式一定支持或一定不支持UI。当前health正常也不足以排除工具特定metadata/cache差异。

## 5. 可直接解决的事项与工程裁决

已完成的实际修正是**验收归因和当前能力表述**：

1. 正式应用已能分派普通工具；不再因Probe零调用笼统认定正式应用未分派。
2. 当前Files均未授权；不把旧read/edit/read结果写成当前授权仍有效。
3. 区分历史13f事件与当前4f生产；不虚构当前审批重现。
4. 区分模型工具调用、MCP结果和UI宿主；不将编排目录或本机health冒充渲染证据。

**没有本轮已证实的源码、插件注册、连接或缓存缺陷可安全修复；不做猜测性修改。** 不修改IsError、HTML、Bridge、Scope或私有可见性，不重构审批，不生成/部署候选。8ea14cf安全修复已纳入当前集成版本，不再以部署它寻找挂载根因。

缺失的判别证据是**同一次正式工具调用在平台接收、编排投影及UI宿主之间的路由**：原始result/error分类、isError、隐藏_meta存在布尔、选用renderer URI、iframe创建/加载错误及Bridge初始化。Token正文不需要，也不应提供。服务端合同正确及控制面交付不能替代这组证据。

本轮没有证明平台根本缺少能力，因此支持材料按“确认支持路径/查询事件路由”提交，不把假设写成平台缺陷。

## 6. 正式OpenAI支持工单（可直接复制，尚未提交）

**Subject: Custom MCP app works for health, but MCP Apps UI delivery is unverified behind functions.exec**

> App: CodeBridge Native Files  
> App ID: asdk_app_6acecc3b5d488191912cbdf8414eacf2  
> Connection: existing Secure MCP Tunnel, tunnel_6ace4001a774819190343c58e84f70c0  
> Current daemon release: 4f0a6c658b6e89520e0338026ec3acc9e3a413c0
>
> The existing app can call health successfully. The remote MCP registry has 32 tools, including three app-only tools; 29 are model-visible. Approval-producing business tools link to ui://codebridge/approval-v4.html with MCP Apps metadata and an OpenAI outputTemplate compatibility alias. Exact v2/v3 reads remain supported. The independent official MCP Apps host has already validated the UI protocol; this is not evidence of ChatGPT rendering.
>
> In the historical incident at 2026-10-15 15:34:18 UTC+8, release13fda230b1e818c25d350ba542995dca8aad3725 received one browser_start request through functions.exec → tools.mcp__CodeBridge_Native_Files__browser_start. The Policy gate created a pending approval and no Browser execution. The outer caller showed INVALID_ARGUMENT / RuntimeException with approval_required text; no widget appeared. Control-plane delivery was accepted, but the original receiver-side CallToolResult, hidden metadata and iframe/Bridge evidence were not captured. We have not replayed this approval or claimed that this incident reproduces on the current release.
>
> Historical correlation: request_id cmd_4d371ddc_8581_4100_ac48_15668bed317c; cmd_request_id 4e9e27a1-12e3-4024-a408-063fd7a91e05/5kql. These are tunnel log IDs, not a proven cross-layer ChatGPT request ID. They may no longer be retained in platform logs.
>
> Please confirm the supported ChatGPT surface/model and installed-app invocation flow that hands this custom MCP tool result to the MCP Apps UI host. Does the functions.exec route in that surface preserve renderer context and hidden result metadata, or is another official entry required? If the historical request is still traceable, please identify where a CallToolResult.isError=true result is converted to an exception and whether its UI resource association is retained. We are not asking for approval tokens or for app-only tools to become model-visible.
>
> We will reuse the existing app and Tunnel. We do not want to rebuild the app identity, change MCP schemas, repeatedly refresh metadata or create more production approvals to guess the failure. A single request-only, human-Deny acceptance can be scheduled only after the UI-capable route and production test authorization are confirmed. No temporary public diagnostic endpoint is currently active.

唯一需要用户执行的动作：从遇到问题的已登录ChatGPT账户，通过[OpenAI Support](https://help.openai.com/articles/6614161)提交上述工单。填写/让支持获取该账户实际workspace、选定model、客户端与模式；不要求再截图Schema、切模型、重连或运行工具。本Agent没有已登录支持通道，**没有代提交或编造工单号**。若支持不能恢复历史日志，只需先回答当前支持入口，不为工单重放审批。

## 7. 将来最小真人审批验收合同（本轮不执行）

支持确认入口或获得等价的新宿主能力证据后，才申请一个受控生产request-only窗口：

- 工程端先只读证明精确生产版本、空闲、合法新remote_ai Session、无匹配Grant及有效Policy ask；不复用旧审批，不修改Policy制造结果。browser_start没有request_only参数，无法确认实际gate为ask则不调用，不能仅凭提示词保证不执行。
- 经明确授权后仅一次browser_start，捕获同次token-free关联与接收端结果形状、资源/iframe/Bridge状态，不启用原始Token日志。返回非approval_required或出现不明执行状态立即停止，不重试。
- **唯一人类决定选择Deny**，不需要Allow once来证明基本Widget与app-only回调。工程端不代点，不通过本机App替代Widget；没有Widget或结果不确定则停止，不重投。
- 无论按钮结果如何均禁止再次browser_start、Follow-up重试、Browser/Computer/Agent执行。独立核对Approval denied/expired、Deny无Grant、Journal唯一终态及零执行；过期则按真实状态结束，不重新生成同类请求。

一次Deny只能关闭“正式挂载+隐藏上下文+app-only拒绝回调”的对应项；不能冒充Allow once、普通结果/非审批拒绝的宿主行为或真实Follow-up PASS。Allow需要独立安全理由，当前不制造新的授权残留来填checklist。

## 8. 最终状态

| 项目 | 状态 |
|---|---|
| 正式Daemon/schema6、本机health与TCC安全 | 本轮只读PASS |
| 正式应用health调用 | 用户真实证据可用；本Agent未发远程调用 |
| Files广泛访问 | 两类false；没有恢复 |
| MCP/资源/生命周期/隔离Host工程合同 | 既有PASS复用；未重跑 |
| C-widget正式ChatGPT挂载/Bridge/app-only决定 | BLOCKED / 未验收，不写FAILED或PASS |
| 平台能力限制、缓存或包装层根因 | 仍未唯一证实；正式工单已准备 |
| 新源码修复/候选/部署 | 无，缺少支持这类改动的证据 |
| 生产/旧归档/Docker/应用身份变更 | 无 |
| 临时Probe/公网入口 | 不再作为计划；本轮没有创建/开放，既有清理证据保留 |

当前不创建生产审批、不申请重复人工点击、不要求再次安装应用。工程可自主工作已收口；只保留一次支持工单提交作为账户侧动作，收到明确入口/路由证据后按上节现有正式应用合同继续。

本轮归档验证：六份变更文档的相对文件链接200条，断链0；受限目录0700、观察文件0600。`readonly-observations.json` SHA-256为`134aaa60ef2e2f54a7a5efa510fa868c30e397099ea7d7ca35a529d110f404db`。该验证不发网络请求、不调用生产工具、不等同Widget验收。
