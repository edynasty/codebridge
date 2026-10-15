# C-core工程验收自主收口（2026-10-15）

## 结论与口径

**C-core工程验收PASS并关闭；精确44a4fd5生产运行检查PASS。真实人类授权与C-widget分别OPEN，不重新打开已通过的工程项。本轮无需用户在线或参与逐项测试。**

生产源码：`44a4fd568cd0ef524fee467b64d22794cae0b4b6`。本轮没有发现需要源码修复的新缺陷，没有构建、重签名、再次部署、创建审批、决定审批或执行受保护能力。只更新验收文档、证据及状态；不执行D，不push。

本文按用户最新口径区分工程正确性、生产运行和人类意愿，不将签名UI夹具冒充真人，也不因没有重复真人点击而重开工程测试。此前[候选记录](phase3-approval-review-fix-20261015.md)和[生产更新记录](phase3-approval-review-production-20261015.md)保留当时事实；本文更新后续收口状态，不覆盖历史。

受限证据根：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-core-engineering-closeout-20261015T225152/`

目录0700，结构化证据0600。不记录bearer、API key、审批token或原始受保护_meta。主要生产观测时间为2026-10-15 22:52:17 +08:00，收口状态记录于22:54:47 +08:00；稳定性结论限于实际观测窗口，不承诺未来不会故障。

## 1. 当前生产运行与安全检查

| 项目 | 实际结果 |
|---|---|
| 主Daemon | PID52761，完整版本44a4fd568cd0ef524fee467b64d22794cae0b4b6，health=ok |
| 主Tunnel | PID52794，PPID52761，本地仅一个原ID客户端；restarts=0 |
| Approvals Only App | PID53860，实装签名App，argv含`--approvals-only`；PID与已批准切换后相同 |
| 数据库 | schema6，integrity=ok，外键异常0；没有初始化、迁移或业务数据修改 |
| Host IPC / Runtime | 签名App真实握手、runtime-health通过，原主Host/MCP socket不变 |
| MCP | 真实initialize、tools/list；remote_ai32/local_mcp29，完整描述符与正式候选及部署验收一致 |
| 私有工具 | approval_decide、approvals_pending、events_wait仍app-only，未出现在local_mcp29列表 |
| Widget resource | 实际resources/read为`ui://codebridge/approval-v2.html`；HTML SHA为`f5a4368d149b4a65215910502bf9b584982fe4c938851d3ab29e27ac9b804c81` |
| TCC隔离 | guard safe=true；Screen Recording、Accessibility、Input Monitoring检查均false |
| App / Computer副作用 | App event tap=0；Host reporting=false；host_instances=0；未启动普通Computer模式 |
| Tunnel控制面 | 原ID`tunnel_6ace4001a774819190343c58e84f70c0`；ready、control plane ok、catalog settled、discovery complete、startup probe succeeded |
| 原B配置 | 字节一致，SHA`f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068` |
| Files | remote_ai=false、local_mcp=false；未自动恢复广泛文件授权 |
| 外部依赖 | Docker七容器完整身份、启动时间、配置、挂载、restart policy及健康状态与批准部署基线不变；sub2api8080与agy-proxy8787实际HTTP200 |
| 旧Native Files | label未加载，原服务未复活，恢复材料保留 |

当前Tunnel不支持same-child MCP元数据，仍标记`unsupported_transport`。本地真实MCP、控制面readiness和历史ChatGPT调用分别构成各自证据，不把这些组合伪装成当前原生ChatGPT Widget渲染PASS。

生产签名本轮重新核验：Apple anchor+精确Identifier/Team strict/deep通过；Team `HXAV5ALQQG`，hardened runtime和Apple secure timestamp与manifest一致。这是Apple Development正式本机发行，不是Developer ID/notarized公共发行。

| 实装组件 | SHA-256 | CDHash |
|---|---|---|
| App executable | `82183d394903a1eeefe44b57b6f297158f25473817dd54ca6dc9a1c9b4525b93` | `dec9c1db8449836a54807b6085ddb40396259091` |
| Probe | `e534d26469554b4dd3e96e0c2e17984a8581b318b5ed7196686a48c96ed56b3a` | `9d75d0ea350f83532821f35fc5a3d76e58a801df` |
| 外置Daemon / App payload | `69378591d1ca8a26bf9b6ef9fcc71784cdf42a670468c5eedf892b1e35e9e59b` | `ff0b0eec449071714340a2f9ae26cff7ed938c8a` |

secure timestamp分别为2026-10-15本机UTC+8的22:27:48、22:27:46、22:27:47。候选manifest SHA为`43ba07ced21fc28dbbaae17018366481707faac0709b0eda4ad0406503e2c594`。

证据：`production-runtime-readonly.json`、`registry-full.json`、`tunnel-readonly.json`。

## 2. 历史审批、Grant、Journal和Session独立Oracle

直接以只读SQLite连接核对生产行与Journal，不调用可能触发懒清扫的approval_status，不用新审批或执行能力制造“零残留”。

| 对象 | 结果与含义 |
|---|---|
| Approval | 共5条，全部expired，pending=0 |
| Journal | 每条Approval恰一条requested和一条expired，位置有序，decided_at与过期事件一致，Session/verb/selector关联一致；无决定事件 |
| Grant | 表总数0；没有live、未消费、跨Session或历史无限期Once残留 |
| 实际执行 | Run、ProviderSession、BrowserSession、ComputerSession、Host instance、Artifact均0 |
| 保留Session | 6条open历史/测试Session；open不代表活跃Run或授权，不修改其状态 |
| Browser profile元数据 | 5条中4条deleted、1条ready；ready不是BrowserSession或实际Browser执行，不为凑零删除 |
| 前后对照 | Approval、Grant、Session业务行相同；未更改审批证据或生产业务状态 |

因此未发现活动测试授权、授权复活、重复终态审计或遗留执行风险。保留的Session/profile/Journal属于惰性历史与预备元数据，不等同权限。不存在必须通过生产破坏性清理解决的问题。

证据：`history-independent-oracle.json`、`directly-related-findings.json`、`status.json`。

## 3. 已关闭的工程Todo与证据复用

隔离证据根：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/approval-review-fix-20261015T221649/`

本轮验证源码/manifest与实装精确版本绑定，记录9个归档文件的SHA，并只读打开隔离数据库核对integrity=ok、外键异常0、无未终止Grant。没有重新启动该归档数据库上的服务，也没有重复UI或能力测试。

| 已关闭工程项 | 有效证据及边界 |
|---|---|
| 30秒缓存与真正期限分离 | 旧UI31.0785秒误拒绝复现；修复后真实30/60/90秒审阅及610.0297秒实际到期；到期禁用且无决定发送 |
| Deny / Allow Once / Revoke | 最终签名候选Daemon、真实Host IPC、链接实际MenuBarController/DaemonClient的签名AppKit控件驱动；Deny无Grant，Allow精确绑定，Revoke唯一终态 |
| Once期限与权限范围 | 固定300000ms、原Session/verb/selector/scope；remote_human不能经local_ui扩权；secure-fill既有本机专属gate回归保持 |
| 生命周期与事务 | TTL边界、重启/Session/历史无限期失效、Consume/Revoke并发、审计失败原子回滚、终态不可复活 |
| 交互与异常 | 重复点击、状态变化、失联/超时不重发、不把失败伪装空列表、完整上下文及真正倒计时 |
| 非缓存全量与安全审查 | Swift140项；Go22包通过、14包无测试；审批runtime/daemon race通过；独立最终安全审查无critical/必须修复项 |
| 签名IPC与无Computer副作用 | 签名身份、角色隔离、Runtime/TCC、mode互斥；当前实装approvals-only真实进程与event tap/Host状态核对 |
| 精确生产与恢复准备 | 已批准44a4fd5生产更新及本轮只读烟测；旧签名发行物、原B及一致schema6恢复材料保留 |
| 历史权限及审计Oracle | 生产5条expired、Grant0、执行0、Journal唯一且关联一致；不删除惰性元数据 |
| 文档与D计划 | 本文及approval-availability状态同步；D只读依赖/候选清单归档，未执行 |

细节见[修复候选验收](phase3-approval-review-fix-20261015.md)。`evidence-reuse-index.json`记录精确文件、SHA及复用结论。临时签名驱动只操作自身AppKit控件并限制隔离socket，不进入产品、没有产品自动批准开关、没有OS输入或屏幕采集。最终候选完整App的隔离入口曾因生产App已运行按互斥合同exit2；不能将该次拒绝启动冒充完整启动PASS。复用先前已验证的模式入口，并独立核对当前精确实装App正在受限模式运行。

本轮是有效证据复核与生产只读烟测，不是重跑上述全量测试；没有声称生产真人点击、实际Browser/Computer/Agent业务执行或远程Widget通过。未发现需准备新候选的直接相关代码缺陷；观察程序一次manifest字段拼写修正不涉及产品。

## 4. 产品可用范围与独立OPEN

- **C-core工程PASS并关闭。** 本机签名审批入口、期限、Policy/Grant/Journal安全链已验证，部署修复已生效；审批不会自动执行受保护能力。
- **生产运行PASS，限实际观测。** 主/Tunnel/App稳定、schema6及MCP/Runtime/TCC正常；本轮没有新服务窗口或生产状态变更。
- **真实人类授权观察OPEN。** 自动化证明功能，不证明某个人愿意授予生产权限。不为收口制造新请求或等待重复真人点击；未来真实使用时，由用户审阅来源、完整Session、资源和期限自行决定。
- **C-widget OPEN。** 原生宿主调用路由、平台缓存/资源实际加载、真实渲染、app-only回调、远程真人Allow/Deny以及普通结果/非审批拒绝的宿主表现仍未验收。functions.exec异常包装不证明Daemon协议缺陷；不重做E1、提示词绕过或无新判别证据的实验。
- **当前Files广泛访问未授权。** 历史远程read/edit/read及独立Oracle证据保留，但不能当作当前授权仍有效。只有用户确实需要时才在可信Mac本机授权remote_ai；local_mcp不自动授权。当前无需为工程收口执行该操作。

以上独立OPEN是如实记录的权限或宿主限制，不是留给用户完成的普通工程Todo。当前没有必须由用户马上决策/操作的事项。

## 5. D准入判断与最小静态计划（未执行）

**技术准备完成；当前D执行不准入。** D必须独立授权，且旧手册中的真人/Widget门须在未来D申请中被明确保留或调整，不能仅由工程PASS自动豁免。用户本轮接受工程/真人分轨，不构成D授权。

关键实际依赖：主B仍引用下列对象，绝不能整目录删除`CodeBridgeNativeFiles`、撤销共享凭证或原Tunnel：

| 必须保留对象 | 原因 |
|---|---|
| `CodeBridgeNativeFiles/credentials/api-key` | 当前主Tunnel控制面凭证引用 |
| `CodeBridgeNativeFiles/tunnel-client.yaml` | 当前主B的TUNNEL_CLIENT_CONFIG |
| `CodeBridge/vendor/tunnel-client/tunnel-client` | 当前主Tunnel vendor binary |
| 主B、主runtime.db与run目录、审批/审计记录 | 当前生产合同和数据 |
| 旧Native Files数据库/WAL/SHM、logs及发布恢复材料 | 本轮不授权删除，保留历史与恢复能力 |

可在未来单独授权中逐项列为退役候选的对象，仅为旧独立binary和静态启动材料：

- `CodeBridgeNativeFiles/bin/codebridged-native-files`
- `CodeBridgeNativeFiles/launchd.plist`
- `CodeBridgeNativeFiles/launchd.plist.before-proxy`
- `CodeBridgeNativeFiles/launchd.plist.before-tunnel`
- `CodeBridgeNativeFiles/launchd.plist.new-tunnel-candidate`

实际存在性、模式、尺寸、非敏感文件SHA及保留清单见`D-static-plan-file-inventory.json`；这些不是本轮删除授权。

未来D最小顺序：

1. 获得独立D授权，明确独立OPEN处置、逐路径白名单和归档保留期限。
2. 再次只读确认唯一原Tunnel客户端、主服务状态、旧NF未加载、当前B依赖与必须保留清单。
3. 对获批的旧独立binary/静态入口按原元数据归档并核对摘要；不触及共享凭证/YAML、数据库/审计与既有恢复材料。
4. 只退役获批旧对象，不重启主服务，不撤销身份，不新建Tunnel，不删除整个目录。
5. 实测MCP32/29、Tunnel/Runtime、Files授权原态、旧服务不复活，归档证据。
6. 文件级恢复仅恢复归档对象与元数据；主Tunnel持有原ID时绝不bootstrap旧NF。若必须恢复旧服务，另走已批准的B排他回退程序，不能自动形成双客户端。

现有恢复材料位于`production-approval-review-20261015T224254/rollback/`，旧NF原plist仍在`production-B-preflight-20261015T114720/quarantine/Native-Files-installed.plist`；同卷原App交换位置`/Applications/.CodeBridge-review-44a4fd5.app`保留。已验证准备条件，不声称本轮执行过回滚。后续若出现候选Once，恢复旧二进制前须先安全终止并核对，不复活授权、不覆盖后续审计，不恢复v3或擅自启动旧NF。

## 6. 本轮完成边界

自主工程检查、历史Oracle、有效证据复用、设计状态、收口文档及D静态计划全部完成。没有活动测试授权需清理，没有新代码缺陷需签名候选，没有必须立即请求的人工步骤。

保留真实人类意愿与C-widget的独立OPEN。生产服务、数据、Files授权、Docker、Tunnel、Widget及旧NF隔离状态均不由本轮修改；停在已授权边界，不执行D，不push。
