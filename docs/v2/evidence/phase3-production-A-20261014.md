# CodeBridge V2 生产 A 执行记录（2026-10-14）

**结果：ROLLED_BACK。** 已获用户明确批准 A 及失败时完整 A 回滚。执行止于 A1：旧主 bootout 后，生产 DB 仍有 Docker Desktop VM 的只读文件句柄，未满足冷快照的零持有者门槛。原 v3 主 Daemon/原 Tunnel 已恢复并实测验证；Native Files 服务、Tunnel 与授权保持不变。未完成 A-exit，不具备申请 B 的 A 验收条件。

机器记录及脱敏命令事件：[phase3-production-A-20261014.json](phase3-production-A-20261014.json)。原发布手册：[phase3-unified-daemon.md §5–6](phase3-unified-daemon.md#5-最小逐步发布路径未执行须另行批准)。生产状态由运行态验收证明，不由本地文档提交证明。

## 授权与实际顺序

用户授权原文：**“批准执行 CodeBridge 生产 A 阶段，包含失败时的完整 A 回滚。”** 同时要求 A1→A2→A3→A4、冷快照验证后才安装、首次 bootstrap 使用审核 A-exit 且 `-tunnel=false`，出现停止条件立即回滚，Native Files 不变，不执行 B/C/D、不 push。

1. 18:41–18:43（本机时间）重新检查旧主/Files job PID、加载 argv/环境、磁盘配置、签名、业务空闲和发行件摘要。主 Run/ProviderSession/ComputerSession 均为 0；唯一 BrowserSession closed/PID=0；4 个 open Session 不是 active Run。无运行中旧主 App 或使用主 Browser profile 的浏览器进程。
2. 18:43:08 对 `gui/501/com.codebridge.daemon` 执行 `launchctl bootout`，exit=0。原 Daemon 47617、原 Tunnel child 47633 均退出，job 不再 loaded。
3. 18:43:09 文件句柄检查触发 STOP。后续核实：`lsof -nP -- runtime.db` 显示 PID **27962**、FD **8241r**、REG、大小 204800，精确路径为生产主 DB。
4. **停止推进，不执行 A2/A3/A4。** 未复制 DB/profile/artifact，未安装 App/Probe/Daemon/plist，未迁移或启动候选。
5. 恢复前只读确认原 DB schema=3、integrity=ok、FK=0；原 binary/App/Probe/plist 未替换，profile 317 文件仍在。18:44:36 以原 plist `bootstrap` 原签名主 Daemon，exit=0；15 秒 readiness 范围内实测 health=ok、schema=3、safe=true、原 Tunnel running。
6. 恢复后再次检查 DB、配置/发行件、MCP 和 Native Files，归档证据。没有为排除句柄停止容器或 VM。

## 停止原因及只读归属证据

PID 27962 为 `/System/Library/Frameworks/Virtualization.framework/Versions/A/XPCServices/com.apple.Virtualization.VirtualMachine.xpc/Contents/MacOS/com.apple.Virtualization.VirtualMachine`，PPID=1。该进程同时持有 Docker.app 的 linuxkit kernel/desktop.img 与 `~/Library/Containers/com.docker.docker/Data/vms/0/data/Docker.raw`，建立 Docker Desktop VM 归属证据。

只读访问本地 Docker context `desktop-linux`（Unix socket）发现运行容器 `codebridge-local-client`（ID `a0c283141fae`）有 bind：`/Users/tangxingpeng` → `/host`，`RW=true`，覆盖主数据目录。

**证明边界：** VM 精确持有生产 DB 的只读 FD 已证明；覆盖数据目录的容器 bind 已证明。未证明该容器就是该 FD 的实际消费者，更未证明存在并发 DB writer。不能把只读 FD 当作满足零持有者，也不能擅自停止 Docker、容器或改共享目录。重新申请 A 前必须在另行明确的范围内解除持有者，再重新证明静止状态。

## 生产原态与恢复结果

| 对象 | 执行前 | 恢复后 |
|---|---|---|
| 主 Daemon / Tunnel child PID | 47617 / 47633 | 9200 / 9206 |
| 主启动配置 | 原 plist，loaded/running | 原 plist，loaded/running，argv/环境不变 |
| 主持久 override | enabled，即 disabled=false | false 原态保持 |
| 主 DB / Host IPC health | schema=3 / ok | schema=3 / ok |
| 主 Tunnel 详细状态 | live=true、ready=false | live=true、ready=false，control-plane polling/ok、连续失败=0，OAuth/harpoon failed 原问题保持 |
| Native Files PID / child | 76251 / 76257 | 76251 / 76257 |
| Native Files override | absent | absent |
| Native Files 授权 | remote_ai=true、local_mcp=false、generation=2 | 完全相同 |
| Native Files Tunnel | live=true、ready=true | live=true、ready=true、control-plane=ok、连续失败=0 |

恢复后的主 Daemon PPID=1，Tunnel PPID=9200；实际外置可执行路径与原路径一致。主/Files binary、Files 两份 plist 与 YAML 摘要保持。旧主原 Tunnel 的恢复仅属于已批准 A 回滚，不是 A-exit 成功路径。

## 数据、签名与实际表面验收

- 恢复前后主 ledger 均为 **3**；恢复后 `PRAGMA integrity_check=ok`、`foreign_key_check=0`。
- 恢复后 Run=0、ComputerSession=0、BrowserSession=closed/PID=0、Artifact=0；profile 317 个普通文件、总字节 51524220 与预检一致。未作 profile 内容级前后摘要比较，不宣称逐文件 hash 证明。
- Journal 50→51；新增元数据为 `host / computer / computer.state.recovered`，保留正常旧主重启 Recovery 审计，不伪装 DB 字节不变或 v3→v6 Recovery。
- 恢复后主 TCC：Screen Recording=false、Accessibility=false、Input Monitoring=false、safe=true。
- 主与 Native Files 实际 MCP `initialize/tools/list/health` 均 HTTP 200、health=ok；完整 tools/list 定义与预检相同。主 13 工具；Files 五工具 `edit/health/list/read/write`。
- Native Files 的签名/配置摘要、PID/start time、grant status、Tunnel ready 在停止、恢复及最终检查均保持。没有调用其文件内容工具或重新授权。
- 原 App 与旧主 strict/deep/Apple anchor/Identifier/Team requirement 恢复后再次通过。

| 当前生产件 | SHA-256 | CDHash / 身份 |
|---|---|---|
| 旧主 Daemon（未替换） | `534b43710c6bdb0d0a6aa434c0aaa5abe23bc2d03fba0d9a2e04d5ef6bfb03a4` | `35f901e66df54aa9124b671b152d022111862a4a`；com.codebridge.daemon / HXAV5ALQQG |
| 原 App executable（未替换） | `d1adad95fc39d2ca292ed210d0defb81634d7ae78476773efb05a2c0c2711886` | `651be0cba79d79b2903cc993c6d9a1ced6add3d8`；com.codebridge.app / HXAV5ALQQG |
| Native Files binary（未动） | `75a144b1d812ad300b8b794436f8579db61967440fb1548ae6f1d85f66be43cc` | `f95f9fff113271274fbb25348c186d316a842a9f`；com.codebridge.native-files-daemon / HXAV5ALQQG |

正式 timestamped 候选仍在原发行目录，App/Probe/Payload/外置 Daemon 的 SHA/CDHash/Team/Identifier/runtime/timestamp 与 manifest 实测匹配；候选 **未部署**。准备 HEAD 为 `e2559d760cf2802dc5975993aa04ad4b0044cd34`，发行 source 为 `290d5954b9e6666b06dea518cbaa7db1cb87c86b`，编译修复基线为 `01841c8a5e72614417d4f5737e7ed75dceb70909`，提交间无编译源码变化。完整候选字节见机器记录。

## 回滚可用性与未证明事项

本次实际证明了 **A1 停止后的原启动状态恢复**：先检查仍在原位的 v3 DB 与原签名件，再 bootstrap 原 job，验证原主与原 Tunnel、DB/integrity/FK/MCP/TCC/关联文件及 Native Files。

由于未发生安装、配置替换或 migration，没有 v6 数据可隔离，也没有从冷快照恢复数据库/关联文件的操作。**本次没有建立完整冷快照，没有证明一次新的 v6→v3 生产冷快照恢复。** 已有隔离演练证据不冒充本次生产恢复证据。旧 v3 binary 从未打开 v6 DB。

schema=6、v3→v6 migration、候选 Recovery、legacy profile 退役、新签名 App Runtime、统一 registry 与拒绝边界等 A4 验收均 **未执行**，不能记为 PASS。申请 B 的条件 **不满足**。

## 本地日志与边界

受限目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/production-A-20261014/evidence/`。父级 owner=current user、0700，`execution-log.json` / `result.json` 为 0600。`production-A-20261014` 当前仅包含证据，**不是已验证冷快照**。

日志记录明确批准、时间戳、实际命令、exit、停止原因及恢复验证；不含 bearer/token/API key 正文或其 hash。未修改 TCC、Keychain、全局代理、OMP、Native Files 授权、容器/VM 配置；未重建/重签名、未执行真实 Browser/鼠标/键盘操作、未执行 B/C/D、未 push。
