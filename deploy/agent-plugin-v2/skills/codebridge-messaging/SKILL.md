---
name: codebridge-messaging
description: Bidirectional messaging and task-completion notifications between AI clients (ChatGPT, Dot, Gemini, Muse, or subagents) and CodeBridge on the connected Mac. Use when the user asks to notify their Mac, inspect recent host messages, subscribe to CodeBridge host.message events, push task completions via hooks or static webhooks, or report subagent task progress and completion.
---

# CodeBridge Host Messaging & Completion Hooks

Use this skill for bidirectional messaging and task-completion notifications between AI clients (ChatGPT, Dot, Gemini, Muse, or subagents) and the connected macOS host running CodeBridge.

## Available Capabilities

1. **MCP Event `host.message` + Static HTTP Webhooks (Mac -> ChatGPT / Dot / Any Bot)**
   - Triggered when the user sends a message from CodeBridge.app ("Messages" / 「消息通道」), the local CLI (`codebridged msg send` / `codebridged msg hook`), the HTTP hook endpoint (`POST /hooks/task-complete` or `POST /hooks/message`), a local MCP agent (`message_dispatch`), or automatically when a background run finishes (`channel: "runs"`).
   - Delivered to both:
     - Active **MCP Events `host.message` subscriptions** (supported over OpenAI Tunnel AND Embedded HTTP MCP `/mcp`), filtered by optional `channel` and `target`.
     - Owner-configured **Static HTTP Webhooks** (configured in CodeBridge.app → Messages → Subscriptions & Webhooks) so any Dot, bot, or local/cloud relay receives active JSON pushes (`X-CodeBridge-Event`, optional HMAC-SHA256 `X-CodeBridge-Signature`) without requiring MCP Events handshake.
   - Event payload fields: `message_id`, `channel`, `task_id`, `target`, `sender`, `status`, `text`, `truncated`, `metadata`.

2. **MCP Tool `message_post` (AI Client / Dot / Subagent -> Mac)**
   - Sends a message, status update, or final task result back to CodeBridge on the Mac.
   - Persists to the local message timeline, triggers a macOS desktop notification with sound, and wakes any local `message_wait` caller.
   - Parameters:
     - `summary` (required): concise human-readable message or task outcome.
     - `channel` (optional, default `"default"`): echo the incoming `channel` when replying to an event.
     - `task_id` (optional): echo the incoming `task_id` when replying to a host task so CodeBridge correlates the thread.
     - `sender` (optional): identify the origin clearly (for example `"chatgpt"`, `"gemini"`, `"dot"`, or `"dot:reviewer"`).
     - `status` (optional): one of `"completed"`, `"progress"`, `"failed"`, `"blocked"`, or `"info"`.
     - `payload` (optional): structured JSON object (metrics, file paths, findings, commit SHAs, etc.).
     - `idempotency_key` (recommended): stable key (for example `"<task_id>:<status>"` or `"<task_id>:final"`) so retries never create duplicate entries.

3. **MCP Tool `message_get` (Read History / Full Payload)**
   - Fetch one full message by `message_id` whenever a `host.message` event has `truncated: true`.
   - Or list recent messages filtered by `task_id`, `channel`, `direction` (`"outbound"` / `"inbound"`), and `limit`.

4. **HTTP Hook Endpoints & Local CLI (Scripts / CI / Local Agents -> Mac & Dot)**
   - `POST /hooks/task-complete` (and `POST /hooks/message`) on the Embedded HTTP MCP server (authenticated with the Embedded Hub Bearer or OAuth token): records the completion, triggers a macOS desktop notification (`notify_mac: true` by default), and fans out to all matching MCP Event subscriptions and static HTTP webhooks.
   - Local CLI shortcut: `codebridged msg hook -task <id> -status completed "Build & deploy finished"`.

## Standard Workflows

### A. Proactive Notification to Mac
When a user asks you to notify their Mac, report a task completion, or hand results back to a local agent:
- Call `message_post` directly with `summary`, `sender` (e.g. `"chatgpt"`, `"gemini"`, `"dot"`), appropriate `status` (`"completed"`, `"failed"`, or `"info"`), optional `channel`, and a stable `idempotency_key`.
- No prior `host.message` subscription is required to call `message_post`.

### B. Event-Driven Tasks in Dot / Subagents
1. Subscribe to CodeBridge's `host.message` event (or register a static HTTP webhook URL in CodeBridge.app → Messages).
2. When a `host.message` event arrives:
   - If `truncated: true`, call `message_get(message_id=...)` first to read the complete payload.
   - Route to the requested `target` subagent or workflow if specified.
   - Optionally call `message_post` with `status: "progress"` on long tasks.
   - When finished (or blocked/failed), ALWAYS call `message_post` with the same `task_id` and `channel`, `status: "completed"` (or `"failed"` / `"blocked"`), a clear `summary`, optional structured `payload`, and a stable `idempotency_key`.

## Safety & Hygiene Rules
- **Never loop**: `message_post` never fires outbound `host.message` webhooks, and you must not re-dispatch inbound replies as new tasks.
- **No secrets**: Never put API keys, bearer tokens, passwords, or webhook signing secrets in `summary` or `payload`.
- **Keep `summary` concise**: Put short readable conclusions in `summary` and machine-readable details in `payload`.
- **Local-only tools**: `message_dispatch`, `message_list`, `message_wait`, and `message_subscriptions` are intentionally local-only (`local_mcp`) and are not exposed to remote callers.
