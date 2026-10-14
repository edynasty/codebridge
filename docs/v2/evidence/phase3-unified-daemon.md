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

1. 签名 App ↔ 候选外部 `com.codebridge.daemon` 的真实 handshake、App-only
   runtime.health/runtime.command、Computer reporting/capture/input 与授权 fail-closed
   正向验收。本轮不改变生产 App/socket/LaunchAgent 来取得此证据。
2. 已冻结 Browser 的真实 qualified-browser 正向路径。历史 P20/JIT/Keychain prompt
   gate 被用户停止，未重开；真实观察/动作及及时可确认 prompt closure 尚未验证。
   不能把 legacy-ID negative 或 fake-engine regression 说成实际浏览器 PASS。
3. 真实 ChatGPT 账户中现有 Native Files app/connector 技术 ID、Tunnel 关联、工具刷新、
   新 Schema 字段、UI-only 可调用隔离，以及 health/read/edit/read 对话证据。
   relay 报错“extension never connected”，未安装/修改 OMP 全局设置，也未自动重复
   用户已报告被限流的 app 创建动作。ZIP fixture 不代表真实 app ID。
4. 主 v3 → v6 的维护窗口、domain recovery 影响、已安装 App 签名校验/安装流程及
   关联 profile/artifact/config 的一致 backup/rollback 演练，需单独生产批准。
5. 原有 P20/browser_executor、生产 Browser credential/OS prompt release、WebRTC
   host/network 等 blocker 原样保留。它们不阻碍本轮 offline 工程收敛，但不能因
   一个统一 registry 就标记已实现或已发布。

## 5. 最小逐步发布路径（未执行，须另行批准）

不建新 Tunnel，不建第二插件，不把 Native Files signing ID 冒充主 daemon。既有
Swift `DaemonInstaller`/HostIPCClient 期待 `com.codebridge.daemon`，Native Files
identifier 不满足该信任合同。保留原主 daemon 的稳定外部安装路径、identifier 与
Team；利用现有 Native Files Tunnel/app 的 identity 作最终 ingress。

### A. 先验证新主 Daemon，Native Files 原服务继续不动

1. 离线构建/签名主候选，使用既有 DaemonPayload/DaemonInstaller 的校验、staging、
   原子安装/回滚路径。正式候选须重新记录 SHA/版本并接受现存 App 信任检查；
   此次 temp binary 不是已安装发布件。
2. 另行批准主服务维护窗口。确认 active Run/browser/ComputerSession 与恢复影响，
   停主服务及其旧 Tunnel，制作一致的 v3 DB/WAL、profile/artifact/config/LaunchAgent/
   binary 快照。不能只裸拷贝正在 WAL 模式的 `.db`。
3. 只升级主服务；其旧 Tunnel 配置可暂时保持，或在已批准范围内暂禁 Tunnel 先做
   本机验证。Native Files daemon/Tunnel/内存 grant 仍 untouched。新主启动既有 v3→v6
   migration/recovery；禁止合并两个 runtime DB、拷贝 approval/grant/token/Keychain
   记录或把旧 BrowserSession ID 升格为新身份。
4. 验证新主 UDS registry fingerprint、默认文件 grant false、signed App handshake、
   TCC guard、Browser/Computer/Runtime 能力与拒绝边界。App 不连、Schema 错、恢复
   异常或 signed boundary 未证明则回滚 A，不动仍工作的 Native Files。

### B. 再交接既有 Native Files Tunnel 与同一个插件

5. 在独立批准的维护窗口保存两服务/两个 Tunnel 的精确配置与 connector/package
   绑定。明确告知用户：**停止/重启 Native Files 会清除当前 remote_ai 内存 grant**；
   没有安全的无中断 grant 转移，也不把同意过去授权视为未来自动 regrant。
6. 先受控停止 Native Files（其既有 lifecycle stop 会 revoke 两 class），等旧 Tunnel
   child 与 bearer/socket 清理完成；再重启新主，让其唯一 TunnelSupervisor 使用
   **既有 Native Files Tunnel ID/credential reference** 及已验证的出站 proxy route。
   同一 Tunnel ID 不同时由两个客户端监管；不要把原主旧 Tunnel 改名/新建来绕开。
   保留停用的 Files Only 配置/binary/v6 audit DB，仅作为回滚，不再另跑第二 authority。
7. 保持主 daemon 稳定 Host IPC signing identity、主 data/run；Tunnel 的 MCP target
   指向主 mcp.sock，并使用主新的 per-launch bearer。credentials 保持受限 reference，
   不迁移旧 bearer、复制 grant、修改 TCC 或授权插件全局权限。
8. 按下节刷新现有注册 app/插件，未授权 read 拒绝后，由用户在主 files-control.sock
   **亲自重新授权** remote_ai；做无敏感文件 read→edit→read + 本机 oracle，验证
   local class 与 Browser/Computer/Project/Agent 权限不继承。保留撤销操作可用。
9. 真实 Schema/调用/签名 App 验收通过后，才单独批准退役旧主 Tunnel 及停用 Files
   Only LaunchAgent；保留受限历史 audit/config，避免 launchd 下次登录复活第二服务。
   不提前删除当前生产入口，不把 P20/WebRTC 等未完成能力编进本次 cutover acceptance。

### Schema 刷新必须形成证据

`buildMCPServers` 每个 daemon 启动构建一次 registry；替换磁盘 binary 或修改插件
version 不能刷新运行 daemon/平台缓存。本轮保持四个 Native Files Schema，不需要
重命名兼容 alias，新增工具靠真实刷新发现。

- 先本机 initialize/tools/list；再核对 Tunnel 详细控制面/MCP probe，而非只看 ready。
- 使用 ChatGPT developer mode 对**现有 custom MCP connection** 的 refresh/update。
  若采用当前插件 draft submission，更新 MCP snapshot 要执行平台 **Scan Tools**；
  本包仍是已有 packaged skills 模式，未新增 SEP-2640 skills server。
- 重新加载同名候选 v2 插件并开新对话，检查新工具名/字段、UI-only metadata 的实际
  host enforcement，保留真实工具调用证据。没有已确认刷新入口时，不盲目反复创建
  app；在现有注册配置下由用户确认可用更新/重连流程。
- 平台仍限流、缓存旧 Schema、缺新工具或 UI-only 暴露给模型：停止发布，保留旧
  Native Files binding，不能声称 registry fingerprint 等于远程已发现。

官方依据：[Build an MCP server — Plan for updates](https://developers.openai.com/plugins/build/mcp-server#plan-for-updates)
要求 metadata 改变后 refresh custom MCP connection 并重跑评估；同页说明 **Scan Tools**
导入 snapshot。不是“重启 Tunnel 即强制清空 ChatGPT 缓存”的保证。

## 6. 回滚方案（未执行）

- **A 失败：** 停候选主服务，保留新 v6 DB/audit 作受限事故快照；恢复原已签名 binary、
  原配置及切换前一致 **v3** DB/关联文件快照，隔离新 `.db/-wal/-shm`，再启动原主。
  旧 v3 binary 不能指向新 v6；不依赖 downgrade。Native Files 全程未动，无需重新授权。
- **B 失败：** 先本机撤销新主 Native Files grant，再停止新主及新接管的 Tunnel child，
  恢复 Files Only 原配置/原签名 binary/原独立 v6 audit DB，启动既有 Native Files
  Tunnel；确保同 ID 无双客户端。主服务可保留已验证候选配回原主 Tunnel，或按 A
  恢复原 v3；根据预存精确配置执行，不创造新的 endpoint/凭证。
- 重启的 Files Only grant 默认关闭，用户需要重新本机确认；**回滚也无法恢复旧内存
  grant**。插件/connector 刷新回五工具 Schema、旧包版本与绑定，真实 health/read
  验证远程恢复。仅本机 health PASS 不足以宣称 ChatGPT 已恢复。
- DB rollback 不撤回已经写到用户文件的 edit；依据独立文件 backup/当前 digest 做
  经用户授权的补偿，不 blind retry，不丢弃新 audit。

## 7. 不变范围

两个生产 daemon、两个 Tunnel、已授 Native Files grant 未改。未改 PVE、Sub2API、
OMP 全局设置/模型/代理，未开发多机器/Gateway/Fleet、P20 或 WebRTC。未修改
`desktop/macos/Building/build-app.sh` 或 AppIcon；未连接生产 App，未捕获画面/注入
输入、未启动受管 Chromium、未写 Keychain/TCC、未 push。所有变更仅本地候选源码、
可复现验收、插件包说明和证据；本地提交不等于发布。
