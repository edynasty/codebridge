# CodeBridge V2 Plugin（v1.0.16）

ChatGPT 插件与 Codex 兼容包，共用同一组 V2 Skills；V2 MCP 连接绑定到现有 `asdk_app_6acecc3b5d488191912cbdf8414eacf2`。


## V1 vs V2 connection identity (do not confuse the endpoints)

- **V1 App binding:** `asdk_app_6ab63d167fbc819180d2386919fa3370` (historical).
- **V2 App binding:** `asdk_app_6acecc3b5d488191912cbdf8414eacf2` (the installed V2 ChatGPT plugin).
- **Verified V2 live route:** ChatGPT → OpenAI Secure MCP Tunnel → Mac `tunnel-client` → authenticated local Unix-domain-socket MCP ingress → `codebridged`. `health` reports `caller_class=remote_ai`, and the daemon does not expose its MCP ingress through a public TCP listener.
- **Legacy/public URL caveat:** `https://cb.edynasty.asia/mcp` still appears in the V1 source and the V2 portable `mcp.json` / `.mcp.json` compatibility manifests. Its presence does **not** establish that a third-party HTTP client using that URL reaches V2, or that it shares the authenticated V2 App/Tunnel route.
- For Muse or other third-party clients, independently validate the endpoint authentication, target daemon version, tool list and principal isolation before granting access; do **not** reuse an OpenAI Tunnel secret or assume that an OAuth discovery endpoint proves V2 routing.
- Plugin Creator can update skills and support documentation, but not existing App binding, MCP transport configuration, or presentation. The compatibility URL is deliberately **not claimed to have been removed**; changing the actual App connection requires a separate supported App-side operation.


## Client compatibility

The V2 ChatGPT integration uses its existing App binding and secure outbound MCP Tunnel. The portable manifest continues to declare a legacy public HTTPS URL for packaging compatibility; that URL is not a verified third-party route to V2. This plugin does not set `requires_local_executor: true`. Packaged plugin Skills are intended for ChatGPT Chat/Work on web, desktop, and mobile. The connected Mac is the execution host. Live desktop preview and Computer interactions can still depend on the current client’s UI support and macOS privacy permissions; a surface-specific limitation must not be treated as a desktop-only restriction for the entire plugin.

## Included V2 Skills

- `codebridge-setup` — connection health, registered project discovery, and setup.
- `codebridge-projects` — project registration and project-bound sessions.
- `codebridge-code` — fast batched file inspection (`batch_search`, `quick_outline`, `read_batch`), multi-file edits (`apply_edits`), and concurrent builds/tests (`run_checks`).
- `codebridge-agent` — policy notice: local coding-agent delegation (`omp`, `opencode`, `codex`, `agent_*`) is temporarily disabled by default (`-enable-agent-tools` / `CODEBRIDGE_ENABLE_AGENT_TOOLS=1` opt-in).
- `codebridge-browser` — managed browser sessions and authorized navigation/actions.
- `codebridge-desktop` — display discovery, Computer sessions, and live preview with explicit authority checks.
- `codebridge-messaging` — bidirectional messaging via MCP Events (`host.message`) and inbound host messaging tools (`message_post`, `message_get`).

The V1-only `codebridge-ops`, `codebridge-write`, and `codebridge-subagent` workflows are intentionally not included in this V2 package; they remain in the separate V1 source directory.

## Source of truth

This directory is the source package. `tools/pluginpack` overlays only the deployment endpoint, app ID, and version. Do not edit a generated ZIP directly. Keep the portable and Codex MCP transports distinct: root `mcp.json` uses `streamable-http`; `.mcp.json` uses `http`.

## Build V2

From the CodeBridge repository root (the `MCP_URL` below is a **legacy/portable compatibility setting**, not V2 App/Tunnel discovery):

```bash
make plugin-v2 \
  MCP_URL=https://cb.edynasty.asia/mcp \
  APP_ID=asdk_app_6acecc3b5d488191912cbdf8414eacf2 \
  PLUGIN_V2_OUT=dist/codebridge-plugin-v2-1.0.16.zip
```

The app binding is optional (`required: false`) so Skills can still be available when the connector is not connected; MCP-backed actions still require a working connection and its authorization.

## Local authorization surfaces

The signed Mac App authorizes each capability independently; there is no Trusted Execution window and no capability requires one.

- **Shell Access…** (main menu) — one principal-bound grant for native `bash` as the daemon's macOS user, until revoked from the same menu item. Without it `bash` returns `native_shell_grant_required`. The grant is not a sandbox and does not widen Files, Agent, Browser or Desktop Access.
- **Files Access…** (Settings & Diagnostics → Advanced Permissions) — exact roots and actions.
- **Desktop Access…** — one persistent principal-bound Computer authorization, reused across ComputerSessions until revoked.
- **Agent / Browser** — their own approval decisions and grants.

A previously deployed schema-11 policy is still enforced by the daemon until it expires or is revoked, but no current App surface creates a new one. Never instruct a user to open or configure a Trusted Execution window.

## Verify

```bash
make verify-plugin-v2 \
  PLUGIN_V2_OUT=dist/codebridge-plugin-v2-1.0.16.zip
```

Live MCP verification is optional and runs only when `CODEBRIDGE_AS_ADMIN_PASSWORD` is supplied. Never put credentials in the package or documentation.

## 本地 Coding Agent 禁用说明（v1.0.16）

为避免长连接不稳定时由 ChatGPT 主动拉起本地长耗时 Agent，daemon 默认禁用 `agent_start` / `agent_status` / `agent_result` / `agent_cancel` / `runs_list` / `events_wait`（可通过 `-enable-agent-tools` 或 `CODEBRIDGE_ENABLE_AGENT_TOOLS=1` 显式重新开启）。代码任务统一使用高效率批处理工具 `batch_search`、`quick_outline`、`read_batch`、`apply_edits`、`run_checks` 直接完成。详见 `skills/codebridge-code/SKILL.md` 与 `skills/codebridge-agent/SKILL.md`。

当前目标发布版本为 1.0.16。线上版本与发布编号以 Plugin Creator 回读为准；本地全量 ZIP 与线上增量 overlay 的历史 presentation / app binding 不完全相同，二者不可盲目互相覆盖。

ChatGPT 插件的“管理”按钮由 ChatGPT 客户端、账户权限和插件安装/所有权界面决定；`plugin.json` 不提供可强制显示的通用管理按钮开关。插件设置/连接位于 ChatGPT 设置 → Plugins（部分界面为 Apps）；个人创建的插件也可从插件目录的 Personal / Created by me 入口访问。网页版与移动端显示可能不同。
