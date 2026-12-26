# CodeBridge

**CodeBridge V2** connects universal AI clients (**Muse, Gemini, Claude Desktop, ChatGPT, Cursor, Codex, Antigravity**, and any standard MCP client) to one or many real **macOS and Windows** machines — with explicit per-endpoint local authorization, batched low-latency code tools, async shell execution, bidirectional MCP messaging, desktop observation/control (macOS), and live session telemetry.

> **V2 Native-Host + Universal MCP Architecture (Primary):**
> - **macOS:** Per-user LaunchAgent (`codebridged`, Go) + native SwiftUI/AppKit desktop app & menu-bar host adapter (`CodeBridge.app`), distributed as a `.dmg` installer.
> - **Windows 10/11 (x64):** Local Windows daemon (`codebridged.exe`, pure Go) + native WebView2 desktop control center (`CodeBridge.exe`), distributed as a standard Windows `.exe` Setup Wizard (Inno Setup) and portable `.zip`.
> - **Both Local & Remote MCP Channels Upgraded:** Zero-port `mcp-stdio` + optional **Embedded HTTP MCP** (`/mcp` Streamable HTTP & `/sse` Legacy SSE) inside `codebridged`, plus **Split Multi-PC Hub** (`codebridge-hub`, pure Go `CGO_ENABLED=0`) alongside full backward compatibility for OpenAI Secure MCP Tunnel.
> - No public TCP listener by default; every HTTP endpoint is authenticated and opt-in.
>
> See **[Universal MCP & Multi-PC Hub Guide](docs/universal-mcp.md)** for Muse / Gemini / Claude / Cursor / Codex / Antigravity setup, or [Legacy V1 (Self-Hosted Manager + Client)](#legacy-v1-self-hosted-manager--client) and [docs/v2/README.md](docs/v2/README.md) ([中文设计索引](docs/v2/README.zh-CN.md)).

<p align="center">
  <img src="docs/images/desktop-overview.png" alt="CodeBridge macOS Desktop App — Overview and Live MCP Telemetry" width="960" />
</p>

---

## Desktop Installers (macOS `.dmg` & Windows `.exe`)

Download the latest installers from [GitHub Releases](https://github.com/edynasty/codebridge/releases) (see [docs/releases.md](docs/releases.md) for full asset inventory and SHA-256 verification):

- **macOS (Apple Silicon):** `CodeBridge_vX.Y.Z_darwin_arm64.dmg` (or `_unsigned-dev.dmg` when published without a Developer ID secret — run `xattr -dr com.apple.quarantine /Applications/CodeBridge.app` after dragging to `/Applications`, or build & sign locally with a free Apple Development certificate below for full macOS TCC & LaunchAgent support).
- **Windows 10/11 (x64):** `CodeBridge_vX.Y.Z_windows_amd64_setup.exe` — standard Windows Setup Wizard installing `CodeBridge.exe` (native WebView2 workspace UI), `codebridged.exe`, and CLI tools with Start Menu / Desktop shortcuts, optional autostart, optional user `PATH` registration, and Add/Remove Programs uninstaller. A portable `codebridged_vX.Y.Z_windows_amd64.zip` is also published.

### Native Desktop App

CodeBridge ships as a native SwiftUI + AppKit desktop app on macOS (with optional menu-bar-only mode in `⌘,` Settings) and a lightweight pure-Go WebView2 desktop app on Windows that keeps every local authorization, project scope, session log, bidirectional message channel, and tunnel secret under your direct control.

<p align="center">
  <img src="docs/images/desktop-activity.png" alt="CodeBridge Activity — Agent-Style Session Logs and Batched MCP Calls" width="960" />
</p>

| Explicit Permissions & macOS TCC Posture | Secure MCP Tunnel & Local Stdio Bridge |
| :---: | :---: |
| <img src="docs/images/desktop-permissions.png" alt="CodeBridge Permissions — Files, Shell, and Desktop Access" width="470" /> | <img src="docs/images/desktop-connections.png" alt="CodeBridge Connections — Secure MCP Tunnel and Local Stdio JSON" width="470" /> |
| Scoped Files Access, Shell Access with instant revoke, and live Screen Recording / Accessibility / Input Monitoring posture strictly bound to `CodeBridge.app`. | Configure OpenAI Secure MCP Tunnel with `0600` local key isolation, or copy ready-to-paste `mcp-stdio` JSON for Claude Desktop, Cursor, Codex, and Antigravity. |

---

## Quick Install with an AI Coding Agent

Want your own AI coding agent (Claude Code, Codex, Antigravity, Cursor, etc.) to install and configure CodeBridge on your Mac automatically? Copy the prompt below and send it directly to your AI agent.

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
make build-daemon VERSION="0.4.4-${REV}"
bash desktop/macos/Building/build-app.sh --version 0.4.4 --build-number "${REV}" --daemon bin/codebridged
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

Instruct me to install or update the background service in `CodeBridge.app` (**Overview → Install Background Service**, or **Connections & Tunnel → Install / Update Service**, or from the menu bar **Settings & Diagnostics → Background Service: Install / Update…**). Once I confirm, verify:
```bash
~/Library/Application\ Support/CodeBridge/bin/codebridged ctl health
```
Confirm `status == "ok"` and `computer_tcc.safe == true`.

### Phase 4: Configure Connection Mode
- **Local MCP (A or C)**:
  - Configure my MCP client stdio server with:
    - `command`: `$HOME/Library/Application Support/CodeBridge/bin/codebridged`
    - `args`: `["mcp-stdio"]` (ask before adding `"-allow-computer"`)
  - Note: I can also copy the ready-to-paste JSON directly from **CodeBridge.app → Connections & Tunnel → Local MCP Stdio Bridge**.
- **Remote ChatGPT Tunnel (B or C)**:
  1. Confirm the absolute path to the local OpenAI `tunnel-client` executable.
  2. Set `CODEBRIDGE_TUNNEL_BINARY` in `EnvironmentVariables` inside `~/Library/LaunchAgents/com.codebridge.daemon.plist` (preserving existing `CODEBRIDGE_APP_TEAM_ID` and `CODEBRIDGE_APP_BUNDLE_ID`; optionally append `-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:<port>` to `ProgramArguments` if a proxy is required). Validate with `plutil -lint` and reload via `launchctl bootout` + `bootstrap` + `kickstart -k`.
  3. **Human secret checkpoint**: Ask me to open **CodeBridge.app → Connections & Tunnel** and enter my own Tunnel ID and Runtime Key (never paste secrets in chat or store raw keys in the plist).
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
- **Files Access**: `Permissions & Security → Files Access`
- **Shell Access**: `Permissions & Security → Shell Access`
- **Projects**: `Projects → +`
- **Desktop Access (optional)**: `Permissions & Security → Desktop Access`, plus macOS System Settings TCC grants for `CodeBridge.app` ONLY (Screen Recording for observation; Accessibility & Input Monitoring for actions). Never grant desktop TCC to `codebridged`.
- **Messages (optional)**: `Messages` pane for bidirectional `host.message` channels with ChatGPT / Dot / subagents.

### Hard Rules & Final Output
- Never request, print, or commit secrets/API keys; never push to git; never bypass code signing or TCC.
- Finish with a concise verification summary: installed versions, `ctl health` status, MCP/Tunnel status, and remaining manual UI grants.
````

---

## Architecture (CodeBridge V2)

<p align="center">
  <img src="docs/images/architecture.svg" alt="CodeBridge V2 Native macOS Architecture Diagram" width="960" />
</p>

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
| **Multi-PC Hub Routing** | `host_list`, optional `host` argument on routed tools, `/hosts/{host_id}/mcp` & `/hosts/{host_id}/sse` | Manage multiple macOS & Windows PCs from one AI client via Split `codebridge-hub` or Embedded Hub (`accept_peers`) |
| **Health & Diagnostics** | `health`, `ping` | Reports daemon status, protocol version, store/tunnel health, and `computer_tcc.safe` |
| **Local Coding Agents (Opt-in)** | `agent_start`, `agent_status`, `agent_result`, `agent_cancel`, `runs_list`, `events_wait` | **Disabled by default** for long-connection stability; opt-in via `-enable-agent-tools` or `CODEBRIDGE_ENABLE_AGENT_TOOLS=1` |

---

## Universal MCP & Multi-PC Hub (Muse / Gemini / Claude / Cursor / Antigravity)

CodeBridge V2 supports **both Embedded ("自带") and Split ("拆分") Universal MCP Hub modes** using a single Go core (`internal/mcphub`), serving **Streamable HTTP (`/mcp`)**, **Legacy SSE (`/sse`)**, **Bearer Token + OAuth 2.1 / RFC 9728**, and Gemini/Muse-compatible schemas (`-schema-profile universal`):

- **Local Stdio (Zero Ports):** `codebridged mcp-stdio` — ready-to-paste JSON in macOS/Windows Desktop Apps.
- **Embedded HTTP MCP (Built into `codebridged`):** Enable in **Connections & Tunnel → Embedded HTTP MCP Server** (disabled by default) to expose an authenticated local `/mcp` + `/sse` endpoint, or enable **Accept Peer PCs** to manage additional PCs from one machine.
- **Split Multi-PC Hub (`codebridge-hub` / `codebridged hub`):** Run `make build-hub` (or Docker [deploy/Dockerfile.hub](deploy/Dockerfile.hub) + Caddy [deploy/Caddyfile.hub](deploy/Caddyfile.hub)), enroll macOS and Windows PCs with one-time codes (`codebridge-hub enroll create`), and control them from any MCP client via `host_list` + `host` routing or `/hosts/{host_id}/mcp`.
- **Per-Principal Authorization & Audit:** Files, Shell, and Desktop grants are isolated per endpoint (`tunnel:*`, `hub:*`, `hub:embedded:*`, `local_mcp`) in both macOS and Windows desktop UIs, with per-endpoint Activity filtering.

Full setup instructions and client JSON examples: **[docs/universal-mcp.md](docs/universal-mcp.md)**.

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

## Community & Links

- **[LINUX DO 社区](https://linux.do)** — 本开源项目已链接并认可 [LINUX DO](https://linux.do) 社区（Where possible begins.）

## License

See [LICENSE](LICENSE).
