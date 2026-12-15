---
name: codebridge-messaging
description: Bidirectional messaging between ChatGPT (Chat, Dot, or subagents) and CodeBridge on the connected Mac. Use when the user asks to send a notification/result back to their Mac, inspect recent host messages, subscribe to CodeBridge host.message events, or report subagent task progress and completion.
---

# CodeBridge Host Messaging

Use this skill for bidirectional messaging between ChatGPT (standard chats, Dot, or subagents) and the connected macOS host running CodeBridge.

## Available Capabilities

1. **MCP Event `host.message` (Mac -> ChatGPT / Dot)**
   - Triggered when the user sends a message from CodeBridge.app ("Messages" / 「消息通道」), the local CLI (`codebridged msg send`), or a local MCP agent (`message_dispatch`).
   - Supports optional subscription filters:
     - `channel` (string, e.g. `"default"`, `"code"`, or a repo name)
     - `target` (string, optional routing label such as a subagent name, workflow, or role)
   - Event payload fields: `message_id`, `channel`, `task_id`, `target`, `sender`, `text`, `truncated`, `metadata`.

2. **MCP Tool `message_post` (ChatGPT / Dot / Subagent -> Mac)**
   - Sends a message, status update, or final result back to CodeBridge on the Mac.
   - Persists to the local message timeline, shows a live notification in CodeBridge.app, and wakes any local `message_wait` caller.
   - Parameters:
     - `summary` (required): concise human-readable message or task outcome.
     - `channel` (optional, default `"default"`): echo the incoming `channel` when replying to an event.
     - `task_id` (optional): echo the incoming `task_id` when replying to a host task so CodeBridge correlates the thread.
     - `sender` (optional): identify the origin clearly (for example `"chatgpt"`, `"dot"`, or `"dot:reviewer"`).
     - `status` (optional): one of `"completed"`, `"progress"`, `"failed"`, `"blocked"`, or `"info"`.
     - `payload` (optional): structured JSON object (metrics, file paths, findings, commit SHAs, etc.).
     - `idempotency_key` (recommended): stable key (for example `"<task_id>:<status>"` or `"<task_id>:final"`) so retries never create duplicate entries.

3. **MCP Tool `message_get` (Read History / Full Payload)**
   - Fetch one full message by `message_id` whenever a `host.message` event has `truncated: true`.
   - Or list recent messages filtered by `task_id`, `channel`, `direction` (`"outbound"` / `"inbound"`), and `limit`.

## Standard Workflows

### A. Proactive Notification from Any ChatGPT Chat
When a user asks ChatGPT to notify their Mac, record a summary on CodeBridge, or hand results back to a local agent:
- Call `message_post` directly with `summary`, `sender: "chatgpt"`, appropriate `status` (`"info"` or `"completed"`), optional `channel`, and a stable `idempotency_key`.
- No prior `host.message` subscription is required to call `message_post`.

### B. Event-Driven Tasks in Dot / Subagents
1. Subscribe to CodeBridge's `host.message` event (optionally filtering by `channel` and/or `target`).
2. When a `host.message` event arrives:
   - If `truncated: true`, call `message_get(message_id=...)` first to read the complete payload.
   - Route to the requested `target` subagent or workflow if specified.
   - Optionally call `message_post` with `status: "progress"` on long tasks.
   - When finished (or blocked/failed), ALWAYS call `message_post` with the same `task_id` and `channel`, `status: "completed"` (or `"failed"` / `"blocked"`), a clear `summary`, optional structured `payload`, and a stable `idempotency_key`.

## Safety & Hygiene Rules
- **Never loop**: `message_post` never fires outbound `host.message` webhooks, and you must not re-dispatch inbound replies as new tasks.
- **No secrets**: Never put API keys, bearer tokens, passwords, or webhook signing secrets in `summary` or `payload`.
- **Keep `summary` concise**: Put short readable conclusions in `summary` and machine-readable details in `payload`.
- **Local-only tools**: `message_dispatch`, `message_list`, `message_wait`, and `message_subscriptions` are intentionally local-only (`local_mcp`) and are not exposed to remote ChatGPT callers.
