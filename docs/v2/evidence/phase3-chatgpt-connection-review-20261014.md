# P0-4：Native Files ChatGPT connection 只读审计（2026-10-14）

## 结论：BLOCKED

**未取得当前真实 ChatGPT connection 的平台绑定详情，P0-4 不可 CLOSED。** 已识别本机 Native Files Tunnel/config/binary 与仓库 app/connector 技术引用，但这些不是 ChatGPT 侧当前 binding 证据。不能由名称、仓库 app ID、本机 Tunnel 配置或控制面 workspace association 推断用户当前选中的 connection。

本次仅新增此审计文档；未修改手册、配置、平台资源或生产服务。未执行 Refresh / Rescan / Scan Tools / Create，未重启、替换或切换 App/daemon/Tunnel，未撤销 grant，未读取或输出 credential/bearer/token 正文或其 hash，未运行 build/lint/tests/formatter。

## 已证实的本机与仓库引用

来源：2026-10-14 只读解析两份已安装 LaunchAgent（仅输出白名单非秘密字段）、Native Files YAML 的代理字段，以及下列仓库 manifest。秘密值未进入输出或文档；身份 ID 不属于凭证。

| 项目 | 实际引用 | 证据边界 |
|---|---|---|
| Native Files LaunchAgent | `~/Library/LaunchAgents/io.github.edynasty.codebridged.native-files.plist`；Label `io.github.edynasty.codebridged.native-files` | 当前磁盘安装配置；不是平台 binding，也不以配置证明实时进程状态 |
| 启动形式 | `/usr/bin/env -i`，随后独立 daemon 的 `files-only` | 与通用主 daemon 分离的安装引用 |
| Native Files daemon binary | `~/Library/Application Support/CodeBridgeNativeFiles/bin/codebridged-native-files` | 未替换、启动或重新验签此 binary |
| Native Files Tunnel ID | `tunnel_6ace4001a774819190343c58e84f70c0` | 本机 `-tunnel-control-plane-tunnel-id`；须与真实 UI 技术 ID 精确比对 |
| 与旧生产 ID 关系 | 两份 plist 的实际 ID 在内存比对：**不同**；旧服务 ID 位于 `CODEBRIDGE_TUNNEL_CONTROL_PLANE_TUNNEL_ID` 环境字段 | 未输出旧 ID；不证明 UI 选中的是新 ID |
| Tunnel binary | `~/Library/Application Support/CodeBridge/vendor/tunnel-client/tunnel-client` | Native Files plist 的 `-tunnel-binary`；本次不升级/替换/执行 |
| Tunnel config | `~/Library/Application Support/CodeBridgeNativeFiles/tunnel-client.yaml`；通过 `TUNNEL_CLIENT_CONFIG` 引用 | 独立本机配置，不是 ChatGPT 保存的配置 |
| 出站代理 | `control_plane.http_proxy: http://127.0.0.1:7897` | 既有 YAML 值；未修改系统/全局代理 |
| MCP 本地目标 | `~/Library/Application Support/CodeBridgeNativeFiles/run/mcp.sock` | 本机 UDS；不是 ChatGPT 应填写的公共 HTTPS endpoint |
| 独立 data/store | `~/Library/Application Support/CodeBridgeNativeFiles`；`runtime.db` | 未查询/修改数据库或 grant |
| 秘密配置 | 存在 key-reference 配置 | 不展开引用中的秘密，不复制文件正文，不计算秘密 hash |
| 仓库 plugin 技术名 | `dev-6ab63d167fbc819180d2386919fa3370` | `deploy/agent-plugin/plugin.json`，版本 `2.0.0`，displayName `CodeBridge` |
| 仓库 app 技术 ID | `asdk_app_6ab63d167fbc819180d2386919fa3370` | `deploy/agent-plugin/.app.json`；只是本地 app 引用，不证明已上传/已发布/当前连接 |
| 仓库 MCP connector | server key `codebridge`，type `http`，URL `https://cb.edynasty.asia/mcp` | `deploy/agent-plugin/.mcp.json`；公共 URL 引用**不是** Native Files Tunnel binding 的证明 |

既有 [Native Files 交付记录](phase3-native-files.md) §实际验收与边界记载本机/控制面就绪、认证 metadata 及 workspace association，并明确不等于 ChatGPT 注册/远程调用。该记录还包含用户创建时“应用配置受到速率限制”的真实失败；本次不重复创建来确认该失败、不推断限流已解除。旧 CodeBridge V2 的历史远程 PASS 不迁移为此 Native Files connection 的 PASS。

## 当前真实浏览器访问证据

- 已查看当前 browser 工具说明与挂载工具清单；未发现可直接读取此 ChatGPT connection 的已挂载 CodeBridge/ChatGPT connector 接口。
- `browser.tabs()` 返回空列表：当前没有本代理可直接读取的 managed tab。此结果不意味着用户没有登录、没有打开 ChatGPT 或没有成功创建 connection。
- 使用另一个只读访问面尝试 `browser.targets(app={tern: true}, timeout=10)`；返回 `app.tern:true requires running inside a Tern pane`，并指出 `TERN_PANE_SOCKET` / `TERN_PANE` 未设置。因此未取得可附着的 Tern 已认证页面。
- 用户/既有证据已报告 relay extension never connected，本次**未重复 relay 检查**。未启动新登录 profile，未安装扩展，未猜测 CDP endpoint，未复制 cookie/session，未对用户页面进行导航或平台写操作。
- 因而没有取得真实 UI screenshot、connection 技术 ID、当前连接类型、选中的 Tunnel/endpoint、平台保存的 authentication 类型或工具 metadata 状态。这里是**审计访问缺证据**，不是“连接不存在”或“连接失败”的结论。

## 官方操作区分与适用性核查

以下链接于本次审计直接读取了官方正文。它们用于分类，不授权本次点击操作。

| 当前实际资源类型（须 UI 证实） | 官方机制 | 本次边界 |
|---|---|---|
| ChatGPT 直接连接的 custom MCP server，包括 Connection: Tunnel | [Connect and test your plugin](https://developers.openai.com/plugins/deploy/connect-chatgpt)：现有 connection **Refresh**，核对 metadata，之后新 conversation | 不等于发布版本或平台审核；本次未 Refresh，未新建 connection |
| 已 published 的 remote MCP plugin | [Upload and submit your plugin](https://developers.openai.com/plugins/deploy/submission#scan-your-latest-changes)：MCPs → connected server → Issues → **Rescan**；每日自动扫描/continuous review，工具独立判定 | **Live definition** 是当前使用 metadata；**Held update** 是被检查但未上线的变更。新工具未获批准不可用，existing tool 被 Held 时继续旧批准定义。不能用本机 tools/list 代替 Live 状态 |
| submission draft 的工具 metadata snapshot | [Remote MCP server review requirements](https://developers.openai.com/plugins/deploy/app-review#metadata-stored-during-tool-scanning)：**Scan Tools** 将 endpoint metadata 导入 draft；提交审核使用该 snapshot | 不是 custom Refresh，也不证明已发布。当前 [submission 主流程](https://developers.openai.com/plugins/deploy/submission#mcp) 以 Connect 后自动 scan / Reconnect / Rescan 描述 UI；实际按钮与 draft 状态须由真实页面确认，不强行套用旧名称 |

[Secure MCP Tunnel 官方指南](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels) 明确：Tunnel 支持私有 custom MCP connection/testing，**不支持 public plugin submission/distribution**；public plugin 需要稳定、公开可达 HTTPS MCP endpoint。Tunnel workspace association 与 ChatGPT custom server 权限是不同层面的条件，创建/管理与读取/使用权限也不同。官方还要求 setup complete 以真实 ChatGPT tool call 成功为界，而非仅本机 readiness。

因此，不能因为仓库存在 `.app.json` 就断言 Native Files 是 published plugin；也不能将仓库公共 URL 与 Tunnel ID 当作同一条 binding。官方 submission 主流程还注明包含 `apps` / `.app.json` 引用的 ZIP 当前不能提交公共目录；此条说明本地包不构成 publication 证据，本次不修改或上传该包。官方 app-review 的 origin/path 变更说明与 submission 主流程的 URL-change 限制存在表述差异；本任务不选择迁移方案、更不因此新建平台资源。

## 人工只读取证清单（关闭此 blocker 所需）

请在**已有、已认证**的 ChatGPT / Platform 会话中查看现有资源，不点击创建、保存、Reconnect、Refresh、Rescan、Scan Tools、上传、发布或重试限流操作。截图隐藏账户邮箱、秘密字段、cookie、Authorization header、API key、bearer、token 及其 hash；技术 ID 与非秘密 endpoint 可保留供精确匹配。

1. **ChatGPT 现有 connection 详情截图**：页面位置/非秘密 URL、显示名、实际 connection/app/plugin 技术 ID（如页面可见）、connection 类型（direct custom MCP / published installation / draft）。不能只提供列表显示名。若详情未提供技术 ID，保留详情页中可见的资源 URL/ID，并明确哪些字段不可见；不要复制含 session/token 的 URL 参数或整包网络日志。
2. **Connection 保存配置截图**：证明选用 `Tunnel` 还是 public endpoint。若为 Tunnel，显示保存的 `tunnel_id` 并与 `tunnel_6ace4001a774819190343c58e84f70c0` 精确一致；若为 HTTP，给出实际完整 MCP URL 的 scheme/host/path（不含秘密 query），不要以 `https://cb.edynasty.asia/mcp` 本地引用替代。
3. **Platform 既有 Tunnel 详情截图**：同一 Tunnel ID、目标 Platform organization 与 ChatGPT workspace association（可用隐私化标签但须能够比对上下文）、页面显示的 hosted endpoint（若可见）、非秘密健康/连接状态及观察时间。UDS `mcp.sock` 是本机 upstream，不是 hosted endpoint。若 endpoint 未显示，明确记为 UI 不可见，不从 ID 拼接猜测。
4. **鉴权类型**：仅提供 UI 保存的模式名称（如 none/OAuth/平台提供的 Tunnel 认证模式），是否显示 Connected/授权完成，以及 workspace/账号上下文是否匹配。不要提供 credential、secret、bearer 或任何正文/hash；本地 key 已配置不证明 ChatGPT 保存的是同一种 auth。
5. **工具与状态截图**：当前 connection 的实际五工具 `health/read/write/edit/list`（顺序不限）及各自可用状态；若 published，同时提供选中的 plugin/server 技术 ID、已发布版本及 Live/Held/Issues/scan 时间；若 draft，标出 Draft、已导入 metadata/扫描状态，不把 draft discovery 标作 live availability。无五工具列表时保留原错误，不触发扫描来造证据。
6. **当前真实对话已存在的证据**（若已有）：在该 connection 选中状态下的 tool-call 来源/显示名/技术 ID及非秘密结果截图、时间。不要重复历史调用来“确认”，不要调用写工具或以本机调用代替 remote。仓库 app ID 若与平台 ID 不同，记录两者而非改名/重新绑定。
7. 若 UI 仍显示限流或无法查看 binding，提供完整非秘密错误文字、时间、所属既有资源与当前状态；不重复创建或扫描。若成功建立的是另一个 connection，也必须记录真实 ID/类型/endpoint，不能凭名称归为 Native Files。

**关闭条件**：上述真实 UI 证据能将当前 connection 技术身份、类型、保存的 Tunnel/endpoint、workspace/auth 上下文和 metadata 状态连成同一条可核对链，且明确与旧生产 connection 的区别。任何不可见/未取得字段继续标记缺证据，不猜测补齐。真实远程工具能力验收与生产切换是各自独立门槛，本次审计不宣称其完成、不启动其执行窗口。
