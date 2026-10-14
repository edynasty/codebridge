# 单机统一 Daemon 工程收敛（2026-10-14）

**结论：现有主 Daemon 已完成 Native Files 组合；本轮修复 Browser ingress ownership，
补齐可复现的隔离进程验收及 V2 插件候选。未执行生产切换。完整上线仍 BLOCKED。**

源码起点：`ee992d4b4ff26b2754248416aca1875048dc7490`，`phase-3-run-core` 工作树。
机器证据：[phase3-unified-daemon.json](phase3-unified-daemon.json)。本页是本轮当前状态；
较早的 Native Files/Run Core 文档保留为历史证据，不能覆盖用户当前授权。

## 1. 实际注册差异与最小改动

| 入口 | MCP 注册与生命周期 | 最小结论 |
| --- | --- | --- |
| `codebridged run` | `mcpserver.go` 注册 ping/health、Computer、Browser、Agent、Project、Native Files；remote_ai 另有 UI-only approval/events_wait。`daemon.go` 启动 Host IPC/MCP/files-control，执行既有 domain recovery，监管 Tunnel | 已复用同一 Native Files 实现，不再增加 registrar、FileService 或新 daemon 入口 |
| `codebridged files-only` | 同一 registrar 仅 health/read/write/edit/list；`nativefilesonly.go` 不开 Host IPC、不初始化 AgentRuntime、不做其他领域 recovery | 保留为当前独立生产服务及回滚入口，不提前删除 |

实测统一候选 remote_ai 32 工具、local_mcp 29 工具，Files Only 5 工具。数量和完整名称、
每个工具的 SHA-256 定义 fingerprint 在 JSON 证据中；fingerprint 包含名称、描述、
input/output Schema、annotations、`_meta`，不是仅比较工具名。

`read/write/edit/list` 直接复用 `nativefiletools.go`、`projectops.NativeFiles`、本机
caller-class grant gate 与 runtime system journal。与**当前运行 Native Files 服务**的
四个完整定义 fingerprint 逐项相同。本轮未新增 FileService、新表或 migration；
部署该 Phase 3 候选仍需既有 v3→v6 migration，不是无数据库影响的文件注册更新。

### 本轮代码与候选包

- `internal/daemon/mcpbrowsertools.go`：在既有六个 Browser operation 与 start 的
  profile staging 之前调用既有 `OwnedSession`。修复知道 bws + ses 即可跨 ingress
  caller class 读记录/stop 或发起 profile staging 的缺口。`agent_internal` 必须有
  callback middleware 注入的真实 lease、匹配 parent Session、且 lease 仍 live；
  不能以 class 字符串 bypass。broker、Profile/Site/credential Policy、工具 Schema、
  六工具 delegate registry 和 Phase 1.6 冻结契约不变。
- `internal/daemon/unified_browser_boundary_test.go`：真实 schema-v3 SQLite → forward
  migration → unified MCP HTTP transport；legacy ID 不变成新 profile，不复活 engine，
  retired wildcard/empty-selector grant 不授权新身份，foreign caller 与裸
  agent_internal 拒绝，start 拒绝前不新增 profile，owner 可读 terminal audit metadata。
- `cmd/unified-smoke/main.go`：运行真实临时 daemon/Unix MCP/Host IPC/SQLite；支持临时
  launchd，自动停止/reap、bootout 和删除私有资源。它不是新服务实现，不连接生产。
- `deploy/agent-plugin`：候选 `2.0.0` 保持同一个包名与既有打包器/两种传输规范；
  更新 manifests、三份技能与 README，删除 V1 device/workspace/bash/permission_grant
  指令和原生 preview/checkpoint/rollback 的错误假设。源 endpoint 未改，未生成真实
  app 绑定、未上传/安装插件。安装到旧 V1 endpoint 不兼容，旧已安装包保持不动。

## 2. 真实验证及证明边界

| 领域 | 已执行结果 | 不证明什么 |
| --- | --- | --- |
| Files | 默认双 class 拒绝；仅临时 remote_ai grant；write/read/edit/read + 本机独立正文 oracle、list、stale digest 不改文件、local 拒绝、revoke、重启清 grant/换 bearer/拒绝旧 bearer、SQLite 审计 PASS | 不使用生产文件 grant，不读用户敏感正文，不证明 OS FDA |
| Browser | 新迁移/ownership 回归修复前 FAIL、修复后 PASS；统一进程缺 parent/legacy ID 拒绝；既有 delegate callback/lifecycle 回归 PASS | 未启动真实 Chromium，不证明 observe/act 正向 UI、Keychain/JIT/prompt 或 P20 |
| Computer | 临时签名 launchd PPID=1；无 App 时 `engine_unavailable`；三项被动 TCC 全 false；未 capture/input | 不证明签名 App 连接、App OS grants、真实 frame/lease/input |
| Runtime | 统一 daemon 实际打开 fresh v6 store；诊断角色 runtime.health/runtime.command 拒绝；`store-smoke` 实际事务、非法转移拒绝、journal、controller/replay/loss suspension、close/reopen cursor 连续 PASS | 诊断角色不能读取 App-only runtime.health；本轮不重复启动普通 paid-model Run，不把存储 smoke 当 native provider 完整验收 |
| Bridge | 真实 MCP initialize、tools/list、bearer/local 分类、旧 bearer 拒绝、UDS 私有 mode、Host IPC diagnostics hello/health/角色拒绝；UI-only metadata 与 local registry exclusion PASS | 无真实 ChatGPT host 验收，UI metadata 不等于平台强制执行已证明 |
| 插件 | 实际 pluginpack ZIP + manifest/传输/同包名/三技能 payload 校验 PASS | fixture ID 和 `.invalid` endpoint 只用于离线打包，不证明真实账户 app mapping 或工具发现 |

已执行：

```sh
go test ./internal/daemon -run '^TestUnifiedBrowserLegacyIdentityBoundary$' -count=1
# 上述修复前行为失败；修复后与 delegate/lifecycle/security 选定回归一起通过

go test ./... && go test -race ./internal/daemon/ ./internal/runtime/ && go vet ./... && go build ./...
go run ./cmd/store-smoke
```

完整 validation chain PASS；未改包可能命中 Go cache；daemon race 实际 113.335s。
真实 browser opt-in fixture 未启用，不把 skip 算成正向验收。未执行 Swift App build。

隔离过程复现方式（仅新建临时文件；不使用生产 data/db/socket）：

```sh
ROOT=$(mktemp -d /private/tmp/codebridge-unified-release-XXXXXX)
go build -ldflags '-X main.version=unified-candidate-20261014' -o "$ROOT/codebridged" ./cmd/codebridged
go build -o "$ROOT/unified-smoke" ./cmd/unified-smoke
# 需真实现存签名身份；不要用 ad-hoc 假装已验证 TCC
codesign --force --sign "$EXISTING_SIGNING_IDENTITY" --identifier com.codebridge.daemon --options runtime "$ROOT/codebridged"
codesign --verify --strict --test-requirement '=anchor apple generic and identifier "com.codebridge.daemon" and certificate leaf[subject.OU] = "HXAV5ALQQG"' "$ROOT/codebridged"
"$ROOT/unified-smoke" -daemon-binary "$ROOT/codebridged" -launchd
# 验证/保存无敏感结果后，删除自己创建的 ROOT，不保留 DB/私密 bearer
```

本轮候选真实 Apple Development、Team `HXAV5ALQQG`、identifier `com.codebridge.daemon`、
hardened runtime、Apple anchor/strict requirement PASS；SHA-256
`5e165aa7f9993ea2b2c7d9bb37202441a54d89e8f64e806162b44dc114336900`。
未替换任何已安装 binary，未改签生产 App 或浏览器。

初次 harness 的 HOME 位于 Files Only data-dir 内，触发正确的 legacy-root 拒绝；
实际复现 exit=2 后把临时 HOME 改为 sibling，最终签名 launchd 17 项 PASS。
开发 shell 首次 smoke 的 TCC 不安全由继承上下文导致拒绝；不把它当签名 launchd
证据。最终 launchd 测量才用于上表。throwaway 迁移 runner 已移除。

## 3. 生产身份、TCC 与迁移检查

| 当前服务 | Daemon / Tunnel PID | schema | 签名身份 | Native Files grant |
| --- | --- | --- | --- | --- |
| 主 Daemon | 47617 / 47633 | v3 | `com.codebridge.daemon` / HXAV5ALQQG / Apple Development | 当前生产无文件工具 |
| Native Files | 76251 / 76257 | v6 | `com.codebridge.native-files-daemon` / HXAV5ALQQG / Apple Development / hardened runtime | remote_ai=true、local_mcp=false、generation=2 |

前后同 PID、binary SHA、LaunchAgent、bearer、credential fingerprint、schema、Native
Files grants；两个 Tunnel supervision 仍 running。credential/bearer 只在内存中比较
fingerprint，不持久化其值或 hash。主 Daemon 真实 `host.health.computer_tcc.safe=true`，
Screen/AX/Listen 均 false。Files Only 自身不执行 Computer guard，不据此宣称其 TCC 安全。

深入 Tunnel health 与 supervision 不同：实测主 Tunnel `ready=false`，harpoon/oauth
failed；Native Files Tunnel `ready=true`、control-plane polling/ok、连续失败 0。
本轮未修复/重启它们；浅 health 或 supervision running 不足以证明远程调用。

仅对两份**只读 SQLite backup**运行 `runtime.Open`，不启动 backup daemon/recovery：

- 主 v3 → v6：自动 v3 backup、integrity ok、FK errors=0；此次副本所有原表/原列
  数据保持，只有 schema_version ledger 改变。这个具体数据集不替代 legacy hostile
  migration regression；v4 仍按契约终止旧活跃 Browser、retire profile/grants/approval。
- Native Files v6 → v6：原表原列全部保持、integrity ok、FK errors=0，无新 migration。
- 生产原库不迁移。禁止把副本直接交给 daemon；记录的 Run/Browser process identity
  可触发实际恢复/处置，backup-only migration 与启动验收不是同一个操作。

## 4. 当前尚未满足的上线条件

签名 App ↔ 候选外部 `com.codebridge.daemon` 的 handshake、App-only Runtime、Computer
正向/拒绝/恢复门槛已于本地隔离环境关闭，见 §9 与
[`phase3-signed-app-unified-daemon-20261014.json`](phase3-signed-app-unified-daemon-20261014.json)。
仍未满足：

1. 已冻结 Browser 的真实 qualified-browser 正向路径。历史 P20/JIT/Keychain prompt
   gate 被用户停止，未重开；真实观察/动作及及时可确认 prompt closure 尚未验证。
   不能把 legacy-ID negative 或 fake-engine regression 说成实际浏览器 PASS。
2. 真实 ChatGPT 账户中现有 Native Files app/connector 技术 ID、Tunnel 关联、工具刷新、
   新 Schema 字段、UI-only 可调用隔离，以及 health/read/edit/read 对话证据。
   relay 报错“extension never connected”，未安装/修改 OMP 全局设置，也未自动重复
   用户已报告被限流的 app 创建动作。ZIP fixture 不代表真实 app ID。
3. 主 v3 → v6 的维护窗口、domain recovery 影响、已安装 App 签名校验/安装流程及
   关联 profile/artifact/config 的一致 backup/rollback 演练，需单独生产批准。
4. 原有 P20/browser_executor、生产 Browser credential/OS prompt release、WebRTC
   host/network 等 blocker 原样保留。它们不阻碍本轮 offline 工程收敛，但不能因
   一个统一 registry 就标记已实现或已发布。

## 5. 最小逐步发布路径（未执行，须另行批准）

不建新 Tunnel，不建第二插件，不把 Native Files signing ID 冒充主 daemon。既有
Swift `DaemonInstaller`/HostIPCClient 期待 `com.codebridge.daemon`，Native Files
identifier 不满足该信任合同。保留原主 daemon 的稳定外部安装路径、identifier 与
Team；利用现有 Native Files Tunnel/app 的 identity 作最终 ingress。

### A. 主维护窗口：bootout → 全退出/句柄释放 → 冷快照 → 安装 → 验证

**此窗口未批准、未执行；以下是维护申请与将来执行顺序，不是新生产验收。** Native
Files 原 job/Tunnel/grant 全程不动。A 成功出口为 **A-exit：统一主本机可用、无 Tunnel**；
不得在 A 重启原主 Tunnel，更不得提前使用 Native Files Tunnel。审核候选位于
`deploy/launchd/production-review-20261014/A-exit.plist` 与 `B.plist`，是操作员配置，
不是 Installer 会自动保留的配置；必须在第一次 bootstrap **之前**装入 A-exit。

本轮可提交**有条件 A 维护窗口申请材料**，不是执行批准、更不是全部 P0 关闭。
新 timestamped 发布件资格见
[`phase3-production-release-manifest-20261014.json`](phase3-production-release-manifest-20261014.json)；
候选 plutil 与签名发布 daemon 的 `tunnel doctor -exec=false` 两份离线验证见
[`offline-validation.json`](../../../deploy/launchd/production-review-20261014/offline-validation.json)。
它们不启动生产 job/Tunnel，不证明运行迁移/首启动/远程验收。P0-2 单系统 plist 无权
排重、P0-4 真实 connection binding 仍 BLOCKED，须在对应批准前闭环。当前只读
主 health 的 runs_active=0、computer_sessions_open=0、sessions_open=4 不是 active
Run=4，也不能证明 BrowserSession 全无；A 前必须重新读取实际会话/进程状态。


1. 申请中固定发布件 `desktop/macos/build/production-release-290d595-20261014/` 的
   App/外置 daemon/manifest、编译源码基线 `01841c8`、实际签名与 timestamp 政策。
   新包资格由本轮独立记录决定，不能把 §9–10 的旧 SHA/PASS 改记为新包验收。
   记录旧主/Files job 的原 loaded、running、disabled **absent/false/true**，daemon/
   child PID、PPID、可执行路径/签名、启动路径，以及原 App 与操作员 config。
2. **active Run、BrowserSession、ComputerSession 任一存在即 STOP。** 包括 queued/
   waiting/suspended 等非终态；状态读不到、无法判定、DB 与进程状态矛盾也 STOP。
   由用户另行正常结束会话并重审窗口，不能 kill 活跃会话或让 recovery 强行清理后继续。
   冻结主 App 安装/自动启动、updater、手工 start、会话创建与关联目录写入入口。
3. 对已 loaded 的旧主 **先 `launchctl bootout` 原 job**（不是直接安装覆盖）；未 loaded
   保持原态。等待已记录旧 daemon、Tunnel child 及派生进程全退出，检查 PID/启动时间
   防复用，job 不存在，DB、WAL、SHM、profiles、artifact 文件句柄全释放。任一持有者/
   自动复活/不明进程即 STOP，不能以删 socket、checkpoint 或 kill -9 代替静止证明。
4. **只有此后制作冷快照。** 同一冻结边界内保存 v3 `.db`、存在的 `-wal/-shm` 与不存在
   清单、全部 browser profiles、artifact（包含外置实际路径）、签名 binary/原 App、
   plist/config、操作员配置（provider/browser/proxy 等批准 overrides）、原 path/mode/
   owner 与 loaded/running/disabled 三态。**禁止复制整个 data root、run 目录/socket/
   per-launch bearer、API key/token 正文或 hash**；secrets 只保留原受限 reference。
   plist/config 复制前在内存确认只含 reference、不含 secret 正文；若有内嵌 secret，
   保留原件不动并记录非敏感配置/路径，不输出或复制其正文，修改该原件前另审安全
   恢复办法，未闭环即 STOP。非敏感 binary/profile/artifact 可记录 SHA-256。DB 在副本上
   检查 schema=3、integrity=ok、foreign_key_check=0，与冷快照关联清单匹配。不全则停止。
5. 安装使用已核验发布件与既有外置路径/签名/原子替换合同，**不直接点 App Install/
   Repair 或调用当前 `DaemonInstaller.install()`**：它覆盖审核 plist，默认 Tunnel=true，
   随即 bootstrap/kickstart，无法保证 A 第一次启动无 Tunnel。批准窗口内由操作员先
   受控 staging/验签/同卷原子替换外置载荷与审核 A-exit plist，再 bootstrap；若只允许
   原生 Installer，则缺少 bootstrap 前注入 A-exit 的受审入口，**A STOP，不执行安装**。
   不以“安装后立即禁 Tunnel”补救违规首启动。**任意安装错误（包括 staging/签名/
   readiness）都走 §6 完整 A 回滚**，不能凭自动恢复继续。预先 bootout 使 Installer
   观察到未 loaded，可避免自动 bootstrap 旧 v3 binary 打开 v6 DB，但不能解决默认
   Tunnel 首启动问题。Installer 15 秒 health/PID/TCC readiness 修复不涵盖 DB 或操作员
   配置，也不保证恢复后旧服务 health；完整冷快照/恢复不可省略。
6. A-exit 使用正式 `~/Library/Application Support/CodeBridge/bin/codebridged`（不是从
   release bundle 执行），稳定主 data/run/runtime-db/socket/token reference，显式
   `-tunnel=false`，保留审核原代理/环境 overrides。首启动前核对实际 argv/environment
   与候选；启动后验证 launchd PPID=1、exe path/签名/SHA、health PID 与前后 job PID
   相同、status=ok、computer_tcc.safe=true、schema=6、integrity/FK、migration/recovery
   及 profile/artifact 关联完整、无 stuck retiring。signed App handshake/runtime.health、
   UDS registry fingerprint、两 class 文件 grant 默认 false、既有拒绝边界须通过。
   **A-exit 无 Tunnel child/连接；原主 Tunnel 在本机 A 不被重启。**
7. 全部通过仅允许停在 A-exit 等待独立 B/C 批准，或按 §6 完整 A 回滚。任一检查失败
   不允许留半安装状态或自行开 Tunnel；Native Files 原服务仍完整可用。

#### A 窗口命令摘录（仅手册；本轮不运行）

下列在批准窗口内由操作员执行；先按原 plist/config 在内存中确认实际路径与 PID。
`OLD_PID`/`OLD_CHILD_PID` 为当次观察值（不得复用 §3 历史 PID）；`DATA`、`PROFILES`、
`ARTIFACTS`、`OLD_BINARY`、`OP_CONFIG` 取实际配置，不假定全在默认 data 下。目录/配置
不存在也须在批准清单记录 absent；命令不得为快照制造原本不存在的路径。`SNAP` 须为
自动加载目录外、同卷受限目录；shell 禁止 `set -x`，不打印完整 plist/launchctl
print/environment/argv/log（可能有 secret）。这些命令不自动作出 active-session 判定。

```sh
umask 077
DOMAIN="gui/$(id -u)"
MAIN_LABEL=com.codebridge.daemon
MAIN_PLIST="$HOME/Library/LaunchAgents/com.codebridge.daemon.plist"
RELEASE=desktop/macos/build/production-release-290d595-20261014
# 路径/PID/SNAP 在批准清单中设置；任一未设置即退出
: "${OLD_PID:?}" "${OLD_CHILD_PID:?}" "${DATA:?}" "${PROFILES:?}" "${ARTIFACTS:?}"
: "${OLD_BINARY:?}" "${OP_CONFIG:?}" "${SNAP:?}"
ps -p "$OLD_PID,$OLD_CHILD_PID" -o pid=,ppid=,lstart=,comm=
lsof -a -p "$OLD_PID" -d txt -Fn
codesign --verify --strict --test-requirement '=anchor apple generic and identifier "com.codebridge.daemon" and certificate leaf[subject.OU] = "HXAV5ALQQG"' "$OLD_BINARY"
# 仅原 loaded=true 时 bootout；原未 loaded 不执行、不把其失败伪装成停机成功
launchctl bootout "$DOMAIN/$MAIN_LABEL"
if launchctl print "$DOMAIN/$MAIN_LABEL" >/dev/null 2>&1; then echo 'STOP: job still loaded'; exit 1; fi
if kill -0 "$OLD_PID" 2>/dev/null || kill -0 "$OLD_CHILD_PID" 2>/dev/null; then echo 'STOP: old PID remains'; exit 1; fi
# lsof 仅输出 PID；无输出且 exit=1 表示无匹配，其他错误必须人工排除
for file in "$DATA/runtime.db" "$DATA/runtime.db-wal" "$DATA/runtime.db-shm"; do
  if test -e "$file"; then lsof -t -- "$file"; fi
done
if test -d "$PROFILES"; then lsof -t +D "$PROFILES"; fi
if test -d "$ARTIFACTS"; then lsof -t +D "$ARTIFACTS"; fi
# 上述结果必须无持有者；另查其他已记录子进程/外置路径，失败不得执行下面复制
# 从这里任何失败退出后立即走完整 A 回滚；不得跳过失败继续安装
set -e
mkdir -m 700 "$SNAP"
mkdir -m 700 "$SNAP/data"
for file in "$DATA/runtime.db" "$DATA/runtime.db-wal" "$DATA/runtime.db-shm"; do
  if test -e "$file"; then ditto "$file" "$SNAP/data/$(basename "$file")"; fi
done
# 不复制整个DATA或run；profiles/artifacts/config先按清单排除key/token/bearer正文
if test -d "$PROFILES"; then ditto "$PROFILES" "$SNAP/profiles"; else printf '%s\n' profiles >> "$SNAP/absent-paths"; fi
if test -d "$ARTIFACTS"; then ditto "$ARTIFACTS" "$SNAP/artifacts"; else printf '%s\n' artifacts >> "$SNAP/absent-paths"; fi
ditto "$OLD_BINARY" "$SNAP/codebridged"
ditto "$MAIN_PLIST" "$SNAP/main.plist"
if test -e "$OP_CONFIG"; then ditto "$OP_CONFIG" "$SNAP/operator-config"; else printf '%s\n' operator-config >> "$SNAP/absent-paths"; fi
# 原 App、其他配置/外置关联目录按批准清单一并 ditto；缺失 WAL/SHM 记录 absent
# 仅副本校验，不用 runtime.Open/daemon 打开快照；只输出 schema/完整性，不输出表正文
sqlite3 -readonly "$SNAP/data/runtime.db" 'SELECT MAX(version) FROM schema_version; PRAGMA integrity_check; PRAGMA foreign_key_check;'
shasum -a 256 "$OLD_BINARY" "$SNAP/codebridged" "$RELEASE/codebridged"
codesign --verify --deep --strict "$RELEASE/CodeBridge.app"
codesign --verify --strict --test-requirement '=anchor apple generic and identifier "com.codebridge.daemon" and certificate leaf[subject.OU] = "HXAV5ALQQG"' "$RELEASE/codebridged"
# 仅在冷快照/全退出/审核配置验收已通过后安装；失败立即按 §6 完整 A 恢复
test ! -L "$OLD_BINARY" && test ! -L "$MAIN_PLIST"
BIN_STAGE=$(mktemp -d "$(dirname "$OLD_BINARY")/.release-stage.XXXXXX")
PLIST_STAGE=$(mktemp -d "$(dirname "$MAIN_PLIST")/.release-stage.XXXXXX")
ditto "$RELEASE/codebridged" "$BIN_STAGE/codebridged"
chmod 755 "$BIN_STAGE/codebridged"
codesign --verify --strict --test-requirement '=anchor apple generic and identifier "com.codebridge.daemon" and certificate leaf[subject.OU] = "HXAV5ALQQG"' "$BIN_STAGE/codebridged"
ditto deploy/launchd/production-review-20261014/A-exit.plist "$PLIST_STAGE/main.plist"
plutil -lint "$PLIST_STAGE/main.plist"
# 配置代理的逐字段审核与 manifest SHA/外置非 App bundle 路径要求均先满足
chmod 600 "$PLIST_STAGE/main.plist"
mv -f "$BIN_STAGE/codebridged" "$OLD_BINARY"
mv -f "$PLIST_STAGE/main.plist" "$MAIN_PLIST"
rmdir "$BIN_STAGE" "$PLIST_STAGE"
launchctl bootstrap "$DOMAIN" "$MAIN_PLIST"
# 不调用 Install/Repair；按 A6 readiness/状态检查，不把 bootstrap exit=0 当成功
# 安装/A-exit 加载后：只输出 health 的非敏感摘要，CLI 使用默认稳定 Host IPC 路径
APP_EXEC=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$RELEASE/CodeBridge.app/Contents/Info.plist")
"$RELEASE/CodeBridge.app/Contents/MacOS/$APP_EXEC" --runtime-health |
  jq '{store_wired,schema_version,runs_active,computer_tcc_guard,computer_sessions: [.computer_sessions[]? | {state}],browser_sessions: [.browser_sessions[]? | {state,pid}]}'
"$OLD_BINARY" ctl health -host-socket "$DATA/run/hostipc.sock" -timeout 5s |
  jq '{status,pid,computer_tcc}'
# 对新PID重复 ps/lsof txt/signature，health PID须与前后job PID一致；socket实际路径取候选
```

App executable 从 sealed Info.plist 读取，不猜路径。完整冷快照/原态清单与受控安装必须
有人值守；以上不是一键切换脚本，缺任何验收项不可仅按命令 exit code 宣布 A 通过。

### B. 再交接既有 Native Files Tunnel 与同一个插件

5. 在独立批准的维护窗口保存两服务/两个 Tunnel 的精确配置与 connector/package
   绑定；记录旧 Files Only job 是否 loaded/running、daemon/child PID、`launchctl
   print-disabled gui/$(id -u)` 中该 Label 的 **absent / false / true** 原状态，以及
   installed plist 的原绝对路径、bytes、mode/owner、原 config/binary/启动 argv。
   明确告知用户：停止/重启会清除 remote_ai 内存 grant，没有安全的无中断 grant 转移。
6. **新主接管之前完成持久停用与停止验证，任一步失败都不得启动接管客户端。**
   先暂停批准窗口内可能重装旧 plist 的 updater/install/login 流程；检查同 Label
   在所有自动加载 LaunchAgents/LaunchDaemons 目录及其他已知启动入口无额外副本。
   **排重权限门槛：** 本轮 `/Library/LaunchDaemons/com.sangfor.eaio.service.plist`
   无权只读，`sudo -n` 也未闭环；不能判断该项 Label/启动内容，更不能记成无重复。
   B 前必须由有权限的操作员只读、内存核对，或保留 B BLOCKED；本轮不提权改文件。
   将 byte-exact 匹配的 installed plist 原子移到受限 rollback 目录（必须在所有
   自动加载目录之外；仅改扩展名不算），保留原路径/bytes/mode/owner；原 root
   `launchd.plist`、config、binary、v6 audit DB 保留，但禁止手工 lifecycle start。
   对已有 false/true override 执行 `launchctl disable gui/<uid>/<label>` 并用
   `print-disabled` 确认 true；对 absent **不写 override**，以移出全部自动加载
   路径实现持久停用，避免 `enable` 将 absent 变为 false 而无法精确回滚。
   再用既有 lifecycle stop 撤销两 class 并 bootout；原先未运行则不伪造 revoke
   成功。验证 job 不存在、旧 daemon 与 Tunnel child PID 都已退出、socket/bearer
   清理、自动加载路径无该 Label、override 符合上述分支。bootout 本身不持久；
   不能只等 socket 消失。登录/重启后不复活依赖持久 override/quarantine 和安装
   流程保持冻结，不能把手工 bootstrap/root plist 仍可启动说成系统阻止任意操作。
   此后才 bootout A-exit 新主、确认无 child，装入批准 **B 候选**再 bootstrap；唯一
   TunnelSupervisor 使用既有 Native Files ID/credential reference 与已验证 proxy route。
   同一 ID 任何时刻最多一客户端，原主 Tunnel 仍不重启。
7. 保持主 daemon 稳定 Host IPC signing identity、主 data/run；Tunnel 的 MCP target
   指向主 mcp.sock，并使用主新的 per-launch bearer。credentials 保持受限 reference，
   不迁移旧 bearer、复制 grant、修改 TCC 或授权插件全局权限。
8. **C 为独立真实账户批准窗口，未执行。** 按下节实际 connection 类型刷新现有注册
   项；详细 control-plane/MCP probe、discovery/catalog、真实 tools/list/Schema 必须
   验证，不以 shallow health/离线 fingerprint 冒充。未授权 read 拒绝后，由用户在主
   files-control.sock **亲自重新授权** remote_ai；做无敏感文件 read→edit→read + 本机
   独立正文 oracle，验证 local class 与 Browser/Computer/Project/Agent 权限不继承、
   UI-only 不暴露模型，保留 revoke 可用。**C 任一步失败完整回滚 B，必要时再回滚 A。**
9. 真实 Schema/调用/签名 App 验收全通过才另行批准 D 退役旧主 Tunnel（未执行）；
   Files Only 持久停用已在 B6 完成，不得延后。保留受限 audit/config/回滚快照，
   不提前删除生产入口，不把 P20/WebRTC/未合格 Browser 能力编进 cutover acceptance。
   B 具体配置/逐字段脱敏差异与离线核对合同见
   [`redacted-diff-report.md`](../../../deploy/launchd/production-review-20261014/redacted-diff-report.md)。
   离线 `tunnel doctor -exec=false` 不开 store/服务；它为 A 渲染假想 args 不表示 A 启用
   Tunnel，不能当实际 ready 或首次无 Tunnel 启动的证据。

#### B 三态与 quarantine 命令摘录（仅批准窗口；本轮未运行）

必须先把清单内所有自动入口闭环，不仅下面唯一常见路径；禁止输出完整 launchctl/plist。
原 loaded/running/PID 与 override 分别记录，override=true 不意味着当前一定没进程。

```sh
FILES_LABEL=io.github.edynasty.codebridged.native-files
FILES_PLIST="$HOME/Library/LaunchAgents/$FILES_LABEL.plist"
export DOMAIN FILES_LABEL
# 只在内存解析，证据仅输出该label的三态；原值保存到批准原态清单
python3 - <<'PY'
import os, re, subprocess
r = subprocess.run(['launchctl', 'print-disabled', os.environ['DOMAIN']], capture_output=True, text=True, check=True)
label = re.escape(os.environ['FILES_LABEL'])
m = re.search(r'"' + label + r'"\s*=>\s*(true|false|enabled|disabled)', r.stdout)
print('absent' if m is None else {'enabled':'false','disabled':'true'}.get(m[1], m[1]))
PY
: "${FILES_OVERRIDE:?set to recorded absent/false/true}" "${B_SNAP:?restricted same-volume directory}"
case "$FILES_OVERRIDE" in
  absent) ;; # 不enable/disable，靠所有自动入口quarantine持久停止
  false|true) launchctl disable "$DOMAIN/$FILES_LABEL" ;;
  *) echo 'STOP: invalid original override'; exit 1 ;;
esac
mkdir -m 700 "$B_SNAP"
stat -f '%u:%g %Lp' "$FILES_PLIST" # 只记录owner/mode，不输出配置正文或hash
mv "$FILES_PLIST" "$B_SNAP/installed.plist"
# 对其他已核实匹配入口逐项quarantine；已运行时按既有lifecycle stop先revoke再bootout
# 验证原PID/child退出、句柄释放后制作Files v6一致冷快照，才安装B候选/bootstrap主job
# B/C回滚：先停接管主与child并恢复旧Files三件套/config/binary，之后再执行下列分支
mv "$B_SNAP/installed.plist" "$FILES_PLIST"
case "$FILES_OVERRIDE" in
  absent) ;; # 禁止enable伪装成absent
  false) launchctl enable "$DOMAIN/$FILES_LABEL" ;;
  true) launchctl disable "$DOMAIN/$FILES_LABEL" ;;
esac
# 重跑上面三态只读命令，核对原path/bytes（内存比较）/mode/owner
# 仅原loaded=true且running=true、原状态允许启动时bootstrap原plist；否则保持原态
```

**窗口停止条件：** active 会话/状态不明、入口排重或冷快照不全、PID/句柄未释放、
自动复活、签名/路径/health PID/TCC/schema/recovery/关联文件不符、任意安装错误、
双客户端、ready=false/discovery/catalog/MCP probe 失败、旧 Schema/Held/限流/新工具
缺失、UI-only 误暴露或真实调用失败。按 §6 完整 B/C→必要 A 恢复，不退役旧主 Tunnel。


### Schema 刷新必须形成证据

`buildMCPServers` 每个 daemon 启动构建一次 registry；替换磁盘 binary 或修改插件
version 不能刷新运行 daemon/平台缓存。本轮保持四个 Native Files Schema，不需要
重命名兼容 alias，新增工具靠真实刷新发现。

- 先本机 initialize/tools/list；再核对 Tunnel 详细控制面/MCP probe，而非只看 ready。
- 先核实**现有注册项的实际类型与绑定**，不要把仓库 `.app.json` 当成当前账户的
  Native Files connection 映射。直接 custom MCP connection 用 **Refresh**，确认新
  metadata 后开新对话；已发布插件用现有 MCPs → Issues → **Rescan** 检查 Live / Held
  update，平台也有每日扫描。服务重启不保证平台缓存已刷新。
- **Scan Tools** 是当前官方 draft MCP-imported skills snapshot 的导入/更新步骤，
  不是所有现有 connector 通用的 Schema 刷新按钮。本仓库仍是 packaged `./skills`，
  未新增 SEP-2640 skills server；技能/包元数据变更须按实际支持的同名插件更新流程处理。
- 当前 public submission 不接受含 `apps/.app.json` 的 ZIP；不要把本仓库现有私有/手工
  包直接当公开目录可提交产物。MCP URL 变更需走平台支持流程，不盲目重新创建 app。
- Refresh / Rescan / Scan Tools / ZIP 更新以及现有 Tunnel 交接均未在真实账户执行。
  平台限流、Held update、旧 Schema、新工具缺失或 UI-only 暴露给模型：停止发布，
  保留旧 Native Files binding。离线 registry fingerprint 不等于远程已发现。

官方依据：[Connect from ChatGPT](https://developers.openai.com/plugins/deploy/connect-chatgpt#refresh-metadata)、
[Plan for updates](https://developers.openai.com/plugins/build/mcp-server#plan-for-updates)、
[Submission / Rescan](https://developers.openai.com/plugins/deploy/submission#scan-your-latest-changes)。
2026-10-14 只读核对与隔离发布证据见 §10；真实账户 UI、绑定与调用仍待批准验证。

## 6. 回滚方案（未执行）

- **A 完整恢复（任何安装/配置/验证错误均适用）：** 冻结入口保持，bootout 候选或
  Installer 自动恢复的 job，确认 daemon/所有 Tunnel child 全退出、关联句柄释放；
  保留新 v6 DB/WAL/SHM/audit/profile/config 的受限事故副本，不丢新审计。将新 DB 三件
  套与新 profile/artifact 目录移到隔离目录，再按同一冷快照恢复原 v3 三件套（原 absent
  sidecar 必须保持 absent）、所有 profile/artifact、原 signed binary/App、plist/config/
  操作员 overrides/path/mode/owner。不能只恢复 DB 或只恢复 Installer 的 binary/plist。
  **不恢复 run socket/per-launch bearer，不复制 key/token**；由原服务按原受限 credential
  reference 生成新运行资源。按 data root 整目录覆盖不属于本手册的恢复路径。
  **旧 v3 binary 绝不能打开 v6 DB，禁止隐式 downgrade。** 恢复前只读检查快照 schema=3/
  integrity/FK；恢复后先字节/非敏感 SHA/关联清单核对，再恢复原 loaded/running/disabled
  状态。原 absent 不写 override，false 用 enable，true 用 disable；未 loaded 不
  bootstrap，loaded 但未 running 必须仍无 PID（RunAtLoad/KeepAlive 会启动则 STOP，
  不靠 kickstart/改 override 伪装）。原 running 才按原 plist/启动路径启动并核验 PPID/
  exe/签名、health PID、schema=3 与关联文件。Native Files 原 job/Tunnel/grant 必须仍
  与 A 前一致。恢复原主 Tunnel 只属于明确批准的 A 回滚，不属于成功 A-exit。
- **B/C 完整恢复：** 先本机 revoke 新主两 class（不可达不记 revoke 成功，进程退出后
  内存 grant 清空），bootout 新主及接管 child，验证所有 PID/job/句柄退出；之后才能
  恢复旧 Files Only，禁止双客户端并发。B 前须另做独立 v6 audit DB/WAL/SHM、config/
  binary、全部 installed 启动入口与 loaded/running/override 冷快照；保存刚停旧入口的
  一致审计状态，不能拿旧历史 backup 覆盖。恢复原配置、签名 binary、独立 DB 三件套、
  原 argv/path/mode/owner，并将每份 quarantined plist byte-exact 还原原路径。false 用
  `launchctl enable` 后验证 false；true 用 disable 后验证 true；absent 从未写 override，
  验证仍 absent，`enable` 不是删除 override。原未 loaded 不 bootstrap，原 loaded/
  未 running 不擅自起进程；尤其原 true 不为“恢复可用”而开启。原 loaded/running
  组合无法原样恢复即 STOP/报告未恢复，不能临时改 disabled 状态掩盖。
- 原运行且可启用的旧 Files job 才 bootstrap 原 plist/原 argv，核验 PPID/exe/签名/
  schema=6/health 与原 Native Files ID 单客户端。统一主先恢复 **A-exit 无 Tunnel**
  配置/状态，不在 B 回滚重启原主 Tunnel；若 A-exit 也不可用或用户要求原始主服务，
  再完整回滚 A。待全部状态验收完成才解除入口冻结。`lifecycle.py rollback` 是卸载，
  **不得冒充 A/B 迁移恢复**；`stop` 的 bootout 也不是持久停用。
- Files Only 重启 grant 默认 false，旧内存授权无法恢复，必须用户重新本机确认；平台
  按实际注册类型刷新回原五工具 Schema/包版本/绑定并真实 health/read 验证才称远程
  恢复。本机 health、单客户端、原态三态、文件关联及远程调用必须分别记证据；远程
  未成功或原运行状态未恢复则明确 BLOCKED，不宣称完整回滚成功。
- DB rollback 不撤回已经写到用户文件的 edit；依据独立文件 backup/当前 digest 做
  经用户授权的补偿，不 blind retry，不丢弃新 audit。

### 隔离持久停用/回滚验收（P1 整改已执行）

`deploy/native-files/handoff_fixture.py` 用唯一临时 LaunchAgent、真实私有
files-only → 主 daemon 与同一个独占 `offline-fixture-*` ID，模拟无网络 Tunnel
child；覆盖 absent/false/true、真实 disable/print-disabled/bootout/bootstrap、
quarantine、旧 daemon/child 全退出、新主停止后恢复旧路径/bytes/mode/owner/override，
child 的共享 PID ledger 检测交叠。true 原态不启动旧服务；absent 不写 override。
没有执行真实 logout/reboot、控制面 Tunnel 或 ChatGPT 验收；本地启动拒绝与持久
配置检查不冒充实际登录重启观察。fixture 不调用生产路径、ID、grants 或 App。

```sh
ROOT=$(mktemp -d /private/tmp/codebridge-handoff-build-XXXXXX)
go build -o "$ROOT/codebridged" ./cmd/codebridged
codesign --force --sign "$EXISTING_SIGNING_IDENTITY" --identifier com.codebridge.daemon --options runtime "$ROOT/codebridged"
codesign --verify --strict "$ROOT/codebridged"
python3 deploy/native-files/handoff_fixture.py --binary "$ROOT/codebridged" --evidence "$ROOT/handoff.json"
# 实测 exit=0；absent/false/true 原态恢复、无 child 交叠、私有资源回收 PASS。
# 完整结果见 phase3-unified-daemon-p1.json；不证明真实 login/reboot/control-plane。
```

fixture 删除其临时 plist/job/data；false/true 的唯一测试 Label override 原态保留，
JSON 列出这些 Label，不执行全域 reset 或直接编辑 launchd override store。初次解析
未识别本机 `enabled/disabled` 表示而失败，已兼容 true/false 与该表示并重跑通过；
初次私有 failure root 已确认 child 全退出后删除，其唯一 enabled override 同样保留。
`lifecycle.py stop` 先 revoke 两 class，仅 bootout，不持久停用；其 `rollback` 是
独立安装的卸载（删除匹配 plist、保留 data），**不是 B 的迁移回滚**，不得代替上面
持久停用/快照恢复步骤。本修复不改变该脚本已有 stop/rollback 行为。

## 7. 不变范围

两个生产 daemon、两个 Tunnel、已授 Native Files grant 未改。未改 PVE、Sub2API、
OMP 全局设置/模型/代理，未开发多机器/Gateway/Fleet、P20 或 WebRTC。前轮工程收敛未修改
App/build 脚本、未捕获画面/注入输入；后续 §9 的独立签名验收按用户逐次明确授权，仅在
私有候选上执行观察与限定 mouseMoved，并修复签名构建 provenance、App Runtime 调用路径
及 lease reporting。全程未修改生产 App/daemon/Tunnel/grant、受管 Chromium、Keychain/TCC，
未 push；本地提交不等于发布。

## 8. CONDITIONAL PASS 后两个 P1 整改（基线 `7fa06b4`）

完整本轮证据单独保存为 `phase3-unified-daemon-p1.json`，上文旧结果仍是前轮历史证据。

### Computer ownership：关闭

- `mcpcomputertools.go` 的 status/stop/observe/action 将真实 ingress CallerClass 传入
  broker；`OwnedComputerSession` 从既有 SQLite child → parent Session 验证 caller class，
  foreign/未知身份统一返回 `permission_denied/session_not_owned`，不泄露记录存在性。
  校验先于受保护输出、审批 grant 消耗、control/acquire、Host IPC 和 durable 副作用。
- 不以 parent/child 状态冒充身份：suspended/terminal child、archived parent 的 owner
  status/stop 保留，stop 无 App/grant 仍可清理且不新增审批。observe/action 原有 terminal、
  签名 App、TCC、frame、controller、lease、engine per-event 检查不放宽。
- `computer_start` 另在审批/创建前核对既有 open-only `OwnedSession`，防止 foreign
  parent 创建 child。Browser 的 OwnedSession/open-only/delegate lease 契约未改变。
- `PutSession` 固定 caller_class、`PutComputerSession` 固定 parent SessionID；合法
  lifecycle/context/controller/ordered-list 更新保留。身份变更在 SQL upsert 内拒绝，
  防止 ownership check/use 之间换 owner；不跨 Host IPC 持有 SQLite 事务。
- `computerownership_test.go` 用真实 Unix MCP + SQLite，双向四操作验证完整记录/journal
  不变；私有 Host IPC engine fixture 证明 foreign 零 engine 请求、owner 正向
  observe/control/action/stop，并覆盖 archived/suspended/terminal 与 in-flight parent
  archival/身份变更拒绝。该 fixture 不是签名生产 App 或真实 OS capture/input 验收。

### 本轮实际验证

| 检查 | 结果 |
| --- | --- |
| Computer ownership/start/broker、Browser legacy/delegate、Native Files 定向回归 | PASS，daemon 3.177s |
| `go test ./...` | PASS，22 包通过，14 包无测试；daemon 21.966s |
| `go test -race ./internal/daemon/ ./internal/runtime/` | PASS，134.518s / 39.865s |
| `go vet ./...`、`go build ./...`、`git diff --check` | PASS |
| 签名私有 launchd `unified-smoke` | PASS，19 项；双向 foreign 四操作不改 SQLite、owner status/stop/terminal status；TCC 三项 false |
| Native Files 四工具与 Files Only Schema、权限、正文 oracle、revoke/restart | PASS，复用上述真实进程 smoke；无生产授权变更 |
| LaunchAgent 三态持久停用/回滚 | PASS，真实私有 files-only → run、无网络模拟 child，任意时刻同 fixture ID 无交叠 |
| 专用 Chromium strict/deep/identifier/Team 静态校验 | PASS |
| 额外真实 Chromium GrantedLoad / RedirectChain fixture | FAIL：两者 `NewPage: browser: attach wait: context deadline exceeded`；正向 runtime 未证实 |

Chromium fixture 使用私有 wrapper 增加 `--use-mock-keychain --password-store=basic`，
隔离 profile/loopback 页面，不请求真实 credentials；未改浏览器签名或生产配置。
此超时不归因于本轮 P1，也不绕过既有 Browser release gate。Browser caller-class 的
legacy/delegate 回归与统一进程拒绝边界已通过，但不冒充其真实正向运行验收。
签名 App 的隔离正向门槛已由 §9 关闭；生产安装/迁移/回滚维护窗口、真实登录重启
观察、Tunnel 控制面/ChatGPT 既有 app 刷新及远程调用仍须独立批准/证明；P20、WebRTC
原 blocker 不变。

## 9. 签名 App ↔ 统一 Daemon 正向集成验收

最终签名候选 App SHA-256 为
`c3fbab4112d09b23ae6efa432fab775bde0bdaf8ffbe23084bb7202b45da94e6`，外置 daemon
SHA-256 为 `8530025d611259350f57f94781b654001fcd173705e9a47a8bad69b70faabd01`；两者均为
Team `HXAV5ALQQG`、hardened runtime，daemon payload 与实际运行外置副本字节一致。
私有 HOME/data/run/DB/socket、`-tunnel=false` 下完成：签名双向身份校验和 reporting
连接/EOF/reconnect；App-only `runtime.health` 与 `runtime.command` 正向及 diagnostics/harness
`role_forbidden`；真实 SCK frame、controller epoch、一次经明确授权的 `mouseMoved`、立即
re-observe 精确 cursor oracle、stop；lease 过期 suspension；双向 caller ownership 拒绝且
SQLite/Journal/host report 不变。两个生产 daemon/Tunnel PID 全程保持运行。

验收发现并修复三项：SwiftPM 跨 worktree stale build metadata、缺少可执行的 signed-App
Runtime command 路径，以及 lease 过期未上报 durable suspension（同时把 reason-bearing
`-32603 not_active` 从 `unavailable` 修正为 `invalid_state`）。最终 Go 全量、race、vet、build、
Swift 66 tests、签名 build/strict verify 与真实最终 SHA smoke 均通过。完整逐项证据、失败前后
状态和未覆盖边界见
[`phase3-signed-app-unified-daemon-20261014.json`](phase3-signed-app-unified-daemon-20261014.json)。

结论：**已满足进入隔离统一 Tunnel 发布演练的本机前置条件，但不满足生产切换条件。**
演练仍须单独批准，并关闭已安装 App/daemon 更新回滚、旧 Native Files Tunnel 持久停用且
零重叠、现有 ChatGPT app Scan Tools/Schema 刷新与远程调用等 exit gate。Chromium attach
正向仍是独立 blocker；不得把 Browser 标为可用，也不得借本结论提前生产切换。

## 10. 生产发布前隔离演练与两个实际缺陷修复

本轮已获授权的隔离演练（不等于生产批准）完成签名 CLI 安全边界、Installer 更新/
失败恢复、生产 v3 一致副本的 v6 migration/正常 startup recovery/恢复旧 v3、关联
profile/config/plist/binary 核对与既有无网络 handoff fixture。

签名 CLI 可由同 UID launcher 调用三个 setup 命令；现有 Runtime 合同仅要求签名
App/capability/live peer，没有针对这些命令的 UI 手势要求。审批/credential 的显式
手势合同不变，无权限 bypass 被证明，不扩大 Runtime 设计。

真实演练修复：Installer 不再凭瞬时 PID 返回成功，改为 bounded signed Host IPC
health；迁移出的 legacy `bws_` ephemeral profile 可以完成 durable retirement，
不能新建或变 ready。实际 before/after、验证及完整上线授权/停止/恢复步骤见
[生产发布前隔离演练](phase3-release-rehearsal.md) 与
[机器证据](phase3-release-rehearsal-20261014.json)。

生产切换仍 BLOCKED：正式 timestamped release artifact、维护窗口一致快照/安装/
配置恢复、真实既有 ID 单客户端交接、平台 Refresh/Rescan 与远程调用未执行。
当前主 Tunnel ready=false 是已观察到的 OAuth JSON discovery/catalog 失败，当前
control-plane polling 正常；不得复用历史 no-proxy 超时作为当前诊断。Browser 正向
attach 等历史 gate 原样保留，不以隔离工程结果宣称相关能力已发布。

