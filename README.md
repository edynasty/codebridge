# CodeBridge

**CodeBridge V2** connects AI clients (ChatGPT via OpenAI Secure MCP Tunnel, or local MCP clients such as Claude Desktop, Cursor, Codex, and Antigravity via stdio) to your real macOS development environment — with explicit local authorization, batched low-latency code tools, async shell execution, bidirectional MCP messaging, desktop observation/control, and live session telemetry.

> **V2 Native-Host Architecture (Primary):** Single per-user LaunchAgent (`codebridged`, Go) + signed macOS menu-bar host adapter (`CodeBridge.app`, Swift). No public TCP listener and no self-hosted server required.
>
> Looking for the legacy Linux/cross-platform self-hosted Manager + Client stack? See [Legacy V1 (Self-Hosted Manager + Client)](#legacy-v1-self-hosted-manager--client) and [docs/v2/README.md](docs/v2/README.md) ([中文设计索引](docs/v2/README.zh-CN.md)).

---

## Quick Install with an AI Coding Agent (AI 自主安装提示词)

Want your own AI coding agent (Claude Code, Codex, Antigravity, Cursor, etc.) to install and configure CodeBridge on your Mac automatically? Copy the prompt below and send it directly to your AI agent.

### 中文版提示词（推荐直接复制给你的 AI）

````text
请帮我在当前这台 Mac 上自主下载、编译、签名、安装、配置并验证 CodeBridge V2（仓库：https://github.com/edynasty/codebridge.git）。

请严格按以下阶段执行，不要猜测或编造不存在的命令/参数，也不要绕过 macOS 代码签名、TCC 或本地授权检查。

### 阶段 0：先检查环境并向我确认 2 个问题
先只读探测本机环境：
1. 系统与芯片：`sw_vers && uname -m`（需要 macOS 13+）
2. 工具链：`go version`（需要 Go 1.26.9+ 且 CGO 可用）、`swift --version`、`xcode-select -p`、`git --version`、`which rg`
3. 签名证书：`security find-identity -v -p codesigning`
4. 是否已有 CodeBridge 源码目录或已安装 `/Applications/CodeBridge.app`、`~/Library/Application Support/CodeBridge/bin/codebridged`

然后简洁汇报环境结果，并只问我以下问题（如果信息已齐就直接进入阶段 1）：
- **仓库存放路径**（默认 `~/Projects/codebridge` 或当前目录）
- **接入方式**：
  - A. 仅本地 MCP 客户端（Claude Desktop / Cursor / Codex / Antigravity，走 `codebridged mcp-stdio`，无需外网或隧道）
  - B. 远程接入 ChatGPT（走 OpenAI Secure MCP Tunnel，需要你提供本机 `tunnel-client` 路径，稍后在 App 界面填入 Tunnel ID 与 Runtime Key）
  - C. 两者都要

### 阶段 1：拉取代码与校验前置条件
1. 若目标目录不存在则 `git clone https://github.com/edynasty/codebridge.git <DIR>`；若已存在且工作区干净，按需更新到 `main`。
2. 若缺少 Go 1.26.9+ 或 Xcode Command Line Tools，先指导我安装（例如 Homebrew `brew install go`、`xcode-select --install`；可选 `brew install ripgrep` 加速搜索）。
3. 运行 `bash desktop/macos/Building/check-signing-identity.sh` 检查真实签名身份（`Apple Development` 或 `Developer ID Application`）：
   - **若检测到有效证书**：继续完整签名安装流程。
   - **若没有有效证书**：**暂停并明确告知我**如何免费创建一个 Apple Development 证书（打开 Xcode → Settings → Accounts → 登录 Apple ID → Manage Certificates → 点击 `+` 添加 `Apple Development`），等我完成后重新检测；如果我明确只需要纯本地无 App/无 TCC 的 `codebridged` 测试模式，再说明 `--unsigned-dev` 或直接运行 `codebridged` 的限制后再执行。绝不使用 ad-hoc 签名冒充可信构建。

### 阶段 2：编译、签名并安装 CodeBridge.app
在仓库根目录执行：
```bash
REV="$(git rev-parse --short HEAD)"
make build-daemon VERSION="0.1.0-${REV}"
bash desktop/macos/Building/build-app.sh --build-number "${REV}" --daemon bin/codebridged
```
确认 `desktop/macos/build/CodeBridge.app` 签名校验通过后安装并启动：
```bash
# 如已有旧版 CodeBridge.app 运行，先温和退出 UI 进程（不要粗暴删除 runtime.db 数据）
osascript -e 'tell application "CodeBridge" to quit' 2>/dev/null || true
rm -rf /Applications/CodeBridge.app
ditto desktop/macos/build/CodeBridge.app /Applications/CodeBridge.app
open -a /Applications/CodeBridge.app
```

### 阶段 3：安装外部后台守护进程（人工确认点）
`codebridged` 必须由已签名的 `CodeBridge.app` 安装到 app bundle 外部（`~/Library/Application Support/CodeBridge/bin/codebridged`）并注册 per-user LaunchAgent（`~/Library/LaunchAgents/com.codebridge.daemon.plist`），以保证 `computer_tcc.safe=true`。

请指导我在菜单栏点击 **CodeBridge 图标 → 设置与诊断 → 后台服务：安装 / 更新…**（英文界面：**Settings & Diagnostics → Background Service: Install / Update…**），等我确认完成后，执行验证：
```bash
~/Library/Application\ Support/CodeBridge/bin/codebridged ctl health
```
必须确认返回 JSON 中 `status` 为 `"ok"` 且 `computer_tcc.safe` 为 `true`。

### 阶段 4：按我选择的接入方式完成配置
- **若选择本地 MCP（A 或 C）**：
  - 为我的本地 MCP 客户端生成（或在我确认后写入）stdio 配置：
    - `command`: `$HOME/Library/Application Support/CodeBridge/bin/codebridged`
    - `args`: `["mcp-stdio"]`（如需要本地桌面控制工具，再询问我是否追加 `"-allow-computer"`）
- **若选择远程 ChatGPT 隧道（B 或 C）**：
  1. 确认本机 OpenAI `tunnel-client` 二进制的绝对路径（例如 `~/Library/Application Support/CodeBridge/vendor/tunnel-client/tunnel-client` 或我指定的路径），确保可执行权限。
  2. 在 `~/Library/LaunchAgents/com.codebridge.daemon.plist` 的 `EnvironmentVariables` 中配置 `CODEBRIDGE_TUNNEL_BINARY` 为该绝对路径；如本机需要代理访问外网，按需在 `ProgramArguments` 追加 `-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:<端口>`。用 `plutil -lint ~/Library/LaunchAgents/com.codebridge.daemon.plist` 校验后重载服务：
     ```bash
     launchctl bootout "gui/$(id -u)/com.codebridge.daemon" 2>/dev/null || true
     launchctl bootstrap "gui/$(id -u)" ~/Library/LaunchAgents/com.codebridge.daemon.plist
     launchctl kickstart -k "gui/$(id -u)/com.codebridge.daemon"
     ```
     （注意：不要修改 plist 中已有的 `CODEBRIDGE_APP_TEAM_ID` 和 `CODEBRIDGE_APP_BUNDLE_ID`，也不要把 API Key 写进 plist 或聊天记录。）
  3. **人工输入点**：请指导我打开菜单栏 **CodeBridge → 设置与诊断 → 隧道 / 连接目标…**（**Settings & Diagnostics → Tunnel / Connection Target…**），由我亲自填入自己的 Tunnel ID 和 Runtime Key 并保存（应用会以 `0600` 权限持久化，且仅热重启 `tunnel-client`）。
  4. 等我保存后执行验证：
     ```bash
     ~/Library/Application\ Support/CodeBridge/bin/codebridged tunnel doctor
     ~/Library/Application\ Support/CodeBridge/bin/codebridged ctl health
     ```
     确认 `tunnel.state` 为 `"running"`。
  5. 如果我需要生成 ChatGPT / Codex V2 插件包，不要运行写死了原作者 App ID 的 `make plugin-v2`，请改用：
     ```bash
     go run ./tools/pluginpack \
       --package-dir deploy/agent-plugin-v2 \
       --mcp-url "<我的_MCP_ENDPOINT_URL>" \
       --app-id "<我的_CHATGPT_APP_ID>" \
       --out dist/codebridge-plugin-v2.zip
     ```

### 阶段 5：本地权限引导（严格人工授权）
提醒并引导我按需在菜单栏 **CodeBridge** 中手动开启所需能力（绝不尝试脚本绕过授权或篡改 macOS TCC 数据库）：
- **文件权限**：`设置与诊断 → 高级权限设置 → 文件权限…`（`Settings & Diagnostics → Advanced Permissions → Files Access…`）
- **Shell 权限**：`Shell 权限…`（`Shell Access…`）
- **项目目录**：`我的项目…`（`My Projects…`）
- **桌面控制（可选）**：`桌面访问…`（`Desktop Access…`），并在 macOS 系统设置中仅向 `CodeBridge.app` 授予「屏幕录制」（只读观察）和「辅助功能 / 输入监控」（交互操作）权限。注意：不要给 `codebridged` 授予桌面/辅助功能 TCC 权限。
- **消息通道（可选）**：菜单栏 `消息通道…`（`Messages…`）可与 ChatGPT / Dot / subagent 双向收发 `host.message` 事件。

### 安全红线与收尾输出
- 绝不向我索要或打印 API Key、Token 等敏感凭据；绝不执行 `git push`；绝不绕过签名或 TCC。
- 完成后输出一份简洁的验收清单：已安装的 `codebridged` 与 `CodeBridge.app` 版本、`ctl health` 关键字段、本地 MCP / Tunnel 连接状态，以及剩余需要我手动点击授权的项目。
````

<details>
<summary><strong>English Version Prompt (Click to expand & copy)</strong></summary>

````text
Please autonomously clone, build, sign, install, configure, and verify CodeBridge V2 on this Mac from https://github.com/edynasty/codebridge.git.

Follow every phase strictly. Do not fabricate flags or commands, and never bypass macOS code signing, TCC, or local authorization boundaries.

### Phase 0: Environment Check & Minimal Questions
Run read-only checks first:
1. OS & architecture: `sw_vers && uname -m` (requires macOS 13+)
2. Toolchain: `go version` (requires Go 1.26.9+ with CGO), `swift --version`, `xcode-select -p`, `git --version`, `which rg`
3. Signing identities: `security find-identity -v -p codesigning`
4. Existing checkout or install at `/Applications/CodeBridge.app` and `~/Library/Application Support/CodeBridge/bin/codebridged`

Report your findings concisely and ask only what is not yet known:
- Target repository directory (default `~/Projects/codebridge` or current working directory)
- Connection mode:
  - A. Local MCP client only (Claude Desktop / Cursor / Codex / Antigravity via `codebridged mcp-stdio`, no tunnel required)
  - B. Remote ChatGPT via OpenAI Secure MCP Tunnel (requires local `tunnel-client` binary path, plus user-entered Tunnel ID & Runtime Key in the App UI)
  - C. Both

### Phase 1: Repository & Signing Prerequisites
1. Clone `https://github.com/edynasty/codebridge.git` into the chosen directory (or update `main` if already present and clean).
2. If Go 1.26.9+ or Xcode Command Line Tools are missing, guide me to install them (`brew install go`, `xcode-select --install`; optional `brew install ripgrep`).
3. Run `bash desktop/macos/Building/check-signing-identity.sh`:
   - If a genuine `Apple Development` or `Developer ID Application` identity exists, proceed with the signed build.
   - If none exists, PAUSE and instruct me how to create a free `Apple Development` certificate in Xcode (`Xcode → Settings → Accounts → Manage Certificates → + Apple Development`), then re-check. Never fake signing with ad-hoc certificates. Only use `--unsigned-dev` or standalone `codebridged` if I explicitly opt into a local-only, non-TCC dev setup.

### Phase 2: Build, Sign, and Install CodeBridge.app
From the repo root:
```bash
REV="$(git rev-parse --short HEAD)"
make build-daemon VERSION="0.1.0-${REV}"
bash desktop/macos/Building/build-app.sh --build-number "${REV}" --daemon bin/codebridged
```
After strict signature verification passes:
```bash
osascript -e 'tell application "CodeBridge" to quit' 2>/dev/null || true
rm -rf /Applications/CodeBridge.app
ditto desktop/macos/build/CodeBridge.app /Applications/CodeBridge.app
open -a /Applications/CodeBridge.app
```

### Phase 3: Install External Background Service (Human Checkpoint)
`codebridged` must be installed outside the app bundle (`~/Library/Application Support/CodeBridge/bin/codebridged`) as a per-user LaunchAgent (`~/Library/LaunchAgents/com.codebridge.daemon.plist`) so `computer_tcc.safe=true`.

Instruct me to click **CodeBridge menu bar icon → Settings & Diagnostics → Background Service: Install / Update…** (zh-Hans: `设置与诊断 → 后台服务：安装 / 更新…`). Once I confirm, verify:
```bash
~/Library/Application\ Support/CodeBridge/bin/codebridged ctl health
```
Confirm `status == "ok"` and `computer_tcc.safe == true`.

### Phase 4: Configure Connection Mode
- **Local MCP (A or C)**:
  - Configure my MCP client stdio server with:
    - `command`: `$HOME/Library/Application Support/CodeBridge/bin/codebridged`
    - `args`: `["mcp-stdio"]` (ask before adding `"-allow-computer"`)
- **Remote ChatGPT Tunnel (B or C)**:
  1. Confirm the absolute path to the local OpenAI `tunnel-client` executable.
  2. Set `CODEBRIDGE_TUNNEL_BINARY` in `EnvironmentVariables` inside `~/Library/LaunchAgents/com.codebridge.daemon.plist` (preserving existing `CODEBRIDGE_APP_TEAM_ID` and `CODEBRIDGE_APP_BUNDLE_ID`; optionally append `-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:<port>` to `ProgramArguments` if a proxy is required). Validate with `plutil -lint` and reload via `launchctl bootout` + `bootstrap` + `kickstart -k`.
  3. **Human secret checkpoint**: Ask me to open **Settings & Diagnostics → Tunnel / Connection Target…** in `CodeBridge.app` and enter my own Tunnel ID and Runtime Key (never paste secrets in chat or store raw keys in the plist).
  4. Verify with `~/Library/Application\ Support/CodeBridge/bin/codebridged tunnel doctor` and `ctl health` (`tunnel.state == "running"`).
  5. If I need a ChatGPT/Codex V2 plugin zip, do NOT run `make plugin-v2` (which checks the maintainer's app ID). Use:
     ```bash
     go run ./tools/pluginpack \
       --package-dir deploy/agent-plugin-v2 \
       --mcp-url "<MY_MCP_ENDPOINT_URL>" \
       --app-id "<MY_CHATGPT_APP_ID>" \
       --out dist/codebridge-plugin-v2.zip
     ```

### Phase 5: Explicit Human Permission Grants
Guide me to grant only the capabilities I want in `CodeBridge.app`:
- **Files Access**: `Settings & Diagnostics → Advanced Permissions → Files Access…`
- **Shell Access**: `Shell Access…`
- **My Projects**: `My Projects…`
- **Desktop Access (optional)**: `Desktop Access…`, plus macOS System Settings TCC grants for `CodeBridge.app` ONLY (Screen Recording for observation; Accessibility & Input Monitoring for actions). Never grant desktop TCC to `codebridged`.

### Hard Rules & Final Output
- Never request, print, or commit secrets/API keys; never push to git; never bypass code signing or TCC.
- Finish with a concise verification summary: installed versions, `ctl health` status, MCP/Tunnel status, and remaining manual UI grants.
````

</details>

---

## Architecture (CodeBridge V2)

```text
ChatGPT (Web / Desktop / Mobile)                 Local MCP Clients (Claude / Cursor / Codex / Antigravity)
              │                                                              │
   OpenAI Secure MCP Tunnel                                    codebridged mcp-stdio
              │                                                              │
              ▼                                                              ▼
  ┌────────────────────────────────────────────────────────────────────────────────────────┐
  │  codebridged  (Go, per-user LaunchAgent at ~/Library/Application Support/CodeBridge)   │
  │  • MCP Streamable HTTP over Unix socket (run/mcp.sock — zero public TCP ports)         │
  │  • Fast batched file/search/edit/check tools + async shell jobs (bg_N / shell_wait)    │
  │  • Durable SQLite runtime store (runtime.db): grants, projects, sessions, audit, logs  │
  │  • MCP Events (host.message) bidirectional messaging & webhook delivery                │
  │  • Supervised tunnel-client child + Host IPC Unix socket (run/hostipc.sock)            │
  └──────────────────────────────────────────┬─────────────────────────────────────────────┘
                                             │ Signed peer-verified Host IPC (Security.framework)
                                             ▼
  ┌────────────────────────────────────────────────────────────────────────────────────────┐
  │  CodeBridge.app  (Signed SwiftUI + AppKit menu-bar host adapter)                       │
  │  • Native permission UIs: Files, Shell, Projects, Desktop Access, Tunnel settings      │
  │  • Agent-style Session Logs & Token Telemetry UI (live refresh, IME-safe composer)     │
  │  • Bidirectional Messaging Channels window (Messages / 消息通道)                        │
  │  • Computer Engine & InputArbiter (holds macOS Screen/Accessibility TCC exclusively)   │
  └────────────────────────────────────────────────────────────────────────────────────────┘
```

### Core Design Boundaries
- **Single local authority (`codebridged`)**: Installed *outside* `CodeBridge.app` from the signed payload `Contents/Resources/DaemonPayload/codebridged` so macOS never attributes desktop/input TCC permissions to the background daemon (`computer_tcc.safe = true`).
- **Signed Host IPC**: `codebridged` (built with `CGO_ENABLED=1`) verifies the live `CodeBridge.app` peer against its sealed Team ID and Bundle ID (`com.codebridge.app`) using Apple's Security framework.
- **No model-visible privilege escalation**: Files, Shell, Desktop, and Browser permissions are explicit, principal-bound local decisions owned by the Mac user.
- **Native-first MCP routing**: The MCP server ships structured `Instructions` and routing-first tool descriptions so models prefer batched native tools (`batch_search`, `quick_outline`, `read_batch`, `apply_edits`, `run_checks`) over unnecessary shell calls.

---

## Capabilities & MCP Tool Surface

| Category | MCP Tools | Notes |
| --- | --- | --- |
| **Fast Batched Code Tools** | `batch_search`, `quick_outline`, `read_batch`, `apply_edits`, `run_checks` | Multi-query search & read-only Git inspection (uses `rg` when available), symbol/skeleton outlines, budgeted multi-slice reads, prevalidated multi-file edits, concurrent build/lint/test batches |
| **Single-Op Files & Async Shell** | `read`, `write`, `edit`, `ls`, `find`, `grep`, `bash`, `shell_wait` | Secret redaction; long `bash` calls auto-background after ~30s (or `async=true`) into `bg_N` jobs awaited with `shell_wait` to avoid ~60s tunnel timeouts |
| **Bidirectional Messaging** | Remote + Local: `message_post`, `message_get`<br>Local (`local_mcp`) only: `message_dispatch`, `message_list`, `message_wait`, `message_subscriptions` | Event-driven bidirectional channels via MCP Events (`host.message`), `CodeBridge.app` Messages window, and CLI `codebridged msg send\|list\|wait\|subs` |
| **Projects & Sessions** | `project_list`, `project_get`, `project_add`, `project_rename`, `project_remove`, `session_list`, `session_open`, `session_archive` | Scoped to authenticated principal's Native Files authorization |
| **Desktop / Computer Use** | `computer_displays`, `computer_start`, `computer_observe`, `computer_action`, `computer_status`, `computer_stop`, `preview_view` | Persistent owner-granted Desktop Access, frame-bound actions, physical human-input preemption, emergency stop, optional WebRTC live preview |
| **Background Browser** | `browser_start`, `browser_navigate`, `browser_observe`, `browser_act`, `browser_credentials`, `browser_auth_required`, `browser_status`, `browser_stop` | Policy-gated dedicated qualified Chromium bundle (never touches your daily Chrome profile) |
| **Health & Diagnostics** | `health`, `ping` | Reports daemon status, protocol version, store/tunnel health, and `computer_tcc.safe` |
| **Local Coding Agents (Opt-in)** | `agent_start`, `agent_status`, `agent_result`, `agent_cancel`, `runs_list`, `events_wait` | **Disabled by default** for long-connection stability; opt-in via `-enable-agent-tools` or `CODEBRIDGE_ENABLE_AGENT_TOOLS=1` |

---

## Manual Installation & Setup (macOS V2)

### Prerequisites
- **macOS 13+** (Apple Silicon or Intel)
- **Go 1.26.9+** with CGO enabled and **Xcode Command Line Tools** (`xcode-select --install`, Swift 5.9+)
- A genuine macOS code-signing identity (`Apple Development` from a free Apple ID / Xcode Personal Team, or `Developer ID Application`)
- Optional: `ripgrep` (`brew install ripgrep`) and `git` for fast `batch_search`
- Optional (for remote ChatGPT access): OpenAI Secure MCP `tunnel-client` binary

### 1. Clone and Check Signing Identity

```bash
git clone https://github.com/edynasty/codebridge.git
cd codebridge
bash desktop/macos/Building/check-signing-identity.sh
```

If no signing identity is listed, open **Xcode → Settings → Accounts**, sign in with your Apple ID, open **Manage Certificates…**, and add an **Apple Development** certificate.

### 2. Build `codebridged` and Sign `CodeBridge.app`

```bash
REV="$(git rev-parse --short HEAD)"
make build-daemon VERSION="0.1.0-${REV}"
bash desktop/macos/Building/build-app.sh --build-number "${REV}" --daemon bin/codebridged
```

This builds `bin/codebridged` (`CGO_ENABLED=1`), embeds it at `Contents/Resources/DaemonPayload/codebridged`, signs `desktop/macos/build/CodeBridge.app` nested-first, and runs strict signature checks.

> If you want to target a specific certificate or Team ID, pass `--sign-identity "<NAME>"` and/or `--team-id "<YOUR_TEAM_ID>"` (or set `CODEBRIDGE_SIGNING_IDENTITY` / `CODEBRIDGE_TEAM_ID`).

### 3. Install `CodeBridge.app` and the External Background Service

```bash
osascript -e 'tell application "CodeBridge" to quit' 2>/dev/null || true
rm -rf /Applications/CodeBridge.app
ditto desktop/macos/build/CodeBridge.app /Applications/CodeBridge.app
open -a /Applications/CodeBridge.app
```

Then click the **CodeBridge** icon in the macOS menu bar:
- English UI: **Settings & Diagnostics → Background Service: Install / Update…**
- 中文界面：**设置与诊断 → 后台服务：安装 / 更新…**

This verifies the embedded payload signature, atomically installs `~/Library/Application Support/CodeBridge/bin/codebridged`, writes `~/Library/LaunchAgents/com.codebridge.daemon.plist`, and starts `com.codebridge.daemon`.

Verify health:

```bash
~/Library/Application\ Support/CodeBridge/bin/codebridged ctl health
```

Expected: `"status": "ok"` and `"computer_tcc": { "safe": true, ... }`.

### 4. Connect a Local MCP Client (`mcp-stdio`)

No public server or tunnel is required for local clients (Claude Desktop, Cursor, Codex, Antigravity, etc.). Point your MCP client stdio configuration to the installed `codebridged` binary:

```json
{
  "mcpServers": {
    "codebridge": {
      "command": "/Users/<YOUR_USER>/Library/Application Support/CodeBridge/bin/codebridged",
      "args": ["mcp-stdio"]
    }
  }
}
```

- Pass `"-allow-computer"` in `args` if you also want `computer_*` desktop tools exposed to that local stdio client.
- Pass `"-socket", "<PATH>"` only if you run `codebridged` with a custom `-run-dir`.

### 5. Connect ChatGPT via OpenAI Secure MCP Tunnel (Optional)

1. Place your OpenAI `tunnel-client` binary at an absolute path, for example:
   `~/Library/Application Support/CodeBridge/vendor/tunnel-client/tunnel-client` (`chmod +x`).
2. Add `CODEBRIDGE_TUNNEL_BINARY` to `EnvironmentVariables` in `~/Library/LaunchAgents/com.codebridge.daemon.plist` (preserving existing `CODEBRIDGE_APP_TEAM_ID` and `CODEBRIDGE_APP_BUNDLE_ID`).
   - If your network requires an HTTP proxy for tunnel traffic and outbound MCP Event webhooks, append `-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:<PORT>` to `ProgramArguments`.
   - Future runs of **Background Service: Install / Update…** automatically preserve custom `ProgramArguments` and `EnvironmentVariables` via `LaunchAgentMerge`.
3. Validate and reload the LaunchAgent:
   ```bash
   plutil -lint ~/Library/LaunchAgents/com.codebridge.daemon.plist
   launchctl bootout "gui/$(id -u)/com.codebridge.daemon" 2>/dev/null || true
   launchctl bootstrap "gui/$(id -u)" ~/Library/LaunchAgents/com.codebridge.daemon.plist
   launchctl kickstart -k "gui/$(id -u)/com.codebridge.daemon"
   ```
4. Open **CodeBridge → Settings & Diagnostics → Tunnel / Connection Target…** (`设置与诊断 → 隧道 / 连接目标…`), enter your **Tunnel ID** and **Runtime Key**, and apply. The key is persisted in a `0600` file (never logged), and switching targets restarts only `tunnel-client`.
5. Verify tunnel readiness:
   ```bash
   ~/Library/Application\ Support/CodeBridge/bin/codebridged tunnel doctor
   ~/Library/Application\ Support/CodeBridge/bin/codebridged ctl health
   ```
6. Package the optional V2 ChatGPT / Codex plugin bundle (do not use `make plugin-v2`, which is pinned to the maintainer's app ID):
   ```bash
   go run ./tools/pluginpack \
     --package-dir deploy/agent-plugin-v2 \
     --mcp-url "https://codebridge.example.com/mcp" \
     --app-id "<YOUR_CHATGPT_APP_ID>" \
     --out dist/codebridge-plugin-v2.zip
   ```
   See [deploy/agent-plugin-v2/README.md](deploy/agent-plugin-v2/README.md) for skill and plugin packaging details.

### 6. Grant Local Capabilities & macOS Permissions

All capabilities fail closed until you explicitly grant them on your Mac:
- **Files Access** (`Settings & Diagnostics → Advanced Permissions → Files Access…` / `设置与诊断 → 高级权限设置 → 文件权限…`, or CLI `codebridged files status|grant|revoke`)
- **Shell Access** (`Shell Access…` / `Shell 权限…`)
- **Projects** (`My Projects…` / `我的项目…`)
- **Desktop Access** (`Desktop Access…` / `桌面访问…`) + macOS **System Settings → Privacy & Security**:
  - **Screen Recording**: grant to `CodeBridge.app` for `computer_observe`
  - **Accessibility** & **Input Monitoring**: grant to `CodeBridge.app` for `computer_action` and physical-input preemption
  - Never grant Screen Recording / Accessibility / Input Monitoring to `codebridged`
  - Optional **Full Disk Access** for `codebridged`: only needed if you intentionally want `codebridged` to read macOS app-sandbox containers such as `~/Library/Containers/...`

### Useful Daemon CLI Commands

```bash
CB="$HOME/Library/Application Support/CodeBridge/bin/codebridged"
"$CB" version                         # installed daemon version
"$CB" ctl health                      # daemon, store, tunnel, and TCC safety status
"$CB" tunnel doctor                   # resolved tunnel-client config (redacted; never prints keys)
"$CB" files status                    # inspect native file grants
"$CB" msg list                        # list bidirectional messages (host.message)
"$CB" msg subs                        # inspect active MCP Event webhook subscriptions
```

---

## Verification & Development

```bash
# Go formatting, unit tests, vet, builds, and pluginpack check
make ci

# Full Go race-detector suite (requires native CGO toolchain)
make test-race

# macOS Swift package tests (AppKit/SwiftUI models, IPC, installer, IME-safe views)
swift test --package-path desktop/macos

# Pinned security & static analysis gates
make vulncheck
make staticcheck
make secrets

# Inspect / clean up stale local CodeBridge.app bundles
make apps-status
```

---

## Security & Trust Boundaries

- **Zero public TCP ports**: MCP ingress listens exclusively on a `0700`-directory Unix socket (`~/Library/Application Support/CodeBridge/run/mcp.sock`) protected by a per-launch bearer token passed only to `tunnel-client` via environment.
- **External daemon TCC isolation**: `codebridged` lives outside `/Applications/CodeBridge.app` and self-checks `computer_tcc.safe` on health reporting.
- **Live signature verification**: `codebridged` validates the live `CodeBridge.app` peer process via macOS `Security.framework` (never path-only checks).
- **Secret redaction & safe logging**: Known daemon secrets are redacted from tool outputs; control-plane API keys live in `0600` files referenced by path only (`file:<path>`).
- **Human-first Desktop safety**: Physical mouse/keyboard input immediately preempts agent desktop control and requires explicit human resume.

---

## Legacy V1 (Self-Hosted Manager + Client)

If you need to bridge non-macOS hosts (Linux / Windows / remote servers) through your own public HTTPS endpoint with OAuth2/PKCE and gRPC:

- Build binaries: `make build` (`bin/codebridge-manager`, `bin/codebridge-client`, `bin/codebridge-doctor`)
- Deployment & TLS guide: [docs/deployment.md](docs/deployment.md)
- OAuth2 / OIDC configuration: [docs/oauth.md](docs/oauth.md) and [docs/oauth-providers.md](docs/oauth-providers.md)
- Client enrollment & sandbox setup: [docs/client.md](docs/client.md) and [docs/device-enrollment.md](docs/device-enrollment.md)
- ChatGPT Web connector guide (V1): [docs/chatgpt-web.md](docs/chatgpt-web.md)
- Diagnostics CLI: [docs/doctor.md](docs/doctor.md)

---

## Documentation Index

- **V2 Design & Architecture**: [docs/v2/README.md](docs/v2/README.md) · [中文索引](docs/v2/README.zh-CN.md) · [Architecture](docs/v2/architecture.md) · [总体架构 (中文)](docs/v2/architecture.zh-CN.md)
- **Authorization Model**: [docs/v2/trusted-execution.md](docs/v2/trusted-execution.md)
- **V2 ChatGPT / Codex Plugin Package**: [deploy/agent-plugin-v2/README.md](deploy/agent-plugin-v2/README.md)
- **Engineering Standards**: [docs/development-standards.md](docs/development-standards.md)
- **Legacy V1 Architecture**: [docs/architecture.md](docs/architecture.md)

## License

See [LICENSE](LICENSE).
