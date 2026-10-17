# P20-R：执行纠偏、请求边界修复与独立凭证停止（2026-10-17）

## 1. 当前裁决

**A+B保持PASS；C整体PARTIAL；指定DeepSeek真实资格BLOCKED；D-a合成资格保持PASS；D-b真实样本0；D-c生产未授权。C-widget独立BLOCKED。**

本报告取代前轮将物理上游、精确tariff和美元硬限额作为资格前置的做法。最新用户合同固定：`omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions / medium`，fallback disabled，最多30次串行真实推理、有界输出。标准`/v1/models`用于发现；辅助信息不可得记UNKNOWN，不调用admin接口、不调查gateway内部DB、不实现计费组件。

本轮**没有新的真实推理、凭证探活、模型发现GET或其他gateway请求**。前轮安全只读GET确认alias与倍率的事实保留为历史，并非本轮请求。停止原因是同一用户指令中的独立安全条款：已确认local凭证绑定进入工具记录，尚无轮换/隔离证据，不能继续复用。价格/物理上游UNKNOWN不是停止条件。

累计资格ledger沿用原任务标识：`p20-deepseek-qualification-20261017/cumulative-inference-ledger.json`，已删除旧价格门，保持真实请求0、sample starts0、reserved0、未armed；未重置历史请求。此前StepFun只作历史，不作为DeepSeek资格或性能基线。

## 2. 独立安全停止的证据及边界

仅复用明确指定的脱敏事件报告，没有读取原始配置、secret-bearing tool records、auth.json或Keychain：

- 事件涉及OMP `local` 与`local-anthropic`的apiKey字段；原记录仍有secret-bearing内容，`rotated=false`。
- 前轮local绑定的只读接口GET200说明last-known-functional entitlement；**不证明本轮当前有效，也不证明已暴露值与当前值精确相同**。
- 未捕获同次出站payload，未经授权外部接收既未证实也未排除。不能通过再次探活、打印/哈希秘密或恢复受影响子代理来解决此不确定性。
- 两个独立安全审查均判定应停止复用该绑定，保持事件potential compromise/OPEN。仅将key保留内存不会消除先前暴露。
- 本轮没有轮换、撤销、修改全局配置、隔离原记录或改变生产服务。那些操作可能影响AI服务，不能静默执行。

**恢复真实资格的最小条件：**所有者在可信本机完成受影响测试凭证绑定的受控替换/停用，并配置干净的、已授权的同一路由测试凭证，确认完成即可；不要向模型发送值、JWT、完整account JSON或秘密hash。原记录与派生副本的受限取证/隔离另行跟踪，不要求所有事件处理完毕才使用已确认干净的新测试绑定。无需价格导出、admin登录、模型更换或额外本地阶段批准。

## 3. 已实现：有界真实请求，不是计费系统

改动集中在已有`omp_browser_runner.ts`的evidence opt-in路径及两个验收文件，不新增executor、Provider loop、RunManager、role表、Schema、MCP工具或预算服务。

### 3.1 实际请求边界

- 每个隔离sample最多5次底层fetch调用，检查在委托fetch之前，整个Run共用计数；不按decision重置。
- `requests`保留为onPayload admission计数；新增`httpAttempts`表示实际委托底层fetch的尝试数。它不证明代理后端GPU请求次数或收费次数；网络不确定尝试不回收。
- `redirect:error`拒绝HTTP重定向，避免隐藏POST重发和偏离批准endpoint。
- 第一次non-OK响应或fetch拒绝时中止本轮owned AbortController，阻断SDK内部重试；错误正文不透传。证据写入也在同一abort-on-error区间，且每次fetch准入拒绝latched evidenceFailed/wireBoundaryFailed，不能因存储恢复而重新开放发送。
- 显式输出上限最大2048；实际序列化字段必须为1…2048，不能因SDK兼容行为省略而悄悄无界。
- medium实际wire字段必须为`reasoning_effort=medium`，拒绝SDK降低/删除该字段或disabled thinking，不强行改写不兼容响应。
- 原生session显式关闭model fallback；evidence路径关闭自动session retry。既有精确模型/完整响应/六工具及live授权围栏保留。
- 实际运行时按每个串行sample保守预约5次，最多6次sample启动，资格与性能共享30次上限；不因失败换进程重置。当前sample启动0，尚未创建会执行真实推理的自动任务。

### 3.2 修复过程中实际推翻的错误结论

独立审查最初误读global安装而非固定18.10.0 SDK，建议的`maxHttpAttempts:1`在真实固定SDK中**不受支持**。固定路径为：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-phase-c-20261016/native-sdk/node_modules/@oh-my-pi/`

真实SDK线级回归首次发现503与redirect仍被重试。父执行者核对该精确目录：`pi-ai/src/utils/openai-http.ts:98–105`硬编码6次，`stream.ts`未传递该参数。已移除无效选项，改用上面的实际fetch计数和owned abort。修复后相关7例及完整18例通过；原失败日志保留，不将最初审查意见冒充验证。

最终精确SDK复审又发现一个本轮新增的P2：fetch计数的证据发布原先在try外，瞬时写入失败会留下活signal，SDK下一次重试可能在存储恢复后发送。已将发布移入abort区域并在准入检查永久失败位。真实Bun preload仅在测试中故障注入第三次evidence fd写入、允许第四次恢复，验证HTTP发送0、效果0、非完成终态；不是永久写坏文件后得到的偶然PASS。另加401单次发送/零效果，以及关闭evidence后的正常原生SDK路径成功回归；未新增生产故障开关。

### 3.3 凭证进程隔离

隔离夹具先将专用测试key从全局进程环境移至Provider专用环境，再创建fixture和Browser。callback stdio继承parent环境这一事实由精确SDK确认；runner在传给callback的环境中显式将专用key置空。合成callback子进程若看到非空key会直接失败；成功回归证明该边界真实经过子进程，而不只是复制配置断言。

未执行的临时真实凭证launcher及私有catalog目录已删除，未注册launchd任务、未解析已有key、未启动新的HTTP/公网入口。原私有catalog仅有环境变量名、没有key正文。

## 4. 性能及观察合同

现有evidence新增：

- 原生decision完整验证耗时、第一SSE事件间隔、成功/失败；使用单调时钟。该间隔包括准备/认证/排队/HTTP/流，不是纯GPU时间。
- callback调用到返回/失败的单调时长、工具名、结果类别；不写参数、结果、token或正文。
- 每decision最新raw usage快照，未知为null。多次累计SSE快照替换而不相加，缺字段不使用SDK的默认零填充。删除有歧义的全Run `reasoningTokens`旧scalar，仅保留经过有限非负检查的逐decision字段。
- 资格夹具记录fixture/Browser startup、准入到Run终态、准入到独立final DOM、清理时间；Browser主进程user/system CPU独立标明，不假装整个进程族CPU/peak RSS。未测进程族RSS为null。
- Journal字段由过强的`callback_turn_refs_empty=true`改为`journal_callback_accounting=broker_events_without_native_turn_projection`；真实broker callback与native projection分层计数，不把过滤器当成所有TurnRef为空的证明。

当前fixture仍为单个cold隔离任务，**没有warm或WITH/WITHOUT真实样本**。源码计时位置已编译；真实模型/Browser下的新增测量字段仍待干净凭证后的同次执行验证。合成SDK测试只证明记录边界及未知处理，不构成实际模型延迟或性能结论。

D-b最小有价值测量为同一原生链在明确冷/暖条件下的重复等价任务，保留所有失败，固定模型/medium/站点/Browser/授权/Oracle；warm不得resume被禁止的browser-only ProviderSession，模型服务器缓存unknown。冷暖差异不是“委派更快”的证明。现有`benchmarkDirect`为scripted、model_invoked=false，不当原生WITHOUT臂；in-process与MCP前门仍用同一委派Run，只能比较入口开销。不能通过新执行器或host-full扩权填补缺口。

## 5. 已实际执行的验证

| 验证 | 观察结果 | 证据 |
|---|---|---|
| 初次扩展固定SDK线级矩阵 | 16例PASS，503/redirect两例FAIL | `bounded-native-wire.log`，保留真实失败 |
| 实际fetch/abort修复后7例 | PASS | `bounded-native-wire-retry-fix.log` |
| 完整18例线级矩阵 | PASS | `bounded-native-wire-final.log` |
| 安全复审修改后完整18例 | PASS，23.798s | `bounded-native-wire-reviewed.log` |
| `make ci` | PASS，37.58s | bg_29；非缓存全Go测试、fmt、vet、build和plugin pack；当次在最后usage/journal表述修正之前，最终源码另行受race和签名smoke覆盖 |
| 全量Go race | PASS，185.41s | bg_30，非缓存全包；在最后publication修复前；该修复的最终受影响路径另由下一行覆盖 |
| publication恢复/401/无evidence正常路径 | PASS，4.972s | `publication-auth-ordinary-boundaries.log`，真实SDK与测试专用I/O故障注入 |
| 最终21例原生SDK矩阵，race开启 | PASS，27.665s | `native-wire-final-race.log`，覆盖上述最后修复，零真实模型调用 |
| 最终`make ci`及隔离test构建 | PASS，总计38.62s | bg_32，最终源码非缓存测试/fmt/vet/build/plugin pack与CGO test编译 |
| 最终严格签名隔离测试及实际smoke | PASS | `signed-final-test-smoke.log`；仅catalog/semantic安全测试，无模型/Browser调用 |

最终21例覆盖精确身份、reasoning/正usage、medium历史回放、合法重复动作观测、错误/缺失/迟到模型、越权工具、不可用model/API、实际第6次请求拒绝、503不重试、redirect不跟随、thinking漂移在发送前拒绝、usage未知及快照去重、证据瞬时失败后恢复不发送、401拒绝和无evidence正常路径；没有真实模型、真实浏览器或生产数据。

独立复审：原生边界审查纠正global/pinned安装误读；安全审查的usage scalar、Journal过度表述和key unset顺序已修复；精确SDK最终复审的publication恢复P2也已修复，source-only复核无剩余具体发现。最终21例race实际由父执行者运行，不把审查者仅读源码冒充独立测试。

此前隔离签名曾遇到一次timestamp service不可用；检查当时工件仍为adhoc后，仅重试一次成功，没有降级。最后publication修复后重新构建并签名，最终工件为：

- `final-qualification-test` SHA-256：`1918faf910cbdb1268e4cbe74a4d5da3b198a7c0dc72922761373bdf713d2217`
- CDHash：`2e4250210670631e92a5b970104ca2088da6ec86`
- Team：`HXAV5ALQQG`；Identifier：`com.codebridge.daemon`；Hardened Runtime；secure timestamp：`Oct 17, 2026 at 09:22:54`
- Apple anchor+Team+Identifier严格签名验证exit0；实际smoke exit0。

这是**隔离测试执行文件，不是正式App/Probe/Daemon候选**。工具链实际为`go1.26.5 darwin/arm64`，manifest逐文件记录最终源码摘要及精确工件签名。未新构建生产发行物；真实DeepSeek资格未完成，不能宣称P20 production-ready。

## 6. 生产、清理与剩余事项

本轮只读Host IPC diagnostics实际成功，observed `2026-10-17T01:17:46.613868Z`：版本`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`、Daemon10019、Tunnel10022/running、schema6、active Run0、Run total0、pending approval0、ComputerSession0、Journal270、sessions_open6（不等于active Run）。TCC guard safe=true，Screen/AX/listen均false。Daemon摘要仍`72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c`。

没有生产进程切换、数据库/Grant/Policy/Files改动、Docker调用/变更、真实浏览器账号、Keychain、自动批准、外站副作用或push。没有新的真实Browser Run、Grant、ProviderSession、callback socket或临时公网服务需要清理。合成进程由测试等待结束；原有真实Chromium/物理SIGKILL及自动callback清理证据复用，不重复执行。

证据根：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-deepseek-execution-20261017/`；原ledger持续位于前轮目录。五个原有无关文档修改不纳入本轮提交。唯一外部依赖是干净、已授权的测试凭证绑定；无需再次申请普通本地阶段或未知价格。C/D-b仍诚实保留未完成，C-widget独立BLOCKED，生产部署仍需单独授权。
