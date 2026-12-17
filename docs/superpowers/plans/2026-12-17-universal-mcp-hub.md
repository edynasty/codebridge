# Universal MCP Edition & Multi-PC Hub Implementation Plan

> **For agentic workers:** Follow TDD (`test-driven-development`) for every slice and run full verification (`verification-before-completion`) before every commit and push.

**Goal:** Upgrade CodeBridge V2 in-place to add a Universal MCP Edition (for Muse, Gemini, Claude, ChatGPT, Cursor, Codex, Antigravity, and any standards-compliant MCP client) supporting upgraded Local + Remote MCP channels, unified Embedded ("自带") and Split ("拆分") server modes from one Go core, and multi-PC discovery and routing (`host_list`, optional `host` argument, and `/hosts/{host_id}/mcp`).

**Architecture:** One reusable Go package `internal/mcphub` powers both Embedded mode (inside `codebridged run`) and Split mode (`codebridge-hub` / `codebridged hub`). Managed PCs (`codebridged` on macOS and Windows) remain the single enforcement boundary for Files, Shell, Browser, Agents, and Computer tools, decoupling remote identity from the single OpenAI `ControlPlaneTunnelID` into per-principal identity (`tunnel:<id>`, `hub:embedded:<id>`, `hub:<remoteHubID>`, `uid:<uid>:local_mcp`) backed by distinct per-launch ingress tokens and additive SQLite schema v15. Remote PCs connect outbound to a Split Hub over a single-port WSS reverse MCP link (`/hub/v1/connect`, pure-Go RFC 6455 transport with zero new third-party dependencies).

**Tech Stack:** Go 1.26.9, `github.com/modelcontextprotocol/go-sdk v1.8.0`, `modernc.org/sqlite v1.59.0`, existing `internal/authserver` / `internal/oauthresource` / `internal/authstore`, SwiftUI (`desktop/macos`), Go + WebView2 (`desktop/windows`).

**Design Spec:** [2026-12-17-universal-mcp-hub-design.md](../specs/2026-12-17-universal-mcp-hub-design.md)

---

## Global Constraints

1. **Zero regressions on existing V2 channels:** Existing OpenAI Secure MCP Tunnel (`tunnel-client` → `tunnel:<ControlPlaneTunnelID>`) and `codebridged mcp-stdio` remain 100% functional and backward-compatible.
2. **Fail-closed security boundaries:**
   - Never expose unauthenticated HTTP MCP listeners.
   - Never log, persist in SQLite/audit, or pass in `argv` any Bearer token, OAuth secret, enrollment code, or device key.
   - `local_mcp` Bearer tokens ONLY work on Embedded local PC (`localhost`) and are rejected by Split Hubs and peer-routed calls.
   - Non-loopback `-mcp-http-listen` without TLS requires explicit `-mcp-behind-reverse-proxy` + `https://` `-mcp-public-url` (or explicit `-mcp-insecure-lan` opt-in).
   - `Host` and `Origin` validation enforced on HTTP MCP endpoints to block DNS rebinding and CSRF.
   - `DAEMON_COMPUTER_TCC_MUST_BE_NONE` stays intact; `codebridged` never holds TCC grants.
   - Managed PC platform scope: macOS + Windows (keep `signed_owner_app_required` intact); Linux targets standalone `codebridge-hub` (`CGO_ENABLED=0`).
3. **Bounded resources:** WebSocket frames capped at 4 MiB, stateful Streamable HTTP sessions capped at 256 (`SessionTimeout: 30m`), per-host in-flight calls capped at 16, hub global in-flight calls capped at 64.
4. **Remote approval-gated tools (2A):** Over `hub:*` principals, `browser_*` (and optional `agent_*`) return client-neutral non-blocking `approval_required` JSON (no OpenAI `_meta["codebridge/approval"]`), while `tunnel:*` keeps existing widget metadata untouched.
5. **Desktop UI boundary (3A):** macOS and Windows UIs cover single-PC connections (Local MCP stdio + Embedded HTTP toggle/config, Universal Hub link pairing/disconnect, OpenAI Tunnel) + per-principal permissions + Activity principal filtering. Multi-PC Hub admin operations live in `codebridge-hub` / `codebridged hub` CLI & loopback Admin API.
6. **Git discipline:** Commit and immediately push each verified slice to `origin/main`. Never stage pre-existing unrelated files (`.github/workflows/sync-wiki.yml`, `.rwiki/`).

---

## Review Focus

- **Auth & principal isolation:** Verify distinct per-launch ingress tokens cannot cross-impersonate `tunnel:*`, `hub:embedded:*`, `hub:<id>`, or `uid:*`. Verify `local_mcp` Bearer token cannot reach remote peers or Split Hub.
- **Schema compatibility:** Verify `NormalizeToolSchema` produces strict Gemini/Muse-safe schemas (`$schema` stripped, `$defs`/`$ref` inlined with cycle guard, nullable types flattened, object `properties` always present, `additionalProperties` cleaned in `universal` profile) while keeping `raw` profile untouched.
- **Multi-PC routing & liveness:** Verify single-PC implicit default vs. ≥2 PCs failing closed without `host`; `host` stripped before forwarding; immediate cancellation on disconnect; supersede on reconnect; disconnect on credential revoke.
- **Migration & contracts:** Verify SQLite v14→v15 forward-only migration with automatic backup; `schema/hostipc/v1/methods.json` and `schema/hostipc/v1/hub.json` match `internal/hostipc/methods.go`.

---

## File Structure

### Slice 1 — Multi-Principal Decoupling, Schema v15, Universal Compat & `mcp-stdio`
- **Create:**
  - `schema/store/v15/schema.sql`, `schema/store/v15/schema.go`
  - `internal/mcphub/compat/schema.go`, `internal/mcphub/compat/compat.go`, `internal/mcphub/compat/compat_test.go`
  - `internal/daemon/principal_test.go`
- **Modify:**
  - `internal/runtime/store.go` (`SchemaVersion = 15`), `internal/runtime/migrate.go` (add `schemaV15`)
  - `internal/runtime/tool_calls.go`, `internal/runtime/tool_calls_test.go`, `internal/runtime/migrate_test.go`
  - `internal/daemon/ingress.go`, `internal/daemon/nativefilecontrol.go`, `internal/daemon/mcpserver.go`, `internal/daemon/mcptoolaudit.go`
  - `internal/daemon/nativefiletrust.go`, `internal/daemon/nativeshelltrust.go`, `internal/daemon/nativecomputertrust.go`, `internal/daemon/trustedexecution.go`
  - `internal/daemon/nativefiletools.go`, `internal/daemon/nativeshelltool.go`, `internal/daemon/nativeshelljobs.go`, `internal/daemon/fasttools.go`
  - `internal/daemon/mcpprojectmanagement.go`, `internal/daemon/mcpbrowsertools.go`, `internal/daemon/mcpagenttools.go`, `internal/daemon/mcpevents.go`
  - `internal/daemon/runtimecommand.go`, `internal/daemon/daemon.go`, `internal/daemon/config.go`
  - `internal/daemon/mcpstdio.go`, `cmd/codebridged/main.go`

### Slice 2 — Unified `internal/mcphub` (Streamable HTTP + SSE + Auth) & Embedded Mode
- **Create:**
  - `internal/mcphub/tokens.go`, `internal/mcphub/tokens_test.go`
  - `internal/mcphub/auth.go`, `internal/mcphub/auth_test.go`
  - `internal/mcphub/security.go`, `internal/mcphub/security_test.go`
  - `internal/mcphub/provider.go`, `internal/mcphub/local_provider.go`
  - `internal/mcphub/server.go`, `internal/mcphub/server_test.go`
  - `internal/daemon/embeddedhub.go`, `internal/daemon/embeddedhub_test.go`
- **Modify:**
  - `internal/authserver/server.go`, `internal/authserver/token.go`, `internal/authserver/server_test.go` (configurable scopes, neutral branding, public URL handling)
  - `internal/daemon/config.go`, `internal/daemon/daemon.go`, `cmd/codebridged/main.go`

### Slice 3 — Single-Port WSS Reverse MCP Link, Multi-PC Router & Split Server
- **Create:**
  - `internal/mcphub/ws.go`, `internal/mcphub/ws_test.go` (pure-Go RFC 6455 WS server/client, 4 MiB frame cap, ping/pong, HTTP proxy CONNECT)
  - `internal/mcphub/link_protocol.go` (envelope types, hello/catalog/call/cancel/ping)
  - `internal/mcphub/registry.go`, `internal/mcphub/registry_test.go` (host registry, enrollment via `internal/authstore`, reverse RPC multiplex, concurrency caps, supersede/revoke)
  - `internal/mcphub/router.go`, `internal/mcphub/router_test.go` (`host_list`, union tool catalog, `host` schema injection/stripping, `/hosts/{host_id}/mcp` + `/sse`, `tools/list_changed`)
  - `internal/mcphub/admin.go`, `internal/mcphub/admin_test.go` (loopback admin API & hub CLI helpers)
  - `internal/mcphub/hub_runner.go` (shared entrypoint for `cmd/hub` & `codebridged hub`)
  - `internal/daemon/hublink.go`, `internal/daemon/hublink_test.go` (`HubLinkSupervisor`: enroll, persist `hub-link.json` & `hub-link-cred.json`, pinned `hub_id`, reconnect backoff, proxy/TLS)
  - `cmd/hub/main.go`
  - `deploy/Dockerfile.hub`, `deploy/Caddyfile.hub`
- **Modify:**
  - `internal/daemon/config.go`, `internal/daemon/daemon.go`, `internal/daemon/mcpstdio.go` (`-hub-url`, `-hub-token-file`), `cmd/codebridged/main.go` (`hub` subcommand)
  - `Makefile` (build `codebridge-hub`)

### Slice 4 — Host IPC, macOS & Windows Desktop UI Integration & Docs
- **Create:**
  - `schema/hostipc/v1/hub.json`
  - `internal/daemon/hubipc.go`, `internal/daemon/hubipc_test.go`
  - `desktop/macos/Sources/CodeBridgeIPC/HubWire.swift`
  - `desktop/macos/Tests/CodeBridgeIPCTests/HubWireTests.swift`
- **Modify:**
  - `internal/hostipc/hello.go`, `internal/hostipc/methods.go`, `schema/hostipc/v1/methods.json`
  - `internal/daemon/hostipcapi.go`, `internal/daemon/runtimecommand.go`
  - `desktop/macos/Sources/CodeBridgeApp/DaemonClient.swift`, `DesktopWorkspaceViewModel.swift`, `DesktopWorkspaceView.swift`, `DesktopManagementViews.swift`, `RecordsViewModel.swift`, `RecordsView.swift`, `Resources/en.lproj/Localizable.strings`, `Resources/zh-Hans.lproj/Localizable.strings`
  - `desktop/windows/bridge/bridge.go`, `desktop/windows/bridge/bridge_test.go`, `desktop/windows/bridge/ui/index.html`, `desktop/windows/bridge/ui/app.js`
  - `README.md`, `.env.example`, `docs/universal-mcp.md`

---

## Slice 1: V2 Multi-Principal Decoupling, Schema v15, Universal Compat & `mcp-stdio`

### Task 1.1: SQLite Schema v15 (`mcp_tool_calls.principal_id`)
- [ ] **Step 1 (RED):** Add migration & principal filtering tests in `internal/runtime/tool_calls_test.go` verifying `SchemaVersion == 15`, `RecordToolCall` persists `PrincipalID`, `ListToolCalls` filters by `PrincipalID` (and returns `PrincipalID` on summary/detail + `DistinctPrincipals` in stats), and opening a v14 database migrates cleanly to v15 with backup. Run `go test ./internal/runtime/...` and verify failure.
- [ ] **Step 2 (GREEN):** Create `schema/store/v15/schema.sql` (`ALTER TABLE mcp_tool_calls ADD COLUMN principal_id TEXT NOT NULL DEFAULT ''; CREATE INDEX idx_mcp_tool_calls_principal ON mcp_tool_calls(principal_id, id DESC);`) and `schema/store/v15/schema.go`. Bump `SchemaVersion = 15` in `internal/runtime/store.go`, register `schemaV15` in `internal/runtime/migrate.go`, and update `internal/runtime/tool_calls.go`.
- [ ] **Step 3 (VERIFY):** Run `go test ./internal/runtime/...` and confirm all tests pass.

### Task 1.2: Distinct Ingress Tokens & Context-Aware Multi-Principal Resolution
- [ ] **Step 1 (RED):** Write `internal/daemon/principal_test.go` covering:
  - Distinct ingress tokens (`tunnelToken`, `embeddedHubToken`, `splitHubToken`) map to distinct `CallerPrincipal` (`tunnel:<id>`, `hub:embedded:<localHubID>`, `hub:<remoteHubID>`) while same-UID Unix socket maps to `uid:<uid>:local_mcp`.
  - Wrong token or cross-token presentation is rejected (`401`).
  - File/Shell/Computer/TrustedExecution grants for `tunnel:<id>` do NOT authorize `hub:<remoteHubID>` or `hub:embedded:<localHubID>` (and vice versa).
  - Host IPC trust status/grant/revoke accept explicit optional `principal_id` (defaulting to legacy principal when omitted) and list configured principals.
  - `browser_*` / `agent_*` over `hub:*` returns non-blocking client-neutral `approval_required` JSON without OpenAI `_meta["codebridge/approval"]`, while `tunnel:*` preserves existing widget metadata.
  - `mcp_tool_calls` audit records persist the actual `PrincipalID`.
  Run `go test ./internal/daemon -run TestPrincipal` and verify failure.
- [ ] **Step 2 (GREEN):** Update `internal/daemon/ingress.go`, `nativefilecontrol.go`, `mcpserver.go`, `mcptoolaudit.go`, trust files (`nativefiletrust.go`, `nativeshelltrust.go`, `nativecomputertrust.go`, `trustedexecution.go`), tool handlers (`nativefiletools.go`, `nativeshelltool.go`, `nativeshelljobs.go`, `fasttools.go`, `mcpprojectmanagement.go`, `mcpbrowsertools.go`, `mcpagenttools.go`, `mcpevents.go`), and `runtimecommand.go` / `daemon.go`.
- [ ] **Step 3 (VERIFY):** Run `go test ./internal/daemon/...`.

### Task 1.3: Universal Compatibility Layer (`internal/mcphub/compat`) & Upgraded `mcp-stdio`
- [ ] **Step 1 (RED):** Write `internal/mcphub/compat/compat_test.go` testing:
  - `NormalizeToolSchema` in `universal` profile: strips `$schema`, inlines `$defs`/`$ref` (with cycle detection), flattens `["string","null"]` and `anyOf` nullables, ensures object `properties: {}`, removes `additionalProperties: false` noise, preserves required fields.
  - `raw` profile passes schemas through unchanged.
  - OpenAI widget tools (`codebridge_app_*`) and `_meta` (`openai/*`, `ui`, `codebridge/approval`) are stripped cleanly for non-OpenAI clients.
  - `EnsureTextFallback` guarantees non-empty `TextContent` when `StructuredContent` is returned while preserving `ImageContent`.
  - Neutral `Instructions` builder.
  Run `go test ./internal/mcphub/compat/...` and verify failure.
- [ ] **Step 2 (GREEN):** Implement `internal/mcphub/compat/schema.go` and `compat.go`, integrate into `internal/daemon/mcpstdio.go` and `cmd/codebridged/main.go` (`-schema-profile universal|raw`).
- [ ] **Step 3 (VERIFY & COMMIT):** Run `make ci`, commit Slice 1, and push to `origin/main`.

---

## Slice 2: Unified `internal/mcphub` (Stateful Streamable HTTP + SSE + Auth) & Embedded Mode

### Task 2.1: Generalize `internal/authserver` for Universal MCP Clients
- [ ] **Step 1 (RED):** Add tests in `internal/authserver/server_test.go` for configurable scopes (default `codebridge.mcp` + compat `codebridge.read`), neutral CodeBridge consent copy, and reverse-proxy public `https://` issuer URL. Verify failure.
- [ ] **Step 2 (GREEN):** Update `internal/authserver/server.go` and `token.go` keeping all existing defaults backward-compatible for V1 callers.
- [ ] **Step 3 (VERIFY):** Run `go test ./internal/authserver/...`.

### Task 2.2: Revocable Bearer Token Store, OAuth/Bearer Auth & DNS Rebinding Guard
- [ ] **Step 1 (RED):** Write `internal/mcphub/tokens_test.go`, `auth_test.go`, and `security_test.go` covering:
  - Token create/list/verify/revoke (`cbk_...`, SHA-256 hashed, `0600` atomic JSON, expiry, `scope_channel`, `allow_computer`, `allowed_hosts`).
  - `local_mcp` token rejected in Split Hub mode and on non-local peers.
  - OAuth 2.1 JWT verification (embedded AS + external JWKS), RFC 9728 metadata endpoints (`/.well-known/oauth-protected-resource`, `.../mcp`, `.../hosts/{id}/mcp`), `single_user` vs `multi_account` account resolution (`sub` / `email` / custom claim, fail-closed when missing).
  - `Host` and `Origin` header validation (loopback + configured public URL allowlist; rejects forged Host / foreign Origin).
  Run `go test ./internal/mcphub/...` and verify failure.
- [ ] **Step 2 (GREEN):** Implement `internal/mcphub/tokens.go`, `auth.go`, `security.go`.
- [ ] **Step 3 (VERIFY):** Run `go test ./internal/mcphub/...`.

### Task 2.3: Stateful Streamable HTTP + Legacy SSE Server & Embedded Daemon Wiring
- [ ] **Step 1 (RED):** Write `internal/mcphub/server_test.go` and `internal/daemon/embeddedhub_test.go` testing:
  - Stateful Streamable HTTP (`POST`/`GET`/`DELETE /mcp`, session reuse, session cap 256) and opt-in stateless mode.
  - Legacy SSE (`/sse` + `/messages`) end-to-end tool listing and tool call via `go-sdk` client.
  - `universal` vs `raw` schema profile on HTTP MCP endpoints.
  - Embedded Hub inside `codebridged` (disabled by default; enabled via `-mcp-http-listen` or `embedded-hub.json`; refuses non-loopback HTTP without TLS/proxy/opt-in; authenticates to local `mcp.sock` with `d.embeddedHubToken`).
  Run `go test ./internal/mcphub/... ./internal/daemon -run TestEmbeddedHub` and verify failure.
- [ ] **Step 2 (GREEN):** Implement `internal/mcphub/provider.go`, `local_provider.go`, `server.go`, `internal/daemon/embeddedhub.go`, and wire flags into `internal/daemon/config.go`, `daemon.go`, `cmd/codebridged/main.go`.
- [ ] **Step 3 (VERIFY & COMMIT):** Run `make ci`, commit Slice 2, and push to `origin/main`.

---

## Slice 3: Single-Port WSS Reverse MCP Link, Multi-PC Routing & Split Server

### Task 3.1: Pure-Go RFC 6455 WebSocket Transport (`internal/mcphub/ws.go`)
- [ ] **Step 1 (RED):** Write `internal/mcphub/ws_test.go` covering upgrade handshake, client masking, text/binary frames, fragmented frames, 4 MiB frame cap rejection, Ping/Pong heartbeat & dead-timeout detection, Close frame, TLS verification, and `HTTP_PROXY`/`HTTPS_PROXY` CONNECT tunneling. Verify failure.
- [ ] **Step 2 (GREEN):** Implement `internal/mcphub/ws.go` with zero external dependencies beyond Go stdlib.
- [ ] **Step 3 (VERIFY):** Run `go test -race ./internal/mcphub -run TestWS`.

### Task 3.2: Reverse MCP Host Registry & Multi-PC Router
- [ ] **Step 1 (RED):** Write `internal/mcphub/registry_test.go` and `router_test.go` covering:
  - PC enrollment via `internal/authstore` (`enr_...` → `dev_...`) + canonical persisted `hub_id` handshake.
  - Two concurrent PCs (e.g., macOS + Windows) connected over `/hub/v1/connect`.
  - `host_list` returns both PCs with status, OS/arch, labels, capabilities, and tool counts (filtered by `AccountID` and token `allowed_hosts`).
  - Union tool catalog injects optional `host` argument; 1 online PC defaults automatically; ≥2 online PCs without `host` fails closed listing online hosts; `host` is stripped before forwarding to the target PC.
  - `/hosts/{host_id}/mcp` and `/hosts/{host_id}/sse` expose native single-PC schemas without `host`.
  - Disconnect immediately cancels in-flight calls; reconnect supersedes old connection; revoke closes live connection; concurrency limits (16/host, 64 global) enforced; `notifications/tools/list_changed` fanned out on host online/offline/catalog sync.
  Verify failure.
- [ ] **Step 2 (GREEN):** Implement `internal/mcphub/link_protocol.go`, `registry.go`, `router.go`, and wire multi-PC routing into `server.go`.
- [ ] **Step 3 (VERIFY):** Run `go test -race ./internal/mcphub/...`.

### Task 3.3: PC-Side `HubLinkSupervisor`, Split Server Binary, Admin CLI & Remote `mcp-stdio`
- [ ] **Step 1 (RED):** Write `internal/daemon/hublink_test.go` and `internal/mcphub/admin_test.go` covering:
  - `HubLinkSupervisor` enrollment, persistence of `hub-link.json` & `hub-link-cred.json` (`0600`), pinned `hub_id` mismatch rejection, backoff reconnect, dialing local `mcp.sock` with `d.splitHubToken`, and clean shutdown/disconnect.
  - Split Hub Admin loopback API & CLI subcommands (`enroll create`, `hosts list|revoke|rotate`, `tokens create|list|revoke`, `doctor`).
  - `codebridged mcp-stdio -hub-url ... -hub-token-file ...` bridging local stdio AI clients to a multi-PC Hub.
  Verify failure.
- [ ] **Step 2 (GREEN):** Implement `internal/daemon/hublink.go`, `internal/mcphub/admin.go`, `hub_runner.go`, `cmd/hub/main.go`, update `internal/daemon/config.go`, `daemon.go`, `mcpstdio.go`, `cmd/codebridged/main.go`, `Makefile`, `deploy/Dockerfile.hub`, and `deploy/Caddyfile.hub`.
- [ ] **Step 3 (VERIFY & COMMIT):** Cross-compile check (`GOOS=linux/darwin/windows GOARCH=amd64/arm64` for `cmd/hub` with `CGO_ENABLED=0`, plus darwin/windows for `cmd/codebridged`), run `make ci` and `make test-race`, commit Slice 3, and push to `origin/main`.

---

## Slice 4: Host IPC, macOS & Windows Desktop UI Integration, Docs & Final Verification

### Task 4.1: Host IPC `hub.*` Contract & Daemon Handlers
- [ ] **Step 1 (RED):** Write `internal/daemon/hubipc_test.go` testing `hub.status`, `hub.configure`, `hub.disconnect`, `hub.embedded_status`, `hub.embedded_configure`, `hub.token_rotate` (app-only, live signature re-check, capability-gated, secret-free status responses, atomic persistence, contract validation against `schema/hostipc/v1/methods.json` and `schema/hostipc/v1/hub.json`). Verify failure.
- [ ] **Step 2 (GREEN):** Add `CapHub` and `MethodHub*` in `internal/hostipc/hello.go` & `methods.go`, create `schema/hostipc/v1/hub.json`, update `schema/hostipc/v1/methods.json`, implement `internal/daemon/hubipc.go`, wire in `internal/daemon/hostipcapi.go` & `runtimecommand.go` (`principals_list`).
- [ ] **Step 3 (VERIFY):** Run `go test ./internal/hostipc/... ./internal/daemon/...`.

### Task 4.2: macOS (`CodeBridge.app`) & Windows (`CodeBridge.exe`) UI Integration
- [ ] **Step 1 (RED):** Add Swift wire decoding/encoding tests in `desktop/macos/Tests/CodeBridgeIPCTests/HubWireTests.swift` and Go bridge tests in `desktop/windows/bridge/bridge_test.go`. Verify failure.
- [ ] **Step 2 (GREEN):**
  - Update macOS `CodeBridgeIPC/HubWire.swift`, `CodeBridgeApp/DaemonClient.swift`, `DesktopWorkspaceViewModel.swift`, `DesktopWorkspaceView.swift`, `DesktopManagementViews.swift`, `RecordsViewModel.swift`, `RecordsView.swift`, and en/zh-Hans `Localizable.strings` with:
    - Connections: Local MCP (`mcp-stdio` + Embedded HTTP toggle/URL/token rotate/client JSON snippet copy), Universal Remote Hub pairing/disconnect card, and existing OpenAI Tunnel card.
    - Permissions: per-principal picker/cards (Local MCP / Embedded HTTP / Universal Hub / OpenAI Tunnel) targeting `principal_id` on Files/Shell/Desktop/Trusted Execution grants.
    - Activity (`RecordsView`): principal filter & principal badge.
  - Update Windows `desktop/windows/bridge/bridge.go`, `ui/index.html`, and `ui/app.js` with matching Connections, per-principal Permissions, and Activity principal filtering.
- [ ] **Step 3 (VERIFY):** Run `swift test --package-path desktop/macos` and `go test ./desktop/windows/bridge/...`.

### Task 4.3: Documentation, Client Configs & Full Release Verification
- [ ] **Step 1:** Update `README.md`, `.env.example`, and add `docs/universal-mcp.md` with step-by-step client configurations for Muse, Gemini, Claude, ChatGPT, Cursor, Codex, and Antigravity (both Embedded and Split modes, plus multi-PC usage).
- [ ] **Step 2:** Run ALL verification gates fresh:
  - `make ci`
  - `make test-race`
  - `make vulncheck`
  - `make staticcheck`
  - `swift test --package-path desktop/macos`
  - Cross-platform compile matrix for `cmd/hub` and `cmd/codebridged`
- [ ] **Step 3:** Commit Slice 4 and push cleanly to `origin/main`, verifying `git status` leaves untouched pre-existing files undisturbed.
