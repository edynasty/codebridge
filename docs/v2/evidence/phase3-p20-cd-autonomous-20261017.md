# P20-R C+D：真实原生推理、合成凭证资格与自主工程收口（2026-10-17）

状态：**C PARTIAL；D-a 隔离合成凭证资格 PASS；D-b 匹配性能比较未执行；D-c 生产启用未授权。** C-widget 独立 BLOCKED。

本轮依据用户 Full Autonomous Engineering Completion：允许 C 和 D 的本地实现、隔离真实 Chromium、既有模型额度最多五次小请求且计费总上限 USD 1、测试、签名隔离工件与本地提交。该授权取代旧文件中的“D 未授权”，但不授权生产、真实凭证/Keychain、个人浏览器、外站效果或 push。

基线：产品 callback 恢复修复 `410e0d80edb4da9a40b865ade7ae171c9452e508`，历史证据提交 `0f090254aa83ea77337a85e457697bc689a58ce5`。生产仍为 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`。复用 [既有 C 物理崩溃与生命周期证据](phase3-p20-c-completion-20261017.md)，不重复已通过的 SIGKILL、Renderer、签名 AppKit/IPC 或 Widget 实验。

## 1. 实现与裁决

本轮未确认需要修改产品执行器、授权服务或数据库的缺陷。现有 ModelPolicy、RunManager、六工具 Browser callback、精确 Grant/revision/origin、Session、secure-fill、Journal 和 Inspector 已提供 D-a 所需合同。没有新增 schema、executor、Provider loop、RBAC、MCP 工具或预算框架。

新增可复现的工程资格入口：

- `internal/daemon/p20_phase_c_native_real_test.go`：显式 opt-in 的真实原生模型/Chromium/本机 POST 与独立 DOM 资格；失败也保存脱敏事实并清理。
- `internal/daemon/p20_phase_d_real_test.go`：真实签名 Chromium、既有 RunManager 和六工具 UDS、合成内存凭证、本机 TLS Oracle、撤销与清理。
- `internal/daemon/p20_phase_d_synthetic_test.go`：隔离持久 Store/真实 callback transport、fake Browser engine 的最终效果边界反证。
- `Makefile`：普通 CI/race 显式清除 C/D/native/no-Keychain opt-in；不能因继承环境误发推理、读取凭证或启动真实 Browser。

Swift、Host IPC Schema、签名 App 和现有生产模式没有改动。既有 A+B 的真实签名 App/IPC 权限与 Runtime Only 隔离证据继续有效；本轮不冒充再次执行签名 UI 或真人授权。

## 2. 原生 Provider：实际路线、授权与费用

原候选 `local/deepseek-v4.1-flash → http://localhost:8080/v1` 是 gateway，不是本地推理证明。当前物理上游与价格未被独立确认，未用它发起资格请求。未修改 gateway/Docker、未登录管理后台或读取业务数据库。

选择已有配置和额度的直接路线，未购买、充值或订阅：

| 项目 | 实际绑定 |
|---|---|
| Adapter / SDK | omp / 私有已固定 18.10.0；未改变全局安装 |
| Operator selector | `local/step-3.7-flash`（隔离目录中的精确 alias） |
| 物理 HTTPS 上游 | `https://api.stepfun.com/v1/chat/completions` |
| API / returned model | openai-completions / 四次均 `step-3.7-flash` |
| Thinking | `low`；无 fallback、无 `off` 冒充 |
| 可离机内容 | 合成任务、本机无敏感 DOM、六工具描述与参数；不含凭证、个人内容或生产信息 |
| 计数与输出限额 | relay 至多五次转发，每次单 completion、至多 2048 输出 tokens，请求 JSON 至多 65536 bytes |
| 实际转发 | 4 次，均 HTTP 200；余量 1 次，未再调用 |

官方依据：[价格](https://platform.stepfun.com/docs/zh/guides/pricing/details)、[模型合同](https://platform.stepfun.com/docs/zh/guides/models/step-3.7-flash.md)、[Chat Completions](https://platform.stepfun.com/docs/zh/api-reference/chat/chat-completion-create.md)、[只读余额接口](https://platform.stepfun.com/docs/zh/api-reference/accounts/get.md)、[reasoning 合同](https://platform.stepfun.com/docs/zh/guides/developer/reasoning.md)。价格为每百万 tokens：未命中输入 CNY 1.35、缓存命中 0.27、输出 8.1。

计费前使用**每次整个 262144-token context 上限**而非字符/token 猜测：五次最高 CNY 1.852416。参考 [USD/CNY](https://open.er-api.com/v6/latest/USD) 6.702985，约 USD 0.276357；保守汇率下限 2 CNY/USD 仍仅 USD 0.926208。没有把 Run wall deadline 当作费用硬上限。

| 账务观察 | 数值及限制 |
|---|---|
| 总输入 / 输出 / 缓存输入 | 17649 / 522 / 12416 tokens |
| 按公开费率核算 | CNY 0.01464507，参考汇率约 USD 0.00218486；不是发票 |
| prepaid 余额，前 / 后 | CNY 15.82 / 15.81；接口两位小数，不是逐请求账单 |
| 发票级费用验证 | 未取得；不将余额差或客户端估算冒充精确发票 |

API usage 的 reasoning_tokens=0，但 SSE 实际含 reasoning/reasoning_content，native metrics 记录 1010 reasoning characters；不据此声称未推理。未归档 reasoning 正文、完整请求正文或浏览器文本。

一次性 relay 仅 loopback、随机本地 bearer、Origin/JSON 检查、固定精确 HTTPS 上游、无 redirect/retry、无内置外部搜索，关闭时 abort 未完成请求。已有上游凭证由原生 SDK 在内存中解析并直接使用，不创建凭证副本、不开生产 auth DB/Keychain。早期过宽的只读配置检索曾使凭证字段出现在子代理工具会话输出；该原始会话未纳入新增归档/提交，后续只输出 allowlist 元数据。未擅自轮换或修改共享凭证。

独立安全复审要求修正并已修正：双输出上限字段歧义、本地未认证访问、关闭与 fetch 的竞态。负面预检八例均未转发付费请求；部分案例联合零 token 哨兵，不能宣称已分别独立证明每个拒绝条件。

## 3. 真实原生执行：成功观察与失败门禁分开

实际 `TestP20PhaseCNativeRealBrowser` 运行 9.16 秒，产品 Run 完成：

- ProviderSession 已真实绑定，最终输出 `P20_NATIVE_OK`。
- 原 Grant/authority/deadline 与幂等 replay 检查通过，终态 Inspector inactive 且保留原 browse Grant。
- 原生模型经真实受保护 callback 执行 `browser_status → browser_observe → browser_act`，每个一次；native metrics 均 completed，无 refused/failed/repeat。
- 独立本机 HTTP Oracle 收到**恰好一次 POST**；没有模拟模型返回或伪造 Browser 调用。
- 失败后的资源清理完成：无 active Run，原测试 Grant 撤销、callback 与 profile 关闭。

**历史完整测试仍为 FAIL；Phase C 不升为 PASS。** 当时夹具强制要求第四次 `browser_observe`，在独立最终 DOM 读取之前中止。无法从三次回调计数或最终文字反推模型看到完成标记，也不能追认没有执行的 DOM oracle。

`browser_act` 可能提供 fresh observation，但 transition、unknown effect、auth、Journal、Grant 或 capture 失败时会隐藏它。因此正确任务语义是：若 action 返回的新观察已含标记可结束，否则显式 observe；独立 DOM 与 POST 始终仍为验收条件。不能泛化为“act 总返回观察”。

后续夹具修正与无计费语义回归属于工程修复，不改写历史日志。剩余 1 次请求不足完整重复多轮资格；未为了关闭状态重启额度或另发付费 Run。最终独立 DOM 标记仍为 **UNKNOWN**。完整 C 资格需对修正后的门禁重新提供足够的有界原生调用额度。

## 4. D-a：真实 Chromium + 合成凭证

`TestP20PhaseDRealSyntheticCredentialBoundary` 在独立 launchd 启动的真实 Apple Development 签名资格 executable 中 PASS（2.25 秒），未替换 TCC guard。使用专用已签名 Chromium `154.0.8037.92`、全新 ephemeral profile、`mock_keychain`、内存 SecretStore、本机自签 TLS 测试站点与 controlled Provider。**不是 native 模型凭证资格、真实 Keychain 或真实账户登录。**

| 安全/效果验收 | 真实结果 |
|---|---|
| 六工具 UDS registry | 精确名称集合与无重复 PASS |
| 跨 Session | 拒绝；无秘密读取 |
| secure_fill | 一次授权读取；只填入、不提交 |
| hostile page 反射 | 完整 MCPProbeResult 与 Journal 不含合成用户名/密码 |
| 本机提交 Oracle | POST=1、验证合成身份成功=1、handler 已完成处理=1 |
| secret Grant revoke→等价 regrant | 旧 Run 再填充拒绝；无额外秘密读取/效果 |
| Inspector | inactive / grant_revoked；原 browse Grant、Scope、deadline 保留，不冒称 DTO 展示凭证 Grant |
| Run / 终态审计 | cancelled；唯一终态事件 |
| 清理 | callback/profile 删除，Browser ProcessState 已等待，测试 grants 撤销、合成 credential 删除、active Runs=0 |

单元级真实 UDS/fake engine 回归另外覆盖：revision 变化、Session archive、取消、已有 parent grant 但未列入 delegation 的有效 credential、wrong origin、旧观察重放、auth_required 不读秘密/不重放。fake Run metadata 取消不是 Manager 真实取消证明；真实 Manager cancellation/timeout 与物理恢复复用既有 C 资格。

前两次真实 D 尝试因夹具拒绝所有 metadata 而失败。实际 MCP SDK 1.8 在 middleware 后加入 `io.modelcontextprotocol/serverInfo` 身份 metadata，不是秘密传递。修正为仅接受精确 serverInfo name/version，其余 metadata 仍拒绝；没有放宽产品权限或隐藏失败。

独立架构复审还发现并修正 POST Oracle 先观察计数后处理完成的竞态，以及未实测却宣称零 Keychain API 的证据错误。最终记录明确 `secret_backend=synthetic-in-memory`、`independent_keychain_trace=false`、`os_network_sandbox=false`。测试页的自签证书容忍不更改产品 TLS，也不证明公网 TLS/OS 全局零出站。P27 Developer ID / Keychain gate 保持 OPEN。

## 5. 回归、审查与证据范围

- 合成 callback/credential focused regression PASS（保存 `synthetic-focused.log`）。
- 初次 `make ci` PASS，35.89 秒；非缓存全 Go、vet、build、CLI、pluginpack。实际继承 C/D/native opt-in 与无效 Browser 路径，普通门正确清除环境，不执行真实模型或 Browser。
- `make test-race` PASS，190.44 秒；`CGO_ENABLED=1 go test -race ./... -count=1`，daemon 179.550 秒。发生在最终 native 夹具判据修正之前；修正后针对性 race PASS，daemon 21.831 秒 / wall 30.54 秒。
- 既有 authority_descriptor 512-byte stored / 4096-byte logical、ordinary Agent、admission queue/deadline/cancel、Session invalidation、进程所有权、SIGKILL 自动恢复证据继续复用；不靠扩大编码或静默截断通过。
- 独立审查是源码结论，不当作已执行测试。原生历史 Run 的独立 DOM 缺口由审查明确保留，未因真实 POST 成功而改写为全链路 PASS。
- 最终 `make ci` PASS，34.27 秒：所有最终源/测试修正之后的非缓存全 Go、vet、build、CLI、pluginpack；仍以继承 opt-in 与无效 Browser 路径反证普通门不会误启动真实资格。
- 最终语义/凭证 focused PASS，6.83 秒；实际解码 callback 结果决定 fresh/fallback 路径，拒绝 absent/unknown/unavailable 标记和重复效果。最初回归的 parent Oracle 被活跃 lease 正确拒绝；改为 Cancel/Wait 后独立观察，没有伪造 delegate context 或绕过权限。
- 最终真实签名 executable 运行相同 focused 场景 PASS，2.04 秒；fake-engine/controlled-provider 语义资格，不冒充另一次真实 Browser 或签名 App UI。
- 最终独立架构/安全源码复审 blocking findings=[]；POST barrier、证据过度声明、lease 冲突、原生判据与采集次序问题均已关闭。复审本身未执行测试或推理。

## 6. 工件、清理与生产

受限证据目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-phase-cd-autonomous-20261017/`。保存真实 stdout/失败记录、native metrics、relay allowlist receipt、费用前后观察、D Oracle、源码 hashes 与隔离签名工件。不包含上游凭证正文。

relay 最终以 SIGTERM 退出（监督器 exit 143）；原 receipt 的 `closed=false` 如实保留。独立观察确认 loopback endpoint 已关闭、自有 mission 进程为零、两个一次性 launchd label 均已注销；不伪改原 receipt 声称优雅关闭。私有临时模型 catalog（本地一次性 nonce）和新建 SDK scratch 数据库已清理。没有公网入口或待用户上线服务。

签名 test executable / shim 是隔离资格工件，不是本轮生产 App/Probe/Daemon 正式候选。没有产品源码变化，不因资格夹具修复制造一次无意义生产发布。

最终隔离 executable：`final-artifacts/phase-cd-test`，SHA-256 `27b692e2a24f1effc8d513e2c912642b18a76d0a9fef4b8a7a930268902c2f03`，CDHash `cf3dbd6e6b9bb7b6140e31f37f83df6c0ce27282`，Team `HXAV5ALQQG`、Identifier `com.codebridge.daemon`、Hardened Runtime、secure timestamp `2026-10-17 01:43:42`；Apple anchor+Team+Identifier strict/deep 检查 PASS。构建 Go `1.26.9 darwin/arm64`。历史真实 native 执行 executable 另保留，SHA-256 `4d3ff7ce1c88f63ae771b333467ef9151864960e3694e1d6971662c8dd21151d`；不把最终修正后的签名工件冒充已重新完成真实推理资格。

`final-artifact-manifest.json`、`final-source-hashes.json`、`verification-summary.json`、`cleanup-observation.json` 与 `production-after.json` 保存精确对应关系及实际检查。根目录 0700，报告/日志 0600，独立可执行工件 0700。

生产文件身份、配置、DB、Grant、Tunnel、Runtime Only、Docker、D-R 与 Files 授权均未由本轮修改。只读 version/hash 核对不能冒充再次完成生产全量 health 验收。

最终只读 version 仍为完整 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`；已安装 Daemon SHA-256 仍为 `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c`，与本轮开始一致。未以该静态身份核对声称全面 production health 再验收 PASS。

## 7. 剩余边界与下一步

1. **C**：修正夹具后的真实原生 Run 尚须完整复验，特别是独立 final DOM；已观察 native→Chromium→POST 成功，不再称“未发起原生推理”。本轮计费请求 4/5，不擅自重置。
2. **D-a**：合成内存资格 PASS；真实 Keychain、`login_keychain` profile、真实凭证 ingress/账户和 P27 release 身份/系统门独立 OPEN，不能用 synthetic 替代。
3. **D-b**：没有 matched native WITH/WITHOUT 比较；没有速度结论。现有 Run/metrics 可复用，无需新 benchmark/executor 框架；需先明确样本与额外推理预算。
4. **D-c**：部署/enable 始终需单独生产授权。operator ModelPolicy 仍默认 disabled；未来失败恢复先禁止 admission、取消/drain 并确认 pinned authority 失效和子进程退出，再切二进制，不能重放 Browser 效果。
5. **C-widget**：独立 BLOCKED；本轮未重开 probe、刷新平台、改变 app-only 或创建生产审批。

本轮没有其他可安全独立执行而尚未实施的产品子系统；余项是有明确证据要求的外部资格/预算/生产门，不通过新增抽象或重复既有测试制造进度。五个无关文档工作树变更保持原样、不得纳入本轮提交。

## 8. 本地提交与最后安全门

资格实现、回归、Makefile、ADR/readiness 与双语 Roadmap 已提交：`3e2c13a244b510608cd6065fd99973aa27dab0ea`。最终源码 hashes 与签名隔离工件记录在受限 manifest；提交不替代真实运行证据。

提交后 `make secrets` 使用仓库既有 gitleaks 8.30.1 / 原配置 / 全历史 `--all` / redact100：231 commits、约 10.62 MB，`no leaks found`（扫描 1.07 秒，命令 wall 1.59 秒）。另对受限目录文本独立扫描约 68.49 KB，`no leaks found`；明确跳过三个大于 2 MB 的 Mach-O，不宣称已扫描其二进制内容。

最终工作树仅保留任务开始前的五个无关文档修改/未跟踪文件，均未纳入提交。没有 push、生产部署、真实批准、生产 Grant 或 Files 权限恢复。本轮剩余原生推理次数不会因进程退出或本地提交而重置。
