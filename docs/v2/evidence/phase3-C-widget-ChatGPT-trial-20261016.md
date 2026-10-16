# C-widget真实ChatGPT临时连接试验（2026-10-16）

状态：**临时入口工程验证及清理PASS；真实ChatGPT调用未发生，C-widget BLOCKED。** 本文的冻结与旧候选状态是当时记录；后续用户已重新授权推进，最新[宿主接入裁决](phase3-C-widget-final-host-access-20261016.md)记录了生产4f0a6c6及实际浏览器通道复核。仍须账户操作窗口就绪后才开启限时HTTPS；当前未开启，不重复工程预检冒充真实宿主验收。

## 精确隔离边界

证据根：`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-ChatGPT-trial-20261016T121040/`，0700；配置、日志及访问地址0600。

复用[官方basic-host已验收探针](phase3-C-widget-native-host-probe-20261016.md)的同字节widget.html、bundle、固定工具定义和结果。仅增加临时HTTP入口的访问限制、到期关闭及JSON响应模式；不改变UI资源或工具协议。服务只有widget_probe，返回WIDGET_PROBE_OK/probe_version=1.0.0，无审批、Browser/Computer/Agent、Token、Files授权或业务写入接口。

现有CodeBridge Native Files App、原Tunnel、生产MCP32/29和控制面完全不动。临时应用名称为`CodeBridge UI Probe (temporary 121040)`；应用安装尚未由用户完成，不能虚构App ID。

## 入口与到期保障

- 下载官方cloudflared 2026.10.1 arm64临时执行文件，未全局安装。GitHub官方release资产SHA-256：`647615df99d49cd179ea5e13ef760b9bbfb33630f6ae62f87e33dfadda60adcc`，本机校验相符。实际CLI帮助已核对url、http-host-header、metrics、no-autoupdate、management-diagnostics及grace-period参数。
- Cloudflare Quick Tunnel只转发本轮127.0.0.1探针端口；自身metrics仅监听127.0.0.1，管理诊断关闭。没有将生产Socket、其他端口或目录暴露出去。
- 使用256位不可猜测的精确URL路径作为短期访问凭据；未知路径404，只接受固定MCP方法、widget_probe和固定资源。有效路径每分钟最多180次请求，解析后的body超过32KiB拒绝。没有OAuth/API key或审批Token，ChatGPT连接选择No authentication；完整连接地址只保存在受限文件并直接提供给本轮操作人，不写入Git。
- 租期截止：**2026-10-16 12:44:15.322 +08:00**。不自动续期。
- 独立macOS launchd临时job监督probe/cloudflared，PPID=1、KeepAlive=false；截止或STOP文件触发时先结束入口再停probe。Node本身也独立检查请求deadline并定时退出，即使Agent不在线也不继续服务。
- 新增入口的本地烟测通过：错误路径404、禁止工具403、唯一工具列表200且JSON；4秒短租期Node自行正常退出。未重复既有Widget/basic-host工程测试。
- [Cloudflare官方文档](https://developers.cloudflare.com/tunnel/get-started/quick-tunnels/)说明Quick Tunnel不支持SSE，故使用标准Streamable HTTP的JSON响应；不是剥离MCP字段。邮箱PIN认证需要交互式浏览器，不适用于ChatGPT后台MCP客户端；本轮使用限时不可猜测路径限制访问，不修改任何共享身份。

## 公网实际预检

已通过公开HTTPS地址独立完成：

1. TLS1.3，证书链及hostname正常验证，未跳过验证。
2. initialize、tools/list、resources/list、resources/read、tools/call全部200，JSON响应。
3. sole tool精确为widget_probe；resources/read的HTML与官方宿主通过版本逐字节相同，MIME和renderer URI一致。
4. 工程端调用一次固定成功结果，structuredContent为message=WIDGET_PROBE_OK、probe_version=1.0.0，无isError、无Token/_meta。
5. 公网根路径、/mcp和错误路径均404。

TLS-preflight.json、public-MCP-preflight.json保存证书/合同证据；新入口guard与独立到期烟测见new-ingress-smoke.json。服务日志不记录请求头或完整URL，记录MCP方法、关联ID和固定阶段。预检工具调用基线为**1**；之后真实ChatGPT预期只增加**1**次。工具调用成功本身不等于Widget渲染。

## 已备妥的单次操作（本轮未执行）

在ChatGPT Web插件管理页创建/安装上述临时名称的自定义MCP连接，使用操作消息中的完整URL，Authentication选择No authentication。不要选择或编辑原CodeBridge Native Files。

新测试会话@选择临时连接，只发送：

> 仅调用此临时应用的widget_probe一次，并显示它返回的组件。不要调用其他应用或重试。

请返回是否出现WIDGET_PROBE_OK卡片，以及卡片中bootstrap/bridge/input/result状态；若失败，返回一次工具结果/错误截图即可，不重新调用。不要求绕过functions.exec。若界面根本不能创建连接或调用，不变更其他设置补偿。

服务端可观察请求和资源读取；真实iframe/Bridge表现必须来自该ChatGPT会话。结果到达后按[已批准的分层判定](phase3-C-widget-native-host-probe-20261016.md)收口，不将预检当真实宿主PASS。到期前未获得有效宿主证据则停止本轮并如实记录。

## 实际清理结果

2026-10-16 12:26:10 +08:00确认账户控制不可用后，主动提交本轮STOP，不等待12:44到期。宿主supervisor于12:26:16.808598记录STOPPED；独立退出观察器于12:26:17.672310完成核验：本地端口关闭，原公开URL返回HTTP530且不再提供MCP。PID22234/22259/22265均不存在，临时launchd job查询返回不存在。没有为清理发送强制终止，也未控制任何生产进程。

lease.json与STOP已删除，public-state.json中的完整地址已脱敏。临时cloudflared二进制/下载包、依赖软链接（不删除原依赖目标）、已卸载的临时plist及空HOME已移除；保留源夹具、散列、最小日志与截图作为受限证据，不是可访问运行服务。ChatGPT测试浏览器页已关闭。本Agent没有创建账户端临时应用，故没有可声称已删除的App ID；若用户曾另行创建同名临时连接，只删除该临时连接，勿动生产应用。

## 生产与候选保护

入口准备后只读核对：生产版本44a4fd5、PID52761；Approval5/Grant0，Run/BrowserSession/ComputerSession/ProviderSession均0。原B摘要及8ea14cf候选manifest不变。没有重启生产Daemon/Tunnel/App、修改Docker、恢复Files权限或创建生产审批。

## 自主续办：实际控制能力与地址核实

12:25:54通过原完整URL只读tools/list返回HTTP200，工具精确为widget_probe，证明当时入口仍有效。用户报告此前收到的MCP地址为空；本机配置确有完整非空地址，无法观察用户端呈现环节，故只能记录“用户端未取得地址，呈现/传递原因未确定”，不能据此判定MCP或Tunnel缺陷。不为补发一个即将废弃的地址继续开放入口。

本轮实际检查三条浏览器路径：managed tabs初始为空；relay报扩展从未连接；Tern报无可接管页面。另打开独立managed Chromium访问ChatGPT，真实页面显示Log in和Sign up for free，截图ChatGPT-unauthenticated.webp已受限保存，随后释放页面。没有读取cookie、导入登录态、安装扩展、绕过认证或变更账户。已有临时应用创建/调用授权不等于已经取得用户登录态，阻塞是技术控制通道而非再次索要普通操作批准。

## 最终证据链与故障边界

| 阶段 | 实际结果 | 证明边界 |
|---|---|---|
| 临时公网MCP/TLS | PASS；原预检initialize/list/read/call全部成功；续办只增加tools/list | HTTPS和服务合同可用，不是ChatGPT调用 |
| 请求计数 | tools/call=1、resource-read=1、tool-result=1；均对应工程预检 | 新增实际ChatGPT工具调用0，不能虚构iframe/Bridge结果 |
| 官方独立basic-host | 复用既有2.0.3实际iframe及Bridge全阶段PASS | 不替代ChatGPT宿主 |
| ChatGPT账户控制 | relay未接入、无Tern页面、managed浏览器未登录 | 本轮止于认证会话/控制入口，未进入真实Widget渲染链 |
| 原生产未挂载根因 | 尚不能唯一归因于路由、结果转交、资源、iframe或Bridge | 不把本轮账户阻塞当作原始Widget根因 |
| 临时环境清理 | PASS_TEMPORARY_ENTRY_CLOSED | 公网530、loopback关闭、进程/job消失；DNS/Cloudflare错误页存在不等于仍有MCP服务 |

核心证据：continuation-entry-check.json、ChatGPT-access-check.json、probe/trace.jsonl、automatic-cleanup-result.json、final-result.json与登录页截图。它们位于上述0700受限目录；文本证据0600，不在Git保存可用连接地址、凭据或全站HAR。

## 安全复审与候选裁决

复核实际server.mjs/lease.py及清理记录：只注册widget_probe和固定HTML资源；成功结果无审批Token/_meta；工具/资源/路径/方法均受限；只监听loopback；cloudflared只转发该端口，子进程使用显式最小环境，不读取用户配置；两层deadline与宿主STOP不依赖模型继续在线。无产品代码变更、生产工具扩容或新增信任边界。URL能力凭据并非OAuth，不能将本次短期无敏感探针的保护方式推广为生产认证方案。Quick Tunnel不支持SSE，本轮使用已验证的JSON Streamable HTTP；没有证据表明该差异造成ChatGPT挂载故障。

最终只读保护核验：既有Daemon52761/Tunnel52794/ApprovalsOnly53860仍在原父子关系；schema_version表MAX(version)=6（PRAGMA user_version=0不是应用schema版本）；Approval5/Grant0、Run/BrowserSession/ComputerSession/ProviderSession全0。原B摘要仍f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068；8ea14cf候选manifest仍b993612a5f0f10d3ca5848a4742bd8c0852710dec7e88c2d0026763c92e9060b。未操作Docker、生产Files、旧D-R归档或共享凭据；本轮不把这些保护检查夸大为重跑完整生产验收。

8ea14cf仍是已通过隔离签名验收的独立安全修复候选，未部署。现无依据调整原App连接、缓存、IsError、HTML或Bridge；也无依据宣称它已修复ChatGPT原始挂载。作为安全补丁可另行提交既有受控发布方案，但不能以排障为由盲目部署，也不能称最终C-widget集成候选已通过宿主验收。

## 唯一外部依赖及下一步

本轮工程收口完成，C-widget状态为BLOCKED，表示真实宿主验收尚未完成，而非已证实产品协议缺陷。已有日志、截图、线级合同、官方独立宿主与签名候选证据保留；无运行中的诊断环境、自动续期或等待用户在线的后台任务。冻结期间不重复调查、实验、构建或生产变更，不生成重复Todo。

唯一恢复条件是用户明确表示可以进行真实ChatGPT测试；单纯具备浏览器控制能力不构成自动恢复依据。届时先确认用户已在线及账户入口可用，再启动经过验证的独立只读探针和短期HTTPS入口，预检连接，交付完整可复制MCP地址、截止时间及唯一调用指令。不得提前启动有时限入口等待用户上线。

同一受控窗口内只完成一次真实ChatGPT原生宿主调用，立即采集工具交付、资源/iframe/Bridge及可视结果证据，按既有分层判定定位故障，随后关闭入口、停止临时进程并核验清理。失败不自动重复调用；仅有functions.exec包装或工具文本成功不能认定Widget PASS。后续修复与验收仅依据新增真实证据推进；生产更新仍需单独批准。无需提供密码、cookie、审批Token，不重新检查已通过的生产基础项。
