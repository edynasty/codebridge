---
name: codebridge-ops
description: Inspect the user's single-machine CodeBridge V2 daemon through discovered tools, native absolute-path files, managed Browser and permission-gated Computer capabilities. Use for read-only diagnosis; use codebridge-write for mutations and codebridge-subagent for authorized durable Runs.
---

# Operating CodeBridge V2

Use only tools actually discovered on the connected daemon. Call `health` first;
registration is not authorization or proof that a provider is ready. A Files Only
connection exposes only `health/read/write/edit/list`; do not invent missing tools.
There is no device selection, workspace discovery or arbitrary `bash` tool in V2.

## Native files

- `list` takes an absolute native directory `path`, optional `offset/limit`.
- `read` takes an absolute native file `path`, optional source-byte `offset/limit`.
- File access requires the user's local full-access grant for this ingress caller
  class. A remote model cannot grant, renew or revoke it; permission denial is not
  an invitation to bypass through another capability.
- This grant is not macOS Full Disk Access and does not authorize Browser,
  Computer, Project tools or agent Runs. Sensitive files readable by the user's
  OS identity may be reachable; never broaden the user's task to inspect secrets.
- Native text files are bounded UTF-8, not binary files. Page offsets and digest
  describe source bytes even when known daemon secrets are masked.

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
