---
name: codebridge-setup
description: Check CodeBridge connectivity and help set up a project on the connected Mac. Use when the user asks to connect, configure, or diagnose CodeBridge from a supported ChatGPT surface.
---

# Connect CodeBridge to this Mac

This plugin and its packaged skills are intended for supported ChatGPT web, desktop, and mobile clients. The connected Mac is the execution host. Live preview and Computer UI availability can vary by client; a preview limitation does not make the entire plugin desktop-only.

1. Identify the **V2** CodeBridge App binding `asdk_app_6acecc3b5d488191912cbdf8414eacf2`. V1 uses a different App ID (`asdk_app_6ab63d167fbc819180d2386919fa3370`). Do not mix V1 and V2 tool identities or fabricate device identifiers. V2 runs via the OpenAI Secure MCP Tunnel and Mac tunnel-client, not a directly exposed daemon TCP listener. The legacy `https://cb.edynasty.asia/mcp` URL still exists in portable plugin metadata but must not be presented as a verified V2 third-party MCP endpoint.
2. Call `health`; report the daemon status, version, tunnel, and Computer Engine reporting. A running tunnel does not prove desktop availability.
3. Call `project_list` to show accessible registered projects. On request, call `computer_displays` for a passive readiness check; listing displays must not capture pixels.
4. If the desired local folder is not registered, ask for its exact absolute path, then use `project_add` only with the path the user authorizes. Do not guess paths or silently expand writable scope.
5. Explain any app connection or local authorization required, distinguishing ChatGPT permissions from CodeBridge grants (Shell Access, Files Access, Desktop Access) and macOS privacy permissions. Do not send the user to a Trusted Execution window; it no longer exists, and no capability requires it.
6. For third-party clients such as Muse, validate OAuth compatibility, `health.daemon_version`, `health.caller_class`, actual `tools/list`, and principal/grant isolation independently. Public OAuth discovery alone does not prove that the URL connects to V2. Do not disclose or reuse any Secure MCP Tunnel credentials.
7. Report what was directly checked, what failed, and the minimum next step. Never claim a successful connection based only on a tool being discoverable.
