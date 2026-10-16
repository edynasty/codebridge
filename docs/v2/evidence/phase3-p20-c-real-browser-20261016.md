# P20-R Phase C：真实 Chromium 隔离资格验证（2026-10-16）

状态：**PARTIAL；真实 Chromium + 受控 Provider 生命周期验证 PASS，真实付费原生模型资格 BLOCKED；D 不具备准入条件。** C-widget 独立保持 BLOCKED。生产未部署，仍为 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`。

依据：[批准架构](../reviews/2026-10-16-p20-architecture-decision.md)、[A+B 实现](phase3-p20-ab-implementation-20261016.md)及本轮用户对 Phase C 的隔离授权。用户明确禁止 Keychain、既有浏览器资料、外部网站副作用和未经精确授权的 Provider 调用。

后续2026-10-17：[自主收口证据](phase3-p20-c-completion-20261017.md)已通过产品级 callback 自动恢复与两 Renderer 实际运行；本文件 §4.1 保留原始缺口/失败现场，不代表后续产品仍未修复。真实模型授权门仍 BLOCKED。

## 1. 执行边界与修复

没有新增 executor、Provider loop、RunManager、Schema、MCP 工具或授权系统。复用真实 Browser broker/CDP、MCP `agent_start`、RunManager、ModelPolicy、Grant、Journal、Inspector 与私有六工具 callback。

发现并修复 `BrowserOSCryptMode=mock_keychain` 只被记录、未落实到实际 Chromium 启动参数的问题：broker 将已配置模式传给 CDP engine，显式 `mock_keychain` 才追加 `--use-mock-keychain`；默认 `login_keychain` 不变。先用临时子进程 argv 夹具定位，再由真实浏览器用例验证产品 constructor 与实际子进程参数；临时夹具已移除。

保留并扩展既有私有测试 seam：仅夹具可设置 owned deny-only proxy、精确 localhost bypass、resolver、禁用 QUIC/非代理 WebRTC UDP、bounded stderr。生产全部为空，不变更系统代理、信任或 TCC。没有 `--no-sandbox`、`--disable-setuid-sandbox` 或关闭 library validation。

新增 opt-in 资格夹具：

- `internal/daemon/p20_phase_c_real_test.go`：六项真实 CDP 生命周期。
- `internal/daemon/p20_phase_c_crash_test.go`：Darwin 下独立签名子进程、物理 SIGKILL、同 DB 新 Daemon 恢复。

两者必须同时启用 `CODEBRIDGE_RUN_P20_PHASE_C=1`、`CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE=1`，并提供绝对的专用 Browser 和受限证据目录。普通 `make ci` / race 不启动真实浏览器。**此模式是明确无登录、无凭证的隔离资格，不替代既有 login-keychain 产品门禁。** 未主动调用 Keychain 工具或接口、未提供或读取既有凭证；Chromium 使用显式 mock-keychain 参数。未采集独立系统 API trace，因此不证明浏览器进程零 Keychain API 调用或零读取。

## 2. 实际 Browser 身份与网络条件

旧 `/private/tmp` 专用 Browser 已不存在。复用仓库保留的专用 Chrome for Testing `154.0.8037.92`，只复制到本轮受限目录后签名，未改原包或用户浏览器。

- Identifier `com.codebridge.chromium`；Team `HXAV5ALQQG`。
- 所有 18 个嵌套代码对象按现有真实 Apple Development 身份签名，Hardened Runtime、secure timestamp；普通 Renderer 与 Aperitif Renderer 仅配置 `allow-jit`。
- `codesign --verify --deep --strict` 及 Apple anchor/Team/Identifier requirement 通过。
- 独立观察到实际执行 **Aperitif Renderer**。普通 Renderer 的签名静态有效，但没有声称该变体实际执行通过。
- 资格 Browser 主 Mach-O SHA-256：`c5f320070819cf56235fa1fff9734a7145ca9bc1923e98e4684b6a8cdfe9b58c`。
- 最终签名 acceptance Mach-O SHA-256：`23bd5732618af46df32df9a8dd91815b3e5db2066e0e2ea0c9bd9908860143b4`，Identifier `com.codebridge.daemon`、同 Team，非生产发行物。

首次增加外层 `sandbox-exec` 时，独立 canary 证明外部 TCP 被 EPERM 拒绝、localhost 可达；但 Chromium 子 sandbox 实际报 `sandbox initialization failed / Operation not permitted`，因此该方案失败，日志保留。未使用关闭 Chromium sandbox 的方式绕过。

最终实际通过的是 Chromium 原生 sandbox + 自有 deny-only proxy + 精确 fixture port bypass + resolver/UDP 限制。proxy 对所有请求及 CONNECT 返回 403，从不 forward/dial/tunnel；Go CONNECT canary 验证该 handler，实际 DOM 与 POST 仅来自本机 fixture。**不是 OS-wide 零出站证明**，也不证明所有 Chromium 通道都不可绕过；没有用登录网站、凭证或敏感页面。

## 3. 真实 DOM、POST 与权限链

每例新建 ephemeral profile、isolated schema6 Store、Project、合法 open Session 和精确 browse Grant。

首个 Run 通过真实注册的 local_mcp `agent_start`：v2 explicit deny 阶段返回业务拒绝、Provider 零 dispatch；替换为夹具自有 allow 后才准入。ModelPolicy 固定 `omp / local/controlled-lifecycle-only / high`；此名称明确表示受控 Provider，不冒充 native inference。

RunManager 的受控 Provider StartSpec 提供真实私有 UDS callback。实际六工具名单精确核对，拒绝重复或额外工具。通过 Browser broker 导航 localhost、读取真实 DOM observation、定位真实按钮；过期 observation 被拒绝且 POST=0；新 observation 的 click 产生 **恰好一次 POST**，由独立 HTTP handler 原子计数。重复旧动作、终态或失效权限后的动作不增加计数。

| 条件 | 实际结果与范围 |
|---|---|
| Running cancel | PASS；cancelled，callback/root/lease 退出，Browser 正常停止 |
| Admission deadline / running timeout | PASS；12 秒配置从 admission 计，terminal timeout，等待清理 |
| revoke → equivalent regrant | PASS；原 Run 仍 pin 原 Grant，旧委派不可复活 |
| Session archive | PASS；受保护 callback 拒绝，owner-stop 仍可完成资源清理 |
| Queued deadline | PASS；预准入后在内部 RunManager 排队，过期不 dispatch；**不是排队 MCP 准入证明** |
| Orderly interruption | PASS；interrupted，无第二 Provider dispatch |
| 幂等 replay | PASS；原 Run/descriptor/deadline 保留，不续期、不选新 Grant |
| Inspector / Journal | PASS；真实 Store 投影含 delegated authority，主 Run 恰好一个匹配终态事件 |
| 夹具清理 | PASS；主 Run active=0，夹具 Grant 显式撤销，ephemeral profile 删除、主进程 Wait 完成 |
| 真实模型 + Chromium 闭环 | BLOCKED；未获得当前精确 Provider/模型/thinking/费用授权，调用 0 次 |
| 自动 callback 崩溃文件清理 | FAIL / OPEN；产品残留已实际观察，测试精确清理不替代产品修复 |
| 描述符/并发与普通 Agent | PASS；本轮非缓存 Go 与 race 回归，不冒充真实模型并发资格 |

六例最终执行为 `attempt-final-real/stdout.log`：23.33 秒总计，分别 1.75 / 14.39 / 1.20 / 1.49 / 3.12 / 1.38 秒。它们包括启动、断言和清理，是本机资格观察值，不是推理延迟、生产 SLA 或 WITH/WITHOUT 加速比较。

真实浏览器用例按序执行。并发 starts、admission/revoke 事务竞争、描述符 512/513-byte、4096-byte logical 上限及普通 Agent/deny/approval 复用并重跑全量 Go/race 测试；**不将这些受控并发测试称为已测真实模型中的并发副作用**。Inspector 原生 signed-App/IPC 的 A+B 证据复用；本轮未修改 Swift，不重复启动生产 App。

## 4. 物理中断与同 DB 恢复

`attempt-final-crash/stdout.log`：最终 PASS，3.12 秒。

独立签名 test child 以 `Setpgid=true` 建立自己进程组，运行真实 `Daemon.Run`、Browser/CDP 与 controlled Provider。Provider 持久化该独立 child 的真实 PID/start/group，仅适用于**在该进程内执行**的受控 Provider，不代表外部 native CLI 的进程恢复资格。

parent Oracle 收到一次 POST，child 保留待执行 observation 和 running Run 后，parent 只 SIGKILL 这个精确自有 child。检查 SIGKILL exit status；观测到的 10 个 Chromium/子进程在应急清理前退出。重开**同一** DB、正常新 RunManager 与 Daemon startup：

- schema6；Run `interrupted`、`ErrorCategory=daemon_restart`。
- Journal 恰好一个 `run.interrupted` 终态，最新 Seq 与 Run projection 一致。
- Browser `failed/daemon_restart`、PID=0；ephemeral profile 删除。
- 新 Provider launch=0；750 ms 有界静默窗口内 POST 总数仍为 1。
- 测试自有 Grant 显式撤销，active Run=0。

不声称任意未来时刻绝无 replay，也不把一次 descendant snapshot 说成覆盖所有可能进程。

### 4.1 已确认、未自动修复的资源清理缺口

SIGKILL 跳过 in-process cleanup，产品当前会留下 `/tmp/cbd-*/root` 与 `mcp.sock` 路径，正常 startup 没有对应 durable path registry。**这是真实 availability/housekeeping 限制，不能将完整 crash cleanup 标记 PASS。**

新夹具在 kill 前从实际 StartSpec/root/socket 获取私有 metadata，检查精确布局、同 UID、0700、非 symlink、socket 类型并记录 inode。证明 child/观测后代退出后，分别记录自动 recovery 的 leftover，再仅移除这个 inode 匹配目录；这是**测试清理，不是产品自动恢复**。没有按前缀扫删其他 callback 目录。

独立安全复审：token 只在内存/子进程环境配置中，未写入 callback 目录；旧 daemon/listener 消失、新 daemon 不恢复旧 lease、Run 已终止，陈旧 pathname 本身不恢复执行权限。该判断要求已建立进程缺席证据，不推广到任意未核实的 native Provider。

第一轮 physical fixture 仅检查 socket 路径存在，实际遇到 crash-left stale pathname，过早断言 browser recovery 并触发 shutdown，导致额外 `completion journal baseline unavailable`。独立 DB 随后显示正常 `interrupted/daemon_restart` 和 browser failed；保留该 FAIL，不重标 PASS。改为新 daemon 的真实 authenticated MCP handshake 后最终通过，未以任意 sleep 掩盖。

第一轮失败夹具没有记录确切 callback 路径，**该可能残留的路径、内容和权限未验证，不猜测删除**；其受限失败 DB 保留，`gr_crash` 已通过明确标注的 fixture cleanup 撤销、active Runs=0。最终证据不宣称所有临时文件已归零。

生产 enable/D 前应收敛 callback crash-path ownership/cleanup 合同；当前未为清理证明引入新的 schema、registry 或 broad sweep。

## 5. 原生 Provider：完成预检，禁止冒充真实推理

全局 OMP 已漂移至 **18.11.1**，产品适配器严格要求 **18.10.0** 和四个精确源码 hash。没有放宽 pin、升级全局或修改用户配置。

已从官方 npm registry 在受限 `native-sdk/` 安装精确 18.10.0（`--ignore-scripts --omit=optional --no-audit --no-fund`，私有 cache/npmrc）；另安装同版 Darwin arm64 native package，保留 registry metadata、archive/integrity，四个 adapter source pin 全部匹配。

`TestOMPBrowserInstalledNativeDispatch`、`TestOMPBrowserNativeWireEffectBoundary` 使用这个**真实 SDK**及合成 HTTP 模型，非缓存 PASS（18.027 秒）：包括 exact dispatch、thinking high、实际 registry/工具 wire、模型/工具/API 错配拒绝、reasoning/usage 和 stale effect 边界。**这是 native SDK/transport 基础设施证明，不是付费模型推理或真实 Chromium + model 闭环。**

当前只读配置事实：

| 项目 | 已知事实 |
|---|---|
| Provider adapter | `omp`；私有精确 SDK 18.10.0 已就绪 |
| catalog provider / transport | `local`；`http://localhost:8080/v1`；`openai-completions` |
| 当前显式 catalog model | `local/deepseek-v4.1-flash` |
| 历史实际验收 selector | `local/deepseek-v4-flash`，与当前 `.1` 不同；不继承为当前批准 |
| 当前物理上游与计费 | 未重新证明；loopback 不表示本地推理，不保证网页内容不离机 |
| 本次真实 paid inference | **0 次** |
| 预期费用 | **未知，未发送请求**；历史 fallback 单价不是当前 `.1` 的计费证明 |

唯一外部授权门：操作员一次性明确同意的 transport/上游、精确 provider/model/thinking、无敏感 localhost DOM 外发范围和费用预算。可以选择当前 catalog 的 `.1/off`，但必须明确批准，不能由工程 Agent 把历史型号或 provisional 默认视为授权。若预算以美元计，需要可核实价格与用量计量；120 秒 wall deadline 不是美元硬上限。没有选择未批准 Provider，也没有复制/输出凭证正文。

## 6. 回归与独立复审

- `make ci`：PASS，非缓存全 Go、vet、build、CLI、pluginpack；真实 Browser/Keychain/native paid opt-in 未开。
- `make test-race`：PASS，`CGO_ENABLED=1 go test -race ./... -count=1`，162.10 秒；包含描述符、事务/并发与普通 Agent 回归。真实 Browser opt-in 未启用，不将物理浏览器运行称为 race detector 验证。
- strict/deep 真实签名 Browser/acceptance 检查、实际 child argv、Aperitif Renderer executable path、进程清理与独立 Oracle 均保存。
- A+B Swift194、signed AppKit/IPC、wrong peer identity、安全审批反证按未修改源码复用，不虚构本轮重复运行。
- 独立只读安全 reviewer 审查 grant pin、MCP role admission、callback 六工具、effect gating、proxy、TCC、owned SIGKILL、恢复与证据边界。发现并补齐 exact callback artifact handoff、grant 显式撤销和唯一 terminal Journal；没有新增授权旁路。
- 既有 staticcheck `native_metadata_darwin.go` SA1019 未修改，不声称 analyzer 全绿；A+B 漏洞扫描结论不冒充本轮新执行。
- 提交后 `make secrets`：PASS，复用已核验官方 gitleaks 8.30.1，扫描全部 227 commits / 10.45 MB，未发现泄露；未将未提交的用户文档纳入本轮提交。

## 7. 证据、清理与生产状态

受限根目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-phase-c-20261016/`；目录 0700、报告/日志/plist 0600。Browser/SDK 是保留的可复现静态隔离工件，非生产安装。

关键证据：`browser-identity.json`、`browser-signing.log`、`pinned-native-controlled-wire.log`、`attempt-final-real/p20-phase-c-*.json`、`attempt-final-crash/p20-phase-c-crash.json`、`final-owned-cleanup.json`、`production-readonly-version.json`、`verification-summary.json`。原始 Browser stderr 有界 64KiB，仅受限目录保留，不复制到仓库。

最终独立进程扫描：owned process=0；一次性 launchd job 已 bootout。最终可归属 callback 目录、browser ephemeral profiles、fixture HTTP/proxy server 随测试清理；第一失败尝试未记录的可能 callback artifact 例外如上。没有公网入口。

只读产品 `version` 实际仍返回完整 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`；installed Daemon SHA-256 `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c`。没有生产 control 操作、service restart、Files grant、Docker、D-R、Tunnel、TCC 或生产 DB 操作；未主动调用 Keychain 工具或接口，浏览器内部 API 行为的可观测限制如 §1。不把未重新运行的生产全面健康检查冒充本轮结果。

本轮实现与隔离资格源码提交：`466923340277b838e93f200d03cde802a2a5a766`。后续证据补充不改变已编译、签名和运行的 Go 源码。原有五项用户文档修改/未跟踪文件保留，未加入本轮提交；没有 push。

## 8. 后续准入

1. 原生模型资格：先取得上述一次性精确 transport/model/thinking/费用批准，再做 fresh local DOM/POST 的真正 model → 六工具 → Chromium 闭环；不得用当前 controlled Provider 结果替代。
2. 自动 callback crash 文件清理保持 OPEN，需最小可归属的恢复设计及反证后才能关门；不能通过全局删除 `/tmp/cbd-*` 达成。
3. D 未获授权，本轮不进入凭证、性能比较或生产 enable。当前 **NO-GO for D**。
4. C-widget 继续 BLOCKED；本轮不重开临时宿主、生产审批或 ChatGPT 应用测试。
