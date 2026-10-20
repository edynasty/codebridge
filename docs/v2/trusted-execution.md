# Trusted unattended execution

Status: **implemented on branch `feat/trusted-unattended-20261020`; not deployed.**
Real remote end-to-end (ChatGPT host, real Tunnel) remains OPEN and is a release
gate, not a claim of this branch.

## 1. Product modes

One signed-owner decision in CodeBridge.app's **Trusted Execution…** window
selects one mode for one authenticated principal (`tunnel:<id>` for the remote
endpoint, or the local MCP principal):

| Mode | Files | Shell | Agent | Browser | Computer |
| --- | --- | --- | --- | --- | --- |
| `interactive` | Policy/approval only | Policy/approval only | Policy/approval only | Policy/approval only | Native Computer grant + approval |
| `trusted_unattended` | exact Project roots, `read/list` or `write/edit` | project sandbox, network bit | provider/model/autonomy/timeout/concurrency ceiling | exact sites + named profiles | observe/input bits |
| `restricted_unattended` | `none` or `read_only` | off | `read-only` | exact sites + named profiles | observe only |

A policy is a **ceiling**, not a bypass. Explicit `deny` Policy rules win.
Requests outside the ceiling still require a human decision. `secret.read`,
credential use, Native Computer grants, macOS TCC, human takeover and the
emergency stop are never implied.

## 2. Data and transactions

Schema 11 adds:

- `sessions.principal_id` — Session ownership is bound at creation.
- `native_shell_grants.scope`, `roots_json`, `allow_network` — `project` grants
  carry the exact roots; legacy rows default to `macos_user_identity`.
- `trusted_execution_policies` — one live row per `(caller_class, principal_id)`,
  with a unique partial index, revision, expiry and revoke fields.

`ReplaceTrustedExecutionAuthority` writes the policy, the Native Files grant and
the Native Shell grant in one SQLite transaction, revoking the previous grants in
the same transaction. `RevokeTrustedExecutionAuthority` is atomic and idempotent.

## 3. Enforcement points

| Request | Check |
| --- | --- |
| Native Files | Live grant roots/actions; project root canonicalization at policy apply |
| `bash` | Project grant → `/bin/bash --noprofile --norc` under `sandbox-exec`; cwd must resolve inside roots; symlink escape refused |
| `agent_start` | Policy Project/provider/model/autonomy/timeout + live run count below concurrency |
| `agent_cancel` | Policy Project/provider; model/timeout not re-checked |
| `browser_start` / `browser_act` | Policy Project + canonical site; named profile must be durable and ready |
| `computer_start` | Policy observe/input **and** live Native Computer grant |
| Remote approval | Token bound to the authenticated principal, single use, TTL, cross-principal attempt consumes it |

Shell sandbox: read access to system and toolchain paths (`/System`, `/usr`,
`/bin`, `/sbin`, `/Library/Developer`, `/opt/homebrew`, `/usr/local`,
`/private/etc`, timezone), read/write only inside Project roots plus an isolated
HOME/TMP, network only when the policy enables it. The sandbox profile is not a
replacement for macOS TCC and does not grant it.

## 4. Operations

### Enable

1. Register the Project and confirm its root is writable (Projects window).
2. Open **Trusted Execution…**, select mode and exact Projects.
3. Choose file access, Shell and network, Agent provider/model/autonomy and
   concurrency, Browser sites (canonical `https://host:port`), named profiles,
   Computer observe/input, and an optional expiry.
4. Save. The window shows mode, revision and principal.

First configuration of Computer still needs the separate Desktop Access window
and macOS Screen Recording / Accessibility / Input Monitoring grants.

### Verify

- Status: `runtime.command trusted_execution_status` (signed App only).
- Journal: `trusted_execution.policy.updated`, `trusted_execution.policy.revoked`,
  `native_file.grant.*`, `native_shell.grant.*`.
- Shell smoke: `bash {"command":"pwd; git status","cwd":"<project root>"}`.
  A command outside the roots returns `native_shell_scope_denied`; a network
  call fails while `shell_network` is off.

### Revoke

- **Emergency Revoke** stops active project Shell process groups, revokes the
  policy and its Files/Shell grants, and revokes Computer trust used by the mode.
- Individual revoke remains available for Files, Shell, Desktop Access and
  approval grants in their own windows.
- Expiry is checked on every read; an expired policy behaves like Interactive.

### Restart and rollback

- Policy and grants are durable; a daemon restart preserves them and a new
  Session inherits the same ceiling.
- Sessions created before schema 11 carry no principal and therefore no trusted
  authority. Open a new Session in the Project; ownership is bound at creation
  and is immutable afterwards.
- Rollback: revoke in the App before downgrading. A downgraded binary cannot read
  schema 11; restore a store backup or forward-fix. Migration is forward-only.

## 5. MCP surface

No new model-visible tools. The existing descriptors document that a matching
Trusted Unattended policy admits `agent_start`, `browser_start` and
`computer_start` without a new local click, and that `bash` runs project-scoped
under a sandbox. UI-only tools (`approval_decide`, `approvals_pending`,
`events_wait`) remain app-visible only.

## 6. Limits

- The project sandbox constrains files and network for `bash`; it does not
  constrain an Agent provider that runs with its own OS authority.
- Legacy full-user Shell grants keep their broad scope and are not created by a
  policy. They remain a separate, explicit owner decision.
- Browser named-profile readiness, provider executables, models and macOS TCC
  are independent prerequisites; a policy never substitutes for them.
- Real ChatGPT/Tunnel acceptance, host widget rendering and remote human
  decisions are not proven by local tests.
