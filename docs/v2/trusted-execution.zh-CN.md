# Shell 访问与能力授权

状态：App **`shell-access-20261025-632435e`** 已于 2026-10-25 原位更新；后端仍为
**`unattended-20261025-632435e` / Schema 11**。CodeBridge.app 不再提供 **可信执行…**
窗口：Shell、Files、桌面、Agent 与 Browser 各自由独立入口授权。本次 App-only 更新
没有改变 schema，也没有改变 daemon 的授权路径。

## 1. App 入口

| 需求 | 签名 App 中的入口 | 效果 |
| --- | --- | --- |
| 原生 `bash` | 主菜单 → **Shell 权限…（Shell Access…）** | 为已认证主体建立一条授权，以 daemon 的 macOS 用户身份广泛执行，直到撤销 |
| Native Files | 设置与诊断 → **高级权限设置 → 文件权限…** | 确切 roots 与动作，直到撤销 |
| 桌面观察/控制 | 主菜单 → **桌面访问…** | 一条持久、绑定主体的 Computer 授权，直到撤销 |
| Agent 与 Browser | 审批提示及其自身授权 | 按请求或持久决定，范围各自独立 |

没有可信执行窗口，也没有策略编辑器。也不需要它们：Shell 授权不会扩大
Files、Agent、Browser 或桌面访问；反过来，这些授权也都不隐含 Shell。

## 2. Shell Access

### 启用

1. 打开 CodeBridge 菜单栏项。
2. 选择 **Shell 权限…**。
3. 确认 **允许完整用户 Shell**。

授权绑定到已认证端点（远程端点为 `tunnel:<id>`，或本地 MCP 主体），跨 Session
和 daemon 重启保持有效，直到撤销。每个主体同时只有一条活动 Shell 授权。

范围是刻意宽泛的：命令以 daemon 的 macOS 用户身份非交互执行。`cwd` 只是起始目录，
不是沙箱；命令可以使用网络、修改文件并启动子进程。该授权不授予也不绕过 macOS
隐私权限（TCC）。

没有活动授权时，`bash` 返回 `native_shell_grant_required`。该拒绝是终局：重试、
更换 `cwd` 或再次请求都不会产生权限。只有所有者可以在本机改变它。

### 验证

- 在预期项目内用绝对 `cwd` 调用 `bash`，例如 `pwd; git status`。
- Journal：`native_shell.grant.created`、`native_shell.grant.revoked`，以及 `bash` 的
  request/denied/completed 审计（只记录命令摘要，不记录命令正文）。
- 状态：`runtime.command native_shell_trust_status`（仅签名 App）。

### 撤销

再次选择 **Shell Access…**，然后选择 **Revoke and Stop Active Commands**：停止活动的
受管进程组、阻止后续调用并记录撤销。已完成的效果不会回滚。
**Stop Agent Control Immediately**（⌘⇧Esc）只停止 Computer 输入，不撤销 Shell 访问。

## 3. Agent、Browser 与桌面

- **Agent。** `agent_start` 需要审批决定，或一条已存在且命中确切 Project、provider、
  model、autonomy、超时与并发的策略。Shell、Files 或桌面授权都不能授权 Run。
  `agent_cancel` 只需要 Run 所有权，在策略被拒绝或撤销后仍可使用。
- **Browser。** `browser_start`/`browser_act` 使用自身的按请求审批与命名配置文件就绪
  状态。Shell 授权或桌面访问授权都不能替代 Browser 权限。
- **桌面。** `computer_start` 需要独立的持久 Desktop Access 授权，绑定已认证端点并在
  ComputerSession 之间复用直到撤销。Computer 从不使用逐操作审批。macOS 屏幕录制、
  辅助功能与输入监控仍是独立前置条件。
- Browser、Agent 及其他受保护能力的审批提示仅限 UI；任何模型可见工具都不能授予或
  放宽它们。

## 4. Schema 11 兼容性

移除配置窗口没有移除后端：

- `trusted_execution_policies`、`native_shell_grants.scope/roots_json/allow_network`
  与 `sessions.principal_id` 仍属于 schema 11。既有策略行仍在每次请求时读取并执行，
  包括过期检查。
- 没有任何 App 入口会新建策略。因此既有 `trusted_unattended` 与
  `restricted_unattended` 策略继续按原配置生效，直到过期或被撤销。
- 已存在的项目范围 Shell 授权保留其 `sandbox-exec` 行为（Project roots、隔离
  HOME/TMP、策略网络位）。从 **Shell Access…** 新建的授权是 §2 所述的全用户范围；
  App 不再创建项目范围授权。
- `runtime.command trusted_execution_status` 与 `trusted_execution_revoke` 仍对签名 App
  和运维工具可用，用于状态与撤销；它们不再通过窗口暴露。`trusted_execution_apply`
  仍保留路由以兼容，但没有 App 入口，因此指引不得让用户去配置策略。
- 模型可见的工具描述仍可能提到 Trusted Unattended 策略，因为 daemon 仍会执行它。
  这属于兼容性，不是“去打开某个窗口”的指令。
- 回滚不变：schema 11 只能前向。降级前撤销活动授权；旧二进制无法读取 schema 11，
  需恢复 store 备份或前向修复。

## 5. 重启、电源与回滚

- 授权与策略持久化；daemon 重启后保留，新 Session 继承同一权限。
- 有界“远程可用性”电源窗口原先只能从已移除的可信执行窗口配置。已启用的窗口保存在
  App 偏好中，启动时按记录的过期时间重新核对；当前 App 不能延长或重新启用它。
  退出 App 会立即释放其电源断言。过期后确认 `pmset -g assertions` 中没有
  `CodeBridge unattended availability`。
- 回滚：先在各自窗口撤销 Shell、Files 与桌面授权，再降级。迁移是单向的。

## 6. 限制

- 全用户 Shell 授权不是沙箱。除受管进程组生命周期（超时、断连、关闭、撤销）外，
  它不施加额外限制。
- 已存在的项目范围 Shell 授权约束 `bash` 的文件与网络；不约束以自身 OS 权限运行的
  Agent provider。
- Browser 命名配置文件就绪、provider 可执行文件、模型和 macOS TCC 是独立前置条件；
  任何授权都不能替代它们。
- 真实 ChatGPT/Tunnel 验收、宿主 Widget 渲染和远程人工决定不由本地测试证明。
- 任何授权都不会创建锁屏后的图形会话；该能力需要单独批准并配置 Apple 认证的
  Screen Sharing / Remote Management。详见 [无人值守远程桌面](unattended-remote-desktop.md)。
