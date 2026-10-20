# 可信无人值守执行

状态：**已在分支 `feat/trusted-unattended-20261020` 实现；尚未部署。**
真实远程端到端（ChatGPT 宿主、真实 Tunnel）仍为 OPEN，是发布门槛，而不是本分支已证明的结论。

## 1. 产品模式

在 CodeBridge.app 的 **可信执行…** 窗口中，签名所有者为一个已认证主体
（远程端点为 `tunnel:<id>`，或本地 MCP 主体）选择一种模式：

| 模式 | 文件 | Shell | Agent | Browser | Computer |
| --- | --- | --- | --- | --- | --- |
| `interactive` | 仅 Policy/审批 | 仅 Policy/审批 | 仅 Policy/审批 | 仅 Policy/审批 | 原生 Computer 授权 + 审批 |
| `trusted_unattended` | 确切 Project roots，`read/list` 或 `write/edit` | 项目沙箱，含网络位 | provider/model/autonomy/超时/并发上限 | 确切站点 + 命名配置文件 | 观察/输入位 |
| `restricted_unattended` | `none` 或 `read_only` | 关闭 | `read-only` | 确切站点 + 命名配置文件 | 仅观察 |

策略是**上限**，不是绕过。显式 `deny` Policy 规则优先；超出上限的请求仍需要人工决定。
`secret.read`、凭据使用、原生 Computer 授权、macOS TCC、人工接管和紧急停止永远不会被隐含。

## 2. 数据与事务

Schema 11 新增：

- `sessions.principal_id` — Session 所有权在创建时绑定。
- `native_shell_grants.scope`、`roots_json`、`allow_network` — `project` 授权携带确切 roots；
  历史行默认 `macos_user_identity`。
- `trusted_execution_policies` — 每个 `(caller_class, principal_id)` 一条活动行，
  唯一部分索引、revision、过期与撤销字段。

`ReplaceTrustedExecutionAuthority` 在同一个 SQLite 事务中写入策略、Native Files 授权和
Native Shell 授权，并在同一事务中撤销旧授权。`RevokeTrustedExecutionAuthority` 原子且幂等。

## 3. 执行点

| 请求 | 检查 |
| --- | --- |
| Native Files | 活动授权的 roots/actions；应用策略时规范化项目根 |
| `bash` | 项目授权 → `sandbox-exec` 下运行 `/bin/bash --noprofile --norc`；cwd 必须解析到 roots 内；拒绝符号链接逃逸 |
| `agent_start` | 策略的 Project/provider/model/autonomy/超时 + 活跃运行数低于并发上限 |
| `agent_cancel` | 策略的 Project/provider；不重复检查模型/超时 |
| `browser_start` / `browser_act` | 策略的 Project + 规范化站点；命名配置文件必须持久且就绪 |
| `computer_start` | 策略观察/输入位**且**存活的 Native Computer 授权 |
| 远程审批 | token 绑定已认证主体、一次性、TTL；跨主体尝试会消耗 token |

Shell 沙箱：可读系统与工具链路径（`/System`、`/usr`、`/bin`、`/sbin`、
`/Library/Developer`、`/opt/homebrew`、`/usr/local`、`/private/etc`、时区），
只可读写 Project roots 与隔离 HOME/TMP，只有策略启用时才有网络。沙箱配置不替代也不授予 macOS TCC。

## 4. 运维

### 启用

1. 注册 Project，并确认根目录可写（Projects 窗口）。
2. 打开 **可信执行…**，选择模式与确切 Project。
3. 选择文件访问、Shell 与网络、Agent provider/model/autonomy 与并发、
   Browser 站点（规范化 `https://host:port`）、命名配置文件、Computer 观察/输入，以及可选过期时间。
4. 保存。窗口显示模式、revision 和主体。

Computer 首次配置仍需要单独的桌面访问窗口和 macOS 屏幕录制/辅助功能/输入监控授权。

### 验证

- 状态：`runtime.command trusted_execution_status`（仅签名 App）。
- Journal：`trusted_execution.policy.updated`、`trusted_execution.policy.revoked`、
  `native_file.grant.*`、`native_shell.grant.*`。
- Shell 冒烟：`bash {"command":"pwd; git status","cwd":"<project root>"}`。
  roots 之外的命令返回 `native_shell_scope_denied`；`shell_network` 关闭时网络调用失败。

### 撤销

- **紧急撤销**停止活动的项目 Shell 进程组、撤销策略及其 Files/Shell 授权，
  并撤销该模式使用的 Computer 信任。
- 单项撤销仍在各自窗口提供：Files、Shell、桌面访问、审批授权。
- 过期在每次读取时检查；过期策略等同于交互模式。

### 重启与回滚

- 策略与授权持久化；守护进程重启后保留，新 Session 继承同一上限。
- schema 11 之前创建的 Session 没有主体，因此没有可信权限。请在项目中打开新 Session；
  所有权在创建时绑定，之后不可更改。
- 回滚：降级前先在 App 中撤销。旧二进制无法读取 schema 11；恢复 store 备份或前向修复。
  迁移是单向的。

## 5. MCP 表面

没有新增模型可见工具。现有描述说明：命中可信无人值守策略时，`agent_start`、
`browser_start`、`computer_start` 无需新的本地点击；`bash` 在项目沙箱中运行。
UI-only 工具（`approval_decide`、`approvals_pending`、`events_wait`）仍只对 App 可见。

## 6. 限制

- 项目沙箱约束 `bash` 的文件与网络；不约束以自身 OS 权限运行的 Agent provider。
- 历史 full-user Shell 授权保留其宽泛范围，策略不会创建它；它仍是独立的显式所有者决定。
- Browser 命名配置文件就绪、provider 可执行文件、模型和 macOS TCC 是独立前置条件；
  策略不能替代它们。
- 真实 ChatGPT/Tunnel 验收、宿主 Widget 渲染和远程人工决定不由本地测试证明。
