# C-widget：官方宿主与无权限成功探针（2026-10-16）

## 裁决

**官方独立MCP Apps宿主端到端PASS；真实ChatGPT仍OPEN。** 本轮已准备并实际运行一个完全独立的单工具、确定性成功Widget，验证资源解析、iframe创建和标准Bridge，不再通过生产审批或错误结果猜测挂载问题。

没有证据将原始ChatGPT失败唯一归因于入口、结果包装、资源、iframe或Bridge中的某一级。明确已排除的是“当前CodeBridge服务端资源/ask结果明显不符合已核对合同”的假设；官方参考成功探针进一步证明本地标准MCP Apps验证路径可工作，但不是ChatGPT路径的替身。

生产仍44a4fd568cd0ef524fee467b64d22794cae0b4b6。8ea14cfba0fdc8404ed12370a02ca95d03767080安全修复候选保留，未部署、未重建或重签。没有新增生产工具、审批、连接或公开入口。

## 1. 官方支持路径

- [OpenAI MCP server and UI quickstart](https://developers.openai.com/plugins/build/app-quickstart)：工具descriptor关联UI资源；组件通过ui/initialize、ui/notifications/initialized、tool-input/tool-result等标准Bridge交互，需MCP Apps宿主。
- [OpenAI Add UI](https://developers.openai.com/plugins/build/chatgpt-ui)：ChatGPT支持MCP Apps；既有window.openai兼容别名仍可用，新UI优先标准桥。
- [OpenAI Troubleshooting](https://developers.openai.com/plugins/deploy/troubleshooting)：按server/component/client分层；结构化结果但无UI时检查资源关联、MIME、CSP；浏览器控制台或Inspector日志用于资源/脚本故障。
- [MCP Apps官方测试指南](https://apps.extensions.modelcontextprotocol.io/api/documents/testing-mcp-apps.html)：使用basic-host参考实现选择工具、调用并观察sandbox iframe，控制台有[HOST]日志；不得绕过失败的官方根构建。
- [OpenAI Connect from ChatGPT](https://developers.openai.com/plugins/deploy/connect-chatgpt)：真正会话测试需可达HTTPS MCP或Secure MCP Tunnel，安装自定义连接，在ChatGPT中选择应用测试组件与文本结果。API Playground的payload测试不是已证明的Widget宿主。

没有找到官方保证functions.exec会保留或必然丢失Widget挂载语义的说明。@选择应用只是选择入口，不是绕过编排的开关。不能凭模型回答或Codex/API的其他机制推断ChatGPT当前路由。未杜撰“直接调用按钮”，没有提示词强制绕过exec。

## 2. 独立参考实现及边界

受限证据根：`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-native-host-probe-20261016T114735/`。

官方仓库：`https://github.com/modelcontextprotocol/ext-apps`，精确revision `82221c0c8ce7661efa6771c9d461511b1650495f`，SDK/basic-host版本2.0.3。锁文件npm ci和完整官方根prepare/build通过；随后basic-host的TypeScript检查及两个Vite bundle构建通过。未绕过失败构建。安装/构建日志已保留。

参考宿主只改三处网络配置：两处listen限制127.0.0.1，sandbox代理URL改为独立空闲端口。没有手工修改渲染、AppBridge、sandbox relay或握手实现。官方默认监听全接口，且默认端口已有占用，因此没有直接使用默认启动，也没有干扰占用者。

实际监听经lsof验证：宿主127.0.0.1:65460、sandbox127.0.0.1:65461、探针MCP127.0.0.1:65462；无通配地址或公网监听。未使用Docker、现有Tunnel或凭证。

首次服务启动环境解析到不满足SDK的Node运行时，Request全局不存在；使用实际Node24.20.0可执行文件的绝对路径后正常。该问题属于一次性夹具启动环境，不是CodeBridge生产或Widget根因。没有为此修改任何全局PATH/配置或降级SDK。

## 3. 探针：一个成功工具、一份自包含HTML

归档源码位于上述目录`probe/`：

- `server.mjs`：官方MCP SDK2与registerAppTool/registerAppResource；仅`widget_probe`，空输入，readOnly/idempotent=true、destructive/openWorld=false。
- 固定返回content与structuredContent：`message=WIDGET_PROBE_OK`、`probe_version=1.0.0`；没有isError，没有Token或审批_meta。
- 固定资源`ui://codebridge-isolated-host-probe/probe-v1.html`，标准MIME，空网络CSP。
- `widget.mjs`：使用官方App SDK，不注入window.openai；在连接前登记输入和结果处理器，真实app.connect()完成标准初始化。
- `widget.html`：SDK与组件已单文件bundle，运行时无外部JS/网络依赖。页面明确呈现bootstrap/bridge/input/result四个状态；全部为true才显示WIDGET_PROBE_OK。
- server仅读取固定组件构建文件并写自身诊断trace；没有任意路径、SQL、CodeBridge导入、审批接口、文件授权、Browser/Computer/Agent、控制面或外部凭证访问。

这不是新产品工具或后台服务，未加入CodeBridge registry或release。探针自身日志只记录方法、关联ID和固定阶段，不记录请求头、身份凭证或业务数据。

## 4. 真实浏览器+官方独立宿主结果

通过managed Chromium打开官方basic-host，选择唯一探针工具，只点击一次Call Tool。不是直接setContent加载HTML，不是自编兼容host，不是HTML源码断言。

| 阶段 | 实际观察 |
|---|---|
| MCP发现/调用 | 官方客户端连接Streamable HTTP，发现唯一widget_probe；服务端记录一次确定性成功结果 |
| UI资源 | 服务端记录resources/read；宿主使用正确MIME/CSP创建sandbox |
| iframe | 真实浏览器存在独立源sandbox及内层iframe |
| 脚本执行 | 内层bootstrap=true |
| Bridge握手 | 官方transport日志记录ui/initialize与ui/notifications/initialized；bridge=true |
| 输入/结果转交 | ui/notifications/tool-input及tool-result均有实际日志；input/result=true |
| 可视输出 | 实际iframe显示WIDGET_PROBE_OK，截图归档 |
| 兼容全局 | 内层window.openai=undefined；标准Bridge独立工作 |
| 控制台异常 | 0条runtime error |

核心证据：positive-stage-proof.json、reference-host-console.json、reference-host-frame-observation.json、reference-host-network.json、official-host-probe.webp、probe/trace.jsonl。均明确real_ChatGPT=false。基础诊断请求未再调用工具；探针业务调用总数为1。

这证明：标准UI资源加真实MCP Apps桥可独立完成闭环；不是“工具成功就自动拥有iframe”。也不证明ChatGPT一定提供window.openai、一定采用标准路径或一定保留编排嵌套调用的UI上下文。当前CodeBridge HTML只使用兼容桥，不能宣称跨所有标准宿主已验收；是否需要迁移须由实际ChatGPT桥观察决定，不能借这个差异猜测原始根因。

浏览器页已关闭，两项临时服务已停止。源码、构建文件、官方锁定源及脱敏日志受限保留，以便获批后复用；没有常驻监控、公开入口或新部署框架。

## 5. 现有连接为何不能安全承载这个探针

现有ChatGPT应用/Tunnel绑定的是生产统一主MCP。为了让该连接发现widget_probe，必须至少做一项：新增生产工具、改变其upstream、改变App连接目标或替换生产实例。这均违反本轮边界。

现有九个render业务入口也不能替代“确定性成功、无审批/权限”的探针：其真实结果依赖资源、Session和Policy；再次触发错误或生产审批没有新的判别价值。不能为了少建一个临时连接而影响生产或构造错误实验。

因此，真实ChatGPT的最低风险下一步是**一个独立临时自定义MCP测试连接**，指向这个已经验证过的隔离探针。它不替代或更名原App、不使用原Tunnel/凭证、不添加生产工具。当前尚未创建，必须单独批准。

## 6. 一次真实宿主实验计划（待批准）

### 精确授权范围

允许短时启动本地现有探针，使用官方文档支持的临时HTTPS转发使该**无凭证、无敏感能力**的单MCP端点可达，创建并安装一个名为`CodeBridge UI Probe (temporary)`的独立ChatGPT开发测试连接。原CodeBridge Native Files、Tunnel ID、凭证、生产资源与工具数量完全不动。

只执行一次widget_probe，返回固定成功结果；不是Browser/审批测试，不需要任何Files或Token授权。只在新测试会话观察该探针的结果、组件和相关控制台/iframe阶段；不读取其他会话、cookie、存储或账户凭据，不导出未脱敏全站HAR。临时服务不新增常驻自启。

临时HTTPS工具必须在执行时先核验本机支持参数、Host header转发、原点与loopback限制；没有必要在未批准时就暴露端口或创建连接。它只代理独立probe端口，不能代理整个主目录/生产MCP。若组织策略禁止临时连接、入口不可达或不能确保隔离，停止，不改生产补偿。

### 最少真人操作

获批后工程端自动准备可达端点和收集自身分层日志；用户只需一次安装/选择这个临时测试连接，在**真实ChatGPT Web新测试会话**请求“运行widget_probe并显示组件”。不要求说“绕过functions.exec”，不反复看Schema、不创建生产审批。

如果能通过授权的自动化通道操作该测试会话，工程端自行执行；当前relay扩展未连接，不能假装已取得已登录页面控制。若须用户操作，集中完成上述一轮并返回组件或失败画面；有可用浏览器调试能力时，只采集该无敏感探针的阶段证据。

### 一轮结果如何裁决

| 结果 | 能定位/排除什么 | 不能声称什么 |
|---|---|---|
| 服务端没有工具请求 | 当前会话的工具选择/发现/连接入口尚未到达探针 | 不能归罪HTML或Bridge |
| 成功响应已产生，但没有可确认的资源解析或iframe | 结果到UI挂载链仍被阻断；结合缓存/接收端证据判断入口或转交 | 不能仅用无新resources/read排除缓存；也不能直接说exec不支持UI |
| 资源已读取，iframe未创建或脚本未bootstrap | 挂载/sandbox/CSP/脚本加载层 | 不需要先改审批服务 |
| bootstrap=true，bridge=false | 初始化/宿主Bridge层，有具体控制台或握手记录 | 不等于所有ChatGPT环境都不支持UI |
| bridge=true，input/result缺失 | 初始化后工具数据交付层 | 不能把未交付数据当作审批Token问题 |
| 全阶段true且显示固定卡片 | 该真实ChatGPT连接/客户端支持标准UI闭环 | 原生产Widget、错误结果、app-only回调和真人审批仍未自动PASS |
| 仍只得到不可观测exec包装 | 有成功探针也未获得宿主可见链，保留接收端/路由缺口并停止本轮 | 不再次创建审批或重复提示词 |

任何失败仅允许保存证据，不自动刷新、换路由或重复调用。若第一次成功，可将它与原应用的缓存、兼容Bridge、isError路径分开比较；后续只针对已证明差异设计最小动作，不能将探针成功冒充生产C-widget全通过。

实验结束关闭临时公开入口、停止夹具，并只移除本轮新建的临时连接（需包含在批准范围）；原App/身份/D-R恢复件不动。

## 7. 8ea14cf与发布口径

保留现有正式签名安全候选，其manifest SHA仍`b993612a5f0f10d3ca5848a4742bd8c0852710dec7e88c2d0026763c92e9060b`。生命周期/不确定结果修复工程验收仍PASS，不能因宿主OPEN重开或丢弃该安全修复。

它具备独立安全补丁候选的工程质量，但尚不能称为“已解决真实ChatGPT集成的最终候选”。若真实探针显示需要标准桥或其他最小兼容调整，应在保留该安全修复基础上形成新精确候选；不临时修改/覆盖已签名8ea14cf。最终生产部署始终另交受控更新/恢复方案并单独获批。

本轮不修改产品实现或现有应用配置。没有证据要求重建生产应用、刷新缓存或改IsError。C-core与D-R保持原PASS，C-widget继续OPEN。

最终生产只读检查：44a4fd5、PID52761、schema6、Approval5/Grant0、Run/BrowserSession/ComputerSession/ProviderSession全0；原B与候选manifest摘要不变。没有触碰Docker、Files授权、原Tunnel、生产审批或共享凭证。
