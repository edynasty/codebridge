# 单机统一 Daemon：生产切换前准备（2026-10-14）

**结论：签名发行物与 A/B/C 手册已就绪，可提交有条件 A 维护窗口申请；不是生产执行批准。P0-2 全量排重、P0-4 平台绑定仍有只读取证缺口。** 本轮没有运行生产维护/安装/交接命令，没有重启或替换生产 App、Daemon、Tunnel，没有撤销 Native Files 授权，没有修改 TCC、Keychain、Sub2API、PVE、OMP 或全局代理，没有 push。

## P0 状态

| 项目 | 状态 | 证据 / 剩余边界 |
|---|---|---|
| P0-1 正式签名发行物 | CLOSED（发行阻塞） | 未修改 builder、同一 Apple Development identity/Team、原样 `--timestamp` 成功；App/Probe/Payload/外置 daemon strict/deep/identifier/Team/runtime/timestamp 均核验。历史失败的确切根因未建立，见下节。 |
| P0-2 A-exit/B 配置 | BLOCKED（全量排重） | 两候选、逐字段脱敏差异与两件 plutil/候选 CLI 离线校验均完成；一个系统 LaunchDaemon 无权限读取 Label，不能记为无重复。 |
| P0-3 A/B/C 手册 | CLOSED（准备项） | 修订已有手册，明确 bootout → PID/句柄全释放 → 冷快照 → 首启 A-exit → 验证/完整回滚。5 个 shell 摘录 `bash -n` 通过、14 条本地链接存在；发布/回滚命令未在生产运行。 |
| P0-4 真实 ChatGPT connection | BLOCKED | 本机 Native Files 技术引用已查明，但无法访问真实已认证平台绑定；人工 UI 只读取证清单已交付。 |

机器证据：[phase3-production-preparation-20261014.json](phase3-production-preparation-20261014.json)。

## 发行物与 timestamp 诊断

隔离输出：`desktop/macos/build/production-release-290d595-20261014/`。内含 `CodeBridge.app`、外置 `codebridged`、`manifest.json`、构建命令/日志、timestamp 网络与真实签名诊断、两份 smoke 结果；没有生产 DB、profile、API key 或 bearer。发行物为既有 **Apple Development 本机生产候选**，不是 Developer ID/notarized 公共分发物，也没有生成 DMG/PKG。

源码 HEAD：`290d5954b9e6666b06dea518cbaa7db1cb87c86b`；编译源码修复基线 `01841c8a5e72614417d4f5737e7ed75dceb70909`。本轮只提交发布材料，不修改 Runtime 或签名脚本。

未修改 `desktop/macos/Building/build-app.sh`，SHA-256 `d4708061b4f7fb2d9a41b302b64595411fbce6b8d246b2ccc7e349ecaecaf898`。既有签名 identity `B1DB75FAC36735E9BE6B1D0FA7A96BB60FD79649`，Team `HXAV5ALQQG`；没有删掉/绕过 `--timestamp`、降级 identity/runtime/strict requirement。完整可复现 argv、cwd、文件清单及签名结果见 [发行物 manifest](phase3-production-release-manifest-20261014.json)。

| 发行件 | SHA-256 | CDHash |
|---|---|---|
| App executable | `7e9bd124ad881bb52508aad6cd29c90a30532420dfa4b788e97a3c0fd50d8544` | `d6265ca33f6203c2ac5774ffae1ee1ed903358b1` |
| Probe | `f6ad6aab07dadc65efb4cd2f2684b72dfa27d2064b18a6247e33a51436c0eadd` | `2c4044f2472f8ab951e819fb4fbcb837522bfb50` |
| DaemonPayload / 外置 daemon（byte-identical） | `f1979ebe484edad8f74697aa59497f2921ab7e4070252477b288e06472597d93` | `7f96e728bb8b80e6a2c60129dbc3bc0d79977d31` |

Probe/Payload secure timestamp 为本机显示 `Oct 14, 2026 at 15:43:10`，App `15:43:11`。历史错误为 **“A timestamp was expected but was not found”**；没有归档的底层 TSA 响应能证明具体根因，不能断言是代理、证书或 Apple 故障。本次 DNS 正常，直连/现有代理 HEAD 均到达 Apple TSA（401 只证明 HTTP transport，不证明 RFC3161）；随后一次真实 timestamp signing diagnostic 和一次未改 builder 构建均 exit=0、实际 timestamp 存在。本轮没有 signing 失败后盲重试，也没有改变网络/trust/Keychain。

较此前 no-timestamp 已验收候选，App 与 daemon SHA/CDHash 发生变化；新 source-identifying build metadata、干净 Swift 构建与 secure-timestamp 签名不同。按新字节执行必要隔离回归，不把旧 PASS 改记为新包：

- 外置签名 daemon、真实私有 launchd：19 项 unified smoke PASS，含双 class 默认拒绝、实际 read/write/edit/list、撤销、角色边界、旧 bearer 拒绝和 files-only Schema 对比；Browser 没有启动。
- 新签名 App 实际 `runtime.health`、ping、project_register、session_open 全 exit=0；真实签名身份 handshake 由 daemon enforced app role 成功。
- 新 daemon schema=6、integrity=ok；TCC guard safe=true，Screen/AX/Listen 三项 false。临时 job/socket 已清理。
- 首次 App smoke 的 harness 曾误用 `-socket` 和字符串 roots，已保留实际失败结果；改正为 `-host-socket` 与 typed root object 后通过，没有为此改源码。
- 没有 capture、鼠标移动或任何 desktop input；未重复此前 Computer 正向输入验收。没有重开 Browser/P20/WebRTC，也不宣称真实远程验收通过。

## 候选 plist 与缺口

材料均在工作树，不在生产自动加载目录：

- [A-exit.plist](../../../deploy/launchd/production-review-20261014/A-exit.plist)：主 identity/data/run 与操作员配置保持，显式 `-tunnel=false`，不接管 Native Files。
- [B.plist](../../../deploy/launchd/production-review-20261014/B.plist)：主 identity/data/run 不变，显式 `-tunnel=true`，引用现有 Native Files Tunnel ID `tunnel_6ace4001a774819190343c58e84f70c0`、现有 credential file/vendor binary/YAML proxy route；主新 bearer 指向主 MCP socket，不复制旧授权或凭据。
- [脱敏逐字段差异与入口排重](../../../deploy/launchd/production-review-20261014/redacted-diff-report.md)。
- [离线校验](../../../deploy/launchd/production-review-20261014/offline-validation.json)：两件 plutil exit=0；正式候选 binary 的 `tunnel doctor -exec=false` 两件 exit=0，binary/credential reference 存在、key file mode=0600、proxy/server/socket/token reference 符合预期。doctor 不启 store/socket/Tunnel，不证明控制面 ready；A 渲染的假想 child argv 不代表 Tunnel 已启用。

五个标准自动加载目录已扫描，BTM/StartupItems/已知 App embedded 入口已检查。唯一未闭环项：`/Library/LaunchDaemons/com.sangfor.eaio.service.plist` 读取权限拒绝，`sudo -n` 只读 Label 提取失败。必须由有权限的操作员**只读**确认该项 Label 是否等于两目标 Label，并只提交匹配布尔结果；不输出配置正文。此缺口关闭前不能宣称 P0-2 全量 CLOSED，B 不可执行。

## A/B/C、停止与完整回滚

可执行手册已在原材料修订：[统一发布方案 §5–6](phase3-unified-daemon.md#5-最小逐步发布路径未执行须另行批准)、[演练发布手册](phase3-release-rehearsal.md#正式切换授权停止与恢复条件)。

核心门槛：

- A：active Run/Browser/ComputerSession 或状态不明即 STOP。先 bootout 旧主，确认旧 daemon/Tunnel/派生 PID 与关联句柄全退出，再做 v3 DB/WAL/SHM、profiles、artifact、binary/App、plist/config、操作员 overrides 和原启动三态的一致冷快照；absent 资源记录 absent。不拷贝整个 data/run，不复制 key/token/bearer，保留原受限引用。
- 当前 Installer 会覆盖 plist 并立即启动默认 Tunnel=true；禁止“点击 Install 后再改 A 配置”。采用已有稳定外置路径/签名合同的受控 staging、验签、同卷原子替换，在第一次 bootstrap 前就安装审核 A-exit。若窗口只允许原生 Installer 而没有受审的首启 A-exit 注入入口，则 A STOP。
- A 安装/配置/验证任一失败都完整 A 回滚：停所有候选/自动恢复 job，保留受限 v6/audit 事故副本，隔离新三件套与关联目录，恢复同一冷快照原 v3/文件/binary/App/config/plist/操作员原态后再启动。**严禁旧 v3 binary 打开新 v6 DB**；不依赖 Installer 自动数据库恢复。
- B：先冻结重装/登录等入口，quarantine 全部旧 Files 自动入口，按 absent/false/true 精确处理持久 override；revoke/bootout 并证明旧 daemon/child 全退出后，唯一主客户端才可使用原 Native Files ID。恢复时顺序反向且不得出现双客户端；原未 loaded/running/原 true 不为“可用”而擅自启动。
- C：先取得真实 binding，再按 custom **Refresh**、published **Rescan / Live / Held**、draft **Scan Tools** 的实际类型分支。验证详细 readiness/Schema/UI-only 边界、未授权拒绝，再由用户本机重授 remote_ai 并做非敏感 read→edit→read + 独立 oracle。C 失败完整 B、必要时完整 A 回滚。DB 回滚不撤销用户文件 edit；补偿必须另行授权。
- 任何 PID/签名/路径/hash/schema/health/TCC/recovery/关联文件不符、快照或排重不全、自动复活、双客户端、ready=false、Held/限流或调用失败均 STOP；不因此开发新的发布框架或 Runtime。

## 真实 ChatGPT connection

[只读审计与精确人工取证清单](phase3-chatgpt-connection-review-20261014.md)。已证实本机 Native Files Tunnel/config/UDS/vendor 路径和仓库 app/connector 引用；仓库 `asdk_app_6ab63d167fbc819180d2386919fa3370` 及 `https://cb.edynasty.asia/mcp` 不证明实际账户 binding。

当前 managed tabs 为空，另一个 Tern 访问面缺运行上下文；未重复已报告的 relay 失败，没有安装扩展、修改配置、创建/上传插件或点击刷新。需用户在现有 ChatGPT/Platform UI 中只读提供：真实技术 ID 与资源类型、保存的 Tunnel ID 或非秘密 endpoint、workspace/auth 模式、工具 metadata 状态（published 另含 Live/Held，draft 标明 snapshot）。不提供 secret/cookie/session 正文或 hash。此链未闭环前 P0-4 保持 BLOCKED。

## 生产保持不变

构建/隔离 smoke 前后实际核对：

| 生产对象 | Daemon PID | Tunnel child PID | 保持状态 |
|---|---:|---:|---|
| 原主 | 47617 | 47633 | loaded，binary/plist SHA 不变，strict signature exit=0，schema=3 |
| Native Files | 76251 | 76257 | loaded，binary/plist SHA 不变，strict signature exit=0 |

Native Files 只读 status 前后相同：`remote_ai=true`、`local_mcp=false`、generation=2；没有撤销现有 Full File Access。主只读状态为 Run=0、ComputerSession=0、BrowserSession closed=1；sessions_open=4 不等于活跃 Run=4，未来窗口仍须重新检查，不复用这些历史 PID/状态作执行判断。

本轮本地提交包含发布/配置/证据材料，不包含 ignored 签名二进制；二进制保留上述隔离目录。没有启动维护窗口；两个人工证据缺口之外，正式 A/B/C/D 执行仍需用户各阶段批准。
