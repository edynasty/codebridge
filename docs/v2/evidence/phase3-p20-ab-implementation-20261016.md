# P20-R A+B 实现与隔离验收（2026-10-16）

状态：**A+B 功能工程验收 PASS；未部署，C/D 未开始**。C-widget 保持 BLOCKED。生产基线仍为 `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，本轮不访问生产控制接口。

依据：[已批准架构](../reviews/2026-10-16-p20-architecture-decision.md)；本轮用户明确授权隔离实现 A+B，不包含真实 Chromium、Keychain、外部 Provider 或生产启用。

## 1. 已实现合同

- 单一 operator-owned `BrowserExecutorPolicy`，默认 disabled。启用必须明确 provider/model/thinking；请求不得覆盖；task/wall ceiling 分别至多 4096 bytes / 120 seconds。ModelPolicy 不授予能力，qualification 保持 `unknown`，不伪造真实运行资格。
- browser_executor 使用 v2 agent Policy selector；旧普通 allow/grant 不提升角色权限，旧/全局 deny 继续优先。MCP `agent_cancel` 保留持久 Run role，避免绕过角色取消规则。
- durable admission 固定原 GrantID、verb/selector/scope/provenance/expiry、operator binding revision、admitted_at/deadline。重放先恢复原记录再比对指纹，不能选新 Grant 或续期。Store 准入事务复核授权，撤销与新准入序列化。
- 每次内部 callback、导航/动作效果边界与 secure-fill 最终边界复核原授权、Session open、Run 状态和原 Browser binding；失效 latch closed。等价 revoke→regrant 不能恢复旧委派。secret.read 仍使用原 local_ui Gate，不扩张 remote_human 权限。
- deadline 从 admission 起包含排队/准备；queued 到期合法转 cancelled / `deadline_before_execution`，running 超时仍 timeout。取消持久化先于停止信号，终态前等待执行、callback、私有 UDS/root 清理；callback 不同步等待自身。
- Daemon recovery 沿用 interrupted，不重放外部动作。普通 Agent 路径保留，未新增 executor、Provider loop、RunManager、Schema 或 MCP 工具。
- 签名 App `runtime.command` 新增严格参数 `model_policy_status`、role-only `run_cancel`、exact pinned non-Once browse grant 的 `browser_delegate_revoke`。要求 live signed RoleApp/CapRuntime、同 UID、统一 Store；不接受 caller_class、路径、selector 或 secret grant。
- Revoke 与 Journal、所有持久 queued/running 受影响 Run 的 cancel 请求同事务；退出事务/操作锁后 drain。重复撤销/取消不重复事件。只读 Inspector 显示有界 fanout、完整 scope、截止时间、有效绑定和终止原因，不返回完整 descriptor 或 bearer。
- Runtime Only Inspector 增加 Delegated Authority、刷新 ModelPolicy、Cancel/Revoke。Revoke 必须明确确认完整 scope/fanout；未知/截断状态禁用。提交前重读，提交完成（含结果不确定）使受影响快照及旧读 ticket 失效，不使用任意 30 秒人机审阅限制。断连/失败不伪装成功。

## 2. 与设计的必要差异

实际 schema6 对 `authority_descriptor` 有 **512 字节 SQLite CHECK**，不是仅有 Go 层限制。初次集成测试真实触发 CHECK，保留原失败日志。未迁移数据库：使用 canonical compact v2 私有编码，512-byte raw / 4096-byte expanded logical 双上限。缩短键、epoch milliseconds、无损 SHA-256 base64url 和 grant tuples；精确 selector 从固定 profile/site 或 credential index 重建。保留全部身份、原 scope/provenance、expiry、顺序，不截断、不压缩、不丢字段。

长 IDs/model/site 或多 credential 合法快照可能超过 512，明确返回 `oversized_descriptor`。第一范围仍为无凭证委派；不是承诺任意四凭证快照都能保存。旧/未知 descriptor 可通过既有 Run 状态观察，但不能执行或用于扩大撤销范围。旧二进制不应接管候选活跃 Run；部署/回滚前必须先 drain，生产发布另批。

默认 disabled 时不再隐式填入历史模型；limits 仍有明确默认值。该变更避免 enabled 配置在未明确选择模型时使用历史源码默认值。

## 3. 执行验证

| 验证 | 实际结果 |
|---|---|
| `make ci` | PASS：非缓存全 Go、vet、build、CLI 构建、pluginpack；真实能力 opt-in 均 unset |
| `make test-race` | PASS：全 Go `-race ./... -count=1`，含准入/撤销、队列、运行超时/取消和普通 Agent |
| `swift test --package-path desktop/macos` | PASS：IPC 94、Computer model 66、AppKit 34；其中 delegation DTO/state 12、native controls 9 |
| 实际签名 AppKit 控件 + live Host IPC | PASS：真实 NSButton Cancel/Revoke、服务端终态、原 grant、唯一 Journal、callback root 清理 |
| 错误 signing identifier 的真实签名 peer | PASS（拒绝）：`unauthorized_peer / app_signature_invalid`；Run 未被取消 |
| diagnostics role 操作请求 | PASS（拒绝）：`role_forbidden` |
| 实际捕获 IPC 响应 Schema | PASS：9 条，Draft2020-12 + format checker |
| govulncheck v1.9.0 | 0 reachable / imported-package vulnerabilities；1 个仅 required module、未调用发现 |
| staticcheck v0.8.2 | FAIL：未修改的 `internal/projectops/native_metadata_darwin.go:25:31`，SYS_FGETATTRLIST SA1019；不抑制、不声称质量基线全绿 |
| gitleaks 8.30.1 | PASS：PATH 初查不可用后复用既有官方 archive，重新核对 archive SHA 和解包 binary 一致；`make secrets GITLEAKS=<verified>` 扫描全部 225 commits，无 finding |

已覆盖：revoke→regrant、相同 key 并发、期限不延长、排队过期、运行取消/超时 reaping、Session archive 后 callback 拒绝、重启不重放、事务审计失败回滚、角色与 ordinary Agent allow/deny、exact secret provenance、512/513 字节边界、旧详情响应与 fanout 状态竞态。

### 签名验收边界

独立 AppKit driver 编译真实 `RuntimeInspectorController.swift` 与 `CodeBridgeIPC`，签名 `com.codebridge.app`，Apple Development / Team `HXAV5ALQQG`；对端签名 `com.codebridge.daemon` 的 gated Go acceptance binary，使用全新临时 schema6 Store、受控 Browser/Provider。**这是真实签名自动化 UI/IPC，不是完整生产 App 启动、真实人类决定或真实 Chromium 资格验收。** 夹具不构造 Computer host，不启动 tap、Reporter、Installer，不调用外部 Provider。

直接从当前工具父进程运行时实际 TCC guard 检测 AX/Input 权限并拒绝；未修改 TCC 或放宽 guard。改由独立一次性 launchd 运行同一签名二进制后 PASS，两轮分别含正向与错误身份反证；已 bootout 该独立任务。没有操作生产 LaunchAgent。Runtime Only 入口未改变，既有及本轮 AppKit 回归复用真实产品控制器。

另已构建完整签名产品 App/Probe/Daemon，并实际使用 **bundle 内产品 App CLI** 连接独立 launchd 下的产品 Daemon：真实 live peer 签名握手通过，schema6、TCC 三项 false / safe=true、host reporting=false、role disabled / qualification unknown。只读 DB Oracle：integrity=ok、FK 空、Run=0、Grant=0；产品隔离 Daemon 已正常停止，临时 root 已移除。没有启动第二个生产 Runtime Only 实例或改变现有实例互斥行为。

## 4. 独立复审

安全与 UI/合同两名独立只读 reviewer 分别检查 authority、效果边界、事务/锁序、幂等、签名 IPC 与 Swift 竞态。

发现并关闭：MCP cancel role 丢失；控制完成后晚到详情重新置 fresh；共享 grant fanout 中其他选中 Run 未失效；合法 thinking=off 与 Schema 不一致。补充行为回归并运行上述全量 gate。Compact codec 二次安全复审无剩余 blocker；不把 source review 冒充运行证明。

## 5. 证据与恢复

受限目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-ab-20261016/`（0700，JSON/log/plist 0600）。包含初次 schema512 失败、Swift 完整日志、verification-summary、签名 peers、signed-cancel/revoke JSON、signed-oracle、拒绝身份日志、launchd stdout/stderr 与一次性 plist。全 Go gate 的完成输出保留于本次执行记录，JSON 摘要明确为实际观察结果。

临时 Store/root/socket 随 acceptance 清理，独立 launchd job 已卸载；恢复材料仅为隔离证据，不持有生产 grant/bearer。未更换生产 App/Daemon/Tunnel，未操作 Docker、D-R、Files、Keychain 或真实 Browser。

## 6. 后续准入

A+B 可交付隔离审核；额外 native staticcheck 保持已有 SA1019 OPEN（[既有安全基线裁决](phase3-security-gates-20261016.md)），不抑制或扩张本轮 ACL 范围，不能宣称所有 analyzer 都 PASS。Phase C **尚未授权/未执行**：须单独批准真实受控 Chromium、fresh ephemeral profile、受控站点、明确 Provider transport/model/thinking、独立副作用 Oracle 与失败现场保留。无凭证资格通过前不开展可选凭证/性能/生产启用。C-widget 继续独立 BLOCKED，不作为本轮已通过项。

## 7. 源码及签名产物

实现源码提交：`04200e49f668b441cf8a5655ae638705c1dd3af9`。后续证据提交只更新文档，不改变该构建源码。完整签名产物：`desktop/macos/build/p20-ab-04200e4-20261016/`；未部署。Manifest SHA-256：`328f35f6d8149466a354d97067b11ade638cfe8f431b78c598bc5d1dc8c55bc2`。

| 对象 | SHA-256 | CDHash |
|---|---|---|
| App executable | `3123e593da72d309a1bb0d321d90a82d84aade20726d8725506fa3e5133d5200` | `8b3077564553d244b6ba6ab653009f87350c02ec` |
| Probe | `4624809dbe222b76cebf5f35fbbe603b3211f2ca812d5b69941c54dbf5d7aba6` | `769d40b06e2f96a7a728f899cd897215f6234943` |
| Daemon | `a1be18b70fc160cc293bb370bb286c68a961754967e164a7d8e7aa3ea675738a` | `22483a366324d75f5fbce0520e7af1d97d8dd705` |

三者均 Apple Development / Team `HXAV5ALQQG`，稳定 Identifier，strict/deep Apple anchor 验证通过，secure timestamp 为 2026-10-16 23:05:51–52 +08:00。App SHA 指 Mach-O，不混称整个 bundle；`bundle-inventory.json` 与 manifest 另记录所有 bundle 文件摘要。产品 Daemon `version` 与完整源码 SHA 精确一致，Go 1.26.9 / CGO_ENABLED=1；build-app 使用已有正式签名流程，无 debug metadata、Installer 或生产 bootstrap。

全 Go/race 和 Swift gate 在最终安全反证夹具补充之前执行；此后产品源未变，新增的 opt-in 错误签名反证已重新编译并在真实签名 launchd 验收中运行，不将其冒充全量 gate 的一部分。
