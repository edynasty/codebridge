# CodeBridge V2 — 生产 B Tunnel 排他交接（2026-10-15）

## 最终结论

**PASS，停在 B-exit。** 同一正式签名统一主 Daemon（schema6）已接管既有 Tunnel ID `tunnel_6ace4001a774819190343c58e84f70c0`，主 PID **56025**，Tunnel PID **56028**。旧独立 Native Files 自动入口已隔离，job及旧Daemon/Tunnel均退出。本轮不执行C/D、ChatGPT刷新、remote_ai重新授权或push。Docker及七个容器未停止、重启或重配置。

用户已明确批准生产B排他交接及失败时恢复A-exit/独立Native Files。只读预检、配置及恢复合同见受限目录：

`/Users/tangxingpeng/Library/Application Support/CodeBridgeReleaseSnapshots/production-B-preflight-20261015T114720`

目录0700，证据文件0600；凭证/bearer正文及其hash未写入报告。`preflight.json`是当时等待授权的历史记录；**最终状态以`result.json`和本报告为准**。

## 前后状态

| 对象 | 切换前 | B-exit |
|---|---|---|
| 主Daemon | PID11361 / schema6 / Tunnel disabled | **PID56025 / PPID1 / schema6 / Tunnel running** |
| 主Tunnel | 无 | **PID56028，parent56025** |
| 独立Native Files | PID76251 / Tunnel76257 | **job unloaded，原PID及中途恢复PID54761/54762均已退出** |
| 旧自动启动入口 | 用户LaunchAgents内已安装plist；override absent | **plist移出autoload，override仍absent** |
| 主文件授权 | remote_ai=false、local_mcp=false | **两类均false，未从旧服务复制** |
| Docker/AI | running，七容器 | **ID/image/PID/StartedAt/health均与本轮基线相同** |

原Native Files generation2/remote_ai=true内存授权已因停止清除，不会自动迁移或恢复。B-exit不是文件授权完成，也不是ChatGPT Schema刷新完成。

## 实际执行与中途恢复

全部时间为UTC，原始命令和响应位于`evidence/preflight.jsonl`（文件同时包含预检与执行事件）。

| 时间 | 事件 |
|---|---|
| 03:59:37 | 先将旧installed plist原子移至受限quarantine；未写override |
| 03:59:38 | 既有lifecycle stop完成，旧76251/76257退出，本机同ID客户端为0 |
| 04:07:03 | 下述过严检查触发的恢复完成：旧服务54761/54762、五工具和控制面正常，grant已清除 |
| 04:07:51–52 | 修正检查后再次先隔离入口，再停止54761/54762；同ID客户端为0 |
| 04:08:32 | 旧writer退出后的Native Files一致恢复副本完整性验证通过 |
| 04:08:33 | 主11361退出后，审核B已安装；接管前旧job/PID/入口均不存在 |
| 04:09:04 | 新主56025 / Tunnel56028达到控制面、discovery/catalog、startup probe就绪 |
| 04:11:44 | 实测安全边界后再次确认旧入口/PID均无复活，唯一客户端保持 |

**中途问题如实记录：** 首次一致副本检查错误地要求零FD，因VM68249持有旧Native Files DB只读FD而触发恢复。此前没有复制数据库，也没有启动B候选主；不是数据库损坏、writer并发或Tunnel关键验收失败。已在同一已批准B范围内将检查纠正为审核要求的无实际writer：旧Daemon完全退出，剩余仅已知VM只读FD，复制期间源inode/size/mtime和字节hash稳定；副本schema/integrity/FK正确。没有重启Docker或以删WAL/SHM规避检查。

恢复顺序遵守排他合同，旧服务实际恢复到五工具及控制面可用，但内存grant=false，未自动补授。随后完成第二次排他交接，**最终不是ROLLED_BACK，而是PASS/B-exit**。这段中途恢复保留在日志和结构化结果中，不掩盖额外连接中断。

## 发行物、配置与连接身份

- release source：`290d5954b9e6666b06dea518cbaa7db1cb87c86b`；compiled baseline：`01841c8a5e72614417d4f5737e7ed75dceb70909`。
- App版本0.1.0，build为source SHA；Daemon实际运行版本相同。Probe按审核发行件SHA标识，不声称另有未观察运行时版本。
- Apple Development本机签名，Team HXAV5ALQQG，非Developer ID/notarized公共发行。

| 组件 | 安装后保持的SHA-256 |
|---|---|
| App | `7e9bd124ad881bb52508aad6cd29c90a30532420dfa4b788e97a3c0fd50d8544` |
| Probe | `f6ad6aab07dadc65efb4cd2f2684b72dfa27d2064b18a6247e33a51436c0eadd` |
| external_daemon | `f1979ebe484edad8f74697aa59497f2921ab7e4070252477b288e06472597d93` |

签名strict/deep/精确Identifier+Team requirement重新核验通过；发行字节未重建、重签或替换。主data/run/Host IPC签名合同保持。主DB inode `383929460`不变，没有手工SQL更新、迁移或数据库替换；正常启动产生的恢复/审计记录不冒称为字节不变。

首次接管bootstrap前已安装**字节不变的审核B.plist**，SHA：

`f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`

没有调用Installer。B使用：

- 原Tunnel ID：`tunnel_6ace4001a774819190343c58e84f70c0`，没有创建/删除Tunnel。
- 原vendor：`/Users/tangxingpeng/Library/Application Support/CodeBridge/vendor/tunnel-client/tunnel-client`。
- 原控制面key引用：`/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/credentials/api-key`；未读出/复制key正文。
- 原YAML引用：`/Users/tangxingpeng/Library/Application Support/CodeBridgeNativeFiles/tunnel-client.yaml`；代理为`http://127.0.0.1:7897`，只走控制面。
- MCP upstream：`url=http://localhost/mcp,unix-socket=/Users/tangxingpeng/Library/Application Support/CodeBridge/run/mcp.sock`。
- 主新per-launch bearer：实际在新child环境中内存比对通过；token文件UID501/mode0600；旧主及原旧Native Files bearer访问新主均HTTP401。没有记录bearer正文/hash，没有复制旧授权。

旧Native Files key/YAML目录仍是B的有效依赖；本轮不能删除旧root，未来D也不能不处理引用就清理。

## 真实验收

| 项目 | 结果与边界 |
|---|---|
| Daemon/数据库 | health ok，PID56025、PPID1、schema6；integrity_check=ok，FK零异常；无Run/Session/Browser/Computer状态残留 |
| Tunnel排他 | 唯一同ID本机client56028，parent56025，upstream主socket；所有旧原始/恢复PID已退出 |
| 控制面 | ok/polling，实际last_success晚于本次bootstrap，连续失败0；不是只看process或浅health |
| Discovery/catalog | oauth not_advertised且discovery_complete=true；harpoon/catalog settled；无伪造OAuth metadata |
| Startup probe | succeeded |
| MCP | 真实UDS initialize/tools/list：remote_ai32、local_mcp29；每个完整工具定义canonical SHA与审核smoke一致 |
| Runtime | 已安装真实签名App Runtime health和ping均exit0；Host IPC health与新PID一致 |
| Runtime拒绝 | diagnostics/harness的runtime.health/runtime.command均-32011 role_forbidden；未签名app角色被拒 |
| Files | 两类read/list/write/edit均native_files_grant_required；目标文件未创建；两类grant均false |
| Computer | 两类外来session status均session_not_owned；未执行真实屏幕采集、鼠标、键盘或Browser |
| TCC | Daemon screen/AX/listen均false、safe=true；未修改系统权限 |
| Docker/AI | 原七容器ID/image/PID/StartedAt/health相同，Desktop SessionID相同；sub2api /health与agy-proxy /v1均HTTP200 |

### 不支持/未观察的证据不能标为PASS

此Tunnel flavor的`components.mcp`仍是**unknown/not_observed**，reason=`same_child_evidence_unavailable`、evidence=`unsupported_transport`。只将实际支持的startup probe标为succeeded；同child完整tools目录元数据**不支持，不标PASS**。32/29定义是实际本地MCP传输验收，配合child/上游/新bearer/控制面等形成B证据，不伪装成ChatGPT新Schema。

新Tunnel尚未观察到真实ChatGPT响应投递，`response-delivery`为unknown/not_observed；本轮未触发C的真实账户调用，不据此扩大停止条件或假造端到端成功。当前ChatGPT应用可能仍缓存旧五工具；用户报告的切换前五工具可用不冒称为切换后的32工具账户验收。

## 持久隔离与恢复材料

- 原installed plist位于`quarantine/Native-Files-installed.plist`，与原字节/mode/owner一致；所有扫描到的用户与/Library自动加载目录没有该Label副本。
- 原override为absent，始终没有执行enable/disable；主保持原enabled状态。job已bootout，旧sockets和临时bearer消失。
- 窗口内没有活动的旧prepare/install/start/foreground进程；root prepared plist不在autoload目录。本轮没有做真实login/reboot，也不声称可阻止同UID操作员刻意手动重新安装/启动；维护期间旧启动入口冻结。
- 唯一不可读Sangfor项沿用用户已sudo只读核实的不同Label，不冒称本轮直接读取。唯一客户端结论为本机范围，不声称本地health列举了所有可能off-host实例。
- 原Native Files root、DB、binary、prepared plist、YAML、credentials均保留；正式binary及vendor摘要未变。
- `cold-Native-Files/runtime.db`：385024 bytes，原writer退出后复制；源WAL/SHM正常关闭后不存在，明确记录absent。复制期间仅VM只读持有，源字节/mtime稳定；副本schema6、integrity ok、FK零异常。
- `rollback/codebridged-native-files`保存原签名binary；三份原plist副本及quarantine文件可恢复。没有热复制仍在写入的SQLite。

本轮中途恢复已实际证明可恢复旧job/控制面/五工具且不回滚A；其grant清除也实际核实。将来如需B恢复，仍需先停止接管主Tunnel并证明退出，再恢复主A-exit及旧入口原三态，最后按原loaded/running状态启动旧服务。绝不让两client争同ID，不自动授予丢失的grant，不擅自回滚A/schema6。

## C条件与停止点

**满足申请独立C授权的B前置条件。** 目前仅完成B，不执行任何C/D操作：

1. 现有ChatGPT连接仍需按其真实类型刷新/重扫并验32工具及UI-only边界；不创建新App/Tunnel。
2. 主remote_ai/local_mcp目前均false，未迁移原授权。C批准并核实正确主连接后，由用户亲自在可信Mac终端授权remote_ai：

```sh
ROOT="$HOME/Library/Application Support/CodeBridge"
"$ROOT/bin/codebridged" files grant -control-socket "$ROOT/run/files-control.sock" -caller remote_ai -confirm-full-access
```

上述命令**未执行**；其范围为该caller class可访问的OS用户文本（包括敏感文件），不是测试目录scope/macOS Full Disk Access。local_mcp不授权，Computer/Browser/Project/Agent不继承。随后C还需非敏感read→edit→read及本机独立oracle。

本轮完成后保持**B-exit**，等待用户单独批准C。无后台后续动作、无push。
