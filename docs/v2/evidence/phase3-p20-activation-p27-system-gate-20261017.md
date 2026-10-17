# P20 activation 候选与 P27 system gate（2026-10-17）

## 裁决

- **P20 代码发布：READY。** 精确源码 `b6a78d5fc919ba4dcfb50778da5a354a6bdb8d10`；本机 Apple Development 正式候选 `desktop/macos/build/production-release-activation-b6a78d5-20261017/`；manifest SHA-256 `6add45a55b2a0319846ebe70ddd150dd02b97b3b6408adf0decd823bcd8f5ffb`。
- **P20 角色启用：NOT READY / 未授权。** 候选保持 default-disabled；真实生产 `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e` 仍未提供 `-agent-browser-shim`，没有 active Run、pending approval 或 active Grant。
- **P27 memory/external lifecycle：PASS。P27 real Keychain：OPEN / BLOCKED_EXTERNAL。** acceptance-only harness 已完成；当前缺两个不同 Team 的 Developer ID Application 私钥及真实隔离 Keychain 操作授权。byte-exact 正式 `cmd/codebridged` 的读值 Oracle 仍独立 OPEN。

本轮没有生产部署、Grant/Policy/Keychain/Files/Docker/Tunnel 变更，没有 Provider、Browser、Computer、Agent 执行，也没有 push。

## 产品修复

`8a5ced2` 修复 Session archive 的真实生命周期缺口：

1. Session 关闭事务继续原子提交 Session 状态、exact session-scope browse Grant tombstone、Journal 与所有相关 queued/running `browser_executor` Run 的 cancel request。
2. 事务只记录受影响 Run ID；成功 commit 后、SQLite transaction 外调用唯一 RunManager owner 的幂等 `Cancel`，等待 Provider、callback workspace 与 Browser lease 释放。
3. drainage 失败返回 `runtime.ErrPostCommitCleanup`，明确表示“durable commit 已发生、cleanup 未确认”，调用者不能误判为回滚。
4. handler 在 `NewAgentRuntime` 注册，在 adapter Close 前解除；事务查询按 Run ID 稳定排序。

回归覆盖 archive 后不再等待 callback、post-commit cleanup error 不回卷 tombstone/cancel/audit、reopen 不复活旧 authority。独立安全复审的原发现正是“只持久 cancel、物理资源需下一 callback 才 drain”；修复后复审 PASS。兼容复审确认 schema6、默认关闭、原 B、Host IPC 加法变更与旧数据兼容。

## 精确候选身份

| 制品 | SHA-256 | CDHash | Identifier | Team | secure timestamp |
|---|---|---|---|---|---|
| App executable | `3a8095a109f490cfa0c526c471a3cd2b3c54fad3afbca3a8148da8a8e908e9a5` | `f8fc9e980d8ee32d5f066d492dd31607bf682bea` | `com.codebridge.app` | `HXAV5ALQQG` | 2026-10-17 15:18:25 +08 |
| Probe | `d34d4b60902c81bf5c8270956b337ff63769303b68cc7745f915dba1b0b01554` | `5d9b9db5d2b178f358e720447184431c81d10e91` | `com.codebridge.probe` | `HXAV5ALQQG` | 2026-10-17 15:18:24 +08 |
| Daemon payload / external | `d3eb68df95d5c855df367a359d0688c3b72c558f909b31061f5806fcc6a15e8d` | `b50ee1bf27300c2e2f34146e4d8c712deb96f376` | `com.codebridge.daemon` | `HXAV5ALQQG` | 2026-10-17 15:18:25 +08 |

App/Probe/Daemon 均通过 Apple anchor、Team、Identifier、strict/deep（适用处）和 hardened runtime 校验。payload 与 external daemon 字节完全相同。Daemon `go version -m` 为 Go 1.26.9，CGO enabled；App build number 与 Daemon version 均为完整源码 SHA。源码 archive SHA-256 为 `8cc51353522cff3520615ae7d6b7345ca5043c4a5c417bcfb0b9ae38d07f95ed`。

## 实际隔离验收

### P20 Core / UI / IPC

- `make ci`：PASS。
- `make test-race`：PASS。
- `swift test --package-path desktop/macos`：50 tests、0 failure。
- P27 tagged Go gate 与 race：PASS。
- 精确当前源码的 signed AppKit driver + signed Daemon test 通过真实双向签名 Host IPC，实际调用 `browser_grants_status` / `browser_grant_revoke`、Cancel、Revoke；durable Grant/Run/Journal 与 callback cleanup Oracle PASS，3.62s。使用 memory SecretStore 和受控 Provider/Browser seam；没有真实 Browser、Provider 或 Keychain。

### schema6 upgrade / rollback

真实签名 `09c39ea2` → `b6a78d5` → `09c39ea2` 依次打开同一隔离 schema6 DB：

- 每阶段只有一个进程，`tunnel=false`，无 `-agent-browser-shim`。
- integrity `ok`，foreign keys 0；3 Sessions、1 Project、Runs/Grants/Approvals 0 全程保留。
- 原 12 条 Journal 逐字段前缀不变；三次启动只追加三条预期 `computer.state.recovered`。
- 新 Daemon 报告完整版本 `b6a78d5fc919ba4dcfb50778da5a354a6bdb8d10`；旧版回开成功。
- 该结论只覆盖 role-off / zero-authority rollback。未来一旦启用角色，必须先冻结 admission、Cancel/drain、精确退休 authority、确认 cleanup、恢复 off 配置，再判断是否能换旧二进制。

直接从 Agent 进程树启动的隔离 Daemon 继承该进程树的 AX/Input attribution，Computer guard 正确进入 degraded/fail-closed；因此这组 DB 测试不作为 TCC 证据。真正 signed-App/IPC 控制证据来自独立 launchd acceptance job，job 与短路径私有 root 已清理。

## P27 system qualification

`b6a78d5` 中的 acceptance-only harness 增加：

- owner 与 foreign helper 的两个不同 Team Developer ID 硬门；同 Team 不可替代 ACL 负例。
- 当前 file-Keychain 模型的 entitlement gate：拒绝 App Sandbox、`keychain-access-groups`、application groups。
- owner marker 封存 daemon/helper SHA-256、CDHash、designated requirement 和 Team；Daemon/Helper 在接触 DB/Keychain 前复核自身。
- `--cleanup-owned-root` 只接受 canonical `/private/tmp/cbp27-system.*` 私有 owned root；逐 slot 独立验证 owner/ledger/plist/签名制品并尽力清理，任一未知保留 root，不宣称 CLOSED。
- 真实 external Daemon、LaunchAgent restart、A/B namespace、窄 matched boolean Oracle、ledger 与 cleanup 的 memory backend 接线 PASS；`persistence_proof=false`，不冒充 Keychain。

本机实际 preflight 仅观察到 Apple Development `HXAV5ALQQG`，对 keychain 模式在创建 run data/item 前 STOP，exit 78。未执行真实 Keychain add/update/read/delete、不同 Team ACL、no-prompt 或失败恢复；无 item 可清。要关闭 P27 还需：

1. owner Developer ID Application 证书及私钥；
2. 另一个 Team 的 Developer ID Application 证书及私钥；
3. 一次合并授权的 isolated login-Keychain Q0–Q7；出现 prompt 不点击，直接 FAIL；
4. 对 byte-exact 正式 `cmd/codebridged` + secure timestamp 制品取得受控读值 Oracle。当前 acceptance-only `cmd/p27qualification` 结果不能替代该门。

## 生产只读核验

核验时生产状态：

- Daemon PID 30914，version `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`，health `ok`；Tunnel PID 30930，running，restarts 0；Runtime Only PID 31260。
- schema6、integrity `ok`、FK 0、active Runs 0、pending approvals 0、active Grants 0；6 Sessions、2 Projects、Journal pos 275。
- 原 B plist SHA-256 `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068` 精确匹配；没有 `-agent-browser-shim`。
- 已安装 Daemon SHA-256 `3b905cb92e9bfa3550b532ebee3fd715ec89b33e05603a85e652d7a7a3b89499`、严格签名有效。

本轮只读检查没有读取 raw `launchctl print`、环境变量或凭证正文。

## 发布与恢复边界

下一次 P20 只能作为**匹配 App/Probe/Daemon 的 code-only default-disabled 更新**：保留原 B、schema6、Tunnel identity、共享凭证和所有业务数据，不添加 activation flags。发布前再次要求 active Runs/Pending/active Grants 均为 0。失败时只在 role-off/zero-authority 前提下使用当前 schema6 DB 回退 `09c39ea2`；不得恢复旧 DB。

角色启用必须是后续独立批准：精确配置 diff、Browser 制品、单 Session/Project/site、真人产生的 exact Grants、单 Run 限额、authority 退休和 emergency-off 必须同时绑定。代码发布不授予权限。

## 证据位置

受限目录（0700）：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-activation-gate-20261017-b6a78d5/`

核心记录：`build-receipt.json`、`signed-artifact-identities.json`、`candidate-receipt.json`、`isolated-upgrade-rollback.json`、`signed-controls-summary.json`、`production-readonly.json`。候选目录中的 `manifest.json` 是发布身份的唯一清单；C-widget、Jenkins账户侧轮换、P26系统prompt/TCC与真人观察继续独立 OPEN/BLOCKED。
