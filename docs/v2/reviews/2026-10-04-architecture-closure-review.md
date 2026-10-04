# 2026-10-04 Architectural Closure Review / 架构收口评审

Status: **review completed; findings applied to `docs/v2`; parent verification recorded in §6.**

Reviewer: ArchitectureTruth (documentation owner), operating as an independent challenge to the supplied closure hypotheses.
Scope: `docs/v2` architecture / provider contracts / roadmap / README / migration, the Phase 0 evidence set, and the current code state of the Host IPC, daemon and macOS app.

This is the register of record for the closure decisions. It states the argument; [Architecture](../architecture.md) states the resulting rules. It does not replace or rewrite any raw evidence.

## 1. Method

1. Read the full architecture, provider contracts, roadmap, migration plan and both 2026-10-02 reviews.
2. Read the Phase 0/0B/0C evidence set and the current-state closeout ([phase0-final-closeout.md](../evidence/phase0-final-closeout.md)).
3. Inventoried the current code: Host IPC method table and version constants, daemon service registration and lifecycle hooks, store schema/migrations, the macOS package targets, the installer, and the guard.
4. Challenged each supplied hypothesis against those two sources rather than accepting it: every claim below is either **CONFIRMED** (evidence and code agree), **REJECTED** (the hypothesis is wrong or overstated), **REVISED** (direction right, wording/contract wrong) or **NEW** (not previously recorded).

No build, test, formatter or runtime probe was executed for this review; the parent's verification is recorded in §6.

## 2. Confirmed claims

| Claim | Verdict | Ground |
| --- | --- | --- |
| F2 requires an external, physically installed daemon; a daemon inside the app bundle shares the App's TCC subject | **CONFIRMED** | Bundled daemon captured the screen under subject `com.codebridge.app` ([bundled matrix](../evidence/phase0b-f2-matrix-20261003T083256604Z.json)); external daemon denied on all three services under its own path subject, harness child denied ([production F2](../evidence/phase0c-production-f2.md)) |
| The daemon must hold no Computer TCC authorization, checked passively and fail-closed | **CONFIRMED** | `DAEMON_COMPUTER_TCC_MUST_BE_NONE` live in `internal/daemon/guard.go` + passive native check; startup and boundary enforcement; `host.health.computer_tcc.safe`; the guard caught a real user-granted daemon permission during the protected-roots gate |
| Input trust is a two-class model with no third "trusted" class | **CONFIRMED** | `TWO_CLASS_INPUT_TRUST_MODEL` decision and live scenarios ([input preemption](../evidence/phase0b-lock-input.md)): 1279 physical → preempt; 4 marked self → trusted; cross-PID unmarked → preempt |
| `DISPLAY_OFF_AWAKE` is a distinct state from system sleep | **CONFIRMED** | Lid-close on AC: no `Entering Sleep`, daemon and runs continued, control failed closed via the co-occurring lock ([display-off record](../evidence/phase0c-display-off-awake-20261003.json)) |
| `computer.state` must be a narrow acknowledged App→daemon report, not a generic bus | **CONFIRMED (contract), runtime-verified** | Method registered `app_to_daemon`, role `app`, capability `computer_state`, minor `1`, with an `OnDisconnect` lifecycle hook; handler, capability advertisement, durable projection, store `v2` and Host IPC schema landed and passed the closure smoke ([record](../evidence/architecture-closure-local-20261004.json), §6) |
| Phase 1 needs separate local and remote gates | **CONFIRMED** | Remote ingress and the approval widget are still `BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS`; nothing local substitutes for them ([tunnel/widget](../evidence/phase0b-tunnel-widget.md)) |

## 3. Findings

### 3.1 Accepted

- **A1 — External-daemon install is essential, not cosmetic.** F2 is a property of the install topology, not of the signing identifier: separate signing identifiers alone did not produce an independent subject in the bundled topology. Documented as frozen decision F14.
- **A2 — The daemon guard is a first-class safety invariant**, not a health display: passive-only, evaluated at startup and at every execution boundary, fail-closed. Documented in §5.3/§13.5 and invariant 9.
- **A3 — Input preemption prefers false preemption over false trust.** Unknown-origin input lands in the fail-closed class by design.
- **A4 — `DISPLAY_OFF_AWAKE` must never be folded into `system_sleep`** (it would misreport whether runs continue) and must never keep an agent lease alive.
- **A5 — `computer.state` needs an explicit ACK + receipt**, because the App's volatile state must reconcile with the durable projection in one transaction rather than stream past it.

### 3.2 Rejected

- **R1 — "`computer.state` is a generic notification bus / event stream."** Rejected. A notification has no ordering contract, no receipt and no rejection semantics. `computer.state` is a **request** with a per-instance contiguous sequence, gap/duplicate rules, a single owner and a committed receipt; treating it as a bus would silently allow gaps and duplicate journal writes. Corrected in [Provider Contracts](../provider-contracts.md) §6/§9 and [Architecture](../architecture.md) §5.7.
- **R2 — "The self marker cryptographically protects against same-user malicious App impersonation."** Rejected. macOS public APIs can prove the posting PID and carry a per-session marker, but the marker is an anti-confusion signal, not authentication. A same-user process that can read the marker and post as the engine is outside what this model proves, and such a process already needs the App's TCC grants. The limitation is now stated explicitly (§11.6) instead of being implied away.
- **R3 — "SMAppService lifecycle acceptance is still current for the daemon."** Rejected. It is `HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY`; the daemon no longer ships as a bundled executable and the daemon `SMAppService` path is removed.
- **R4 — "The installer is already atomic and complete."** Rejected as written. The parent's installer audit found real defects: a fresh install threw on a non-existent remove path, and the generated external LaunchAgent omitted the App signing-trust configuration the daemon requires. Atomicity is a claim to re-establish **after** the fix, not before. Docs therefore do not assert installer PASS; the fix and its remaining unexercised paths are recorded in §6 and the [roadmap](../roadmap.md#verification).
- **R5 — "Phase 0's fixture-level injection checks are production injection acceptance."** Rejected. Pointer hit-test revalidation, protected-surface rejection and IPC-loss suspension were exercised through **state fixtures** (`STATE-FIXTURE PASS`), and the frontmost/keyboard-focus check was validated as a **live read path** (`LIVE_API PASS`) — not as a per-event check inside a production serialized injector. `geometry_generation` closes the stale-frame TOCTOU but cannot prove that frontmost/window ordering is unchanged at the moment of CGEvent delivery. Promoting those results into production injection acceptance is explicitly rejected; per-event scope revalidation inside the real injector remains a **Phase 1 safety gate** (RR10). Historical PASS is preserved and the raw evidence is not rewritten.
- **R6 — "Sealed signed App metadata is already the sole peer-trust source, as the comment claims."** Rejected **at audit time**. `HostIPCPaths.expectedDaemonSignature` then allowed an environment-provided identifier/Team to **override** the sealed signed App metadata, while the comment asserted sealed trust. Production trust must take the sealed metadata; the environment override is diagnostics/development only and MUST NOT be honored in production. The parent has since implemented the precedence fix with tests, and the closure smoke verified it at runtime (RR11). The socket-path override remains signature-fenced either way. Verification item §6.9.

### 3.3 Revised

- **V1 — Stale current-state statements removed or labeled historical** in [README](../README.md), [Architecture](../architecture.md) §3.1.1/§3.3 and [Roadmap](../roadmap.md). The `PHASE_0_BLOCKED` / `F2 NOT CLOSED` / `ARCHITECTURE_AMENDMENT_REQUIRED` statements are retained only with an explicit HISTORICAL label; the raw evidence documents are untouched.
- **V2 — Contract corrections (not capabilities).** The ComputerSession contract used `open` where the runtime enum is `starting | active | suspended | closed | failed`, and `geometry_generation` was inconsistent between a string and an integer. Corrected to the runtime types; this fixes a schema contradiction and implements no new capability.
- **V3 — `provider-contracts.md` §12 had a `reattalse` typo** (should be `reattach=true`) and no `state_report` flag. Both fixed.
- **V4 — `computer.state` ownership fencing** is stated as connection identity, never a peer-supplied PID, matching the server implementation.

### 3.4 New

- **N1 — Frozen decisions F14–F17** (external-daemon topology; `computer.state` reporting; `TWO_CLASS_INPUT_TRUST_MODEL`; Phase 1 local/remote gates) and invariants 12–14.
- **N2 — Architecture §5.7** defines the state-reporting contract end to end (authority, negotiation, ownership, ordering/receipts, reset/disconnect, hold, no exact-once, limits).
- **N3 — `host` journal stream** with `computer.state.reported` / `computer.state.disconnected` / `computer.state.recovered` and per-session `computer.state.updated` / `computer.session.suspended`.
- **N4 — A Verification section** in the roadmap that records the parent's executed evidence and its explicit limits; this review writes no PASS of its own.
- **N5 — Phase 1 injection-scope safety gate** recorded explicitly (R5/RR10): the production serialized injector must revalidate pointer hit-test, keyboard focus/frontmost and protected-surface checks **per event**; Phase 0 state fixtures and the live AX read path do not satisfy this and must not be cited as injection acceptance.
- **N6 — Trust precedence is now a stated rule** (R6): peer trust for the `app` role derives from **sealed signed App metadata** (identifier + Team); an environment-provided identity override is diagnostics/development only and MUST NOT be honored in production. A socket-path override remains fenced by the same signature check. The precedence fix and the `PeerIdentity.describe` repair (N8) are runtime-verified in the closure smoke.
- **N7 — Findings are stated at audit time.** Source assertions in §2 and §5 describe the tree as read during this review. Parent integration subsequently landed the `computer.state` handler/schema, store `v2`, the installer and trust fixes, and the reporter (public-API observer, `sessions: []`, FIFO 128, no fabricated sessions, no local-input revocation since there is no injection path). These are recorded as **landed and verified by the closure smoke** (§6) — not as current defects, and not as a PASS by this review.
- **N8 — Runtime-discovered peer-identity defect (fixed, recorded not hidden).** `PeerIdentity.describe` returned `executablePath: nil`, so the stricter external-daemon policy rejected **every** daemon. The parent fixed it using the public `SecCodeCopyPath` of the same already-verified code object and then demonstrated real App acceptance. This is exactly the class of defect the closure smoke exists to catch; it was found only by running the real signed topology.

## 4. Adversarial design rationale

Each item names the threat, the current design, and the residual risk that remains. Residual risks are accepted unless a mitigation is named.

### 4.1 Authority

- **Threat:** two writers — the App's volatile arbiter and the daemon's durable projection — diverge, so an agent acts on a stale belief.
- **Design:** the App applies transitions locally first and reports afterwards; the daemon treats the report as a reconciliation input and never as authority. Reports are ordered, receipts are committed, and a single connection owns the path.
- **Residual:** the daemon's view can lag the App for the duration of one report. The failure direction is conservative — stale or missing reports suspend rather than resume.

### 4.2 Crash and restart

- **Threat:** a crash resurrects control or clears a human hold.
- **Design:** connection close and daemon startup recovery suspend every nonterminal session, controller `none`, human hold true, frames and lease cleared, without inventing a new arbiter epoch. `human_hold` is persisted and never cleared by restart or reset. Terminal sessions cannot resurrect; unknown session ids cannot create records.
- **Residual:** an agent action already in flight at the crash instant cannot be undone. This is inherent to a real machine and is documented rather than papered over. There is **no exact-once claim across crashes**.

### 4.3 Replay and duplicates

- **Threat:** a replayed or duplicated report corrupts the journal or re-opens a closed session.
- **Design:** per-instance contiguous `sequence` starting at 1; gaps and older/same-sequence changed payloads are rejected; a byte-equivalent decoded duplicate may return the original ACK without duplicating the journal; `arbiter_instance` is new on every App engine/connection restart and never reused.
- **Residual:** sequence numbers are not globally unique across instances by design — the instance id provides the fence. A same-user process replaying an old instance's report is rejected because that instance is no longer bound to a live connection.

### 4.4 IPC and install

- **Threat:** a tampered or replaced daemon binary, or a TOCTOU between signature verification and installation.
- **Design:** payload, staging copy and destination are each signature-verified; staging is recreated `0700` per install; installation is atomic with rollback; the LaunchAgent is external and launchd-owned; peer authentication pins the Apple-anchored identifier + Team requirement and refuses a daemon still inside the app bundle.
- **Trust precedence:** peer trust for the `app` role MUST derive from the sealed signed App metadata. An environment-provided identifier/Team override is diagnostics/development only and MUST NOT be honored in production; a socket-path override stays fenced by the same signature check. A code comment asserting sealed trust is not sufficient — the precedence must be enforced and tested (R6/N6).
- **Residual:** the external path is user-writable, so a same-user process could replace the binary. That process already has the user's powers, but it does **not** gain the App's TCC grants: the guard and TCC still deny the daemon Computer services, and the App's peer check pins identity and location. Recorded, not eliminated.
- **Open fix (parent):** fresh install, update and post-swap failure cleanup were observed PASS ([record](../evidence/architecture-closure-local-20261004.json)); existing-version rollback, bootstrap failure and crash-atomic multi-file install remain unproven (RR7).

### 4.5 Remote ingress and approval

- **Threat:** the model, or a same-user process, approves its own request.
- **Design:** the tunnel is the remote authentication boundary; no model-visible path can create or widen a grant; the `remote_human` channel is opt-in, `once`/`session` only, and its token is delivered only in tool-result `_meta`, which the model never sees. `local_ui` requires the signed App plus an explicit foreground gesture.
- **Residual:** if `openai/widgetSessionId` is unavailable, approval binding degrades to token possession; scopes stay narrow and this is a Phase 1-exit recheck. A compromised App process remains a documented residual risk.
- **Residual:** the same-user local-process risk is narrowed (local ingress must not hand out Computer grants) but not eliminated.

### 4.6 TCC and same-user

- **Threat:** stale TCC entries or a user mis-grant re-create a daemon grant.
- **Design:** the guard detects any daemon Computer permission and fails closed; stale entries for deleted paths are harmless (the paths are gone) and user-removable.
- **Residual:** the user can grant the daemon Computer access through System Settings; the guard turns that into a fail-closed state rather than a silent capability.

## 5. Asset classification: proven vs acceptance-only vs not implemented

| Class | Assets | Evidence |
| --- | --- | --- |
| **Proven pure safety primitives** (promoted to the production module) | `SuspensionModel`, `InputTrustModel`, `InputClassifier` with their unit tests | Phase 0 lock/input gates; 9+ input-trust tests |
| **Proven runtime assets** | external-daemon installer (fresh/update/post-swap-failure cleanup) + launchd lifecycle, peer authentication, `DAEMON_COMPUTER_TCC_MUST_BE_NONE`, store schema v1, Host IPC envelope | [final closeout](../evidence/phase0-final-closeout.md), [closure smoke](../evidence/architecture-closure-local-20261004.json) |
| **Acceptance-only** | `ProbeReport`, the listen-only tap observer, the AX read diagnostic, the self-synthetic injector, Phase 0B acceptance hooks — including the fixture-level pointer hit-test / protected-surface / IPC-loss checks and the live AX read path; none of these is production injection acceptance | labelled in [migration](../migration.md) §2.4; evidence labels `STATE-FIXTURE PASS` / `LIVE_API PASS` |
| **Landed and verified (closure smoke)** | `CodeBridgeComputer` promoted module; passive public-API observer (`kCGSessionOnConsoleKey` + `NSWorkspace`/`NSApplication`, FIFO 128, no private keys, no fabricated sessions, `sessions: []`) + `computer.state` reporter; handler + capability advertisement + `OnDisconnect` wiring; durable `host_state` read-model/receipt + store `v2` migration; Host IPC `computer-state.json` + minor `1`; stable error reasons; fault-latched suspension; `host.health` `computer` diagnostics block | [closure smoke](../evidence/architecture-closure-local-20261004.json); limits listed in §6 |
| **Not implemented** | production `computer.observe`, `computer.act`, any input injection | Phase 0 closeout: `UNAVAILABLE_IN_PHASE_0` |

This checkpoint promotes **pure safety primitives**, not a production injector or a complete engine. No document may describe it otherwise.

## 6. Verification

Parent verification is recorded in [architecture-closure-local-20261004.json](../evidence/architecture-closure-local-20261004.json) (2026-10-04; temporary signed App + isolated external LaunchAgent; production service unchanged).

- **Executed PASS:** `make fmt-check`, `go test ./...` (17 packages + 9 no-test), `go vet ./...`, `go build ./...`, `make build-daemon`, `go run ./cmd/store-smoke` (v2 + report/dedup/loss), `go test -race ./internal/hostipc ./internal/daemon ./internal/runtime`; `swift test` 35 IPC + 30 Computer = 65 tests zero failures, explicit `swift build -c release` and `build-app.sh` release build, signed App + payload strict/deep verification (Team `HXAV5ALQQG`), `bash -n`. Two pre-existing `AXBaselineDiagnostic` warnings remain; the reporter's implicit-strong-capture warning was removed with an explicit `[self]`.
- **Installer (RR7):** fresh install and update PASS at a real external path (`PPID 1`); an injected post-swap logs-path failure cleaned binary, plist and job PASS. **Not exercised:** existing-version rollback, bootstrap failure, crash-atomic multi-file install.
- **Trust precedence (R6/N6, RR11):** a signed App with hostile env identity overrides (`hostile.invalid`/`BADTEAM`) had them ignored while its real report was accepted and persisted — **resolved at runtime**.
- **Lifecycle and state:** EOF → host suspended, permissions `unknown`; App restart and daemon SIGKILL/launchd `KeepAlive` restart each produce a fresh UUID at `seq 1`; host journal contiguous (3 report UUIDs + disconnect/recovery); external daemon all three TCC preflights false across restarts.
- **Ingress:** an old client `1.0` hello is accepted at minor `0` host-only; major `2` is rejected `-32000`; local MCP initialize/list/health PASS as `local_mcp` (not Phase 1 E2E).
- **Cleanup:** the run-owned acceptance App/helper/scripts/db/logs/baseline repros were removed; the committed JSON retains the actual evidence; the production service/job was unchanged.
- **Limits (not exercised):** input, capture, permission requests, TCC-db mutation, lock/sleep/user switching, remote ChatGPT; the temporary App's passive Screen check was denied while AX/Input were granted (not a full allow-three reacceptance, no historical-F2 regression); no ComputerSession in the live smoke; no menu-bar visual inspection; `git diff --check` not run (final staging covers task files only).

Still open: Phase 1 injection-scope gate (RR10); host-monitor coverage (RR12); production `observe`/`act`.

Parent baseline note (2026-10-04, observation only): an isolated foreground daemon binary reproduced "notification ignored, socket retained", and the foreground guard reported `ax/input=true` as the **expected shell-context attribution** — not a production F2 failure.

## 7. Residual risk register

| ID | Risk | Direction | Owner |
| --- | --- | --- | --- |
| RR1 | Daemon projection lags App for one report interval | conservative (suspend) | Architecture |
| RR2 | In-flight agent action at crash instant cannot be undone | inherent | Architecture, documented |
| RR3 | Self marker is not cryptographic against same-user impersonation | documented | Architecture; §11.6 |
| RR4 | External binary path is user-writable | narrowed by TCC + peer identity/location | Architecture; §13.5 |
| RR5 | Widget-instance binding may degrade to token possession | narrow scopes, Phase 1-exit recheck | Phase 1 remote gate |
| RR6 | Compromised App process is trusted for `local_ui` | documented; stronger presence checks are optional later | Architecture; §13.2 |
| RR7 | Installer: existing-version rollback, bootstrap failure and crash-atomic multi-file install unproven | fresh/update/post-swap-failure cleanup observed PASS; remaining paths unproven | Parent |
| RR8 | `FAST_USER_SWITCH` live never executed on a single-user host | model path unit-proven; **not waived** | Environment |
| RR9 | Real ChatGPT/Tunnel and approval-widget E2E absent | mandatory remote gate | External credentials + human UI |
| RR10 | Production injector per-event scope revalidation unproven (Phase 0 fixtures and live AX reads only) | **closed for the exposed action surface (2026-10-04)**: a live per-event campaign through the real injector found and fixed a real off-display injection defect (RR10-D1, before/after live proof) and re-proved protected-surface, stale-frame and epoch disciplines live; keyboard-action validation remains unexposed by design ([evidence](../evidence/rr10-rr12-20261004.json)) | Phase 1 |
| RR11 | Environment identity override could supersede sealed signed App metadata for peer trust | **resolved at runtime** — hostile overrides ignored, real signed-App report accepted and persisted | Closed (R6/N6/N8) |
| RR12 | Public notifications do not establish a full screen-lock / screen-saver / fast-user-switch discriminator | **implemented, unit-proven and deployed (2026-10-04)**: production observer latches + reconciliation (fail toward locked), FUS stays conservative; the live lock/saver transition observation is the remaining human action ([evidence](../evidence/rr10-rr12-20261004.json)) | Phase 1 |
| RR13 | Binary rollback cannot downgrade a forward-only migrated store | documented; roll back with a store backup or forward-fix | Migration |
