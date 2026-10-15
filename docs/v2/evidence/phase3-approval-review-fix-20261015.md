# 审批确认窗口 stale/expired 修复与签名候选（2026-10-15）

## 技术裁决

**C-core 工程自动化验收 PASS；正式签名候选 PASS，未部署生产。生产真人授权未完成；C-widget OPEN；不执行 D，不 push。**

源码提交：`44a4fd568cd0ef524fee467b64d22794cae0b4b6`。仅修改 MenuBarController.swift、ApprovalNativeMenuTests.swift 和 approval-availability.md。其他既有未提交调查/生产证据文档未混入源码提交。

候选目录：`desktop/macos/build/production-release-approval-review-44a4fd5-20261015/`。
manifest SHA-256：`43ba07ced21fc28dbbaae17018366481707faac0709b0eda4ad0406503e2c594`。
受限证据：`~/Library/Application Support/CodeBridgeReleaseSnapshots/approval-review-fix-20261015T221649/`。

## 根因与最小修复

此前 UI 的决定和撤销在 runModal 返回后检查共享列表缓存的 isFresh；该缓存固定30秒失效，与 pending 的10分钟、Once的300秒不是同一合同。旧0689776源码编译出的真实签名原生 UI 在实际停留31.0785秒后返回“Stale or expired”，决定没有发送、请求仍未终止，复现成立。此前生产人工操作也曾遇到真正的请求截止，不能把所有过期现象都归因于30秒缺陷；生产历史请求不再重试。

修复保留列表30秒缓存新鲜度和打开确认前的权威刷新；确认框捕获完整审批/Grant上下文与服务端时间，通过包含系统休眠的 ContinuousClock 推进。倒计时显示真正的服务端期限，到期禁用所有非Cancel按钮；不重新启用因scope/上下文问题禁用的按钮。

点击后：同时核对捕获截止时间，后台重新读取并验证 approval_status；要求完整 Equatable 记录与用户审阅值一致，再次检查捕获连续时钟与最新服务端时间，最多发送一次决定/撤销。变化、失联、消失、终态或过期都不发送；超时不重试。服务端事务仍最终决定 pending、Session、原请求路由和scope、Grant绑定及消费/撤销竞争。

不修改 Go 后端、数据库schema、Host IPC合同、审批10分钟期限、Once固定300秒、Widget、IsError、MCP工具或信任边界。不增加产品自动批准开关。

## 实际验证

### 回归与独立安全审查

- `swift test --package-path desktop/macos`：140项通过（IPC66、Computer66、原生App8）。新回归覆盖30/60/120/599与600秒边界、Once299/300秒、真实NSAlert到期禁用、scope禁用不被倒计时重新开启。
- `env -u CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES -u CODEBRIDGE_A20_BRIDGE go test ./... -count=1`：22包通过，14包无测试。
- `go test -race ./internal/runtime ./internal/daemon -run 'TestApproval|TestCredentialDeleteEndsApprovalOnceAtomically|TestMalformedHistoricalApprovalJournalDoesNotBlockLifecycle' -count=1`：两包通过。复用并重跑既有精确deadline、事务锁后计时、渠道防扩权、secure-fill本机gate、Once消费/撤销并发、审计失败回滚、重启/Session/历史授权终止和不可复活反证。
- 独立reviewer对最终绝对路径补丁复审，无critical或必须修复项。审查建议补上worker查询后的捕获deadline复核，已落实；新增测试的日期epoch错误已修正，最终全量通过。

### 真实签名进程、Host IPC 与原生控件

沿用已验证临时签名验收驱动，链接真实MenuBarController/DaemonClient代码，通过自己的实际NSMenu/NSButton操作，不用屏幕采集、OS输入注入、生产自动批准或签名绕过。驱动只允许/private/tmp隔离socket，不能作为产品启动参数使用，不进入候选。

| 场景 | 实际停留秒数 | 结果 |
|---|---:|---|
| 旧UI Deny | 31.0785 | 误拒绝复现，无决定发送 |
| 修复UI Deny，含重复点击 | 30.0446 | Deny、无Grant、唯一决定事件 |
| 修复UI Allow Once | 60.0466 | Once精确scope/Session/selector，TTL300000ms |
| 修复UI Deny | 90.0332 | Deny，无Grant |
| 修复UI Revoke | 90.0512 | revoked，唯一撤销审计 |
| 最终签名候选 Daemon + UI Deny | 30.0224 | Deny，无Grant |
| 最终签名候选 Daemon + UI Allow | 60.0864 | 精确Once300000ms |
| 最终签名候选 Daemon + UI Revoke，含重复点击 | 60.0895 | revoked，唯一终态/审计 |
| 真正pending过期，连续实际等待 | 610.0297 | 决定按钮禁用、未点击/未发送，expired+单一过期Journal，无Grant |

确认框打开后另一个隔离签名客户端Deny：原Allow审阅点击后显示“Request changed…No decision sent”，只有另一客户端的一条拒绝决定，无Grant。另一个独立隔离Daemon在确认框打开后停止：UI显示明确status unavailable/no decision sent，无Grant、无能力执行。不会把查询失败伪装成无待审批。

独立SQLite/Journal核对：原请求remote_human，决定local_ui；Once仅绑定原Session、原verb和完整selector，scope=once、expires_at-created_at=300000ms；Deny无Grant、重复Revoke无重复事件、没有跨Session授权。结束时两隔离实例pending=0、live Once=0；BrowserSession/ComputerSession/Run/ProviderSession/Host instance全0。SQLite backup API归档的独立快照integrity=ok、FK=0。

真实签名最终App通过runtime-health、approval_status及双向身份检查；Probe只执行signing。TCC safe=true，三个检查false，Host reporting=false；自己的UI进程无event tap。生产App保持运行，因此最终候选完整App的approvals-only入口按既有互斥合同exit2拒绝同identity模式竞争，不停止生产App来制造条件。原生UI自动化由签名临时驱动运行相同代码；这不是最终App完整启动或生产真人点击的伪造PASS。此前0689776的approvals-only生产无Computer副作用证据可复用，入口分支本轮未修改。

最初直接从IDE控制进程启动隔离Daemon时继承了IDE的TCC归属，guard拒绝，未创建审批；改用隔离launchd后safe=true。未修改任何TCC权限。隔离Job、临时数据库/socket/source副本已停止移除，受限证据及一致快照保留。

## 正式候选身份

App0.1.0，build和Daemon version为完整源码SHA；Probe以bundle build与摘要标识。Team `HXAV5ALQQG`，Apple Development、hardened runtime、Apple secure timestamp，Apple anchor+精确Identifier/Team strict/deep验证通过；不是Developer ID/notarized公共发行。

| 组件 | SHA-256 | CDHash | secure timestamp |
|---|---|---|---|
| App executable | `82183d394903a1eeefe44b57b6f297158f25473817dd54ca6dc9a1c9b4525b93` | `dec9c1db8449836a54807b6085ddb40396259091` | 2026-10-15 22:27:48 |
| Probe | `e534d26469554b4dd3e96e0c2e17984a8581b318b5ed7196686a48c96ed56b3a` | `9d75d0ea350f83532821f35fc5a3d76e58a801df` | 2026-10-15 22:27:46 |
| Daemon / payload | `69378591d1ca8a26bf9b6ef9fcc71784cdf42a670468c5eedf892b1e35e9e59b` | `ff0b0eec449071714340a2f9ae26cff7ed938c8a` | 2026-10-15 22:27:47 |

使用原build-app.sh和实际Apple identity；源码build输入已本地提交，无重签名生产文件。最终真实initialize/tools/list远程32、本地29，完整描述符与上一正式发行物一致；Widget v2 URI/HTML SHA保持`f5a4368d149b4a65215910502bf9b584982fe4c938851d3ab29e27ac9b804c81`。三个app-only工具没有向模型开放。schema6、Runtime、Probe及资源读取均实测。

## 生产实际状态与未完成项

本轮前后只读核对：生产仍0689776，主PID72381；生产App/Daemon/Probe/B字节摘要与进程不变，旧测试审批及Grant未由本轮修改；七个Docker容器完整身份/启动时间/状态/配置不变。Files只读status当前remote_ai=true、local_mcp=false；没有授予、撤销或复制。没有重启生产Daemon/Tunnel、创建新生产审批、修改Widget/连接、D或push。既有生产授权测试截止/终态以生产记录为准，不以隔离成功替换。

| 分轨 | 当前结论 |
|---|---|
| C-core工程自动化 | PASS，源码修复、非缓存回归、安全审查、签名候选和真实隔离UI闭环完成 |
| 生产运行验证 | 原0689776持续运行，本轮无变更；新修复候选尚未部署，不能标记生产修复PASS |
| 真实人工授权验收 | 尚未完成；用户已确认旧Approvals Only菜单可见，但此前没有完成有效期内的Deny/Allow/Revoke闭环 |
| C-widget | OPEN：原生宿主/渲染、app-only回调、真人远程审批及普通结果表现；不重复旧实验 |
| D | 不准入、不执行；需要核心修复生产验收、接受分轨边界、无旧依赖及单独授权 |

## 下一次最小生产更新与恢复

这是待批准方案，不是本轮执行记录：

1. 批准精确44a4fd5候选的App/Probe/Daemon受控更新及恢复；确认空闲、唯一原Tunnel、原B/schema6、当前pending/Once范围，保存原068签名发行物和停writer后的恢复材料。不使用Installer、不初始化DB。
2. 停统一主和原Tunnel、确认退出；同卷原子替换三发行物；原B.plist启动，保留原Tunnel/控制面/代理/DB。启动将终止pending和未消费approval-bound Once，需记录具体范围。
3. 核对精确版本/签名、schema6 integrity/FK、signed Runtime、32/29完整定义、Widget不变、Tunnel排他readiness及Docker/旧NF隔离。重启清除Files内存grant；只由用户可信Mac本机另行授权，local_mcp不授权。
4. 如失败，先通过新管理通路终止/核对候选Once，再恢复原068签名B服务与同一schema6。未知授权fail closed；不恢复grant/token、不启动旧NF或v3、不覆盖后续业务数据。
5. 真正需要用户参与只有：批准生产发布；发布后一次确认真实App模式/上下文并在有效期内Deny、Allow Once后Revoke（按顺序生成请求，自动化不代替真人）；需要Files时独立本机授权。不再把30/60秒停留、并发、expiry、错误注入、重复点击或审计核验交给用户。

下一轮生产运行验收与真实人类授权应分别记录；本机工程PASS不冒充ChatGPT Widget PASS。完整执行日志、原生控件采样/自身视图PNG、独立DB快照和Oracle均位于上述0700目录，日志/证据0600，不保留token或原始受保护_meta。
