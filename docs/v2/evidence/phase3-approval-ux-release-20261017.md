# 审批UX正式候选与受控代码更新（2026-10-17）

状态：**候选构建/回滚验证 PASS；受控代码更新已获用户书面授权（§8，仅代码，权限状态保持）；本文档记录完整链条。**

## 候选身份

- 源码提交：`410d57236aa18f713e69eb31de8444bc0e147f02`（20138bf 审批UX实现 + 410d572 Session档对齐与继续执行回归）。
- 构建：`git archive` 精确提交 → `make build-daemon VERSION=<sha>` → `Building/build-app.sh --daemon ... --build-number <sha>`。App build number 与 `codebridged version` 均为完整提交 SHA。
- 目录：`desktop/macos/build/production-release-approval-410d572-20261017/`；manifest SHA-256 `b3df81e07764fd4c2942be07e23877d66ac86a823a1ddd55d3ccdbdaa095b826`。
- 外部 Daemon 与 bundle 内 payload 字节一致；Apple Development、Team `HXAV5ALQQG`、hardened runtime、secure timestamp、strict/deep 验证通过。不是 Developer ID/notarized 公共发行。

| 发行物 | SHA-256 | CDHash |
|---|---|---|
| App 可执行件 | `1dbfa6f46572004271ae19d2c82d34e167f34dfca3c90f12ada882ed1062beb1` | `f637f7a82fc926d0b7534a632239ee42db233016` |
| Probe | `89b845bc86af902e53c34e1efaaaf1247cafd36312e4dc45e125eba30d5c1f30` | `074275247a0771357b359929be721a5f49c9ad11` |
| Daemon/payload | `315df902431cbc86964fe6ffff313643cd43e06d5b350b59f909f1c8bc77bf2f` | `8bd6ddf47e5a370fb80f3d160c259b65fdfdd3d8` |

## 相对 b6a78d5 的产品变化（仅审批UX）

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
