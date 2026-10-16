# C-widget — 最终宿主接入复核与当前裁决（2026-10-16）

> **后续证据已更新裁决：** 已完成一次独立限时HTTPS探针窗口；用户随后明确工具名来自functions.exec目录，不能证明原生UI调用入口。服务端新增发现/资源读取，无工程预检以外的调用。见[会话差异收口](phase3-C-widget-session-divergence-20261016.md)与[最终工具入口裁决](phase3-C-widget-tool-entry-verdict-20261016.md)。下文为该窗口之前的宿主控制调查，不代表平台整体未发现插件；不重复接管调查或在原失败会话测试。当前不启动任何入口。

## 1. 结论

**C-widget：BLOCKED；工程协议/隔离宿主既有 PASS 不变；本轮真实 ChatGPT 工具调用为0。**

用户已重新授权推进独立只读探针与真实宿主验证，不再沿用此前“项目冻结”的解释。当前执行边界仍是：必须先取得可安全操作、可观察的已登录 ChatGPT 宿主，才开启短租期 HTTPS。此次没有开启服务等待用户、创建临时平台连接、修改现有应用或生产部署。

这次新增证据定位的是**当前验收的宿主控制入口阻塞**，不是原始未挂载事件的根因。原始故障仍不能在结果转交、资源/cache、iframe或Bridge之间唯一归因。没有新证据要求修改 IsError、私有工具可见性、HTML、应用身份、缓存或连接配置。

当前生产基线为 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，原8ea14cf生命周期安全修复及v4 Follow-up已随集成版进入生产，不再以“部署8ea14cf试试看”为下一步。历史文档中“8ea未部署”的表述属于当时的独立候选，不能解释为当前集成版不含修复。

受限证据：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-final-host-access-20261016T200348/`

目录0700，文件0600。不保存Cookie、凭据、审批Token、全站HAR或未脱敏会话内容。

## 2. 实际执行与新增故障边界

| 路径 | 本轮实际观察 | 裁决 |
|---|---|---|
| Managed浏览器 | 初始无托管页；新开ChatGPT实际显示Log in/Sign up，有DOM及截图；随后释放本轮页面 | 此受控profile未登录；不代表用户本人没有登录 |
| omp relay | 服务可达，但扩展never connected | 未取得可接管用户页；未安装扩展或更改配置 |
| Tern | 缺少TERN_PANE_SOCKET/TERN_PANE，实际调用报不可用 | 无此宿主通道 |
| 原生Chrome现有监听 | PID754监听127.0.0.1:9222；实际browser.open连接超时，/json/version返回404 | 端口存在不是CDP可用证明，未启用debug flags或重启浏览器 |
| 原生Chrome Apple Events | 禁止弹窗的权限查询返回0，找到一个现有ChatGPT tab | 是已有浏览器控制权限，不证明登录或Widget可观察性 |
| 页面JavaScript | Chrome明确返回错误12：“通过AppleScript执行JavaScript的功能已关闭” | 未打开Allow JavaScript from Apple Events，不绕过设置 |
| 原生AX | 已有AX权限；一次观察仅取得另一Chrome窗口的toolbar/tree，没有ChatGPT iframe/Bridge证据 | 不把泛化OS控制能力冒充有效宿主调试；未继续操作其他页面 |
| 独立原生检查窗口 | Apple Events创建专用/plugins窗口后返回ID147641363，后续查询该ID不存在；最终exists=false | 窗口消失原因未建立；没有据此猜测登录、平台或代码缺陷，也未循环重建 |

没有读取Cookie、登录存储或Keychain，没有导入登录态、改变浏览器安全选项、登录或代替用户批准真实能力。本轮也没有向ChatGPT发送测试消息。唯一有意义的下一步仍是一个已就绪的账户操作窗口，而不是再产生同类服务端成功记录。

浏览器工具的`targets(app.cdp_url)`与文档所述的目标枚举行为不一致，已通过工具问题通道报告；实际CDP连接和/json/version也分别失败，所以未把这一个工具枚举问题当成唯一阻塞或继续猜测WebSocket地址。

## 3. 当前官方规范与实际源码裁决

本轮重新读取的官方页面：

- [Connect and test your plugin](https://developers.openai.com/plugins/deploy/connect-chatgpt)：真实验证通过ChatGPT Plugins添加custom MCP server、安装并在新会话选择插件；HTTPS或Secure MCP Tunnel均可。API Playground可观察payload，但不替代组件宿主验收。
- [Add UI to your MCP server](https://developers.openai.com/plugins/build/chatgpt-ui)：ChatGPT实现标准MCP Apps桥；新UI推荐ui/*，既有window.openai兼容别名仍可用。data/render解耦是设计建议，不是当前九入口无效的证据。
- [Reference](https://developers.openai.com/plugins/reference)：toolResponseMetadata保留call_tool_result/mcp_tool_result及隐藏_meta；window.openai.callTool和set_globals仍有合同。平台自身confirmation未完成前toolInput可以为空，不能将其与CodeBridge业务Policy审批混为一谈。

对照`internal/daemon/mcpapprovaltools.go`与`approvalwidget.html`：

- 九个业务入口使用`_meta.ui.resourceUri`与outputTemplate指向canonical v4；resource MIME为`text/html;profile=mcp-app`，空网络/资源CSP；v2/v3只保留精确读取alias。
- `approval_decide`、`approvals_pending`及`events_wait`的app-only合同保持；没有新增模型工具或把审批决策交给模型。
- approval_required仍是JSON-RPC成功result中的业务isError=true，token仅在受保护_meta中。既有线级/Schema证据复用，未再次创建生产审批或重跑等价探针。
- 生产HTML使用window.openai兼容桥；独立widget_probe使用官方标准桥。没有证据认定当前ChatGPT没有兼容别名，也不能宣称生产HTML已跨所有纯标准宿主互操作。
- 旧functions.exec外层RuntimeException不是原生宿主的原始result、iframe或Bridge证明。没有官方保证可从该包装推导“Widget一定支持/一定不支持”。

因此**不实施推测性源码修改、不重建、不生成新生产候选**。原来已通过的生命周期、重复决定、不确定结果、Once与Follow-up安全隔离验收均保留，不重复运行。没有把缺少本轮真实回调证据包装成新安全PASS。

## 4. 已完成的有效工程收口

只做静态就绪性与关闭状态核验，没有重复basic-host或MCP完整回归：

- 保留的官方probe源码、HTML、bundle、package及官方锁文件与既有验收散列一致；临时HTTP探针HTML/bundle/widget.mjs与basic-host通过版本相同。
- HTML SHA-256仍为`e088b61db73efa2329d9646006350f74138b64073aaea737a72729e0c2006b50`。固定唯一工具widget_probe、空输入、成功WIDGET_PROBE_OK、标准Bridge及bootstrap/bridge/input/result四阶段保留。
- 复核已有临时入口精确随机路径、loopback、方法/工具/资源白名单、32KiB限制、rate limit、租期与独立宿主退出合同；配置缺失时不能自行运行。没有将仅适合无敏感短时探针的URL能力凭据推广为生产认证。
- 保留原lease/supervisor源与官方basic-host 2.0.3构建、真实iframe/Bridge通过证据。恢复运行时依赖、下载已锁定cloudflared及生成全新租约只能在账户窗口就绪后进行，不复用过期地址或旧访问路径。
- 安装的App/Probe/Daemon及B摘要仍匹配最新已批准生产记录。没有重新调用生产health、资源、审批或Files来重复C-core验收；本结论不冒充新一轮生产运行资格验证。
- 查阅当前V2 Roadmap和工程backlog：本次批准的集成源码/生产交付已完成；C-widget/真实Follow-up、OS banner、真人观察与远程CI仍分轨。P20仍DRAFT。旧Manager OAuth、legacy helpers和通用维护backlog不能被自动解释为本轮新增实施目标。没有为保持忙碌而实现无关项目。

## 5. 最小的一次真实宿主窗口

**当前没有可复制的有效HTTPS MCP地址；这是未启动租约的明确状态，不是再次遗漏地址。** 不提供过期URL、空地址或伪造预留域名。

用户实际准备测试时，最小手动路径为同一窗口完成以下操作；若届时已有可控登录通道则由Agent执行，不重复索要普通授权：

1. 用户告知“现在可以进行一次ChatGPT Widget测试”，并在自己的已登录ChatGPT Web中准备好操作。无需提供密码、Cookie或审批Token，也不要求启用Chrome Apple Events JavaScript或修改生产应用。
2. Agent才启动既有隔离probe和短时HTTPS入口；独立到期关闭，预检TLS/initialize/list/read及固定响应后，**直接提供完整非空`https://…trycloudflare.com/<全新随机路径>/mcp`和准确截止时间**。完整地址只直接交操作人及受限记录，不写入Git；不让用户编辑模板或拼接片段。租期上限沿用已有受控短窗口，无就绪操作不启动。
3. 在[ChatGPT Plugins](https://chatgpt.com/plugins)加号 → Add custom MCP server，建立一个独立临时`CodeBridge UI Probe`，粘贴完整地址，No authentication，按平台提示创建/安装。不要选择、刷新或编辑现有CodeBridge Native Files。
4. 新会话@选择临时探针，只发送一次：

   > 仅调用此临时应用的widget_probe一次，并显示它返回的组件。不要调用其他应用或重试。

5. 只需返回该次组件或错误画面；卡片若显示，保留WIDGET_PROBE_OK及bootstrap/bridge/input/result四个布尔值。无需截图生产Schema或反复操作插件详情。Agent收集自身trace和可获得的接收端资源/iframe/console证据，然后立即关闭公网/临时服务并核验；删除的只应是这个临时连接。

平台创建/扫描自身是否调用工具必须先从trace建立基线；不得把那类调用或Agent预检计为真实会话调用。会话只允许一次widget_probe，没有自动重试、生产审批、私有决策、Browser/Computer/Agent或Files权限。

判定保持既有分层：无工具请求→发现/路由入口；成功result后无可确认UI→结果到挂载链（无resources/read可能是cache，不能单凭缺请求归因）；iframe有而bootstrap无→加载/CSP/脚本；bootstrap有而bridge无→初始化；bridge有而input/result无→数据转交；四项全true只证明这个ChatGPT标准探针通过。随后才能设计正式CodeBridge兼容别名、isError及app-only回调实验，不能把基础探针成功直接标成C-widget全PASS，更不能让Agent自我批准真实权限。

## 6. 清理与最终状态

- 本轮新公开入口、新probe进程、新launchd job、临时平台App均为0；没有可用URL、自动续期或等待用户在线的服务。
- 上一轮job`com.codebridge.widget-public-trial.1792124055322383000`仍不存在；此前61528/61624及basic-host65460/65461/65462均无监听；旧lease.json/cloudflared执行文件仍已移除。
- 本轮managed登录检查tab已释放；创建的原生检查窗口最终不存在。未关闭、重载或修改用户原有ChatGPT标签页及其他浏览器窗口。
- 本轮一次性AX观察脚本在归档后移除；截图与最小结构化证据受限保留，不是运行服务。
- 生产Daemon/Tunnel/App/DB/Docker/Files授权、D-R、原应用身份没有变更。没有push或新增候选。

**最终：BLOCKED，而非已证实产品协议缺陷。** 唯一需要用户参与的是一个确实就绪的已登录ChatGPT测试窗口中的临时插件安装与一次调用；其余已可自主完成的准备和证据收口均已完成。不以此阻塞重新打开已PASS工程测试，也不靠扩权、重部署、刷新现有连接或重复审批猜测根因。
