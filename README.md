# CodeBridge

**CodeBridge V2** connects universal AI clients (**Muse, Gemini, Claude Desktop, ChatGPT, Cursor, Codex, Antigravity**, and any standard MCP client) to one or many real **macOS, Linux, and Windows** machines — with explicit per-endpoint local authorization, batched low-latency code tools, async shell execution, bidirectional MCP messaging, desktop observation/control (macOS), and live session telemetry.

> **V2 Native-Host + Universal MCP Architecture (Primary):**
> - **macOS:** Per-user LaunchAgent (`codebridged`, Go) + native SwiftUI/AppKit desktop app & menu-bar host adapter (`CodeBridge.app`), distributed as a `.dmg` installer.
> - **Linux (x86_64 & ARM64):** Static headless daemon (`codebridged`, pure Go `CGO_ENABLED=0`) + built-in password-protected **Web Management Console** (`-web-addr` / `CODEBRIDGE_WEB_ADDR`), one-click `systemd` installer ([deploy/install-linux-node.sh](deploy/install-linux-node.sh)), and optional standalone Multi-PC Hub (`codebridge-hub`).
> - **Windows 10/11 (x64):** Local Windows daemon (`codebridged.exe`, pure Go) + native WebView2 desktop control center (`CodeBridge.exe`), distributed as a standard Windows `.exe` Setup Wizard (Inno Setup) and portable `.zip`.
> - **Both Local & Remote MCP Channels Upgraded:** Zero-port `mcp-stdio` + optional **Embedded HTTP MCP** (`/mcp` Streamable HTTP & `/sse` Legacy SSE) inside `codebridged`, plus **Split Multi-PC Hub** (`codebridge-hub`, pure Go `CGO_ENABLED=0`) alongside full backward compatibility for OpenAI Secure MCP Tunnel.
> - No public TCP listener by default; every HTTP endpoint is authenticated and opt-in.
>
> See **[Linux Installation & Setup](#linux-installation--setup-headless-node--web-console)** for servers & ARM boards, **[Universal MCP & Multi-PC Hub Guide](docs/universal-mcp.md)** for Muse / Gemini / Claude / Cursor / Codex / Antigravity setup, or [Legacy V1 (Self-Hosted Manager + Client)](#legacy-v1-self-hosted-manager--client) and [docs/v2/README.md](docs/v2/README.md) ([中文设计索引](docs/v2/README.zh-CN.md)).

<p align="center">
  <img src="docs/images/desktop-overview.png" alt="CodeBridge macOS Desktop App — Overview and Live MCP Telemetry" width="960" />
</p>

---

## Installers & Binaries (macOS, Windows & Linux)

Download the latest installers and binaries from [GitHub Releases](https://github.com/edynasty/codebridge/releases) (see [docs/releases.md](docs/releases.md) for full asset inventory and SHA-256 verification):

- **macOS (Apple Silicon):** `CodeBridge_vX.Y.Z_darwin_arm64.dmg` (note: `_unsigned-dev.dmg` published without a Developer ID secret cannot satisfy macOS signed Host IPC — build & sign locally with a free Apple Development certificate via `make deploy-macos`, or run standalone `codebridged run -disable-tunnel -web-addr 127.0.0.1:8091` with the Web Console).
- **Linux (x86_64 & ARM64):** `codebridged_vX.Y.Z_linux_amd64.tar.gz` / `codebridged_vX.Y.Z_linux_arm64.tar.gz` — static pure-Go `codebridged` binary with built-in Web Management Console + `install-linux-node.sh` systemd installer. See [Linux Installation & Setup](#linux-installation--setup-headless-node--web-console).
- **Windows 10/11 (x64):** `CodeBridge_vX.Y.Z_windows_amd64_setup.exe` — standard Windows Setup Wizard installing `CodeBridge.exe` (native WebView2 workspace UI), `codebridged.exe`, and CLI tools with Start Menu / Desktop shortcuts, optional autostart, optional user `PATH` registration, and Add/Remove Programs uninstaller. A portable `codebridged_vX.Y.Z_windows_amd64.zip` is also published.
- **Standalone Multi-PC Hub (`codebridge-hub`):** Included inside the cross-platform `codebridge_vX.Y.Z_<os>_<arch>` archives for Linux, macOS, and Windows (or deploy via Docker/systemd in [deploy/hub/README.md](deploy/hub/README.md)).
- **Gemini Web Auto-Allow Chrome Extension:** `codebridge-gemini-guardian_vX.Y.Z.zip` — Manifest V3 Chrome extension for `gemini.google.com` MCP confirmation prompts (also one-click deployable/downloadable directly inside macOS `CodeBridge.app` and the Hub Web Console, or via `deploy/install-chrome-extension.sh` / `.ps1`).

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
make build-daemon VERSION="0.5.5-${REV}"
bash desktop/macos/Building/build-app.sh --version 0.5.5 --build-number "${REV}" --daemon bin/codebridged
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
| **Fast Batched Code Tools** | `batch_search`, `quick_outline`, `read_batch`, `apply_edits`, `run_checks` | Multi-query text/regex/glob/fuzzy/ls search (uses `rg` when available) and read-only Git inspection (including `git_*` shorthands like `git_status`, `git_log`, `git_branch`, `git_diff`, `git_worktree`, `worktree list`, and field-level JSON Schema guidance), symbol/skeleton outlines, budgeted multi-slice reads, prevalidated multi-file edits, concurrent build/lint/test batches |
| **Single-Op Files & Async Shell** | `read`, `write`, `edit`, `ls`, `find`, `grep`, `bash`, `shell_wait` | Secret redaction; long `bash` calls auto-background after ~30s (or `async=true`) into `bg_N` jobs awaited with `shell_wait` to avoid ~60s tunnel timeouts |
| **Bidirectional Messaging** | Remote + Local: `message_post`, `message_get`<br>Local (`local_mcp`) only: `message_dispatch`, `message_list`, `message_wait`, `message_subscriptions` | Event-driven bidirectional channels via MCP Events (`host.message`), `CodeBridge.app` Messages window, and CLI `codebridged msg send\|list\|wait\|subs` |
| **Projects & Sessions** | `project_list`, `project_get`, `project_add`, `project_rename`, `project_remove`, `session_list`, `session_open`, `session_archive` | Scoped to authenticated principal's Native Files authorization |
| **Desktop / Computer Use** | `computer_displays`, `computer_start`, `computer_observe`, `computer_action`, `computer_status`, `computer_stop`, `preview_view` | Persistent owner-granted Desktop Access, frame-bound actions, physical human-input preemption, emergency stop, optional WebRTC live preview |
| **Background Browser** | `browser_start`, `browser_navigate`, `browser_observe`, `browser_act`, `browser_credentials`, `browser_auth_required`, `browser_status`, `browser_stop` | Policy-gated dedicated qualified Chromium bundle (never touches your daily Chrome profile) |
| **Multi-PC Hub Routing** | `host_list`, optional `host` argument on routed tools, `/hosts/{host_id}/mcp` & `/hosts/{host_id}/sse` | Manage multiple macOS, Linux & Windows machines from one AI client via Split `codebridge-hub` or Embedded Hub (`accept_peers`) |
| **Health & Diagnostics** | `health`, `ping` | Reports daemon status, protocol version, store/tunnel health, and `computer_tcc.safe` |
| **Local Coding Agents (Opt-in)** | `agent_start`, `agent_status`, `agent_result`, `agent_cancel`, `runs_list`, `events_wait` | **Disabled by default** for long-connection stability; opt-in via `-enable-agent-tools` or `CODEBRIDGE_ENABLE_AGENT_TOOLS=1` |

---

## Universal MCP & Multi-PC Hub (Muse / Gemini / Claude / Cursor / Antigravity)

CodeBridge V2 supports **both Embedded ("自带") and Split ("拆分") Universal MCP Hub modes** using a single Go core (`internal/mcphub`), serving **Streamable HTTP (`/mcp`)**, **Legacy SSE (`/sse`)**, **Bearer Token + OAuth 2.1 / RFC 9728**, and Gemini/Muse-compatible schemas (`-schema-profile universal`):

- **Local Stdio (Zero Ports):** `codebridged mcp-stdio` — ready-to-paste JSON in macOS/Windows Desktop Apps.
- **Embedded HTTP MCP (Built into `codebridged`):** Enable in **Connections & Tunnel → Embedded HTTP MCP Server** (disabled by default) to expose an authenticated local `/mcp` + `/sse` endpoint, or enable **Accept Peer PCs** to manage additional PCs from one machine.
- **Split Multi-PC Hub (`codebridge-hub` / `codebridged hub`):** Run `make build-hub` (or Docker [deploy/Dockerfile.hub](deploy/Dockerfile.hub) + Caddy [deploy/Caddyfile.hub](deploy/Caddyfile.hub)), enroll macOS, Linux, and Windows machines with one-time codes (`codebridge-hub enroll create`), and control them from any MCP client via `host_list` + `host` routing or `/hosts/{host_id}/mcp`.
- **Per-Principal Authorization & Audit:** Files, Shell, and Desktop grants are isolated per endpoint (`tunnel:*`, `hub:*`, `hub:embedded:*`, `local_mcp`) in macOS, Windows, and Linux Web Console UIs, with per-endpoint and per-host Activity filtering.
- **Gemini Web Auto-Allow Chrome Extension (`extensions/gemini-auto-allow`, v0.1.3):** Optional Manifest V3 guardian that auto-approves CodeBridge tool confirmation cards on `gemini.google.com` — supports both 3-button (`Always allow` / `Allow once` / `Don't allow`) and 2-button (`Allow` / `Deny`, `允许` / `拒绝`) long-payload confirmation cards across foreground and background tabs (`MutationObserver` with `characterData`/`style` + unthrottled Service Worker verification + Web Lock anti-freeze + tab discard protection), with smart `Always allow → Allow once` fallback, app allowlisting, and tool blocklist. One-click deploy or ZIP download directly in macOS `CodeBridge.app` & Hub Web Console, or via `make deploy-chrome-ext` (`curl -fsSL https://raw.githubusercontent.com/edynasty/codebridge/main/deploy/install-chrome-extension.sh | bash`; Windows: `deploy\install-chrome-extension.ps1`). See [extensions/gemini-auto-allow/README.md](extensions/gemini-auto-allow/README.md).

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
- **Files Access** (`Settings & Diagnostics → Advanced Permissions → Files Access…` / `设置与诊断 → 高级权限设置 → 文件权限…`; inspect/revoke via `codebridged files status|revoke`)
- **Zero-Signing Fallback (macOS without Apple Development cert)**: run `codebridged run -disable-tunnel -web-addr 127.0.0.1:8091` and manage grants, projects, and Hub settings from the built-in Web Console (no desktop TCC tools).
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
"$CB" update check                    # check latest GitHub Release directly (no GitHub API)
"$CB" update apply                    # download, SHA-256 verify, and apply latest release
"$CB" ctl health                      # daemon, store, tunnel, and TCC safety status
"$CB" tunnel doctor                   # resolved tunnel-client config (redacted; never prints keys)
"$CB" files status                    # inspect native file grants
"$CB" msg list                        # list bidirectional messages (host.message)
"$CB" msg subs                        # inspect active MCP Event webhook subscriptions
```

---

## Linux Installation & Setup (Headless Node + Web Console)

Linux servers, cloud VMs, home mini-PCs, and ARM boards (`x86_64` / `arm64`) run `codebridged` as a single static pure-Go binary (`CGO_ENABLED=0`) with a built-in, password-protected **Web Management Console** (`Overview`, `Activity`, `Messages`, `Projects`, `Hub Management`, `Permissions & Security`, and `Connections & Tunnel`).

> **Works on a completely bare Linux machine:** No Go, Docker, Tailscale, domain, Cloudflare account, `cloudflared`, or `ripgrep` is required to install and run CodeBridge. Everything below starts with zero extra software and notes optional add-ons clearly.
>
> **Platform scope on Linux:** Native Files, fast batched code tools (`batch_search`, `quick_outline`, `read_batch`, `apply_edits`, `run_checks`), async Shell Execution (`bash` / `shell_wait`), Projects/Sessions, Messages, Embedded HTTP MCP, Cloudflare Tunnel, and Multi-PC Hub hosting/pairing all run natively. macOS-specific Desktop TCC (`computer_*`) and Keychain Browser Delegation remain fail-closed.

### Prerequisites
- Linux `x86_64` (`amd64`) or `ARM64` (`arm64`)
- Standard `systemd` for background service install (or run directly in the foreground without `systemd` on WSL/Docker/minimal containers)
- **Optional add-ons (not required to install):**
  - `ripgrep` (`rg`) — optional; `batch_search` works without it via pure-Go fallback and automatically speeds up if `rg` is installed
  - `cloudflared` — only needed if you want to expose MCP over Cloudflare Tunnel without a public IP / reverse proxy (can be installed automatically with `--install-cloudflared`)
  - Tailscale — completely optional; only relevant if you already use Tailscale and prefer binding the Web Console to a Tailscale IP

### 1. Install `codebridged`

#### Option A — Prebuilt Release Archive (Recommended for Bare Machines, No Go Needed)

Download `codebridged_vX.Y.Z_linux_amd64.tar.gz` (x86_64) or `codebridged_vX.Y.Z_linux_arm64.tar.gz` (ARM64) from [GitHub Releases](https://github.com/edynasty/codebridge/releases):

```bash
tar -xzf codebridged_vX.Y.Z_linux_amd64.tar.gz   # or linux_arm64.tar.gz
cd codebridged_vX.Y.Z_linux_amd64

# 1) Default (safest, works on every VPS with zero extra software — access via SSH tunnel):
sudo ./install-linux-node.sh

# 2) Home / office LAN direct browser access (no SSH tunnel, no Tailscale needed):
sudo ./install-linux-node.sh --web-addr 0.0.0.0:8091 --web-allow-remote

# Optional: add --install-cloudflared if you also want one-click Cloudflare Quick/Named Tunnel
# Optional: if logged in directly as root on a fresh VPS, the script automatically creates
#           a non-root 'codebridge' user (or pass --user <your-user> to use an existing user)
```

> `install-linux-node.sh` automatically detects `./codebridged` in the extracted directory (or pass `--binary /path/to/codebridged`).

#### Option B — No `systemd` / Zero-Install Foreground Run (Containers, WSL, Quick Test)

If your Linux environment has no `systemd`, run the binary directly with zero installation:

```bash
CODEBRIDGE_DISABLE_TUNNEL=1 CODEBRIDGE_WEB_ADDR=127.0.0.1:8091 ./codebridged run
```

#### Option C — Build from Source or Cross-Compile

```bash
# Build directly on Linux (requires Go 1.26.9+)
git clone https://github.com/edynasty/codebridge.git
cd codebridge
sudo ./deploy/install-linux-node.sh
```

To build for a low-memory VPS or ARM board from your macOS/Linux workstation without installing Go on the target server:

```bash
make build-daemon-linux-amd64   # dist/codebridged-linux-amd64
make build-daemon-linux-arm64   # dist/codebridged-linux-arm64
# Copy the binary + deploy/install-linux-node.sh to the server, then run:
sudo ./install-linux-node.sh --binary ./codebridged-linux-arm64
```

### 2. Open the Web Management Console & Sign In

Pick the access method that matches your network — **no Tailscale or VPN is required**:

1. **SSH Port Forwarding (Default `127.0.0.1:8091` — works on any VPS/server with zero extra software):**
   Run from your laptop/desktop, then open `http://127.0.0.1:8091` in your browser:
   ```bash
   ssh -L 8091:127.0.0.1:8091 <ssh-user>@<linux-server>
   ```
2. **Direct Home / Office LAN Access (zero extra software, no SSH needed):**
   If you installed with `--web-addr 0.0.0.0:8091 --web-allow-remote` (or `--web-addr <LAN_IP>:8091 --web-allow-remote`), open `http://<server-lan-ip>:8091` directly from any browser on the same LAN.
   > Keep port `8091` firewalled to your local network; never expose plain HTTP `8091` directly to the public internet (put an HTTPS reverse proxy such as Caddy/Nginx in front if you want public web access).
3. **Optional — Tailscale (only if you already have Tailscale installed):**
   Install with `--web-addr tailscale:8091` and open `http://<tailscale-ip-or-magicdns>:8091`.

**First-time admin password:** On first startup, `codebridged` generates a random password and writes it once to `<user-home>/.config/CodeBridge/web-admin-initial.txt` (`chmod 0600`):

```bash
cat ~/.config/CodeBridge/web-admin-initial.txt
# (If the installer auto-created the 'codebridge' user on a root-only VPS:)
sudo cat /var/lib/codebridge/.config/CodeBridge/web-admin-initial.txt
```

Change the password inside Web Console **Settings** or via CLI (which deletes `web-admin-initial.txt`):

```bash
codebridged web set-password
```

### 3. Grant Local Files & Shell Permissions

All file and shell tools fail closed until you explicitly grant access on the Linux node:

- **In the Web Console:** Open **Permissions & Security**, select **All Remote Channels (`remote:all`)** (or a specific Hub endpoint), click **Browse…** to pick allowed folders, and click **Grant Native Files** / **Grant Shell Access**.
- **Or via CLI (`codebridged trust`):**
  ```bash
  codebridged trust grant-files -roots /srv/projects,/home/<user>/work
  codebridged trust grant-shell -confirm-full-user-shell
  codebridged trust status
  ```

### 4. Connect AI Clients & Multi-PC Pairing

Choose whichever option fits your environment (from zero external services to full public HTTPS):

1. **Local AI CLI on the Same Linux Machine (zero network, zero extra software):**
   Point your MCP stdio client to `/usr/local/bin/codebridged` with `args: ["mcp-stdio"]`.
2. **Cloud AI Clients (Gemini / Muse / Claude / Cursor) with ZERO Domain & ZERO Cloudflare Account:**
   - Ensure `cloudflared` is installed (re-run installer with `--install-cloudflared`, or download the single binary from [Cloudflare Downloads](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/)).
   - In Web Console → **Connections & Tunnel → Embedded HTTP**, enable **Embedded HTTP MCP Server** (turn on **Accept Peer PCs** if you also want to pair Mac/Windows/other Linux machines).
   - In the **Cloudflare** tab, choose **Quick Tunnel** and enable it → instantly gets a free temporary `https://*.trycloudflare.com/mcp` URL (or choose **Named Tunnel** if you have your own domain on Cloudflare).
   - Generate a **`remote_ai` Bearer Token** (or configure **OAuth 2.1**) and paste the JSON into your AI client.
3. **Your Own VPS / Domain with Nginx or Caddy (NO Cloudflare needed):**
   - Enable **Embedded HTTP MCP Server** on `127.0.0.1:8090`, set **Public HTTPS URL** to `https://mcp.yourdomain.com`, proxy HTTPS traffic from Nginx/Caddy to `http://127.0.0.1:8090`, and generate a `remote_ai` Bearer token or OAuth 2.1 client.
4. **Pair This Linux Node Outbound to an Existing Hub (e.g. your Mac or another Hub server):**
   ```bash
   codebridged hub-link enroll -hub-url https://mcp.example.com -code enr_...
   sudo systemctl restart codebridged.service
   ```
5. **Relay-Only Standalone Hub (No Local File/Shell Tools on the Server):**
   If you only want a pure Multi-PC relay without local host tools, deploy standalone `codebridge-hub` via Docker or systemd — see [deploy/hub/README.md](deploy/hub/README.md).

### 5. Logs, Atomic Upgrade & Uninstall (Linux)

```bash
# Check service status and live logs
sudo systemctl status codebridged.service
journalctl -u codebridged.service -f

# Atomic binary upgrade (preserves ~/.config/CodeBridge, grants, tokens & systemd unit)
sudo ./install-linux-node.sh --binary ./codebridged --upgrade-only

# Uninstall service and binary (preserves user data directory)
sudo ./install-linux-node.sh --uninstall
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

# Gemini Guardian Chrome extension syntax & matcher unit tests
make test-chrome-ext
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

CodeBridge V2 now natively supports macOS, Linux, and Windows (including Universal MCP and Multi-PC Hub). Legacy V1 is kept only for older self-hosted gRPC Manager + Client deployments:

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
