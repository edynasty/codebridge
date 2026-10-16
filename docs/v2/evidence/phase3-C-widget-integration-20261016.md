# C-widget 真实集成调查与最小修复（2026-10-16）

## 1. 技术裁决与边界

**真实ChatGPT验收仍OPEN；已证实的客户端生命周期缺陷有最小源码修复。** 两者不是同一个结论。当前生产仍为44a4fd568cd0ef524fee467b64d22794cae0b4b6、approval-v2.html；本轮不部署、不重启、不刷新平台、不创建生产审批、不授权Files、不执行能力、不push。C-core与D-R的PASS不受影响。

本机受限证据根：`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-integration-20261016T104902/`（目录0700，文件0600）。历史依据：[宿主调查裁决](phase3-widget-host-integration-decision-20261015.md)、[v2候选隔离验收](phase3-approval-widget-release-candidate-20261015.md)、[C-core工程收口](phase3-C-core-engineering-closeout-20261015.md)、[D-R执行](phase3-production-D-R-20261016.md)。

## 2. 原始未挂载问题：证据而非推测

| 层级 | 已证事实 | 不能推出的结论 |
|---|---|---|
| Daemon/SDK | approval_required返回nil Go error、CallToolResult.isError=true、token仅在_meta；SDK包装保留result和Meta，类型输出符合运行时生成的outputSchema | 不证明平台接收到了同样字节 |
| Tunnel | 原请求创建和控制面交付已有历史证据；通用JSON-RPC转发无已知isError特判 | 无原始端到端packet，不证明中间层未改写 |
| ChatGPT调用 | 失败入口是functions.exec→tools.mcp__CodeBridge_Native_Files__browser_start，外层INVALID_ARGUMENT/RuntimeException，内部TextContent可见approval_required | 不证明原生Widget宿主拒绝isError；也不证明ChatGPT完全不支持Widget |
| 应用缓存 | 服务端九入口具有resource链接；现有App为asdk_app_6acecc3b5d488191912cbdf8414eacf2，原Tunnel不变 | 本地tools/list不是平台缓存证据；仓库旧.app.json不是当前平台身份 |
| iframe/Bridge | HTML使用window.openai兼容接口；无标准ui/*握手实现 | 兼容接口本身不是必须改为新框架的缺陷；没有iframe/资源请求证据，无法把未挂载归因于JS |
| 本轮宿主接入 | relay监听地址存在，但扩展从未连接，实际尝试失败；可用的是独立managed Chromium | 独立Chromium不是已登录ChatGPT，不能完成原生宿主PASS |

没有新增真实请求去重复历史失败，没有修改isError或审批协议。未观察到原始MCP packet、接收端调用栈、平台缓存描述符、resources/read/CSP/iframe trace的缺口继续明确保留。

## 3. 最新官方合同核对

- [OpenAI Plugins Reference](https://developers.openai.com/plugins/reference)：window.openai.callTool、toolResponseMetadata（含call_tool_result/mcp_tool_result及隐藏_meta）和openai:set_globals仍有官方说明。部分页面直接抓取403，本轮以官方索引检索和既有完整证据交叉核对，不把摘要当作实际平台运行结果。
- [OpenAI MCP Server Guide](https://developers.openai.com/plugins/build/mcp-server)：structuredContent/content供模型消费，_meta供客户端且不应替代授权或安全存储。保留token仅在_meta及服务端实际授权检查。
- [MCP Apps 2026-01-26规范](https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx)：ui://、text/html;profile=mcp-app、嵌套_meta.ui.resourceUri、resources/read contents的ui.csp符合当前实现。visibility不含model时，宿主必须从模型工具列表过滤；app-only不是后端授权机制。
- 标准桥接要求完整ui/initialize与消息协议；本产品只使用ChatGPT兼容桥。没有仅添加未校验postMessage监听器的“半实现”，没有无证据迁移框架。对仅支持标准桥且不提供window.openai的宿主，当前实现不具备互操作性，不能声称已支持。
- 没有查到可将“isError=true绝不挂Widget”作为全局规则的可靠依据。保留业务错误语义；functions.exec是否完整保留隐藏元数据和挂载上下文仍未证实。
- 九个业务入口的renderer与三个app-only回调职责不变；可见性、MIME、CSP均不需要推测性修改。Stateless服务未按每个initialize保留UI协商，非UI宿主退化为文本；不是此次未挂载的已证根因。

## 4. 已复现与修复的产品问题

使用生产resources/read取得的原始v2 HTML，在真正Chromium中仅注入合成host/合成token；没有连接生产审批能力。

1. Allow请求未完成时，globals更新重新启用按钮；Deny可发出第二个并发决定。原始观察decisionsSent=2。
2. 决定已终态后，再一次globals更新复活旧token按钮。
3. 传输异常误称“no permission was granted”，并允许重试。实际可能是决定提交后响应丢失，不能据此断言无Grant。
4. 原回调仅按flat结果解析；嵌套结果、错误/缺失ID/不匹配状态不能当作成功。该防御修复不等同已证实当前ChatGPT实际采用嵌套回调格式。

最小修改：HTML在同一iframe内记录每个Approval的提交状态，提交后不再重发；globals更新不覆盖进行中/终态/未知态；捕获回调上下文，旧回调不能改写新审批；只显示匹配ID和决定的approved/denied，错误与未知状态使用固定文案，不反射任意返回值/token。Scope与按钮同步禁用。传输异常明确可能已提交，提示用现有签名App核对与Revoke不需要的未使用Once，不自动重试。

资源URI升级为`ui://codebridge/approval-v3.html`，避免宿主按旧URI缓存。私有工具无renderer；32/29工具数、IsError、Token、Policy、Once TTL、Session/Scope和Host IPC合同不变。

独立审查发现一次metadata-only预取被误判已完成的回归，已修正：结果存在性判断与回调解包分离；空metadata不关闭Widget。专用回归覆盖该情形。页面重建仍不等于客户端永不重试保证，最终防重放仍在服务端。

## 5. 验证与候选证据

源码回归入口：`node --test internal/daemon/approvalwidget.test.cjs`，Node内置test/vm，无新增框架/依赖。执行真实内联脚本，合成DOM只用于确定性状态测试；真实浏览器表面另行验证。覆盖并发更新、终态、晚回调/换审批、丢失回复、嵌套拒绝、错误ID/状态、token不入DOM、缺少隐藏数据、预取与普通结果的关闭行为。

原生产HTML的before回归失败；修复后的回归及真实Chromium结果分别归档regression-before.log、regression-after.log、browser-after.json与widget-uncertain-reply.webp。原始浏览器故障值见old-widget-lifecycle-reproduction.json与old-widget-transport-reproduction.json。上述均real_ChatGPT=false。

完整测试、独立复审、精确源码提交与签名候选身份以本文件后续验收记录及受限manifest为准；未把隔离通过写成真实ChatGPT通过。

## 6. 平台配置裁决与最小下一步

目前没有证据要求改App注册、Tunnel、授权类型、CSP或新建连接。若后续获批部署v3，平台只需对**同一个现有应用**更新一次元数据，并核对九入口引用v3、三个私有工具不带renderer且不进入模型上下文；刷新不等于渲染成功。

**先补一次无生产能力执行的宿主证据，而非又一条browser_start：** 在已登录ChatGPT中打开现有CodeBridge Native Files应用的管理/开发详情，只读查看实际32工具描述符、browser_start资源URI、app-only可见性，以及平台是否提供真实UI预览/直接宿主调试入口。仅报告界面实际有的功能，不假定一定存在Preview按钮。可以返回脱敏截图或字段；不得导出含token/cookie/bearer的HAR、原始隐藏_meta。当前生产预期v2，不应把候选v3当作已上线。

如果界面没有可操作的原生宿主入口，保持OPEN；不再用提示词强迫模型绕过functions.exec。若确有入口，下一次有判别力实验才是：在受控窗口、经另行授权的新合法无Grant Session，仅一次request-only请求，捕获“原生入口/描述符版本/JSON-RPC result而非error/isError存在/_meta键存在（不记录值）/resources-read/iframe/bridge/私有callback”的布尔证据。先Deny；不重试执行能力。任何入口仍为exec、未知Policy或无法保证不执行时立即停止。不得由Agent自批。

这不是把普通工程测试留给用户，而是缺少已登录平台宿主的真实外部证据。部署和生产真人决定仍需独立授权；本轮无需用户逐项重复本地测试。

## 7. 最终验收口径

- 可独立关闭：服务端协议/可见性审查、隔离UI生命周期缺陷、确定性回归、真实Chromium修复烟测及正式候选验证（以验收附记为准）。
- 必须OPEN：平台缓存真实定义、原生宿主渲染、隐藏_meta交付、Widget app-only回调、真人决定和普通结果在实际ChatGPT的表现。
- 普通结果的requestClose是宿主可选行为，平台可保留外层空卡片；不能宣称客户端可强制清除。
- C-core/D-R保持已有PASS；旧D-R归档和共享凭证不动。当前不具备宣布最终远程集成PASS的证据；无理由借此重开已关闭C-core工程项或再执行D。

## 8. 源码验收附记

- 最终非缓存Go全量：22包通过、14包无测试，42.73秒；未启用真实Browser fixtures。日志go-regression.log。
- Node最终9/9通过；最终复审后字节已在实际Chromium重新运行，提交中/终态均disabled且只发一次；丢失回复明确未知并禁止重发；metadata-only预取0次close、保持loading。
- 独立Lifecycle审查提出的预取问题已修复并获复核关闭；Integration审查无must-fix。两者均未操作生产或执行测试。
- Go真实MCP测试复验_meta保密、工具可见性、资源读回、token单用/过期/跨Session/Scope与审计；不以fixture客户端冒充ChatGPT iframe。
- Swift/AppKit及后端未改，复用44a4fd5既有140项Swift及真实签名IPC/UI工程证据，不重复其真人步骤。
- 只读生产Oracle：Daemon52761/Tunnel52794/ApprovalsOnly53860，schema6、版本44a4fd5、MCP32/29、Grant0、审批5条；runs/browser_sessions/computer_sessions/provider_sessions/host_instances均0。B.plist摘要仍f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068。七容器均running，五个已配置健康检查者healthy；D-R受限归档仍存在。
- 新增永久回归仅Node内置测试文件；临时测试driver不进入生产，未增加自动批准开关。候选签名及启动验证在精确源码提交之后独立记录，生产不会自动升级。

## 9. 正式签名候选验收

**PASS_ISOLATED_SIGNED_CANDIDATE_NOT_DEPLOYED**。源码提交`8ea14cfba0fdc8404ed12370a02ca95d03767080`，与构建号及Daemon运行版本精确一致。目录：`desktop/macos/build/production-release-widget-lifecycle-8ea14cf-20261016/`。manifest SHA-256：`b993612a5f0f10d3ca5848a4742bd8c0852710dec7e88c2d0026763c92e9060b`。

| 发行物 | 可执行文件SHA-256 | CDHash | Secure timestamp（本机时间） |
|---|---|---|---|
| App | dc50ed6123b1930ac5b962e527210e725b299881f9bb10cae1506d3de447b2b0 | 6c68caa55fd1e7e8a67dbb102058b4e9f7778960 | 2026-10-16 11:09:52 |
| Probe | 37ea19781ebfb0d79532a774ba8bbb53551340c69dde4ab7abe4b526b5a30cc7 | 9d75d0ea350f83532821f35fc5a3d76e58a801df | 2026-10-16 11:09:50 |
| DaemonPayload及外置同字节codebridged | 534323da675ad98e4b350611b47fc8197f3fcaa6851457a3f99c34bcd33dca06 | 03f4a454d9d2754e1e1444cbec75c246132f4b33 | 2026-10-16 11:09:51 |

均Apple Development、Team HXAV5ALQQG、hardened runtime，严格deep签名与指定Identifier/Apple anchor/Team requirement通过；不是Developer ID或公证发布。manifest附完整Bundle文件摘要。没有重签当前生产发行物。

- 签名Daemon经独立临时launchd执行现有unified-smoke：19项PASS、4个外部gate明确BLOCKED（该命令本身不验证真实App/Browser/ChatGPT），所有私有资源已清理。
- 另外独立运行签名候选，真实MCP32/29、九入口v3、三个app-only无renderer、resources/read真实字节/MIME均通过；将URI还原为v2后全部远程描述符与当前生产逐项相等，本地完整描述符相等。HTML SHA：`d009d9be6d11c2e0166a90229b444d91953564fce47cee590f8338d959418d3b`。
- 新隔离schema6、integrity=ok、FK=0、Approval/Grant/Run/Browser/Computer/Provider全0。
- 另行通过签名App的现有`--runtime-health`/`--runtime-command ping`连接独立临时launchd的**物理外置**签名Daemon，真实双向签名Host IPC及Runtime通过，TCC screen/AX/listen全false、safe=true、host reporting=false。只运行早期CLI分支，没有普通App/审批UI/ComputerEngine。
- 验收夹具最初误用Bundle内DaemonPayload，签名App正确以“非物理外置Daemon”拒绝；改用完全同字节的外置候选后通过。没有改弱peer guard、没有重新签名。最初一次codesign读取器遗漏literal requirement前缀亦已在读取器更正，不涉及产品修改。
- 隔离进程、临时launchd job、数据库与浏览器页均已清理；候选、脱敏证据与D-R归档保留。

## 10. 后续生产与恢复合同（仅计划，未执行）

候选修复的是UI误导/重复提交，不是已证实的ChatGPT未挂载根因；没有理由为它自动部署或反复刷新。当前生产仍稳定，保留现状是安全默认。

若单独批准部署精确8ea14cf候选，复用44a4fd5既有受控发布/恢复流程：重新核对空闲、pending/Once、原B摘要与唯一Tunnel、候选manifest/签名及44a4fd5恢复件；保持schema6/数据和共享key/YAML/Tunnel；停现主及App后受控交换App/Probe/外置Daemon，原B启动；严格确认版本/MCP32/29/资源v3/Runtime/TCC与Docker正常。禁止Installer、数据库初始化、旧NativeFiles恢复或D-R归档改动。内存Files授权随重启失效且不自动恢复。

失败时先终止候选可能产生的未消费Once，保留脱敏事故证据，停候选及Tunnel、确认排他，再恢复44a4fd5原签名发行物与原B；不回滚schema、不恢复v3、不自动还原内存授权。候选与回滚版本的后端生命周期合同相同，但仍需独立查Grant/Journal，不能因为源码后端未变而跳过授权核对。

平台元数据更新只能在已批准候选上线后针对原App进行一次；此前先取零调用平台只读证据。没有新原生宿主路径证据前，不重复E1、functions.exec或生产审批。最终C-widget仍OPEN，签名候选PASS不改变这一点。
