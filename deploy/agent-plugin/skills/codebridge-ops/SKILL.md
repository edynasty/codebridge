---
name: codebridge-ops
description: Inspect the user's single-machine CodeBridge V2 daemon through discovered tools, native absolute-path files, managed Browser and permission-gated Computer capabilities. Use for read-only diagnosis; use codebridge-write for mutations and codebridge-subagent for authorized durable Runs.
---

# Operating CodeBridge V2

Use only tools actually discovered on the connected daemon. Call `health` first;
registration is not authorization or proof that a provider is ready. The native
Pi-compatible set is `read`, `write`, `edit`, `bash`, `grep`, `find`, and `ls`.
There is no device selection or workspace discovery.

## Native files

- File tools take absolute native paths. `read` supports source-byte `offset/limit`.
  `ls` takes an optional limit; `find` uses a glob; `grep` accepts regex/literal,
  optional glob, case folding, context and limit.
- `write {path,content}` creates or atomically replaces text. `edit` takes
  `edits:[{oldText,newText}]`; every oldText must be unique and edits must not overlap.
- File access requires the user's durable local principal/path/action grant. A
  remote model cannot grant, renew or revoke it; permission denial is not an
  invitation to bypass through another capability.
- This grant is not macOS Full Disk Access and does not authorize Bash, Browser,
  Computer, Project tools or agent Runs. Native text is bounded UTF-8, not binary.

## Native Bash

- `bash {command,cwd,timeout?}` executes on the real macOS host. `cwd` is an
  absolute starting directory; timeout is seconds and is optional.
- Bash has a separate durable owner grant for full command execution as the
  daemon's macOS user. **cwd and Native Files roots are not a sandbox.** Commands
  can reach every file, network and process capability available to that identity,
  still subject to macOS TCC.
- Cancellation, MCP disconnect, daemon shutdown, timeout and revocation terminate
  the managed process group. Never use Bash to evade a denied file/domain grant.

## Managed Browser

Use the discovered `browser_*` schema. Start requires a parent `session_id`;
returned `browser_session_id`, `profile_id`, page IDs and observation refs are
locators, not grants. Old IDs never authorize a new managed identity or site.
Browse/profile/site and credential authority are separate local Policy decisions.

Use `browser_observe` and target-cited `browser_act`. No caller JavaScript,
selectors, coordinates, raw HTML, cookies or password reads. Respect
`approval_required`, `auth_required`, stale observation and withheld-output
responses. Human login belongs to the local UI; never silently acquire Computer
control or retry a stale action against a rematched target.

## Computer and approvals

Use only discovered `computer_*` schemas. A live signed App, its OS grants,
Policy and current observation/lease must all admit an action. Missing App,
human hold, stale frame or unsafe daemon TCC means unavailable/refused, not a
fallback to Browser or shell. Do not request OS permissions on behalf of the user.

Approval decisions are UI-only. The model must not invoke `approval_decide`,
`approvals_pending` or use tokens from hidden `_meta`. Do not claim an approval
or action succeeded unless its returned result proves it.

## Scope

One daemon, one eventual Tunnel and one plugin; do not propose Fleet, Gateway or
multi-machine routing. P20/browser_executor and WebRTC readiness are independent
release gates, not capabilities enabled by Native Files authority.
