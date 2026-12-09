# CodeBridge V2 Plugin（候选 v2.1.0，未安装）

目标：一个本机主 Daemon、一个 MCP Tunnel、一个 ChatGPT 插件。包源使用
V2 原生 Pi 七工具（`read/write/edit/bash/grep/find/ls`）；不再指示 V1
device/workspace、`permission_grant` 或原生 preview/checkpoint 流程。
此目录变化不更新正在运行的插件、connector 或 Tunnel。
旧 V1 生产需要保留其原已安装包；不要把本候选包安装到 V1 endpoint。

## ChatGPT Web 与 Codex 的不同发现链路

| 消费者 | 绑定 | 发现来源 |
| --- | --- | --- |
| ChatGPT Web | `.codex-plugin/plugin.json` → `apps: ./.app.json` → 实际注册 app/connector ID | 已关联 Tunnel/connector 的 MCP `tools/list`；不读取 `.mcp.json` |
| Codex Desktop | `.codex-plugin/plugin.json` → `.mcp.json` | `type: http` endpoint |
| Portable Agent Plugins | `plugin.json` + `mcp.json` | `type: streamable-http` endpoint |

`.app.json` 必须引用账户中**真实注册**的技术 ID。`templated_apps_...`、
`asdk_app_...`、`connector_...` 是打包器接受的形式；格式被接受不证明 ID 存在、
已绑定正确 Tunnel 或已获平台批准。不要用新的虚构 connector 来规避平台限流。

## 工具与授权

- 统一 `run` 入口注册 Pi 七工具 `read/write/edit/bash/grep/find/ls`；Browser、
  Computer、Project、Agent 与 UI-only 工具保持独立。
- Native Files 使用绝对路径及 durable principal/path/action grant；写入在内部做
  digest 冲突检测，没有 Project/Session/Run、preview、checkpoint 或自动 rollback。
- Bash 使用独立的 durable grant。可信无人值守策略创建的是 project-scoped grant：
  在 `sandbox-exec` 下只读写 Project roots 与隔离 HOME/TMP，网络默认关闭；
  历史显式 full-user grant 仍保留其宽泛范围，`cwd` 在其中不是沙箱。
  Native Files 路径授权绝不隐含 Bash 权限。
- 签名 App 的「可信执行」可为某个已认证主体预授权确切 Project、文件访问、
  构建/测试 Shell、Agent provider/model/autonomy/超时/并发及 Browser 站点与命名
  配置文件。显式 deny、凭据与紧急撤销仍然独立。
- Computer 使用单独的持久「桌面访问」授权：绑定已认证端点，跨 Session 和操作复用
  直到撤销，不走逐操作审批或 Trusted Execution 开关。签名 App、macOS TCC、显示器/app
  范围、有效 lease/frame、人工接管与紧急停止仍逐次校验。
- Browser 使用自己的 profile/site/credential 与 parent Session 安全契约。Run 需要已有
  Project-bound Session 和 provider/autonomy Policy。权限互不继承。
- `approval_decide/approvals_pending/events_wait` 为 UI-only；不应向模型提供可调用权限。
  工具注册不意味着可执行；P20/WebRTC 尚未满足的发布门槛不由统一入口补齐。

三份 `skills/*/SKILL.md` 是候选包的模型操作说明，必须与实际工具 Schema 同步。

## 打包与本地检查

使用现有 `tools/pluginpack`；不新增第二套打包流程：

```sh
go run ./tools/pluginpack \
  -mcp-url "$APPROVED_MCP_URL" \
  -app-id "$EXISTING_REGISTERED_APP_ID" \
  -out /tmp/codebridge-unified-plugin.zip
```

只有真实已注册 app ID 才能用于交付。隔离打包 smoke 可用明确标为 fixture 的 ID，
但不能上传/安装，也不能作为真实 ChatGPT 发现证据。

生成器只注入 endpoint/app ID/version；两种传输类型、包名、文案、技能仍由此目录
提供。包名默认保持现有插件身份，避免另建第二个插件。`.app.json` 本机实际绑定
不入库。不要修改源 `mcp.json/.mcp.json` 的生产 URL 来模拟已执行切换。

## Schema 刷新与上线验收

1. 候选 daemon 离线/隔离 `initialize` 和完整 `tools/list`，记录名称、input/output
   Schema、annotations、UI `_meta` 与 server version 的规范化 fingerprint。
   Pi 七工具 Schema 必须与本版本文档一致，不保留第八个 `list` 别名。
2. 另行批准维护窗口后，保留现有 Native Files Tunnel identity/credentials，
   更新其本机服务目标。daemon 的 MCP registry 在启动时构建；替换磁盘 binary
   不刷新运行进程，修改插件 version 也不刷新平台缓存。
3. 确認 Tunnel 的实际 MCP initialize/tools/list 和详细控制面健康，再使用平台
   提供的 app/connector 更新/刷新入口。若没有可用刷新入口，按现有注册配置
   重新连接；保留身份，避免重复创建及触发已报告的平台限流。
4. 重新加载候选插件并开新对话；实际检查七工具和 UI-only 可见性，调用
   `health`，再完成 `bash uname/pwd/git status` 与无敏感临时文件的
   `write → read → edit → read → grep/find/ls → bash cat`。Files 与 Bash 授权
   都须由用户在签名 App 中分别作出；授权持久化，不能迁移旧 token 冒充同意。
5. 若新 Schema 仍未发现、字段不匹配、UI-only 工具对模型可调用、授权越界或
   撤销/重启行为不符，不退役旧主服务；执行已批准的 App/binary/database 回滚。
   平台缓存需再刷新回先前 Schema，不能仅凭本机工具列表判定远程恢复。

详细维护窗口、签名/App 信任兼容与回滚见
[`phase3-unified-daemon.md`](../../docs/v2/evidence/phase3-unified-daemon.md)。
真实 ChatGPT 注册/刷新验收仍是外部门槛，不是 ZIP 检查或本机列表的推论。
