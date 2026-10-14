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

**A/B/C/D 均未批准执行、未执行生产。** 本节为申请 A 维护窗口的手册更新，不覆盖
上文隔离件的旧 SHA/PASS；新发行物必须在独立 manifest/资格证据中核验。详细安全命令与
原态恢复顺序见 [统一发布方案 §5–6](phase3-unified-daemon.md#5-最小逐步发布路径未执行须另行批准)。

1. **批准 A：先停旧主，再冷快照，再安装。** 冻结主 App Install/Repair、updater、
   手工启动及关联数据写入口；只读记录 active Run/BrowserSession/ComputerSession、两
   daemon/Tunnel 的当次 PID/PPID/启动时间/可执行路径/签名，以及原 loaded/running/
   disabled absent/false/true。**任一非终态活跃会话或无法判定即 STOP**；不得杀会话、
   借 migration/recovery 强行继续。Native Files 原 job/Tunnel/内存 grant 保持不动。
2. 对 loaded 旧主 `launchctl bootout`，验证 job 不存在、旧 daemon/Tunnel child 与派生
   PID 全退出、DB/WAL/SHM/profile/artifact 文件句柄全释放、入口冻结且不会复活，然后
   才制作一致冷快照。快照包含 v3 DB/WAL/SHM（不存在 sidecar 也记录）、全部 browser
   profiles、artifact/外置目录、签名 binary/原 App、plist/config、操作员 overrides、
   path/mode/owner 与原 loaded/running/disabled 状态。只读副本 schema=3、integrity=ok、
   FK=0 与关联清单完整才可继续；不能用在线 backup 代替多资源一致静止快照。
   **禁止复制整个 data root 或 key/token/bearer 正文/hash**；只复制清单中的 DB 三件套/
   profiles/artifact/非敏感 config/binary/plist。配置先内存确认 secret 仅为原 reference；
   如内嵌 secret，保留原件不动，安全恢复办法未闭环即 STOP。run socket/per-launch
   bearer 不备份、不恢复，由重启服务生成新运行资源。
3. 从 `desktop/macos/build/production-release-290d595-20261014/` 的核验发布件受控
   staging/验签/同卷原子安装外置 binary，**首次 bootstrap 前**即装入审核候选
   `deploy/launchd/production-review-20261014/A-exit.plist`。保留主稳定 signing identity/
   data/run/runtime DB 与批准操作员配置，显式 `-tunnel=false`。**不能直接点 App
   Install/Repair：当前 Installer 覆盖 plist 并立即启动默认 Tunnel=true 的 job**；
   “之后再禁 Tunnel”不是安全路径。15 秒 readiness 已修复，但自动恢复不涵盖 DB/
   操作员配置，亦不保证旧 job 恢复 health；任何安装错误必须完整 A 回滚。
4. **A-exit：只验证本机、无 Tunnel。** 对实际加载配置/argv/environment、前后 launchd
   PID 与 signed health PID、PPID=1、exe path/签名/SHA、status=ok/TCC.safe=true、
   schema=6/integrity/FK、migration/recovery/profile/artifact、signed App handshake/
   runtime.health、registry fingerprint、文件双 class 默认 false 分别验收。原主 Tunnel
   不在本机 A 重启；任一不符完整 A 恢复。通过仅停在 A-exit，等独立 B 批准。
5. **批准 B：先持久停旧 Files，再接唯一 ID。** 告知用户重启会丢内存 grant；冻结
   installer/updater/login/manual 多入口，记录每个 installed plist/启动入口和三态。
   将全部匹配入口移出所有自动加载目录 quarantine；原 absent 不写 override，false/
   true 执行 disable 并确认 true。已运行旧 Files 先按既有 stop revoke 两 class，再
   bootout；未运行不伪造 revoke。验证旧 job/daemon/Tunnel child 全退出、句柄/socket/
   bearer 清理、不自动复活，并冷备份独立 v6 DB/WAL/SHM/config/binary/启动状态。
   排重有无权读取目录/入口即 STOP，不能把未读项算“无重复”。之后才停 A-exit、
   装审核 `B.plist`，使用原 Native Files ID/key reference、主新 bearer/mcp.sock 与
   已验证代理 route；任何时刻同一 ID 最多一客户端。原主 Tunnel 仍不启动。
6. **批准 C：按实际 connection 类型刷新并远程验收。** 先确认账户真实 binding，不
   以仓库 manifest 当现存注册证据；按上节 Refresh/Rescan/Scan Tools/同名包分支处理。
   验证详细 control-plane/discovery/catalog/MCP probe、真实 tools/list/Schema/UI-only
   enforcement；先确认未授权 read 拒绝，用户亲自在主 files-control 重授 remote_ai，
   做无敏感文件 read→edit→read + 独立正文 oracle，local/其他域不得继承。**C 失败
   完整 B 回滚，必要时完整 A 回滚**，不能用 shallow health 或 lifecycle rollback 顶替。
7. **STOP：** active 会话、状态/配置/快照缺失、旧 PID/句柄未释放、自动复活或排重缺口、
   双客户端风险、签名/实际路径/health PID/TCC/schema/recovery/关联文件不符、任何
   安装错误、ready=false/discovery/catalog failed、Schema/Held/限流、新工具缺失、
   UI-only 误暴露或真实调用失败。停止不授权 D，也不允许杀进程硬继续。
8. **完整 B 恢复：** revoke 新主两 class，停新主/接管 child 并确认全退出后，恢复原
   Files config/签名 binary/独立 v6 三件套、所有 quarantine 入口原 bytes/path/mode/
   owner、原 loaded/running/override；false 用 enable，true 用 disable，absent 仍
   absent（enable 不是删除 override）。原未 loaded/未 running 不擅自启动；原 true
   不为“可用”改 false。核对原运行状态/PPID/path/签名/schema/health/唯一 ID；主先
   回 A-exit 无 Tunnel，必要再 A。Files grant 重启默认 false，用户重授后按实际注册
   类型刷新回原五工具/包/绑定并真实调用成功才称远程恢复。
9. **完整 A 恢复：** 停候选/Installer 自动恢复 job，确认全部 PID/句柄释放，保留受限
   v6 DB/WAL/SHM/audit/profile/config 事故副本；隔离新三件套与关联目录，恢复同一冷
   快照中的原 v3 三件套/profile/artifact/binary/App/plist/config/操作员 overrides
   与原 mode/owner/启动状态。旧 v3 binary 绝不能打开 v6，禁止隐式 downgrade。启动
   前只读 schema=3/integrity/FK/关联清单与非敏感 hashes，启动后验签/path/PPID/health
   PID/schema；原 disabled 三态与 loaded/running 精确恢复，不可用则报告未恢复，不
   凭本机 health 冒充完整回滚。Native Files 在 A 前后完全未动；原主 Tunnel 的启动
   仅属明确 A 回滚恢复原态，不属 A 成功路径。DB 回滚不撤销文件 edit，补偿须用户
   授权并按独立 backup/当前 digest；不丢新 audit。`lifecycle.py rollback` 是卸载，
   不是迁移回滚。全部本机/原态/远程恢复验收完成才解除冻结。
   不按 data root 整目录覆盖，不恢复 run socket/bearer；secrets 保留原受限 reference。
10. **批准 D：退役旧主 Tunnel。** 仅真实平台/统一入口全通过后另行批准。Browser
    qualified attach、P20、WebRTC 历史 gate 不变，不能宣称这些能力可用。

## 准确的上线阻塞项

- P0-1 本轮已按未修改 builder、同一 Apple Development/Team 正常 `--timestamp`
  构建核验新发布件；见独立
  [`phase3-production-release-manifest-20261014.json`](phase3-production-release-manifest-20261014.json)。
  新 App/Probe/Payload/外置 daemon 签名、runtime/timestamp 及隔离 smoke/签名 App Runtime
  资格由该记录单独承载，不覆盖上文旧 no-timestamp 演练，也不等于 Developer ID/
  notarization、生产安装或 A/C 验收。历史 timestamp 失败原因无证据，不猜测。
- 维护窗口、完整静止快照、受控首次 A-exit 安装、v3→v6/recovery 与生产签名验证未
  批准执行；当前 App Installer 默认 Tunnel=true，不可直接用于 A 首启动。隔离数据集
  安全不证明 active process 安全；active Run/Browser/ComputerSession 一律 STOP。
- 可以提交**有条件 A 维护窗口申请材料**，不代表可以批准执行或全部 P0 已关闭。
  A/B 两审核候选离线 plutil/签名 daemon `tunnel doctor -exec=false` 结果见
  [`offline-validation.json`](../../../deploy/launchd/production-review-20261014/offline-validation.json)，
  不属于生产启动证据。P0-2 `/Library/LaunchDaemons/com.sangfor.eaio.service.plist`
  当前无权只读且 sudo-n 未闭环，排重保持 BLOCKED，B 前须操作员只读权限闭环；
  P0-4 真实 connection binding 仍 BLOCKED，不允许据仓库配置推定实际注册类型。
- 真实 Native Files ID 单客户端交接/持久停用、详细 Tunnel ready/discovery/catalog、现有
  connection/platform binding 与 Schema 刷新、UI-only enforcement、远程调用未执行。
- 既有 Browser attach 正向仍未通过；若正式发布宣称 Browser 可用，它仍阻塞该能力。
  P20/WebRTC 不属于本轮上线验收，不以本轮结果关闭它们。

这些是正式切换条件，不是新增 Runtime 架构或授权基础设施的理由。
