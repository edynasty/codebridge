# 单机统一 Daemon：生产发布前隔离演练（2026-10-14）

**结论：隔离演练发现并修复两个真实发布缺陷；不授权生产切换。**

起点为干净的 `443947d4414ddf836ff78162c7e50ff8247acd0d`。本轮不重启/替换生产
App、Daemon、Tunnel，不撤销 Native Files grant，不修改 TCC、Keychain 或全局环境，
不 push，不重做 Computer 鼠标验收。逐项机器证据见
[`phase3-release-rehearsal-20261014.json`](phase3-release-rehearsal-20261014.json)。

## 安全边界

同 UID 未签名 Python launcher 直接执行真实签名 App CLI，`project_register`、
`session_open`、`import_v1` 均成功。这意味着 **App-only 不是父进程必须签名，也不是
这三个 setup 命令的人在场证明**；签名 App 可作为本机脚本入口。

对照 `schema/hostipc/v1/methods.json` 与 Run Core setup 契约，这三个命令要求签名
App、runtime capability、实时 peer 验签；契约没有要求前台手势。架构中的显式手势
要求针对审批/授权以及 credential 操作，不能泛化为所有 Runtime setup 命令。
因此本轮未发现该 CLI 违反现有权限合同，不改 Runtime 设计。

实测 diagnostics/harness 三个命令均 `role_forbidden -32011`；其他签名 identifier
冒充 app 被 `app_signature_invalid -32010` 拒绝。签名 CLI 修改既有 Project、变更
Session owner、调用 `permission_grant` 均拒绝。导入的历史 running Run 被标记
interrupted，PID=0、ProviderSession 为空，原 V1 文件字节不变、V2 grants=0。
本轮没有审批、凭据、capture 或 input 操作。

## 实际升级、recovery 与回滚

| 路径 | 实际证据 | 限制 |
| --- | --- | --- |
| Installer 成功安装/更新 | 真实签名载荷、原子替换、launchd PPID=1、schema 6、Host IPC health；安装与更新均成功 | 同一候选字节重复更新，不是不同发行版本升级 |
| Installer 失败恢复 | 已 loaded、未 loaded、fresh 三种状态；故障后 binary/plist byte-exact、原 loaded 状态恢复，fresh 不留 job/binary/plist/stage | 私有 harness 只给生成 plist 增加隔离 HOME/路径与禁用 Tunnel；不是生产 App 点击验收 |
| 签名拒绝 | unsigned/ad-hoc/wrong identifier/tamper 分别 -67062/-67050/-67050/-67061 | 未取得另一真实 Team 证书，不宣称实际不同 Team 载荷测试 |
| WAL 一致备份 | SQLite `mode=ro` + backup；主 db 单独有 49 events，WAL-aware 副本有 50 | 不能裸拷贝正在运行的 `.db` |
| v3→v6 migration | 原副本 integrity ok、FK 0；自动 v3 backup 与原副本逻辑一致 | 原生产库保持 v3 |
| 正常启动 recovery | 真实签名候选/私有 launchd；旧 profile durable deleted、目录删除；50→52 events，新增 profile.deleted 与 computer.state.recovered | 实际数据集没有 active Run/Browser/credential，不声称证明这些活跃域的 recovery |
| 完整恢复 v3 | 隔离新 DB/WAL/SHM，恢复原 v3、317 profile 文件、binary 与原 plist/config 副本；旧签名 binary 真启动 schema 3 | 执行 plist 用私有路径/禁用 Tunnel；原生产 plist 只保留核对，绝不执行 |
| 关联一致性 | 317 profile 文件前后/copy hashes 一致，artifact 表 0；原 binary/plist/config hashes 不变 | 在线多资源快照不是 DB/profile/config 的原子事务；正式快照仍须停服务/静止窗口 |

### 修复一：Installer 不得把瞬时 PID 当成功

修复前：正确 Apple 签名的 immediate-exit daemon 返回 INSTALL_OK，1 秒后 PID=0，
未回滚。`DaemonInstaller.swift` 改为最多 15 秒的既有 signed diagnostics Host IPC
health 检查，要求 health PID 与前后 launchd PID 一致、status=ok、computer_tcc.safe=true。
修复后故障被拒绝；已加载服务恢复后实际重新就绪，未加载服务保持未加载。

**Installer 不负责 schema downgrade。** 自动 rollback 只恢复 binary/plist 并 bootstrap
旧 job，没有等待旧 binary 的恢复 health。若新 binary 已迁移到 v6，不能假定恢复旧
v3 binary 后可运行；必须按下面的完整数据恢复步骤处理。成功更新会重新生成 plist，
覆盖原操作员参数/environment；正式切换必须核对并恢复批准的精确配置，不能直接点
安装后假定旧 Tunnel/browser/provider overrides 被保留。

### 修复二：旧 profile 只能完成退役，不能变成新身份

生产 v3 一致副本中的 closed BrowserSession 以 `bws_` 旧 ID 迁移为 retiring ephemeral
profile。修复前正常启动删除目录后，durable lifecycle 更新复用新建 profile 的 `bpr_`
校验，报错且永久卡在 deleting。`browser_profile_ops.go` 改为更新既有行的 lifecycle；
已迁移 legacy ephemeral ID 仅允许退役/失败重试，不允许新建或变 ready，deleted 仍 sticky。
真实签名启动后 deleted 落盘，回滚仍可恢复原 profile；新增回归覆盖失败重试、不可复活和
重开数据库后的持久事件。没有开发或重新打开 Browser 正向验收。

## 签名与发行物边界

之前记录的 App `c3fbab…` / daemon `853002…` 产物已被旧验收清理，未找到可重新核验
的那份产物。仓库残留 App 实际 `d1adad95…` 且无 DaemonPayload，不能拿它当最终候选。
本轮从精确源码重建独立 App bundle，核对 sealed Team/identifier、hardened runtime、
strict/deep requirement、DaemonPayload 及外置副本；不使用残留旧 App。

现有 builder 的 `--timestamp` 返回 “A timestamp was expected but was not found”。
本机隔离资格验证用同一真实 Apple Development identity、`--timestamp=none` 完成签名；
这是明确的 **LOCAL qualification**，不等于按现有 timestamped builder 完成的发行包，
也不证明 Developer ID/notarization/public distribution。未找到当前候选 DMG/PKG。
正式部署前必须明确本机发布产物政策，核验实际部署件的精确 SHA 和签名；不静默放宽 builder。

修复后源码候选：`01841c8a5e72614417d4f5737e7ed75dceb70909`。后续提交仅补充
这份候选的执行证据，不改变编译源码。保留本机资格验证件于
`desktop/macos/build/release-rehearsal-01841c8-20261014/`（ignored、未安装）；
内含 App、外置 daemon 和完整 `manifest.json`，无 DB、profile、bearer 或 API key。

| 最终件 | SHA-256 |
| --- | --- |
| App executable | `3e328bdd53d0d4c3d85e882c63845676e3fc00eb94c9e1692bf5055fb1f9b8a8` |
| DaemonPayload / 外置 daemon | `212f106ddf73c9584713770016beeec9977e7a13817f12698074d5df40657682` |

最终 App/daemon strict/deep/Team/hardened-runtime 校验通过；全新 Swift scratch 中没有
另一工作树源码根匹配。真实最终签名 App `runtime.health`、ping/project/session 与
外置 launchd daemon 19 项 unified smoke PASS，daemon TCC 三项 false/safe=true。
authenticated 三个 OAuth discovery endpoint 实测 404；不能据此宣称真实 Tunnel ready。
Runtime+daemon 两个 Go 受影响包、legacy migration 定向回归、Swift 66 tests 均通过。

初次最终 smoke 错把 payload bundle 内路径传给 runner，被动 guard 观察 Screen=true/
safe=false，Computer start 拒绝 `daemon_tcc_unsafe`；未 capture/input 或修改权限。
纠正为 byte-identical **外置** signed daemon 后验证上面的正确生产拓扑；不拿前一次
结果当外置 daemon 的 TCC 证据。私有演练 job/DB/WAL/socket/token/profile 已清理。
Installer harness、DB before/after 与 handoff 的具体二进制 SHA 各自保留，不把此前
切片执行改记为最终 App 包验收；完整 Computer 正向验收按用户要求不重复。

## Tunnel 与平台刷新

现有 handoff fixture 已用精确起点签名候选实际运行：absent/false/true 原态恢复、
plist path/bytes/mode/owner 保持、旧 daemon/模拟 child 全退出后才启动新主、同一 fixture
ID 无客户端重叠。真实 launchd/daemon、无网络 child；不证明真实 Tunnel 控制面、logout/
reboot 或 ChatGPT。两个唯一测试 label 的 false/true override 原态保留；不 reset GUI
domain 或手改 launchd 数据库来清理单条 override。

生产主 Tunnel 只读观察：live=true、ready=false，当前 control-plane polling/ok、连续
失败 0；OAuth discovery_failed、harpoon catalog_failed。当前 child 的启动日志明确为
OAuth metadata JSON decode `invalid character 'M'`。不是当前代理/控制面超时；当前
plist 已有显式 HTTP proxy。catalog 与 OAuth 的因果关系仍是 [INFERENCE]。

当前 Native Files Tunnel ready=true、polling/ok、oauth not_advertised/ok，已有 delivery
98 成功、0 失败；remote_ai=true、local_mcp=false、generation=2。统一入口的非 `/mcp`
路由会返回 authenticated 404；能否消除真实 Tunnel discovery/catalog 问题必须在批准的
交接后观察，不以本机路由或 shallow health 冒充 ready/远程调用。

仓库候选是同名 v2 packaged skills，包含 `.app.json` / `.mcp.json`；仓库绑定不是
实际账户当前注册的证据。刷新按注册类型分支：

- 直接 custom MCP connection：现有 connection **Refresh**，确认 metadata，开新对话。
- 已发布 plugin：现有 MCPs → Issues → **Rescan**，检查 Live/Held；平台另有每日扫描。
- draft MCP-imported skills snapshot：有该入口时 **Scan Tools** 更新 snapshot，不是所有
  connector 通用按钮。仓库现有 `./skills` 不自动变成 SEP-2640 skills server。
- 包 metadata/skills 变更用实际支持的同名版本更新流程；public submission 当前拒绝含
  `apps/.app.json` 的 ZIP，不能把现有私有/手工包直接作为公开提交。URL 更改需平台支持。

依据：[Connect from ChatGPT](https://developers.openai.com/plugins/deploy/connect-chatgpt#refresh-metadata)、
[Plan for updates](https://developers.openai.com/plugins/build/mcp-server#plan-for-updates)、
[Submission / Rescan](https://developers.openai.com/plugins/deploy/submission#scan-your-latest-changes)。
真实账户 binding/UI、Refresh/Rescan/Scan Tools、工具发现、UI-only host enforcement 与
新统一入口远程调用均未执行，保持待批准；不得通过离线 fixture 记为成功。
只读尝试枚举 authenticated Chrome targets 时，当前 relay 报 extension never connected。
没有安装扩展、修改全局 browser 配置或创建新 app；实际账户 UI/binding 无法由本轮工具取证。

## 正式切换：授权、停止与恢复条件

沿用 [统一发布方案 §5–6](phase3-unified-daemon.md#5-最小逐步发布路径未执行须另行批准)，
不新建 Tunnel、插件、迁移 bearer/grants 或合并两库。

1. **批准 A：主服务维护窗口。** 先记录 active Run/Browser/Computer 状态、两个 daemon/
   Tunnel PID、精确 config/plist/binary 与签名。停止主 daemon/Tunnel 后，制作一致 v3+
   profile/artifact/config/plist/binary 快照；所有 WAL 已纳入已关闭快照。Native Files 保持不动。
2. 用实际已核验 release App/DaemonInstaller 升级主服务。保留主稳定 signing identity/
   data/run，核对 installer 重新生成的 plist，并只恢复已批准的配置；先禁主 Tunnel 做
   本机验证。检查 migration/recovery、无 stuck retiring profiles、signed App、TCC guard、
   Runtime、registry fingerprint、文件 grant 默认 false。**任一不符合则停止 A，完整恢复 v3。**
3. **批准 B：Native Files Tunnel 交接。** 告知停止会丢失内存 grant；记录 installed plist
   与 override absent/false/true；冻结重装/登录启动流程，quarantine 所有自动加载入口。
   absent 不写 override，false/true 确认 disable；按现有 stop 先 revoke 再 bootout。
   必须确认旧 job、daemon、Tunnel child 均退出、socket/bearer 清理且不会自动复活，
   才允许唯一新主客户端使用原 Native Files ID/credential reference。
4. **批准 C：真实现有 connector/plugin 刷新与远程验收。** 核实实际 binding，按上述
   注册类型刷新；详细 Tunnel ready/discovery/catalog 与真实新 tools/list 验证，先确认
   未授权 read 被拒绝。用户亲自在主 files-control 上重新授权 remote_ai，再做无敏感文件
   read→edit→read 与独立正文 oracle；local_mcp 和其他领域不得继承旧授权。
5. **停止条件：** 双客户端风险、旧服务无法持久停用、恢复/签名/TCC 不符合、ready=false、
   Schema/Held update/限流、UI-only 误暴露或真实调用失败。此时不退役旧主 Tunnel。
6. **恢复 B：** 先 revoke 新主两 class，停止新主与接管 child、确认退出，才恢复旧 Files
   config/签名 binary/独立 v6 audit DB/plist/override。原 true 或未 loaded 不擅自启动，
   absent 不用 enable 伪装恢复。恢复后 grant 默认 false，需用户重新授权；平台刷新回旧
   五工具/包并实际调用成功才能称远程恢复。
7. **恢复 A：** 停新主，保留受限 v6/audit 事故副本，隔离新 `.db/-wal/-shm`；恢复原 v3+
   profile/artifact/config/plist/签名 binary 再启动，核验 health/签名/schema/关联文件。
   禁止旧 binary 指向 v6，禁止隐式 downgrade。文件 edit 不因 DB 回滚撤销，只能经授权
   按文件备份与当前 digest 补偿。
8. **批准 D：退役旧主 Tunnel。** 仅在真实平台/统一入口验收全部通过后另行批准。
   Browser qualified attach、P20、WebRTC 等历史 gate 未关闭；不能宣称这些能力可用。

## 准确的上线阻塞项

- 尚无按现有 timestamped builder 完成且对应修复后源码的正式部署产物；本轮 local
  Apple Development/no-timestamp bundle 不是该发行证明。
- 维护窗口、完整静止快照、生产 installer/plist override 恢复、v3→v6/recovery 与最终
  本机签名验证尚未批准执行。隔离数据集安全不自动证明将来 active process 数据集安全。
- 真实 Native Files ID 单客户端交接/持久停用、详细 Tunnel ready/discovery/catalog、现有
  connection/platform binding 与 Schema 刷新、UI-only enforcement、远程调用未执行。
- 既有 Browser attach 正向仍未通过；若正式发布宣称 Browser 可用，它仍阻塞该能力。
  P20/WebRTC 不属于本轮上线验收，不以本轮结果关闭它们。

这些是正式切换条件，不是新增 Runtime 架构或授权基础设施的理由。
