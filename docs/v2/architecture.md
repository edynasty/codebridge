# CodeBridge V2 Architecture

Status: **ARCHITECTURE FROZEN — 2026-10-02; amended 2026-10-03 (F2 external-daemon install) and 2026-10-04 (Computer state reporting, two-class input trust; Phase 1 LOCAL engine implemented; execution model F18/F19 — background/interactive channels and the background browser, see [execution model review](reviews/2026-10-04-execution-model-review.md)). Phase 0 local gates PASS; external gates BLOCKED; Phase 1 LOCAL live acceptance PASS (observe -> one harmless move -> re-observe, 2026-10-04, [acceptance evidence](evidence/phase1-live-acceptance-20261004.json)). The 2026-10-05 browser fast-execution proposal (revised 2026-10-06: no in-daemon decision model) is recorded as DRAFT P20–P27 and does not alter frozen F1–F19 ([proposal](reviews/2026-10-05-fast-execution-architecture.md)).**

Code baseline: `d251a3c Build durable runtime and harness session foundation`. Document baseline: `8bcc5ba Define CodeBridge V2 architecture and migration plan`.

Current architectural review, adversarial rationale and residual-risk register: [2026-10-04 architectural closure review](reviews/2026-10-04-architecture-closure-review.md). Phase 0 current-state entry: [Phase 0 final closeout](evidence/phase0-final-closeout.md).

For V2, this document supersedes conflicting statements in [`docs/runtime.md`](../runtime.md) and [`docs/computer-use.md`](../computer-use.md). Those files remain the V1 design record; in particular their Manager/gRPC control plane and Manager-owned signaling are not part of V2.

## 1. Product definition

CodeBridge connects AI clients to the user's real development environment. It is a **Bridge**, a **Persistent Runtime** and a **Computer control layer**.

Three first-class domains:

- **Bridge** — how requests enter, who is calling and what they may do: ingress, caller identity, capability registry, project authorization, policy/approval and secrets.
- **Runtime** — durable ownership of work: sessions, runs, provider sessions, the event journal, artifacts, recovery and notification.
- **Computer** — the real desktop as a controlled resource: observation, input, exclusive control, live preview and human takeover.

> **Bridge-first architecture, Background-by-default execution, Desktop-on-demand.**

The Bridge is the long-term center of the architecture. Capabilities execute on the **background channel** by default (host shell, the managed background browser, agent harnesses); the visible desktop is a leased resource acquired on demand through Policy. Runtime provides reliable lifecycle for agents, browser and computer sessions and future cloud continuation.

The execution model — channels, transitions and why there is no AUTO mode — is specified in §5.8 and was decided in the [2026-10-04 execution model review](reviews/2026-10-04-execution-model-review.md).

CodeBridge V2 is **not**:

- **a Computer app** — the native macOS app is a host adapter; authority stays in the Bridge/Runtime daemon;
- **a CodexBridge plugin** — upstream code is consumed behind CodeBridge-owned adapters; CodeBridge never registers its domain into an upstream tool registry or session model;
- **a cloud platform** — cloud is a continuation target, not the system of record;
- **a fleet manager** — the personal path has no mandatory central service.

### 1.1 Positioning against first-party Computer Use

Observed 2026-10-02: the ChatGPT desktop app ships a first-party Computer Use plugin for macOS and Windows with per-app approval ([Codex Computer Use docs](https://developers.openai.com/codex/computer-use)). "The model can click my Mac" is therefore not a differentiator by itself.

CodeBridge Computer Use is justified only by properties the first-party feature does not combine:

- reaching the machine from any ChatGPT surface through Secure MCP Tunnel, not only from a desktop app running on the same machine;
- one Session / Policy / Journal shared with files, shell and local agents;
- one ComputerSession contract usable by non-OpenAI agent providers;
- live preview and human takeover inside the ChatGPT widget.

The Phase 1 exit review must re-check this positioning.

## 2. Design goals

V2 must:

- run on the native host by default;
- expose the real development environment rather than a Docker approximation;
- keep the AI-facing surface independent of OMP, Codex, OpenCode, macOS and any single tunnel;
- keep local work alive across ChatGPT, tunnel and UI disconnects without model polling;
- deliver Computer Use through the same Bridge, Policy and Journal used by every other capability;
- guarantee that agent input is never injected while a human controls or touches the machine;
- leave a correct seam for cloud continuation without binding to Codex Cloud;
- reuse CodexBridge implementation where it saves work, without letting it own CodeBridge's domain;
- keep room for Windows, Linux, more AI clients and an optional future fleet.

## 3. Evidence base

The review judged the design against code and external facts, not against the V2 documents alone.

### 3.1 Verified in this repository (`d251a3c`)

- `internal/agentops` contains a working `RunManager` (state machine `queued → running → completed | failed | cancelled | timeout | interrupted`, concurrency limit, cancellation, timeouts), a SQLite `runStore` and a per-run `RunEvent` journal with `SubscribeEvents` / `EventsAfter`. On restart, non-terminal runs become `interrupted`; there is no reattach or resume.
- `agentops` imports only `internal/protocol` and `modernc.org/sqlite`. gRPC/Manager coupling lives only in `cmd/client` (`run_event` / `run_heads` / `run_replay`) and `internal/manager` (`RunEventBroker`, registry, OAuth).
- Harnesses are launched as CLI subprocesses with their own auto-approval flags (`omp --auto-approve`, `codex exec --full-auto`, `opencode run --auto`).
- `HarnessSessionAdapter` implementations for OMP, Codex and OpenCode exist and are tested but are **not wired** into runs; runs do not record a provider-native session id.
- There is no Project, Session, Turn or Artifact entity in code.
- The run database lives under `os.UserCacheDir()` (`~/Library/Caches/codebridge` on macOS), a location the OS may purge.
- Run rows and run events are written in separate statements, not one transaction.
- V1 `permission_grant` is a model-callable MCP tool, declared read-only, that can persist an `always` allow rule. The model can approve its own permission requests.
- Computer Use has no code; only design documents.
- CodexBridge has no code or vendored copy in this repository. The intended upstream has now been externally identified as `Fanch-hui/codex-bridge` (default development branch `win`, Apache-2.0); CodeBridge has not yet pinned a commit or built that upstream locally.

#### 3.1.1 Phase 0 implementation update

The baseline above remains a record of V1 at `d251a3c`. Phase 0 adds an independent Go daemon, a minimal Swift app/probe, language-neutral Host IPC/capability/store contracts and an Application Support SQLite WAL store. V1 remains unchanged.

**Current Phase 0 state** ([final closeout](evidence/phase0-final-closeout.md), 2026-10-04): local executable gates PASS — code signing, external-daemon installer, launchd lifecycle, peer authentication, the `DAEMON_COMPUTER_TCC_MUST_BE_NONE` guard, App TCC baseline, **F2 CLOSED** (the external daemon is denied on all three Computer services under its own path-based subject while only the App holds grants) with persistence, protected roots SUPPORTED, and lock / screen-saver / display-off-awake / sleep / input-preemption safety PASS with `TWO_CLASS_INPUT_TRUST_MODEL` frozen. Phase 0 remains **BLOCKED** on external gates only: a real Secure MCP Tunnel / ChatGPT developer-mode surface and the real approval widget need credentials and human UI; `FAST_USER_SWITCH` live is `BLOCKED_NO_SECOND_USER` (its fail-closed model path is unit-proven). Production `computer.input`, `computer.observe` and `computer.act` are **not implemented**; **Phase 1 is NOT READY**.

The earlier [Phase 0 closeout](evidence/phase0-closeout.md) and [Phase 0B closeout](evidence/phase0b-closeout.md) are HISTORICAL. Their `PHASE_0_BLOCKED`, `F2 NOT CLOSED` and `ARCHITECTURE_AMENDMENT_REQUIRED` findings were superseded by the external-daemon topology (F2 CLOSED) and are preserved unrewritten.

### 3.2 Verified externally (2026-10-02)

- Secure MCP Tunnel is OpenAI's [`tunnel-client`](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels): it opens an outbound HTTPS long-poll to OpenAI and forwards MCP JSON-RPC to a local MCP server over **stdio or HTTP**; streamed results are supported. It serves private / developer-mode connections, not public plugin distribution.
- Apps SDK ([reference](https://developers.openai.com/plugins/reference)): tool-result `_meta` is delivered only to the widget and hidden from the model; `_meta.ui.visibility` can make a tool callable only from the UI; widgets call tools with `window.openai.callTool`; widget CSP `connectDomains` governs fetch/XHR.
- Codex Cloud ([docs](https://developers.openai.com/codex/ide/cloud-tasks)) runs tasks in published environments built from GitHub repositories. The CLI offers `codex cloud exec`, `codex cloud list` and `codex apply` (applies a cloud diff via `git apply`, failing on conflict). A fully scriptable environment/task lifecycle is an open request ([openai/codex#24777](https://github.com/openai/codex/issues/24777)).
- First-party ChatGPT Computer Use exists on the macOS/Windows desktop app (§1.1).
- The intended CodexBridge upstream is `Fanch-hui/codex-bridge`. Phase 0 audited its actual source, LICENSE/NOTICE, module boundaries, unchanged build and smoke at `win` / `v1.3.4`, commit `7844bb608a9a4e96ed09c084589b7825db77aa3e`; the [capability/reuse matrix](evidence/phase0-upstream.md) records failures and limits rather than treating documentation as implementation proof.

### 3.3 Evidence gaps

| Gap | Blocks | Closure |
| --- | --- | --- |
| CodexBridge upstream commit/module boundaries | Concrete upstream reuse | **CLOSED** by the [Phase 0 source/build audit and capability/reuse matrix](evidence/phase0-upstream.md); no upstream source or types imported |
| WebRTC inside the ChatGPT widget sandbox (web, desktop, mobile) and its CSP interaction | Phase 2 | Phase 0 local HTML-surface spike PASS; real ChatGPT-surface media is the **Phase 2 gate** ([media evidence](evidence/phase0-webrtc.md)) |
| TCC attribution of the launchd daemon and its harness subprocesses; they must **not** inherit CodeBridge.app grants | Phase 1 security | **CLOSED** — the daemon is installed outside the app bundle, launchd-owned, and denied on Screen Recording, Accessibility and Input Monitoring under its own path-based TCC subject; harness children are likewise denied ([production F2](evidence/phase0c-production-f2.md)) |
| Stable per-user daemon Files-and-Folders authorization for TCC-protected project roots | Phase 1 Project | **CLOSED — SUPPORTED**: the external daemon holds its own Documents/Desktop/Downloads grants that survive restart and same-identity update; missing access maps to `permission_denied: host_permission_required` ([protected roots](evidence/phase0b-protected-roots.md)) |
| `tunnel-client` supervised-runtime lifecycle and restart behavior with a Streamable HTTP MCP target over a Unix-domain socket | Phase 1 ingress | **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**: local UDS supervision and MCP round trips PASS; a real ChatGPT developer-mode conversation and tunnel credentials are absent ([tunnel/widget](evidence/phase0b-tunnel-widget.md)) |
| Programmatic Codex Cloud handoff | Phase 5 | Re-evaluate at Phase 5 |

No architecture rule in this document depends on unverified CodexBridge internals.

**Historical (Phase 0B, superseded):** the responsibility-disclaimer contingency was qualified **CONTINGENCY_NOT_PUBLICLY_SUPPORTED** ([public API investigation](evidence/phase0b-responsibility.md)) — launch environment constraints validate the responsible process, they do not disclaim it, and `ppid = 1` is not TCC isolation proof. No private API/SPI or entitlement workaround was implemented. The observed leak was instead resolved by the topology amendment in §5.3 (external-daemon install), which is the accepted F2 mechanism; the disclaimer contingency is not part of the current design.

## 4. Domain decomposition

The previous "CodeBridge Core" owned eight things: capability routing, project/workspace, session, permission/approval, identity/credential, skills/tools, event bus and extension registry. That is a god-core: it mixed a stateless request pipeline with stateful domains that have their own invariants. V2 splits it.

```text
Bridge kernel (stateless request pipeline)
  ingress adapter -> caller identity -> capability registry
  -> policy decision -> dispatch -> result shaping + audit event
        |
        v
Domain services (own state and invariants)
  Project      Policy          Secret       Runtime              Computer broker
  roots,       rules,          refs ->      sessions, runs,      computer sessions,
  writable,    approvals,      Keychain     provider sessions,   lease mirror,
  sensitive    grants,                      journal, artifacts,  engine link
  paths        caller ceilings              recovery
        |                                        |
        v                                        v
Provider ports
  AgentProvider (OMP / Codex / OpenCode)    ComputerProvider (native engine over Host IPC)
```

| Component | Owns | Must not |
| --- | --- | --- |
| Bridge kernel | request envelope, caller resolution, capability registry, dispatch, audit emission | hold domain state; branch on concrete providers; decide policy itself |
| Project | project ids, authorized roots, writable flags, sensitive-path rules | execute anything |
| Policy | rules, approval requests, grants, caller ceilings | render UI; accept model-originated decisions |
| Secret | secret references and Keychain access | return secrets to remote callers or write them to the journal |
| Runtime | Session, Run, ProviderSession, journal, Artifact metadata, recovery, notification cursors | treat provider conversation content as CodeBridge lifecycle truth |
| Computer broker | ComputerSession records, policy binding, routing to the engine, journaling controller changes | capture pixels or inject input |
| Native host adapter (CodeBridge.app) | Computer engine (capture, input, InputArbiter), approval presentation, notifications, preview media, updater | hold durable domain state; decide policy |

Removed as Core concepts:

- **Event Bus** — the Runtime journal is the only event backbone. In-process fan-out is a journal feature: commit, then notify. Ephemeral signals (preview statistics, typing progress) are not events.
- **Extension Registry** — Go providers are registered at daemon start; out-of-process providers attach over Host IPC with a capability handshake. V2 has no dynamic plugin loading.
- **Skills** — owned by agent harnesses (OMP skills, Codex skills, `SKILL.md`). CodeBridge does not normalize skills until a concrete consumer exists.
- **Identity / Credential** — split into caller identity (Bridge kernel) and secrets (Secret service).

## 5. Process topology

```text
ChatGPT (web / desktop / mobile)              local MCP clients (opt-in)
        |                                              |
OpenAI Secure MCP Tunnel (OpenAI-hosted)               |
        | outbound HTTPS long-poll                     |
tunnel-client (OpenAI binary, supervised by daemon)    |
        | Streamable HTTP over Unix-domain socket      |
        +----------------------------+                 |
                                     |                 | optional local adapter
                                     v                 v
                              Unix-domain MCP ingress
+-------v---------------------------------------------------------------+
| codebridged — Go, per-user LaunchAgent — AUTHORITY                     |
|   Bridge kernel | Project | Policy | Secret | Runtime | Computer broker |
|   AgentProviders -> harness subprocesses (omp / codex / opencode)      |
|   runtime.db (SQLite WAL) in Application Support                      |
+-------^---------------------------------------------------------------+
        | Host IPC v1 (Unix domain socket, versioned JSON-RPC + binary attachments)
+-------+---------------------------------------------------------------+
| CodeBridge.app — Swift, menu-bar login item — NATIVE HOST ADAPTER      |
|   Computer engine: ScreenCaptureKit, CGEvent, Accessibility, InputArbiter |
|   approval presenter, notifications, runtime views, updater           |
|   preview media (WebRTC, Phase 2)                                     |
|   upstream-derived modules behind CodeBridge-owned adapters           |
+-----------------------------------------------------------------------+
```

### 5.1 Why two processes

**Decision:** two CodeBridge processes — `codebridged` (authority) and `CodeBridge.app` (native host adapter).

Reasons, in priority order:

1. **Lifecycle.** Runs must survive UI quit, crash and update. A user can quit an app at any time; a launchd-owned daemon satisfies "UI restart does not end work".
2. **TCC isolation.** Screen Recording, Accessibility and Input Monitoring are separate macOS privacy boundaries associated with app/process responsibility. Agents run arbitrary shell commands, so the process that launches harnesses must not be attributed the app's Computer privileges. Keeping TCC-bound operations inside CodeBridge.app and launching harnesses from an independently managed daemon creates the intended privilege boundary. Phase 0 verified that the boundary is **physical, not merely signing-identifier-based**: a daemon inside the app bundle was attributed the App's TCC subject and captured the screen under the App's grants, so the production daemon is installed at an external path, launchd-owned, where macOS assigns it its own path-based subject and denies all Computer services (§5.3). The daemon additionally enforces `DAEMON_COMPUTER_TCC_MUST_BE_NONE` at startup and at every runtime boundary.
3. **Platform split.** The Go daemon is cross-platform and already carries the Runtime; the computer engine is per-OS by nature (Swift on macOS).

Rejected alternatives:

| Alternative | Rejected because |
| --- | --- |
| Single Go process using cgo for ScreenCaptureKit/CGEvent | puts TCC grants in the process that spawns agent shells (violates 2); ScreenCaptureKit's async API is awkward from Go; a native UI is still required |
| Single Swift process (rewrite the Runtime) | discards working Go runtime and harness code; regresses Windows/Linux |
| Go runtime as a library inside the Swift app | couples crash domains and lifecycles (violates 1 and 2) |
| Swift app supervising Go as a child process (previous V2 text) | quitting the UI ends runs and couples the agent process tree to the TCC-privileged app, making the required privilege separation difficult to prove and maintain (violates 1 and 2) |

Accepted cost: a versioned Host IPC and a second toolchain. Mitigation: the Host IPC surface is small and **is** the ComputerProvider contract plus UI services ([Provider Contracts](provider-contracts.md) §7).

### 5.2 Responsibilities

- **codebridged**: MCP ingress for every CodeBridge tool; Bridge kernel; Project, Policy, Secret, Runtime and Computer broker; AgentProviders and harness subprocesses; `tunnel-client` supervision; durable store; recovery; notification cursors.
- **CodeBridge.app**: computer engine; approval presentation; notifications; runtime views; preview media; updater; registration of the daemon with launchd; upstream-derived desktop modules.
- **Not CodeBridge code**: `tunnel-client` (OpenAI) and harness CLIs (third party).

### 5.3 Lifecycle ownership

- **launchd owns `codebridged`, installed OUTSIDE CodeBridge.app** (2026-10-03 amendment, Phase 0C spike-verified): the daemon is a separately installed, separately signed per-user LaunchAgent at a path physically outside the app bundle. Rationale (OBSERVED, not theoretical): in the bundled topology, TCC resolved the daemon's Computer-permission authorization subject to `com.codebridge.app`, letting the daemon capture the screen under the App's grants ([Phase 0C evidence](evidence/phase0c-independent-daemon-tcc.md)). With the daemon at an external path, launchd-owned, TCC assigns it its own path-based subject and denies all Computer services by default ([spike](evidence/phase0c-independent-daemon-tcc.md)). The prior `SMAppService.agent` lifecycle acceptance remains recorded as **HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY**; the external topology requires a new lifecycle acceptance. Same product/version and release transaction as the App; no "same physical bundle" requirement. `SMAppService` may still be used for the App's own login-item registration.
- **The daemon ships as an install payload, not a bundled executable**: CodeBridge.app carries a signed `codebridged` under `Contents/Resources/DaemonPayload/`; `DaemonInstaller` verifies payload, staging and destination with `SecStaticCode`/`SecCodeCheckValidity`, installs atomically with rollback, writes `~/Library/LaunchAgents/com.codebridge.daemon.plist` and bootstraps it through `launchctl`. The legacy bundled-executable and daemon `SMAppService` lifecycles are removed; launchd owns execution from the external path (`~/Library/Application Support/CodeBridge/bin/codebridged`).
- **`DAEMON_COMPUTER_TCC_MUST_BE_NONE`** (frozen invariant): the daemon MUST hold no Screen Recording, Accessibility or Input Monitoring authorization. It checks this with passive preflight APIs only — never requesting or prompting — at startup and at every execution boundary, fails closed on violation, and reports `computer_tcc.safe` in `host.health`. Host IPC peer authentication additionally refuses a verified daemon whose executable still lives inside the app bundle.
- **`codebridged` supervises `tunnel-client`**, because the tunnel must outlive the UI.
- **CodeBridge.app is a login item.** Quitting it removes Computer and approval-UI capabilities (fail closed) and leaves runs untouched.
- **Development mode**: `codebridged` may run in a foreground terminal with the same store and IPC.

### 5.4 Data authority

| Data | Authority |
| --- | --- |
| projects, sessions, runs, provider-session bindings, computer-session records, events, artifact metadata, policy rules, grants, approvals | `codebridged` store (`runtime.db`), exclusively |
| host safety read-model (last reported environment, permission states, session safety projection) and its receipts | `codebridged` store, written only from acknowledged App `computer.state` reports (§5.7); the App observes, the daemon owns the durable projection |
| secrets | Keychain; the store holds references only |
| who may inject input right now | InputArbiter inside CodeBridge.app; volatile; starts with `controller = none` after any restart |
| conversation content of harness sessions | provider-native stores (OMP JSONL, Codex rollouts, OpenCode DB); CodeBridge keeps locators and projections |
| TCC permission state | the OS; queried on use, never cached as truth |

CodeBridge.app keeps UI preferences only.

### 5.5 Failure and restart matrix

| Event | Runs | Computer | Recovery |
| --- | --- | --- | --- |
| `codebridged` crash | harness processes lose their supervisor; on restart non-terminal runs become `interrupted`; orphaned process groups are found by recorded process identity and terminated, or reattached where a provider supports it (Phase 3) | engine drops agent control when IPC drops (`controller = none`) | launchd restarts the daemon; callers resume from journal cursors |
| CodeBridge.app crash or quit | unaffected | the reporting connection closes (read EOF); the daemon immediately marks the host unavailable and suspends every nonterminal ComputerSession — controller `none`, human hold true, frames and lease cleared — without inventing a new arbiter epoch | app restart re-handshakes and restores persisted hold or conservatively resets; the agent must observe again |
| tunnel or `tunnel-client` down | unaffected | in-flight model actions fail; agent lease expires per policy | supervisor restarts `tunnel-client`; callers query state |
| ChatGPT closes | unaffected | lease expiry → controller `none` | — |
| update | updater asks the daemon to prepare; restart is deferred while runs are active unless the user forces it (forced → `interrupted`, resumable in Phase 3) | sessions end; a capability that is not negotiated after the upgrade is unavailable (fail closed), never assumed | forward-only store migration with automatic backup |
| screen lock / screen saver / fast user switch | Run behavior follows the OS/provider; Phase 0 recorded it | suspend, controller `none`, invalidate frames/geometry and discard queued input; CodeBridge never captures or injects against the locked/off-console local session | use an explicitly configured, Apple-authenticated Screen Sharing/Remote Management graphical session; otherwise remain suspended; no queued input replays |
| display off while awake (`DISPLAY_OFF_AWAKE`) | unaffected — runs and the daemon continue | suspend and invalidate old frames/control; observation may reactivate only after a fresh status-validated non-blank ScreenCaptureKit frame; input remains disabled while the physical display is off | display-off/on requires a fresh observation; blank/timeout is an error; no replay |
| system sleep | Run behavior follows the OS/provider; Phase 0 recorded it | suspend, controller `none`, invalidate frames/geometry, discard queued input | fresh observation after wake; no replay |

### 5.6 Version skew

- Daemon and app share one product version and one release transaction, but the daemon is a separately signed component installed outside the app bundle and owned by launchd, to preserve the Computer TCC responsibility boundary (2026-10-03 amendment, see §5.3).
- Host IPC handshake carries protocol `major.minor` and capability flags. A major mismatch disables Computer and UI services (fail closed). Minor versions N and N-1 interoperate to cover update windows. **Capability negotiation is fail-closed per feature**: a peer that does not negotiate `computer_state` (or negotiates a minor below 1) receives `unsupported` for `computer.state`, and a peer that does not negotiate `computer` or `approval` simply loses those services. A capability is never inferred from version or role alone.
- The store carries `schema_version`; migrations are forward-only, preceded by a backup; downgrade is unsupported.
- MCP tools change additively inside V2; a breaking change gets a new tool name.

### 5.7 Computer state reporting (App → daemon)

`computer.state` is the only **reverse** Host IPC path: an App→daemon JSON-RPC **request** that the daemon acknowledges after committing. It is not a notification bus and not a command channel: it reports what the App has already observed and applied locally, never commands input and never grants permission.

- **Authority.** The App owns the volatile controller, validation and injection; the daemon owns the durable ComputerSession projection, the host safety read-model and the journal. A report is a *reconciliation input*, never an authorization: clearing human hold in a report is allowed only as a native App observation, and the daemon MUST NOT treat any report as human authorization for an operation.
- **Negotiation.** Requires the `computer_state` capability and negotiated minor ≥ 1; otherwise `unsupported`. Authenticated `app` role only.
- **Ownership.** A single reporting connection is bound at the first valid `reset` report; a concurrent second owner is rejected (it is refused until the previous owner's disconnect hook has released the path and committed the suspension). Ownership is fenced by connection identity, never by a peer-supplied PID, and instance-reuse fencing lives in the durable store rather than an in-memory list.
- **Ordering and receipts.** Reports carry `arbiter_instance` (new on every App engine/connection restart, never reusable) and a contiguous `sequence` starting at 1. The daemon rejects gaps, rejects older or same-sequence changed payloads, and may return the original ACK for a byte-equivalent duplicate without duplicating the journal. Every accepted report commits the read-model, a receipt and the journal entry in **one transaction**, and returns `{arbiter_instance, sequence, journal_pos}`.
- **Reset and disconnect.** The first report of an instance is a `reset` with all sessions `controller = none` and non-active. On connection close (read EOF), and again on daemon startup recovery, the daemon revokes/suspends the durable Computer projection immediately: host unavailable, every nonterminal ComputerSession `suspended` with controller `none` and human hold true, frames and leases cleared — without inventing a new arbiter epoch. The reported environment and all three permission states are also set to `unknown`, because a host we cannot hear from has no verifiable posture. Persistent idle sockets are detected by read EOF, not by lease polling.
- **Hold.** `human_hold` is persisted and never cleared by restart or reset; a terminal session cannot resurrect, and an unknown session id cannot create a durable record.
- **No exact-once across crashes.** Restart and reconnect reconcile a safe snapshot; discarded volatile transitions may be represented by disconnect/reset journal events.
- **Fault latch.** A failed durable suspension on disconnect or shutdown is latched, not logged away: the read-model reports degraded, every report is refused (`computer_state_faulted`) until a suspension commits, and a failed startup recovery stops daemon startup. A host whose safety projection could not be committed is never treated as safe.
- **Observer scope.** The App's passive observer uses public APIs only (`kCGSessionOnConsoleKey` plus `NSWorkspace`/`NSApplication` notifications; no private `kCGSSession*` keys) and treats initial console presence as `unknown`. Condition changes are queued on a bounded FIFO (128) and are not coalesced; an overflow forces disconnect/reset. It reports `sessions: []` because no production engine exists — it never fabricates a session and does not revoke local input (there is no injection path; a future engine revokes locally before reporting). Full screen-lock / screen-saver / fast-user-switch discrimination from public notifications remains a Phase 1 gate.
- **Contract limits.** No pixels, frame ids, actor, grants or approval tokens cross this path. The payload is bounded (≤128 complete session snapshots) and unknown fields are ignored. The durable receipt is the single head row; `host.health`'s `computer` block is diagnostics only and never authority. Detailed params/result are in [Provider Contracts](provider-contracts.md) §6.

### 5.8 Execution model: background and interactive channels

Decided in the [2026-10-04 execution model review](reviews/2026-10-04-execution-model-review.md); this section states the rules.

- **Two execution channels, defined as properties of capabilities, not modes.** `interactive` is the `computer.*` capability family through the Computer engine; **everything else is `background`** — capabilities that execute in the daemon's own process domain with no Computer-TCC privileges, no arbiter and no visible desktop occupation (host shell, the managed background browser, agent harnesses). A capability's channel is declarative and total; there is no per-application routing.
- **No AUTO mode, no router.** "Automatic escalation" is the agent's own tool choice, visible in the journal. `computer_start` is admitted by one persistent, principal-bound Desktop Access grant created in the signed owner App; it never creates or consumes a per-operation approval. Background-first is the default shape of the tool surface, not a runtime state.
- **No per-Run channel state.** A Run may use both channels concurrently (e.g. a browser session and a ComputerSession). The channel is recorded **per journal event** (schema v3); Run, Session, Policy, Journal, artifacts and recovery stay channel-agnostic. There is exactly one runtime — no `BackgroundAgentRuntime`.
- **Transitions.** background → interactive is `computer_start` (durably delegated, visible and preemptible). interactive → background is `computer_stop` or any existing automatic suspension (lock, sleep, display change, IPC loss, human preemption); de-escalation is always automatic and never requires approval.
- **HUMAN_HOLD scope.** Human hold applies to the ComputerSession (the desktop lease), never to the Run: background work in the same Run continues while desktop control is held. Desktop ownership remains the durable ComputerSession projection + the App arbiter, reconciled by `computer.state` — an active ComputerSession with `controller = agent` **is** the desktop lease; no separate lease concept exists.
- **Background browser (daemon-internal engine).** A daemon-spawned headless qualified Chromium with its own managed profile and CDP pipe. It never imports/attaches the daily browser. The frozen §5.9 contract supersedes the earlier four-tool/flag-only checkpoint with profile/BrowserSite Policy and an independent output gate. Human-only local Open Login is the sole managed-browser headed exception, not a ComputerSession or silent interactive escalation. Daemon death closes the pipe and exits its browser child.
- **Client visibility.** The App pulls read-only `host.health` / `runtime.health` (channel-aware summaries: nonterminal ComputerSessions with controller/hold, browser sessions, guard state, host reporting); it never becomes a second authority.

### 5.9 Browser fast execution and managed identity (P21–P27 FROZEN; release gates OPEN)

Proposal: [2026-10-05 fast-execution proposal, revised 2026-10-06](reviews/2026-10-05-fast-execution-architecture.md). The 2026-10-05 Fast Execution Plane (an in-daemon decision model) is withdrawn; B15.5 latency is addressed through the browser capability contract and delegated Runs instead. Proposal IDs P20–P27; F1–F19 are unchanged.

A20 history (2026-10-11): diagnostic INCONCLUSIVE → pre-control-repair matched FAIL (2/7) → control repair `893fbb7` → 7/7 post-control-repair FAIL on editable-output leakage → output repair `0466555` and evidenced resumed-PID correction `fb7dc1c` → [unchanged final matched rerun](evidence/phase1.6-p21-boundary-final-result.md) **PASS / FREEZE**. All seven complete in 46 caller turns / 46 browser calls versus 115 historical eval calls (60.0% fewer call round trips), editable-content exposures and wrong-target effects 0. P21–P27 implemented contracts/architecture are FROZEN; P24/P25 correctness CLOSED, P26 acceptance PARTIAL; production Keychain OPEN / RELEASE and P26 TCC/Local Network/prompt classification OPEN. Architecture freeze is not production release readiness; P20/browser_executor remains Phase 3.

- **No decision model in the authority; routine decisions are delegable (P20).** `codebridged` hosts no LLM. Browser actions are decided by the caller or a Run it delegates to; routine semantic steps need not return to the Main Agent. The standard `browser_executor` ModelPolicy role (§14) runs as an ordinary AgentProvider Run with only a bounded subtask, the current observation and browser tools — no long-term memory, no planning beyond the subtask — attenuated to the (profile, site) browse and credential grants the parent names, under inherited budget, cancellation and the journal, and returns to the parent on anything outside the subtask. Its default binding, DeepSeek v4.1 Flash with thinking off, is ModelPolicy configuration, not architecture.
- **Target-cited actions (P21).** `observe` returns compact bounded authorized metadata, refs and source-pruned page text; native/editable/password content is excluded from excerpts, DOM-derived names/context and editing-host option labels. Independent non-editable business results remain readable. Private read-only isolated-world capture, generation checks and frame/output gates stay authoritative. No raw HTML/default screenshots or caller selectors/coordinates/JavaScript.
- **Batches with per-action revalidation (P22).** A call may carry an ordered batch from one observation. Before each action the daemon revalidates document, exact target identity, role/name, enabled/visible state, origin and Policy; first mismatch, navigation, dialog, popup or origin change stops the suffix. Mechanics and bounded waits are fused; results report completed/refused/unknown/skipped effects and include a fresh observation only when state/output gates permit it, otherwise explicit observation_unavailable. No rollback or retry of uncertain effects.
- **Managed identities and site-scoped authority (P23).** Ephemeral profiles are deleted at session end/recovery; durable identities are user-level named profiles created/deleted locally, daemon-owned and never Project-owned, metadata in store and files under the daemon data directory (`0700`). One nonterminal BrowserSession exclusively owns one profile, including login handoff. Authority is a `browser.browse` grant on (profile, BrowserSite); BrowserSite is CodeBridge's own scheme + pinned PSL host grouping + effective port, not cookie scope. Named profiles never take a wildcard. Request-stage Fetch plus paused Target attachment refuses instrumented ungranted HTTP(S) Document requests; an independent output gate withholds all ungranted document content. Cancellation may replace the old page; no rollback, automatic OAuth replay, transit exemption or universal no-egress claim. Ungranted frames are opaque. Third-party-cookie denial is defense in depth.
- **Human-only authentication (P24).** Password metadata may have refs, values never appear; only P27 injects protected credentials. `auth_required` is journaled without opening a window. Trusted local_ui Open Login replaces headless with headed on the same profile; observe/act/navigate stay closed throughout login/starting. Graceful close resumes at fresh headless blank with a new engine epoch and durable live PID, normal site gate and new refs. Close is not authentication proof. Presence at the Mac is required until Phase 2; this supersedes §5.8's historical deferred interactive-login description.
- **Managed-browser native-window boundary (P25).** Background execution surfaces no managed browser window; only explicit local Open Login surfaces the managed browser. PID-scoped native acceptance proves background 0 → headed 1 → closed/resumed 0. No universal macOS focus/frontmost guarantee is inferred.
- **Credential and data boundary (P26).** Profile cookies and storage never leave the daemon through CodeBridge: no tool returns them, the journal records neither them nor typed values or page text, no import/export, no caller JavaScript. This bounds CodeBridge surfaces, not same-uid host processes: until optional sandbox execution (§13.4) a same-uid process can copy a profile directory. A (profile, site) grant is a grant on that site's signed-in identity (ER1). Page permission prompts (camera, microphone, screen capture, …) are denied in every managed-profile browser so that no daemon child becomes a Computer-TCC subject (F2); the headed instance's TCC attribution, and the absence of background Keychain/Local Network prompts from either launch mode, are spike-verified before visible login ships. File chooser and downloads are refused in this version.
- **Credential vault and secure fill (P27).** Website credentials are Keychain-backed Secret entries (§13.5), entered only locally, bound to one exact HTTPS origin; store contains references only and models get id/label/origin metadata. secure_fill requires local_ui-granted secret.read plus browse authority and two observed native input refs in one form. A guard in the bound execution context rechecks top/frame exact origin and target identity at the write boundary; pre-dispatch mismatch writes nothing. No direct credential/value echo in observations, Journal or MCP; page-derived output is filtered, but the trusted destination origin receives the credential and no information-flow guarantee against its scripts is claimed. Partial/unknown effects after dispatch are reported, never replayed.

Deferred by the proposal, with triggers: an in-daemon decision model, vault entry from the login window, one-time codes and passkeys, visual actions inside the managed browser, file upload/download.

## 6. Ingress and caller identity

Every request becomes a transport-neutral envelope:

```text
Request
  request_id
  caller        {class, principal, ingress, hints}
  capability    tool name
  args
  session_id?   project_id?
  idempotency_key?
```

| Caller class | Origin | Ceiling |
| --- | --- | --- |
| `remote_ai` | Secure MCP Tunnel — ChatGPT model or widget | locally configured remote ceiling; the model never approves; a widget approves only through the opt-in `remote_human` channel with a `_meta`-delivered approval token (§13.2) |
| `local_ui` | CodeBridge.app over Host IPC; approval requires an explicit local user action in the native approval UI | may approve; v1 trusts the signed app + explicit UI gesture, not a biometric proof of presence |
| `local_mcp` | local MCP clients through the stdio shim | opt-in; `computer.*` disabled by default |
| `agent_internal` | an agent run started by CodeBridge calling back with a run-scoped token | at most the parent run's grants |

Rules:

- **No unauthenticated loopback TCP listener.** The default binding is a stdio shim connected to a Unix domain socket in a `0700` per-user directory with a peer-UID check. A loopback HTTP binding, if ever enabled, requires a bearer secret and Host/Origin validation (DNS rebinding).
- **The tunnel is the remote authentication boundary.** Associate it only with the user's own ChatGPT workspace and Platform organization. `openai/subject` may be pinned as defense in depth; it is a hint, not authentication. V1's embedded OAuth authorization server is not part of the personal path.
- **Widget calls are model-indistinguishable at the transport.** They arrive through the same tunnel. They are distinguished only by possession of a grant delivered in tool-result `_meta`, which the model never sees (§12).
- **No TCC confused deputy.** Same-user local processes already have the user's file and shell powers, but not the Screen Recording / Accessibility grants given to CodeBridge.app. Local ingress must not hand those out: `computer.*` is served to `remote_ai` through the daemon-supervised tunnel ingress (authenticated with a per-launch secret) and to `local_ui`; `local_mcp` needs explicit opt-in. This narrows, but does not eliminate, same-user risk; the residual risk is documented.

## 7. Domain model

```text
Project            authorization boundary for files, shell and agents
Session            durable working context; groups work; scope for "session" grants; never completes
 ├─ Run            one execution with a state machine and a terminal result
 ├─ ProviderSession harness-native conversation binding (OMP session, Codex thread, OpenCode session)
 └─ ComputerSession leased control of one computer target
Event              journal entry on a stream
Artifact           metadata for a durable output
```

### 7.1 Entities

Conceptual fields; exact schemas are defined in Phase 0.

**Project** — `prj_…`; name; roots; writable flag; sensitive-path policy.

**Session** — `ses_…`; zero or one `project_id`; title; origin (caller class, external-conversation hint); status `open | archived`. A Session has no running state and no result. It groups Runs and ComputerSessions and is the scope of `session` grants.

**Run** — `run_…` (V1 id format kept); `session_id`; `project_id`; kind `agent | cloud`; executor (provider, model, autonomy mode); optional `role`, `parent_run_id`, `continues_run_id`, `provider_session_id`; status (the V1 state machine unchanged); process identity (pid, start time, process group) while running; final output reference; error category; `last_seq`.

**ProviderSession** — `psn_…`; provider; native id; locator (local only, never exported); `project_id`; capabilities (resume, history). At most one active Run per ProviderSession.

**ComputerSession** — `cmp_…`; `session_id`; optional `run_id` when an agent run drives it; target; state; controller `{kind: agent | human | none, holder, channel: local | remote}`; `controller_epoch`; lease `{holder, expires_at}`; granted verbs and app selectors; `last_frame_id`; `geometry_generation`; capabilities. A ComputerSession is a leased resource, not an objective with a result, so it is **not** a Run.

**Artifact** — `art_…`; producer (run or computer session); kind; reference (path, git ref, provider URI); digest; size; sensitivity; retention class. Created only for durable outputs: patch, commit, branch ref, report, test result, cloud result, or a screenshot the user explicitly saves. Observation frames are not artifacts.

### 7.2 What is deliberately not an entity

- **Turn.** Harnesses define turns differently (Codex turns, OMP `turn_end`, one-shot `exec`), and computer use has action batches instead. A stored Turn would duplicate provider-native state. Turn is an optional `turn_ref` on events plus a UI projection.
- **AgentContext / ComputerContext / CloudContext.** Replaced by typed records: ProviderSession, ComputerSession and Run `kind = cloud`. Generic context bags become dumping grounds.

### 7.3 Naming rule

The bare word **Session** always means the CodeBridge Session. The other two are always qualified: **ProviderSession** and **ComputerSession**. A ChatGPT conversation is an **external conversation**.

### 7.4 Shared contracts, separate state machines

The previous rule "one lifecycle model for agent, computer and cloud" is replaced: domains share IDs, the journal, policy and the artifact contract, but they do **not** share a state machine. A Run (objective → terminal result) and a ComputerSession (leased resource with a controller) are different things.

### 7.5 Relations

- Resuming an interrupted or finished agent run creates a new Run with `continues_run_id` on the same `provider_session_id`.
- An orchestration child is a Run with `parent_run_id`.
- A cloud continuation is a Run `kind = cloud` with `continues_run_id`.
- A Run is never migrated between executors.

### 7.6 Session resolution

An explicit `session_id` must belong to the caller's principal. Otherwise the Bridge uses the external-conversation hint plus project to find an open Session, or creates one. A session id alone never authorizes anything.

### 7.7 V1 compatibility

`agent_runs` maps to Run `kind = agent` plus new columns; `agent_run_events` maps to events on stream `run:<id>` with their existing `seq`. The RunStatus machine and RunManager concurrency, cancellation and timeout semantics are unchanged.

## 8. Event journal

```text
RuntimeEvent
  pos           global monotonic journal position (local subscription cursor)
  stream        run:<id> | computer:<id> | session:<id> | host | system
  seq           contiguous per stream (gap detection, idempotent replay)
  at
  session_id    project_id?
  source        bridge | runtime | agent | computer | policy | system
  kind
  channel?      background | interactive — the execution channel of the
                capability the event records (schema v3); lifecycle and host
                safety events carry none
  turn_ref?     correlation_id?
  payload       bounded, metadata first
  raw_ref?      local locator of a provider raw record
```

Sequence decision:

- **per-stream `seq`** generalizes the V1 per-run `seq`; V1 events keep their numbers;
- **global `pos`** serves "everything after X" subscriptions (UI, notifications) with one cursor instead of one per run;
- **no per-session sequence**: Sessions are long-lived and run work concurrently; a per-session counter would serialize unrelated writers without adding a guarantee.

Authority and durability:

- The journal is authoritative for CodeBridge lifecycle facts: run state, approvals and grants, controller changes, host safety reports, artifact creation.
- A state change and its event commit in **one transaction** (V1 writes them separately). A `computer.state` report is acknowledged only after its read-model update, receipt and journal entry commit together.
- Terminal run transitions and approval decisions are durable before they are acknowledged.
- Live delivery is a notification after commit; subscribers recover by cursor.
- Provider-native history remains authoritative for conversation content.

Never journaled: pixels, video, secrets, full file contents, hidden model reasoning. Computer events carry frame metadata (id, dimensions, digest, display, epoch), never images.

Retention: lifecycle and policy events are retained; `harness.raw` and verbose provider events are subject to retention limits (V1 retains them forever).

Initial kinds: `run.*`, `agent.message`, `agent.tool.*`, `provider_session.bound`, `policy.approval.requested`, `policy.approval.decided`, `computer.session.*`, `computer.observed`, `computer.action`, `computer.controller.changed`, `computer.state.reported`, `computer.state.disconnected`, `computer.state.recovered`, `computer.state.updated`, `computer.session.suspended`, `browser.session.*`, `browser.page.navigated`, `artifact.created`, `host.health`.

## 9. Providers

Summary; details in [Provider Contracts](provider-contracts.md).

- **Frozen now** (an implementation exists or is Phase 1): AgentProvider, ComputerProvider (the Host IPC `computer` service), the capability descriptor and the event-emission contract.
- **Internal ports**, not public extension points: ingress adapters, SecretStore, ApprovalPresenter, Notifier, TunnelSupervisor.
- **Deferred, intentionally undefined**: CloudProvider, workspace checkpoints (formerly SnapshotProvider), a standalone MediaProvider, SkillProvider, ControlPlane/Fleet and sandbox execution. Only their binding constraints are written down.

Dependency rules:

- Providers depend only on the port they implement, the event-emission contract and the error model.
- **Providers never call other providers.** Composition happens in domain services (Runtime coordinates checkpoint and cloud) or through Bridge requests (an agent that needs the computer calls CodeBridge tools as `agent_internal`).
- The Bridge kernel never imports a concrete provider.

## 10. Runtime reliability

- A started run is owned by `codebridged`, never by the request that started it.
- ChatGPT, tunnel and UI disconnects do not end runs (§5.5).
- Recovery: on start, non-terminal runs become `interrupted` (V1 behavior, kept). Recorded process identity locates orphaned harness process groups; they are terminated unless the provider supports reattach. Resume creates a new Run on the same ProviderSession.
- **Notification without model polling.** Over Secure MCP Tunnel, the ChatGPT side receives data only in response to a request it initiated. Therefore:
  - the model never polls;
  - a visible widget may hold a bounded long-poll (`events_wait(cursor, timeout)`, a UI-only tool) and post a follow-up message on terminal events;
  - CodeBridge.app posts local notifications;
  - status tools exist for explicit user checks and recovery.
- No Manager, SSE relay or public push service is required.
- The store moves from `~/Library/Caches` to `~/Library/Application Support/CodeBridge/`.

### Completion delivery contract (source implementation, 2026-10-16)

The signed normal App uses read-only `runtime.command completion_events` to recover terminal Run metadata. `notify.post(kind=run)` is only a coalescible wake hint; it is never the durable source or a grant. A new installation starts at the current Journal head without replaying old completions. Reconnect uses the existing Store install identity plus a global cursor; identity/cursor mismatch is explicit failure/reset, not an empty successful page. No new database schema, MCP tool or push service is introduced.

The App atomically retains cursor and at most 100 inbox rows before optional OS submission. Failed retention never acknowledges a page. Inbox/error state remains useful without macOS notification permission; the presenter uses only already-authorized/provisional permission and never prompts at startup. This guarantees retained inbox replay, not exactly-once OS banner delivery: a crash after retention but before submission can omit a banner, and the OS controls presentation. Approvals-only does not start this monitor or add completion controls.

The remote completion client reuses the existing versioned approval resource (new source URI `approval-v4.html`; production and the retained v3 candidate remain unchanged). Successful `agent_start` hidden metadata binds Run/Session/Project and a bounded Session watch token. A visible iframe invokes app-only `events_wait`, never model polling. It filters the exact Run, pauses when hidden, stops on expiry/refusal/transport uncertainty and makes at most one host follow-up attempt per Run per widget lifecycle/retained public state. It never retries protected work, calls `agent_result` automatically, persists a watch token or includes one in the follow-up. Optional host bridge support and real ChatGPT rendering/delivery remain separate **BLOCKED** host acceptance; local browser validation cannot close C-widget.

Provider-native intermediate presentation metadata is defined in [Provider contracts §5](provider-contracts.md#native-intermediate-conversation-presentation); it does not turn Journal metadata into a conversation archive. Source verification and limits: [delivery evidence](evidence/phase3-runtime-delivery-20261016.md).

**Native history reader (source/isolated verification, 2026-10-16):** the normal App's existing Runtime Inspector Conversation tab separates persisted Run request/final result from manually loaded provider-native intermediate history. The only new entry is signed-App `runtime.command run_history`; no remote MCP/history endpoint, transcript store or execution path is added. Run/ProviderSession/Session/Project and all linked Runs must agree before any source read and remain unchanged afterward. Opaque daemon-scoped HMAC cursors bind Store install identity, full durable binding, revision and native position; native IDs/locators never leave the server. Source change invalidates pagination instead of silently reordering it. Available content is always labelled a supported **partial provider-session projection**, possibly spanning continuation Runs; source EOF never proves complete conversation history. Missing/native-unsupported/corrupt sources are not replaced by inferred content or Journal bodies. See [reader contract](provider-contracts.md#native-intermediate-conversation-presentation) and [signed read-only evidence](evidence/phase3-native-history-20261016.md). Production and C-widget gates are unchanged.


## 11. Computer

### 11.1 Components

- **Computer broker** (daemon): ComputerSession records, principal-bound Desktop Access enforcement, MCP tools and journaling. `computer_start/observe/action/status/stop` route over the signature-verified reporting connection. One durable Native Computer grant, created only by the signed owner App, covers repeated sessions until revoked; temporary approvals, Shell grants and legacy Trusted Unattended policies never grant desktop authority. The daemon TCC guard remains a hard broker precondition.
- **Computer engine** (CodeBridge.app): ScreenCaptureKit capture, CGEvent injection, Accessibility queries and the **InputArbiter**. The engine is the only component that posts input events. **Implemented (2026-10-04)**: production `ComputerEngine` (sessions over the promoted `ComputerSuspensionModel`, per-event `ActionValidator` revalidation, protected-surface and scope checks), production listen-only `TapMonitor` preemption (TWO_CLASS_INPUT_TRUST_MODEL), serialized `CGEventInjector` with held-input cleanup, `ScreenCapture` (SCK stills, own windows excluded), `ScreenGeometry` (display topology + geometry generation), and a full-duplex `HostIPCSession` serving daemon→app requests on the reporting connection. Action exposure is `move` + `wait` only; click/drag/scroll/type/keypress are refused `unsupported_action_kind` by the daemon until their live injection acceptance lands. Live capture/move execution is blocked on the App's Screen Recording grant ([evidence](evidence/phase1-local-engine-20261004.json)).

### 11.2 Targets

| Target | Status |
| --- | --- |
| `display` | Phase 1 input and observation target |
| `window`, `application` | observation filters and input scope now; primary targets later (window moves and occlusion make window-relative input unsafe without extra checks) |
| `browser` | future separate target/provider with `browser.*` permissions, because DOM access exposes cookies and credentials |
| `virtual` | future isolated desktop or VM |

### 11.3 Frames and coordinates

- Every observation produces a **frame**: `frame_id`, display id, image size, display logical size, scale factor, display origin in global coordinates, capture time, `arbiter_instance`, `controller_epoch`, `geometry_generation`, excluded windows.
- Model coordinates are in the **image space of the referenced frame**. The engine maps image → display logical points → global CoreGraphics coordinates. Retina scale and model-size downscaling are invisible to the model.
- Images are bounded in dimensions and bytes; downscaling is recorded in the frame.

### 11.4 Controller state machine

ComputerSession states: `starting → active ⇄ suspended → closed`, or `failed`.

`controller ∈ {agent, human, none}`; `human` carries a channel, `local` or `remote`; `holder` identifies the ComputerSession and caller that hold control.

- **One input holder per host GUI login session.** Keyboard focus is host-global; multiple displays do not create independent input channels. Observation-only sessions may run concurrently.
- Every controller change increments `controller_epoch`, which is monotonic within one `arbiter_instance`. A restart creates a new instance.
- **Initial acquisition** `none → agent` requires a `computer.input` grant and a lease.
- `agent → human` (takeover) is immediate.
- `agent → none` on pause, lease expiry, local input preemption, emergency stop, permission revocation, target display change or IPC loss.
- `human → none` when the human link is lost — never `human → agent`.
- **Human hold.** Any human-originated transition (takeover, pause, local-input preemption, emergency stop) and any loss of a human link put the session on human hold. Leaving human hold toward `agent` requires an explicit human Resume; the model cannot reclaim control. Other transitions to `none` (lease expiry, display change) allow re-acquisition under a still-valid grant.
- **Local-input preemption is evidence, not a standing veto.** Non-self input (hardware, Parsec/VNC and other synthetic sources) preempts only a session that actually holds a controller; a session with `controller = none` is never put on hold by it. The engine keeps the time of the last non-self input. A session held *only* by local-input preemption (never emergency stop, remote pause or link loss) is released by the next fresh observation once no non-self input has arrived for the quiet window (2 s), and `acquire_agent` is refused (`human_hold`) only while such input is actually arriving. Stale holds on other sessions never block acquisition. This keeps unattended remote use from deadlocking on a hold nobody is at the Mac to release.
- **Acquisition keeps its cited frame usable.** `acquire_agent` advances the epoch (invalidating every other frame) but re-stamps the frame that was validated for the acquisition, so a single `computer_action` batch can acquire and act. Acquisition refusals are returned with their real reason (`human_hold`, `stale_frame`, `controller_changed`); they are never reported as `not_active`.
- IPC loss, app restart or daemon restart end agent control for every session; work continues only in a newly opened or re-activated session with fresh observation.

### 11.5 Input validity — why `controller_epoch` alone is not enough

An epoch check alone misses actions already being executed, input planned against an outdated screen, geometry changes and checks made in a different process from the injection. Therefore every action batch cites the `frame_id` it was planned from, and the engine executes only if:

1. the ComputerSession is active, holds input and has `controller = agent`;
2. the frame's `arbiter_instance` and `controller_epoch` equal the current values — which also forces a fresh observation after any controller change, including Resume;
3. the frame's `geometry_generation` equals the current one (resolution, arrangement or scale change invalidates it);
4. the frame is younger than the policy bound;
5. the current input target is inside the granted app scope and is not a protected surface (§11.7): pointer events re-hit-test the window/application under the point; keyboard events re-check the focused/frontmost application and focused target.

Checks 1–5 repeat immediately before every low-level event post on a single serialized injector. Pointer hit-testing and keyboard-focus checks therefore happen at injection time, not only once per batch. A change mid-batch aborts the remainder. On abort or preemption the engine releases every key and button it holds. Batches run in order and stop at the first failure.

macOS can still change focus/window ordering between the final OS query and CGEvent delivery. CodeBridge cannot prove delivery to the originally intended window against an adversarial or concurrent window-manager change; this is a documented residual race. Any observable focus, scope or protected-surface change causes immediate abort.

**Phase 0 validation of this rule is fixture-level, not production injection acceptance.** Pointer hit-test revalidation, protected-surface rejection and IPC-loss suspension were exercised through state fixtures, and the frontmost/focus check was validated as a live read path — not as a per-event check inside a production injector. `geometry_generation` closes the stale-frame TOCTOU but cannot prove that frontmost/window ordering is unchanged at injection time. Promoting those results into production injection acceptance is explicitly rejected; per-event scope revalidation inside the real serialized injector remains a **Phase 1 safety gate** (see the [closure review](reviews/2026-10-04-architecture-closure-review.md) R5/N5). **Status 2026-10-04: the gate is closed for the exposed action surface (move/wait).** A live per-event campaign through the real injector found a real defect (an off-display mapped pointer event was accepted and injected — RR10-D1), fixed it in the pure validator with before/after live proof, and re-proved protected-surface, stale-frame and epoch disciplines live ([RR10/RR12 evidence](evidence/rr10-rr12-20261004.json)). Keyboard-action per-event validation stays unexposed by design until those action kinds ship.

Validation and injection run in the same process. Validating in the daemon and injecting in the app would leave a cross-process time-of-check/time-of-use window.

### 11.6 Human/agent exclusivity

Invariant: **CodeBridge never injects agent input while a human controls the machine or is physically using it.**

- **Local input preemption.** A listen-only event tap detects input not originated by the engine. While `controller = agent`, it preempts to `none` (epoch++) before the next agent event. If the monitor cannot be installed (permission missing), `computer.input` is unavailable — fail closed.
- **`TWO_CLASS_INPUT_TRUST_MODEL` (frozen).** macOS public APIs can prove *which process* posted an event and can carry a per-session self marker on engine-injected events, but they cannot reliably separate real hardware from a third-party synthetic source. The production model is therefore exactly two classes: **selfSynthetic** (this engine's PID plus the current per-session marker) is trusted; **nonSelfInput** (everything else — hardware, third-party synthetic, marker-stripped own events, unknown) preempts and fails closed. Unknown origin is never treated as safe.
  - **Limitation, stated not hidden:** the self marker is an anti-confusion signal, not cryptographic protection. A same-user malicious process that can read the marker and impersonate the App's posting PID is outside what this model proves; such a process already needs the same TCC grants and is covered by the same-user residual risk in §13.2/§13.5. The model deliberately prefers false preemption over false trust.
- **Emergency stop.** Menu-bar control and a global shortcut, handled in-process by the arbiter.
- **Remote human input** (Phase 2) enters the engine through the preview data channel only while `controller = human(remote)`.

### 11.7 Protected surfaces

Capture excludes CodeBridge's own windows (approval prompts, grants). Input is denied to CodeBridge's own windows, to OS security surfaces (System Settings privacy panes, authentication and security agents, Keychain Access) and to user-configured apps such as password managers. Protected-surface and app-scope checks are re-evaluated immediately before every injected pointer or key event. An agent must never be able to approve its own permission by clicking.

### 11.8 Permissions and privacy

- `computer.observe` — screenshots leave the machine to the AI provider; the user is told so.
- `computer.input` — always carries app selectors.
- `computer.preview` — Phase 2.

Grants are bounded by the ComputerSession lease. TCC permissions are checked at session start and on every use, because they can be revoked at any time. Frames live in memory only and are not persisted by default.

### 11.9 Multi-display, resolution and app switching

- Phase 1 binds a session to one display; input outside it is rejected.
- Display reconfiguration increments `geometry_generation`; if the target display disappears the session is suspended.
- Switching apps or windows is allowed inside the app scope; input that would land outside it is rejected.
- Screen lock, screen saver, off-console state, or system sleep suspends the local console session. Locked-host operation requires an explicitly configured and authenticated macOS Screen Sharing/Remote Management graphical session; CodeBridge never injects a lock-screen password or bypasses local-session protection.
- **`DISPLAY_OFF_AWAKE` is distinct from system sleep.** Turning the physical display off does not stop runs or the daemon. The transition still invalidates every old frame/controller/queued action. Observation may recover only from a fresh ScreenCaptureKit `.complete`/`.started` frame with pixels; blank, suspended, stopped, missing-status, and timeout results fail. Input stays disabled in this environment so observation cannot wake the display. See [Unattended remote desktop](unattended-remote-desktop.md).

### 11.10 Action model

**Primitives (frozen):** `move`, `click`, `double_click`, `drag`, `scroll`, `type`, `keypress`, `wait`. The wire format is a tagged union with capability negotiation; unknown kinds are rejected as `unsupported`. `type` and `keypress` require a fresh focused/frontmost-app scope check immediately before each emitted key event; a focus change to an out-of-scope or protected target aborts the remainder.

Not computer actions:

- `script` (AppleScript, shell-driven UI automation) is a shell/automation capability under `shell.execute`-class policy, because it bypasses frame and app-scope checks.
- `browser_script` belongs to a future browser target/provider with `browser.*` permissions.
- `workflow` is a Runtime concern (a Run or orchestration) composed of primitives.

A future observation mode may return an accessibility tree (`observe.ax_tree` capability).

### 11.11 Host state reporting

The engine is the only component that can observe the real host environment and permission state. It reports them to the daemon over the narrow `computer.state` request (§5.7), which the daemon acknowledges after committing a receipt. Rules:

- the report is App→daemon only, requires the negotiated `computer_state` capability, and is accepted only from the authenticated `app` role;
- it never commands input, never grants, and never carries pixels, frame ids, grants or approval tokens;
- the App applies transitions locally first and sends on a serialized background queue; the daemon does not poll the App as authority;
- on report failure or connection loss the daemon suspends the durable projection rather than assuming the last state still holds;
- the daemon MUST NOT treat any report as human authorization; a cleared `human_hold` is a native observation, and the daemon still requires an explicit human resume to return control to the agent.

This checkpoint implements the passive host observer and reporting client, the durable projection with ordered receipts, and suspend-on-loss; **verified in the isolated closure smoke** ([record](evidence/architecture-closure-local-20261004.json); limits in the [closure review](reviews/2026-10-04-architecture-closure-review.md) §6). The reporter currently reports no sessions (`sessions: []`) because no production engine exists; it must not fabricate one, and it does not revoke local input — revocation is a future engine behavior applied locally before reporting. **Not implemented:** production `observe`/`act` and any input injection — see [Provider Contracts](provider-contracts.md) §6.

## 12. Data planes

- **Model plane (MCP):** observations as MCP image content plus frame metadata; action batches; status.
- **Human plane (WebRTC, Phase 2):** live video from the same capture pipeline to the ChatGPT widget; remote human input over a data channel.

Rules:

- live video never enters model context;
- model control never depends on WebRTC;
- media failure never changes ComputerSession state, except that losing a remote human controller sets `controller = none`;
- preview is never recorded by default.

Minimal infrastructure — **no Manager**:

- **Signaling:** UI-only MCP tools (`_meta.ui.visibility = ["app"]`) through the same tunnel; SDP with gathered candidates. No public signaling service by default.
- **Grants:** the daemon mints short-lived view/control grants bound to one ComputerSession, delivered in tool-result `_meta` (widget only, hidden from the model), bound to the widget instance (`openai/widgetSessionId`) when available, revoked on stop.
- **STUN:** optional operator configuration in an absolute private (`0600`) JSON file selected by `CODEBRIDGE_PREVIEW_ICE_CONFIG_FILE` or `-preview-ice-config-file`; startup fails closed on symlinks, unsafe modes, malformed URLs or unknown fields.
- **TURN:** the only required public component when direct ICE fails. Prefer `turnRest`: CodeBridge keeps the long-lived coturn shared secret in the daemon-only config, mints a random per-viewer username with a 60–600 second expiry and HMAC-SHA1 credential, and puts only that ephemeral credential in `preview_view` result `_meta`. Static `iceServers` credentials remain supported for third-party providers that cannot use TURN REST. The model-visible output, logs and durable store receive neither form of credential. The relay sees only DTLS-SRTP ciphertext.
- **Example private file:** `{"iceServers":[{"urls":["stun:stun.example.net:3478"]}],"turnRest":[{"urls":["turn:turn.example.net:3478?transport=udp","turn:turn.example.net:3478?transport=tcp"],"sharedSecret":"<coturn static-auth-secret>","ttlSeconds":300,"usernamePrefix":"codebridge"}],"iceTransportPolicy":"all"}`. `relay` forces TURN; `all` permits direct/STUN first and TURN fallback. Restrictive networks still need reachable TURN listener/relay ports; `turns:` may be configured where TLS relay is deployed.
- **Fallback:** if widget WebRTC or tool-based signaling proves infeasible (Phase 0 spike), use a stateless rendezvous relay — a mailbox keyed by an unguessable grant id, with no accounts and no session state. It must not grow into a Manager.

## 13. Security model

### 13.1 Permissions

Permission = **verb + resource selector**.

- Verbs: `filesystem.read`, `filesystem.write`, `shell.execute`, `agent.start`, `agent.cancel`, `computer.observe`, `computer.input`, `computer.preview`, `git.push`, `cloud.upload`, `cloud.execute`, `network.connect`, `secret.read`.
- Selectors: project and path glob; command prefix; app bundle id; host and port; secret id; provider and autonomy mode.
- Effects: `allow`, `deny`, `ask`. Deny always wins. Unmatched means `ask`.
- Grant scopes: `once`, `session`, `project`, `always`. Computer grants are also bounded by the lease; `project` scope does not apply to computer verbs.

### 13.2 Approval channels

| Channel | Allowed scopes | Notes |
| --- | --- | --- |
| `local_ui` | all | strongest; every decision requires an explicit local user action in CodeBridge.app |
| `remote_human` (widget, opt-in) | `once`, `session` | available from Phase 1 for approval-only flows; never `project` / `always`; never `secret.read` or `cloud.upload`; requires an approval token delivered only in `_meta` |
| model | none | no model-visible tool can create or widen a grant; V1 `permission_grant` is not carried forward |

**Local-human trust boundary:** v1 treats a code-signature-verified CodeBridge.app plus an explicit foreground approval gesture as `local_ui`. It does not require LAContext / Touch ID for every approval. A compromised app process remains a documented residual risk; stronger authenticated-user-presence requirements may be added for selected high-impact grants without changing the Policy model.

**Attenuation:** effective permission = local policy ∩ caller-class ceiling ∩ parent-run grants. Remote callers cannot broaden local permissions; child runs cannot exceed their parents.

**Status (2026-10-04): implemented and live-proven locally.** The `ask` policy path creates a durable pending approval and returns an `approval_required` tool result whose token travels only in `_meta` (`codebridge/approval`); `remote_human` decisions arrive through the UI-only `approval_decide` tool (registered on the `remote_ai` server only), `local_ui` decisions through the Host IPC `approval.decision` method gated on the signature-verified app connection; the decision's verb and selector always come from the stored approval; single-use tokens with TTL; a daemon restart expires every pending approval (fail closed); the once grant is consumed atomically with the operation it authorizes ([remote approval evidence](evidence/remote-approval-e2e-20261004.json)). The real ChatGPT widget round trip remains blocked on external credentials.

**Approval Widget compatibility repair (2026-10-15; deployed, real ChatGPT host acceptance OPEN).** ChatGPT reported that the private `approval_decide` and `approvals_pending` tools could not render their widgets; this is an observed platform constraint, not a general MCP Apps prohibition. They remain `ui.visibility=["app"]` callbacks with `openai/widgetAccessible=true`, without resource/template links. Instead, the remote model-visible approval-producing tools (`browser_start`, `computer_start`, `agent_start`, `agent_cancel`, and the five Project tools) link `ui://codebridge/approval-v2.html` on their **tool descriptors**, with `ui.visibility=["model","app"]` and the OpenAI compatibility template alias. No new tools or model decision authority; local MCP has no approval renderer/resource. Result `_meta` carries approval data, not a template override. The URI is a cache key: bump the centralized version for released HTML/JS/CSS changes; the obsolete unversioned resource is not served.

The existing HTML/host bridge is retained, with a minimal hydration correction justified by an isolated browser failure: old code read top-level verb/expiry from capability results that nest their approval hints, displaying `undefined`. The Widget now reads the approval ID and exact operation/resource/Session/expiry from protected `codebridge/approval` result `_meta`. Buttons require host/token, only button handlers submit decisions, and tokens never enter model-visible content or DOM text. Server scope, TTL, single-use, replay and Session-bound grant enforcement are unchanged. The trusted host enforces tool visibility; metadata alone is neither backend authorization nor proof of a human gesture.

**Ordinary results:** the nine descriptors also select this resource for success or non-approval refusal. Loading (including prefetch before any result) remains distinct from completion. Completed non-approval results hide approval controls, clear stale approval context and show a bounded neutral/refusal message without reflecting raw output. A successful result feature-detects `requestClose()`; unsupported, throwing, rejected or ignored close requests leave the correct visible fallback. This is not a guarantee that ChatGPT removes its card/chrome. No undocumented result-level null/template override, zero-height trick, or new render/token API is used. The existing compatibility bridge is retained; a portable MCP Apps bridge migration is separate scope.

References: [OpenAI Apps reference](https://developers.openai.com/plugins/reference.md), [UI lifecycle and template cache guidance](https://developers.openai.com/plugins/build/chatgpt-ui.md), [MCP Apps stable specification](https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx). Generic MCP Apps permits app-only resource links; the reported rejection is ChatGPT-specific, not a universal MCP prohibition. Descriptor-based discovery is the portable contract; result-only template selection is not relied upon. `IsError=true` still truthfully indicates the requested capability did not run; it is not cleared merely to encourage rendering.

Verification: `TestApprovalWidgetDiscovery` failed before the initial repair and passed after it using real remote/local `tools/list` and `resources/read`. Approval regression tests cover token-only `_meta`, allow/deny, once/session scopes, widening refusal, expiry, replay, fresh-token cross-Session mismatch and journal secrecy. A temporary loopback adapter served the actual embedded HTML and forwarded browser button clicks to an isolated daemon's real MCP/SQLite service: allow created a grant, deny did not, both replays failed, and exact approval context rendered. Browser cases also cover both result-envelope names, output-only completion, null-output loading, nine ordinary-output UI fixtures (not nine executed business operations), unavailable/throwing/rejected/ignored closing, and transition from approval to actual MCP success using a fake browser engine. No real Browser/Computer/provider operation ran; the adapter was removed. **Real ChatGPT rendering, host visibility filtering, error-result rendering, card removal and human allow/deny remain pending**, not inferred from the isolated adapter. Signed-candidate evidence is recorded separately from source-level qualification.

**Production/host status:** signed version `13fda230b1e818c25d350ba542995dca8aad3725` is deployed with schema 6 and the existing Tunnel binding; real ChatGPT health and Files read/edit/read passed. The failed approval call used `functions.exec`; raw result/hidden metadata and iframe lifecycle were not captured, so neither `IsError` suppression nor global lack of ChatGPT UI support is established. C remains BLOCKED on real host rendering, human decisions and ordinary-result presentation. See the [host integration investigation and technical decision](evidence/phase3-widget-host-integration-decision-20261015.md). It recommends qualifying the existing host route before any protocol change and reusing the existing signed-App approval surface for availability, not a second approval system. App startup attempts a listen-only input tap and reports host state, so it was not launched in the read-only investigation. No production modification, new approval, D or push occurred in that investigation.

**Approval availability (2026-10-15; implemented, signed candidate PASS; not deployed).** The [same signed-App approval surface and bounded Once lifecycle](approval-availability.md) now provides `--approvals-only` before any Computer engine/tap/Host reporter construction. Native details show the original request route, decision channel, complete Session/resource and deadlines; signed-app `runtime.command` exposes token-free status and guarded revoke. Durable decisions enforce exact post-lock deadlines and original-request ceilings, preserving the intentional local-only secure-fill gate. Approval-bound Once has a fixed five-minute admission window, atomic consumption/revoke/audit, startup/Session/credential invalidation and monotonic terminal records, without a schema bump or new service. The [formal signed candidate evidence and recovery plan](evidence/phase3-approval-availability-release-20261015.md) records real isolated IPC/native-control acceptance and old signed-binary schema6 compatibility. Production and Widget contracts remain unchanged; production human validation and C-widget are OPEN. C-core/C-widget split still requires release-owner acceptance, and D remains unapproved.

### 13.3 Shell Access and capability authorization

**Independent owner surfaces.** The signed App authorizes each capability separately; there is no policy editor and no Trusted Execution window. Main menu **Shell Access…** creates one principal-bound Native Shell grant that runs non-interactive commands as the daemon's macOS user, persists across Sessions and daemon restarts, and is revoked from the same menu item (revocation stops active managed process groups). **Files Access…** (Settings & Diagnostics → Advanced Permissions) and **Desktop Access…** are separate durable grants. Agent and Browser use their own approvals and grants. No surface implies another.

**No automatic scope expansion.** A Shell grant never authorizes Files, Agent, Browser or Computer, and a Files or Desktop grant never authorizes `bash`. `bash` without a live grant fails closed with `native_shell_grant_required`; the refusal is final until the owner changes it locally. `secret.read`, credential use, macOS TCC, human takeover and the Computer emergency stop remain independent. **Stop Agent Control Immediately** is an input stop, not a grant revocation.

**Schema-11 compatibility.** The daemon retains the Trusted Unattended enforcement path. `trusted_execution_policies` rows, principal-bound Session ownership, and project-scoped Native Shell grants (`scope=project`, exact roots, optional network bit, `sandbox-exec` with an isolated HOME/TMP) are still evaluated on every request, including expiry checks. Removing the App window added no migration and deleted no data: existing policies keep their configured ceiling until they expire or are revoked, and no ordinary UI creates new policy rows. `runtime.command trusted_execution_status` and `trusted_execution_revoke` remain available to the signed App and operator tooling; `trusted_execution_apply` remains routed for compatibility without an App entry point. New grants come only from the Shell, Files and Desktop surfaces above.

**Shell isolation.** A legacy or pre-existing project-scoped Shell grant runs the fixed non-interactive `/bin/bash` under `sandbox-exec`: read access to system/toolchain paths, read/write only inside the Project roots plus an isolated HOME/TMP, and no network unless the policy enables it. `cwd` must resolve inside the roots; symlink escapes are refused. A grant created by **Shell Access…** is explicitly full-user: `cwd` is not a sandbox, the network is reachable and child processes inherit the daemon's authority. It does not grant or bypass TCC.

**Browser, Agent and Computer.** Browser admission consults the parent Session's Project and canonical site/profile before creating an approval; named profiles must already be durable and ready. Agent admission consults Project, provider, model, autonomy, timeout and a live-run count below the concurrency ceiling; `agent_cancel` is admitted without re-checking model or timeout. Computer admission is independent: a live principal-bound Desktop Access grant must cover observe/input, display and app scope. It is reused across sessions and operations until revoked; no temporary approval or other grant can substitute for it.

**Lifecycle.** Grants and policies persist in SQLite (schema 11) across daemon restart. Desktop Access has its own durable lifecycle and explicit revoke surface. Policy expiry is checked on every policy read; a remote approval token is bound to the authenticated principal that requested it, single-use, TTL-bounded, and a cross-principal attempt consumes it without deciding the approval. Schema 11 is forward-only: revoke live grants before a downgrade and restore a store backup or forward-fix.

### 13.4 Harness autonomy

V1 harnesses run with their own auto-approval flags, so `agent.start` already authorizes the harness's full autonomy. V2 makes this explicit: providers declare autonomy modes (for example read-only, workspace-write, full host), and Policy grants `agent.start` per autonomy ceiling. Routing harness-native approval requests into Policy is a later provider capability.

### 13.4 Enforcement limits

Stated, not hidden:

- command-prefix rules are a UX filter, not a sandbox;
- `network.connect` is enforced only for CodeBridge-initiated egress (uploads, TURN, cloud APIs), not for agent subprocess traffic on the native host;
- real isolation requires optional sandbox execution (Phase 7).

### 13.5 Secrets, retention and IPC

- Secrets live in Keychain; the store keeps references. Secrets never enter the journal, MCP results or model context, and are injected only into the provider that owns them.
- Frames are memory-only; preview is never recorded; raw harness events are retention-limited; every artifact has a retention class.
- Host IPC uses a socket in a `0700` per-user directory, checks peer UID, verifies the code signature of a peer claiming the app role, and negotiates versions. It also refuses a verified daemon whose executable still lives inside the app bundle, because that topology shares the App's TCC subject. **Peer trust derives from the sealed signed App metadata** (identifier + Team); an environment-provided identity override is diagnostics/development only and MUST NOT be honored in production, and a socket-path override stays fenced by the same signature check.
- `computer.state` reporting is not authorization: the daemon never derives a grant, an approval or an input command from it (§5.7). A reporting connection is fenced by connection identity, and its loss suspends the durable Computer projection.
- Project roots under macOS TCC-protected locations are never assumed accessible. Phase 0 established that `codebridged` **can** hold a stable per-user Files-and-Folders authorization: the external daemon reads `~/Documents`, `~/Desktop` and `~/Downloads` under grants attributed to the daemon itself, and access survives restart and same-identity updates ([protected roots](evidence/phase0b-protected-roots.md)). Project registration still probes the root and fails with `permission_denied` reason `host_permission_required` if the grant is missing or revoked.

### 13.6 Computer fails closed

Input stops on any of: missing or revoked TCC permission; IPC loss; daemon restart; lease expiry; unknown arbiter state; failed local-input monitor; display change; protected-surface hit; host environment not `available`; a required permission not `granted`; unavailable or stale host state reporting; App reporting-connection close.

### 13.7 Upstream code

Upstream-derived code runs inside CodeBridge.app with its TCC grants. Every upstream sync is a security review.

## 14. Orchestration

**CodeBridge owns:** run-tree bookkeeping (`parent_run_id`, `role`), permission attenuation and budget enforcement across the tree, provider/model routing (ModelPolicy), cross-provider correlation, durable state.

**Providers own:** their internal multi-agent protocols (OMP subagents, Codex subagents, OpenAI Agents SDK handoffs), prompting and planning.

**Minimal abstraction:** an orchestrator is any AgentProvider run that starts child runs through CodeBridge tools as `agent_internal`; CodeBridge links them automatically. ModelPolicy maps role → (provider, model, autonomy). BudgetPolicy defines wall-clock, token and cost ceilings that children inherit.

**Deferred:** CodeBridge-native TaskGraph and ReviewLoop engines. Revisit only if OMP-first orchestration through tools proves insufficient.

## 15. Local ↔ Cloud handoff

- A handoff creates a **new Run** (`kind = cloud`, `continues_run_id`). Runs are never migrated.
- **Single writer:** exactly one active run per continuation chain.
- **Local authority:** the local workspace is authoritative for local files. Cloud results return as artifacts (patch or branch). Applying them is an explicit local operation into a new branch or worktree with conflict detection — never silently onto a dirty tree.
- Chain metadata stays in the local journal; cloud state is mirrored as events.
- **Checkpoints** are git-based: base commit plus a WIP commit on a private ref (`refs/codebridge/checkpoints/…`). They are prepared incrementally at run milestones and idle points while the machine is awake, because a sleep notification leaves too little time to upload. Untracked files are included only through an allowlist; sensitive paths are excluded (V1 sensitive-path rules are reused).
- Upload is separately permissioned (`git.push` / `cloud.upload` with an explicit destination).
- **Codex Cloud reality:** environments are configured server-side from GitHub repositories; tasks are submitted with `codex cloud exec`; diffs come back through `codex apply`. CodeBridge must not assume SSH, VM semantics, arbitrary snapshot upload or an uploaded environment manifest. A Codex Cloud handoff therefore means: push the checkpoint branch → submit a task that references it → fetch the diff as an artifact.
- CloudProvider and checkpoint contracts stay undefined until one real provider is integrated (Phase 5).

## 16. Upstream strategy

CodexBridge is an implementation source, not an owner. Phase 0 pinned `7844bb608a9a4e96ed09c084589b7825db77aa3e` (`win`, `v1.3.4`) and recorded per-module reuse decisions ([audit](evidence/phase0-upstream.md)); no upstream source was imported. Reuse modes, the adapter layer, the patch queue and the sync procedure are defined in [Migration](migration.md) §4. Binding rules:

- CodeBridge owns the MCP surface, Policy, Runtime and Computer contracts; upstream code never registers or routes CodeBridge tools.
- Upstream code is wrapped by CodeBridge-owned adapters; upstream types never cross into CodeBridge domain code or Host IPC, and CodeBridge types never enter upstream code.
- CodeBridge.app has its own bundle id and signing identity; TCC grants are never shared with an upstream app.

## 17. Fleet

- **No ControlPlaneProvider.** "LocalControlPlane" was simply the daemon, and no second implementation exists.
- **The Manager is not part of V2.** V1 Manager/Client stays buildable at the frozen checkpoint.
- A future fleet attaches as an optional outbound connector from `codebridged`: inventory, health and version metadata out; managed policy in. Managed policy can only restrict (deny-wins layering). Fleet is never in the request data path.
- V1 code worth revisiting then: device enrollment and rotation (`authstore`), the JWT verifier (`oauthresource`), the audit format, the `RunEventBroker` replay logic and registry backpressure.

## 18. Storage

- Location: `~/Library/Application Support/CodeBridge/` (`runtime.db`, `artifacts/`); logs in `~/Library/Logs/CodeBridge/`.
- May persist: project, session, run and provider-session metadata; ordered events; provider locators; artifact metadata and explicitly retained payloads; terminal results; policy rules and grants; checkpoint metadata; UI indexes.
- Never persisted by default: screen video, screenshots, secrets, source copies for telemetry, hidden model reasoning.

## 19. Decision register

### 19.1 Frozen

| ID | Decision |
| --- | --- |
| F1 | `codebridged` is the single authority; CodeBridge.app is a host adapter without durable domain state |
| F2 | Two processes; launchd owns the daemon installed **outside** the app bundle; only the app holds Computer TCC grants; the daemon and its children never inherit them, enforced by `DAEMON_COMPUTER_TCC_MUST_BE_NONE` |
| F3 | MCP ingress terminates in the daemon; `tunnel-client` is transport only; no unauthenticated loopback TCP |
| F4 | Caller classes, approval channels and attenuation; no model-visible path creates or widens grants |
| F5 | Entities: Project, Session, Run, ProviderSession, ComputerSession, Event, Artifact; Turn is not an entity |
| F6 | Journal: per-stream contiguous `seq` + global `pos`; state change and event in one transaction |
| F7 | Computer: frame-cited actions; arbiter and injector in one process; one input holder per host; local-input preemption; human-only resume; protected surfaces; fail closed |
| F8 | Primitive action set; `script` / `browser_script` / `workflow` are not computer actions |
| F9 | MCP/WebRTC separation; no Manager; TURN is the only required public component |
| F10 | AgentProvider, ComputerProvider, capability descriptor, event-emission and error contracts (v1) |
| F11 | Handoff = new Run + continuation relation; local authority; explicit apply |
| F12 | No ControlPlane interface; a future fleet can only restrict |
| F13 | Upstream behind CodeBridge-owned adapters; upstream never imports CodeBridge, CodeBridge domain never imports upstream types |
| F14 | External-daemon production topology: the App ships a signed install payload under `Contents/Resources/DaemonPayload/`, `DaemonInstaller` verifies and atomically installs it, and the external launchd LaunchAgent owns execution; no bundled daemon executable and no daemon `SMAppService` lifecycle |
| F15 | `computer.state`: a narrow, capability-negotiated, acknowledged App→daemon report of observed host/session state; never input, never a grant, never authorization; ordered per `arbiter_instance` with a single reporting connection |
| F16 | `TWO_CLASS_INPUT_TRUST_MODEL`: only selfSynthetic (engine PID + per-session marker) is trusted; all other input preempts and fails closed, with the documented non-cryptographic-marker limitation |
| F17 | Phase 1 has two gates: `PHASE_1_LOCAL_E2E` (local MCP/UI with the same Computer safety semantics) and mandatory `PHASE_1_REMOTE_E2E` (real ChatGPT → Tunnel → daemon → App under persistent Desktop Access); neither is claimed by this checkpoint |
| F18 | Execution model: two channels (`background`, `interactive`) as properties of capabilities, recorded per journal event; no AUTO mode, no router, no per-Run channel state; HUMAN_HOLD scopes to the ComputerSession, never the Run |
| F19 | Background browser: daemon-internal CDP-pipe engine with a dedicated managed profile; the managed profile is a distinct trust domain (never read/import/attach the user's daily browser); `file:` scheme refused; `ask` default policy gate |

### 19.2 Deferred

| ID | Decision | Trigger |
| --- | --- | --- |
| D1 | CloudProvider and checkpoint contracts | first real cloud integration (Phase 5) |
| D2 | Standalone MediaProvider | a second media source besides computer preview |
| D3 | SkillProvider | a concrete consumer needs cross-harness skill normalization |
| D4 | CodeBridge-native TaskGraph / ReviewLoop | OMP-first orchestration through tools proves insufficient |
| D5 | window / application / browser / virtual as primary input targets | display MVP proven |
| D6 | Separate Swift computer helper process | UI crashes measurably hurt computer reliability |
| D7 | Routing harness-native approvals into Policy | per provider, Phase 3+ |
| D8 | OAuth through the tunnel for multi-user access | a tunnel must serve more than one person |
| D9 | Sandbox execution | Phase 7 |
| D10 | Orphan reattach vs. terminate | per provider, Phase 3 |
| D11 | Reuse mode per upstream module | Resolved by the [Phase 0 audit](evidence/phase0-upstream.md); actual imports still require the adapter/attribution procedure |

### 19.3 Proposed (not frozen)

| ID | Proposal | Review status |
| --- | --- | --- |
| P20 | No daemon decision model; reuse the implemented single `browser_executor` role and ordinary Run. [P20-R proposal](reviews/2026-10-16-p20-architecture-decision.md): operator binding, pinned live authority, finite admission-to-terminal deadline, signed observation/cancel/revoke, then real-browser qualification. No tree budget inheritance, generic role table or production model default approved. | DRAFT — implementation approval pending |
| P21 | Browser actions cite targets from a compact, scopable observation; no caller-supplied selectors, coordinates or JavaScript | DRAFT |
| P22 | F7-style batch with per-action document/target/origin/Policy validation; stop at first mismatch/transition; fused mechanics and bounded waits; fresh observation only when state/output gates allow it, otherwise explicit withholding | DRAFT |
| P23 | Ephemeral default; explicit local user-level named identities; browse authority on (profile, BrowserSite), scheme/PSL-host/port, not cookie scope; instrumented Document requests intercepted before continue and independent caller-output gate; no universal no-egress or old-page guarantee | DRAFT |
| P24 | Password values never observed or typed by callers; auth_required notifies and is awaited by cursor; only local Open Login opens the profile headed without caller access; graceful close reinitializes headless and Policy checks, not proof of authentication | DRAFT |
| P25 | Background capabilities never create, raise or activate a window or change the frontmost app | DRAFT |
| P26 | Profile credentials never leave the daemon; page permission prompts denied in managed browsers (F2); no file chooser or downloads in this version | DRAFT |
| P27 | Website credentials are Keychain-backed Secret entries bound to an exact `https` origin, entered only locally and never captured from pages; models see metadata only; the daemon secure-fills under a `local_ui`-only `secret.read` grant plus the site grant, checking the exact origin at the final boundary | DRAFT |

Deferred by the same proposal: an in-daemon decision model, vault entry from the login window, one-time codes and passkeys, visual actions inside the managed browser, file upload/download — triggers in the proposal §6.

Authoritative proposal text: [2026-10-05 fast-execution proposal, revised 2026-10-06](reviews/2026-10-05-fast-execution-architecture.md).

Detailed checkpoint: [2026-10-06 browser contract](reviews/2026-10-06-browser-contract-detailed-design.md), including schemas, state machines, migration and acceptance matrix. Its real-pipe evidence explicitly refines DRAFT P23/P27 guarantees; no frozen decision is amended.

## 20. Architectural invariants

1. The Bridge kernel and domain services never depend on a concrete agent, OS, transport, media or cloud provider.
2. Every capability use enters through the Bridge kernel and Policy; providers never call providers.
3. The `codebridged` store is the single durable authority for CodeBridge state.
4. Domains share IDs, journal, policy and artifact contracts; they keep separate state machines where semantics differ.
5. The native host is the default execution environment.
6. No model-visible path can create or widen a permission.
7. Agent input is never injected while a human controls or touches the machine; Computer fails closed.
8. Model observation and human media remain separate planes.
9. Agent subprocesses never hold the app's TCC grants, and the daemon never holds any Computer TCC grant (`DAEMON_COMPUTER_TCC_MUST_BE_NONE`).
10. CodexBridge is an implementation source behind adapters, never the owner of CodeBridge's domain or MCP surface.
11. Fleet, cloud and media infrastructure stay optional; only a TURN relay may sit in the default personal path, and only when direct media fails.
12. Host state reporting is an observation, never an authorization; the daemon never derives input, a grant or an approval from it.
13. Capability negotiation is fail-closed: an unnegotiated capability or an unsupported minor disables that feature instead of degrading it silently.
14. `DISPLAY_OFF_AWAKE` and system sleep are distinct states; neither may be used to keep an agent lease alive after a fail-closed transition.
15. An execution channel is a property of a capability; the only interactive capability family is `computer.*`, and acquiring it always passes Policy. Background capabilities never acquire Computer-TCC privileges or desktop ownership, and no component may route around this on the agent's behalf.
16. Gate class is part of the claim. An implementation gate validates code behavior in the development environment. A merge gate decides whether that implementation may enter the integration line. A release gate covers evidence that needs production credentials, a production signing identity, notarization, or equivalent release infrastructure. An OPEN release gate may coexist with a merge-ready implementation. Release-gate evidence is never approximated or fabricated with a development identity.

## 21. Adversarial review and residual risk

The 2026-10-04 [architectural closure review](reviews/2026-10-04-architecture-closure-review.md) challenges the current design across authority, crash/restart, replay, IPC/install and remote-ingress risks, records accepted/rejected/revised/new findings, and lists residual risks with their owners. It is the register of record; this document states the resulting rules, not the argument.

The 2026-10-04 [execution model review](reviews/2026-10-04-execution-model-review.md) is the adversarial register for the background/interactive execution model, the background browser trust model, Client scope, installer lifecycle and statistics.
