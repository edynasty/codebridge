# Phase 3 — 集成正式签名候选与独立验收（2026-10-16）

> 后续最终门禁发现旧 URI 缓存兼容阻塞：本文件的 `2a6de82` 工程证据保留，但该候选不再是可执行发布目标。替代候选 `4f0a6c6` 已修复并通过[最终门禁](phase3-final-release-gate-20261016.md)；下文“无旧 URI alias”与旧候选发布请求属于当时方案，不适用于新的执行合同。

## 1. 裁决

**集成工程及正式本机签名候选：PASS；未部署生产、未 push。**

精确发行源码：`2a6de829d96b57af61fe7e0a5a6548f4ba7fea18`。生产仍为 `44a4fd568cd0ef524fee467b64d22794cae0b4b6`。C-core/D-R 既有 PASS 不重开；C-widget **BLOCKED / 真实宿主测试冻结**。P20 ModelPolicy/browser_executor 仍是 DRAFT，本轮未实现。

本机候选：

`desktop/macos/build/production-release-integrated-2a6de82-20261016/`

manifest SHA-256：`6012d2f798d20499aa5704af527f329b8b9e1bbb89b30ead4f8aef889f9e0b06`。

本轮受限证据：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/integrated-release-20261016T163548/`

候选可申请受控本机生产维护窗口，不代表所有 CI、平台、通知或人类授权门槛全部关闭。原生 Darwin ACL staticcheck SA1019 与远程 Linux CI/required-check enforcement 继续 OPEN，不用 suppression 或放宽权限消除它们。正式分发范围为 **Apple Development 本机签名**，不是 Developer ID 或公证发行。

## 2. 功能提交与集成关系

| 提交 | 纳入范围 | 真实验收边界 |
|---|---|---|
| `8ea14cfba0fdc8404ed12370a02ca95d03767080` | Widget 决定生命周期、重复提交/未知回复保护 | v3 修复已包含在当前 v4；旧签名候选原样保留，不冒充集成件 |
| `9e078d4f1abfb6e536e5668766d02875753fd99b` | 原生只读 Inspector、CI 本机安全入口 | App-only IPC；不增加 MCP 或执行入口 |
| `c0551fe57fda8bf6595d2770eed9cd84a18b63dd` | Go 1.26.9 / 依赖安全补丁、固定分析工具 | 源码构建才包含补丁，生产旧二进制不因此被修补 |
| `eb251dce58ad7d2da17698f7d3ca6b017d4857e7` | 本机 Completion、Widget Follow-up、原生投影合同 | v4 watch 使用隐藏 metadata；本机测试不是 ChatGPT 宿主 PASS |
| `1faff8764e52f8b22b46ec6638f85e532a099703` | Run-bound 原生历史 reader/Inspector | OMP/Codex/OpenCode partial ProviderSession projection，不保证完整或精确单 Run transcript |
| `9d13166f26d8767593c931faa18c08dc0dd6c31a` | 新 `--runtime-only` 产品入口；HOME 一致的完成收件箱路径 | 保留 approvals-only；不创建 Computer host |
| `2a6de829d96b57af61fe7e0a5a6548f4ba7fea18` | NativeFilesOnly 不注册 Runtime 方法 | 采用已有工作树一行补丁，精确归档暴露的依赖已关闭 |

所有可执行候选从精确 `git archive` 的独立源码目录构建，不从带未提交更改的工作树或旧 SwiftPM 对象链接。已有旧证据文档的未提交改动未纳入、未覆写。首个归档 CI 证明：只检查工作树会掩盖未提交的 NativeFilesOnly 修复依赖；已有永久回归确实捕获它，未删除/改写断言。

## 3. App 产品入口裁决

旧实现只在正常模式提供 Inspector/Completions，但正常模式会创建 ComputerEngine、输入 monitor 和 HostStateReporter；直接要求生产从 Approvals Only 切成正常模式会引入无必要的 Computer host。最小修复是新增同一签名 App 的显式 `--runtime-only`，复用 restricted delegate/menu/既有观察组件。

| 模式 | 审批 | Inspector / History / Runtime status | Completion inbox / monitor | Computer / Reporter / Installer / Credentials / Probes |
|---|---|---|---|---|
| 无 mode flag，原正常模式 | 有 | 有 | 有 | 保留既有行为，不自动选择 |
| `--approvals-only` | 有 | 无 | 无，不构造 monitor | 无 |
| `--runtime-only` | 有 | 有 | 有 | 无 |

mode 在正常 delegate 和 Computer 创建之前解析。受限模式混用 runtime CLI、probe、权限请求、另一模式或未知 flag 都拒绝；已运行实例不能被再次打开悄悄切换。错误连接不会 fallback 到正常 host。Completion retention 改用 HOME-aware `HostIPCPaths.applicationSupportDirectory`，与 socket 路径一致；正常 HOME 下路径不变。

未来获批更新后，明确退出旧 App，再使用：

```bash
open -a /Applications/CodeBridge.app --args --runtime-only
```

当前没有执行这条生产启动命令。实际候选主入口在检测到已运行的生产 App 时正确 exit 2，未触碰原实例。隔离签名 harness 编译真实 RestrictedAppDelegate/Menu/Inspector/CompletionMonitor，验证真实菜单 action、IPC、UI 与 teardown；**不把 harness 冒充完整发行 App 主入口在无竞争生产环境中的启动验收**。最终部署窗口仍需检查真实新 App 的模式/PID/无 Host reporting。

## 4. Widget v3/v4 风险裁决

纳入 v3 安全修复，保留独立旧候选；不单独部署已经落后于安全工具链的 8ea14cf。集成源码已经包含 v4 Follow-up，因此本次是 **v3 生命周期保护 + v4 completion watch/Follow-up**，不能把所有 Widget 差异描述成 v3 URI 改名。

- 同 iframe 一次决定、进行中/终态/未知态不复活、旧回包不能覆盖新审批、未知传输结果禁止自动重试，均保留。
- approval_decide、approvals_pending、events_wait 仍 app-only，无 renderer；不向模型暴露审批能力。
- token 只在受保护 `_meta` / iframe 内存；不进入模型、DOM、widgetState 或 Follow-up 文本。IsError、Policy、Once、Session/Scope 合同不改。
- 九个 renderer 入口引用 `ui://codebridge/approval-v4.html`；resource MIME/CSP 和实际 HTML 字节已校验。普通结果关闭请求仍依赖宿主，不能保证清除外层空卡片。
- v4 使用宿主可选 Follow-up API，缺失时显示限制；隔离回归不是原生宿主可用性证明。
- 生产/平台缓存仍可能引用 v2。未来上线不能声称旧缓存会自动更新；原应用的一次元数据刷新需要明确平台授权，本轮没有刷新、临时 HTTPS 或真实审批实验，也不增加旧 URI shim。

**推荐：纳入本机集成候选；C-widget 和真实 ChatGPT Follow-up 均继续 BLOCKED/未验收。** 不把其列为本机 readonly Runtime 产品可用的必要前置，不为排障盲目部署或扩大模型工具。

## 5. 正式发行物身份

构建工具链实测 `go1.26.9 darwin/arm64`，Daemon CGO=1 以保持 Security framework 实时签名验证；既有 `build-app.sh` 从独立 archive 源码重新构建 Swift，不复用工作树对象。构建号与 Daemon version 均为完整源码 SHA。无 embed-phase0 acceptance metadata、无测试自动批准入口。

| 发行物 | SHA-256 | CDHash | Secure timestamp（本机时间） |
|---|---|---|---|
| App 主可执行件 | `64760817384e63dc4bc4f6dd8a1b1f38a29ad55e4b4fbf120fa9f3c0f88d2de7` | `4e02869ffc9afc88aaccb3ca1f681ddfa5af53ef` | 2026-10-16 16:45:23 |
| Probe | `f84314ff97c5df26dcd0d2184fd46b3aacefd7816572d48c50348fe8bf8cdcb1` | `c757c8792b9b5deb9ac20a7c2d3f2aaa0dd2aa90` | 2026-10-16 16:45:22 |
| DaemonPayload / 同字节外置 Daemon | `62959ab075072e9d2cc8aee234937aed5cb1621b63debf9615b7d55c4110aef6` | `5b6660e104223b2907726f1a66d244712cb5d085` | 2026-10-16 16:45:23 |

Apple Development，Team `HXAV5ALQQG`，hardened runtime；App `com.codebridge.app`、Probe `com.codebridge.probe`、Daemon `com.codebridge.daemon` 的 strict/deep + Apple anchor/精确 ID/Team requirement 全通过。manifest 附全部 sealed bundle 文件摘要和源码/工具链/验收范围。外置 Daemon 与嵌入 payload 字节一致；构建输入及临时 driver 不留在候选目录。

## 6. 本轮执行结果

| 检查 | 结果与限制 |
|---|---|
| 最终精确 archive `make ci` | PASS；非缓存全包 Go、fmt、vet、build/package/plugin smoke |
| `make test-race` | PASS；Darwin arm64 全包非缓存，176.28 秒，无 package 排除或真实 capability fixture opt-in |
| Swift | 82 IPC + 66 Computer + 25 App = **173 / 0 failures**；测试提交9d13166的Swift字节与最终2a6de82一致，后者仅增加Go注册guard |
| Node Widget | **18 / 0 failures**；旧决定安全与新 Follow-up 生命周期回归 |
| `make vulncheck` | 0 可达/已导入包漏洞；1 未导入 OpenPGP 模块 advisory 保留，不宣传所有模块无 advisory |
| `make secrets` | Gitleaks 8.30.1、215 commits、100% redact，无 finding；未放宽既有规则 |
| native staticcheck | **OPEN**：只有既有 Darwin ACL SYS_FGETATTRLIST SA1019；未 suppress/改弱ACL |
| Linux CGO=0 全仓 cross-build | PASS；不是 Linux 上实际运行测试或 CI green |
| 真实签名候选 CLI / Host IPC | 双向 peer signature、runtime.health 和 run_history PASS；schema6、Daemon三项TCC=false、safe=true、reporting=false |
| 真实 restricted delegate/AppKit | Runtime Only 菜单、Inspector/Completion action、生命周期、断连、重放 PASS；自身NSView位图，不是屏幕采集 |
| 三 Provider 原生历史 | OMP 3页5行；Codex 3页4行；OpenCode 2页4行；role/time/tool关联/partial、跨Run和篡改cursor拒绝 |
| 完整 MCP 描述符 | remote32/local29；remote逐项仅v2→v4 URI差异；local完整相等；3个app-only边界保持 |
| Widget资源 | 实际 resources/list/read、URI、MIME、HTML 与当前候选一致；不代表ChatGPT资源加载 |
| JSON Schema | 实际三Provider历史页及Completion replay通过Draft2020-12/日期格式校验 |
| 独立只读Oracle | signed CLI历史读前后Journal **24→24**、所有entity计数相等；三种原生source文件SHA不变 |
| 集成隔离Store | schema6、integrity=ok、FK=[]；6个synthetic completed Runs、3个可信ProviderSession；Approvals/Grants/Browser/Computer/Credentials/HostInstance均0 |
| 官方现有 unified-smoke | 精确签名Daemon + 独立launchd，19 PASS、4项该命令未覆盖gate如实BLOCKED；额外signed App Runtime证据单独补齐其Runtime positive，不补造Computer/Browser/ChatGPT |
| 同库旧新签名二进制兼容 | 44a4fd5重开候选fixture schema6、integrity/FK和entity计数正常；新客户端对旧Daemon run_history拒绝invalid_params；候选再重开后可信history成功 |
| 清理 | 自有candidate/old兼容job均bootout；私有workspace/DB/socket/driver/源码归档删除；发行候选及受限证据保留 |

完成事件两条由隔离 seeder 通过真实 Store Admit/Begin/Finish API 写入，是合成已完成数据，没有 Provider/model 执行；真实feed/IPC/菜单收到并重放。Presenter为记录夹具，未请求系统通知权限、未提交真实OS banner，不宣称banner已验证。完整原生历史仍是partial provider-session projection，过滤隐藏推理/arguments不是通用DLP。

同库兼容夹具的Grant为0；非空期限/撤销/消费/重启/Session/并发/审计failclosed合同由本轮非缓存永久回归及已有正式签名审批验收覆盖。没有声称签名兼容smoke单独证明所有历史Grant组合或完整数据库逐行一致。完整升级/恢复见[执行合同](../integrated-release-plan-20261016.md)。

## 7. 独立复审与失败保留

IntegratedSecurityReview 覆盖跨功能授权/脱敏/绑定、完成/Follow-up生命周期、scope、v3/v4以及最终restricted mode，无剩余 actionable finding；复审是只读源码分析，不冒充独立运行测试。随后对NativeFilesOnly已有guard单独复核，结论与现有测试/产品合同一致。ReleaseContractReview 独立整理升级与旧二进制恢复边界；父执行者填入实际身份、验证并限定证据。

保留失败，而非把最终结果写成初次即通过：

1. 首个干净archive缺少工作树已有guard，永久回归报告 NativeFilesOnly 注册runtime commands。采用原补丁提交后，最终archive全CI/race通过。
2. 父证据进程umask077继承给测试，使故意创建0644/保留mode夹具变0600，触发两项正确失败。只对测试子进程使用umask022，证据仍0700/0600；未修改产品权限或测试预期。
3. 首次临时driver编译的父工具时限中断，无完成产物；确认无残留compiler后只重试失败步骤，签名/实际UI最终通过；正式候选没有重复构建。

## 8. 生产保护与外部环境观察

生产App/Probe/Daemon/B四件SHA前后完全相同；旧8ea14cf目录全部8件文件摘要相同。生产健康复核仍为44a4fd5、Daemon **52761** / Tunnel **52794**、schema6；现有Approvals Only App原PID53860没有由本任务退出/切换。Files remote_ai=false/local_mcp=false、generation0保持。只读基线审批5条全expired、Grant0、Run/BrowserSession/ComputerSession/ProviderSession0，open Session6不等于运行任务；没有创建生产审批或改变授权。B摘要仍`f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`。共享凭证/YAML/vendor未移动或写入；最终凭据证据仅保留引用路径/存在/权限，不保留正文或digest；D-R归档没有操作。

**不能声称所有容器身份未变：** 本轮只执行docker ps和单次只读inspect；前后七容器都运行、五个配置health者healthy，但sub2api ID由`4ed92f2d…`变为`63d6f736…`，后者Created `2026-10-16T08:37:19.647830252Z`，镜像`sub2api-local:0.2.17-modeltrace-bankcache-v63`；其余六个完整ID相同。没有本任务发出的Docker变更命令，原因未在本范围建立，不把外部活动隐瞒为“Docker全程身份不变”。最终服务healthy不证明整段零停机。未来维护窗口必须重新取基线并排除并行部署，不能沿用此次容器ID或PID。生产运行未因本候选准备执行任何停止/重启。

launchd读取曾包含无关继承环境，证据立即移除整个 inherited environment 段；归档不保留凭据正文。bearer仅在内存完成只读MCP基线读取，不写入argv/证据/报告。

## 9. 准入与下一次授权

已关闭：跨功能源码集成、readonly产品可达入口、精确archive依赖、同构建Go/Swift/Node回归、真实签名候选/IPC/AppKit、MCP完整定义、三Provider与schema6双向重开、恢复合同和本地证据。

继续OPEN：Darwin ACL API告警、Linux实际CI/required checks、真实系统通知banner、ChatGPT iframe/Follow-up及真人授权观察、P20/media/Keychain等原独立门槛。C-widget不因本候选改变。

需要的下一次授权仅是：**精确2a6de82/指定manifest的受控生产更新，包含旧App优雅退出、新Runtime Only启动、统一主Daemon/Tunnel短时重启及失败恢复44a4fd5/B-exit；保留schema6/数据/共享身份/D-R/Docker，不自动Files授权。** 平台元数据刷新、真实Widget测试和人类Files授权不包含在普通本机部署许可内。没有本轮必须用户操作；准备工作完成后停止，不执行生产或P20。
