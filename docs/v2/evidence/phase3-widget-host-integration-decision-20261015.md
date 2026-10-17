# ChatGPT 原生审批 Widget：宿主集成调查与技术裁决（2026-10-15）

## 裁决

**调查完成；C 仍 BLOCKED，D 不具备准入条件。生产保持不变。**

**后续推进顺序已调整：** 用户随后要求优先收口本机审批可用性，不再重复 E1 或靠提示词尝试绕过 exec。本文保留宿主调查事实和历史实验建议；当前执行依据为 [本机审批可用性设计](../approval-availability.md) 与 [隔离验证证据](phase3-approval-availability-design-20261015.md)。Widget 宿主仍 OPEN，本机审批不能冒充远程 PASS。

1. CodeBridge 的 MCP 数据/控制调用链已经验收；**当前实际会话的 MCP Apps 呈现链尚未建立证据闭环**。真实失败经过 `functions.exec`，不是已经确认的直接 Widget 宿主调用。不能把它判成“ChatGPT 全局不支持 Widget”，也不能把 `@` 选择视为已经切换到可挂载入口。
2. 已观察到编排层异常包装，但**不能证明包装器丢弃 `_meta`，不能唯一归因于 `isError=true`**。本次原始响应、接收端栈、缓存描述符和 iframe 生命周期均缺失。当前不改 IsError、HTML、Bridge、Tunnel 或应用配置，不重新部署。
3. 近期优先验证**现有应用、现有 Tunnel 的实际宿主/路由/缓存合同**，而非再产生一条同类审批请求。只在取得新的判别证据后最小修复。
4. 长期不应把关键审批的可用性仅依赖远程 Widget。**复用已有签名 CodeBridge.app 本机审批作为可靠的人类入口，Widget 作为可选远程入口**；两者继续进入同一审批服务、Policy 和记录。它是设计建议，不是本轮实施，也不替代真实 ChatGPT Widget 验收。
5. 九个业务工具统一绑定审批模板是现有兼容性修复，不适合作为长期呈现分工。普通结果会选择同一模板，`requestClose()` 不保证消除宿主卡片。完成宿主定位/替代入口验收前不仓促解绑，更不新增模型审批权或将 token 放入模型上下文。

## 1. 调查范围与证据等级

本轮只读核对源码、现有记录、官方规范及本机健康/SQLite Oracle；没有新建 Session/审批，没有重试历史审批，没有执行任何 MCP tools/call 或新增 resources/read，没有启动 App、Browser、Computer、Agent，没有刷新应用、重启、构建或修改生产。没有读取/保存凭证正文、审批 token 或完整受保护 `_meta`。没有执行 D 或 push。

- **事件事实**：用户真实页面/调用入口确认、既有日志和只读数据库记录。
- **实现事实**：当前发行源码、SDK 和运行客户端自报修订对应的公开源码。不能代替该事件原包。
- **官方合同**：本轮读取的主文档；不自动等于特定账户、会话或代码调用路线已经实现该合同。
- **[INFERENCE]**：候选解释、优先级和架构判断。明确保留反证条件。

相关既有证据：
- [生产更新与 C 验收](phase3-production-widget-C-20261015.md)
- [正式候选及隔离验证](phase3-approval-widget-release-candidate-20261015.md)
- [原事件只读调查](phase3-chatgpt-widget-missing-20261015.md)（其中“实际 receiver 未知”已由本报告补充，历史原包仍未知）
- [生产 A](phase3-production-A-fresh-db-20261015.md)、[生产准备](phase3-production-preparation-20261014.md)。不重做 A/B。

## 2. 当前状态与真实事件

本轮只读观测时间：`2026-10-15T09:28:55.960562Z`。

| 对象 | 本轮事实/证据 | 边界 |
|---|---|---|
| 统一主 Daemon / Tunnel | PID `53704` / `53714`；版本 `13fda230b1e818c25d350ba542995dca8aad3725`；schema 6；Tunnel restarts=0 | 当前诊断，不重新进行发行验收 |
| TCC guard | safe=true；Screen Recording / AX / Input Monitoring preflight 均 false | Daemon 的结果，不冒充当前 App 的 OS 授权状态 |
| Files | remote_ai=true，local_mcp=false，generation=1 | 没有调用 grant 或迁移授权 |
| 实际应用 | 用户确认 CodeBridge Native Files，`asdk_app_6acecc3b5d488191912cbdf8414eacf2`，DEVELOPMENT | 当前平台缓存/连接详情未直接取得 |
| 原 Tunnel | `tunnel_6ace4001a774819190343c58e84f70c0` | 不新增、不改绑定 |
| 目标审批 | `apr_55cd5f4f7719`，Session `ses_032d06db9a2048274c6ed354c3be884d`，verb=browser.browse，原 channel=remote_human | DB 仍 pending/decided_at=0 不代表 token 有效；10 分钟 TTL 早已结束 |
| 执行 Oracle | 目标审批关联 Grant=0；BrowserSession / ComputerSession / Run 均 0 | 证明未形成上述持久执行记录，不外推所有外部副作用 |

### 唯一真实失败的正确分类

- 入口明确为 `functions.exec → tools.mcp__CodeBridge_Native_Files__browser_start`，只调用一次。
- `2026-10-15T07:34:18.443Z` 持久化审批请求；服务端请求创建 **PASS**。
- 既有 Tunnel 日志在相同窗口完成转发和控制面 HTTP200 交付，无 dispatcher failure/timeout；控制面交付 **PASS**。日志没有 tool/approval ID，跨层关联是时间关联，不是原包端到端 trace。
- 外层 `INVALID_ARGUMENT / RuntimeException: Error calling MCP tool`；内层可见 TextContent `approval_required: policy_ask`；编排异常包装 **已观察**。
- 页面无 Widget；原生宿主渲染、隐藏 metadata 到达 iframe、app-only 回调、真人审批 **未验证**。
- 后续新会话 `@` 选择正确应用并要求直接 health，模型回复只能走 exec，未调用工具。它证明该尝试没有取得独立入口；**模型自述不能证明产品不存在该入口**。
- 原审批有效截止约 `07:44:18.443Z`；不重放、不重新签发 token、不尝试在 App 中决定它。只读 SQL 不触发 lazy expiry sweep。

## 3. 七层调用链：证明了什么

| 层 | 已确认 | 尚缺证据 / 不能外推 |
|---|---|---|
| 1 Daemon Tool/Resource | browser_start 在 Policy ask 时返回 approvalRequiredResult，位于真实 startBrowserSession 之前；现有隔离测试证明 nil Go error、IsError=true、token-only `_meta`；服务器有 v2 descriptor/resource | 事件入库不能证明随后 typed-output 序列化/Schema 校验没有失败；未存原 JSON-RPC |
| 2 本机 Tunnel transport | 控制面接受交付；对应自报修订源码通用转发 JSON-RPC response，未见 CallToolResult.IsError 分支 | 不证明运行字节与源码可复现一致，也不证明托管接收层/编排器原样传递 |
| 3 Platform Tunnel/App 关联 | 正确现有 ID 已完成真实 health 和 Files 调用 | 数据调用不等于此 App 链接启用了相同 UI 宿主；缓存及连接属性仍需平台页核对 |
| 4 ChatGPT 发现/路由 | 新工具被发现，实际 browser_start 被调用 | 名称出现不证明缓存含 resourceUri；`@` 不保证路由绕过 exec |
| 5 functions.exec | 当前事件真实经过它，并呈现异常包装 | 谁把 result 转异常、是否保留隐藏 `_meta`、是否传递 appContext/resourceUri 均未捕获 |
| 6 Widget Host/iframe/Bridge | 官方 ChatGPT 支持 MCP Apps；本地 HTML/桥接隔离测试通过 | 当前事件 iframe 是否创建、resources/read 是否发生、CSP/资源状态、canonical result 是否送达均未知 |
| 7 UI-only 回调 | approval_decide / approvals_pending / events_wait 描述符为 app-only；服务端授权仍独立执行 | 平台实际对模型过滤及 iframe 回调须真实宿主验收；不能由 tools/list 总数推出 |

### 本机 Tunnel 转换假设的进一步收缩

运行客户端自报 `0.0.15+a390c168ff1b2d14e73a95991c186c6aba3ff5a0`。`go version -m` 确认其模块路径为 `github.com/openai/tunnel-client`，没有 vcs.revision 可据以建立可复现源码证明。

对照该自报修订的 [processor.go](https://github.com/openai/tunnel-client/blob/a390c168ff1b2d14e73a95991c186c6aba3ff5a0/pkg/dispatcher/internal/processor.go#L875-L1007)：`forwardResponses` 接受通用 `*jsonrpc.Response`，`jsonrpc.EncodeMessage(response)` 后封装/交付；没有按业务 `isError` 转成 RuntimeException 的分支。[forwarding_transport_impl.go](https://github.com/openai/tunnel-client/blob/a390c168ff1b2d14e73a95991c186c6aba3ff5a0/pkg/mcpclient/forwarding_transport_impl.go) 同样不是 iframe 宿主；其 HTTP/JSON-RPC error 路径不等于 result.isError。

**结论仅为源码证据降低“本机客户端有意转换业务错误”的优先级**；没有事件原包，不能宣布 Tunnel 全链绝不改变 metadata。

### 仓库插件配置不是实际平台应用

`deploy/agent-plugin/README.md` 明确包是 candidate、未安装；`.app.json` 仍是 `asdk_app_6ab63d167fbc819180d2386919fa3370`，不是本次 Native Files App。`plugin.json` 的 Read/Write/Execute 是包/界面声明，不是已证实的 Widget enable 开关。所审包没有要求 functions.exec 的指令。

因此不通过修改/安装此旧包来“修复”当前托管 App，也不能把旧 ID 当作平台缓存漂移的证据。

## 4. 官方规范裁定（2026-10-15 查阅）

| 问题 | 官方合同与结论 |
|---|---|
| ChatGPT 是否支持 MCP Apps | [UI 指南](https://developers.openai.com/plugins/build/chatgpt-ui.md) 明确 ChatGPT implements MCP Apps；[客户端矩阵](https://modelcontextprotocol.io/extensions/client-matrix) 列出支持。不能据一个代码调用入口失败推翻全产品支持 |
| 宿主条件 | [Apps stable spec](https://raw.githubusercontent.com/modelcontextprotocol/ext-apps/main/specification/2026-01-26/apps.mdx) 定义可选 `io.modelcontextprotocol/ui` 能力（含 MIME）；支持宿主依据 `ui.resourceUri` 呈现资源、通过 resources/read 获取内容并可缓存，然后在 iframe 中转交工具结果和桥接消息。普通 MCP 客户端可以只返回文本 |
| 应用声明 | tool `_meta.ui.resourceUri`、`ui.visibility`；resource MIME `text/html;profile=mcp-app` 及 ui.csp 等。[插件配置](https://developers.openai.com/plugins/build/plugins.md) 连接集成，不提供一个公开的通用“开启 Widget”manifest 开关。不要发明字段 |
| @ / 连接类型 | [连接指南](https://developers.openai.com/plugins/deploy/connect-chatgpt.md) 记录安装现有连接后新会话 `@` 选择；产品也允许隐式选择。它是选择入口，不是 iframe 保证。Tunnel 支持私有自定义连接；[官方 Tunnel 指南](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels.md) 明确 transport only，不应无证据换成公网或新应用 |
| app-only | 稳定规范要求宿主不向 agent 的工具列表加入无 model visibility 的工具，app 可调用同服务器允许 app 的工具。保留三项 app-only。[参考](https://developers.openai.com/plugins/reference.md) 仍支持 widgetAccessible 兼容字段；模型可见性不是后端授权替代物 |
| 私有工具带 resourceUri | 稳定规范自己有 app-only + resourceUri 例子；没有普遍禁止。此前平台“private tools cannot render widgets”是实际平台观察，**不是 MCP 普遍规则**；当前去除回调 renderer 仍合理，不因此向模型开放回调 |
| 隐藏 metadata | OpenAI 参考规定 content/structuredContent 给模型和组件，result `_meta` 只给组件；[2026-05-27 changelog](https://developers.openai.com/plugins/changelog) 说明 toolResponseMetadata 保留 canonical envelope 和 hidden `_meta`。这描述真实宿主合同，不保证 exec 投影也保持它 |
| IsError | [MCP Tools](https://modelcontextprotocol.io/specification/2025-11-25/server/tools#error-handling) 区分业务错误 `result.isError=true` 与 JSON-RPC error。未找到 OpenAI 对所有实际调用路线的 error-result 挂载特例/保证；Apps 的一般呈现合同没有给出 isError 除外规则。**既不能断言必须清除它，也不能断言此入口必定渲染** |
| 平台确认 vs CodeBridge 审批 | 官方“审批后发送 tool-input”的说明属于宿主自己的调用确认生命周期，不能直接套到 CodeBridge 返回的 approval_required / Policy Gate |
| Bridge | OpenAI 推荐标准 `ui/*` postMessage，仍明确保留 window.openai 兼容别名。当前 HTML 使用兼容桥不构成已证实缺陷；iframe 尚未观察到之前，不优先迁移 Bridge |
| functions.exec | 未取得它对 iframe/appContext/hidden metadata 的公开合同。[程序化调用指南](https://developers.openai.com/api/docs/guides/tools-programmatic-tool-calling.md) 的程序输出合同不是 Widget 挂载保证。不能把其他产品的 Code Mode 实验性说明直接当成本事件调用栈证明，也不能武断说 exec 必定吞 metadata |
| 缓存 | UI 指南要求把 resource URI 当 cache key，破坏性 HTML/JS/CSS 变更应升 URI。v2 已做到。[review 指南](https://developers.openai.com/plugins/deploy/app-review.md) 的“最长一小时”指同 URI 资源内容缓存，**不证明当前 DEVELOPMENT 自定义连接的描述符何时刷新** |
| 调试 | [troubleshooting](https://developers.openai.com/plugins/deploy/troubleshooting.md) 分开排查描述符、组件资源、CSP 与 UI 状态；无本机资源访问日志不能证明 ChatGPT 没发 resources/read，因可预取/缓存 |

官方 Developer Mode 特定页面本次读取受 404/403 限制；不依据未读页面补充产品承诺。社区帖子、模型回复不作为规范依据。

## 5. 候选原因及证据强度

| 原因 | 当前强度 | 裁决 / 判别条件 |
|---|---|---|
| 当前编排路由没有把调用关联到 UI 宿主 | 优先假设 [INFERENCE] | 唯一真实调用经过 exec，且没有宿主证据；若同次直接应用调用获得 appContext/resource + iframe 可证实差异。仅模型拒绝直接调用不够 |
| isError 被某个上层包装成异常并丢 metadata | 包装已观察；丢失与因果未证实 | 需要 result/error 分类、isError、meta 存在布尔及接收端栈；不可现在改语义 |
| 实际平台缓存缺少 v2 descriptor | 未排除 | 核对实际 App 的缓存字段/扫描信息；线上 tools/list 不是平台缓存 |
| 资源加载/CSP/Bridge 失败 | 未排除 | 需 iframe 与资源状态、CSP 报错；未挂载前不能归咎 bridge；缓存意味着没有新 read 也可能合法 |
| 服务端 typed-output/Schema 序列化失败 | 低优先级、未排除 | 源码与真实 MCP 客户端隔离回归支持正确 result，但事件原包缺失 |
| 本机 Tunnel 专门转换 isError | 源码证据不支持，低优先级 | 已检查自报修订通用转发；托管接收层、运行字节及事件原包仍有观察边界 |
| 整个 ChatGPT 不支持 Widget / Tunnel 一律不支持 UI | 不成立的现有结论 | 与官方 host/transport 合同不符，不能从本事件推出 |
| 审批后端拒绝创建、调用未到 Daemon | 已排除到事件范围 | 目标审批及 journal 已存在、未形成 grant/执行记录 |
| 当前服务器没有 v2 resource 或仍把审批回调向模型公开 | 被既有线上目录证据反驳 | 不等于实际平台缓存/模型过滤已验收 |

**无法唯一确定包在哪一层被转为异常；可确定的是当前验收缺少 Widget 宿主集成证据，而不是已证明服务端协议错误。**

## 6. 审批架构合理性与现有本机入口

### 6.1 已有可复用能力，不新建审批系统

- `desktop/macos/Sources/CodeBridgeApp/MenuBarController.swift:187-268` 已有 Approvals 菜单，显示 verb/selector/expiry，真人点击 Approve（Once/Session/Always）或 Deny。
- `DaemonClient.swift:94-150` 拉取 runtime.health.approvals，并通过签名 App Host IPC 发 approval.decision。
- `internal/daemon/approvalipc.go:45-61` 再检查 app role + SignatureVerified；调用同一个 approvalService.decideLocal。
- `approvalservice.go:294-299,350-418` 的 local_ui 决定从持久记录取 verb/selector，绑定 Session，写同一审批/Grant/journal，并使该审批现存远程 token 失效。**本机路径依赖签名 App + 真人动作，不传远程 token；这不是复制 grant 或另造 token 信任链。**
- local_ui 的合法权限高于 remote_human（可 Always 等）。因此它不是透明“原远程回调”：后续测试只允许精确目标、Once / Deny，不能默默扩大作用域；现有摘要无 channel，需在本机可用性验收/未来增强时明确来源。

### 6.2 为什么本轮不能顺便打开 App 验收

当前进程检查未发现 `/Applications/CodeBridge.app/.../CodeBridge` 运行。`AppDelegate.swift:25-45` 启动时装配菜单后会调用 engine.startMonitor 和 hostStateReporter.start；`TapMonitor.swift:55-86` 尝试建立鼠标/键盘 listen-only session tap；Reporter 可更新 daemon 持久 host_state。正常启动不自动执行 DaemonInstaller，但**不是“只读、无副作用”动作**。

本轮没有启动 App，也没有改 TCC。签名 CLI `--runtime-health` 虽不启动菜单/tap，daemon 的 runtime.health 会列 pending 并触发过期清扫/写 journal，同样不当作纯只读探测。只读 SQL 足够调查。

### 6.3 现有入口的实际限制

- 列表从菜单打开/手动 Refresh 拉取，不是新请求立即弹窗；创建审批时没有对应推送提示，不能承诺用户自动看见。
- `DaemonClient.pendingApprovals` 捕获错误返回空列表，daemon 不可达与真正无 pending 的 UI 无法区分。
- App 摘要缺少 channel；local_ui 有更强作用域。将它正式作为核心入口前需接受/修正这一呈现限制，不能以 remote_human 的限制代替本机实际限制。
- 历史审批已过期，不能用它验证成功决定。
- once grant 仅授权操作原子消费；现有创建路径对 once 不设置 TTL。**若 Allow 后禁止执行能力，它不会因为叫 once 就自动消失。** 没有已确认可用的外部 revoke/session-close 清理入口，因此新的生产 Allow 测试之前必须确定并授权可审计的非执行式清理办法；不能通过启动 Browser 消耗它、直接 SQL 删它、重启冒充清理。

### 6.4 技术选择

[INFERENCE] 核心安全控制继续在 Daemon Policy + 审批服务，而不是 iframe 或模型。可用性由本机可信人类入口兜底；远程 Widget 不可用时 **fail closed**：请求明确 pending/到期、提示可信本机查看，不自动批准、不重试业务调用、不把 token 改放文本。远程入口有价值，但不能是唯一的人类决策入口。

官方建议 data/render 分离。九个业务入口都绑定模板会在普通成功与普通拒绝也选模板，现有 HTML 能隐藏按钮/给中性信息，但无法保证宿主没有空卡片/残留 chrome。不要靠零高度/伪造成功消警告。后续若改为专门 render 入口，模型只能请求呈现 token-free approval ID；受保护 token 必须由可信宿主/组件通道绑定当前审批，仍不能让模型取得决定权。这会涉及目录与 token 水合协议，**不是本轮默认最小改动**，也不在未验证宿主时先开发它。

## 7. 方案比较与推荐顺序

| 方案 | 代价/适用条件 | 风险与决定 |
|---|---|---|
| 现有 App 的真实缓存/宿主/路由核对 | 最小；先看现有平台详情和历史调用，无新生产请求 | **先做**。不承诺换一句提示词即可绕开 exec |
| 修复实际缓存/连接声明 | 仅发现 App 缓存缺字段或绑定错误时，复用原 ID，批准一次最小刷新/修正 | 当前无证据，不预先刷新或修改旧 portable 包 |
| 保留 envelope 的适配修复 | 必须证明可控适配器做了错误转换；平台私有实现交厂商定位 | 不开发常驻代理，不假设可修改 OpenAI 编排器 |
| 调整 pending 的 IsError 语义 | 仅在同宿主受控成功/错误对照证明错误结果受抑制后 | 不能伪装能力执行成功；仍需源码审核、隔离回归、签名候选和另行部署批准。当前不做 |
| 复用签名 App 本机审批 | 已有通路，最少新信任面；需明确 App 运行副作用、来源/空列表问题及 Allow 清理 | **推荐的可用性方向**。与 Widget 验收分开；不把 local_ui 当 remote_human PASS |
| 修改 Bridge | 仅在 iframe 已挂载、桥接消息缺失且真实证据指向它时 | 当前兼容 API 有官方支持，不优先迁移 |
| 新建独立 Web 审批 UI/新 Tunnel/新应用 | 新认证/CSRF/部署/数据暴露面，当前任务不授权 | 不推荐；已有本机 App，收益不足以增加维护与安全面 |

**本轮代码/生产配置变更需求：无已证实必须修改的项。** 若后续要求“不启动任何输入监测却使用本机审批”，需评估一个最小 approval-only 启动模式（复用现有视图和 IPC、不启动 Computer reporter/tap）；这是条件设计建议，需单独开发授权，不在本轮实现。若宿主可用但当前 HTML bridge 不兼容，再据真实证据修改 HTML 并升 resource URI；现在无此依据。

## 8. 最小后续实验与用户操作（本轮不执行）

### E0：先取现有平台证据，零调用、零刷新

在真实 ChatGPT 已登录界面打开 **现有 CodeBridge Native Files** 的连接/工具详情：

1. 确认 App ID、DEVELOPMENT、连接类型、原 Tunnel ID；不要点 Create、Refresh 或 Scan。
2. 若页面确实提供缓存的 browser_start 完整 descriptor，只摘录 `ui.resourceUri`、`openai/outputTemplate`、`ui.visibility` 和更新时间。页面不提供则记“不可见”，不把模型生成的工具介绍当缓存。
3. 展开原失败调用，仅记录 receiver、是否 exec、顶层 result/error 分类、isError、hidden-meta-present 等布尔和 correlation ID。若旧 Network/Console 不存在，明确“未捕获”。
4. 不导出未脱敏 HAR，不分享 Cookie/Authorization、完整 response `_meta`、token 或 DOM globals。实际平台错误可用原时间/请求关联交 OpenAI 查询。

**停止条件：** 只能访问别的 App/账号，或页面没有上述信息时，不改绑定、不反复刷新、不再问模型假装已取得直接入口。收集可见字段即可；本机调查已完成，不将全部工作退回给用户。

### E1：获批后只做一次无审批的宿主探针

优先在平台能明确识别 appContext/Widget 路由的现有应用入口调用；`@` 只是选择正确应用，不能作为路由证据。

可选最小请求是现有 `browser_start({"session_id":""})`，**需要新的明确批准**，本轮禁止执行。源码 `mcpbrowsertools.go:172-175` 在 browserReady、ResolveSession、profile staging、Policy Gate、实际启动之前返回 invalid_params，因此不会创建 Session/profile/审批或执行 Browser。使用空字符串而非随机合法样式 ID，后者可能进入 ResolveSession 创建持久上下文。只调用一次，禁止模型补全 Session 或自动纠错重试。

该探针只能测试“带 v2 renderer 的普通 error result 是否进入宿主”，不能证明 approval metadata 或成功结果。记录原 MCP/接收边界的 result/error 分类与 meta 存在布尔、iframe/资源加载/Console；不采 token。请求可能在平台参数预校验就被拒绝，此时不能视为宿主 error-result 实验。

- 若普通拒绝可渲染：证明该次路径支持 error-result UI，削弱“所有 isError 都抑制 Widget”，再考虑一次新的真实审批。
- 若有完整 result 和 v2 缓存、却无 iframe：定位路由/宿主；若有 iframe 但资源/CSP 错误，定位加载层。
- 若又只有 exec 异常、原包不可见：停止，同类请求不再增加证据，交平台定位；**不能直接宣判 IsError 或整个 ChatGPT 不支持**。

### E2：只有 E0/E1 建立有效宿主后才批准新的 request-only 审批

新建一个真实合法、无已有 grant 的独立 Session，仅请求一次；核对 Policy 仍 ask，禁止批准后重试 browser_start。真实 iframe 内显示正确 Session/verb/selector/expiry，才进入真人 Deny；Allow once 必须先有已审核的非执行清理方案。记录 app-only 回调、独立 DB/journal/Grant Oracle 和零 BrowserSession/Agent Run。token 永不进入模型/日志/DOM。

成功与错误结果的严格 A/B 目前不能在现有九个生产业务入口无副作用地完成。若 E1 仍不能区分，真正因果对照需要**另行批准**完全非生产的无能力 probe（相同 resource，success 与 isError+无秘密 meta 标记，app-only 按钮回调；同宿主/路由/账户条件）。它可能需要隔离开发连接，**不授权建立，不替换现有 App/Tunnel，也不作为默认下一步**。本地 fixture 只能验证协议与 HTML，不能代替真实 ChatGPT。

### 本机审批的独立验收授权

如果用户选择先保障核心审批可用性，单独批准本机 App 的启动副作用和一次新审批测试，或批准最小 approval-only 模式开发。需要测试前说明 local_ui 权限较强、只用 Once/Deny、精确 Session/selector、到期/残留 grant 清理；禁止点击 Installer/卸载/凭证/Computer 功能。**本轮不要求用户执行旧审批、不自动打开 App。**

## 9. C 关闭/OPEN 与 D 准入

| 项目 | 状态 | 依据/下一步 |
|---|---|---|
| 正式签名部署、schema6、MCP32/29、Tunnel 数据链 | 已完成，复用既有 PASS | 不重建、不重部署、不重做 A/B |
| 真实 ChatGPT health、Files grant、read/edit/read + 独立 Oracle、跨能力隔离 | 已完成，复用既有 PASS | 本轮 Files 状态仍正确 |
| 后端审批创建、token/TTL/一次消费/隔离回归 | 已完成到隔离/已观察范围 | 不能冒充真实 UI/人类动作 |
| 本次请求创建、控制面交付、编排异常观察 | 已收口 | 原始包缺失作为固定证据限制保留 |
| 实际平台 v2 缓存、native host 挂载和 callback | **OPEN** | E0，必要时获批 E1/E2 |
| 真人 Deny / Allow once、真实 Scope/Session Oracle、无遗留授权 | **OPEN** | 新合法请求；Allow 先解决非执行式清理 |
| 普通成功、普通拒绝、approval_required 在真实宿主的卡片/关闭行为 | **OPEN** | 不隐瞒空卡片；不以本机 HTML smoke 代替 |
| 独立本机 App 审批作为正式可用性兜底 | 建议，尚未本轮真实验收 | 需另批 UI 启动/可能的最小修改；不能替代原 C 验收口径 |
| C 最终状态 / D 准入 | **BLOCKED / 不满足** | 用户明确要求的真实 Widget/人类审批尚缺；D 也无授权。若改验收口径须用户显式决策 |

## 10. 本地归档

受限原始调查目录：
`~/Library/Application Support/CodeBridgeReleaseSnapshots/production-widget-C-20261015T144253/host-integration-decision/`（0700；JSON/报告 0600）。

本轮新增文件：read-only-current-state.json、user-confirmed-entry-evidence.json、seven-layer-evidence.json、portable-plugin-scope.json、tunnel-source-provenance.json；本报告及结构化决策另保存副本和索引摘要。官方来源访问时间/链接纳入索引；不保存原始审批 payload、未经脱敏 HAR 或 unsafe raw HTTP。

工程文档：本报告 + 同名 JSON；在 architecture 与原事件调查中只补充状态/本报告链接，不改审批实现。本轮没有新增永久测试、运行 HTML smoke 或执行生产审批；只读实际诊断/SQL 支撑当前状态，源码/规范审查支撑技术裁决。没有 commit/push，没有生产变更。
