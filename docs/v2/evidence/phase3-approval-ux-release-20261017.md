# 审批UX正式候选与受控代码更新（2026-10-17）

状态：**候选构建/回滚验证 PASS；受控代码更新已获用户书面授权（§8，仅代码，权限状态保持）；本文档记录完整链条。**

- 源码提交：`80f01e8124d88e7f9383d5a49c5bae00403c6fde`（20138bf 审批UX实现 + 410d572 Session档对齐与继续执行回归 + 80f01e8 Widget 首渲染 scope 哨兵修复）。首个 `410d572` 候选因该源码变更被取代，仅保留 manifest 记录、不用于部署。
- 构建：`git archive` 精确提交 → `make build-daemon VERSION=<sha>` → `Building/build-app.sh --daemon ... --build-number <sha>`。App build number 与 `codebridged version` 均为完整提交 SHA。
- 目录：`desktop/macos/build/production-release-approval-80f01e8-20261018/`；manifest SHA-256 `eaa831e367cce15627d12c17e463f12b53a14a67a7b00f250f3fd848d9e885de`。
- 外部 Daemon 与 bundle 内 payload 字节一致；Apple Development、Team `HXAV5ALQQG`、hardened runtime、secure timestamp、strict/deep 验证通过。不是 Developer ID/notarized 公共发行。

| 发行物 | SHA-256 | CDHash |
|---|---|---|
| App 可执行件 | `430dcdf3fe407cd6f49890955856ac6c6e6c7f6b5320d2b791b0059653ab5653` | `3b167f9c395971d128d2f817a0c9d424daa9cc7c` |
| Probe | `8eb0bc0c5001f2cc174d9477c8ea7d5ded0cb7f67a59366dc460e0aa3b1ae726` | `3e9a0bbc0319cee5cf5648b591b0f9d5c42d83df` |
| Daemon/payload | `d8e2d8086d08342bf2f18885a16b379bced15b433806711226a0313053a667e4` | `f83f3cd4fa86f78fd46aec1e36f010d7e37543fb` |

1. `approvalAllowedScopes` 是 scope 唯一权威；`approval_status` 以 local_ui 决定渠道投影。
2. 原生 `canDecide` Session 档与 Core 逐字镜像（410d572 修复：`filesystem.read/write`、`computer.observe` 等默认档动词不再被误隐藏；`browser.browse` 仍要求 exact selector）。
3. 本机 browser_start/browser_navigate/agent_start 决定后同调用原子续行。
4. `ApprovalMonitor` 主动通知（专属签名连接、10 秒读 + notify.post 唤醒、横幅只带 `apr_` ID、断线显式 stale、无 .app bundle 进程优雅降级）。
5. 死代码清理与 Widget scope 渲染（仅 once/session 出按钮——与远程渠道上限一致）。

无 schema 变更、无新 MCP 工具/Host IPC method/服务/信任角色；`approval_decide`/`approvals_pending`/`events_wait` 仍 app-only。

## 工程验证（非缓存）

- `go test ./... -count=1`：22 包通过；`go test -race ./internal/daemon -run 'TestContinue|TestApproval|TestP20LocalAgent' -count=2`：通过（50.9s）。
- `swift test`：IPC/Computer/App 全通过（含新 `ApprovalMonitorTests` 与 Session 档对齐回归）。
- `node --test internal/daemon/approvalwidget.test.cjs`：13/13。
- 继续执行回归（新增 `approval_continue_lifecycle_test.go`）：拒绝/到期/重启三态等待全部 fail-closed 零引擎启动；批准-撤销-续行失败关闭；N 并发续行恰好一次引擎启动一个 browser session；并发决定恰好一个 Grant；批准后会话归档续行失败且不自动新建审批；幂等 agent_start 并发重放共享一次审批、一个 Run、一次 provider 启动。
- 独立审查（reviewer 代理）：20138bf 全 diff 追踪——无权限扩大、并发安全、fail-closed 通知回退、测试诚实性全部核验通过；唯一 P3（死代码）已修复回归。
- 发布复审（reviewer 代理，`20138bf`+`410d572` 全 diff）：**correct，批准受控代码更新**。核验：Swift Session 档无法为服务端禁止的动词启用（客户端仅按服务端 allowed_scopes 门控，伪造响应最多产生被服务端拒绝的按钮，fail-closed）；继续执行回归全部为真实 fail-closed 断言，无同义反复、无侥幸通过；无 schema/新工具/信任变更。其 P3 发现（Widget 首渲染空 allowed_scopes 时静态 once/session 选项残留）已在 `80f01e8` 修复并以 cjs 回归（当前守护进程投影下不可达，服务端亦 fail-closed，纯防御性收口）。

## 隔离升级/回滚（真实二进制同库）

以生产 schema6 库一致备份在 `/tmp/cb-rollout` 驱动真实 old(b6a78d5)→new(410d572)→old 三轮完整启动+MCP initialize+工具面：

- 三轮 `PRAGMA integrity_check` 均 ok，FK 0；pending/live Grant 全程 0。
- Journal 只追加 `computer.state.recovered`（每轮启动的预期事件），无覆盖、无 schema 降级。
- 本地工具面 29 项与基线一致；远程 32 项注册代码未变。
- 旧读者打开新二进制写入后的同一数据库：通过（回滚合同成立）。

## 部署前门禁（全部核验）

- 候选 manifest 与磁盘哈希一致；签名 strict/deep、hardened、secure timestamp。
- 当前生产：Daemon 8668/Tunnel 8673/App 37974（--runtime-only）；active_runs 0、pending 0、live_grants 0、open_sessions 6、browser_sessions 0；DB integrity ok、FK 0、journal head 295。
- B plist 为原 role-off 配置（SHA `f7bcd905…`，无激活 flags）。
- 无未决执行/权限转换（journal 尾部为取消清理与重启恢复事件）。
- 回滚材料：`~/Library/Application Support/CodeBridgeReleaseSnapshots/approval-ux-release-20261017T154611Z/`（0700；一致 DB 备份、旧 App/Probe/Daemon/B、preflight.json 0600）。
- 独立复审：见下（发布时以实际结果替换）。
- 无关源码变更：`21876ed..410d572` 仅审批UX与文档。
