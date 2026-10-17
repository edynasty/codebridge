# P20-R：指定 DeepSeek 原生闭环与冷/暖测量（2026-10-17）

## 1. 最终裁决

**Phase C PASS（隔离工程资格）；D-a synthetic-memory PASS（沿用）；D-b PARTIAL（真实同模型冷/暖描述性测量完成，WITH/WITHOUT-delegation 未完成）；D-c 生产未授权。C-widget 独立 BLOCKED。**

用户最新明确允许使用 `/Users/tangxingpeng/.omp/agent/models.yml` 的现有绑定，取代前轮“等待干净测试绑定”的执行停止点。该批准不是密钥已轮换、历史泄露已排除或事件已关闭的证据。未创建、撤销或替换账户凭证，没有调用管理接口或网关内部数据库。历史事件继续 potential compromise / OPEN，未知外部接收不能宣称安全。

精确合同：`omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions / medium`，fallback disabled。标准 `/v1/models` 返回200并发现目标 alias；每次真实请求验证 wire model、medium 与1…2048输出上限，响应模型为 `deepseek-v4.1-flash`。物理推理位置、上游映射和实际账单 **UNKNOWN**；localhost 是网关，不证明本机推理。不将这些辅助信息作为继续执行的前置。

本次累计资格请求 **30/30**，保留原 ledger、不重置；reserved=0、armed=false、sample starts=5。包括失败样本，不再发起模型请求。最终 sample-05 有15次实际 fetch，三个 Run 各5次，全部验收通过。

## 2. 同次 Run 证据链

真实链：固定 OMP SDK → 既有 RunManager → 六工具 Browser callback → 签名 Chromium `154.0.8037.92` → 独立 localhost POST / final DOM Oracle。没有新增 executor、Provider loop、权限体系、自动路由或计费系统。

最终序列在一个隔离 Daemon/Browser/site 中执行：cold、warm、warm。每次新建 native ProviderSession、Run、idempotency key、页面 observation 及带 sample nonce 的 DOM/POST；不 resume browser-only ProviderSession。warm 仅复用 Daemon、Browser 和同一精确 session browse Grant，模型服务器缓存 UNKNOWN。

| 条件 | Run ID | ProviderSession | Native session |
|---|---|---|---|
| cold | `run_8a04028e93f470d4129701fac9d68e46` | `psn_a117e1cbb30e72a4e14f494ea54501d0` | `01a147af-c85a-7000-845d-881b28f4ad29` |
| warm 1 | `run_2b40b8491c5e8598064a5af8f80ed8a4` | `psn_5183d6851e48a39d7a316626a112e3e8` | `01a147af-f83c-7000-b546-9f999841fa70` |
| warm 2 | `run_9a66e6e74191de49bb968f19adcd5fe9` | `psn_02d0eb59fec262c77444790b7fc537e9` | `01a147b0-322e-7000-bb60-dad1157c3dc2` |

三个 Run 均验证：

- Run completed，输出精确 `P20_NATIVE_OK`；ProviderSession/Project/Session/role/model/thinking/deadline/pinned Grant 与 Inspector 持久投影一致。
- 每个 Run：status一次、observe两次、act一次；act 内仅一次 click，目标来自该 Run 的真实 observation。无 navigate/stop/auth_required，六工具所有 attempted/completed/refused/failed 与 broker Journal、native live events 一致。
- 每次 POST delta=1、processed delta=1；操作 ID 各异，durable action 仅 started→completed 一对，唯一 completed Run terminal event。
- 模型自身接收含提交标记的新 observation；父进程在 Run 结束后、其他断言前立即独立读取 final DOM，分别得到 `P20_NATIVE_TASK_COMPLETE_0/1/2`。父 Oracle 不能替代模型观察。
- idempotent replay 保留原 Grant/deadline/admission，不新增 Run/Provider 调用/POST；活跃 lease 结束，Inspector inactive。
- 序列最终全部 owned resources 关闭、Browser wait 完成、ephemeral profile 删除、Grant revoked、active Runs=0；总 POST=3。cleanup_complete=true。

本轮真实模型使用合法合成隔离 Grant，不是假装真人批准，不触及生产审批或真实账号。没有 Keychain 凭证，显式 mock_keychain、synthetic-memory backend 未使用；deny-only proxy/resolver 不是 OS-wide 零出站证明，也不是 Keychain API trace。

## 3. 实际修复与失败保留

### 3.1 精确 thinking 的夹具合同

最初私有 catalog 仅写 reasoning=true，固定 OMP SDK 将请求 medium 归一为 low。两个零推理失败保留；无内容 session-contract probe（0推理）定位在 session boundary。修复**私有测试 catalog 及其生成器**，显式写 effort ladder/default medium，并保留 DeepSeek reasoning-history 字段合同；修复后 probe 确认实际 medium。产品精确 model/thinking guard 没有放宽，不改用户共享 models.yml。

产品 native runner 仅增加无内容的 initializationStage 标记及失败时 best-effort 发布；只包含固定 literal，不发布异常正文、prompt、结果或秘密。正常 evidence 写入次数保持不变，不破坏既有故障注入边界；该字段不是 crash cleanup 保证。

### 3.2 资格 Oracle 的真实缺陷

- 旧验收可只凭父 final DOM 接受模型未验证的提交；改用 fixture-local live event oracle，要求模型观察到提交状态。
- 只数 broker Journal 会漏掉被前置拒绝的 callback；现在六工具 native attempts/results 与 broker 记录全部对账，拒绝多 action batch、未观察目标、错误 BrowserSession、执行后错误及隐藏额外操作。
- 生产 raw retention 有意剔除工具正文。没有为了测试打开保留策略；live observer 透明转交原事件，只在隔离内存解析、仅输出非内容事实。
- observer Wait 等待转交结束，Cancel 解除等待，避免末尾事件丢失、数据竞争和泄漏。
- Journal 默认页会截断多事件 trace；增加有界512条分页、16384总上限、严格 cursor 检查，保留 terminal event。
- warm 验收误读整个 Browser 历史，看到 cold click 后错误失败；改为 reset 后、admission 前捕获 stream watermark，只验证该 Run 后续事件。没有忽略额外操作。
- 三样本共享300秒不足覆盖三个120秒 Run；改为 sampleCount×120+90秒，三样本450秒，test进程540秒。各 Run admission deadline 不变。

新增回归覆盖 action observation 与 transition follow-up、缺少模型可见提交、批量额外 action、错误目标/Session、执行后错误、前置拒绝 callback，以及600事件跨分页/精确 watermark。最终实际三样本使用修复后源码。

### 3.3 不追认失败

| job | 实际推理请求 | 结果与原因 |
|---|---:|---|
| sample-01 | 0 | FAIL：初始化未通过；catalog thinking 不完整 |
| sample-02 | 0 | FAIL：无内容 stage 定位 session_boundary |
| sample-03 | 5 | FAIL：真实模型 completed、POST1、最终 DOM 存在，但旧 Journal/raw-retention 验收夹具不合格 |
| sample-04 | 10 | FAIL：cold 子 Run 完整通过；warm completed/POST1/DOM存在，但累计 Browser Journal 污染导致验收失败 |
| sample-05 | 15 | PASS：最终修复后三个 Run 各自完整通过且共享资源清理完成 |

sample-03/04 的整体结果仍为 FAIL，不倒改原文件、不隐藏失败或把成功子 Run 当成独立成功 job。最终性能计划在执行前修改并归档；不是事后挑选最快样本。

## 4. D-b：同模型真实描述性测量

| 条件 | admission→terminal ms | admission→独立DOM ms | Provider响应跨度合计 ms | Browser act ms | HTTP请求 | prompt tokens | completion tokens |
|---|---:|---:|---:|---:|---:|---:|---:|
| cold | 12362.94 | 12368.44 | 10727.41 | 84.89 | 5 | 23142 | 795 |
| warm 1 | 14799.15 | 14804.91 | 13328.73 | 76.63 | 5 | 23062 | 690 |
| warm 2 | 12939.78 | 12950.94 | 11421.10 | 112.10 | 5 | 23124 | 719 |

cold fixture Browser 启动/初始导航1454.80ms（另列，不包含在 admission→terminal）；warm reset25.42/22.41ms。warm terminal均值13869.46ms、样本标准差1314.77ms，只有两个 warm 样本，不作显著性或加速结论。Provider跨度包括客户端/网关准备、等待和流，不称纯 GPU/模型计算时间；每个独立响应 usage 只计一次，未把累计快照重复相加。费用 UNKNOWN。

序列总 wall42356.86ms，最终 cleanup106.95ms。Browser主进程整段生命周期 user CPU2118.77ms/system1090.98ms，**不是每个 Run 或整个进程家族**；family RSS 未测，null。没有声称 warm 更快：本组三个观测恰好相反。

**D-b PARTIAL：**同 task/model/thinking/site/Browser/授权条件的 cold/warm 原生链测量已完成；不是两组独立配对，也不是同模型 WITH/WITHOUT-delegation 性能资格。既有 scripted baseline `model_invoked=false`，不能冒充比较臂；不为此复制 executor 或扩大 host-full 权限。更多原生请求已超出30次上限，须另批；当前无需为了产品资格再发推理。

## 5. 实际回归与独立复审

- `make ci` PASS：非缓存全 Go、vet、build、CLI/plugin package（bg_4）。
- `go test -race -count=1 ./...` PASS：22 packages，14 no-test packages（bg_4）。
- 真实固定 native SDK、模拟HTTP边界 `TestOMPBrowserNativeWireEffectBoundary`，`-race -count=1` PASS，26.651s；这是基础设施反证，不冒充真实推理。
- 最后仅修正三样本 fixture 总超时与 scope 标签，再执行 `go test -count=1 ./internal/daemon -run TestP20Native` PASS，1.293s，重新构建/签名并执行最终真实 sample-05。没有无理由重跑已通过全量回归。
- NativeOraclePerfReview 独立源码复审：watermark、分页、live oracle、observer、raw retention、超时 findings 全部关闭，最终 correct；未由 reviewer 执行测试。
- NativeLaunchSafetyReview 独立源码复审：一次性 host controller flock 与 cleanup settlement 两项 P1 已修复，最终 cooperative single-host 路径 correct；不是对恶意同UID进程的安全隔离保证。
- 实际合成控制器 smoke：并发锁拒绝、继承FD、完成后可串行运行、symlink拒绝、直接Bun缺锁拒绝；cleanup false/missing 保留预约，true且完整计量才结算。零真实推理，所有合成目录删除。
- 既有 A+B、物理 SIGKILL 自动 callback reconciliation、两个 Renderer、cancel/deadline/Session/revoke→regrant、authority_descriptor 边界、普通 Agent 与签名 Runtime Only UI/IPC 证据按源码范围复用；本轮无 Swift/IPC schema/审批安全模型修改，不伪称重新执行真人验收。

## 6. 凭证、工件与清理

用户配置只在本机 Bun 子进程内读取，取精确路由绑定；正文不进入工具输出、argv、报告、hash、Browser或callback环境。私有 catalog 仅含环境变量引用；Provider key 从 fixture 环境移交到精确 Provider.Config 后删除父环境，callback child 明确剥离。没有重新读取历史 secret-bearing records，也没有密钥传播给 reviewer。

一次性 Python host controller 先对当前用户0600普通文件以 O_NOFOLLOW 打开并获取非阻塞 flock，再向 Bun 传同一FD；Bun在读取配置前核对 inode/dev/uid/mode，锁跨 admission→child→cleanup-confirmed settlement。未知计量/cleanup 保留预约，不能伪造额度归还。它只是本次受控实验的有限控制器，不加入产品执行架构或计费框架。

受限证据：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-deepseek-authorized-20261017/`（0700，报告/log/plist0600）。包括 preflight、零推理 session probes、所有失败、amended performance plan、最终 Oracle/metrics、controller smoke、manifest、回归/复审与只读生产 receipt。累计 ledger 仍在既有 `p20-deepseek-qualification-20261017/`，不重置。

最终隔离签名 Go test executable：

- SHA-256 `0aea939b094405334d34943199dc3b7d15086987da17d4ea7d2039a176e3b13f`
- CDHash `10b976fce180d562c78b96bbdbf6290b37e2361a`
- Team `HXAV5ALQQG`，Identifier `com.codebridge.daemon`
- Apple Development / Hardened Runtime / secure timestamp `2026-10-17 10:27:28` 本机显示时间；Apple anchor+Team+Identifier strict 验证 PASS。
- `go version -m`验证工件内嵌 **Go1.26.9、CGO_ENABLED=1、darwin/arm64**；仓库外ambient Go1.26.5不能冒充实际构建版本。逐源SHA及身份见 `qualification-artifact-manifest.json`。这是隔离资格 executable，**不是已批准生产 App/Probe/Daemon 套件**；不因辅助计时标记或夹具修正制造生产发布。

所有本轮 launchd job 已 bootout；最终 owned mission/专用 Browser 进程匹配0。产品 cleanup=true、Browser wait完成、无 active Run、owned Grant revoked、profile已删除。进程退出后仅删除本轮私有 source catalog 和 SDK scratch DB/WAL/SHM（未读取DB内容）；无临时公网入口。历史不可归属 artifact 未搜索或删除，不宣称 OS 全盘零残留。

## 7. 生产与剩余门

只读生产 Host IPC health：`ok`，精确 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，Daemon10019/Tunnel10022，Tunnel running/restarts0，schema6，active/total Runs0、pending0、Computer sessions0、Journal270。TCC safe=true、Screen/AX/Listen均false；Daemon SHA仍 `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c`。未修改生产、Docker、B.plist、Tunnel身份、Files grants、D-R或ChatGPT连接；未push。

可独立关闭：指定 DeepSeek Phase C 无凭证原生闭环、最终夹具缺陷、可行 cold/warm 基础测量。继续 OPEN：凭证事件的所有者处置；D-b 严格同模型 WITH/WITHOUT（若仍有实际比较需求）；真实 Keychain/账号/P27 release gate；D-c生产授权；C-widget/真人授权观察/OS Banner/远程Linux CI独立项。没有新的本地 executor、credential功能或生产操作可以从这些 OPEN 自动推导。

无需为本轮已完成资格再次申请凭证。后续真正需要所有者决定的是独立事件的账户处置，以及是否值得另批更多同模型性能请求/生产发布；不会自动轮换共享凭证、继续调用或启用生产。
