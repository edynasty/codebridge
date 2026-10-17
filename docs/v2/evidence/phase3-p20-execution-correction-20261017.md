# P20-R：执行纠偏、请求边界修复与独立凭证停止（2026-10-17）

> 后续状态：用户随后明确允许使用现有models.yml绑定，已完成指定DeepSeek真实资格，累计30/30次请求；C隔离工程PASS、D-b冷/暖测量完成但严格比较PARTIAL，生产不变。本文原停止/0请求/新key交接为当时历史，不再是当前待用户操作。凭证事件仍OPEN。详见[后续真实证据](phase3-p20-deepseek-native-20261017.md)。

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

**恢复真实资格的最小条件：**使用来源明确、未受事件影响且获准同一路由隔离测试的独立凭证；不要求先轮换仍被共享服务使用的全部旧凭证。已暴露绑定不得继续复用。若没有可证明干净的现有绑定，由所有者在可信本机新建专用短期测试key并通过本机隐藏输入交接，不能向模型发送值、JWT、完整account JSON或秘密hash。共享旧key的停用/轮换、原记录与派生副本的受限取证/隔离作为独立OPEN事件处理；不要求所有事件处置完毕才使用已确认干净的新测试绑定。无需价格导出、admin登录、模型更换或额外本地阶段批准。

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

## 7. 后续：干净绑定调查与最小所有者交接

最新用户要求优先寻找现成干净凭证，不读取旧key正文、不扩散事件、不影响共享服务。以下调查仅使用脱敏报告、文件名、环境变量存在性、文件stat以及不含凭证的SDK/UI源码。

### 7.1 调查结论与证明限度

- 脱敏事件记录原始三条工具输出涉及OMP/OpenCode的agentrouter-family和sub字段；随后调查又涉及OMP的local/local-anthropic字段。不同字段是否同一秘密、是否仍有效未知；没有通过读取、hash或探活重新识别。原始接收工具会话可见模型为`local/deepseek-v4.1-flash/openai-completions`，后续assistant continuation已观察到；同次出站payload、物理接收端未捕获，外部披露仍是potential compromise，不能宣称已证实或已排除。
- 当前执行环境的`CODEBRIDGE_P20_QUALIFICATION_KEY`、`CODEBRIDGE_P20_CLEAN_TEST_KEY`、`CODEBRIDGE_P20_TEST_KEY_FILE`、`P20_NATIVE_SOURCE`、`OPENAI_API_KEY`、`LOCAL_API_KEY`、`OMP_API_KEY`均未设置。仅证明本执行环境，不代表其他进程或账户不存在key。
- 仅stat两个已知配置：OMP models.yml mtime为`2026-10-09T12:29:10.342009Z`，OpenCode opencode.jsonc为`2026-10-15T05:46:29.758847Z`，均为本机普通非symlink文件、mode0644。未读取内容。时间早于事件不是干净凭证证明，也不证明当前值与已暴露值相同；没有chmod或修改这些共享配置。
- ReleaseSnapshots按credential/entitlement/rotation/authorization文件名及既有脱敏P20 JSON的定向检查，没有找到可证明已授权干净绑定的新建/轮换回执。该结论限于已检查范围，不声称账户内没有其他key。
- `phase3-p20-routing-preparation.json`中的`local-gateway-rotated`是**SUPERSEDED_NOT_APPLIED_NOT_REQUIRED_FOR_P20**草案的拟用名称，不是新key已经生成的证据；没有执行其旧group/account变更、替换共享配置或停用key计划。
- 固定SDK的`CredentialsApi.list()`返回`StoredAuthCredential[]`；`AuthPool.list()`实际包含`entry.credential`，`snapshot()`仅承诺OAuth refresh token脱敏。故没有实例化AuthStorage、调用list/snapshot/reload或打开其SQLite/auth文件来假装做无密钥枚举。没有为了消除不确定性重新读取旧凭证。

未发现来源可证明干净、已获授权且可直接用于指定路由的现有绑定。唯一执行阻塞是安全测试绑定，不是价格、倍率、上游物理位置或普通工程批准。真实资格仍0请求，C整体PARTIAL/指定DeepSeek资格BLOCKED，D-b0真实样本；没有新增Run、Browser、Grant或生产操作。

### 7.2 已准备的一次性交接

匿名只读`GET http://localhost:8080/`返回Sub2API页面；没有登录、读取账户keys、调用管理API或进行模型请求。已知网关源码的`frontend/src/router/index.ts`为`/keys`声明requiresAuth；KeysView提供创建key、现有group选择、额度与到期日期，api/keys.ts的create通过用户API创建独立key。源码不是已部署版本证明，实际UI若不匹配应停止，不改用受保护管理接口。

**所有者最小操作：**在可信Mac打开`http://localhost:8080/keys`，登录已有账户，新建一个仅供P20合成测试的独立随机key（建议名称`codebridge-p20-deepseek-test-20261017`），选择已有、允许指定DeepSeek的同一分组，不新建/修改上游或分组，不复制旧key，不替换全局配置。启用到期日期并选择约一天的短期窗口；当前源码create按天向上取整，不能声称一小时精确失效。可使用已有UI的有限额度作为辅助保护，不把价格或美元硬限额作为执行前置。

然后只在可信Mac本机终端执行：

```bash
/usr/bin/python3 "$HOME/Library/Application Support/CodeBridgeReleaseSnapshots/p20-deepseek-execution-20261017/prepare-clean-test-binding.py"
```

输入`NEW TEST KEY`确认是新建专用测试key，随后在隐藏提示中粘贴新值。不要把key、前缀、hash、截图或完整API返回发给Agent；只回复“干净测试绑定已准备好”。脚本不访问网关、不读取既有配置、不调用模型、不写shell历史/全局模型配置、不自动启动任何任务。它在现有0700证据目录下排他创建`clean-test-binding/`（0700），仅写`key`和无秘密`receipt.json`（各0600），拒绝覆盖与symlink路径；回执仅为所有者来源声明，不伪称网关签发的证明。交接后只允许Provider私有进程环境使用该新值，不进入Browser/callback/日志/argv；消耗原ledger额度，不重置30次上限。当前没有真实绑定目录。

### 7.3 实际交接检查及安全自检

私有一次性脚本SHA-256：`8a4c331c847e427c089768c536be8e239467dd80cb0bb3cef301cbe712a9a3a7`。该脚本不是产品Provider/执行架构或新的凭证管理服务，不加入生产发行物。

实际PTY和合成HOME检查7项PASS：非交互拒绝、缺失所有者声明拒绝、隐藏输入和准确合成字节及权限、已有绑定不覆盖、leaf symlink拒绝、非私有目录拒绝、祖先symlink拒绝。回执不含合成值，所有合成目录已删除；真实密钥读取0、账户变更0、推理0。首轮测试harness的EOF drain被中断后修正；macOS `/var`临时目录别名被脚本按设计拒绝，最终改用真实`/private/tmp`隔离HOME完成检查，不将最初harness失败冒充PASS。

安全自检：逐层`O_NOFOLLOW`目录FD、uid/0700检查、排他创建与0600文件、无echo fallback、无异常正文输出、失败仅清理本次新建文件；不进行任何网络或子进程调用。它不抵御同一OS用户已经被恶意进程控制，也不保证终端/剪贴板安全；须由所有者在可信本机使用。没有重新委派会读秘密的子代理；复用前节独立安全复审，不把本节自检称为新独立安全审查。

证据：原目录新增`clean-handoff-smoke.json`和`credential-provenance-followup.json`；目录0700、脚本0700、证据JSON0600。没有真实绑定、常驻任务、公网入口或待恢复服务。生产及5份无关工作树文档保持原状；本次只提交本证据文档。已有SDK/CI/race/签名smoke证据复用，未无理由重跑或重新构建。D-b仍须在真实DeepSeek同次Oracle成功后取得匹配样本，不能用本次交接合成测试替代。

## 8. 后续现有绑定批准与资格结果

用户明确允许现有models.yml绑定后，恢复同一累计ledger而非重置。没有账户凭证创建/轮换/撤销或管理调查；现有绑定仅在本机Provider内存使用，不输出正文、不交给Browser/callback/reviewer。此前交接脚本不再是完成本轮资格的必需人工步骤，未运行真实key交接。

最终三个Run固定DeepSeek/medium/fallback-disabled，实际原生模型→RunManager→broker→签名Chromium→独立DOM/POST全部通过；每Run五次HTTP、一次POST、唯一completed、精确ProviderSession/Journal/Inspector，结束后清理与撤销完成。累计30/30包括失败，无未结算预约、不再推理。D-b仅一cold两warm描述性测量，严格WITH/WITHOUT未完成；C-widget/Keychain/P27/生产各门不豁免。详见[真实验收](phase3-p20-deepseek-native-20261017.md)。历史事件仍potential compromise/OPEN，最新使用批准不证明已轮换或外部披露已排除。
