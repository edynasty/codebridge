# C-widget — 最终工具入口裁决（2026-10-16）

> **后续正式应用裁决：** [正式Native Files端到端收口与支持工单](phase3-C-widget-formal-app-20261016.md)已取代本文件的临时Probe后续计划。不再新建或重开Probe；其零调用结论不外推为正式应用无法调用。下文保留当时证据与裁决，新的生产审批仍需单独授权。

## 1. 执行结论

**C-widget BLOCKED；已证实的阻塞是当前测试会话未完成工具分派，而非已证实的渲染故障。** Probe 的真实会话 `tools/call=0`。现有证据不能继续定位到结果转交、UI资源加载、iframe或Bridge，也不能认定ChatGPT全局不支持Widget。

用户进一步确认：精确名称 `mcp__CodeBridge_Widget_Probe___temporary_20261016_2028__widget_probe` 来自 **functions.exec 的工具目录**。这证明MCP后端工具定义已进入该目录，不证明模型获得了独立直接调用入口，更不证明接收结果的是MCP Apps UI宿主。此前[会话差异记录](phase3-C-widget-session-divergence-20261016.md)中“原生工具已暴露”的过强表述在本次修正。

本轮只读官方文档、仓库连接引用及已有trace。没有请求过期URL、开放入口、调用生产工具、创建审批、修改协议/配置、构建、部署或push。生产健康沿用既有验收，不冒充本次重新烟测。

## 2. 两条连接的实际调用证据

| 对象 | 已证实路径 | 未证实部分 |
|---|---|---|
| 当前 CodeBridge Native Files，App `asdk_app_6acecc3b5d488191912cbdf8414eacf2` | 历史 `functions.exec → tools.mcp__CodeBridge_Native_Files__browser_start`；服务端创建request-only审批；外层INVALID_ARGUMENT / RuntimeException；此前远程health、Files调用另有已通过证据 | 同次原始CallToolResult的接收端形状、Widget宿主是否接管、iframe/Bridge。不能将包装异常当作原生UI失败 |
| 临时 CodeBridge Widget Probe | 用户在functions.exec目录发现上述精确工具名、空参数、固定成功定义；额外initialize/tools/list/resources/read可见 | 真正会话调用0次，未取得独立直接入口、结果转交或组件证据。定义中的WIDGET_PROBE_OK不是执行结果 |
| 本任务Agent实际工具面 | 当前提供工程工具，没有可直接调用的上述Probe函数；本轮未借代理补调 | 不代表用户所有ChatGPT会话都没有该能力 |

Probe原始证据：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-live-20261016T201926/probe/trace.jsonl`

只读复核14行：20:29工程预检有唯一tools/call和success；20:45额外发现活动只有initialize、initialized、tools/list和resources/read。全trace的tools/call=1，全部属于预检，真实会话调用增量=0。20:48:13 +08租约到期，既有独立清理已完成。本次未访问该地址。

资源读取可发生于发现或预取；不证明iframe创建。没有资源新请求也不能反证缓存资源未使用。最小日志没有ChatGPT会话ID、模型或UA，不能将20:45请求精确归属到会话A/B。

## 3. 官方支持的入口与没有公开的合同

本轮直接读取以下官方资料；结论限于页面实际承诺，不采用社区帖子作为平台合同：

1. [MCP server and UI quickstart](https://developers.openai.com/plugins/build/app-quickstart)：ChatGPT支持MCP Apps组件iframe；custom MCP连接创建为plugin、安装后，在新chat中用`@`选择并请求工具。未要求公开发布或另建客户端框架。
2. [Connect and test your plugin](https://developers.openai.com/plugins/deploy/connect-chatgpt)：HTTPS与Secure MCP Tunnel均可测试；先测试MCP连接，再测试完整插件。直接工具请求是评估提示词，不是一个承诺绕过编排器的RPC API。API Playground提供原始协议日志，但不是ChatGPT Widget宿主验收。
3. [Add UI to your MCP server](https://developers.openai.com/plugins/build/chatgpt-ui)：MCP工具/资源交付与ChatGPT iframe/Bridge是不同阶段；组件使用ui/*协议，既有window.openai兼容别名继续可用。服务端正确不自动构成宿主挂载证明。
4. [Package your plugin](https://developers.openai.com/plugins/build/plugins)：MCP连接与本地插件包是不同对象；包中的`.app.json`映射注册连接，UI/认证属于MCP集成。Work/Codex支持插件包及marketplace；这不是“Work绝不渲染Widget”的证据。
5. [Connected apps in ChatGPT](https://help.openai.com/en/articles/11487775-connected-apps-in-chatgpt)：可通过`@`或`+`选择应用；可用性依赖plan、workspace、role、model和interface。
6. [Troubleshooting plugins & apps](https://help.openai.com/en/articles/20001497-troubleshooting-plugins-apps-in-chatgpt)：Connected不等于当前chat/model/surface可用；检查受支持会话后仍不能调用，应停止反复重连并联系OpenAI Support。插件可发现不等于其所有功能在当前surface可用。

**公开资料中未找到以下承诺：**

- 用户可选择一个“禁止functions.exec但强制原生调用”的开关或专用按钮；
- `mcp__...`名字必然代表模型可直接分派，而不是编排目录中的代理；
- functions.exec必然保留或必然丢弃隐藏_meta、renderer关联或iframe上下文；
- `@`选择应用必然改变内部执行器，或某个模型/Work模式必然支持/不支持组件。

因此，“原生宿主”应按**组件由ChatGPT接管、创建并完成桥接**判定，不能只按函数名或是否看见functions.exec判定。若某路径已有宿主保留上下文的直接证据，内部编排本身不必然排斥Widget；当前没有这种证据。也不能把本次禁止替代调用的限制解释为ChatGPT平台永久只有一种路由。

## 4. 应用选择、包注册与缓存裁决

| 候选原因 | 裁决及依据 | 本轮行动 |
|---|---|---|
| 当前会话只提供编排工具目录、无法直接分派Probe | 对已报告测试会话成立：目录可见与实际调用0并存。只证明该会话未能进入执行，不证明账户全局限制 | 在该会话停止重复提示词和渲染实验 |
| 应用选择/会话工具注入/模型或surface差异 | 未唯一判定；两会话不同层级的观察不能证明不可变工具快照或具体模型缺陷；官方确认可用性受surface/model等影响 | 不随意切模型循环试错；下轮仅接受具有新增入口/宿主能力证据的surface |
| 当前平台应用注册错误 | 未证明；存在发现/资源读取与工具目录定义，生产连接亦有历史实际调用 | 不重建App，不改Tunnel或生产连接 |
| 仓库旧包映射与当前平台App不同 | 静态事实：`deploy/agent-plugin/.app.json`引用`asdk_app_6ab63d167fbc819180d2386919fa3370`，root plugin版本2.0.0；`.mcp.json`为公共HTTP引用。均不等于当前Native Files App；用户所见包版本1.0.0不能据此解释为部署漂移 | 不将仓库包覆盖当前平台身份。旧引用已在既有连接审计中区分，本轮不修正无关包 |
| MCP/HTML/Schema、isError或私有可见性缺陷 | 本轮无新增支持；已有线级与独立宿主证据保留；Probe固定success也未真正被会话调用 | 不改实现、不刷新生产metadata、不生成候选 |
| 缓存导致旧资源未挂载 | 尚无同次接收端descriptor/调用/资源命中证据；Probe甚至未执行 | 不盲目清缓存、反复Refresh或重装 |

无需为了获取Widget能力而发布公共插件、重建连接或新增manifest能力。当前没有证据要求修改CodeBridge、插件包或平台连接。将来若证实选择了旧包，应只修复那个错误选择/映射，仍需先确认实际身份，不能把仓库旧ID写入当前应用。

## 5. 最终执行裁决与一次性步骤

**当前NO-GO：不在原会话再试同一请求，不开新租约等待入口出现。** 官方接入方式已明确，但当前账户/会话的UI宿主可用性仍未证明；“去functions.exec目录看见名字”不再作为开启探针的充分条件。

下一次仅在以下两种情况之一成立后执行：已有受支持ChatGPT客户端明确提供可用的应用会话入口，且具有超出原目录观察的新证据；或OpenAI确认该账户/model/surface的MCP UI支持与启动方法。对已完成的`@`选择失败不重复要求截图Schema或重做同样提示词。没有新证据则直接使用下节支持工单，结束实验而不是换连接碰运气。

满足入口条件后，用户只需一个受控窗口：

1. 使用官方ChatGPT应用会话入口，选择**已安装的临时Probe**，而非工具编排/代码执行环境。官方入口为新chat的`@`或`+`应用选择；这只是产品入口，不承诺内部没有编排器。无需修改现有Native Files应用。
2. 用户明确就绪后，工程端才启动既有只读探针与单次短租约、提供完整HTTPS MCP地址和准确截止时间，先完成预检并划清tools/call计数。若临时连接可更新，则只更新该测试连接；不支持则先报告具体限制，不自动删除/重建。预留不少于20分钟的**预检完成后的操作窗口**，受独立租约上限约束，不无限续期。
3. 唯一请求：**“使用已选择的CodeBridge Widget Probe调用widget_probe一次（参数{}），并显示它返回的组件。无法调用则报告错误，不重试，不改用代码或代理调用。”** 该提示词表达测试约束，不是平台路由开关。
4. 工程端核对真实tools/call增量；用户只返回同一次工具活动/错误及组件画面。有组件则读取其bootstrap/bridge/input/result状态，不索要Cookie、Token或全站HAR。若调用入口仍只允许exec且无宿主交付证据，停止；不补调或改调用方式。
5. 同一轮结束立即关入口并验证清理。零调用=入口未执行；调用返回但无组件=进入结果/宿主挂载层；有iframe无初始化=Bridge层；固定组件成功才证明此入口的基础挂载。无论哪种结果均不自动关闭正式审批、app-only回调、真人决定或Follow-up验收。

这不是现在请求用户进行新一轮安装/调用。原地址已过期，当前没有待操作的有效URL。

## 6. 当前环境只有编排入口时的最小官方处理

不为绕过环境另建代理宿主或修改MCP。向[OpenAI Support](https://help.openai.com/articles/6614161)提交一个问题：**该账户实际使用的ChatGPT surface/model，如何让已安装custom MCP插件的工具结果进入MCP Apps UI宿主？如果仅支持编排工具目录，是否支持组件，以及官方启动入口是什么？**

可直接使用的脱敏工单正文：

> 我们的临时custom MCP插件已完成ChatGPT工具发现与UI资源读取；widget_probe为空参数、只读、固定success。2026-10-16 20:45:24–20:45:26 UTC+8服务端收到initialize/tools/list/resources/read。ChatGPT会话只在functions.exec的工具目录显示mcp__CodeBridge_Widget_Probe___temporary_20261016_2028__widget_probe，实际会话tools/call=0。按应用选择进行的测试没有获得直接调用入口；没有组件。没有把工程预检调用计入ChatGPT调用，也没有证据指向HTML错误。请确认该账户/workspace、选定model及客户端surface是否支持custom MCP Apps组件，以及从该surface启动工具并交付UI的官方方式。我们不希望反复重建连接或使用提示词强迫内部路由。诊断入口已到期关闭；必要时可约定一个受控只读窗口。

工单的账户/workspace、模型及客户端标签只能由登录平台/用户实际填写，不臆造；不提交凭证、审批Token、过期秘密路径或完整聊天记录。此项是**剩余平台路由能力证据**，不是重新索取MCP Schema或让用户重复Widget实验。

## 7. 状态与发布影响

- C-core、D-R及集成部署的既有验收不变；生产版本仍按既有记录为`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，本轮未重新探测生产进程。
- C-widget：BLOCKED在当前会话工具分派/宿主入口缺证据；不是渲染FAILED。审批与app-only真实回调、宿主普通结果行为继续OPEN。
- 原8ea14cf生命周期修复已纳入当前集成生产版；不再提议为排查挂载部署旧候选。没有本轮新候选或生产更新需求。
- 原临时入口到期关闭的既有清理证据保留；本轮没有新进程、监听、租约或平台资源，因此没有新增临时环境待清理。平台旧测试连接由用户持有，不能声称Agent已删除。
- 工程收口：修正目录/原生入口混淆、官方路径和停止条件明确、支持工单可直接使用。余下动作仅在新宿主路由证据与用户就绪时启动一次测试，不再循环重做已PASS合同或已失败入口。

## 8. 本轮实际核验

本机只读脚本解析原trace：14行；initialize3、tools/list3、resources/list1、resources/read2、tools/call1、notifications/initialized1。工程预检之后的tools/call=0。原trace SHA-256为`8555f9b71811879a985a628026edfb295d35fe5339e9377c41b05452910726f5`。未改写原始文件。

七份本轮文档的相对文件链接检查201条，断链0；该检查不访问链接、过期入口或生产服务，也不把文档检查冒充UI验收。本轮没有运行MCP/basic-host等重复协议测试，没有新的真实宿主执行或组件证据。
