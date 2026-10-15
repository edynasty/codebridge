# CodeBridge V2 — 生产 A 全新数据库发布验收（2026-10-15）

## 结论

**PASS；停在 A-exit。** 旧主 v3 已停止，审核签名统一主 Daemon 已以全新 schema 6 数据库运行。没有执行 B/C/D、Tunnel 交接、ChatGPT 刷新或 push。Docker Desktop 未停止或重启。

用户本轮明确授权放弃旧主 Run/Session/Browser/Computer 历史，允许临时隔离旧主 DB/WAL/SHM，不要求历史迁移或完整冷快照。此决策替代此前零只读 FD 和完整历史迁移门槛；不替代排除其他 writer、隔离旧文件及保护 Native Files 的要求。

受限原始证据：`/Users/tangxingpeng/Library/Application Support/CodeBridgeReleaseSnapshots/production-A-fresh-db-20261015T105900`。目录 0700；JSON/JSONL/报告 0600。未记录凭证正文及其摘要。

## 发行物与实际安装

- 正式候选：`desktop/macos/build/production-release-290d595-20261014/manifest.json`。
- source SHA：`290d5954b9e6666b06dea518cbaa7db1cb87c86b`；compiled baseline：`01841c8a5e72614417d4f5737e7ed75dceb70909`。
- App：`/Applications/CodeBridge.app`，版本 0.1.0，build 为完整 source SHA。
- 外置 Daemon/Probe：主数据目录 `bin/codebridged`、`bin/codebridge-probe`。Probe 按发行件 SHA 标识，不声称另有未观察的运行时版本。
- Team：HXAV5ALQQG。Apple Development 本机签名发行物，不是 Developer ID/notarized 公共发行。

| 组件 | SHA-256 | CDHash | secure timestamp（本机显示） |
|---|---|---|---|
| App | `7e9bd124ad881bb52508aad6cd29c90a30532420dfa4b788e97a3c0fd50d8544` | `d6265ca33f6203c2ac5774ffae1ee1ed903358b1` | Oct 14, 2026 at 15:43:11 |
| Probe | `f6ad6aab07dadc65efb4cd2f2684b72dfa27d2064b18a6247e33a51436c0eadd` | `2c4044f2472f8ab951e819fb4fbcb837522bfb50` | Oct 14, 2026 at 15:43:10 |
| external_daemon | `f1979ebe484edad8f74697aa59497f2921ab7e4070252477b288e06472597d93` | `7f96e728bb8b80e6a2c60129dbc3bc0d79977d31` | Oct 14, 2026 at 15:43:10 |

上表 App SHA 指主可执行文件，不是对目录求摘要。发行件及安装后文件均通过 strict/deep、精确 Identifier 与 Team requirement 验证，SHA/CDHash/Timestamp 与 manifest 一致。没有重建或重签名。

## 实际切换与配置

1. 切换前：主 PID 9200、旧 Tunnel PID 9206、schema 3，无 Run/Computer 活动；唯一 BrowserSession 已 closed/PID 0。历史记录为 Session 4、BrowserSession 1、Approval 5、event 51。
2. `2026-10-15T03:03:52Z` 已确认旧主及其 Tunnel 退出。旧库最终仅有 Docker VM PID 68249 的只读 FD 619r，无其他 writer；原 WAL/SHM 因正常关闭已不存在。
3. 同卷将旧 `runtime.db` 移入受限 `old-runtime-db/`，inode 381082487 不变。验证原生产 DB 路径不存在后才安装/启动候选。
4. 原子替换审核 Daemon/Probe，安装签名 App。此前 `/Applications/CodeBridge.app` 不存在；旧项目 build 目录内 App 未动。
5. 第一次 bootstrap 前即安装审核 A-exit.plist；没有调用 `DaemonInstaller.install()`。
6. `2026-10-15T03:05:02Z` bootstrap；`03:05:05Z` health ready，新主 PID **11361**，PPID 1。

保留 label `com.codebridge.daemon`、主数据目录和 `run/hostipc.sock`；原显式环境保持。磁盘 plist 与审核 A-exit 字节一致：

`b71d0d5527ac55f6a59070877cd9b7600a69a4ee980d94b52729a769c6f15119`

实际加载参数含 `-tunnel=false`，主 Tunnel configured=false、supervised=false、state=disabled、restarts=0；无主 child。原 launchd override 仍 enabled。没有新增 Tunnel、授权或插件。

## 生产实测

| 项目 | 观察 |
|---|---|
| 全新数据库 | 新 inode 383929460，与旧库不同；schema ledger 1..6，非 v3 历史迁移；无历史导入 |
| SQLite | integrity_check=ok；foreign_key_check 无返回行；主 DB 0600 |
| 新业务状态 | projects/sessions/runs/provider_sessions/computer_sessions/browser_sessions/browser_profiles/credentials/artifacts/policy_rules/approvals/grants 首验均 0 |
| Recovery | 启动有 computer.state.recovered；空域状态正常，无旧活跃会话可恢复；不声称做了旧历史 migration/recovery |
| 真实签名 App | 已安装 App `--host-socket … --runtime-health` 与 `--runtime-command ping` 均 exit 0；store_wired=true、schema=6、ping ok |
| Runtime 拒绝边界 | diagnostics、harness 两角色的 runtime.health/runtime.command 均 -32011 role_forbidden；未签名进程冒充 app 的 hello 被拒绝 |
| MCP | remote_ai 32、local_mcp 29、Native Files 5；每一个工具完整定义 canonical SHA 与审核 smoke 相同，不仅比较名称/数量 |
| Files | 两 caller class 的 read/list/write/edit 均 native_files_grant_required；拒绝写入未创建文件；主 grants 均 false |
| Computer | 两 caller class 的外来 computer_session_id status 均 session_not_owned；未执行真实屏幕采集、鼠标、键盘或 Browser |
| TCC | Daemon screen_preflight=false、ax_trusted=false、listen_preflight=false、safe=true；未修改或申请 TCC |
| 网络隔离 | Host IPC health tcp_listeners=0；主 Tunnel disabled，无 child |

Runtime positive 是已安装的真实签名 App，不是 diagnostics/probe 冒充。新库生成新的 DB 内 install_id；旧 Keychain 项没有迁移、读取或删除。保留原外部配置和秘密文件引用；主进程生命周期内临时 bearer 不当作可恢复身份。

## Native Files、Docker 和数据保护

- Native Files Daemon PID **76251**，Tunnel PID **76257**，原启动时间不变。
- 授权 generation **2** 不变：remote_ai=true、local_mcp=false；配置/二进制摘要不变。
- Tunnel live=true、ready=true；实际带原 bearer 的 remote_ai-class MCP health 成功；`edit health list read write` 五工具完整定义指纹相同。没有刷新 ChatGPT；本轮不声称新增 ChatGPT 端到端验收。
- Docker Desktop running，SessionID `c8755eeb-d103-45bc-be39-806df5127916`。
- 原七个容器（sub2api、wechat-sort、agy-proxy-agy-proxy-1、sub2api-usage-sync、sub2api-redis、codebridge-local-client、sub2api-postgres）的完整 ID、image、guest PID、StartedAt、状态和 health 与本轮基线一致。两个无 healthcheck 的容器保持原 null，并未写成 healthy。
- sub2api `/health` 与 agy-proxy `/v1` 实际 HTTP 200；没有生成真实 AI completion 来做无关测试。
- Browser 317 文件、51,524,220 bytes，切换前后相同；旧项目 App、历史 v1 backup、项目文件、凭证配置与 Native Files 数据未清理。

### Docker 只读 FD 的真实结论

Docker VM PID 68249 对**新库**又出现 FD：db 3681r、wal 3682r、shm 3683r。lsof 未显示这些 FD 的锁标志，未观察到其他 writer；唯一已知 SQLite writer 为新主 11361。只读打开不等于 SQLite 写入或写锁；不是用它推断绝对没有未来写入。

旧库是在旧主正常退出、WAL/SHM 已关闭后同 inode 隔离；新库由不同 inode 初始化，旧只读 FD 不会变成指向新 DB 的旧 writer。新 DB/WAL/SHM 从未删除、checkpoint 或替换。按用户最新明确授权，这些只读 FD 不再阻塞本轮 A；没有放宽为允许并发 writer，也没有修改 Docker。

## 旧库最终处理与恢复边界

旧库**保留在临时受限隔离目录，不导入，不自动删除**。此保留不意味着历史必须恢复，用户已接受丢弃。旧 schema3/integrity/FK 再次只读验证通过。原 WAL/SHM 在停旧主时不存在；之后只读核验 SQLite 在隔离目录建立了 0-byte WAL 和 SHM 辅助文件，不能把它们冒称为原生产 WAL/SHM 快照。

`rollback/` 保存旧签名 daemon、probe 和 plist，摘要与切换前一致；旧项目 App 保持原摘要。此轮无失败、**未实际回滚，也未制作完整 Profile/Artifact 冷快照**。恢复材料已验证，不等同于重新做了一次生产恢复演练。

如后来另获恢复授权，必须依原发布恢复手册：停止仅候选主、确认退出及无实际 writer，隔离新 v6 三件套；恢复旧 schema3 DB 后先只读确认 schema3/integrity/FK，再恢复旧 binary/probe/plist 与原 enabled override，最后 bootstrap 旧主并验健康及 Native Files。旧 v3 binary 绝不能打开 v6 DB。只读 VM FD 不能被误认为 writer，但任何新发现的 writer 必须先处理。不得把自动 Installer 回滚代替这套数据隔离恢复。

## 证据与观察限制

- `before.json`、`evidence/execution.jsonl`、`result.json` 保存脱敏基线、命令时间、实际响应与完整工具指纹。
- 一个基线 metadata 字段错误地记录了另一 cwd 工作树 HEAD；已追加明确更正：本 phase-3 工作树提交前实际 HEAD 为 `234e25d5ea85cf80c764f2e7216c004a213901e0`。签名/manifest/实际字节验证一直以发行件 source SHA 为准，不据该 metadata 部署当前工作树源码。
- 中间工具调用的协议/解析错误均为验收 harness 错误，随后使用实际协议完成核验；未发现候选生产故障，未通过重启规避错误。
- 未做真实 Computer input/capture、Browser 或 ChatGPT refresh；复用已有相应验收，不冒称本轮重新测试。

## B 申请条件

**可以申请单独的 B 阶段授权；本轮没有执行 B。** A-exit 与独立 Native Files 状态满足本轮交付。B 前仍需核实当时空闲、B plist、已有 Tunnel ID 以及独立 Tunnel 的排他交接条件；本报告不是 B 执行授权。完成本轮后停止。
