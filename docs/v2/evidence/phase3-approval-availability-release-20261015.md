# 本机审批与 Once 生命周期正式候选（2026-10-15）

## 结果与范围

**候选 PASS（隔离签名发行验收）；未部署生产。C-core 的生产真人验收 OPEN；C-widget OPEN；D 不具备准入条件。**

最终发行源码：`06897768110dfaa151d9eb087f70550409e5ab29`。

本地实现提交：
- `8e3c7e921ab17b30de9443ddc0f54126b08e2b86`：审批事务、Once 生命周期、Host IPC 管理合同与原生受限 App。
- `5162fae942fd53fd8bb4a243fbb22c24b1261f61`：将本机审批管理上下文与 MCP Widget DTO 分开。
- `06897768110dfaa151d9eb087f70550409e5ab29`：恢复既有 Widget 字段的精确 optionality，同时保留本机管理字段完整性。

发行目录：`desktop/macos/build/production-release-approvals-0689776-20261015/`。

`manifest.json` SHA-256：`ea8314747880b29ed0a6d5747dcdd1b277ceb7e99633317d8a050c18aae62d46`。

完整受限证据：`~/Library/Application Support/CodeBridgeReleaseSnapshots/approval-availability-release-20261015T110514Z/`；最终候选证据子目录 `candidate-0689776/`。父目录0700，JSON、日志、自己的 UI 图像和隔离 SQLite 快照0600。未输出 bearer、审批 token 或生产凭据正文。

生产仍为 `13fda230b1e818c25d350ba542995dca8aad3725`。安装的 App/Probe/Daemon 和主 LaunchAgent plist 的前后 SHA 完全相同。本轮没有生产 socket 调用、数据库写入、服务重启、Files 授权变更、生产 App 启动、Docker/Native Files/Tunnel 操作、D 或 push。原有调查文档的未提交变更保留，未作为构建输入混入候选。

## 修复与安全不变量

| 原问题 | 实现与验收 |
|---|---|
| local_ui 可扩大 remote_human 请求的范围 | 在持久化决定事务内分别检查原请求路由与决定路由。原 remote_human 请求仍禁止 Project/Always、secret.read/cloud.upload；不是仅隐藏按钮 |
| pending 只靠节流清扫 | 获得数据库写事务后采样决定时间，精确检查 `now < requested_at + 10m`。到期状态和事件同事务提交，再拒绝决定 |
| Once 无截止且可长期残留 | 固定服务器300秒入场窗口。消费、撤销、到期、重启、Session 非open均不能恢复授权；旧无限期 Once 不补发期限 |
| Consume/Revoke/审计不一致 | 三条实际消费路径和撤销使用写事务与 guarded tombstone；唯一终态和 Journal 同步提交。注入审计失败时状态与部分事件整体回滚 |
| Session 或凭证结束未完整审计 | Session 归档与关联 Once 终止同事务；凭证删除逐条结束匹配的 approval-bound secret.read Once，保留其他凭证 Project grant 的原处理 |
| PutGrant 可复活结束权限 | 终态不可 upsert 复活；既有 approval-bound Once 的权限字段不可被重写。旧 smoke 的恢复 revoked Grant 路径删除，后续阶段须重新走真实请求/真人审批 |
| 本机列表失败伪装空列表 | 新 `approval_status` 明确报告错误/不兼容，返回全体 live Once 与最近100条终态。`approval_revoke` 精确核验 grant_id + approval_id；重复操作不重复审计 |
| App 启动审批同时启用 Computer host | `--approvals-only` 在普通 delegate/engine/tap/reporter 创建前分流。无 Installer、凭证、probe 或 Computer 管理入口；退出也不发送普通 host teardown |
| 来源上下文易误读 | 原生详情完整显示审批、路由、Session 所属角色、Session、verb、selector、截止与效果。远程描述标记不可信；控制字符、双向格式字符及Unicode行/段分隔符转义。回车默认 Cancel |

保留 secure-fill 的既有本机专属 secret.read Gate：远程所有的 Session 可以请求服务器明确要求的 local_ui gate，但 remote_human/token 不因此获得秘密访问权。Files grant 与这些授权完全分离。

`approval.decision` 和两个管理命令继续要求真实签名 App；决定增加 runtime capability 与实时 peer 签名复核。没有新增 schema、MCP 工具、Host IPC method、服务或信任角色。token 仍只在服务内存和受保护的 Widget `_meta` 通路，不进入本机摘要、Journal 或可见 UI。

## 真实验证

### 非缓存回归与独立审查

- `env -u CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES -u CODEBRIDGE_A20_BRIDGE go test ./... -count=1`：**22包通过，14包无测试**。最终源码重新运行通过。
- `swift package clean && swift test`：**136项通过**（IPC66、Computer66、AppKit4）。此后 Swift 源码未改变，最终签名构建重新编译。
- `go test -race ./internal/runtime ./internal/daemon -run 'TestApproval|TestCredentialDeleteEndsApprovalOnceAtomically|TestMalformedHistoricalApprovalJournalDoesNotBlockLifecycle' -count=1`：两包通过。
- 回归包括 exact deadline、取得事务锁后计时、服务锁/清扫等待跨过期限、原路由防扩权、secure-fill 本机 gate、三个消费路径、Consume/Revoke 并发、重复决定、过期/撤销/重启/归档、历史无限期授权、审计失败与跨 Session/绑定拒绝。
- 独立安全审查发现的消费时间过旧、凭证删除终态审计缺口已修复并复审，无残留 critical finding。App 审查发现的 Unicode 来源行伪造已转义并回归。历史 malformed JSON Journal 用受保护解析，不能阻断清理或猜造来源。

### 最终签名进程、IPC 与 UI

- 最终签名 App 通过真实 `--runtime-health`、`approval_status` 访问隔离签名 Daemon；schema6、TCC guard safe=true，Screen/AX/Input preflight均false。
- 实际启动最终 App `--approvals-only`，PID **55075**、PPID1，由唯一临时 gui launchd job 托管。`CGGetEventTapList` 成功且无该PID；前/中/后 Host reporting均false，host_instances=0。BrowserSession、ComputerSession、Run、ProviderSession均0。只看到 Daemon 启动时既有 `computer.state.recovered`，没有 App Computer state 上报。
- 混合 `--approvals-only --runtime-health` 实际返回exit2；未回落普通模式。
- 真实 diagnostics/harness 对 runtime.command、approval.decision 均拒绝；Daemon binary冒充 app 身份连接被拒绝。共6项真实拒绝，不只依赖测试 verifier seam。
- 原生 UI 使用临时签名验收驱动，链接与最终发行物相同且未改变的真实 MenuBarController/DaemonClient Swift 源码。通过自己的实际 NSMenu/NSButton 控件进行 Deny、Allow Once、Revoke；请求和决定均经过最终签名 Daemon 的真实 IPC。驱动不进入发行物、不提供产品自动批准开关。
- 最终 Deny=`apr_37a942622faa`；Allow=`apr_d5e0e9a0aa11`。两个合法独立 remote_ai Session 各只调用一次 request-only browser_start；没有能力入场。Deny没有Grant；Allow产生scope=once、精确300000ms期限的Grant，立即通过原生Revoke终止且恰一个撤销事件。
- 独立 SQLite Oracle核验原请求remote_human、决定local_ui、Session绑定、期限、终态与审计；BrowserSession/ComputerSession/Run/ProviderSession仍均0，live Once为0。
- 自己的 NSView 缓存图像证明完整上下文可读；系统 vibrancy 的标题/按钮在缓存PNG中不能完整合成，因此不冒充完整桌面截图。实际控件启用状态、点击、RPC和终态另有记录。**这是隔离自动化原生 UI 验收，不是生产真人或 ChatGPT Widget PASS。**

### 历史授权与回滚兼容性

最终签名 Daemon在隔离schema6库中启动，实际将历史零期限Once标为 `invalidated/legacy_unbounded`，有限期未用Once标为 `invalidated/daemon_restart`，pending标为expired，均在ready前完成。然后停止候选，用原正式签名13fda23 Daemon打开**同一候选写入的库**：schema6、integrity=ok、FK=0，旧读者的live谓词结果0，能力执行表仍0。没有schema降级或Grant恢复。

只读隔离库证据归档使用SQLite backup API并验证integrity/FK。一份不含WAL的直接主文件复制曾被完整性检查拒绝，已删除且未用于验收/恢复；最终快照与源均integrity=ok。该问题属于隔离证据复制流程，不是生产数据或Daemon数据库损坏。

### MCP 与 Widget 不漂移

最终真实 initialize/tools/list：remote_ai32、local_mcp29；所有完整描述符的canonical SHA逐工具与13fda23正式manifest相同。远程32项原始描述符还与原生产归档完整JSON相同。`approval_decide`、`approvals_pending`、`events_wait` 仍为app-only；没有向模型暴露决定能力。

Widget URI仍为 `ui://codebridge/approval-v2.html`，MIME `text/html;profile=mcp-app`；实际resources/read HTML SHA保持 `f5a4368d149b4a65215910502bf9b584982fe4c938851d3ab29e27ac9b804c81`。local_mcp读取该资源被拒绝。没有修改Widget HTML、描述符、IsError或浏览器桥接。

首次候选因上下文字段影响MCP自动Schema被拒绝；第二次比对又发现原optional字段被变成required，也被拒绝。最终通过分离本机DTO并恢复原optional标签解决。两份被拒绝候选已移除，仅保留受限证据，不能用于部署。

unified-smoke的实际进程验收覆盖默认Files拒绝、隔离remote_ai grant/read/edit/revoke、local_mcp不继承、Computer ownership与无App时拒绝、registry与LaunchAgent。其未覆盖的Runtime正向由签名App实测补齐；真实Computer/Browser正向、ChatGPT调用明确不在本轮范围，不把helper中的BLOCKED项篡改成PASS。

## 正式发行物身份

App版本0.1.0，build及Daemon version均为完整源码SHA；Probe以所属bundle build与自身摘要标识，不虚构独立语义版本。Team `HXAV5ALQQG`，Apple Development本机签名、hardened runtime、Apple secure timestamp；不是Developer ID/notarized公共发行。

| 组件 | SHA-256 | CDHash | secure timestamp（本机时区） |
|---|---|---|---|
| App可执行件 | `3d4cafa649327631c83406b6244f76c76984a5022f39e508b61a21c3f1ef2e5f` | `66a35e5c2ebb3ae2f181061720a62e6372155071` | 2026-10-15 19:44:06 |
| Probe | `59494ec76652cf29290d7de067a9a5289c6df94b56bcc2b77e13861afa8448cb` | `9d75d0ea350f83532821f35fc5a3d76e58a801df` | 2026-10-15 19:44:05 |
| Daemon及payload | `b8aae62d98137c208356401f04c1ea2876394d3588da837a46eee45e8542fb83` | `a8819fbc4fc4fa3a0dfed65c3d8daf1ffbb5d170` | 2026-10-15 19:44:05 |

四个manifest entry通过Apple anchor + 精确Identifier + Team requirement的strict/deep验签。外置Daemon与内嵌payload字节相同，bundle每个文件有摘要。使用未改变的 `Building/build-app.sh`（SHA `d4708061b4f7fb2d9a41b302b64595411fbce6b8d246b2ccc7e349ecaecaf898`）；build.log、完整命令、源码版本与签名元数据均归档。最终Probe实际只执行signing probe，无屏幕、输入、保护目录或权限申请。

## 下一轮受控生产更新与失败恢复

本节是**待授权手册，不是已执行生产步骤**。

1. 明确批准部署上述精确候选、主Daemon/Tunnel重启、必要失败恢复及生产approvals-only启动。先检查实际空闲、唯一原Tunnel客户端、独立Mac控制与恢复入口。不能沿用历史PID。
2. 保存原签名App/Probe/Daemon、当前审核B.plist、override与相关配置；记录当前schema6和审批/Once清单。保留原数据库，不重初始化、不迁移v3、不撤销Files来制造空闲。停旧writer后的一致恢复材料沿用既有发布手册；Docker只读FD不构成writer。
3. 仅停止当前统一主及Tunnel，确认完全退出、同Tunnel ID无客户端；不启动旧Native Files。核验候选并同卷原子替换签名发行物；**不用Installer**。
4. 使用原审核B.plist启动；保留原Tunnel ID、控制面引用、代理、Host IPC与数据目录。候选在ready前使所有pending和approval-bound Once终止；这是批准事实/审计保留、不恢复可执行权限的预期变更。
5. 验证版本、签名、schema6 integrity/FK、Runtime/TCC、32/29完整定义、Widget不变、原Tunnel唯一且控制面/probe/discovery/catalog就绪、Docker/AI及旧服务隔离。
6. 确认没有普通CodeBridge App实例；如有，先按单独批准的维护步骤退出，不擅自切换模式。经用户批准启动：`/Applications/CodeBridge.app/Contents/MacOS/CodeBridge --approvals-only`。不增加login item或LaunchAgent。
7. 重启会清除remote_ai内存Files授权；不能复制旧grant/bearer。用户在可信Mac终端亲自重新授权（local_mcp保持未授权）：

```bash
ROOT="$HOME/Library/Application Support/CodeBridge"
"$ROOT/bin/codebridged" files grant \
  -control-socket "$ROOT/run/files-control.sock" \
  -caller remote_ai -confirm-full-access
```

失败恢复仅恢复原签名B服务，不回滚A、不恢复v3、不启动旧NF。停止候选前，在维护空闲窗口通过新签名App的approval_status/approval_revoke终止全部候选未用Once；停止后再只读核对不存在旧binary可用的未用Once，保留同一schema6 DB和审计，再恢复原App/Probe/Daemon及原B。若候选不能提供管理通路、或停止后仍有无法安全终止的旧无限期Once，**停止扩大恢复，不让旧binary带着不明授权上线**；保留证据并明确报告。不能直接改SQL、恢复grant/token、靠过期审计失败绕过条件，或把历史数据库副本覆盖后续业务数据。

旧13fda23不具备该新安全管理合同；新App对旧Daemon显示不兼容，不回退假空列表。**恢复旧App后不要沿用 `--approvals-only` 启动命令：旧版本不支持该模式，不能假定未知flag会安全分流。** 恢复服务可用性不等于旧审批UI已安全验收；不自动启动旧普通Computer App。

## 最小真人流程与 C/D 状态

下一轮生产更新PASS后，集中一次真人参与：
1. 用户核对Approvals Only模式、无TCC提示、完整来源/Session/资源与权限效果。
2. 建立两个全新合法独立Session，各只生成一次request-only审批；在本机App分别Deny和Allow Once。**不重试browser_start，不执行Browser、Computer或Agent。**
3. 对Allow精确核对Session/selector/Once/300秒期限，用户立即Revoke；由独立Oracle核验唯一终态/审计、Deny无Grant、无能力执行及零测试live权限。不得通过执行能力“消费清理”。
4. 如需恢复Files，用户另行本机授权，再进行已批准的非敏感远程文件验收；不将Files权限传给其他能力。

当前C-core：工程/隔离正式候选PASS，生产更新与真人点击/撤销OPEN。C-widget：原生宿主入口、真实渲染、app-only回调、真人远程Allow/Deny与普通结果表现继续OPEN；不再重复E1或提示词绕过functions.exec。本机审批不冒充远程Widget PASS。

D仍需：生产候选更新、真人审批闭环、零残留权限、核心服务稳定；用户接受C-core/C-widget分轨口径；旧服务无依赖且恢复材料符合D手册；最后单独批准D。本轮不申请或执行D。
