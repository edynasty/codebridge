# CodeBridge V2 Provider Contracts

Status: **contract baseline — revised by the 2026-10-02 architecture review**

This document defines where functionality plugs into V2, which contracts are frozen now, and which are intentionally left undefined. Exact language-level signatures are written in Phase 0/1; responsibilities, dependency direction and the rules below are binding.

## 1. Contract tiers

| Tier | Meaning | Contracts |
| --- | --- | --- |
| **Frozen v1** | only additive changes inside V2 | AgentProvider; ComputerProvider (Host IPC `computer` service); Host IPC envelope and handshake; capability descriptor; event emission; artifact; error model |
| **Internal port** | Go interfaces inside `codebridged`; may change freely | ingress adapters, SecretStore, ApprovalPresenter, Notifier, TunnelSupervisor |
| **Deferred** | named, intentionally undefined; only binding constraints | CloudProvider, workspace checkpoint, standalone MediaProvider, SkillProvider, ControlPlane / Fleet, sandbox execution |

Why fewer frozen families than the previous nine: only AgentProvider and ComputerProvider have an implementation today or in Phase 1. Freezing an interface without an implementation freezes guesses — for example, an upload-a-snapshot CloudProvider does not match Codex Cloud's GitHub-based environments, and a TransportProvider duplicates what `tunnel-client` and MCP transports already are.

## 2. Dependency rules

```text
Bridge kernel ──> domain services ──> provider ports <── provider implementations
                                      (Go interface or Host IPC schema)
```

1. A provider imports only its port, the event-emission contract and the error model.
2. **No provider calls another provider.** Composition belongs to domain services (for example Runtime coordinating checkpoint and cloud) or to Bridge requests (an agent that needs the computer calls CodeBridge tools as `agent_internal`).
3. Out-of-process providers are reached only through versioned Host IPC. The IPC schema is language-neutral and lives in the repository; it is never generated from Swift or Go structs.
4. Providers never decide policy. They report capabilities and autonomy so Policy can decide.
5. Providers never persist CodeBridge lifecycle truth. They emit events; Runtime commits them.
6. The Bridge kernel and domain services never import a concrete provider, platform SDK or upstream module.

## 3. Common provider elements

Every provider exposes:

- **Describe** — provider id, implementation version, contract version, explicit capability flags, limits;
- **Health** — `ok | degraded | unavailable` with a reason;
- **Errors** — the categories in §11;
- **Cancellation** — honored promptly;
- **Idempotency key** — accepted on mutating operations that a caller may retry.

## 4. Capability descriptor (frozen v1)

Every tool the Bridge exposes declares:

- **name** — stable; a breaking change takes a new name;
- **input and output schema** — output schemas are mandatory (V1 already declares them in `internal/manager/tool_output.go`);
- **permission verb and selector extractor** — how the resource is derived from the arguments;
- **risk class** — `read | write | execute | control | egress`;
- **allowed caller classes** — for example UI-only tools;
- **scope requirements** — project, session or computer session;
- **result visibility** — model-visible content versus widget-only `_meta`;
- **idempotency** — safe to retry, or requires a key.

Tools are registered by domain services into the Bridge kernel's capability registry. There is no separate ToolProvider family.

## 5. AgentProvider (frozen v1)

Purpose: adapt one agent harness into Runtime Runs.

```text
Describe        -> capabilities {resume, history, live_events, cancel, reattach, approval_routing},
                   autonomy modes, models
Start(run_id, project root, task, model, role?, autonomy, provider_session_ref?)
                -> Execution
Execution
  Events        stream of ProviderEvent {normalized kind?, turn_ref?, raw (local only),
                                         provider_session_ref when bound}
  Wait          -> Outcome {status, final output, error category}
  Cancel
  Process       -> process identity {pid, start time, process group}
Reattach(provider_session_ref, process identity) -> Execution      [optional: reattach]
ListSessions / ReadSession(ref, cursor)                             [optional: history]
```

Rules:

- **Bind early.** The provider binds the provider-native session id as soon as live output reveals it. Time/task heuristics are a fallback and must be marked as such.
- **Resume** is `Start` with `provider_session_ref`. Runtime guarantees at most one active Run per ProviderSession.
- **Normalized vs. raw.** Core relies only on normalized kinds (`message`, `tool_call`, `tool_result`, `file_change`, `command`, `error`, `runtime`). Raw records stay local.
- **Truthful autonomy.** The provider declares what each autonomy mode means on this harness (for example OMP `--auto-approve` = full host access; Codex `--full-auto` = Codex's own sandboxed workspace-write mode) and never runs more permissively than the granted mode.
- **Process hygiene.** Harnesses run in their own process group; process identity is reported so recovery can find orphans.
- **Integration mechanism is private.** CLI `exec`, Codex `app-server` JSON-RPC or an SDK is a provider-internal choice that never changes this contract.

V1 mapping: the launch code in `internal/agentops/subagent.go` and the `HarnessSessionAdapter` implementations (`List` / `Discover` / `Read` / `NormalizeLive`) merge into one AgentProvider per harness.

Implementations: OMP, Codex and OpenCode (Phase 3); others later.

### Native intermediate conversation presentation

`agentport.History.ReadSession` reads the existing trusted provider-native store; it does not create a second transcript in Runtime or Journal. A page identifies its provider and native Session. It can span several continuation Runs and MUST NOT be labelled as the exact transcript of one Run.

- Presentation entries retain adapter-supplied role, optional timestamp, tool name/call correlation and status. Absent metadata stays absent; `activity` is presentation metadata, not a new authority or execution event.
- Durable history entries carry `source = {sequence, index}`: one-based adapter record sequence and zero-based presentation index within that record, assigned before presentation filtering. Identity is `(provider, native Session ID, sequence, index)`, not Runtime Journal `pos` or Run `seq`.
- Start at cursor zero and pass `NextCursor` unchanged. Cursors count consumed native records, not returned entries. Empty filtered pages can advance; multiple entries can share a sequence. `EOF` describes only that read.
- JSONL ordering and OpenCode's time/id-ordered offsets are not snapshots. Native rewrites or insertions into earlier ordering invalidate positions/cursors. No cross-provider cursor is meaningful.
- Unknown kinds and hidden reasoning remain excluded. Raw records, tool arguments and local locators are not exported by this projection. Provider text/tool output can still be sensitive: this contract is not remote authorization, sanitization or permission to expose a native transcript to a model.
- The signed-App `run_history` reader resolves the selected Run's durable ProviderSession binding server-side; clients submit only `run_id`, an opaque cursor and a bounded limit. No locator, native ID or provider selector is accepted, and no MCP tool is added. The native view is a sanitized supported projection, not a guaranteed complete or exact per-Run transcript.

`agentport.SnapshotHistory` is an optional read-only extension alongside the unchanged `History` port. `ReadSessionSnapshot(ctx, trustedRef, position, limit, expectedRevision)` returns the existing projected page plus an opaque revision. It never runs the provider, discovers a substitute Session or falls back to arbitrary paths. The signed reader rejects source/binding changes and requires a replacement refresh; append-only live stores may therefore conservatively require refresh too.

OMP/Codex snapshots open the durable locator through a configured `os.Root`, verify the native header identity, bypass cached indexes and check file identity/size/mtime/ctime before and after bounded parsing. OpenCode reads only its exact configured database with `mode=ro` and `query_only`, exact native Session SQL predicates and DB/WAL/journal revision fences; sidecars and descendant symlinks are checked. SQLite may coordinate through SHM; this does not authorize content writes or checkpointing. Its internal pathname reopen is not an isolation guarantee against a hostile same-UID filesystem ABA attacker.

Darwin/Linux snapshot reads are implemented; unsupported platforms fail this optional reader closed rather than pretending history is available. Native sources larger than 64 MiB, unsafe records/paths, unsupported adapters or missing identity remain explicitly unavailable. Server pages consume at most 50 source records, return at most 200 presentation rows and 480 KiB, with full known-secret/source-identifier redaction before 8 KiB field truncation. The UI retains at most 500 rows / 2 MiB and explicitly distinguishes source EOF, filtered/truncated partial coverage, unavailable and stale/error states.

Deterministic native fixtures and real independently signed Host IPC/AppKit verify the reader without provider execution. See [native-history evidence](evidence/phase3-native-history-20261016.md); original presentation contract evidence remains [delivery/history evidence](evidence/phase3-runtime-delivery-20261016.md).


## 6. ComputerProvider (frozen v1)

Purpose: expose computer targets behind an authoritative input arbiter. On macOS this is the Host IPC `computer` service implemented by CodeBridge.app.

```text
describe          -> platform, capabilities {observe, input, preview, ax_tree, targets[]},
                     permission states (screen recording, accessibility, input monitoring)
targets           -> displays (Phase 1); windows and applications as filters / scope
open_session(cmp, target, grants {verbs, app selectors}, lease)        -> session state
observe(cmp)      -> frame {frame_id, image, geometry, arbiter_instance,
                            controller_epoch, geometry_generation}
act(cmp, frame_id, actions[], observe_after)  -> per-action results, optional frame
control(cmp, op, actor)                       -> controller state
    op ∈ acquire_agent | pause | takeover | resume_agent | release
close_session(cmp)
notifications     -> controller.changed, preempted, permission.changed,
                     display.changed, session.state
```

Preview (Phase 2) is an optional capability of the same service: `preview.start`, `preview.signal`, `preview.stop`, with remote human input over the preview data channel.

Every implementation must:

- run the arbiter and the injector in the same process, with a single serialized injector;
- stamp and validate frames as specified in [Architecture](architecture.md) §11.5;
- implement local-input preemption, protected surfaces and held-input release;
- accept `resume_agent` (leaving a human hold) only from a human actor — the local UI or a remote control grant — never from the model path;
- fail closed on unknown state; a restart is a new `arbiter_instance` with `controller = none`;
- never persist frames.

**Reverse path — `computer.state` (App → daemon).** The provider also *reports* what it has already observed and applied locally, as an acknowledged request the daemon commits before answering:

```text
report_state(report) -> {arbiter_instance, sequence, journal_pos}
report
  arbiter_instance  nonempty UUID; new on every App engine/connection restart; never reused
  sequence          positive integer ≤ 2^53-1; first MUST be 1; contiguous, no gaps
  reason            reset | local_input_preemption | suspension | controller_changed |
                    geometry_changed | permission_changed | screen_lock | screen_saver |
                    display_off_awake | system_sleep | fast_user_switch | emergency_stop |
                    session_closed | unknown
  environment       unknown | available | screen_locked | screen_saver | display_off_awake |
                    system_sleep | off_console
  permissions       {screen_recording, accessibility, input_monitoring} each granted|denied|unknown
  sessions[]        ≤128 complete snapshots {computer_session_id, state, controller,
                    controller_epoch, geometry_generation, human_hold}
```

Rules:

- it is a **request with an ACK**, not a notification: it never commands input and never grants; unknown fields are ignored;
- the daemon requires negotiated capability `computer_state` and minor ≥ 1, and the authenticated `app` role;
- one reporting connection owns the path, bound at the first valid `reset`; a concurrent second owner is rejected; ownership is fenced by connection identity, not by a peer-supplied PID. A competing connection is refused with `computer_state_owned` until the previous owner's disconnect hook has released it and committed the suspension, and instance-reuse fencing lives in the durable store, not in an in-memory list;
- the first report of an instance is a `reset` with every session `controller = none` and non-active; older or same-sequence changed payloads and gaps are rejected; a byte-equivalent decoded duplicate may return the original ACK without duplicating the journal;
- same-instance session `controller_epoch` and `geometry_generation` never decrease; terminal (`closed`/`failed`) sessions cannot resurrect; an unknown session id cannot create a record;
- a nonterminal durable session absent from the report becomes `suspended` with controller `none` (never `closed`); `human_hold` is persisted and never cleared by restart or reset, and clearing it in a report is only a native observation — the daemon never treats a report as human authorization;
- connection close and daemon startup recovery suspend the durable projection, controller `none`, human hold true, frames and lease cleared, without inventing a new arbiter epoch;
- no exact-once guarantee across crashes; restart/reconnect reconciles a safe snapshot.

Additional implemented surface:

- **Receipt model.** The receipt is the single `host_state` head row: `journal_pos` plus the canonical decoded payload (sessions sorted by id, timestamp excluded). Only the **current sequence's semantically equivalent sorted snapshots** count as a duplicate — not byte equivalence. Older sequences are refused as stale.
- **Loss posture.** On connection loss and on startup recovery the daemon also sets `environment` and all three permission states to `unknown` — a host we cannot hear from has no verifiable posture; `reporting` is the availability flag.
- **Fault latch.** A failed durable suspension on disconnect or shutdown is **latched**, not logged away: while latched the health block forces `reporting=false` with `error` (status degraded) and every `computer.state` report is refused with `-32603` reason `computer_state_faulted` until a suspension commits; the repair runs before any report is accepted. After shutdown the daemon accepts no new reports. A failed startup recovery latches and stops daemon startup.
- **Epoch rule.** Within one `arbiter_instance` counters never decrease, and any change to safety-relevant state — session state, controller, human hold, geometry, environment or permissions — requires a strictly greater `controller_epoch`; a new `arbiter_instance` rebases the counter space. Invalidation clears the durable frame and lease projection; disconnect preserves the epoch.
- **Validation coherence.** A report must be internally coherent: `controller = agent` requires `state = active` and `human_hold = false`, and at most one session may hold a non-`none` controller.
- **Reuse ledger.** A persisted `host_instances` UUID ledger rejects reuse of an old `arbiter_instance` even after daemon reopen or restart, so a stale instance can never re-own the path.
- **Observer constraints.** The App's passive observer uses only public APIs — `kCGSessionOnConsoleKey` plus `NSWorkspace`/`NSApplication` notifications — and no private `kCGSSession*` keys. Initial console presence is `unknown`, not proof of an unlocked session. Condition changes are queued on a bounded FIFO (128) and are **not** coalesced; an overflow forces disconnect/reset rather than dropping a safety transition.
- **No fabricated sessions.** The reporter currently reports `sessions: []` because no production Computer engine exists; it must never invent a session, and it does not revoke local input (there is no injection path). A future engine applies revocation locally before reporting.
- **Phase 1 coverage gate.** Public notifications do not by themselves establish a full screen-lock / screen-saver / fast-user-switch discriminator; production monitor coverage remains a **Phase 1 gate** (RR12), not a claim of this checkpoint.
- **Stable errors** (category `invalid_params` unless noted): `missing_field`, `reset_required`, `reset_invalid`, `stale_sequence`, `sequence_gap`, `duplicate_conflict`, `duplicate_session`, `unknown_session`, `session_terminal`, `epoch_regression`, `geometry_regression`, `host_unsafe`, and the instance-reuse refusal (surfaced through the existing `invalid_params` mapping; `arbiter_instance_reused` is a provisional string — the parent owns the final runtime name); plus `computer_state_not_negotiated` / `computer_state_owned` (`invalid_request`), `computer_state_app_only` (`role_forbidden`), `computer_state_faulted` (`internal`), and `unsupported` when no durable store is wired.
- **Diagnostics only.** `host.health` and the MCP health tool expose a `computer` read-model block (wired, reporting, `faulted`, `arbiter_instance`, `sequence`, `reason`, `environment`, `permissions`, `journal_pos`, `updated_at`, `error`). No authority is inferred from it.

Implementations: MacComputerProvider (Swift, in CodeBridge.app) in Phase 1; Windows and Linux later, in any language, behind the same IPC contract.

## 7. Host IPC v1 (frozen envelope)

- **Transport:** Unix domain socket (named pipe on Windows) in a `0700` per-user directory. `codebridged` listens; CodeBridge.app connects.
- **Framing:** length-prefixed JSON-RPC 2.0, bidirectional, with binary attachment frames for images. Control messages stay JSON.
- **Handshake:** `host.hello {protocol: {major, minor}, app_version, role, capabilities[]}` → `{accepted, protocol, daemon_version}`. The current contract is `1.1`: minor `1` adds the acknowledged `computer_state` capability; minor `0` peers interoperate with it absent.
- **Services:** `host` (hello, health, prepare_restart), `computer` (§6), `approval` (present, decision), `notify` (post), `runtime` (read models by cursor and user commands, issued as `local_ui` caller). `computer.state` is the one `app → daemon` Computer method (§6); every other `computer.*` method is `daemon → app`.
- **Compatibility:** additive minor changes; N and N-1 minor versions interoperate; unknown fields are ignored; unknown methods return `unsupported`; a major mismatch disables the app's services. A method whose capability was not negotiated returns `unsupported` — never a silent downgrade.
- **Authentication:** peer UID check; code-signature verification of a peer claiming the app role; a verified daemon whose executable lives inside the app bundle is refused. Peer trust uses the **sealed signed App metadata** (identifier + Team); an environment-provided identity override is diagnostics/development only and MUST NOT be honored in production. A socket-path override remains fenced by the same signature check.
- **Lifecycle:** the server exposes a connection-close hook so the daemon revokes the durable Computer projection owned by that connection; pending reverse requests end when the peer disconnects instead of waiting for server shutdown.
- **Schema location:** language-neutral schema in the repository (Phase 0 decides the format); Go and Swift bindings are generated from it or hand-written against it.

## 8. Internal ports

These are Go interfaces inside `codebridged`, not public extension points:

- **Ingress adapters** — remote MCP through `tunnel-client` to Streamable HTTP over the daemon's Unix-domain socket; optional local adapters; Host IPC for `local_ui`.
- **SecretStore** — Keychain on macOS.
- **ApprovalPresenter** — CodeBridge.app over Host IPC; the widget for `remote_human` approvals.
- **Notifier** — local notifications through the app.
- **TunnelSupervisor** — starts, monitors and restarts `tunnel-client`.

## 9. Event emission (frozen v1)

Providers emit events; Runtime assigns `stream`, `seq` and `pos` and commits them. Out-of-process providers emit through IPC notifications, which the daemon journals. No provider maintains a competing history. The envelope is defined in [Architecture](architecture.md) §8. The one acknowledged exception is `computer.state` (§6): it is a request the daemon commits (read-model + receipt + journal) before answering, because the App's volatile state must reconcile with the durable projection rather than stream past it.

## 10. Artifact contract (frozen v1)

Kinds: `file`, `patch`, `commit`, `branch_ref`, `report`, `test_result`, `log_bundle`, `cloud_result`, `saved_screenshot` (only after an explicit user action).

Fields: id, producer (run or computer session), kind, reference, digest, size, sensitivity, retention class. Large payloads live in the local artifact directory or behind an external reference.

## 11. Failure semantics (frozen v1)

| Category | Meaning |
| --- | --- |
| `unavailable` | provider or host capability not reachable |
| `permission_denied` | policy or OS permission denies the operation; stable reasons include `host_permission_required` for missing host/TCC access |
| `approval_required` | policy says `ask`; carries an approval id, never an approval token, in model-visible output |
| `unsupported` | capability or action kind not offered |
| `invalid_state` | operation not valid now; carries a reason: `controller_changed`, `stale_frame`, `geometry_changed`, `lease_expired`, `protected_surface`, `out_of_scope`, … |
| `conflict` | result cannot be applied cleanly (for example a cloud diff) |
| `transient` | retry may succeed |
| `terminal` | retry will not succeed |
| `cancelled` | cancelled by caller, user or policy |

Core decides retry and recovery. Providers do not run hidden infinite retry loops.

## 12. Capability discovery

Every provider returns explicit capability flags. Core never infers capability from provider type or operating system, because permissions can disable capture or input at runtime.

```text
Computer:  observe=true  input=true  preview=false  ax_tree=false  input_monitor=true  state_report=true
Agent:     resume=true   history=true  reattach=true  approval_routing=false
```

Unsupported high-impact capabilities fail explicitly; they never silently downgrade.

Current availability (2026-10-04, Phase 1 LOCAL engine): the engine serves `computer.open_session/observe/act/control/close_session` over the signature-verified reporting connection (capability `computer`), the daemon exposes `computer_start/observe/action/status/stop` MCP tools, and the broker accepts only `move` + `wait` action kinds (others: `unsupported`). Live capture/injection is blocked on the App's Screen Recording grant; every fail-closed path is verified ([evidence](evidence/phase1-local-engine-20261004.json)). `preview` / `ax_tree` remain unavailable.

## 13. Versioning

- Provider contracts carry a contract version. Host IPC's current contract is `1.1`; the envelope and every method remain additive inside major `1`.
- Host IPC negotiates `major.minor` and capability flags (§7); a capability that is not negotiated is unavailable, not degraded.
- The store carries `schema_version` with forward-only migrations.
- Optional fields are backward compatible; required-field changes need a new major version.

## 14. Deferred contracts and their binding constraints

### 14.1 CloudProvider

Not defined until Phase 5. Binding now:

- continuation is a new Run with `continues_run_id`, never a migrated run;
- no SSH, VM or uploaded-environment assumption;
- results return as artifacts and are applied locally by explicit action;
- upload is separately permissioned;
- Codex Cloud is GitHub-repository based: handoff means pushing a checkpoint branch, submitting a task and fetching a diff.

### 14.2 Workspace checkpoint (formerly SnapshotProvider)

A Runtime/Project internal service, git-based (base commit + WIP commit on a private ref, allowlisted untracked files, sensitive paths excluded). It becomes a provider only if a real cloud target requires a second checkpoint format.

### 14.3 MediaProvider

Phase 2 preview is a capability of ComputerProvider, because video comes from the same capture pipeline and human input must reach the same arbiter. A standalone MediaProvider is defined only when a second media source exists.

### 14.4 SkillProvider

Removed from the baseline. Skills belong to agent harnesses.

### 14.5 ControlPlane / Fleet

Removed. A future fleet is an optional outbound connector; managed policy can only restrict.

### 14.6 Sandbox execution

Phase 7. Expressed as an autonomy/environment capability of AgentProvider and of shell tools (container or VM), never as the default.

### 14.7 TransportProvider

Removed. MCP transports and `tunnel-client` already are the transport; CodeBridge needs only ingress adapters (§8). A non-MCP transport would be a new ingress adapter, not a provider family.

### 14.8 Background browser

Not a provider family. The managed background browser is a **daemon-internal engine** (2026-10-04, [execution model review](reviews/2026-10-04-execution-model-review.md) §4): a daemon-spawned headless Chromium/Chrome over CDP `--remote-debugging-pipe` with a dedicated managed profile. It crosses no process boundary that needs a port — no Host IPC, no TCC surface, no capability negotiation — so it is specified in [Architecture](architecture.md) §5.8 (F19) instead of here. Binding constraints if a second implementation ever appears: the managed profile is a distinct trust domain (never read/import/attach the user's daily browser), `file:` scheme refused, policy gate before any navigation, and browser sessions journal through the same Runtime events with `channel = background`.

## 15. Architectural constraints

1. Providers cannot bypass Policy for externally initiated operations.
2. Providers publish events through Runtime and never hold competing lifecycle truth.
3. Ingress adapters never call providers directly.
4. ComputerProvider never authenticates to ChatGPT and never decides policy; it enforces controller, frame and scope rules.
5. A cloud provider never becomes the local source of truth for a run; it returns artifacts.
6. Provider raw data may be retained locally; Core relies only on normalized fields.
7. Upstream-derived code implements CodeBridge ports through adapters; it never defines them.
8. `computer.state` is observation only: it never commands input, never grants, and never authorizes a human-resume.
