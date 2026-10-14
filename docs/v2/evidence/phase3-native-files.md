# Phase 3：原生文件 MCP 验收与切换说明

基线：`88afef8e8634e86e6bb07d9e5a417a27c8f78e0a`。本轮只交付文件 P0；P20 停止，Phase 1.6 FROZEN，Phase 2 独立等待 PVE。未启动 Chromium、Keychain/JIT、Provider 或性能测试。

## 2026-10-14 当前收敛入口

以下部署与未授权状态属于各日期的历史记录，不覆盖当前授权。只读实测 Native Files
生产 PID `76251`、`remote_ai=true`、`local_mcp=false`、generation `2`；本轮未撤销或
重启。主 Daemon 源码已复用并注册同一套文件工具，无需第二套 FileService。
当前统一验证、上线门槛与**未执行**的发布/回滚路径见
[单机统一 Daemon 工程收敛](phase3-unified-daemon.md)。

统一 Tunnel 交接必须在新主接管**之前**持久停用旧 LaunchAgent，不能等验收后再做。
现有 lifecycle `stop` 会先 revoke 两 class，但只 bootout，已安装 plist 会在登录时
再加载；`rollback` 是独立安装的卸载，不是迁移回滚。按统一证据 §5/6 先记录
absent/false/true override、原 installed 路径/bytes/mode/owner/config/binary/启动
路径，将匹配 plist 移到自动加载目录外受限快照，适用时 disable 并验证，再 stop
及确认旧 daemon/child 都退出；恢复时保持原 override 三态，不把 enable 当作恢复
absent。该修复与隔离 fixture 尚未执行，不改变下文已运行的历史验收结论。

## Native Files Only 独立交付（2026-10-13 当前状态）

后续基线为 `bcab17793d7e87d2f93aaa548907aa7a731b62cc`。下文原有整体 daemon 切换说明保留为历史方案，**没有执行整体切换**。当前采用最小独立发布，不改变未来整合回主 daemon 的设计。

### 已实现与实际部署

- 新入口 `codebridged files-only`，复用 `registerNativeFileTools`、`projectops.NativeFiles`、本机授权 gate、runtime system journal 和既有 TunnelSupervisor；没有第二套文件实现。
- 工具仅 `health/read/write/edit/list`。不创建 Host IPC listener、不注册 Computer/Browser/Project/Agent/approval 工具、不执行其他 domain recovery、不初始化 Provider 或 Keychain。
- 独立默认目录 `~/Library/Application Support/CodeBridgeNativeFiles`，独立 `runtime.db`、`run/mcp.sock`、`files-control.sock`、per-launch bearer、Tunnel health socket 与 service lock。路径必须位于独立 data dir 内，解析现存 symlink ancestor，拒绝 legacy data dir 和越界 DB/socket/log/key reference；重复实例在打开数据库、重写 bearer 前拒绝。
- 此入口不读取 `CODEBRIDGE_*` 环境覆盖；Tunnel 默认关闭。开启要求显式 binary/new ID/独立目录中的有效 key reference。发布脚本另外要求新旧 ID 不同、新凭证 attestation、0600/current UID/non-hardlinked key，不复用旧配置。
- OAuth Discovery 修复：只有精确 `/mcp` 进入 SDK transport；其他路径在**既有 peer UID、Host、bearer 鉴权之后**返回 `404`。本服务没有 OAuth AS/PRMD，不伪造 issuer、token endpoint 或 OAuth challenge。Tunnel 自带 MCP/discovery bearer headers；当前真实 Tunnel `/healthz` 与 `/readyz` 均为 `200`，但不能把 readiness 当作真实 ChatGPT 调用成功。
- 新发布设施 `deploy/native-files/lifecycle.py` 和 `deploy/launchd/io.github.edynasty.codebridged.native-files.plist.example`：prepare/install/start/foreground/health/stop/rollback；start 等待真实 MCP health，stop/rollback 先撤销两 caller class，再等待 sockets/bearer 清理。rollback 只移除本服务的匹配 LaunchAgent，保留文件修改、独立 DB/audit/log/config，不恢复或停止旧服务。
- 用户明确批准创建新服务、新 Tunnel/凭证、ChatGPT 绑定，但**没有批准生产 Full File Access**。已实际安装并启动独立 LaunchAgent `io.github.edynasty.codebridged.native-files`；运行签名 binary `bin/codebridged-native-files`，版本 `native-files-only-20261013`，identifier `com.codebridge.native-files-daemon`，Team `HXAV5ALQQG`，Apple Development/hardened runtime，Apple anchor 验证通过。已安装 binary SHA-256 `75a144b1d812ad300b8b794436f8579db61967440fb1548ae6f1d85f66be43cc`。

### 实际验收与边界

机器证据：[phase3-native-files-only.json](phase3-native-files-only.json)。真实隔离 MCP tools/list、四工具默认拒绝、本机 grant、远程 caller class read→edit→read、本机独立读取正文、write/list、local class 隔离、stale digest/create collision 原文不变、revoke 后四工具拒绝、restart 清 grant/换 bearer、零 Project/Session/Run/ProviderSession、durable audit：PASS。真实临时 launchd 和 foreground 生命周期、health、两 class 撤销后 rollback、DB 保留：PASS。首次生产 start→health 发现 readiness race；脚本加入 bounded readiness 检查，并以真实 start→health→stop 验证修复。

独立签名生产服务真实 UDS MCP tools/list 为 `edit/health/list/read/write`，两 class grant 均 `false`；已完成四工具默认拒绝验收。用户提供与旧生产不同的新 Tunnel ID，并明确指示使用所给凭证；凭证已保存于独立目录，0600/current UID。最初只凭 `/healthz=200 live`、`/readyz=200 ready` 判定就绪不充分：后续实际 `/health?details=true` 显示 control-plane 持续 timeout、没有 last_success，而浅层 ready 仍为 true。已修复独立客户端控制面出站路由，当前 daemon PID `76251`、Tunnel child PID `76257`、状态 `running`，control-plane `ok/polling`、有近期 last_success、consecutive_failures=0；认证 GET Tunnel metadata 200 且存在 ChatGPT workspace association。历史快照：[phase3-native-files-remote.json](phase3-native-files-remote.json)；本次完整诊断：[phase3-native-files-tunnel-diagnostics.json](phase3-native-files-tunnel-diagnostics.json)。**本机/控制面就绪仍不是 ChatGPT 注册或远程调用验收。**

已运行 `go test ./cmd/codebridged ./internal/daemon` 及新增定向 regression，未机械重复未修改的 projectops 全量/race。既有 v3 daemon PID `47617`、binary SHA `534b43710c6bdb0d0a6aa434c0aaa5abe23bc2d03fba0d9a2e04d5ef6bfb03a4` 前后相同，schema ledger max=3，真实旧 MCP health 的 Tunnel 仍 `running`。没有对旧 binary、数据库、LaunchAgent、Tunnel 或其他服务执行写入/重启。

本次只新增独立发布脚本对 `ROOT/tunnel-client.yaml` 的 current-user/0600 检查及 `TUNNEL_CLIENT_CONFIG` 传递，YAML 只设置 `control_plane.http_proxy=http://127.0.0.1:7897`。利用已有代理，未修改系统代理、旧 LaunchAgent、旧 runtime binary、文件实现或 MCP Socket/身份/鉴权。只有独立服务做了 stop/install/start；实际日志确认 control-plane route=proxy、MCP route=direct+UDS，metadata fetched，轮询失败数清零。没有修改 OAuth 路由；optional no-OAuth discovery 的 runtime component 状态为 not_advertised。

安装的 runtime-cloudflared v0.0.15 只有 run、没有 doctor。为满足诊断要求，临时下载官方 CLI v0.0.16，按 GitHub release asset SHA-256 验证后执行真实 `doctor --json --explain`，未替换任何运行 binary。doctor exit=2：mcp_server_reachable/oauth_metadata 的 preflight 忽略配置的 UDS，错误尝试 `[::1]:80`；独立临时 health socket 检查 PASS。正在运行的客户端已实际通过 UDS initialize，服务端五工具 tools/list HTTP 200，控制面认证/轮询成功，因此不把 doctor 的 TCP-only preflight 错误当作运行客户端认证失败，也不把 doctor 标记 PASS。临时 CLI 诊断后移除。

### 未完成的唯一当前操作门槛

用户已在 Platform 创建并在 ChatGPT 选择新 Tunnel，但创建插件显示“应用配置受到速率限制”。这是用户报告的真实失败，未自动重复创建、未更换 ID；客户端保持运行。控制面网络故障已修复，平台限流是否与原故障同因尚未证实。下一步等待平台限流冷却后，在现有配置上手动点击创建一次，并查看实际五工具列表；之后从真实对话调用 health 和未授权 read，保存工具调用证据。relay 扩展未连接导致自动 UI 接入不可用，已转人工；不以本机工具列表或旧 connector PASS 替代 ChatGPT 验收。

现有 gate 只支持 Full File Access，不支持临时目录 scope：同 class 当前消费者共享授权，允许当前用户系统身份可读写的文本，包括敏感文件；仍受 TCC/ACL/syscall 限制，不是 macOS Full Disk Access。用户需另行确认后，**亲自在本机可信 Terminal 执行**（本轮未对生产执行）：

```sh
ROOT="$HOME/Library/Application Support/CodeBridgeNativeFiles"
"$ROOT/bin/codebridged-native-files" files grant -control-socket "$ROOT/run/files-control.sock" -caller remote_ai -confirm-full-access
# 完成真实 ChatGPT read → edit → read 和本机独立核验后撤销：
"$ROOT/bin/codebridged-native-files" files revoke -control-socket "$ROOT/run/files-control.sock" -caller remote_ai
```

在真实绑定完成前不请求或执行 grant。新服务的本机健康/回滚命令：

```sh
python3 deploy/native-files/lifecycle.py health
python3 deploy/native-files/lifecycle.py rollback
```

此次仅对独立服务执行 rollback→配置新 ID/所给凭证 reference→install/start；保留 `launchd.plist.before-tunnel` 作为关闭 Tunnel 的回滚配置。旧 v3 PID 仍为 `47617`、schema 3、旧 Tunnel `running`，其配置/身份未修改。真实 ChatGPT discovery、工具注册、未授权 read、授权后的文件调用及最终撤销验收仍待人工连接和本机授权；没有把它们标记完成。


## 接入路径与生产差异

只读检查的生产 daemon 位于 `~/Library/Application Support/CodeBridge/bin/codebridged`，版本输出 `dev`，SHA-256 为 `534b43710c6bdb0d0a6aa434c0aaa5abe23bc2d03fba0d9a2e04d5ef6bfb03a4`；不能把 `dev` 当作准确源码 commit。生产数据库的 ledger 为 v3。实际生产 MCP `tools/list` 没有 `read/write/edit/list`，也没有 Phase 3 Project/Agent 工具。

已有 `project_read/project_write/apply_patch` 的 Project + Session + Run 授权不能满足直接文件访问。本变更增加独立 `read/write/edit/list`，复用底层 bounded read、digest、目录 fd、临时文件与原子发布原语；不合成 Project，不注册 Run，不启动 Provider，不依赖 Computer/Browser 权限。既有 Project API 保持各自的授权语义。

原生工具通过已有 MCP ingress（Unix socket、Streamable HTTP、caller 身份）注册，使用既有 runtime system journal 审计，schema 仍为 v6。没有新数据库表或 frozen Host IPC 修改。

## 工具契约

| 工具 | 输入 | 结果 |
| --- | --- | --- |
| `read` | `path`，可选 `offset/limit` | `read.content/digest/size/next_offset/eof/path` |
| `write` | `path/content`，可选 `expected_digest` | `mutation.digest/previous_digest/created/committed/path` |
| `edit` | `path/old_text/new_text/expected_digest` | 同 `write` |
| `list` | `path`，可选 `offset/limit` | `list.entries[{name,kind}]/next_offset/eof/path` |

- 输入必须是绝对路径；没有 `project/projectId/project_id/workspace/session_id/run_id`。普通符号链接（包括 macOS `/tmp` 和 `/var` 别名）解析后使用 pinned directory fd 操作。
- 文本工具：UTF-8、无 NUL、单文件最多 512 KiB；read 默认/最大一页 64 KiB，offset/limit 是源字节坐标，不截断 UTF-8 rune。不是二进制或通用文件元数据编辑器。
- `write` 缺少/空 digest 仅创建，不覆盖；替换需要当前 SHA-256。`edit` 要求非空 old_text 恰好出现一次（重叠出现也算歧义），支持空 new_text。没有隐式删除文件、创建父目录或 patch 猜测。
- 文件必须是 regular file；device/FIFO/socket 拒绝。替换先检查系统可读写权限和只读 mode，保留 owner/group/mode；macOS ACL 文件的替换失败关闭，避免原子更换 inode 抹掉 ACL。此接口不保证保留其它 xattr、资源 fork 或 hardlink 拓扑。
- 临时文件写完并 fsync 后才发布；创建使用 exclusive link，替换使用 atomic rename。冲突/发布前失败不更改原文件；发布后的目录 sync 或审计失败返回明确 `commit_uncertain`，保留 `mutation.committed=true`，必须先 read 核实，不盲目重试。
- `list` 默认 100、最大 1000 条；分批读取目录，内存不随整个目录增长；使用文件系统枚举顺序，不保证字典序。目录被并发修改时 offset 分页不是一致性快照。

## 本机授权与安全边界

默认两个 caller class 都拒绝。新增 `files-control.sock`，位于 daemon 的 0700 run dir，socket mode 0600，要求本机 current UID 的 peer credentials。MCP 没有 grant/revoke 工具，schema 拒绝远程输入 `confirm_full_access` 等额外字段。

授权命令只在本机由用户明确执行；下面是操作说明，本轮没有对生产执行：

```sh
CB="$HOME/Library/Application Support/CodeBridge/bin/codebridged"
SOCK="$HOME/Library/Application Support/CodeBridge/run/files-control.sock"
"$CB" files status -control-socket "$SOCK"
"$CB" files grant -control-socket "$SOCK" -caller remote_ai -confirm-full-access
"$CB" files revoke -control-socket "$SOCK" -caller remote_ai
```

`status` 包含 PID、启动时间、generation 和各 class grant。`remote_ai` 对应验证过 daemon 当前 bearer 的远程 ingress；`local_mcp` 是无 bearer 的 same-UID 本地 ingress，需要另外授权。不是每个 ChatGPT conversation 独立授权：同一 class 的当前消费者共享 grant。grant 无持久化，撤销后拒绝，daemon 重启清空；远程不能延长或重新授权。

“完整文件访问”是 CB2 对当前系统身份的本机 opt-in，**不是 macOS Full Disk Access/TCC 授权**。仍受 syscall、TCC、ACL 和文件系统权限限制；没有修改任何系统授权。授权不以 Project Root 或敏感文件名 denylist 限制访问，会允许读取用户身份可访问的敏感文本。

同 UID 本机进程是 trusted operator，Unix socket 不是用户在场的密码学证明，也不是 OS sandbox。完整写权限可以改变本机代码/启动配置；不要把工具边界说成防止任意间接代码执行的隔离。已知 daemon 秘密在读取输出中按源字节掩码，包括跨页秘密；不宣称识别所有用户文件里的凭证。

grant gate 锁覆盖授权、IO、审计及结果快照；revoke 返回后，后续操作拒绝。已生成或已交付的内容不能撤回。审计只记录操作、阶段、path（长度上限/已知秘密过滤）、caller class、generation、digest、committed，不记录正文或 replacement 文本。请求审计失败在 IO 前拒绝；撤销不因审计故障保留授权。

**并发限制：** 同一 daemon 文件操作串行，digest/inode/mode 在发布前重新检查。POSIX rename 没有外部 inode CAS；不协作的外部 writer 在最终检查与 rename 之间仍有竞态，外部 in-place 写入也不是原子读快照。不要声称全系统无条件 CAS。

## 真实验收

机器证据：[phase3-native-files-mcp.json](phase3-native-files-mcp.json)。独立 data/run/database，外部测试目录未注册 Project；Tunnel disabled，无 Provider Run。通过构建的真实 `codebridged`、SDK MCP initialize/`tools/call` 和实际 Unix HTTP `tools/list` 验收，不以 mock 或 unit test 代替协议。

修复后 binary SHA-256：`99b51ee85a87dd2d2047aac741c701903a1806ece0045b58899de21f879733df`。

- 真实 `read → edit → read` + 本机独立读文件验证、write/create/read back、list：PASS。
- 未授权、明确本机 full grant、caller class 隔离、错误 bearer 401、远程不能 grant、四工具 revoke 后拒绝、重启清空：PASS。
- stale digest、create collision、只读文件写失败、秘密跨页掩码、metadata-only durable audit、零 Project/Session/Run/ProviderSession：PASS。
- 首次诊断确认 atomic replacement 丢失测试 ACL（write 成功但 ACL 消失）；修复后真实 MCP write/edit 均拒绝，正文与 ACL 均保持：PASS。没有声称支持 ACL 编辑。
- Go targeted tests：`go test ./internal/projectops ./internal/daemon ./cmd/codebridged` PASS；race：`go test -race ./internal/projectops ./internal/daemon ./cmd/codebridged ./internal/runtime` PASS。故障注入覆盖部分写入、postcommit sync/audit failure；真实 MCP 验证实际冲突与权限失败。没有声称实际注入物理磁盘故障或验证另一个 UID。
- 生产数据库仅只读 SQLite backup 到隔离目录；仅对副本调用 `runtime.Open`，**不启动副本 daemon/recovery**，避免副本保存的进程身份触发恢复操作。v3 → v6、副本 integrity check、原有各表各列数据以及自动 v3 backup 均验证通过。生产数据库未迁移。

## 最小生产切换与回滚（待另行批准）

**本轮未升级、重启或部署。当前生产 ChatGPT connector 不会自动获得这四个工具；真实 ChatGPT → 生产 Tunnel → 新 daemon 的链路尚未验收。**

1. 离线构建/签名候选 daemon，按既有 signed payload/DaemonInstaller 校验与 staging 机制，保留原 Team ID、bundle identity、entitlements；未签名 smoke binary 不能直接替换生产。记录候选 SHA、当前生产 binary 与 LaunchAgent/config 的回滚副本。
2. 在本机维护窗口停止生产 daemon（会中断其监管的 Tunnel，须在批准范围内），做完整一致的生产 DB/关联 artifact/config 快照及 binary 备份。不能只在运行 WAL 数据库时裸拷贝 `.db`。
3. 通过既有安装路径原子替换 daemon，保持原 data/run/socket/LaunchAgent/Tunnel 配置与密钥不变。启动会触发现有 v3 → v6 migration，先自动备份、再事务迁移；即使新文件功能不需要新表，这仍是整个 Phase 3 binary 的升级，不是“只增加四工具且无需 DB 升级”。
4. 相比现有生产，Phase 3 binary 还包含既有 Project/Agent MCP surface 与 restart recovery；本次未新建这些框架，但部署影响必须一并批准。检查现存 Run/browser process identity 与恢复影响后再启动，不拿数据库副本当成可安全运行的 daemon。
5. health/tools/list 与 native grant 默认关闭检查通过后，由用户在本机执行上述 remote_ai full grant；通过现有 ChatGPT connector 刷新/重连并对无敏感测试文件执行 `read → edit → read`。不需要注册 Project 或调用 OMP。任何错误先本机 revoke，再停止候选 daemon。
6. 回滚时停止新 daemon，恢复旧已签名 binary 和**切换前 v3 数据库的一致快照**（隔离新 v6 `.db/-wal/-shm`，不可把旧 binary 指向 v6）；保留新审计/变更数据作为受限事件快照，用户文件修改本身不会随 DB 回滚自动还原。恢复原配置并启动旧 daemon，检查 health。不要靠新 binary 自动 backup 替代关联文件/配置的完整备份。

剩余门槛仅是另外授权的生产切换与真实 ChatGPT connector 验证、必要的用户 OS 文件权限；与已停止的 P20 Chromium/Keychain gate 无关。本地隔离原生 MCP 文件 P0 已实际完成。
