# 真实 ChatGPT 审批 Widget 未显示：只读定位（2026-10-15）

## 结论

**C BLOCKED；问题已缩小到结果包装/原生UI入口/平台缓存与宿主加载之间，尚不能唯一归因。**

**后续入口确认与裁决：** 用户已确认本次经过 `functions.exec → tools.mcp__CodeBridge_Native_Files__browser_start`；后续新会话 `@` 选择应用仍未取得独立调用入口，且未发出工具调用。本文保留初次调查时的信息边界；第3节“receiver尚未知”已被该确认取代，原始 JSON-RPC、隐藏 metadata、资源加载与接收端栈仍未捕获。完整七层调查、官方合同、既有签名 App 审批复用评估、最小实验及 C/D 裁决见 [原生 Widget 宿主集成调查与技术裁决](phase3-widget-host-integration-decision-20261015.md)。本次不据此修改 IsError、重放审批或变更生产。

用户事实：版本 `13fda230b1e818c25d350ba542995dca8aad3725`，Session `ses_032d06db9a2048274c6ed354c3be884d`，Approval `apr_55cd5f4f7719`；browser_start仅调用一次，返回approval_required，真实ChatGPT没有任何Widget，上层呈现INVALID_ARGUMENT / RuntimeException。

本轮未再调用任何MCP tools/call（包括browser_start或approvals_pending），未创建审批、发起resources/read、刷新应用、重启、修改生产配置、源码或授权。只读SQL、现有日志、已有隔离证据及本机ctl health/files status用于调查。未获取或记录token、bearer及原始受保护_meta。

## 时间与事实链

| 观察点 | 事实 | 能证明/不能证明 |
|---|---|---|
| SQLite + policy journal | 2026-10-15T07:34:18.443Z写入policy.approval.requested；verb=browser.browse，channel=remote_human，属于目标Session | 请求确实到达Policy ask并持久化；不证明HTTP响应序列化完成 |
| Tunnel stderr第9295行 | 本机15:34:18记录dispatcher forwarded；request_id=`cmd_4d371ddc_8581_4100_ac48_15668bed317c`；cmd_request_id=`4e9e27a1-12e3-4024-a408-063fd7a91e05/5kql` | 与审批时间吻合；日志没有tool name/approval ID，属于时间关联，不是完整跨层ID证明 |
| Tunnel dispatcher详细health | last_start=07:34:18.390943Z，last_completion=07:34:18.7133Z；completed=8，failures=0，timeouts=0 | 没有观察到此次窗口的dispatcher传输失败；不能推出工具业务成功 |
| response-delivery详细health | last_accepted/last_completed=07:34:18.710566Z，HTTP200，accepted=completed=8，terminal_failures=0 | 控制面接受了交付；不是原始MCP body的HTTP状态证明，也不证明ChatGPT已挂载iframe |
| 生产执行Oracle | 目标审批无Grant；BrowserSession、ComputerSession、Run表计数均0 | 没有授予本次能力或实际执行记录 |
| 用户真实页面 | 没有Widget，上层INVALID_ARGUMENT / RuntimeException | 真实宿主失败；不能由异常名称单独定位转换边界 |

审批数据库原始状态仍为pending/decided_at=0；它不等价于token当前可用。源码token TTL=10分钟，预计有效截止07:44:18.443Z。只读调查不触发lazy sweep，不重新生成token或复用过期审批。

## 1. 原始JSON-RPC与isError

源码 `internal/daemon/mcpbrowsertools.go:217-232` 在gate.required存在时直接返回approvalRequiredResult，actual startBrowserSession位于其后的路径。本次禁止重试。

`mcpapprovaltools.go:61-77` 返回：

- CallToolResult.Content：approval_required文本和无token审批提示；
- CallToolResult.IsError=true；
- `_meta["codebridge/approval"]`：token及Session/verb/selector/expiry等仅组件字段；
- typed structured output：error.category=approval_required、reason=policy_ask、profile_id及token-free approval hint；
- **Go error=nil**，不是主动抛JSON-RPC error。

Go SDK v1.8.0 `mcp/server.go:419-487` 在nil error分支保留res，对typed out序列化/输出Schema校验后设置StructuredContent，再返回res,nil；`protocol.go:266-305` 明确将Meta编码为`_meta`、IsError编码为`isError`。若typed输出Schema校验本身失败，SDK仍可能返回error，因此不能单凭入库排除后续序列化失败。

已有非缓存全套回归中的 `TestApprovalRequiredResultCarriesTokenOnlyInMeta` 经真实MCP客户端检查nil客户端error、IsError=true、完整hidden metadata、token不在content/structuredContent，证明该实现路径在隔离环境可保留元数据。它不是本次生产包的抓包证据。

**本次原始JSON-RPC包未留存，无法只读恢复。** 数据库/journal刻意不存token；不应通过重调browser_start恢复。故本次实际是否为`result`且完整携带_meta，结论为**源码与已有隔离证据支持，但事件级原包未证实**。

## 2. 异常包装边界

当前生产日志只有转发/运行信息，无原始HTTP包和JSON-RPC result。精确搜索Daemon及所用SDK源码没有INVALID_ARGUMENT或RuntimeException字符串。该拼写不是此审批handler自身返回的错误格式；更像上层适配格式，但不能由此证明是平台、某个编排器或Tunnel哪一处产生。

交付HTTP200不排除body内被重新编码的错误。没有Tunnel对应响应body、平台连接层日志或编排器receiver/stack，不能认定“Tunnel吞_meta”或“isError必然导致Widget消失”。本轮不打开unsafe raw HTTP日志，因为其可能记录token。

## 3. 原生应用入口与一般MCP调用不是同一个合同

[OpenAI连接测试指南](https://developers.openai.com/plugins/deploy/connect-chatgpt) 对真实UI验收要求在ChatGPT安装/启用现有应用，使用`@`选择应用并测试组件；API Playground用于请求/响应检查。不得为调查新建应用/Tunnel。

[Responses MCP指南](https://developers.openai.com/api/docs/guides/tools-connectors-mcp) 定义mcp_list_tools/mcp_call等API输出，不承诺任意外层function/代码工具编排器都能挂载ChatGPT iframe。[稳定MCP Apps规范](https://raw.githubusercontent.com/modelcontextprotocol/ext-apps/main/specification/2026-01-26/apps.mdx) 明确UI是可选扩展，需要UI-capable host；普通MCP调用成功不足以证明有UI宿主。

**本次实际调用receiver/stack尚未知。** 如果通过通用代码执行器、批处理工具或只将MCP结果投影成文本/异常的代理发起，原生挂载链可能根本未建立；但不能仅凭RuntimeException就断言一定如此，也不能声称所有编排调用都不支持Widget。

最小入口修复只有在证实入口问题后才成立：同一现有应用改为ChatGPT原生`@应用`直接调用，不改服务端、不更换Tunnel、不开放私有工具。

## 4. 描述符、资源与CSP

复用本轮前已实测保存的 `C-finalization/live-tools-resource.json`，没有为调查新增资源流量：

- 线上browser_start同时有`_meta.ui.resourceUri`和`openai/outputTemplate`，均为`ui://codebridge/approval-v2.html`，visibility为model/app。
- 资源MIME `text/html;profile=mcp-app`；HTML SHA `f5a4368d149b4a65215910502bf9b584982fe4c938851d3ab29e27ac9b804c81`。
- 资源CSP connectDomains/resourceDomains均为空；HTML内联，无外部bundle依赖。
- 三项私有工具仍为app-only且没有renderer links。

**这是服务端目录，不是平台缓存。** 当前未取得实际App缓存的browser_start描述符或扫描版本。真实发现工具名不能证明其已缓存v2模板。

Daemon资源handler无访问审计，ingress无请求method/URI日志，Tunnel转发日志也不带方法。因此没有resources/read记录既不能证明未发起，也不能排除资源已在扫描/先前调用时缓存。浏览器relay已知不可用；没有当前ChatGPT Network/Console/iframe资料。CSP错误、资源HTTP错误、iframe创建与否均为**未观察**。

稳定Apps规范允许内联脚本的限制性默认CSP；当前空外部域列表不直接证明CSP有错。若实际宿主进一步限制，须以真实console错误确认。未挂载iframe之前，不应归咎于HTML state()或window.openai桥接逻辑。

## 5. 返回合同判断

[MCP工具规范](https://modelcontextprotocol.io/specification/2025-11-25/server/tools#error-handling) 将`result.isError=true`与顶层JSON-RPC `error`明确区分。[OpenAI参考](https://developers.openai.com/plugins/reference) 规定content/structuredContent给模型和组件，result _meta仅给组件；[2026-05-27官方更新](https://developers.openai.com/plugins/changelog) 说明toolResponseMetadata在ChatGPT启动Widget时保留canonical MCP envelope及hidden _meta。

目前结构在descriptor/URI/MIME/hidden-meta层面与文档一致；IsError=true是合法MCP业务错误，并不自动等于JSON-RPC错误。官方公开资料没有给出“所有ChatGPT入口遇IsError仍必然挂载组件”的保证，也没有要求审批请求必须清除IsError。存在合法结构但特定连接/宿主不挂载的可能，必须取得真实边界证据。

**不建议现在改IsError。** 如果最终证明相同原生入口正确缓存v2且接收完整result，但仅isError结果被转换/抑制，最小候选可以把“审批请求已成功创建、能力仍未执行”建模为成功pending状态（显式executed=false/approval_required状态，token仍只在_meta），而不是伪称Browser执行成功；或修正可控适配器保留CallToolResult。此为条件方案，当前不实施、不部署，仍需隔离回归、源码审核、签名发行和一次授权真实验证。

若证实缓存旧，则只修现有应用元数据；若证实资源加载/CSP错误，只修具体已证实合同。只有iframe已挂载且布尔诊断确认bridge收不到metadata，才讨论最小桥接修复。不得为消除异常开放approval_decide或把token放进content。

## 可区分的假设

| 假设 | 当前支持 | 缺少的判别证据 |
|---|---|---|
| 编排器把isError包装成异常并省略hidden metadata | 用户观察到外层异常；服务端设计为业务错误result | 原始响应的result/error分类、meta存在布尔、抛异常的receiver和stack |
| 本次不是原生UI-capable入口 | 通用MCP可调用不代表UI；当前无调用栈 | 当时会话模式、实际tool receiver、是否`@`选中该应用 |
| 平台缓存旧descriptor或丢了renderer字段 | 服务端有v2，但平台缓存不可见 | 现有应用已缓存browser_start._meta两字段及刷新时间 |
| 资源/iframe/CSP失败 | 用户看不到Widget | 既有Network/Console中的资源状态、iframe创建、CSP错误 |
| 实际生产包在typed输出序列化/Schema等处转错误 | 入库不能证明完成响应 | 事件级原始JSON-RPC包；已有隔离回归降低但不排除此假设 |

目前没有证据需要更换Tunnel、重建应用、重启Daemon或修改授权。无Browser执行和无Grant已证实。

## 下一次最小验证步骤

### 现在只取既有证据，不触发调用

1. 展开15:34:18那次ChatGPT工具详情：提供实际tool/receiver名称、是否经代码/批量工具、完整脱敏INVALID_ARGUMENT/RuntimeException层级与request ID。不发新请求。
2. 查看现有应用工具管理页缓存的browser_start：只记录resourceUri、outputTemplate、visibility和metadata更新时间；不点击Refresh/Scan。
3. 如果现有工具详情/浏览器保留了响应，**仅人工提取布尔/分类**：顶层有result还是error、isError值、structuredContent.error.category、hidden_meta_present、approval_meta_present、token_present（只布尔，不给值）；Network/Console只提供资源URL去query后的状态及CSP报错。不要导出未脱敏HAR、Authorization、Cookie、响应_meta全文或DOM globals。
4. 若无历史响应/Network，明确记录未捕获，不重放，不从DB猜造原始包。把本地dispatch correlation交平台侧查询。

### 后续如获单独测试批准

先解决入口/缓存事实，再在真实ChatGPT新会话`@`选择**同一现有应用**，预先打开受限Console/Network，仅执行一次request-only调用；不自动重试、不决定审批、不启动Browser。可复用尚未调用的第二个有效Session，但须届时只读复核无已有grant。此轮不执行该步骤。只记录分类/布尔与资源加载；不记录token。如果已知入口完全不支持UI，先换受支持的原生入口，不做无意义的IsError A/B修改。

若缺原包而确需服务端采样，另行批准只记录方法、顶层result/error、isError和_meta存在布尔的最小诊断，绝不启用raw HTTP；不得把新的诊断框架或长驻代理作为默认方案。

## 证据与边界

受限目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/production-widget-C-20261015T144253/widget-missing-investigation/`，目录0700、JSON0600。含existing-approval-oracle、dispatch-correlation、Tunnel-current-readonly、journal-observability、served-vs-platform-metadata、previous-isolated-proof-scope及diagnostic-result。

没有重新执行测试或HTML smoke；复用隔离回归仅说明实现能力，绝非真实ChatGPT Widget PASS。未修改生产、未执行D、未push。
