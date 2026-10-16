# CodeBridge V2 — 最终集成发布门禁（2026-10-16）

## 1. 最终裁决与范围

**GO：可申请精确新候选的单机 macOS 受控生产维护窗口；未部署。**

旧候选 `2a6de829d96b57af61fe7e0a5a6548f4ba7fea18` 对本次发布为 **NO-GO**：真实签名隔离进程在旧缓存地址 `ui://codebridge/approval-v2.html` 上返回 HTTP200、JSON-RPC `error.code=-32602`、`Resource not found`。之前“平台以后刷新即可”的无 alias 提案不能满足此次向后读取门禁，已明确修订，不改写旧验收事实或旧 manifest。

新源码：`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`。

候选：`desktop/macos/build/production-release-final-4f0a6c6-20261016/`。

manifest SHA-256：`7e668ef5242d39648acd54a9b5b0a826f8d14cdc9ea249663090eee84a91498d`。

GO 不是生产授权、部署成功或全部平台资格通过。它只覆盖已有本机 Runtime Only、审批工程与统一 Daemon 升级；C-widget 仍 **BLOCKED/FROZEN**，P20 仍 DRAFT。Linux、实际 OS banner、真正的人类授权、Widget/Follow-up、Browser/Keychain/media 等独立验收不因这次 GO 自动通过。未来窗口内的动态硬门保留，见[执行与回滚合同](../integrated-release-plan-20261016.md)。

证据目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/final-release-gate-20261016T191346/`（0700；文件0600）。

## 2. 缓存兼容：明确证明了什么

仅修改两个工程文件：`internal/daemon/mcpapprovaltools.go`、`internal/daemon/approvalservice_test.go`。没有修改 HTML、IsError、审批服务、Token、Scope、Schema、Swift 或依赖。

- 新工具描述符和 `resources/list` 仍只发现 canonical v4。
- 复用现有 MCP SDK receiving middleware，仅拦截精确 `resources/read` v2/v3 URI，返回当前安全 v4 HTML、原请求 URI、同一 MIME 与空 network/resource CSP。
- 不恢复旧 v2 的重复决定/未知回复误导 JavaScript，不广告旧资源，不增加模板、URI normalization、query 匹配、通配路径或模型工具。
- Middleware 只装在已有 durable-store-backed remote_ai approval server；local_mcp、NativeFilesOnly 不因此获得审批资源。
- 所有其他方法/URI交由原 handler；原 app-only callbacks 和鉴权不变。

| 缓存状态 | 行为与安全边界 |
|---|---|
| 缓存旧 v2/v3 descriptor，但重新读取 resource | 新签名件已实测成功取得当前安全 HTML；不再缺资源 |
| 已缓存或正在运行旧 v2 HTML，不重新读取 | alias 不会被执行，不能替换或驱逐旧代码；旧 UI 可能重复提交或误报传输结果 |
| 旧 UI 重复请求决定 | 服务端单用 Token、pending/Session/Scope、事务和终态审计保持权威；没有新增审批或扩权通路 |
| iframe/Bridge/隐藏 metadata 尚未观察 | 本轮不能证明原始挂载故障已修复，C-widget 仍 BLOCKED |

Canonical URI 仍按 HTML 合同变化版本化。v2/v3 是明确的 **backward-read alias**，不是声称提供不可变历史 HTML；这项有限兼容策略取代此前禁止 alias 的部署提案，不是 cache eviction 保证。原应用刷新仍须另获平台授权，本轮没有刷新或生产审批测试。

## 3. 新签名发行身份

源码从精确 `git archive` 构建；使用未改变的既有 `build-app.sh`，不复用带修改工作树或历史 SwiftPM 产物。App build number 和 `codebridged version` 均为完整 `4f0a6c6…` SHA。实际 `go version -m` 对签名 Daemon核对 Go **1.26.9**；go.mod/go.sum/CI/build script 与原已验收集成源码等价。

| 发行物 | SHA-256 | CDHash | Secure timestamp（本机时间） |
|---|---|---|---|
| App 主可执行件 | `78d8b4e94ff446c8a5fc3339d5bbd7c20e8a9e60713358b93bba5780ee34e23d` | `758915f05f4ccdcff6a2f97f63d75aa21c4cd8a6` | 2026-10-16 19:16:53 |
| Probe | `896a8991884ddc3ade66c70e36b1280b73f6626b4d248a9ec625b03681a23914` | `51d036bce012905d1e6ceff51d71347db41b529a` | 2026-10-16 19:16:52 |
| DaemonPayload / 同字节外置 Daemon | `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c` | `014e5eb26c50f5b55fec6df07d48ba605125803d` | 2026-10-16 19:16:52 |

Apple Development；Team `HXAV5ALQQG`；精确 identifiers为 `com.codebridge.app` / `com.codebridge.probe` / `com.codebridge.daemon`。strict/deep、Apple anchor、Team requirement、hardened runtime与安全时间戳全部实测通过。完整 bundle文件摘要在 manifest；不是 Developer ID/公证发行。外置与payload一致，无未签名输入留在候选目录。

## 4. 本轮针对性验证与证据复用

| 门禁 | 已观测结果 |
|---|---|
| 原2a6de82签名件旧v2读取 | 失败复现：JSON-RPC -32602 Resource not found |
| 新签名件MCP initialize | 成功，独立launchd/私有HOME/DB/socket、Tunnel=false |
| 新签名件v2/v3/v4读取 | 均成功，URI回显、当前HTML、MIME/CSP逐项相同 |
| canonical discovery | 只列v4，未广告旧URI |
| local/未知资源拒绝 | local三址、unversioned/v1/v5/query/其他authority全部拒绝 |
| 完整tools/list | remote32/local29，完整定义与2a6de82受限证据逐项相等；三个app-only保持 |
| targeted Go | approval/RuntimeFollow/CompletionUnavailable通过；受影响daemon包非缓存通过 |
| targeted race | Widget discovery、Approval Token/required/replay/expiry相关回归通过 |
| targeted Once恢复 | restart/Session/revoke/expiry、consume/revoke race和legacy audit rollback回归通过 |
| Node Widget | 18/18，现有真实脚本不变；没有重复真实ChatGPT实验 |
| daemon vet | 通过 |
| 新签名App真实Runtime IPC | schema6、TCC三项false/safe=true、host reporting=false |
| 新发行App实例冲突 | `--runtime-only` 检测现有生产App，exit2；未退出/改变它 |
| 独立Oracle | 新隔离库schema6/integrity=ok/FK=[]；Approvals/Grants/Run/ProviderSession/Browser/Computer/HostInstance全0 |
| 清理 | old/new隔离job bootout并消失；一致SQLite备份保留，私有工作区/构建输入/DB/socket清理 |

源码归档对比证明，相对2a6de82只有两个上述Go文件的工程字节变化。**复用**[原完整集成验收](phase3-integrated-release-20261016.md)的非缓存全Go/race、173Swift、三Provider原生UI/IPC、Completion、schema6旧新重开和安全扫描证据；未重复整个回归。复用不是声称新二进制已重新跑过全部场景，具体delta新验收如表。

初次daemon包检查因父证据环境继承umask077，故意创建0644的既有夹具被收紧至0600而失败；仅对测试子进程使用标准umask022后通过，证据权限不放宽、产品/测试预期不改。失败日志保留。无生产TCC变更；单元测试中的归属拒绝日志不等于生产Daemon获得权限，真实launchd签名健康的三项均false。

## 5. Runtime Only 与审批安全门

独立源码复审确认：启动参数解析在普通delegate/ComputerEngine创建前分流；restricted completion只协商host/runtime/notify，不获得Computer reporting连接及capability；菜单无Computer/凭证/Installer/probe，服务端最终鉴权保持。`--approvals-only`仍审批/退出，不构造completion。

App模式不是新信任边界。Agent不能借测试代替真人决定；Runtime Inspector是只读，原生文本仍可能包含未知敏感数据，不等于DLP或远程权限。默认不带mode flag仍是普通Computer host，所以未来窗口必须明确使用：

```bash
open -a /Applications/CodeBridge.app --args --runtime-only
```

仅在获批、旧App优雅退出且新Bundle实装/签名已验证后执行。现有实例不会被reopen切换；不能省略flag或用Installer完成部署。上一轮实际signed restricted delegate/AppKit可复用，但不能声称已经执行完整新App无竞争生产启动。那是维护窗口内必须实测的步骤，不通过则恢复旧版本`--approvals-only`，不得给旧App传新flag。

## 6. OPEN 项独立裁决

CachedWidgetGateReview与FinalOperationalGateReview均只读，无新增must-fix；未把其分析冒充独立运行测试。前者另复审最终middleware和正负边界测试，findings=[]；后者给出动态窗口/回滚硬门与以下分类。

| OPEN | 对本机受控发布的裁决 |
|---|---|
| Darwin ACL SA1019 | 既有弃用API分析告警，未发现新安全失效；原ACL/error failclosed/no-cgo合同不变。**native staticcheck仍非green**，不是无告警发行 |
| Linux CI/required checks | 平台执行和远程强制门槛未经证明；本次不声称Linux产品资格，不因本机GO修改远程设置 |
| ChatGPT Widget/Follow-up | 真实宿主能力未验收；兼容读不等于iframe/Bridge/Follow-up成功，保持BLOCKED，禁止自动平台刷新 |
| OS banner | Inbox/replay已有工程证据，真实banner未证明；不请求权限或承诺exactly-once/必达 |
| 真人授权 | 自动化不替代真正人类选择；本轮没有真人PASS、自动审批或Files重新授权 |
| 原生历史内容 | partial ProviderSession projection、已知字符串脱敏不是完整DLP；保持本机signed-App-only、只读/手动读取，不送模型 |
| Browser/Keychain/media/P20 | 非本次新能力验收或交付范围，既有独立门槛不豁免；不据本机GO宣称这些能力全生产可用 |

这些限制均保留为明确的既有分轨，不被包装成所有安全/CI门已绿；在本次单机、本机观察入口、无新授权的范围内，未发现另一个未闭环的已证明生产安全缺陷。如以后要求完整Linux/远程Widget/公证或上述能力资格，需履行各自门禁，不能复用本次GO代替。

## 7. 当前生产只读结论

本轮无任何Docker命令、无生产启停、无App启动/退出、无生产MCP能力调用/审批、无Files grant、无平台/D-R操作或push。

只读实际生产health仍44a4fd5，Daemon52761/Tunnel52794，原Approvals Only App53860保持；schema6、activeRun0、Browser/Computer0、历史5条approval全expired、Grant0。Files remote_ai=false/local_mcp=false。B原字节等于审核B，SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`。生产App/Probe/Daemon/B前后SHA完全相同，原发行签名核验通过。已记录launchd disabled表用于未来复核，不把历史PID当未来身份。

无需重新验证Docker架构或操控容器；上一轮观察到的并行sub2api替换提醒仍有效：未来维护窗口须排除同时部署，不能从本轮未操作Docker推断所有外部服务全程未变。

## 8. 一次性执行与失败恢复硬门（待生产批准）

完整可执行合同为[原B/schema6受控升级与恢复](../integrated-release-plan-20261016.md)，已换成此次精确身份并修订alias策略。执行序列不变：

1. 独立Mac控制入口；重新核对候选manifest/实装SHA/签名、唯一旧Tunnel、B/override三态、生产空闲和Pending/全部approval-bound Once。确认没有并行部署、未知writer或Computer状态。未知即STOP，不杀业务制造空闲。
2. 获批后优雅退出旧App并证实退出；冻结其他App/Installer/写入入口。停统一主及其Tunnel并证实所有后代退出，不碰旧NativeFiles或Docker，不允许双客户端。
3. 建立writer-free窗口，作受限WAL-aware SQLite backup和必要关联文件/原签名件/B/状态恢复材料，验证可恢复性。不搬/覆盖现有DB，不checkpoint/删除sidecars。Docker只读FD不自动阻断，未知writer或不一致则STOP。
4. 原子替换唯一批准App/Probe/Daemon，原B启动；版本必须完整4f0a6c6 SHA。核对schema6/integrity/FK、签名IPC/TCC、终态授权与Journal、唯一Tunnel控制面/discovery/catalog/probe、MCP32/29完整定义和v2/v3/v4资源门。
5. 明确启动新Runtime Only，验证实际PID/mode/无prompt/无Computer reporting/无Installer。文件grant两类false，不自动恢复；原控制面身份、共享key/YAML、TunnelID及D-R材料原样保留。
6. 任何关键失败先停止推进。冻结决定/执行，候选管理路径可用时终止未消费Once；停候选/App/Tunnel并证明退出。独立只读快照证明全部相关Pending/Once已durable终止且旧二进制不会重新接受，再恢复44a4fd5签名件/B/原tri-state，保留当前schema6与新增审计/业务数据，原App只以获准的approvals-only恢复。
7. 若授权终态/审计未知或管理通道不可用，**fail closed：不得启动旧binary打开未知授权状态DB**，保留事故证据并申请所需恢复范围。不直接写SQL终态、不恢复旧token/grant、不用旧快照抹掉新Journal，不恢复v3或旧NativeFiles。

未来窗口里的实际App切换、Tunnel重连、完整readiness和生产授权Oracle只能在获批后证明；它们不是本轮已执行PASS。此次最终GO允许提交该精确维护计划供用户批准，不自行执行任何一步生产变更。
