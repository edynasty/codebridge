# CodeBridge V2 通用 MCP 版与多 PC Hub 设计文档

- **日期**：2026-12-17
- **状态**：Ready for Approval（已完成独立实现视角评审与问题收敛）
- **目标基线**：CodeBridge V2（`codebridged` + macOS `CodeBridge.app` + Windows `CodeBridge.exe`，SQLite schema v14 → 增量 v15）
- **核心目标**：在现有 CodeBridge V2 上直接升级**本地**与**远程**双通道，提供面向 **Muse、Gemini、Claude、ChatGPT、Cursor、Codex、Antigravity** 等通用 MCP 协议客户端的完整接入能力，支持 Server **自带（Embedded）**与**拆分（Split）**双形态，并支持 AI 通过 CodeBridge 统一管理多台不同 PC。

---

## 1. 背景与意图（Why）

CodeBridge V2 已经建成了一套完整的原生宿主权威架构：`codebridged` 承载快批代码工具（`batch_search`、`quick_outline`、`read_batch`、`apply_edits`、`run_checks`）、原生文件与异步 Shell、项目管理、受管后台浏览器、macOS 桌面观察/控制、双向消息通道，以及基于 SQLite 的显式本地授权与审计体系。

但当前 V2 在通用 AI 生态接入上存在三个结构性缺口：

1. **远程通道与 OpenAI 专有隧道强绑定**：
   - 现有远程入口只依赖 OpenAI 私有二进制 `tunnel-client` 转发至本机 Unix Socket `mcp.sock`（`internal/daemon/ingress.go`、`internal/daemon/tunnel.go`）。
   - `internal/daemon/nativefilecontrol.go` 中 `CallerRemoteAI` 的主体标识被硬编码为 `"tunnel:" + ControlPlaneTunnelID`；一旦未配置 OpenAI Tunnel，所有 `remote_ai` 权限查询和授予都会报错 `remote_principal_unconfigured`。
   - 缺少面向 Muse、Gemini、Claude 等云端/App 客户端的标准远程 MCP 入口（Streamable HTTP / 兼容 SSE + OAuth 2.1 / Bearer Token）。
2. **本地通道形态单一且缺少通用客户端兼容层**：
   - 本地目前只有 `codebridged mcp-stdio`（`internal/daemon/mcpstdio.go`），缺少本地鉴权 HTTP 入口；
   - 工具 JSON Schema 由 `modelcontextprotocol/go-sdk` 直接生成，未针对 Gemini / Muse 等严格 Schema 校验器做规范化；`Instructions` 文案硬编码了 macOS 与 ChatGPT 语境。
3. **缺少 V2 原生的多 PC 统一管理能力**：
   - V2 每个工具面向单台本机，无法让一个 AI 客户端通过单个 CodeBridge 入口发现并并发操控多台不同 PC（如 macOS 开发机 + Windows 工作站）。
   - 旧 V1（`cmd/manager` + `cmd/client`）虽有多设备 gRPC 和 OAuth 2.1，但不具备 V2 的原生宿主工具集、权限模型和桌面端控制中心。

本设计在**不破坏现有 V2 安全边界、不破坏现有 OpenAI Secure MCP Tunnel 与 `mcp-stdio`、不重写 V2 工具实现**的前提下，在 V2 内部升级通用 MCP 能力。

---

## 2. 目标、非目标与反目标

### 2.1 目标（Goals）

- **G1 通用 MCP 协议与客户端兼容**：完整支持标准 **Streamable HTTP（`/mcp`）**、**兼容型 HTTP+SSE（`/sse` + `/messages`）** 以及 **Stdio（`codebridged mcp-stdio`）**；提供面向 Muse / Gemini / Claude / 通用客户端的元数据剥离、JSON Schema 规范化与中立 `Instructions`。
- **G2 V2 双通道原地升级**：
  - **本地通道（Local MCP）**：升级 `mcp-stdio` 并新增可选本地鉴权 Loopback HTTP 入口，支持直连本机，也支持通过本地通道连入多 PC Hub。
  - **远程通道（Remote MCP）**：新增不依赖 OpenAI `tunnel-client` 的通用远程 MCP 通道，与现有 OpenAI Secure MCP Tunnel 并行共存、互不干扰、主体与权限严格隔离。
- **G3 Server 一套核心、自带/拆分双形态**：
  - **自带模式（Embedded）**：在 `codebridged run` 内直接启用通用 MCP Hub（零额外部署；本机自动注册为内置 Host，可仅服务本地回环，也可配合 Cloudflare Tunnel / Tailscale Funnel / Caddy / frp 对外暴露，并可选接收其他 PC 反向连入）。
  - **拆分模式（Split）**：同一套 Hub 核心作为独立无桌面依赖服务运行（`codebridged hub` 子命令及纯 Go `CGO_ENABLED=0` 的独立二进制 `codebridge-hub`，支持 Linux / macOS / Windows VPS + Docker / Caddy 部署），各台受管 PC 的 `codebridged` 主动出站连入 Hub。
- **G4 多 PC 统一管理**：AI 连接单个 `/mcp` 入口即可通过 `host_list` 发现所属账号下所有在线/离线 PC，并通过在转发工具上注入可选 `host` 参数定向操作不同 PC（支持单轮并行操作多台 PC）；同时提供 `/hosts/{host_id}/mcp` 单机直连 URL。
- **G5 复用既有安全与鉴权资产**：复用仓库内已验证的 `internal/authserver`（OAuth 2.1 + PKCE S256 + RFC 7591 DCR + CIMD）、`internal/oauthresource`（RFC 9728 + JWT/JWKS 校验）与 `internal/authstore`（一次性注册码 + 每机独立凭证哈希），并补齐可吊销的静态 Bearer Token / API Key 鉴权。

### 2.2 非目标（Non-Goals）

- **受管 PC 平台范围（本期 macOS + Windows）**：本期 Linux 仅用于运行独立拆分的 `codebridge-hub` 网关；运行 `codebridged` 的受管 PC 本期覆盖 **macOS 与 Windows**，保持既有签名桌面 App 授权不变量（`signed_owner_app_required`）不改动。无头 Linux 受管 PC（`SO_PEERCRED` + 无桌面端授权模型）延后为独立里程碑。
- 不移除、不替换现有 OpenAI Secure MCP Tunnel（`tunnel-client`）及 ChatGPT Apps SDK widget/审批交互路径。
- 不废弃或重写旧 V1（`cmd/manager`、`cmd/client`、`cmd/doctor`）；V1 保持兼容不动。
- 不在 Hub 侧持久化源代码、文件内容、截图或工具输出正文，不做跨机文件同步或企业级多组织 RBAC。
- 不在 `codebridged` 或 Hub 内运行 LLM 决策模型。
- 本期不通过通用远程 MCP 复刻 ChatGPT 专有的内嵌 WebRTC 实时预览 widget（通用客户端使用标准 `computer_observe` / `computer_action` 多模态工具），不在 Windows 桌面端新增实时审批弹窗 UI，也不在桌面端 GUI 内建多机 Hub 完整管理后台（Hub 管理归 CLI 与回环 Admin API）。
- 不在 Hub 侧透传非标准的 OpenAI Webhook 扩展方法（`events/list`、`events/subscribe`、`events/unsubscribe`）；这些方法留在直连 `mcp.sock` / OpenAI Tunnel 路径，标准工具 `message_post` / `message_get` 正常跨 Hub 工作。

### 2.3 反目标（Anti-Goals）

即使技术上“跑通”，只要出现以下任意情况即视为设计失败：

1. **破坏 V2 既有用户或安全不变量**：破坏现有 OpenAI Tunnel、破坏 `DAEMON_COMPUTER_TCC_MUST_BE_NONE`、破坏已存在的 SQLite 授权记录或 macOS/Windows 的 `signed_owner_app_required` 授权边界。
2. **未鉴权暴露**：在任何配置下开放未鉴权的公网或本地 TCP HTTP MCP 监听。
3. **跨通道或跨 Hub 权限混用/提权**：让通用远程 Hub 复用 OpenAI Tunnel 的 Secret 或授权；在切换不同拆分 Hub 后仍沿用旧 Hub 的本机授权；或允许远程 Hub 绕过某台 PC 本地的 Files / Shell / Desktop / Browser 显式授权。
4. **工具膨胀或重复实现**：在 Hub 里重写 V2 工具，或采用 `host__tool` 笛卡尔积命名导致多机场景工具数量爆炸（突破 Gemini / Muse / OpenAI 工具数上限）。
5. **静默误操作目标 PC**：多台 PC 在线且未指定 `host`、未设默认主机时，绝不猜测目标 PC 执行写操作或 Shell 命令（必须 Fail Closed 报错并列出可选主机）。

---

## 3. 约束条件

1. **工具链与跨平台**：Go 1.26.9；独立 Hub（`cmd/hub` / `internal/mcphub`）必须保持纯 Go `CGO_ENABLED=0`，可交叉编译至 macOS（arm64/amd64）、Linux（amd64/arm64）、Windows（amd64）。macOS 端 `codebridged` 继续保留 `CGO_ENABLED=1` 用于 `Security.framework` 实时签名验签；Windows 端 `codebridged.exe` 保持纯 Go 构建。
2. **SQLite 存储兼容性（增量 Schema v15）**：
   - `native_file_grants`、`native_shell_grants`、`native_computer_grants`、`sessions`、`mcp_event_subscriptions` 均已具备 `caller_class IN ('remote_ai', 'local_mcp')` 与 `(caller_class, principal_id)` 唯一活跃索引，**全部授权表无需任何 schema 变更**。
   - 现有 `mcp_tool_calls` 表（schema v12/v13）目前仅有 `caller_class` 而无 `principal_id`；为支持桌面端活动记录按主体（`local_mcp` / `hub:...` / `tunnel:...`）筛选，新增一个标准前向增量 **schema v15** 迁移（`ALTER TABLE mcp_tool_calls ADD COLUMN principal_id TEXT NOT NULL DEFAULT ''` 及对应索引），遵循 V2 迁移前自动备份与只向前规则（`docs/v2/architecture.zh-CN.md` §5.6）。
3. **默认零公网监听**：`codebridged run` 默认仍不打开任何 TCP 监听端口；内置 HTTP Hub 为显式配置开启（opt-in），且默认绑定 `127.0.0.1` 并强制鉴权 + `Host`/`Origin` DNS 重绑定防御。
4. **数据隐私与有界资源**：遵循 `docs/development-standards.md` §9/§10/§16——Hub 只在内存中透传有界载荷（请求/帧上限 4 MiB），审计日志仅记录元数据（`request_id`、主体、工具名、`host_id`、耗时、状态），绝不记录密钥、Token、注册码、源码正文或工具返回体；所有连接、并发、会话数、挂起请求 Map 均设上限，PC 断连立即取消并失败返回所有在途请求。
5. **工程质量门禁**：全部改动必须通过 `make ci`、`make test-race`、`make vulncheck`、`make staticcheck`、`make secrets` 以及 macOS 侧 `swift test --package-path desktop/macos`。

---

## 4. 方案对比与选型（Approaches）

| 方案 | 核心思路 | 优点 | 代价与局限 | 结论 |
| --- | --- | --- | --- | --- |
| **方案一：统一 `internal/mcphub` 网关核心 + V2 反向 MCP 隧道** | 抽出一个可复用的通用 MCP Hub 核心（Streamable HTTP/SSE + OAuth 2.1/Bearer + Schema 兼容 + 多 PC 路由）；既可嵌入 `codebridged run`（自带），也可作为 `codebridged hub` / `codebridge-hub` 独立部署（拆分）；各受管 PC 通过单端口 WSS 反向隧道把本机 `mcp.sock` 接到 Hub | 自带与拆分 100% 共用协议/鉴权/路由代码；零工具重复实现，V2 全量工具自动跨机可用；PC 端零入站端口；与 OpenAI Tunnel 并行且权限隔离 | 需新建 `internal/mcphub`、单端口反向 MCP 隧道及 `codebridged` 多 Principal 支持和桌面端连接/权限 UI | **已选定** |
| 方案二：改造旧 V1 `cmd/manager` 当拆分 Server + `codebridged` 另写本地 HTTP | 在 V1 gRPC 上扩展 V2 透传充当拆分版，`codebridged` 另加本地 HTTP 充当自带版 | 可直接沿用旧 Manager 进程与旧 Admin 页面 | 自带与拆分沦为两套代码路径，协议/Schema 兼容易漂移；V1 Manager 耦合大量旧工具与 workspace 逻辑，包袱重且自带版难以演进为多机 Hub | 否决 |
| 方案三：每台 PC 自带 HTTP/OAuth + 拆分代理主动反向拉取 | 只给 `codebridged` 加 HTTP/OAuth，聚合服务通过外部组网主动连各 PC | 无需实现反向隧道与设备注册 | 强依赖每台 PC 配置 Tailscale/Cloudflare/frp 才能被纳管，违背 PC 零入站暴露原则，普通公网 VPS 无法直接纳管 NAT 后的 PC | 否决 |

**选定原因**：用户已确认采用**方案一**。它唯一同时满足“V2 原地双通道升级 + Server 可自带可拆分 + AI 统一管多 PC + 零工具重写 + 本地权限边界不退化”全部约束。

---

## 5. 架构与详细设计

### 5.1 总体拓扑（一套核心，双部署形态）

```text
                云端 / 桌面 / CLI 通用 AI 客户端
  (Muse / Gemini / Claude / ChatGPT / Cursor / Codex / Antigravity)
        │                                             │
        │ 远程通道: HTTPS Streamable HTTP /mcp        │ 本地通道:
        │          (+ 兼容 /sse) + OAuth2.1 / Bearer  │  1) codebridged mcp-stdio
        │                                             │  2) http://127.0.0.1:<port>/mcp (Bearer)
        ▼                                             ▼
┌─────────────────────────────────────────────────────────────┐
│                internal/mcphub（统一网关核心）                │
│  • 传输层: Streamable HTTP (/mcp, 有状态默认) + 兼容 SSE (/sse)│
│  • 鉴权层: OAuth 2.1 (authserver/oauthresource) + Bearer Key │
│  • 兼容层: 通用工具过滤 + Schema 规范化 + 中立 Instructions   │
│  • 路由层: host_list + 注入可选 host 参数 + /hosts/{id}/mcp  │
│  • 设备注册与链接管理: authstore + 单端口 WSS /hub/v1/connect │
└──────────────┬──────────────────────────┬───────────────────┘
               │ 自带模式（Embedded）：    │ 拆分模式（Split）：
               │ 同进程内嵌于 codebridged │ 独立 codebridge-hub (Linux/macOS/Win)
               │ 本地 Host 直连 mcp.sock  │ 或 codebridged hub；各 PC 主动出站 WSS
               ▼                          ▼
   ┌───────────────────────┐   ┌───────────────────────┐
   │  PC-1 (macOS)         │   │  PC-2 (Windows)       │
   │  codebridged          │   │  codebridged.exe      │
   │  ├─ Unix mcp.sock     │   │  ├─ AF_UNIX mcp.sock  │
   │  ├─ OpenAI Tunnel(保留)│  │  ├─ OpenAI Tunnel(保留)│
   │  ├─ HubLinkSupervisor │   │  ├─ HubLinkSupervisor │
   │  └─ CodeBridge.app    │   │  └─ CodeBridge.exe    │
   │     (本地显式授权/TCC) │   │     (本地显式授权)     │
   └───────────────────────┘   └───────────────────────┘
```

### 5.2 通用 MCP 协议与客户端兼容层（`internal/mcphub/compat`）

该层同时作用于 **Hub HTTP/SSE 入口** 和 **本地 `codebridged mcp-stdio`**，确保 Muse、Gemini、Claude 等客户端获得一致且规范的 MCP 体验：

1. **多传输协议与会话模型**：
   - **Streamable HTTP（主协议）**：`POST/GET/DELETE /mcp`（基于 `mcp.NewStreamableHTTPHandler`）。
     - **默认有状态模式**（架构决策：`Stateless: false`，`SessionTimeout: 30m`，活跃会话上限默认 256 并按空闲/LRU 淘汰），从而在单节点部署（自带或单 VPS 拆分）下完整支持 `Mcp-Session-Id`、`GET /mcp` 服务端 SSE 通知通道、`DELETE /mcp` 主动终止会话，以及 PC 上下线时向活跃客户端实时推送 `notifications/tools/list_changed`。
     - **可选无状态模式**（`-mcp-stateless`）：供未来多副本水平扩展使用（该模式下 `GET`/`DELETE /mcp` 按 SDK 规范返回 `405`，`/sse` 与 `mcp-stdio` 仍推送 `list_changed`，`/mcp` 客户端在下一次 `tools/list` 时获取最新目录）。
   - **Legacy HTTP+SSE（兼容回退）**：`GET /sse` + `POST /messages`（基于 `mcp.NewSSEHandler`，默认开启、可配置关闭），兼容尚未切换到 Streamable HTTP 的旧版客户端或 SDK。
   - **Local Stdio（本地升级）**：`codebridged mcp-stdio` 保留默认直连本机 `mcp.sock` 行为，同时新增：
     - 通用 Schema 规范化（默认开启，`-schema-profile universal|raw`）；
     - 可选 `-hub-url` + `-hub-token-file` 模式：将本地 stdio 桥接到指定 Hub（本地内置 Hub 或公网拆分 Hub），使 Gemini CLI、Claude Desktop、Cursor、Muse CLI 等 stdio 客户端也能直接管理多台 PC。

2. **OpenAI 专有面过滤、结果清洗与审批门控工具行为**：
   - 沿用并统一 `internal/daemon/mcpstdio.go` 中的清洗规则：
     - 在通用入口隐藏仅面向 ChatGPT Widget 的工具：`approval_decide`、`approvals_pending`、`events_wait`、`preview_*`、`phase0_*`，以及任何 `_meta.ui.visibility == ["app"]` 的工具；
     - 剥离工具定义中的专有 `_meta` 字段：`ui`、`openai/widgetAccessible`、`openai/outputTemplate`、`openai/ui`、`openai/widgetDescription`；
     - 剥离工具返回结果中的专有 `_meta` 字段：`codebridge/approval`、`codebridge/preview`、`approval_token`、`openai/outputTemplate`。
   - **审批门控工具（`browser_*` 与可选 `agent_*`）在通用远程通道（`hub:<id>`）上的行为**（已确认）：
     - 在默认 `BrowserPolicyAsk` 下，当 `hub:<id>` 主体触发需要人工审批的操作且未命中预授权时，**不返回 ChatGPT Widget 指引，也不在反向隧道中同步阻塞挂起**；改为返回客户端中立、清晰可读的非阻塞 `approval_required` 错误/提示（标明所需权限、目标站点/能力与请求 ID，引导用户在目标 PC 桌面端批准或通过预授权策略/`BrowserPolicyAllow` 放行后重试）。
     - `trusted_execution_*` 策略状态与本机预授权同步支持多 Principal，确保已预授权的 `hub:<id>` 主体可直接执行，无需每次重试。
   - **既有路径零破坏**：OpenAI `tunnel-client` 通道仍直连本机 `mcp.sock` 并使用 `d.tunnelToken`，完全不经过通用清洗层，ChatGPT Apps SDK 现有能力零回退。

3. **严格 JSON Schema 规范化（面向 Gemini / Muse 等严格校验器）**：
   - 针对 Gemini Function Calling / Vertex / AI Studio 及 Muse 等客户端在加载 MCP `tools/list` 时常见的 Schema 拒绝点，实现确定性转换器 `NormalizeToolSchema`（默认启用 `universal` profile）：
     - 移除顶层 `$schema`；
     - 展开简单的局部 `$defs` / `$ref` 引用（带循环引用保护）；
     - 将可空联合类型 `"type": ["T", "null"]` 或 `anyOf: [{"type": "T"}, {"type": "null"}]` 折平为 `"type": "T"`（并保持其非 `required`）；
     - 保证所有 `"type": "object"` 节点都显式带有 `"properties": {}`（防止 `ping`/`health` 等空参结构体被严格客户端拒收）；
     - 在 `universal` 模式下清理非必要 `additionalProperties: false`（保留安全属性描述）；
     - 保留关键约束（`type`、`description`、`enum`、`required`、`items`、`properties`）。
   - **返回内容双栈保底**：若工具仅返回 `StructuredContent` 而 `Content` 为空，通用层自动补齐 JSON 文本 `TextContent`；同时保留 `computer_observe` / `computer_action` 等多模态工具的 `ImageContent` 兄弟块不被覆盖。

4. **中立的 `Instructions` 文案**：
   - 通用入口的 `InitializeResult.Instructions` 不再硬编码“macOS”或“ChatGPT”，改为跨平台、多主机说明：
     - 多机模式下先调用 `host_list` 确认在线 PC 与操作系统，并在工具调用中通过 `host` 指定目标主机；
     - 优先使用快批原生工具（`batch_search`、`quick_outline`、`read_batch`、`apply_edits`、`run_checks`）；
     - 长耗时命令使用 `bash` 异步后台 + `shell_wait`；
     - 尊重每台 PC 本地的文件/Shell/桌面/浏览器权限边界。

---

### 5.3 鉴权体系与多 Principal 权限隔离

#### A. Hub 入站鉴权（AI 客户端 → Hub）

Hub 强制 Fail Closed——**任何 HTTP 监听地址均不允许无鉴权运行**，同时支持两种标准鉴权模式（可单开或同时开启）：

1. **OAuth 2.1（面向 Muse、Gemini、Claude.ai、ChatGPT 等云端/App 客户端）**：
   - 复用 `internal/oauthresource` 作为资源服务器校验器，发布 RFC 9728 受保护资源元数据：
     - `/.well-known/oauth-protected-resource`
     - `/.well-known/oauth-protected-resource/mcp`
     - `/.well-known/oauth-protected-resource/hosts/{host_id}/mcp`
     - 未鉴权请求返回 `401 Unauthorized` + 标准 `WWW-Authenticate: Bearer resource_metadata="..."` 质询头。
   - 支持两种 Authorization Server 模式：
     - **内置 OAuth 2.1 AS**（复用并泛化 `internal/authserver`）：支持 Authorization Code + PKCE S256、Refresh Token、RS256 JWKS、RFC 7591 动态客户端注册（DCR）、Client ID Metadata Document（CIMD）以及 RFC 8252 Loopback 回调；泛化作用域（默认 `codebridge.mcp`，兼容 `codebridge.read`）、通用化登录页品牌并支持反代终止 TLS 时的 `https://` 公网 `Issuer`。
     - **外部 OIDC / OAuth 2.1 IdP**（如 Auth0 / Keycloak / Google / Authentik）：通过 `Issuer` + `JWKSURL` + `Audience/Resource` + `AllowedSubjects` 校验 JWT，沿用 `docs/development-standards.md` §9 的完整校验矩阵。
   - **显式账号映射模式（架构决策）**：
     - `single_user`（自带模式与单用户内置 AS 的默认模式）：仅当 OAuth `sub` 命中显式 `AllowedSubjects`（或内置 AS 唯一配置用户）时映射为 `"default"` 账号；未命中一律拒绝（Fail Closed）。
     - `multi_account`（多用户内置 AS 或配置了外部 IdP / `CODEBRIDGE_OAUTH_ACCOUNT_MAP` 时的默认模式）：沿用 `internal/manager/accounts.go` 的严格租户隔离语义，未显式映射的 `sub` 直接映射到同名账号，绝不隐式落入 `"default"`。

2. **可管理 Bearer Token / API Key（面向本机 HTTP 客户端、IDE、以及偏好 Header Token 的 Muse/Gemini 接入）**：
   - 支持 `Authorization: Bearer cbk_...`（可选支持 `X-API-Key`，仅接受高熵 `cbk_` 前缀）。
   - Hub 持久化存储只保存 SHA-256 摘要（`0600` 文件），每条 Token 绑定：`token_id`、`label`、`account_id`、`scope_channel`（`local_mcp` 或 `remote_ai`）、`allow_computer`、`allowed_hosts`（可选主机白名单）、`expires_at`、`revoked_at`。
   - **`local_mcp` Token 作用域边界（架构决策）**：`scope_channel = local_mcp` 的 Bearer Token 仅允许在自带模式下访问**本机 Host**（在拆分 Hub 上拒绝签发/使用，且在自带模式开启 `-mcp-hub-accept-peers` 时也不允许路由至远端 Peer PC）；所有跨 PC 路由统一使用 `remote_ai` Token 或 OAuth 身份，保证每台目标 PC 一致执行各自的远端主体权限。
   - **本地回环防线**：本地 HTTP 监听执行严格的 `Host` 白名单（`localhost`/`127.0.0.1`/`::1` 或显式公网域名）与 `Origin` 防护（默认拒绝未知浏览器 `Origin`，防 DNS Rebinding / CSRF）。

#### B. PC 端 `codebridged` 多 Principal 解耦与共存（架构决策）

为了同时支持 OpenAI Tunnel、自带远程 Hub、拆分外连 Hub 以及本地 MCP 在同一台 PC 上并行且互不污染权限：

1. `codebridged` 启动时在内存中为内部各通道签发**彼此独立的每次启动随机 Bearer Secret**（绝不共享、绝不泄露给无关子进程）：
   - `d.tunnelToken` → 仅传给 OpenAI `tunnel-client` → `CallerRemoteAI`，Principal = `"tunnel:" + ControlPlaneTunnelID`（**与现有行为 100% 一致**）。
   - `d.embeddedHubToken` → 仅由 `codebridged` 进程内 **Embedded Hub 远程入口** 持有 → `CallerRemoteAI`，Principal = `"hub:embedded:" + localHubID`（`localHubID` 首次启用时生成并持久化于 `<data-dir>`）。
   - `d.splitHubToken` → 仅由 `codebridged` 进程内 **HubLinkSupervisor（拆分外连）** 持有 → `CallerRemoteAI`，Principal = `"hub:" + remoteHubID`（`remoteHubID` 由目标拆分 Hub 在 `register_ok` 握手中下发并固定写入 `<data-dir>/hub-link.json`；**切换连接另一个拆分 Hub 时 `remoteHubID` 改变，强制本机重新授权**，与 `tunnel:<ControlPlaneTunnelID>` 安全模型完全一致）。
   - 无 Bearer Token（同 UID Unix Socket）：`mcp-stdio` 与 **Embedded Hub 本地回环 `local_mcp` 通道** → `CallerLocalMCP`，Principal = `"uid:<uid>:local_mcp"`。
2. **上下文传播 Principal**：
   - `internal/daemon/ingress.go` 在 `ingressAuth` 中校验 Token 归属后，向 `r.Context()` 写入 `CallerClass` 与 `CallerPrincipal{ID, Label}`。
   - 升级 `d.nativeFilePrincipal` 为上下文感知解析 `d.resolvePrincipal(ctx, class)`，并允许 Host IPC 权限管理接口按显式 `principal_id` 查询、授予与撤销；同时在 `mcpToolAuditMiddleware` 中把 `principal_id` 写入 `mcp_tool_calls`（schema v15）。
   - 未配置 OpenAI Tunnel 但配置了通用 Hub 时，桌面端权限管理直接针对活跃的 `hub:...` 主体工作，不再报错 `remote_principal_unconfigured`。
3. **Computer Use 最小权限防线**：
   - `local_mcp` 默认仍禁用 `computer_*`（需本机显式 `-allow-computer` 开启，且受 `NativeComputerGrant` + macOS App TCC 双重门控）；
   - 通用远程 Hub 通道同样受 Token/Link `allow_computer` + 本机 `NativeComputerGrant` + App TCC + InputArbiter 人工抢占多重约束。

---

### 5.4 多 PC 管理与工具路由

#### A. Host 注册与生命周期

每台接入 Hub 的 PC 维护一份元数据视图（不含源码）：
- `host_id`：稳定标识符（用户可读别名如 `macbook-pro`、`win-workstation`，未指定时由主机名规范化或生成 `host_<short>`）
- `name`、`os`（`darwin`/`windows`）、`arch`（`arm64`/`amd64`）、`daemon_version`
- `account_id`（来自 Hub 持久化 `authstore`，绝不信任客户端自报）
- `online`、`connected_at`、`last_seen`、`is_local`
- `capabilities`：在线时从该 PC 同步的已清洗工具列表摘要与能力标记（`files`、`shell`、`browser`、`computer`）

#### B. 面向 AI 的多 PC 工具路由机制

1. **Hub 内置主机发现工具**：
   - `host_list`（只读、幂等）：列出当前鉴权账号下所有已注册 PC 的 `host_id`、`name`、`os`、`arch`、`online`、`is_default`、`daemon_version`、`tool_count`、`capabilities`、`last_seen`。
2. **并集工具目录 + 注入可选 `host` 参数**（避免工具数爆炸，支持并行调用）：
   - Hub 动态汇总当前账号所有在线 PC 的已清洗工具并集（工具总数维持在 ~25–35 个，不随 PC 数量线性增长）；
   - 给每个转发工具的 `InputSchema` 注入一个可选字段：`host` (`string`, optional)——目标 PC 的 `host_id` 或唯一 `name`（来自 `host_list`）。
   - **目标主机解析规则（确定性 + Fail Closed）**：
     1. 若访问的是单机限定端点 `/hosts/{host_id}/mcp`（或 `/hosts/{host_id}/sse`）：强制路由到 `{host_id}`（忽略或拒绝异机 `host` 参数，越权直接拒绝）；
     2. 否则，若调用参数带了 `host`：在当前 `account_id` 可见范围内按 `host_id` 精确匹配（或唯一不区分大小写的 `name` 匹配）；不存在、重名歧义或离线时，返回清晰的 MCP 工具错误并附上当前在线主机列表；
     3. 若调用参数未带 `host`：
        - 若当前账号仅 **1 台** PC 在线，或配置了显式 `default_host` 且其在线 → 自动路由至该 PC；
        - 若 **0 台**在线 → 返回 `no_online_hosts`；
        - 若 **≥2 台**在线且无显式默认主机 → **Fail Closed**，返回明确提示错误要求指定 `host` 并列出所有在线 `host_id` 与 OS，防止误在错误电脑上执行操作。
   - 转发给目标 PC 前，Hub **剥离注入的 `host` 字段**，使目标 `codebridged` 收到与单机完全一致的原始参数。
   - **动态变更通知**：PC 上线/下线导致并集工具变化时，向活跃有状态 `/mcp`、`/sse` 与 `mcp-stdio` 会话推送 `notifications/tools/list_changed`。
3. **跨机工具兼容性边界**：
   - 若某台 PC（如 Windows 无 `computer_*`）未声明被调用的工具，Hub 在路由前即快速返回明确的能力不支持错误，不发起无效转发。

---

### 5.5 反向 MCP 隧道协议（PC `codebridged` → Hub）

#### A. 传输层选择（架构决策）

选用**单端口 HTTPS/WSS WebSocket（`GET /hub/v1/connect`）**复用 Hub 的同一个 HTTP/HTTPS 监听端口：
- 在 Caddy、Nginx、Cloudflare Tunnel、Tailscale Funnel、frp 及企业代理环境下，单端口 HTTP/1.1 WebSocket Upgrade 无需第二端口、无需额外 `h2c` 配置，自带模式与拆分模式完全共享同一单端口形态。
- **TLS 规则**：远程 URL 强制 `wss://` 并校验证书；`ws://` 仅允许 loopback 地址，或需显式开启 `-hub-link-insecure-lan` 才允许局域网明文开发。支持 `HTTPS_PROXY` / 显式代理参数。

#### B. 认证与握手流程

1. **首次注册（Enrollment）**：
   - 管理员在 Hub（CLI 或 loopback Admin API）创建短生命周期一次性注册码（`enr_...`，复用 `internal/authstore`）。
   - PC 端 `codebridged` 建连后首帧发送 `register`（携带 `host_id`、`name`、`os`、`arch`、`daemon_version`、`enrollment_code`）。
   - Hub 校验并消费注册码，签发高熵持久设备凭证 `dev_...`（Hub 侧仅持久化 SHA-256 哈希），并在 `register_ok` 中返回 `(device_credential, hub_id, hub_name, account_id)`。
   - PC 端将 `dev_...` 原子写入 `0600` 凭证文件（`<data-dir>/hub-link-cred.json`），将非密钥元数据（`hub_url`、`hub_id`、`host_id`、`host_name`、`cred_file`）写入 `<data-dir>/hub-link.json`。后续所有重连均使用 `(host_id, device_credential)` 认证，并校验返回 `hub_id` 与固定值一致（防止目标被静默替换为另一 Hub）。
2. **工具目录同步与多路复用**：
   - 握手成功后，PC 端通过本机 `mcp.sock`（携带 `d.splitHubToken`）拉取自身已清洗的 `tools/list`，发送 `catalog_sync` 给 Hub。
   - 后续在同一条连接上按 `call_id` 双向多路复用标准 MCP 调用：
     - Hub → PC：`mcp_list_tools`、`mcp_call_tool`（携带 `call_id`、超时、`tool_name`、剥离 `host` 后的 `arguments`）、`mcp_cancel`（客户端取消/超时时立即通知 PC 取消本机执行上下文）、`ping`；
     - PC → Hub：`mcp_list_tools_result`、`mcp_call_tool_result`、`catalog_sync`、`pong`。
3. **可靠性与防 DoS 边界**：
   - 心跳保活：每 20s 一次心跳，45s 无响应判定死链并断开清理；
   - 断连快速失败：PC 断连瞬间，Hub 立即将其标记为离线并让该 PC 所有在途 `pendingCalls` 立即失败返回；
   - 同 `host_id` 顶替重连：新连接通过凭证验证后接管会话，关闭旧连接并清理旧在途请求；
   - 吊销与轮换：在 Hub 吊销设备时立即断开活跃连接并拒绝重连；
   - 有界流控：单帧上限 4 MiB、单机最大并发调用数（默认 16）、全局最大并发数（默认 64）、退避重连（`2s` → `60s`，稳定运行 5 分钟后重置计数器，行为与 `TunnelSupervisor` 一致）。

---

### 5.6 部署形态、CLI 与桌面端集成

#### A. 两种 Server 部署形态

1. **自带模式（Embedded in `codebridged run`）**：
   - 通过配置/标志或桌面端开关启用：
     - `-mcp-http-listen`（默认空=关闭；开启建议 `127.0.0.1:8090`）
     - `-mcp-public-url`（对外公网 URL，配合 Cloudflare Tunnel / Tailscale Funnel / Caddy 时用于生成 OAuth 元数据与回调地址）
     - `-mcp-auth-mode`（`bearer` | `oauth` | `both`，默认 `bearer`）
     - `-mcp-oauth-*`（复用现有 `CODEBRIDGE_OAUTH_*` / `CODEBRIDGE_AS_*` 环境变量体系）
     - `-mcp-hub-accept-peers`（布尔值，默认 `false`；开启后本机自带的 Hub 也能接受其他受管 PC 反向连入）
     - `-mcp-stateless`（布尔值，默认 `false`）
   - 内置一个本地环回 `local_mcp` Bearer Token 供本机 HTTP 客户端直连本机；若配置了公网 OAuth 或远程 `remote_ai` Bearer Token，远程请求路由为本机 `remote_ai`（Principal = `"hub:embedded:<localHubID>"`）。

2. **拆分模式（Standalone `codebridge-hub` / `codebridged hub`）**：
   - 新增独立入口 `cmd/hub`（编译产物 `bin/codebridge-hub`，纯 Go `CGO_ENABLED=0`，支持 Linux / macOS / Windows）并在 `codebridged` 中暴露同源子命令 `codebridged hub`，底层 100% 调用 `internal/mcphub`。
   - 提供配套 `deploy/Dockerfile.hub` 与 `deploy/Caddyfile.hub`（单端口反代：公网开放 `/mcp`、`/sse`、`/messages`、`/hosts/*/mcp`、`/hosts/*/sse`、`/.well-known/*`、`/authorize`、`/token`、`/register`、`/jwks.json`、`/hub/v1/connect`、`/healthz`；`/admin/*` 在公网反代返回 404，仅监听本机回环 + Admin Bearer Token）。
   - 提供完整 Hub 运维子命令与回环 Admin API：
     - `enroll create`（生成一次性 PC 注册码）
     - `hosts list | revoke | rotate`（管理已注册 PC）
     - `tokens create | list | revoke`（管理 AI 客户端 Bearer Token）
     - `doctor`（检查 OAuth 元数据、受保护资源发现、在线 PC 与 Schema 兼容性）

3. **PC 端连接拆分 Hub（`codebridged` Outbound Link）**：
   - 支持 CLI/Env（`-hub-url`、`-hub-host-id`、`-hub-host-name`、`-hub-cred-file`）以及持久化覆盖文件 `<data-dir>/hub-link.json`（与 `tunnel.json` 完全对称：重启保留、App 升级不丢失、不存明文密钥只存路径引用）。

#### B. Host IPC 与 macOS / Windows 桌面端升级（聚焦单机连接与本机权限）

1. **新增能力门控的 Host IPC 方法**（按能力协商 Fail Closed）：
   - `hub.status` / `hub.configure` / `hub.disconnect`：查看、配对（输入 Hub URL + 一次性注册码 + 本机名称）、切换或断开拆分 Hub 外连；
   - `hub.embedded_status` / `hub.embedded_configure` / `hub.token_rotate`：启停本机自带 HTTP MCP 服务（监听端口、公网 URL、Peer 接入开关）、查看状态、轮换并复制本地 Bearer Token / 客户端配置 JSON。
   - 多机 Hub 管理员操作（签发 PC 注册码、查看/吊销其他 PC、多 Token 增删、OAuth 用户/IdP 配置）明确归属 `codebridged hub` / `codebridge-hub` CLI 与回环 Admin API，不膨胀进桌面端 GUI。
2. **多 Principal 权限与活动记录升级**（macOS `CodeBridge.app` + Windows `CodeBridge.exe`）：
   - 升级 `native_files_trust_status`、`native_shell_trust_status`、`native_computer_trust_status`、`trusted_execution_*` 及对应授权/撤销接口，支持可选 `principal_id` 参数并返回当前所有已配置通道的主体列表：
     - **Local MCP**（`uid:<uid>:local_mcp`）
     - **Embedded MCP Hub**（`hub:embedded:<localHubID>`，启用自带远程时出现）
     - **Remote MCP Hub**（`hub:<remoteHubID>`，配对拆分 Hub 时出现）
     - **OpenAI Secure Tunnel**（`tunnel:<id>`，配置了 OpenAI Tunnel 时出现）
   - 桌面端“权限与安全”页可分主体查看、授予与一键撤销 Files / Shell / Desktop 授权；“活动记录”筛选器基于 schema v15 的 `principal_id` 区分不同通道来源。
3. **桌面端“连接”页升级**：
   - **本地 MCP**：一键复制 `mcp-stdio` JSON（注明支持 Claude / Cursor / Codex / Gemini CLI / Muse / Antigravity）+ 启停“本地自带 HTTP MCP”并一键复制 URL 与 Bearer Header 配置；
   - **通用远程 MCP（多 PC Hub 连接）**：输入 Hub 地址 + 一次性注册码 + 本机显示名完成配对，展示连接状态、Hub ID、Host ID，支持切换或断开；
   - **OpenAI Secure MCP Tunnel**：保留原卡片，可与通用远程 MCP 同时运行。

---

## 6. 分阶段交付边界（高层切片）

为保证每阶段可独立验证与回归，实施拆分为四个垂直切片（具体任务清单与测试步骤将在文档批准后的实施计划中展开）：

1. **Slice 1 — V2 多 Principal 解耦、Schema v15、通用兼容层与增强 `mcp-stdio`**：
   - `codebridged` 上下文 Principal 解析、独立内部 Token（`tunnelToken` / `embeddedHubToken` / `splitHubToken`）、通用远程通道非阻塞 `approval_required` 与 `trusted_execution_*` 多 Principal 支持；
   - 增量 SQLite schema v15（`mcp_tool_calls.principal_id` + 备份迁移与回归测试）；
   - `internal/mcphub/compat`（OpenAI 元数据过滤、Gemini/Muse JSON Schema 规范化、双栈返回内容保底、中立 Instructions）与增强版 `codebridged mcp-stdio`。
2. **Slice 2 — 统一 `internal/mcphub`（有状态 Streamable HTTP + SSE + OAuth 2.1/Bearer）与自带模式**：
   - 复用并泛化 `internal/authserver` / `internal/oauthresource`（含显式 `single_user`/`multi_account` 账号模式）+ 可吊销 Bearer Token 存储（含 `local_mcp` 本机限定规则）；
   - `codebridged run` 内置可选 HTTP/OAuth Hub，补齐认证矩阵、会话淘汰、DNS Rebinding/Origin 防护测试。
3. **Slice 3 — 单端口反向 MCP 隧道、多 PC 路由与拆分 Server（`codebridge-hub` / `codebridged hub`）**：
   - `/hub/v1/connect` 双向多路复用 WSS 链路（`hub_id` 固定校验、心跳、取消、断连快败、并发上限）+ `HubLinkSupervisor` + `authstore` 设备注册/轮换/吊销；
   - `host_list` + 动态并集工具与可选 `host` 注入（含多机省略 `host` Fail Closed 校验）+ `/hosts/{host_id}/mcp` + `notifications/tools/list_changed` + `mcp-stdio -hub-url`；
   - `cmd/hub`（`CGO_ENABLED=0` 跨平台）、`deploy/Dockerfile.hub`、`deploy/Caddyfile.hub`、运维子命令与多 PC 并发集成测试。
4. **Slice 4 — macOS & Windows 桌面端 UI 集成与文档同步**：
   - 新增 Host IPC 方法与多 Principal 权限/活动过滤接口；
   - 更新 `CodeBridge.app`（SwiftUI）与 `CodeBridge.exe`（WebView2）的连接卡片与分主体权限/活动界面；
   - 同步 `README.md`、配置示例、客户端接入指南（Muse / Gemini / Claude / Cursor / Antigravity）与全套 CI 门禁验证。

---

## 7. 决策归属与留给实现者的空间

### 7.1 用户已确认决策
- 采用**方案一**：统一 `internal/mcphub` 核心 + V2 反向 MCP 隧道，在 V2 上同时升级本地与远程双通道，支持 Server 自带/拆分双形态及多 PC 管理。
- **受管 PC 范围（1A）**：本期受管 PC 覆盖 **macOS + Windows**；Linux 本期仅用于部署独立拆分的 `codebridge-hub` 网关，无头 Linux 受管 PC 留作后续独立里程碑。
- **远程审批门控工具行为（2A）**：通用远程 Hub 调用 `browser_*`（及可选 `agent_*`）走**非阻塞本地审批提示 + 预授权/批准后重试**，不在反向隧道挂起等待，本期不在 Windows 新增审批弹窗 UI。
- **桌面端 UI 边界（3A）**：macOS / Windows 桌面端聚焦**本机连接配置与分主体权限管理**；多机 Hub 管理员操作（注册码、吊销他机、多 Token、OAuth 用户）归属 CLI 与回环 Admin API。

### 7.2 架构师已定稿决策（请审阅确认）
1. **单端口 WSS 反向隧道（`/hub/v1/connect`）**：复用 Hub 主 HTTP/HTTPS 端口，兼容 Caddy / Nginx / Cloudflare Tunnel / Tailscale Funnel / frp 零额外端口配置。
2. **多 PC 路由策略**：`host_list` + 注入可选 `host` 参数（单机在线自动默认，多机在线且无默认主机时 Fail Closed 报错提示）+ `/hosts/{host_id}/mcp` 单机直连 URL。
3. **跨 Hub 主体隔离与三通道共存**：拆分 Hub 签发并固定 canonical `hub_id`（切换 Hub 强制重新授权），`codebridged` 为 OpenAI Tunnel、自带远程 Hub、拆分外连 Hub 签发独立内部 Token，四者（含 `local_mcp`）可同时运行且权限零串扰。
4. **有状态 Streamable HTTP 默认开启**：`/mcp` 默认 `Stateless: false`（带 30m 超时与 256 会话上限），完整支持 `POST/GET/DELETE /mcp` 与实时 `notifications/tools/list_changed`，并保留 `-mcp-stateless` 供多副本场景选用。
5. **增量 SQLite Schema v15**：全部授权表零变更；仅对 `mcp_tool_calls` 做前向增量迁移增加 `principal_id` 字段及索引，以支持活动记录按主体精准筛选。
6. **`local_mcp` Token 作用域与 OAuth 账号模式**：`local_mcp` Bearer Token 严格限定仅访问自带模式本机 Host（不可跨机路由）；OAuth 通过显式 `single_user` / `multi_account` 模式兼顾个人开箱即用与多租户 Fail Closed 隔离。
7. **Hub 仅代理标准 MCP 工具面**：`message_post` / `message_get` 正常跨 Hub 多机可用；非标准 Webhook `events/*` 留在直连 `mcp.sock` / OpenAI Tunnel 路径。
8. **HTTP 强制鉴权与默认 `universal` Schema 规范化**：所有 HTTP 入口均不允许无鉴权运行；通用入口默认开启 Gemini/Muse 兼容 Schema 规范化，OpenAI Tunnel 原样不动。

### 7.3 留给实现者（Builder）决定的细节
- `/hub/v1/connect` 底层 WebSocket Go 实现库选择（优先评估零新依赖纯 Go 实现或通过 `govulncheck` 的 `github.com/coder/websocket`）；
- `internal/mcphub` 内部子包与文件拆分方式、反向链路 JSON 帧具体字段名与错误码定义；
- 独立 `codebridge-hub` 与 `codebridged hub` 的 CLI flag 命名细则（遵守 `CODEBRIDGE_` 环境变量前缀规范）；
- macOS SwiftUI 与 Windows WebView2 中新增连接卡片、主体切换与活动筛选控件的视觉排版细节（沿用现有设计语言）。
