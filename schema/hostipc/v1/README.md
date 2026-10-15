# Host IPC v1 — language-neutral schema

Contract version: `1.1` (architectural closure). Frozen JSON-RPC envelope unchanged; `1.0` remains supported for diagnostics/UI services, not Computer authority.
This directory is the source of truth for the `codebridged` ↔ `CodeBridge.app` wire. Go and
Swift bindings are hand-written against these files; the schema is never generated from Go or
Swift structs.

## 1. Transport

- Unix domain socket in a `0700` per-user directory.
- Default path: `$HOME/Library/Application Support/CodeBridge/run/hostipc.sock`.
- Override: environment `CODEBRIDGE_HOSTIPC_SOCKET` or daemon flag `-host-socket`.
- `codebridged` listens; `CodeBridge.app` connects. The socket is unlinked and re-created on daemon start.
- No TCP listener exists for Host IPC in any configuration.

## 2. Framing

```
frame   := u32be header || payload[header & 0x7fffffff]
header  : bit 31 = 0  -> JSON control frame
          bit 31 = 1  -> binary attachment frame
          bits 0..30 = payload byte count (unsigned, big-endian)
```

- **JSON control frame** — payload is one complete UTF-8 JSON-RPC 2.0 message (object). No newline
  delimiter, no length inside the JSON.
- **Binary attachment frame** — payload is `u32be metaLen || meta JSON || raw bytes`. `meta` is an
  `attachment` object (`envelope.json#/$defs/attachment`). An attachment is always preceded by the
  control message that references `attachment_id`; the reference is what binds bytes to a message.
  Phase 0 sends no attachment frames (no Computer methods are implemented); the framing is defined
  now so Phase 1 does not renegotiate the wire.

Bounds (both peers MUST enforce them and fail closed):

| Frame | Maximum payload | Violation |
| --- | --- | --- |
| JSON control | 1 MiB (`1048576`) | error `-32020 frame_limit`, then close |
| binary attachment | 16 MiB (`16777216`) | error `-32020 frame_limit`, then close |

A payload length of `0`, a truncated frame, or a JSON control payload that is not a single JSON
object is a protocol error: `-32700 parse` (unreadable bytes) or `-32600 invalid_request`
(well-formed but not an object), then close.

## 3. Messages

Standard JSON-RPC 2.0. `jsonrpc` MUST be `"2.0"`.

- `request` — has `id` (string or number, echoed verbatim), `method`, optional `params` (object).
- `response` — has `id` and exactly one of `result` / `error`.
- `notification` — has `method`, no `id`. Notifications are never answered.

Bidirectional: the daemon both serves and issues requests/notifications to a connected app.

## 4. Handshake

The first message from a connecting app MUST be `host.hello`
(`hello.json#/$defs/helloRequest`). Any other message first is rejected with
`-32002 not_initialized`.

```
host.hello  params {protocol:{major:1,minor:1}, app_version, role:"app",
                    capabilities:["computer_state","notify","runtime"], bundle_id?, pid?}
            result {accepted:true, protocol:{major:1,minor:1}, daemon_version,
                    capabilities:[...], role:"app"}
```

Version rule:

- `major` MUST equal `1`. Any other value is `-32000 protocol_major_mismatch` and the connection is
  closed — a major mismatch disables the app's services (fail closed).
- Supported client minors are `{daemonMinor, daemonMinor-1}`. The daemon minor is `1`, supporting
  clients `1` and `0`. Outside that set: `-32001 protocol_minor_unsupported`, close.
- On acceptance the negotiated minor is `min(client, daemon)`.
- Unknown fields in any message are ignored. Unknown `capabilities` entries are ignored.

## 5. Authentication

Two independent checks, both fail closed:

1. **Peer UID.** `getpeereid`/`LOCAL_PEERCRED` on the accepted socket MUST equal the daemon's
   effective UID. Mismatch: `-32010 unauthorized_peer`, close.
2. **Live app code signature.** For `role:"app"`, the daemon reads the peer PID with
   `getsockopt(SOL_LOCAL, LOCAL_PEERPID)` on the live socket and validates the *running* process with
   the Security framework: `SecCodeCopyGuestWithAttributes({kSecGuestAttributePid})` +
   `SecRequirementCreateWithString("anchor apple generic and certificate leaf[subject.OU] = \"<TEAM>\" and identifier \"<BUNDLE>\"")`
   + `SecCodeCheckValidity`. Missing/failed: `-32010 unauthorized_peer`, close.

Never used for authentication: the self-reported `bundle_id`, the self-reported `pid`, the peer's
executable path, or a file-only `codesign` check. Those are hints for diagnostics only.

If the daemon has no configured signing identity (`-app-team-id` / `-app-bundle-id`), `role:"app"` is
rejected with `-32010 unauthorized_peer` and reason `signing_identity_not_configured`. There is no
debug bypass.

Roles other than `app` (`diagnostics`, `harness`) never require a code signature and never receive
`local_ui` or `computer` powers (§6).

## 6. Services, roles, direction and Phase 0 availability

The ComputerProvider lives **inside CodeBridge.app**: operation requests (`computer.describe`,
`targets`, `open_session`, `observe`, `act`, `control`, `close_session`) go **daemon → app**.
The sole reverse Computer method is `computer.state`, an acknowledged safety-state report
added in 1.1, never an operation/grant command. Operation methods remain unavailable at this
checkpoint; MCP does not expose Computer tools merely because reporting is supported.

Machine-readable table: `methods.json`. Directions:

| Direction | Meaning |
| --- | --- |
| `app_to_daemon` | the app/CLI sends it; the daemon answers |
| `daemon_to_app` | the daemon sends it; the app answers (provider side) |
| `daemon_to_app_notification` | one-way daemon → app |

| Method | Direction | Roles | Phase 0 |
| --- | --- | --- | --- |
| `host.hello` | app → daemon | app, diagnostics, harness | implemented |
| `host.health` | app → daemon | app, diagnostics, harness | implemented |
| `host.native_host_smoke` | app → daemon | app, diagnostics, harness | implemented (fixed check set, no caller argv) |
| `host.phase0_probe` | app → daemon | app, diagnostics | debug-gated (§7); otherwise unsupported |
| `host.prepare_restart` | app → daemon | app | `-32601 unsupported` (frozen, not faked) |
| `runtime.health` | app → daemon | app | served only when a runtime store is wired |
| `runtime.events` | app → daemon | app | served only when a runtime store is wired |
| `runtime.command` | app → daemon | app | typed setup/import and approval management; runtime capability + live signature recheck |
| `approval.decision` | app → daemon | app | durable decision; runtime capability + live signature recheck |
| `computer.state` | app → daemon | app | added in 1.1; store + capability gated (§10) |
| `computer.describe` | **daemon → app** | app | `-32601 unsupported` (Phase 1 does not issue it) |
| `computer.targets` | **daemon → app** | app | `-32601 unsupported` (Phase 1 does not issue it) |
| `computer.open_session` | **daemon → app** | app | **implemented (Phase 1 LOCAL)** |
| `computer.observe` | **daemon → app** | app | **implemented (Phase 1 LOCAL)**; the result references `attachment_id` and the image follows as a binary attachment frame |
| `computer.act` | **daemon → app** | app | **implemented (Phase 1 LOCAL)**; the daemon exposes `move` and `wait` only and refuses other kinds `unsupported_action_kind` before the App |
| `computer.control` | **daemon → app** | app | **implemented (Phase 1 LOCAL)**; `resume_agent` accepts a human actor only, the App refuses the model path with `human_hold` |
| `computer.close_session` | **daemon → app** | app | **implemented (Phase 1 LOCAL)** |
| `approval.present` | **daemon → app** | app | `-32601 unsupported` |
| `approval.cancel` | **daemon → app** | app | `-32601 unsupported` |
| `notify.post` | **daemon → app** (notification) | app | implemented (daemon sends) |

Authorization order for an inbound request: unknown method or non-`app_to_daemon` direction →
`-32601 unsupported`; known `app_to_daemon` method with a role that may not call it →
`-32011 role_forbidden`; registered handler missing → `-32601 unsupported`.

A `diagnostics` or `harness` connection never receives `local_ui` or Computer powers: it can call
`host.hello`, `host.health` and `host.native_host_smoke` only, and gets `-32601` for every method the
daemon issues to the app.

### 6.1 Computer operations (Phase 1 LOCAL)

The daemon issues `computer.*` operation requests only on the single signature-verified app
connection that owns `computer.state` reporting AND negotiated the `computer` capability
(capability-only gating, additive inside 1.1: a peer that does not request `computer` never gets
it, and an older daemon never advertises it). Binding operations to the reporting connection is
deliberate: the daemon drives only a host whose engine it has an acknowledged reporting
relationship with, and losing that connection suspends the durable projection.

`computer.observe` results reference an image by `attachment_id`; the bytes follow immediately as
one binary attachment frame (§2). The daemon's read loop accepts exactly one attachment after the
response that armed it; an unsolicited attachment frame is still `-32600 invalid_request` and the
connection closes.

## 7. `host.phase0_probe` (debug only)

Gated by `CODEBRIDGE_PHASE0_DEBUG=1`. Absent the gate the method is `-32601 unsupported`.
Allows `role:"app"` (live signature verified) or `role:"diagnostics"` (same UID), as in §6.
Params: `{probe:string, args?:[string], timeout_ms?}`; caller argv is ignored.
Harness names include `permissions`, `signing`, `native-host`, `harness`, `lock-state`, and
`input-monitor`. The daemon resolves `CODEBRIDGE_PHASE0_PROBE` (absolute executable) and
spawns that exact binary with fixed argv, without a shell or caller-selected executable.
The additional `daemon-permissions` and `daemon-files-folders` names call read-only macOS
native APIs **in the daemon PID**, without spawning a child. They require macOS/CGO and
the same explicit debug/probe configuration; other platforms return an explicit error.
Native ScreenCaptureKit calls have a 10s deadline each, folder reads 5s per root, and the
listen-only event tap a 3s observation window. These native deadlines are fixed, not
controlled by the harness `timeout_ms` override. An API timeout/error or an allocated tap
without observed delivery is not proof of a TCC denial. No pixels, filenames or input
content are reported. Result: `{exit_code, stdout, stderr, timed_out}`; `stdout` is the
native JSON report for these names, including actual PID, parent PID and signing identity.
`timed_out` describes a harness process deadline; inspect native API statuses separately.
There is no general argv exec method and no computer injection method in Host IPC v1.

## 8. Error codes

| Code | Name | Meaning |
| --- | --- | --- |
| `-32700` | `parse` | frame bytes are not valid JSON |
| `-32600` | `invalid_request` | JSON is not a JSON-RPC 2.0 object |
| `-32601` | `unsupported` | unknown or not-yet-implemented method |
| `-32602` | `invalid_params` | params do not match the schema |
| `-32603` | `internal` | daemon-side failure |
| `-32000` | `protocol_major_mismatch` | `major != 1`; connection closed |
| `-32001` | `protocol_minor_unsupported` | minor outside `{N, N-1}`; connection closed |
| `-32002` | `not_initialized` | non-hello first message |
| `-32010` | `unauthorized_peer` | peer UID or live code-signature failure; connection closed |
| `-32011` | `role_forbidden` | role not permitted for this method |
| `-32020` | `frame_limit` | frame payload outside bounds; connection closed |

## 9. Files

| File | Contents |
| --- | --- |
| `envelope.json` | JSON-RPC 2.0 envelope, error, attachment |
| `hello.json` | `host.hello` params/result, protocol, capabilities, roles |
| `host.json` | `host.*` params/results |
| `computer.json` | Computer operation params/results (unimplemented at this checkpoint) |
| `computer-state.json` | acknowledged App → daemon safety-state snapshots (1.1) |
| `approval.json` | `approval.*` params/results |
| `notify.json` | `notify.post` params |
| `runtime.json` | `runtime.*` params/results |
| `methods.json` | method → request/result schema, direction, roles, Phase 0 availability |

## 10. Computer safety state reporting (1.1)

`computer.state` is a JSON-RPC **request**, not a notification. The reply means Runtime has
committed the host projection, ComputerSession changes and journal entries in one SQLite
transaction. The App reports locally applied transitions; it never waits for daemon approval
to stop input. No polling is used as controller authority. A lost ACK does not authorize input.

### Ownership and ordering

- Only a signature-verified `app` connection with minor ≥1 and negotiated `computer_state`
  may report. No diagnostic/harness/model route can call this method as an App.
- The first accepted report binds one live socket as the reporting owner; competing sockets
  are rejected, not silently elected. The owner's first report is `sequence=1`, `reason=reset`.
- `arbiter_instance` is a fresh UUID per engine/connection lifetime. Reconnect uses a NEW
  instance, controller `none`, no active sessions, invalid frames/queued input, and conservative
  human hold for every surviving session. An instance already retired cannot be reused.
- Subsequent sequence numbers are contiguous, scoped to that instance, and bounded to JSON's
  exact integer range. Runtime's own journal `seq`/`pos` are separate daemon-assigned cursors.
- A duplicate of the latest semantically identical decoded snapshot returns its original ACK
  without journal duplication. Older sequence, gap, changed duplicate and wrong instance fail
  closed. Unknown fields are ignored, not included in replay identity. Retransmission cannot
  overwrite newer state. No durable provider outbox or exactly-once claim across App crashes.

### Projection and safety

The bounded snapshot carries host environment/permission states and the complete set of native
session states: id, state, controller, epoch, geometry generation and human hold. No pixels,
frames, grants, approval tokens, input actions or human actor credentials cross this method.
The daemon owns domain IDs, grants and journal; reporting cannot create sessions or widen policy.
Unknown session IDs are rejected. Missing nonterminal domain sessions are suspended, not closed.
Within an instance epochs/geometry cannot decrease, safety transitions advance epoch, and
terminal sessions never resurrect. Invalidating transitions clear stored frame/lease projections.
Non-available environment or missing Computer permission cannot support active/agent state.

Human hold is durable and survives omission, reset, disconnect and daemon restart. A native
report is a state observation, never a human authorization token for a future operation. Phase 1
must route verified human actions separately; model-supplied `actor` metadata is not proof.

### Failure and upgrade

On reporting-socket EOF, Runtime journals loss and atomically suspends all nonterminal Computer
sessions, controller `none`, human hold true, frame/lease invalid. Startup performs the same
recovery before serving clients. A persistence error blocks readiness rather than acknowledging
a fictitious commit. The App independently revokes local authority before reconnect/reset.
Unknown methods/capability or a 1.0 peer disable Computer use; ordinary diagnostics/UI may still
interoperate. A stuck/unreadable transport cannot permit injection: local input validation is
always authoritative. No report ACK is a control lease. Future reverse operation dispatch must
not synchronously wait on the socket reader that delivers its own response.

`display_off_awake` is distinct from `system_sleep`; both suspend Computer and invalidate
authority, but display-off does not assert that daemon work or the OS slept. Permission readings
are observations only: the OS must be queried again at actual capture/input boundaries.

## 11. Local approval management (additive inside 1.1)

The same signed App may run `--approvals-only`, negotiating only `runtime` and
notification/host services. This mode is not a new identity or an authorization
bypass. The daemon checks role, negotiated runtime capability, and the live peer
signature on every `runtime.command` and `approval.decision` request. Diagnostics,
harness, unsigned peers, peers without the capability, and changed live identities
cannot decide or manage approvals.

`runtime.command` retains `{command,args}` and `{command,ok,detail}`. New commands:

```json
{"command":"approval_status","args":{}}
{"command":"approval_revoke","args":{"grant_id":"grt_example","approval_id":"apr_example"}}
```

`approval_status` detail is `runtime.json#/$defs/approvalStatusDetail`: required
`approval_api_version:1`, `once_ttl_seconds:300`, UTC RFC3339 `server_time`, and
non-null `pending`/`grants` arrays. It returns every live approval-bound Once and
at most 100 recently ended Once records. No token is present in either projection.
Pending includes the original request route, durable Session owner class, full
verb/selector/Session, summary, deadline, and effective allowed scopes. Route and
Session owner are separate: secure-fill intentionally requests local-only
`secret.read` approval for a potentially remote-owned Session.

`approval_revoke` detail is one `runtime.json#/$defs/approvalGrant`. The store
transaction validates both IDs against the same approval-bound Once, atomically
ends unused authority and journals the revoke. Repeats return the actual terminal
state without another event. `consumed` means admission already happened: revoke
does not undo or stop that operation. Status states are `live`, `consumed`,
`revoked`, `expired`, `invalidated`, with terminal reason and observed end time.
Historical terminal approvals may have ambiguous channel semantics; no historical
origin is guessed or backfilled. Legacy invalidated unbounded grants have empty
`expires_at`, never a newly issued five-minute window.

Original `remote_human` requests remain once/session-only even when decided via
`local_ui`, and cannot grant `secret.read`/`cloud.upload`. The actual store decision
transaction checks pending status, the exact ten-minute deadline, open Session,
original route and decision channel, using durable verb/selector/Session values.
New Once grants expire exactly five minutes after decision. Revoke, consumption,
expiry, Session closure and restart are terminal; the daemon invalidates all old
approval-bound Once and pending requests before accepting connections. Cleanup
failure aborts startup rather than continuing with old authority.

Store/read/audit failures are explicit RPC errors (`approval_management_failed`
for unavailable durable projections), never successful empty arrays. Invalid
revoke parameters are `invalid_params`. Decision refusals preserve stable reasons
such as `approval_expired`, `approval_not_pending`, `approval_scope_widening`, and
`approval_verb_forbidden`. Clients must treat timeouts as unknown outcome and
refresh status, not replay Allow. They must reject unsupported status API/TTL,
show stale/unreachable separately from empty, and never automatically fall back
to `runtime.health.approvals` as a complete management contract.

Isolated signed acceptance uses a fresh daemon data/run directory and socket,
explicit `CODEBRIDGE_HOSTIPC_SOCKET` in that process environment (never global
`launchctl setenv`), and the signed App with `--approvals-only`. Create inert
request-only fixtures through the durable approval service, with separate Session
IDs for Deny, Once/Revoke and expiry. Read `approval_status`, decide the exact ID
with `approval.decision`, reread status, then revoke the returned exact binding.
Do not start Browser/Computer/Agent engines, read credentials, or use production
directories. Unit IPC fixtures use `credentialIPCTestDaemon` /
`credentialIPCTestDial`; their verifier seam proves protocol authorization logic,
not the real Apple signature boundary or visible human UI acceptance.

