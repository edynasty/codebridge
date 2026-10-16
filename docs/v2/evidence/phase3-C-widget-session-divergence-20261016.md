# C-widget — 两会话工具可用性差异与限时探针收口（2026-10-16）

## 1. 当前裁决

**C-widget BLOCKED；至少一个真实ChatGPT会话的functions.exec工具目录包含探针定义，独立直接调用入口仍未证明；尚无真实会话工具执行或Widget渲染验收。** 本轮不再将阻塞笼统描述为“平台未发现插件”，也不把未触发渲染写成“Widget渲染失败”。用户后续澄清了工具目录来源；以[最终工具入口裁决](phase3-C-widget-tool-entry-verdict-20261016.md)为准，目录可见不等于原生UI宿主可调用。

用户明确要求原HTTPS入口保持过期，不调用、不重试、不自动重开。本次仅分析既有文件和本机清理状态，没有向旧地址发送任何请求，没有调查浏览器接管、生产操作、构建或MCP协议修改。

## 2. 证据分层

| 来源 | 已确认内容 | 不能推出的结论 |
|---|---|---|
| 会话A：本对话实际工具集合及用户所述截图 | 未提供widget_probe原生入口；没有使用functions.exec或其他代理补调，实际调用0次、无Widget | 不能推出所有会话都缺工具、平台未发现应用、HTML/Bridge失败 |
| 会话B：用户检查另一真实ChatGPT会话的functions.exec工具目录 | 包含`mcp__CodeBridge_Widget_Probe___temporary_20261016_2028__widget_probe`；参数为空对象，定义指向固定WIDGET_PROBE_OK | 不证明独立直接调用入口；工具定义不是执行结果，不证明过期后入口在线、iframe或Bridge |
| 本机工程预检 | TLS、initialize/list/read、固定成功调用通过；完整JSON记录保留；工程tools/call=1 | 不计入真实会话调用或Widget PASS |
| 预检后的服务端trace | 20:45新增initialize、tools/list和resources/read，没有新增tools/call | 可证明额外客户端进行了发现/资源读取；不能从最小日志唯一归属到会话A/B、模型或iframe |
| 独立租约清理与本次本机检查 | 到期停止、原进程/job/监听消失、运行依赖移除 | 自动清理日志中的既有公网关闭检查不是本次重试；本次没有访问过期地址 |

会话B定义的证据来源是用户直接观察，作为本轮事实接受；未声称Agent持有原始工具清单截图/导出，也未编造App ID、模型名、会话ID或平台内部快照。两个会话在本文件中仅称A/B，不对应服务端MCP会话标识。

## 3. 原始日志时间线

证据根（0700，文本0600）：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-live-20261016T201926/`

原始trace为`probe/trace.jsonl`；以下均为北京时间UTC+8：

| 时间 | 事件 | 归类 |
|---|---|---|
| 20:29:12.684–20:29:19.941 | initialize、tools/list、resources/list、resources/read、一次tools/call及固定success，再次tools/list | Agent工程预检，基线明确；不是ChatGPT会话调用 |
| 20:45:24.768、20:45:25.167 | 两次initialize，JSON-RPC id分别1/0 | 预检后的额外客户端发现活动 |
| 20:45:25.463 | notifications/initialized | 同一短时间窗口，不能单凭时间绑定平台会话 |
| 20:45:25.899 | tools/list，id1 | 额外工具发现 |
| 20:45:26.223 / 26.236 | resources/read，id2；固定probe-v1.html资源handler被执行 | 额外UI资源读取，不是iframe创建或脚本执行证明 |
| 20:48:13.231948 | 既定租约截止 | 无自动续期 |
| 20:48:13.624459 | supervisor记录STOPPED / lease_expired | 先停止入口，不依赖Agent在线 |
| 20:48:14.815414 | 独立observer记录PASS_TEMPORARY_ENTRY_CLOSED | 既有关闭观察；本次只读取结果 |

全trace统计：initialize3、tools/list3、resources/list1、resources/read2、tools/call1、notifications/initialized1；tool-result1、resource-read2。唯一tools/call与tool-result发生于20:29的工程预检。**额外真实会话执行0次**，与会话A报告一致。没有把20:45资源读取错算成新的工具调用，也没有忽略这条新增发现证据。

日志不记录请求头、账户、User-Agent或ChatGPT会话ID；JSON-RPC id可由客户端独立重复。因此20:45活动与用户安装/发现的叙述相符，但仅靠这些记录不能证明哪个模型/会话发起，亦不能判定是安装扫描、预取还是另一宿主资源操作。资源handler返回了固定HTML合同，但没有保存接收端原始response/ack，不能据此证明平台最终成功消费。

## 4. 原因优先级与已排除说法

| 候选因素 | 当前证据强度 | 下次如何最小化变量 |
|---|---|---|
| 应用选择、安装/启用状态实际作用于哪个会话 | 优先核对；A未取得直接入口、B目录可见，属于不同层级的观察；实际绑定/启用元数据未捕获 | 不将B目录可见当作下一轮原生宿主能力的充分证据 |
| 会话工具集合的构建/更新时机 | 假设；尚无平台快照/时间线证明 | 不宣称“所有会话工具快照永远固定”，不据此刷新或重建连接 |
| 模型、会话模式或编排运行时差异 | 可能影响注入/调用入口，但具体模型和路由未捕获，不能当已证根因 | 下一轮先取得新增宿主入口证据，不循环切模型补偿 |
| 原生MCP与functions.exec入口 | B精确工具名来自exec目录；历史生产调用也存在包装路径；本次实际会话调用0 | 直接入口仍未证明；在已确认不能直接调用的会话停止实验，不用提示词强迫路由 |
| MCP描述符/资源协议缺陷 | 本轮无新增支持；既有线级与basic-host证据保留，20:45确有资源请求 | 不改isError、Meta、MIME、Bridge或私有工具暴露来补偿会话装载差异 |
| 原HTTPS过期 | 已证发生；可能影响之后执行可达性，不解释已观察工具名在缓存中存在 | 只在用户下一次明确准备后启动新短租约，不访问旧地址验证猜测 |

已排除的**全称说法**：平台完全没发现此临时应用。不能排除当前会话只具备编排目录，也不能证明任何会话已取得原生Widget调用入口；没有排除特定会话的选择/权限/工具装载问题。

“没有Widget”在本次应记为**未执行工具，因此渲染链未被此次会话调用触发/验证**。不能将其判为渲染失败，也不能用20:45的resources/read反向伪造iframe/Bridge PASS。原生产browser_start经functions.exec异常包装的历史故障依旧不能唯一归因。

## 5. 下一次唯一有判别力的实验

**现在不启动、不调用；等待用户明确准备。** 不再检查浏览器控制通道，也不要求重复安装多个临时连接来猜测。

1. B的精确工具名仅证明functions.exec目录可见，不能单独作为开启新探针的条件。先满足[最终入口裁决](phase3-C-widget-tool-entry-verdict-20261016.md)中的新增宿主能力证据；否则停止重复实验，使用官方支持渠道。
2. 只有入口条件满足且用户明确就绪后，工程端才启用同字节只读widget_probe和新短租期HTTPS入口，预检与真实调用分别计数。旧URL不续期、不重新启用。
3. 尽量复用当前临时应用，通过平台实际支持的方式更新其独立测试连接地址；只有该临时连接可变，生产CodeBridge Native Files不可变。不支持更新时记录具体限制，不自动删建、刷新生产连接或循环换模型。
4. 在已确认的应用宿主入口只请求一次、参数{}；记录实际tools/call与组件表现。无调用能力则停止，不借functions.exec补调，不把函数名或包装文本当作原生组件。
5. 成功result但无Widget，才进入结果转交/资源cache/iframe层；iframe有但bridge无，才调查初始化。标准探针成功也不直接关闭正式审批Widget、app-only回调、真人授权或Follow-up验收。
6. 随即关闭入口并核验清理；只保留脱敏证据。真正需要能力授权或生产变更时仍另行批准。

不额外索取本轮两个会话的账号、Cookie、完整聊天记录或重复Schema截图；缺失的模型/创建时间等明确保留未知，在下一窗口就地记录即可。

## 6. 关闭状态与工程边界

独立自动清理已移除cloudflared、下载包、两份临时plist、probe/node_modules软链与私有HOME；lease.json访问路径也已移除，public-state地址脱敏。本次仅通过本机ps、launchctl、lsof及存在性检查再次确认：

- supervisor26972、probe26973、forwarder26985均不存在；两个专用launchd job均不存在；
- loopback52077、52133均无监听；无新入口、续期、请求或重试；
- 当前平台临时应用由用户创建，Agent未删除。可保留这个不可用的过期测试连接供下一轮按平台支持方式更新，不必现在删除重建；不得调用旧地址，也不触碰生产应用。

本轮最终文件：`session-divergence.json`、`trace-classification.json`、`cleanup-recheck.json`、`trial-closeout.json`及证据索引；原始trace和先前自动清理结果原样保留。状态为**临时探针工程与清理PASS；会话B编排目录可见性已证；独立直接入口及真实调用/Widget验收BLOCKED**。历史JSON中“native”分类按后续[最终入口裁决](phase3-C-widget-tool-entry-verdict-20261016.md)收窄解释，不改写原始记录。没有源码修复、新候选、生产修改、重构、构建或push。
