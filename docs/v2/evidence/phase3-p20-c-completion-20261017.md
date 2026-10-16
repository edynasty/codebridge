# P20-R Phase C 自主收口：callback 产品恢复与 Renderer 双变体验证

日期：2026-10-17。总状态：**PARTIAL；本轮可自主执行的工程工作 PASS，真实 native Provider 资格 BLOCKED。D NO-GO。** 本轮依据用户的 Autonomous Completion Mission，允许本地产品修复、物理 SIGKILL、隔离 Chromium、回归与签名测试，不包含生产、Keychain 凭证、付费推理或 D 实现。

前序：[C 原始资格记录](phase3-p20-c-real-browser-20261016.md)，源码 `466923340277b838e93f200d03cde802a2a5a766`、证据 `b6981c20ff2b1fdb4aadc7f78fdea7f70df38057`。不改写前序 FAIL、未知路径或未测结论。

## 1. 实际修复

### 1.1 产品级 callback 归属与自动恢复

`browserdelegate_workspace.go` 与 `browserdelegate.go`、`daemon.go` 集成，复用既有 Store/Run/Journal。没有新增 Schema、MCP 工具、executor、RunManager、Provider loop、通用 RBAC 或授权体系。

- callback 从无持久归属的 `/tmp/cbd-*` 改为 **canonical tmp / `cbw-<uid>-<canonical RunDir SHA256 前24 hex>` / `w-<16 random hex>`**。路径不含 Run/Session ID，Unix socket 路径上限 100 bytes。
- namespace `.owner` 固定 canonical RunDir binding、RunDir 与 namespace 的 device/inode；workspace `.owner` 固定 browser_executor Run ID、workspace/root device/inode、System Journal baseline。metadata 是 0600、至多 1024 bytes 的严格 canonical JSON，无 bearer/token、任务、DOM、凭证或完整 descriptor。
- 通过目录 descriptor 的 flock 序列化 namespace 创建/恢复；每个 workspace 的独立 lifetime lock 持有至 callback 完全关闭。FD 全部 CLOEXEC，Provider/Chromium 不继承该锁。恢复遇到仍被锁住的 workspace 保留并跳过，不凭 PID 猜测或杀进程。
- 使用从 canonical 路径逐层 O_NOFOLLOW 打开的目录 FD 和 `openat/fstatat/unlinkat`；校验 UID、权限、对象类型、硬链接数及 inode，拒绝符号链接/替换对象。产品不对 callback 路径使用递归 `RemoveAll`，不扫描、采纳或清理旧 `/tmp/cbd-*`。
- Store 必须能确认真实 `browser_executor` / Agent Run。恢复仅清理 terminal Run；原 Provider PID/start/group 对账与 disposal 已由 RunManager 构造恢复完成。文件清理不创建、消费、续期或恢复任何授权，不执行 Browser，不重放外部效果。
- Daemon 在 MCP/Host ingress 之前恢复 workspace；普通 role-less Agent 路径不变。
- callback publication 前再次验证 workspace/namespace 归属，避免初始化后替换。正常 cleanup 等待已计数请求退出，然后释放私有资源；错误经既有 `runengine.safeCleanup` 合同上报，不能伪装 `cleanup_complete` 或释放未知执行所有权。

### 1.2 中断清理与审计一致性

仅有 inode 检查不能解决“删除了一半又 SIGKILL”。本轮增加 namespace 内的 **`d-<workspace hex>` 清理 intent**，内容仍是有界私有归属 metadata，不是新服务或数据库 registry。

1. 先确认归属与树安全，再提交 System Journal `browser_delegate.workspace_cleanup / planned`。
2. 在 destructive unlink 前持久化 inode-bound intent。
3. 删除 root/socket/owner/workspace 时可中断；新 Daemon 在持久 Run terminal、锁空闲、manifest/intent 身份匹配后继续单调清理，不重新创建 root 或恢复 callback。
4. **completed 审计落盘后**才移除 intent。按 opaque ownership CorrelationID 与 workspace 创建时 Journal baseline 去重，避免“completed 已提交但 intent 尚在”导致重复完成事件。
5. planned 或 completed 审计失败时返回错误并保留必要恢复状态。未记录完成的删除不能被宣称成功，后续恢复仍能对账。

独立安全复审发现的“先删 intent 再写 completed”窗口已修复，新增失败/重试和 committed-completion/marker-left 回归。

### 1.3 明确的 fail-closed / 可用性边界

- RunDir/namespace 锁等待上限 2 秒；namespace 最多 1024 entries；root 树最多 4096 entries / 32 层；metadata 1024 bytes；audit replay 最多 workspace 创建后 4096 条 System events。
- 超界、未知/不完整 metadata、Run 不存在或类型不符、死锁空闲但 Run 非终态、inode/symlink 替换、审计无法确认均保留并报错。startup 在 ingress 前严格失败，而不是吞掉异常显示 health PASS；活跃 lifetime lock 的正常跳过不算错误。
- 这包含一个已接受的可用性限制：大量无关 System events 也可能超过 replay 界限，导致保留 intent/资源并阻止启动。未为解除该门而引入新索引/Schema、无界历史扫描或静默降级。
- namespace/.owner 是有意跨 daemon 生命周期保留的空私有 control metadata，不是活跃 callback/端点。异常情况下不能由 Agent 按名字强删或重建 namespace；先保存证据、核实归属。
- 资格覆盖 **进程崩溃/SIGKILL**，不声称磁盘断电或 OS tmp purge 下的完全持久性。tmp 被删除或替换时错误可见，不能恢复授权。
- 前序第一次失败测试没有记录旧 cbd 路径；该历史可能残留不被猜测删除，也不被本轮 PASS 覆盖。

## 2. 真实进程与 Browser 验证

最终源/测试编辑之后，重新编译 CGO test executable，使用真实 Apple Development / Team `HXAV5ALQQG` / Identifier `com.codebridge.daemon` / Hardened Runtime / secure timestamp 签名，并通过 Apple anchor+Team+Identifier strict/deep 检查。

运行于独立一次性 launchd，未放宽 TCC guard。专用 Chromium 仍为既有已签名 `154.0.8037.92`，fresh ephemeral profile、显式 mock-keychain、localhost fixture、deny-only proxy/resolver/UDP 限制；无登录、无 Keychain 凭证、无外部网站副作用、无真实模型。

| 验证 | 实际结果 |
|---|---|
| 物理 SIGKILL / 同 DB 新 Daemon | PASS，3.30 秒；观测到的10个子进程在应急清理前退出 |
| 产品自动 callback cleanup | PASS；root/socket 自动消失，`fixture_removed_callback_before_pass=false` |
| 恢复审计 | PASS；唯一 planned/completed 两条，重复 reconcile 无新增 |
| live callback 与重恢复 | PASS；child 中 reconcile 后仍能 observe；未重复 POST |
| Run / Browser / profile | PASS；schema6；Run interrupted/daemon_restart，唯一终态 Journal；Browser failed、ephemeral profile 删除 |
| 恢复 dispatch / POST Oracle | PASS；recovery Provider starts=0；独立 localhost POST 总数仍1 |
| 测试授权/Run | PASS；fixture Grant 显式撤销、active Runs=0，不把撤销称为自动恢复行为 |
| 六例真实 CDP lifecycle | PASS，21.60 秒；cancel、12秒timeout、revoke→regrant、Session archive、内部queued deadline、orderly interruption |
| 普通 Renderer helper | PASS，额外 cancel case 4.37 秒；实际 proc_pidpath 观测普通 `(Renderer)`，不是只检查 launch flag |
| Aperitif Renderer helper | PASS；完整矩阵实际 proc_pidpath 观测 `(Aperitif Renderer)` |

普通 Renderer 通过**仅测试 seam** `--disable-features=AperitifHelpers` 选取；官方 [Chromium helper-selection change](https://chromium.googlesource.com/chromium/src/+/dfa0e77c016df17590e562dc975ac0ca0f64ff39%5E%21) 及该精确 framework binary 的 feature 字符串支持此路径。生产使用 Chromium 原默认选择，没有新增生产参数或重新签名 Browser。

同上一轮：queued case 是内部预准入队列，不冒充 queued MCP admission；受控 Provider 不冒充 native model；bounded descendant observation 不保证所有任意未来后代；测试秒数不是模型推理延迟、生产 SLA 或速度提升。

网络与 Keychain 限制保持诚实：未主动调用 Keychain 凭证工具/接口；mock 参数不等于独立零 Keychain API trace；deny proxy/resolver 不等于 OS-wide 零出站。没有通过 `--no-sandbox` 解除 Chromium 原生 sandbox。

## 3. 回归与独立复审

| 检查 | 实际结果 |
|---|---|
| callback / workspace focused regression | PASS，6.400 秒；真实跨进程 flock/SIGKILL、并发创建/恢复、foreign namespace、root/entry/link 替换、partial metadata、缺少intent、锁/树/历史上限、planned/completed审计失败与重试、普通callback cleanup |
| `make ci` | PASS，42.69 秒；非缓存全 Go、vet、build、CLI、pluginpack |
| `make test-race` | PASS，191.93 秒；`CGO_ENABLED=1 go test -race ./... -count=1` |
| authority_descriptor / 普通 Agent | PASS；纳入最终非缓存与race，保留512/513-byte stored和4096-byte logical无损、确定性拒绝；无codec/schema修改 |
| strict/deep签名 | PASS；最终 test executable 与专用 Browser，Team/Identifier/Apple anchor 匹配 |
| 独立安全复审 | 源码最终 blocking findings=[]；审计中断窗口已关闭；严格启动失败与4096事件上限作为明确可用性权衡保留 |
| 独立 D 架构复审 | 完成；纠正不必要schema7与泛化Developer ID/notarization门槛，未实现D |

新增 CI 防护：`make ci` / `make test-race` 清除 Phase C 两个 opt-in。实际以 inherited opt-in=1、无效 Browser/evidence 路径运行上述 gate 后仍通过，证明普通门不会意外启动真实 Browser。真实资格由独立 launchd 的显式环境单独运行。

最初 focused 编译发现 test 中 RawMessage/string 类型不匹配；改为 byte-oriented assertion，并移除无用 import 后通过。失败日志保留，未把未执行的测试计为PASS。最终产品/测试格式化后才运行上表完整 gate 和真实 Browser。

Swift、Runtime Only App 控制器和 Host IPC Schema 未修改；复用 A+B 的194个Swift测试、真实签名AppKit/IPC与错误peer反证，不虚构本轮再次执行签名UI或真人授权。既有staticcheck SA1019、远程Linux CI、OS通知与C-widget门不在本轮豁免。

## 4. 当前原生 Provider 路由与授权裁决

只读核查配置、日志、当前 Docker context/service identity、匿名gateway GET及有界日志metadata；没有修改Docker或gateway配置、没有admin登录/DB读取、没有转发凭证或发起资格推理。

| 项目 | 本轮已证明的事实 |
|---|---|
| adapter / SDK | omp；私有18.10.0保持原pins；全局18.11.1未改变。前序真实SDK+合成HTTP模型线级PASS复用，不当作本轮真实推理 |
| client transport | provider local → http://localhost:8080/v1，openai-completions，authHeader=true；不记录key正文 |
| current selector | local/deepseek-v4.1-flash；历史无`.1`型号不继承为当前批准 |
| current gateway | desktop-linux；sub2api `d96e33bc4fe4aabbbdda31c97904be29abd68edf53dbf577503f0a8f398b17f1`，image `sub2api-local:0.2.17-modeltrace-modelcombo-v64`，8080，读取时healthy |
| current observed binding | 日志已有请求：deepseek-v4.1-flash → /v1/chat/completions → account_id30；不是本轮制造模型请求 |
| physical upstream | **UNKNOWN**；当前账户base_url/复合路由在admin/DB面，公开端点不提供；历史InferHub来自不同image，不能当作当前路由 |
| expected price | **UNKNOWN**；该selector无catalog cost，匿名plaza无deepseek价格；OMP日志USD是客户端估计，不是gateway发票 |
| exact thinking/budget approval | **不存在**；已读取注入OV原始授权，仍要求独立精确transport/model/thinking/预期费用授权 |
| enforceable P20 limits | task≤4096 bytes、admission wall≤120秒；**没有token/美元硬上限或独立每Run API调用预算**。gateway体积/连接/等待参数不是费用上限 |
| genuine qualification inference | **0次，BLOCKED**。当前Agent/工具工作流既有模型流量不算资格请求，也不作为其授权 |

当前localhost确实是gateway而非本地推理证明；物理上游未被重新attest，不能假设不会离机或不会收费。未来获准时只有synthetic task、localhost DOM/observations与六工具参数可跨模型边界，不允许生产信息、cookies、真实profile、Token、Keychain或凭证正文。

可读取的路线证据已完成；没有为“完成任务”创建新数据库连接、复制Cookie、登录admin或改变路由。一次性缺失决策：操作员确认允许的当前物理上游、精确model/thinking与合成内容外发范围，并提供可核验计费及预算/限额；wall deadline不是美元硬上限。在此之前不调用模型，不因账户级阻塞停止其他工程工作。

## 5. 产物、清理与生产边界

受限目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-phase-c-completion-20261017/`；根0700、报告/log/plist0600。关键记录：

- `qualification-manifest.json`：Go1.26.9、签名/CDHash/timestamp、实际Mach-O SHA、最终源文件SHA。
- `attempt-automatic-cleanup/p20-phase-c-crash.json`、六例JSON、stdout和实际processpaths。
- `attempt-standard-renderer/`：独立stdout、请求variant与实际普通Renderer路径。
- `focused-after-import-fix.log`：新旧callback行为回归；前两次编译失败日志未删除。
- `gateway-readonly-route-metadata.json`：只保存allowlist路由字段，不保存原始Docker日志/请求正文/凭证。
- `final-owned-cleanup.json`、`production-unchanged.json`：自有任务/进程及生产只读身份。

最终acceptance executable SHA-256：`bf32b4ecabc686af8a42f449a12751ff089d9bdee84b03c0557999df9e97c569`。专用Browser主Mach-O SHA-256：`c5f320070819cf56235fa1fff9734a7145ca9bc1923e98e4684b6a8cdfe9b58c`。这些是**隔离资格工件，不是获准生产发行物**；没有重建/替换生产App、Probe或Daemon。

一次性launchd已bootout，最终自有进程扫描0；没有HTTP/proxy/public入口存活。产品正常/恢复路径清理了有归属的callback workspace、socket和ephemeral profile；空namespace control metadata按设计保留。第一轮历史不可归属cbd artifact的可能残留仍独立保留，不能说磁盘所有临时文件已归零。

生产只读`version`仍为完整`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，Daemon SHA-256仍为`72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c`，与前次只读记录一致。生产控制/DB/Grant修改0；Docker修改0；没有Keychain凭证操作、Files恢复、Tunnel/App变更、D-R变更或push。未重复运行生产全量验收，不把静态version检查冒充全面health PASS。

## 6. 下一阶段及未完成合同

[Phase D就绪评估](../p20-phase-d-readiness-20261017.md)已完成独立架构/安全复审；本轮callback和两Renderer工程门已关闭，但真实模型闭环未取得，因此D仍NO-GO。

剩余唯一外部执行门是精确原生推理配置与费用授权。之后先做无凭证真实model→RunManager→Browser→Chromium→Oracle，不先实现D-a凭证、D-b性能或D-c生产enable。P27 Developer ID Keychain release gate有自己的范围和授权；不能泛化成所有本机Apple Development发行都失败，也不能用本轮签名替代它。

C-widget独立BLOCKED，不重开Probe/宿主测试；真实真人授权、远程Linux CI、OS Banner与Keychain trace未被伪造PASS。当前没有另一个未完成、明确批准且与上述外部门独立的功能实现项；产品未知ownership/超界的失败处理是明确安全合同，不以自动删除或吞错“收口”。

## 7. 本地提交与最终安全门

产品修复、隔离测试与上述设计/证据归档已本地提交：`410e0d80edb4da9a40b865ade7ae171c9452e508`。签名资格 manifest 的8个源文件 SHA 与提交前最终源码逐一匹配；不是以提交号代替实际运行验收。

提交后执行既有 `make secrets`（gitleaks8.30.1、仓库原配置、全历史 `--all`、redact100）：扫描229 commits、约10.54MB，`no leaks found`，用时1.82秒。完整回归与真实签名运行发生在源/测试最后编辑之后；此后仅更新文档，不重复无判别力的Browser测试。

受限目录新增 `verification-summary.json`，汇总实际gate、物理崩溃、两种Renderer、复审、授权阻塞与清理receipt；不包含凭证。既有5个无关文档工作树变更未纳入本轮提交；未push。
