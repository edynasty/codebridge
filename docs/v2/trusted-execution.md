# Shell Access and capability authorization

Status: App **`shell-access-20261025-632435e`** is deployed on 2026-10-25; the backend
remains **`unattended-20261025-632435e`**, schema **11**. CodeBridge.app no longer
exposes a **Trusted Execution…** window: Shell, Files, Desktop, Agent and Browser
are each authorized by their own surface. The App-only update changed no schema
and no daemon authorization path.

## 1. App surfaces

| Need | Surface in the signed App | Effect |
| --- | --- | --- |
| Native `bash` | Main menu → **Shell Access…** | One principal-bound grant for broad commands as the daemon's macOS user, until revoked |
| Native Files | Settings & Diagnostics → **Advanced Permissions → Files Access…** | Exact roots and actions, until revoked |
| Desktop observation/control | Main menu → **Desktop Access…** | One persistent principal-bound Computer authorization, until revoked |
| Agent and Browser | Approval prompts and their own grants | Per-request or durable decisions in their own scope |

There is no Trusted Execution window and no policy editor. Nothing requires one:
a Shell grant does not widen Files, Agent, Browser or Desktop Access, and none of
those imply Shell.

## 2. Shell Access

### Enable

1. Open the CodeBridge menu bar item.
2. Choose **Shell Access…**.
3. Confirm **Allow Full User Shell**.

The grant binds to the authenticated endpoint (`tunnel:<id>` for the remote
endpoint, or the local MCP principal) and stays live across Sessions and daemon
restarts until it is revoked. Only one live Shell grant exists per principal.

Scope is deliberate and broad: non-interactive commands run as the daemon's macOS
user. `cwd` is a starting directory, not a sandbox; commands may use the network,
change files and start child processes. The grant never grants or bypasses macOS
privacy permissions (TCC).

`bash` without a live grant fails with `native_shell_grant_required`. That refusal
is final: retrying, changing `cwd`, or asking again does not create authority. Only
the owner can change it locally.

### Verify

- Call `bash` with an absolute `cwd` inside the intended project, for example
  `pwd; git status`.
- Journal: `native_shell.grant.created`, `native_shell.grant.revoked`, plus the
  `bash` request/denied/completed audit entries with command digests, never command
  text.
- Status: `runtime.command native_shell_trust_status` (signed App only).

### Revoke

Choose **Shell Access…** again and select **Revoke and Stop Active Commands**. This
stops active managed process groups, blocks future calls and records the revocation.
Completed effects are not undone. **Stop Agent Control Immediately** (⌘⇧Esc) is a
Computer input stop and does not revoke Shell access.

## 3. Agent, Browser and Desktop

- **Agent.** `agent_start` requires an approval decision or an existing policy that
  admits the exact Project, provider, model, autonomy, timeout and concurrency.
  A Shell, Files or Desktop grant never authorizes a Run. `agent_cancel` requires
  only Run ownership and remains usable after a policy is revoked or denied.
- **Browser.** `browser_start`/`browser_act` use their own per-request approvals and
  named-profile readiness. Neither a Shell grant nor a Desktop Access grant
  substitutes for browser authority.
- **Desktop.** `computer_start` requires the separate persistent Desktop Access
  grant, bound to the authenticated endpoint and reused across ComputerSessions
  until revoked. Computer never uses per-operation approval. macOS Screen
  Recording, Accessibility and Input Monitoring remain separate prerequisites.
- Approval prompts for Browser, Agent and other protected capabilities remain
  UI-only; no model-visible tool can grant or widen them.

## 4. Compatibility with schema 11

Removing the configuration window did not remove the backend:

- `trusted_execution_policies`, `native_shell_grants.scope/roots_json/allow_network`
  and `sessions.principal_id` remain part of schema 11. Existing policy rows are
  still read and enforced on every request, including expiry checks.
- No App surface creates a new policy. Existing `trusted_unattended` and
  `restricted_unattended` policies therefore keep applying exactly as configured
  until they expire or are revoked.
- A pre-existing project-scoped Shell grant keeps its sandboxed
  `sandbox-exec` behavior (Project roots, isolated HOME/TMP, policy network bit).
  A new grant created from **Shell Access…** is the full-user scope described in
  §2; the App does not create project-scoped grants.
- `runtime.command trusted_execution_status` and `trusted_execution_revoke` remain
  available to the signed App and operator tooling for status and revocation;
  they are no longer exposed by a window. `trusted_execution_apply` remains routed
  for compatibility but has no App entry point, so guidance must not send a user to
  configure a policy.
- Model-visible tool descriptors still mention a Trusted Unattended policy because
  the daemon still honors one. Treat that as compatibility, not as an instruction
  to open a window.
- Rollback is unchanged: schema 11 is forward-only. Revoke live grants before
  downgrading; a downgraded binary cannot read schema 11, so restore a store backup
  or forward-fix.

## 5. Restart, power and rollback

- Grants and policies are durable; a daemon restart preserves them and a new
  Session inherits the same authority.
- The bounded Remote availability power window was configured only from the removed
  Trusted Execution window. A previously armed window is stored in the App's
  preferences and is reconciled at launch until its recorded expiry; it cannot be
  extended or re-armed from the current App. Quitting the App releases its power
  assertion immediately. After expiry, verify `pmset -g assertions` contains no
  `CodeBridge unattended availability` entry.
- Rollback: revoke Shell, Files and Desktop grants in their own windows, then
  downgrade. Migration is forward-only.

## 6. Limits

- The full-user Shell grant is not sandboxed. It constrains nothing except the
  managed process group lifecycle (timeout, disconnect, shutdown, revocation).
- A pre-existing project-scoped Shell grant constrains `bash` files and network; it
  does not constrain an Agent provider that runs with its own OS authority.
- Browser named-profile readiness, provider executables, models and macOS TCC are
  independent prerequisites; no grant substitutes for them.
- Real ChatGPT/Tunnel acceptance, host widget rendering and remote human decisions
  are not proven by local tests.
- Locked-host graphical access is not created by any grant. It requires a separately
  approved, Apple-authenticated Screen Sharing/Remote Management session; see
  [Unattended remote desktop](unattended-remote-desktop.md).
