---
name: codebridge-setup
description: Check CodeBridge connectivity and help set up projects and permissions on the connected Mac. Use when the user asks to connect, configure, or diagnose CodeBridge from ChatGPT, Gemini, Muse, or another MCP client.
---

# Connect CodeBridge to this Mac

CodeBridge supports both the OpenAI Secure MCP Tunnel (ChatGPT App binding) and the built-in Universal HTTP MCP server (for Gemini, Muse, Claude, Cursor, and multi-PC Hubs). The connected Mac is the execution host. Live preview and Computer UI availability can vary by client; a preview limitation does not make the plugin desktop-only.

1. Call `health`; report daemon status, version, caller class, store, tunnel state, and socket transport. A running tunnel or HTTP server does not prove desktop availability or authorize file/shell operations.
2. If needed, call `ping` to demonstrate daemon reachability through the current authenticated ingress. `ping` does not prove other tools have permission.
3. Call `project_list` to show projects visible to this caller (across all online machines on a multi-machine hub; pass the exact returned `project_id` on subsequent calls for automatic routing without any `host` argument). Use `computer_displays` only for a passive display-readiness check; listing displays must not capture pixels.
4. If `project_list` or file/shell tools return `permission_denied: native_files_grant_required` or `native_shell_grant_required`:
   - Grants in CodeBridge are bound per authenticated remote principal (OpenAI Tunnel, Embedded HTTP MCP Hub, or Split Hub) OR via the owner-approved shared wildcard principal **`All Remote AI Endpoints (remote:all)`**.
   - Guide the user to open **CodeBridge.app → Permissions & Security (权限与安全)** and click **"Authorize All Remote Endpoints (一键授权全部远程端点)"** (or grant the specific Embedded HTTP MCP / Tunnel endpoint directly).
5. If the desired local folder is not registered, ask for its exact absolute path, then call `project_add` only with the path the user authorizes. Do not guess paths or silently expand writable scope.
6. Distinguish client connector access from CodeBridge grants (Files Access, Shell Access, Desktop Access) and macOS TCC privacy permissions (Screen Recording, Accessibility, Input Monitoring). Do not send the user to a Trusted Execution window; it no longer exists.
7. Report what was directly checked, what failed, and the minimum next step. Never claim a successful connection based only on tool discovery.
