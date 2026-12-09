---
name: codebridge-agent
description: Policy notice — local coding-agent delegation (omp, opencode, codex, agent_start) is temporarily disabled on CodeBridge. Use direct file, search, edit, and shell tools instead.
---

# Local coding agents are temporarily disabled

Local coding-agent delegation (`omp`, `opencode`, `codex`) and the MCP agent tools (`agent_start`, `agent_status`, `agent_result`, `agent_cancel`, `runs_list`, `events_wait`) are **temporarily disabled** on this CodeBridge host to avoid long-connection instability.

## Mandatory rules

1. **Do NOT call `agent_start`, `agent_status`, `agent_result`, `agent_cancel`, `runs_list`, or `events_wait`.** These tools are disabled on the daemon by default.
2. **Do NOT invoke `omp`, `opencode`, or `codex` (or launch detached/background coding-agent jobs) through `bash`.**
3. Perform repository inspection, code edits, builds, and test verification directly with CodeBridge's native file, batch search/read/outline/edit, and shell tools (see `codebridge-code`).
4. If the user explicitly asks to delegate work to a local agent (`omp` / `opencode` / `codex`), inform them that local agent tools are currently disabled by default in CodeBridge (`-enable-agent-tools` / `CODEBRIDGE_ENABLE_AGENT_TOOLS=1` is required to re-enable them) and offer to complete the task directly with CodeBridge's native code tools instead.
