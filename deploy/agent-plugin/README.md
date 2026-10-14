# CodeBridge V2 Plugin（候选 v2.0.0，未安装）

目标：一个本机主 Daemon、一个 MCP Tunnel、一个 ChatGPT 插件。包源已改为
V2 工具语义；不再指示 V1 device/workspace、`bash`、`permission_grant` 或原生
preview/checkpoint 流程。此目录变化不更新正在运行的插件、connector 或 Tunnel。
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

- Files Only 仅 `health/read/write/edit/list`；统一 `run` 入口在 durable store /
  AgentRuntime wired 时还注册 Browser、Computer、Project、Agent 与 UI-only 工具。
- Native Files 用绝对路径、源 digest、本机 caller-class full grant；没有 Project /
  Session / Run 前提，也没有原生 preview、confirm、checkpoint、自动 rollback。
- Browser 使用自己的 profile/site/credential 与 parent Session 安全契约。
  Computer 需要签名 App、OS grants、Policy 与有效 lease/frame。Run 需要已有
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
   四个文件工具的 Schema 必须与既有 Native Files 服务一致。
2. 另行批准维护窗口后，保留现有 Native Files Tunnel identity/credentials，
   更新其本机服务目标。daemon 的 MCP registry 在启动时构建；替换磁盘 binary
   不刷新运行进程，修改插件 version 也不刷新平台缓存。
3. 确認 Tunnel 的实际 MCP initialize/tools/list 和详细控制面健康，再使用平台
   提供的 app/connector 更新/刷新入口。若没有可用刷新入口，按现有注册配置
   重新连接；保留身份，避免重复创建及触发已报告的平台限流。
4. 重新加载候选插件并开新对话；实际检查新增工具、字段和 UI-only 可见性，
   调用 `health`、无敏感测试文件的 `read → edit → read`。授权须由用户在本机
   重新作出；重启清空内存 grant，不能迁移 token 来保留权限。
5. 若新 Schema 仍未发现、字段不匹配、UI-only 工具对模型可调用或授权越界，
   不退役旧主服务；执行已批准的配置/binary/数据回滚。平台缓存需再刷新回
   Files Only Schema，不能仅凭本机五工具判定远程恢复。

详细维护窗口、签名/App 信任兼容与回滚见
[`phase3-unified-daemon.md`](../../docs/v2/evidence/phase3-unified-daemon.md)。
真实 ChatGPT 注册/刷新验收仍是外部门槛，不是 ZIP 检查或本机列表的推论。
