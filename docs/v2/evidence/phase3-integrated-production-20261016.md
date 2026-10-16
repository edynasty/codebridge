# CodeBridge V2 — 最终集成版生产升级（2026-10-16）

## 1. 结果与精确身份

**生产升级 PASS；未触发回滚。** 用户已明确批准本次精确版本、主 Daemon/Tunnel 切换、Runtime Only App 启动及失败恢复。没有构建、重签名、Installer、ChatGPT 刷新、Files grant、生产审批测试、Docker 变更、D-R 永久删除或 push。

- 实际生产源码：`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`。
- 原生产源码：`44a4fd568cd0ef524fee467b64d22794cae0b4b6`。
- 原批准候选：`desktop/macos/build/production-release-final-4f0a6c6-20261016/`，没有改变其字节。
- Manifest SHA-256：`7e668ef5242d39648acd54a9b5b0a826f8d14cdc9ea249663090eee84a91498d`。
- App build number、Daemon version 均为完整新源码 SHA；物理外置 Daemon 与签名 payload 相同。

| 已安装对象 | SHA-256 | CDHash |
|---|---|---|
| App 主可执行件 | `78d8b4e94ff446c8a5fc3339d5bbd7c20e8a9e60713358b93bba5780ee34e23d` | `758915f05f4ccdcff6a2f97f63d75aa21c4cd8a6` |
| Probe | `896a8991884ddc3ade66c70e36b1280b73f6626b4d248a9ec625b03681a23914` | `51d036bce012905d1e6ceff51d71347db41b529a` |
| Daemon / payload | `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c` | `014e5eb26c50f5b55fec6df07d48ba605125803d` |

候选与实际安装件分别通过 strict/deep、Apple anchor、精确 Identifier 与 Team `HXAV5ALQQG` 检查；hardened runtime 和 secure timestamp 保持。App 时间戳为 2026-10-16 19:16:53，Probe/Daemon 为 19:16:52（本机时间）。Go build metadata 实测 `go1.26.9`。这是 Apple Development 本机发行，不是 Developer ID/公证发行。

## 2. 真实执行与恢复材料

证据根目录（0700）：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/integrated-production-20261016T193907/`

JSON/文本证据0600；`recovery/` 在受限祖先下保留签名可执行件的原执行权限。未备份或输出 per-launch bearer、socket、锁或共享凭据正文。只读 MCP 探测的 bearer 仅在内存构造请求，不进入 argv、日志或报告。

1. 原 App/Main/Tunnel 为 **53860 / 52761 / 52794**。宿主控制进程链是本机 VS Code → zsh → Bun → Python，不依赖被切换的 CodeBridge 服务；已有 AX 权限只用于本次菜单动作和读取本 App UI 树，无新增 TCC 权限。
2. 新旧签名、完整候选 bundle manifest、B 字节、业务空闲及全部审批/Grant 已核验。历史5条审批全 expired、Grant0、Run/Browser/Computer/ProviderSession0；6个 open Runtime Session 不是执行任务。主 launchd override 的实际状态是 **false/enabled**，并非沿用历史 absent。
3. 原 App 的 `NSRunningApplication.terminate()` 返回已提交但未退出；改用其真实 **Quit CodeBridge** 菜单，确认退出后才停主 job。未强杀 App，未更换仍运行的 bundle。
4. 2026-10-16 **19:42:05.652 +08:00** 开始主 job 停止窗口；证明旧主及 Tunnel 退出、job 不再加载。停主后观察到 Docker VM4805 对原 DB 的单个只读 FD；没有 writer。按已审核合同继续，未停止 Docker、未移动/覆盖 DB。
5. writer-free 窗口用 SQLite `mode=ro`、`query_only`、backup API 保存 WAL-aware 一致副本；验证 schema6、integrity=ok、FK0、完整审批/Grant/Journal oracle。原签名 App/Probe/Daemon、原 B、launchd 原态及关联317个文件（51,524,220 bytes）均有核对后的恢复材料。未 checkpoint、删除 sidecar 或复制活跃 main DB 冒充一致快照。
6. 冷态关联文件逐件源/副本 SHA 一致后才安装。App 用同卷 `renamex_np(RENAME_SWAP)` 原子交换，Probe/Daemon 用同卷 `os.replace`；交换出的原 App 保存在受限 recovery，未留第二个可启动 App 在 `/Applications`。原 B 原字节 bootstrap，无 Installer。
7. 新 Tunnel startup probe 于 **19:42:30.627 +08:00** succeeded。停止命令前记录至新 probe 约 **25秒**，这是观测窗口，不是精确测得的每个远端请求中断时长。
8. 主签名/IPC/TCC/版本通过后，使用 `open -a /Applications/CodeBridge.app --args --runtime-only`，**19:42:49** 启动 App。

工具使用中的两项检查误设已修正并保留事实：最初 codesign requirement 语法使用了文件参数形式，后按 `-R=<requirement>` 成功核验；signed Runtime health 合同不返回源码版本，不能要求它包含 SHA，版本通过 Daemon health、物理件摘要和 App build number 独立核对。这些不是产品缺陷，没有因此修改源码、发行物或生产配置。

## 3. 生产实测

| 验收 | 实测结果 |
|---|---|
| 主 / Tunnel / App | **10019 / 10022 / 10185**；主 PPID1，Tunnel 为主 child，App 参数精确 `--runtime-only` |
| 原 B | SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068` 不变，原加载/override 合同恢复；无配置重生成 |
| 主 DB | 原路径、schema ledger6、integrity=ok、FK0；没有初始化、迁移或 DB 恢复 |
| 授权/执行 | Pending0、Grant0、Run/BrowserSession/ComputerSession/ProviderSession/HostInstance0；5条 expired 及各自 expired Journal 绑定保持 |
| Journal | 265→268：仅正常 startup 处理最后一个 staged_expired ephemeral profile 的 deleting/deleted，以及 computer.state.recovered；没有业务执行或审批决定 |
| Host IPC / Runtime | 已安装签名 App 的真实 runtime.health、approval_status 成功；最后 pending/grants 空、Once TTL300秒 |
| TCC/Computer | Daemon Screen/AX/Input 三项false，safe=true；host reporting=false、sequence0、HostInstance0，无 Computer Session |
| MCP | 真实 remote_ai32 / local_mcp29，完整定义逐项等于已审核集成候选；approval_decide、approvals_pending、events_wait 仍 app-only |
| Widget | discovery 仅 canonical v4；v2/v3/v4 均回显请求URI并返回同一安全HTML（SHA `92151c99f60109f94ab5b42140fb3366264f19e2954636912b3376d7504edb82`）、MIME/CSP；local读取及未知/无版本/query地址拒绝 |
| Tunnel | 唯一本机原ID客户端；主mcp.sock upstream；control-plane polling、连续失败0、discovery_complete、catalog settled、startup_probe succeeded |
| Files | remote_ai=false、local_mcp=false，未自动恢复广泛授权 |
| Docker/AI | 原七容器完整ID、image、started、restart policy、mounts、running/health前后一致；sub2api :8080/health、agy-proxy :8787/v1均HTTP200 |
| 旧 Native Files | `io.github.edynasty.codebridged.native-files` 未加载、autoload无入口、无旧进程；D-R五文件 inode/摘要/元数据不变 |
| 共享资源 | 凭据/YAML/vendor引用的inode、owner、mode、size、mtime不变；未读取凭据正文或修改控制面/代理/Tunnel身份 |

同-child MCP完整目录仍 `unsupported_transport / not_observed`，未标 PASS；Tunnel response-delivery 未触发真实ChatGPT调用，仍 not_observed。本机 MCP smoke 不是 ChatGPT 实际远程验收。

## 4. 真实 Runtime Only 产品入口

不是仅运行测试 harness：已通过当前安装 App 的真实菜单 AXPress 打开 **Runtime Inspector** 和 **Completion inbox**，读取其实际窗口/控件状态，未截屏、注入鼠标/键盘或执行能力。

- 标题：`CB Runtime Only` / `CodeBridge — Runtime Only (no Computer host)`；菜单保留 Approvals、Completions、Runtime status、Run inspector、Quit，无 Computer/Installer/凭证入口。
- Inspector 手动 Refresh Runs 返回成功的 `0 Runs loaded · End of list / No Runs in this successful snapshot`，有服务端时间及五个现有Tab。
- 原生历史的 Refresh/Load More 控件实际存在；明确显示 partial ProviderSession 投影、stale/not loaded及手动读取说明。生产没有Run，故没有读取生产 transcript，未伪造历史行或为测试创建Run。三 Provider 行级读取继续引用既有隔离真实签名验收。
- 完成收件箱实际显示 `Up to date — 0 retained completions (maximum 100). System banners are optional.`，持久completion cursor/inbox已由产品创建；没有请求 OS 通知权限或制造完成事件。
- Approvals 菜单真实显示无待审批及 Once grant 分组；加载中保留 stale/actions disabled提示，不把错误伪装成功空列表。
- 无 ComputerEngine/tap/HostStateReporter 构造的判断结合：完整签名 bundle与已验收源码一致、启动在normal delegate之前分流、真实restricted菜单、Daemon reporting=false及DB HostInstance/ComputerSession0。不是声称通过进程外对象枚举逐一观测了Swift对象。
- Runtime Only不是服务端新增的只读身份：仍保留签名App的runtime权限及真人审批入口；限制的是本模式行为。Computer子系统仍wired、probe配置保持原态，不能将无App Computer host偷换成整个Computer子系统不存在。App及其他进程的TCC权限未被本次Daemon三项false检查覆盖。

## 5. 回滚可用性与边界

本轮未触发回滚。原签名三件和B恢复材料通过严格签名及SHA核验；一致DB副本、关联文件、原态元数据保留。全部approval已durable expired且有Journal绑定、Grant总数为0，当前不存在需要撤销的candidate Once。

仍按[受控恢复合同](../integrated-release-plan-20261016.md#6-guarded-rollback-to-44a4fd5--retain-schema6-and-audit)：未来失败先冻结/终止相关授权、停候选并证明排他，重新建立全量终态Oracle，再恢复旧三件与原B，**保留当前schema6和后续Journal，不用本次快照抹掉后续业务**。授权状态未知则fail closed；旧App仅允许原 `--approvals-only`，不能传新 `--runtime-only`。未做破坏性的生产恢复演练，复用已通过的隔离兼容证据，不伪称实际回滚已执行。

## 6. 状态与残余限制

生产升级、Runtime Only 实际入口和本轮安全烟测 **PASS**；C-core工程/生产PASS及D-R PASS保持。原完整回归、真实签名UI、三Provider与Once竞态等已通过证据按[最终门禁](phase3-final-release-gate-20261016.md)复用，未重复完整构建或回归。

继续独立保留：**C-widget/真实ChatGPT Follow-up BLOCKED**、真实OS banner OPEN、真人授权观察 OPEN、远程Linux CI/required checks OPEN、既有Darwin ACL SA1019 OPEN。Widget旧址兼容不保证旧HTML缓存驱逐，不证明真实iframe/Bridge成功。Browser/Keychain/media/P20各自门槛不变。本轮没有需要额外人类授权才能完成的普通工程收尾；如需恢复Files广泛访问，仍由用户在可信Mac终端另行决定与授权。

独立只读安全复审 ProductionAuthorityReview：findings=[]；独立发布复审 ProductionIdentityReview：未发现身份或发布阻断缺陷，confidence=0.91。两者均未执行生产变更或运行测试。复审明确保留：无生产历史/非空完成/真人/ChatGPT宿主证据，same-child metadata不支持；回滚须重新建立实时终态Oracle。复审全文及最终索引归档到受限根。停止在批准范围，不执行新部署、平台操作、D-R删除或push。

发布复审指出部分after证据最初仅有主执行者汇总；随后已补齐`D-R-after.json`、`shared-references-after.json`、`AI-health-after.json`及含逐工具canonical摘要的`full-tool-definition-comparison.json`。这些补充由主执行者实测保存，不冒称独立复审者已重新执行核验。两个复审都未发现must-fix；其原始限制说明完整保留。实际App窗口与控件以AX树观察，不是截图，也不伪称完成了真实OS banner或非空历史验收。
