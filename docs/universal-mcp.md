# Universal MCP Edition (Muse, Gemini, Claude, ChatGPT, Cursor, Codex, Antigravity)

CodeBridge V2 includes a **Universal MCP Edition** built directly on top of `codebridged`, `CodeBridge.app` (macOS), and `CodeBridge.exe` (Windows) — with zero regression to existing OpenAI Secure MCP Tunnel or `codebridged mcp-stdio` workflows.

It supports:
- **Both MCP channels upgraded in place**:
  - **Local Channel**: `codebridged mcp-stdio` (Unix socket) **plus** optional Embedded HTTP MCP (`POST/GET/DELETE /mcp` Streamable HTTP and `GET /sse` + `POST /message` Legacy SSE).
  - **Remote Channel**: Existing OpenAI Secure MCP Tunnel **plus** Universal Remote MCP (`codebridge-hub` / `codebridged hub`) over HTTPS with Bearer Token or OAuth 2.1 + RFC 9728 Protected Resource Metadata.
- **Embedded ("自带") or Split ("拆分") Hub from one Go core (`internal/mcphub`)**:
  - **Embedded**: Enable the built-in HTTP MCP server inside `codebridged` (disabled by default; zero TCP ports open unless explicitly enabled). Optionally toggle `accept_peers` so one PC acts as a hub for other PCs.
  - **Split**: Deploy the standalone `codebridge-hub` binary (`CGO_ENABLED=0`, Linux/macOS/Windows, Docker + Caddy) on a VPS or home server.
- **Multi-PC Management**: Pair multiple macOS and Windows PCs over a single-port outbound WebSocket (`/hub/v1/connect`), discover them with `host_list`, route any tool call with optional `host`, or pin a client to a single PC via `/hosts/{host_id}/mcp` (or `/hosts/{host_id}/sse`).

---

## 1. Compatibility & Schema Profile

By default, all Universal MCP transports (`mcp-stdio`, Embedded HTTP MCP, and Split `codebridge-hub`) use **`schema-profile=universal`**, which:
- Normalizes every tool input schema for strict validators (**Gemini**, **Muse**, OpenAI, Anthropic): strips unsupported keywords (`$schema`, `additionalProperties`, `default`, `examples`, `$defs`), flattens `anyOf`/`oneOf`, and ensures root `type: "object"`.
- Ensures every tool response includes a JSON `TextContent` block alongside `structuredContent`, so clients that only read `content[].text` receive the full payload.

Pass `-schema-profile raw` (or `CODEBRIDGE_MCP_SCHEMA_PROFILE=raw` / `CODEBRIDGE_HUB_SCHEMA_PROFILE=raw`) to expose raw schemas if needed.

---

## 2. Mode A — Local Stdio (Single PC, Zero Ports)

Best for local desktop/CLI clients on the same macOS or Windows machine (**Muse, Gemini CLI, Claude Desktop, Cursor, Codex, Antigravity**).

```json
{
  "mcpServers": {
    "codebridge": {
      "command": "/Users/<you>/Library/Application Support/CodeBridge/bin/codebridged",
      "args": ["mcp-stdio"]
    }
  }
}
```

On Windows, use:
```json
{
  "mcpServers": {
    "codebridge": {
      "command": "C:\\Program Files\\CodeBridge\\codebridged.exe",
      "args": ["mcp-stdio"]
    }
  }
}
```

> Add `"-allow-computer"` to `args` on macOS only if you want local MCP clients to call Desktop observation/control tools (still gated by explicit Desktop Access + macOS TCC).

---

## 3. Mode B — Embedded HTTP MCP Server (自带模式)

Use this when an AI client (**Muse, Gemini, Claude, Cursor, Antigravity**) connects over **Streamable HTTP (`/mcp`)** or **Legacy SSE (`/sse`)** directly to your PC.

### Enable via Desktop App (macOS or Windows)
1. Open **CodeBridge → Connections & Tunnel → Embedded HTTP MCP Server**.
2. Toggle **Enable Embedded HTTP MCP Server** (default listen address: `127.0.0.1:8090`).
3. Click **Apply**.
4. Click **Rotate Bearer Token** to generate a one-time Bearer token (previous token for that scope is automatically revoked).
5. Click **Copy HTTP MCP JSON** and paste into your AI client:

```json
{
  "mcpServers": {
    "codebridge-http": {
      "url": "http://127.0.0.1:8090/mcp",
      "headers": {
        "Authorization": "Bearer <YOUR_TOKEN>"
      }
    }
  }
}
```

For clients that only support Legacy SSE, replace `/mcp` with `/sse` (using the same `Authorization: Bearer <YOUR_TOKEN>` header).

### Enable via Environment Variables / CLI
```bash
CODEBRIDGE_MCP_HTTP_LISTEN=127.0.0.1:8090 \
CODEBRIDGE_MCP_AUTH_MODE=bearer \
codebridged run
```

To let **other PCs** connect into this PC's Embedded Hub (Embedded Multi-PC mode):
- Enable **Accept Peer PCs over `/hub/v1/connect`** in the Desktop App (or set `CODEBRIDGE_MCP_HUB_ACCEPT_PEERS=1`).
- Generate a `remote_ai` Bearer token to manage both this PC and connected peers. Note: `local_mcp` tokens are strictly confined to the local PC and can never route to peer PCs.

---

## 4. Mode C — Split Multi-PC Hub (拆分部署，一台 AI 管理多台电脑)

Deploy `codebridge-hub` on a Linux VPS, Docker host, or macOS/Windows server, then connect as many macOS and Windows PCs as you want.

### Step 1: Build or Run `codebridge-hub`

**Native binary (no CGO required):**
```bash
make build-hub   # outputs bin/codebridge-hub
# Or run via the unified daemon binary: codebridged hub serve ...
```

**Start the Split Hub (behind Caddy TLS reverse proxy):**
```bash
codebridge-hub serve \
  -listen 127.0.0.1:8090 \
  -admin-listen 127.0.0.1:8091 \
  -state-dir /var/lib/codebridge-hub \
  -public-url https://mcp.example.com \
  -auth-mode bearer \
  -behind-reverse-proxy
```

> Ready-to-use deployment files are included in [deploy/Dockerfile.hub](../deploy/Dockerfile.hub) and [deploy/Caddyfile.hub](../deploy/Caddyfile.hub).
> For OAuth 2.1 clients (e.g., remote ChatGPT / Claude / Gemini OAuth), pass `-auth-mode both` (or `oauth`) with either external OIDC (`-oauth-issuer`, `-oauth-jwks-url`) or the built-in OAuth AS (`-as-admin-password` or `-as-users`).

### Step 2: Enroll Each PC (macOS + Windows)

On the Hub server, mint a one-time enrollment code (auto-detects the running Hub's loopback Admin API via `<state-dir>/admin-url` + `admin-token`):
```bash
codebridge-hub enroll create -state-dir /var/lib/codebridge-hub -ttl 10m
```

On each managed PC:
- **Desktop App (macOS `CodeBridge.app` or Windows `CodeBridge.exe`)**: Open **Connections & Tunnel → Universal Remote MCP Hub (Multi-PC)**, paste the **Hub URL** (`https://mcp.example.com`), the one-time **Enrollment Code** (`enr_...`), and an optional **Host Name** (e.g., `MacBook Pro` or `Windows Dev`), then click **Pair & Connect**.
- **Headless Linux Node**: Run `codebridged hub-link enroll -hub-url https://mcp.example.com -code enr_...` and restart `codebridged`.
- Verify connected PCs on the Hub:
  ```bash
  codebridge-hub hosts list -state-dir /var/lib/codebridge-hub
  ```

### Step 3: Authorize Each PC Locally

Each Hub has its own isolated principal identity (`hub:<hub_id>`). On every enrolled PC, open **Permissions & Security**, pick that Hub in the **Endpoint** selector, and grant only the Files / Shell / Desktop scopes you want for that Hub.

### Step 4: Create a Client Bearer Token & Connect AI

On the Hub server:
```bash
codebridge-hub tokens create \
  -state-dir /var/lib/codebridge-hub \
  -label "gemini-muse" \
  -scope remote_ai
```
*(Optional: restrict a token to specific PCs with `-allowed-hosts mac-pro,win-dev`, or add `-ttl 720h`.)*

#### Connect via Streamable HTTP (Muse, Gemini, Claude, Cursor, Antigravity)
```json
{
  "mcpServers": {
    "codebridge-hub": {
      "url": "https://mcp.example.com/mcp",
      "headers": {
        "Authorization": "Bearer <HUB_BEARER_TOKEN>"
      }
    }
  }
}
```

#### Connect via Legacy SSE
Use `https://mcp.example.com/sse` with the same `Authorization: Bearer <HUB_BEARER_TOKEN>` header.

#### Connect a Stdio-Only Client to the Remote Multi-PC Hub
Store the token in a `0600` file (never pass tokens as CLI flags):
```bash
umask 077 && printf '%s\n' '<HUB_BEARER_TOKEN>' > ~/.config/codebridge/hub-token
```
Then configure your stdio MCP client:
```json
{
  "mcpServers": {
    "codebridge-remote": {
      "command": "/path/to/codebridged",
      "args": [
        "mcp-stdio",
        "-hub-url", "https://mcp.example.com",
        "-hub-token-file", "/Users/<you>/.config/codebridge/hub-token"
      ]
    }
  }
}
```
Add `"-hub-host", "<host_id>"` to pin the stdio session to one specific PC.

---

## 5. Headless Linux Node + Embedded Web Console

Linux servers and ARM boards (`x86_64` / `arm64`) run `codebridged` as a single static pure-Go binary (`CGO_ENABLED=0`) with **zero extra runtime dependencies** (no Go, Docker, Tailscale, or `cloudflared` required to start) and a built-in password-protected Web Management Console (`-web-addr` / `CODEBRIDGE_WEB_ADDR`):

```bash
# Default (safest, zero extra software): binds 127.0.0.1:8091; access via `ssh -L 8091:127.0.0.1:8091 user@server`
sudo ./deploy/install-linux-node.sh --binary ./codebridged

# Home / office LAN direct access (zero extra software, no SSH tunnel or Tailscale needed):
sudo ./deploy/install-linux-node.sh --binary ./codebridged --web-addr 0.0.0.0:8091 --web-allow-remote

# Optional: also download cloudflared (for Cloudflare Quick/Named Tunnel in Web Console):
sudo ./deploy/install-linux-node.sh --binary ./codebridged --install-cloudflared

# Optional: bind to Tailscale IP (only if Tailscale is already installed):
sudo ./deploy/install-linux-node.sh --binary ./codebridged --web-addr tailscale:8091
```

- **No `systemd` (Docker/WSL/minimal container):** run directly with `CODEBRIDGE_DISABLE_TUNNEL=1 CODEBRIDGE_WEB_ADDR=127.0.0.1:8091 ./codebridged run`.
- **First sign-in:** `codebridged` generates a one-time admin password at `~/.config/CodeBridge/web-admin-initial.txt` (mode `0600`). Change it anytime in Settings or via `codebridged web set-password`.
- **Granting Files / Shell scopes:** manage grants in the Web Console (**Permissions & Security**) or via CLI:
  ```bash
  codebridged trust grant-files -roots /data/projects
  codebridged trust grant-shell -confirm-full-user-shell
  ```
- **Remote AI access without a domain/account or with your own reverse proxy:** enable **Embedded HTTP MCP Server** (+ **Accept Peer PCs** for Multi-PC Hub) in the Web Console, then expose it via Cloudflare Quick/Named Tunnel **or** your own Nginx/Caddy HTTPS reverse proxy.

---

## 6. Multi-PC Tool Routing

When connected to a Multi-PC Hub at `/mcp` (or `/sse`):
1. The AI calls **`host_list`** to discover all online PCs (`host_id`, `name`, `os`, `arch`, `online`, `capabilities`).
2. Every routed tool accepts an optional **`host`** string argument (the `host_id`):
   - If exactly **1 PC** is online (or `-default-host` is configured), omitting `host` routes to it automatically.
   - If **2+ PCs** are online and `host` is omitted, the Hub returns a structured error listing the available online hosts so the model picks the intended PC explicitly.
3. For AI workflows or clients dedicated to one specific PC, connect directly to:
   - Streamable HTTP: `https://mcp.example.com/hosts/{host_id}/mcp`
   - Legacy SSE: `https://mcp.example.com/hosts/{host_id}/sse`

---

## 7. Security Model Summary

- **Zero unauthenticated HTTP listeners**: Every HTTP MCP server refuses to start without authentication enabled; non-loopback binds require TLS (`-tls-cert`/`-tls-key`), `-behind-reverse-proxy`, or explicit `-insecure-lan`.
- **Per-principal authorization isolation**: Grants for `tunnel:<id>`, `hub:<hub_id>`, `hub:embedded:<id>`, and `local_mcp` are strictly isolated and selectable in both macOS & Windows Permissions UIs and Activity filters.
- **Client-neutral approval gating**: Over Universal Remote MCP (`hub:*`), approval-gated tools (such as `browser_*`) return a structured non-blocking `approval_required` response without leaking internal approval tokens or ChatGPT-specific widget metadata.
- **Host credential revocation**: Run `codebridge-hub hosts revoke -host <host_id>` or `hosts rotate -host <host_id>` to immediately sever and invalidate a PC's reverse link.
- **Loopback-only Admin API**: Hub management (`enroll`, `hosts`, `tokens`) listens strictly on loopback (`127.0.0.1:8091`) protected by a `0600` bearer token and is never exposed on the public MCP port.
