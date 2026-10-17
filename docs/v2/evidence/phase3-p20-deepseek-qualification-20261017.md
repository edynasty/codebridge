# P20-R：指定 DeepSeek 路由资格与凭证事件收口（2026-10-17）

> **历史授权快照，价格门已被后续用户纠偏取消。** 本文件保留当时的调查/测试/事件记录，不再要求admin路由、适用单价或美元硬限额作为真实资格前提。最新合同固定DeepSeek/medium、最多30次串行请求，辅助信息UNKNOWN即可。当前阻塞是独立的受影响local凭证不得复用，见 [执行纠偏与安全停止](phase3-p20-execution-correction-20261017.md)。

结论：**C 整体 PARTIAL；指定 DeepSeek 真实资格 BLOCKED（0 次推理）；D-a 合成凭证资格保持 PASS；D-b BLOCKED（0 个匹配样本）；D-c 生产未授权。** C-widget 独立 BLOCKED。凭证事件为 **potential compromise / 未完成处置**，不能以“没有新增归档副本”宣称已经隔离。

本轮用户要求后续原生资格和匹配性能仅使用 `omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions`；最多30次推理、总计USD3，费用必须调用前独立保守核定。该授权已存在，不需要重新选择模型或批准普通本地阶段。**未调用StepFun或其他替代模型，旧StepFun记录仅为历史，不作为本轮资格。** 不改变生产、Docker、授权或Keychain，不push。

基线本地提交：`3e2c13a244b510608cd6065fd99973aa27dab0ea`、`41accdff76e9858a242e093aa9871ed081ad45ca`。生产仍为 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`。[此前C+D证据](phase3-p20-cd-autonomous-20261017.md)中的StepFun请求额度属于历史任务，不能借改进程/改ledger重置，也不代替新的指定模型要求。

## 1. 精确模型与 thinking 合同

通过已固定18.10.0原生SDK ModelRegistry，只输出非秘密字段，未解析key的metadata探针确认：

| 字段 | 实际解析结果 |
|---|---|
| provider / selector / API | local / local/deepseek-v4.1-flash / openai-completions |
| baseUrl | http://localhost:8080/v1 |
| context / catalog max output | 1000000 / 393216 tokens；这不是本轮允许的无限输出预算 |
| thinking | effort；low/medium/high/xhigh/max；defaultLevel=medium；requiresEffort=false |
| 本轮资格绑定 | **medium**，与真实配置默认一致，不从旧ModelPolicy的off或StepFun low继承 |
| compat | supportsReasoningEffort=true；reasoningDisableMode=lowest-effort；reasoning_content必须在相关assistant/tool历史正确保留 |
| SDK参考cost / MTok | input0.30、output1.20、cacheRead0.006；不是实际gateway单价或发票 |

本轮只在隔离夹具中绑定该精确model/medium，不修改全局配置或生产ModelPolicy。`off` 在lowest-effort合同下不能被当作“真实推理已关闭”的证明。真实gateway出站模型/thinking尚未通过资格请求观察，不能把配置值冒充其完成态。

## 2. 新取得的安全只读 gateway 证据

复用本机实际sub2api实例（0.2.17 / image `sub2api-local:0.2.17-modeltrace-modelcombo-v64`），不把本地源代码或旧InferHub历史当作当前路由证明。只读调查覆盖匿名API、实际gateway源/部署元数据、DBX已配置连接清单，以及使用既有SDK entitlement在内存中进行的两个key级GET；没有admin登录、Keychain/auth.json、DB绕过或Docker修改。

| 表面 | 结果与证据边界 |
|---|---|
| `/health`、公开settings | 可用；仅证明服务/公开功能状态 |
| 匿名model-plaza | 3个可见group，无deepseek/composite条目；不能据此推断私有组不存在 |
| key级 `GET /v1/models` | 200；可见 `deepseek-v4.1-flash`，object=model、owned_by=openai |
| key级 `GET /v1/sub2api/billing` | 200；schema1、token scope、group/resolved/effective multiplier均1、peak_rate_enabled=false；observed_at=`2026-10-16T23:36:50.004124133Z` |
| admin account/group composite-routes/channel读取 | 匿名401；没有可用匹配DBX Postgres连接；未获取管理员秘密或绕过门 |
| 当次物理上游、upstream_model、基础tariff | **UNKNOWN**；API-key级响应不提供这些字段 |
| 原事件时间窗Docker日志metadata | 命令成功但未返回匹配记录；没有保存原始日志，不能反证未外发 |

`owned_by=openai`由gateway `standardOIModelsBody`填默认值，不能据此判定物理供应商或GPU地点。源码中的默认DeepSeek地址、Flash官方价格、旧版本映射也不是当前account/channel的配置证明。现存channel/group自定义model_pricing、复合路由、account URL覆盖和映射均可能改变实际合同。

实际路径的缺失项已经收敛，不需要更多猜测探针：解析后account（历史日志曾为30，不能假定仍固定）、group composite route、channel mapping及适用单价；如有动态调度，须覆盖所有可能目标并确认不存在不同版本/fallback。可从受限admin只读出口取得的非秘密字段为 `platform/type`、`base_url/api_base_urls`的去凭证host/path、`public_model/upstream_model/endpoint`、channel `model_pricing`（tier/time/reasoning修正、币种和生效期）。不能导出完整account.credentials对象。

原生SDK官方兼容函数及实际调用代码已审查，但没有同次vendor请求/响应证明；物理GPU地点、数据保留策略、真正vendor模型和余额均不从localhost推断。

## 3. 调用与费用 ledger：没有假装已经启用的上限

受限目录中的 `cumulative-inference-ledger.json`固定本任务标识、精确route/medium、30次/USD3、qualification requests=0、费用=0、`armed=false`。所有本轮资格/性能进程均未获准dispatch；不是每启动一个进程就重置额度。

已核实的倍率1只关闭倍率未知，不关闭基础单价未知。没有适用单价与route attestation，就无法给出独立费用上界，因此没有真实推理、价格试探、购额、换账户或替代路由。

**未声称已经实现并验证在线跨进程费用硬限额。** ledger目前是持久零dispatch记录和未armed状态，不是尚未启用的通用BudgetPolicy。取得价格/route证据后，须先在同一任务ledger中完成发送前原子reservation、输出/请求边界和累计费用核验，再允许资格与匹配样本共同消耗30次/USD3；响应缺usage/中断时须保守计费，不回收不确定额度。不能仅靠ModelPolicy wall timeout或SDK统计字段控制美元。

## 4. 本轮最小源码修正及真实本地边界

改动仅在验收代码，不修改产品执行循环、Schema、MCP工具、Provider ports或生产配置：

1. `p20_phase_c_native_real_test.go`由替代模型固定为指定DeepSeek/medium。独立final DOM仍在Run Wait之后、其他断言之前采集，区分unknown/unavailable/absent/present。
2. 未来证据加入实际RunID、ProviderSessionID、Session、BrowserSession、原GrantID、deadline与DOM观测时间，便于关联Journal/metrics/Oracle。**本轮没有创建相应真实模型Run或DOM/POST样本。**
3. Browser启动前验证私有单provider/单model JSON catalog（也是合法YAML），拒绝替代模型、baseUrl、协议及per-model覆写；不使用改变指定8080 transport的relay蒙混验收。
4. 独立复审发现该新guard曾忽略 `transport=pi-native`，可在普通API分派之前走另一请求路径；已拒绝catalog/provider/model的transport/discovery/modelOverrides。
5. 复审另发现Go struct JSON大小写匹配与SDK精确属性访问不同，可用baseUrl/BASEURL等shadowing验证错误身份；已改为exact-case map解码，加入有序raw JSON反证。
6. `omp_browser_wire_test.go`新增 `deepseek-medium-history`：运行真实固定SDK/RPC/六工具callback，但HTTP模型响应是明确模拟的；检查medium wire字段、收到的reasoning_content在第二次请求中保留且不伪造。**它是无计费基础设施合同测试，不是指定8080上真实DeepSeek推理，不计入30次推理ledger。**

没有通过mock Provider宣称C PASS，没有重放旧业务POST，没有新生产审批或真实Browser/Computer/Agent效果。

## 5. D-b裁决及可执行测量合同

`cmd/run-smoke/benchmark.go`已经明确区分WITH native与WITHOUT scripted；`benchmark_direct.go`自身声明脚本路径，`model_invoked=false`。该基线不符合本轮“同模型”的要求，历史115/46次数、StepFun秒数和本轮Go测试时间都不能给出DeepSeek速度提升。

真正匹配协议：

- 两臂均用同一精确DeepSeek/medium、相同合成single-POST任务、page/data、Browser build、权限/网络、完成Oracle；仅改变明确比较的委派路径。
- 不为凑普通Agent基线启动host-full（会扩大工具与环境）；不新增executor/RunManager。先复用安全的已有restricted原生调用边界定义直接臂；未具备原生直接臂不能把脚本伪装成它。
- 冷样本明确包括新Daemon/Provider/Browser启动；暖样本只指声明复用的Daemon/Browser/本地缓存，不暗中resume browser-only ProviderSession。服务器缓存、推理机器冷热无法控制则记unknown。
- 交替臂顺序、保存全部样本包括失败，不靠重试筛选成功；每个样本独立DOM marker与POST=1。总时长、Provider首/末事件、callback起止、启动/清理、tokens和费用按各自可观测边界记录，不可得为null。
- 当前样本 **0**，所有延迟/波动/费用比较均null；未宣布D-b PASS、性能改善或统计显著性。30次/USD3条件额度已批准，但费用与route门未满足，未启动性能实验或无效空转服务。

## 6. 凭证事件：证实、未知与未授权处置

独立只读调查报告原 `ProviderEntitlementAudit` 的3次grep结果含非占位符形态的apiKey字段，涉及OMP models.yml的agentrouter-family/sub以及OpenCode配置相应位置。受影响session id `01a145b2-a355-7000-b3b5-493fa2ac78e3`；原tool calls为 `call_00_zttUVYozHFHIdYjOfWF13517`、`call_00_bZoxtEfd3nJZkPgVQvM88968`、`call_02_o9gy3bM9yV6Fl56sRsSp6394`，时间分别为 `2026-10-16T17:12:59.714Z`、`17:13:42.428Z`、`17:18:02.126Z`。报告不包含值、前缀或秘密hash。

调查还报告 `PhaseCProviderAudit` 的3次及 `NativeProviderRouteAudit` 的7次同类出现。**本次调查子代理 `CredentialExposureScope` 又错误地grep配置中的8080，因上下文输出新增2个字段（local/local-anthropic）的暴露。** 已立即叫停其扫描；相关代理现已结束，不再恢复或转发原始记录。不能把子代理错误当成工具保证或隐去本轮新增事件。

这是 **3+10+2个报告的出现记录**，不是15个不同/有效凭证或15次已证明的网络泄漏；唯一凭证数、重叠和全量范围未知，扫描不是全集。未进行暴露值的有效性探测，也不从形态认定仍然可用。

保留的模型记录指向 `local/deepseek-v4.1-flash / openai-completions`，配置端点为localhost8080，之后存在assistant续轮。未捕获同次序列化出站payload、gateway转发body或真实外部目标。因此：**原始工具会话中出现凭证已确认；未证明某个未经授权的外部模型实际收到完整可用凭证，也无法排除外部披露。** localhost不是留在本机的保证，未发现父会话中的相同字段也不是完整不存在证明。

当前处置只完成停止错误扫描/停止这些代理续轮、仅保存脱敏metadata、无新增raw归档和不调用资格推理。**持久secret-bearing记录仍在，未阻止所有可能的自动保留/上下文复用，未轮换；不能称为完整containment或事件关闭。** 本轮父执行者未重新读取原始子代理输出，也未将其写入本轮证据；这不是对历史上下文或外发范围的完整排除。

独立安全复审仅读取两份明确指定的脱敏JSON，无配置/历史/凭证扫描；认可potential compromise/未处置结论，并要求后续由所有者集中处理：

1. 在可信私有管理界面识别受影响的逻辑credential bindings，不回显/哈希/探活。
2. 对可能仍有效的受影响凭证受控revoke/rotate，先安排AI服务恢复；不扩大为无关凭证全量轮换。
3. 按确切tool-record/session标识隔离/脱敏已知记录及派生副本，保留受限取证；先明确自动续轮、转发、memory/备份保留范围，不一概删除全部目录。
4. 另行处理工具输出脱敏、credential文件访问与grep上下文策略。它属于Agent运行环境的预防控制，不是CodeBridge审批或MCP协议补丁。

本轮不修改全局OMP配置、记录、Keychain、共享凭证或生产服务，也不为消除事件而静默销毁证据。处置需要所有者授权，不能靠另一次模型资格测试解决。

## 7. 证据、清理与生产边界

受限目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-deepseek-qualification-20261017/`。模型metadata、key级GET、零dispatch ledger、脱敏incident、空时间窗日志metadata和测试日志分别保存，根及子目录0700、文本0600、签名测试执行文件0700。原始配置、header、tool transcript、完整响应body/私人内容未复制进该归档。新建 `metadata-sdk-state`、`readonly-sdk-state` 已精确删除并验证不存在；没有新的HTTP/公网入口、临时ChatGPT应用、Docker组件或后台模型服务。

本轮只读生产diagnostics：`codebridged ctl health -role diagnostics` 成功，status=ok，Daemon10019、Tunnel10022/running、schema6、runs_active=0、runs_total=0、pending_approvals=0，TCC guard safe=true、screen/AX/listen均false。`computer.permissions`为未上报host的unknown，不误读为Daemon持有权限。sessions_open=6不等于active Run。version仍为完整 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，Daemon SHA仍 `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c`。

没有生产进程切换、DB/Grant/Policy修改、Files恢复、D-R操作、真实Browser账户、Keychain、自动批准或push。既有A+B、真实Chromium/物理崩溃/合成凭证证据继续有效，未重复这些昂贵资格。

## 8. 唯一需要的外部闭环

预算和模型已经明确，不再请求替换模型或笼统追加授权。需要的是：(a)所有者提供受限非秘密admin route/channel tariff导出或可审计只读入口，关闭物理上游/精确映射/适用单价未知；(b)批准并执行受影响凭证与secret-bearing记录的受控响应。不得给出明文key/JWT/完整account JSON。取得材料后仍须先完成累计dispatch/费用约束，再真实执行DeepSeek的DOM/POST和匹配双臂；不能在本轮无样本状态宣称C/D-b通过。

## 9. 已实际执行的最终门禁

| 门禁 | 结果 | 证据/边界 |
|---|---|---|
| 精确模型/medium与reasoning历史线级测试 | PASS，4.62s | `deepseek-synthetic-native-wire.log`；固定真实SDK、模拟HTTP，非真实模型 |
| 最终catalog身份/transport/大小写shadowing与semantic断言回归 | PASS，6.94s | `reviewed-catalog-and-semantic-regression.log` |
| `make ci` | PASS，50.92s | job bg_24实际完成；非缓存全Go测试、fmt、vet、build、plugin pack；自动移除真实能力opt-in |
| `make test-race` | PASS，215.11s | job bg_25实际完成；CGO=1非缓存全包，daemon包200.865s；非真实模型/Browser重跑 |
| 签名隔离资格test executable | PASS | Apple Development、Team HXAV5ALQQG、Identifier com.codebridge.daemon、Hardened Runtime与secure timestamp；严格Apple anchor+Team+Identifier验证exit0 |
| 实际运行上述签名二进制的身份/semantic smoke | PASS，1.662s | `signed-qualification-smoke.log`；不是AppKit/UI、正式Daemon部署或模型资格 |
| 独立源码复审 | 已关闭本轮两个guard阻断项 | 原生transport绕过与JSON大小写shadowing均修复；最终两测试文件复审无阻断项 |
| 独立安全事件复审 | potential compromise / OPEN | 仅审脱敏输入，未宣称凭证安全、处置完成或无外部披露 |

本轮隔离构建实际工具链为 **go1.26.5 darwin/arm64**，不是未经观察的1.26.9发布工具链。只修改两个验收测试文件，无Go产品代码、Swift、IPC或Schema变更；未重建正式App/Probe/Daemon候选，不把签名测试可执行文件当成生产候选。真实DeepSeek/匹配性能门未过，因此**新的正式P20生产发布候选未就绪**。既有签名App/Chromium/崩溃清理与生命周期资格复用其原证据，本轮没有重新执行它们。

隔离工件 `final-artifacts/qualification-test`：SHA-256 `002c5a629886007c5b0081508f394c6ecbe450300094df2dcd8b69bee99e7c6c`；CDHash `f5413bb6f115eda5c17e60b31e09ccaa6c6ed159`；Timestamp `Oct 17, 2026 at 07:46:29`。其manifest记录基线源码提交及两个修改文件的精确摘要，不假装基线提交已经包含本轮补丁；manifest SHA-256 `3fbb6fce15de2105beb724f881a67a20e12d26ef0233239fbffb96530f19bc23`。签名smoke、清理、CI/race结果与生产未变边界收录 `verification-summary.json`。

以上测试仅关闭本地合同和回归项。指定DeepSeek的真实最终DOM、POST、Run/ProviderSession关联及D-b延迟/tokens/费用样本均没有新数据，仍为BLOCKED/null，不以测试秒数填充性能结论。
