# 2026-10-04 Execution Model Review / 执行模型评审

Status: **review completed; decisions recorded as F18/F19 and in [Architecture](../architecture.md) §5.8; implementation foundation landed in the same change set (see §6).**

Reviewer: principal product/system architect, operating as an adversarial challenge to the supplied product hypotheses before implementation.

Scope: the product question "should CodeBridge evolve from a foreground Computer-Use model toward background-first + interactive-when-needed with automatic escalation", the background-browser model, native Client UI scope, installer lifecycle and statistics — judged against the current code (`b1891cb`), the frozen Phase 0/1 guarantees and the existing V2 documents, not against the hypotheses' own framing.

Method: reconstruct the current system, state each hypothesis, attack it, choose, then record the smallest implementation that makes the decision concrete. No claim below marks code as existing unless it landed in this change set.

## 1. Current system, reconstructed

- `codebridged` (external launchd LaunchAgent) is the authority: MCP ingress over a Unix socket, durable store (`runtime.db`, schema v2), Computer broker, Host IPC server, TCC guard.
- `CodeBridge.app` is the native host adapter: Computer engine (SCK/AX/CGEvent/InputArbiter), the only Computer-TCC-privileged process, and the sole `computer.state` reporter.
- Interactive execution already exists end to end (Phase 1 LOCAL engine): `computer_start/observe/action/status/stop` through policy gate → durable ComputerSession → Host IPC → App engine, fail-closed on every negative path.
- Background execution already exists **as capabilities without a name**: `host.native_host_smoke` runs fixed argv on the real host from the daemon; the runtime store, journal and policy model are daemon-wide, not computer-wide. Phase 3 will add AgentProviders (harness subprocesses), which are background by construction.
- There is **no** execution-environment/channel/mode concept anywhere in `internal/` or the store schema (verified by inventory). The closest axes are CallerClass, RunKind, Run autonomy, ControllerChannel and the host environment enum.

## 2. Hypotheses and verdicts

| Hypothesis | Verdict | Core reason |
| --- | --- | --- |
| H1: evolve to "background-first + interactive when necessary + automatic escalation" | **REVISED** — direction right, mechanism wrong | The product need is real (long-running agents must not occupy the visible desktop), but it is not achieved by a mode, a router or a second runtime; it is achieved by capability channels + the existing policy gate |
| H2: AUTO is a first-class mode | **REJECTED** | See §3.1 |
| H3: BACKGROUND and INTERACTIVE are modes/environments the user selects | **REJECTED as modes; ACCEPTED as a derived property of capabilities** | See §3.2 |
| H4: a background browser is needed | **ACCEPTED** with a specific trust model | See §4 |
| H5: the product needs installer/first-run, native Client UI, runtime visibility, statistics | **PARTIALLY ACCEPTED** — visibility and lifecycle design yes; dashboard breadth no | See §5, §7 |
| H6: one Run/Session/Policy/Journal across channels | **CONFIRMED** | Already structurally true; the foundation must not fork it |

## 3. The execution model

### 3.1 AUTO is not a mode — escalation is the existing policy gate

An AUTO mode would be a hidden router deciding where work executes. That creates:

- **nondeterminism users cannot audit** — the same request executes on different channels depending on hidden state (human activity, capability availability);
- **a second decision authority** competing with Policy;
- **a seizure path** — automatic background→interactive escalation means the agent can take the visible desktop with no gate, which is precisely the "fighting the user" failure the preemption model exists to prevent.

The correct mechanism already exists: **the channel is a property of the capability, and the gate is the existing Policy**. `computer.*` is the only interactive capability family; acquiring it is `computer_start`, which already fails closed to `approval_required` under the default `ask` policy. "Automatic escalation" therefore happens **at the agent's own tool choice**, visible in the journal, gated by Policy, and preemptible by the human — with no router component at all. Background-first is likewise not a mode: it is the default shape of the tool surface (background capabilities exist and are cheap to call; the desktop is expensive and gated).

Decision (F18): **two execution channels — `background` and `interactive` — defined as properties of capabilities, recorded per journal event; no AUTO mode, no routing component, no per-run channel state.** A Run may use both channels concurrently (e.g. a browser session and a ComputerSession); Run identity, Session, Policy, Journal, artifacts and recovery are channel-agnostic.

### 3.2 Definitions

- **BACKGROUND** — capabilities that execute inside the daemon's own process domain (children it spawns) with no Computer-TCC privileges, no InputArbiter, no visible desktop occupation: host shell (smoke today, general shell with Phase 3 file/policy work), the managed background browser (this change set), agent harnesses (Phase 3).
- **INTERACTIVE** — the existing Phase 1 LOCAL Computer engine: real desktop through CodeBridge.app, frame-cited actions, controller epochs, preemption, HUMAN_HOLD. **Unchanged.**

### 3.3 Transitions and coexistence rules

- **background → interactive** = `computer_start`: policy `ask` by default (approval_required, fail closed), explicit local opt-in `allow`, visible in the menu bar once the Client surface lands, preemptible at any instant. Escalation is never silent.
- **interactive → background** = `computer_stop`, or any existing automatic suspension (lock, sleep, display change, IPC loss, human preemption). De-escalation is always automatic and never requires approval: giving the desktop back is safe.
- **HUMAN_HOLD scope**: the ComputerSession (the desktop lease), never the Run. A human preempt pauses desktop control and requires human resume; background work in the same Run continues. This is already the implemented behavior and is now a stated rule.
- **Desktop ownership** remains exactly the existing truth: the durable ComputerSession projection + the App arbiter, reconciled by `computer.state`. No new ownership concept is introduced.
- **Concurrency**: no cross-channel exclusivity. One browser session and one ComputerSession may be open for the same Run; each streams its own journal stream.

### 3.4 What this rejects

- a `BackgroundAgentRuntime` / `InteractiveAgentRuntime` pair (duplicated lifecycle, policy, history — rejected);
- an `ExecutionChannel` router abstraction with per-run mode state (the only channel vocabulary kept is a two-value enum on events and tool metadata);
- user-facing mode selectors (users select capabilities and policies, not runtimes);
- app-specific routing tables (capability→channel is declarative and total: everything not `computer.*` is background).

## 4. Background browser

Requirement: browser work without occupying or inheriting the user's foreground browser.

| Option | Verdict | Reason |
| --- | --- | --- |
| Attach to the user's running Chrome (CDP) | **REJECTED** | The agent-controlled context would hold the user's authenticated sessions — a credential-exfiltration surface with no consent boundary. Attaching to the user profile is a security boundary, not a convenience detail |
| Import/copy user profile cookies into the managed profile | **REJECTED** | Same leak, one step removed; also fragile (encryption is keychain-bound) |
| Browser extension in the user's browser | **REJECTED (deferred)** | A second trust surface inside the user's daily browser; no current requirement pays for it |
| Playwright-style dependency tree | **REJECTED** | Large install/update footprint for capabilities (navigate, read) achievable over raw CDP |
| **Managed Chromium/Chrome, dedicated profile, CDP over `--remote-debugging-pipe`** | **ACCEPTED** | Daemon-spawned child, headless, profile under the daemon data dir; pipe EOF on daemon death makes Chrome exit (no orphans); no new network listeners (pipe, not port); CDP surface kept minimal |

Decision (F19): the background browser is a **daemon-internal engine**, not a cross-process provider: no Host IPC, no new TCC surface (headless Chromium needs no Screen/AX/Input), no capability negotiation. The trust model:

- the managed profile is a **distinct trust domain**: it accumulates its own logins; it must never read, import or attach to the user's daily-browser state;
- navigating is network egress + content read; the policy gate follows the computer pattern (`ask` default fail-closed, `allow` explicit local opt-in) until Policy v2 lands;
- URL schemes allowed: `http`, `https`, `about`, `data`. `file:` is refused by default (it would be a filesystem-read bypass);
- human login (SSO/MFA) in the managed profile is a **deferred** capability (visible login window of the same profile); escalation to INTERACTIVE for login is the workaround and is policy-gated like any desktop use;
- downloads, uploads, clipboard, file chooser, anti-bot/fingerprint hardening: **deferred**, documented costs.

## 5. Native Client (CodeBridge.app) scope

The App keeps its security/runtime responsibilities and becomes the **observer/control surface**, never an authority:

- Answer, from real data: is the daemon reachable/healthy; is the host reporting; what is running (runs, channels); who controls the desktop; is any session on HUMAN_HOLD; are permissions/guard safe (including the daemon-TCC SECURITY CONFLICT state); what recently happened.
- Control already specified: emergency stop, approvals (later), daemon install/uninstall.
- **Rejected**: a dashboard for its own sake, provider/token/cost accounting surfaces (Phase 3 provider-supplied), and any Client-side run state (the store is the only authority; the App pulls `host.health` / `runtime.health`).

Foundation landed now: `runtime.health` extended with channel-aware summaries (nonterminal ComputerSessions with controller/hold, browser sessions, guard state, host reporting) and a menu-bar "Runtime status" item that renders it.

## 6. Installer / product lifecycle

Design (documented here; code beyond the existing `DaemonInstaller` is deliberately deferred):

- **Install**: drag-in App → `DaemonInstaller` verifies + atomically installs the signed external payload → launchd owns it. No TCC is automated or bypassed, ever.
- **First run**: guided permissions — the App explains and prompts the three grants it needs (Screen Recording, Accessibility, Input Monitoring) through the real macOS prompts; the daemon's `DAEMON_COMPUTER_TCC_MUST_BE_NONE` guard is presented as the intended state, not a defect.
- **Upgrade**: one product version; daemon payload replaced same-identity; store migrations forward-only with backup; app/daemon mismatch fails closed per capability.
- **Repair**: re-run install (idempotent) + `ctl health` diagnostics; the guard turns an accidentally granted daemon Computer permission into a fail-closed **SECURITY CONFLICT** with remediation text (already implemented).
- **Uninstall**: existing external-daemon uninstall + quit; store left in place by default (user data).
- Deferred: auto-update transport, store rollback (RR13 stands).

## 7. Statistics

- **Durable**: the journal (with `channel` per event) and entity tables. Nothing else.
- **Derived**: counts (runs, actions per channel, computer time via session intervals, preemptions via controller-change events) computed by SQL from the journal on demand for `runtime.health`/UI.
- **Ephemeral**: none in the core.
- **Rejected**: a metrics pipeline, provider-specific token/cost accounting in core (Phase 3 may attach provider-supplied usage metadata to Run records).

## 8. Self-attack register

- *"Second browser automation product?"* — No: the browser is one capability family behind the same Bridge kernel, Policy gate, journal and error model as computer tools; its engine is daemon-internal with a minimal CDP surface.
- *"Background duplicates agent/tool infrastructure?"* — No: there is one implementation (daemon-side); V1 client-side tools are the legacy surface, untouched.
- *"Nondeterministic routing?"* — Eliminated by rejecting AUTO (§3.1).
- *"Mode switching loses Run state?"* — There is no mode switching; per-event channel annotation cannot lose state.
- *"Escalation seizes the screen?"* — Escalation is policy-gated, visible and preemptible; never silent.
- *"Auth leaks into agent contexts?"* — User-browser attachment and cookie import are rejected; the managed profile is a separate trust domain.
- *"ExecutionChannel as unnecessary abstraction?"* — Kept as a two-value enum on events/tool metadata for journal truth, statistics and UI; rejected as a runtime component.
- *"Client UI becomes an authority?"* — It pulls read-only health over Host IPC; the store stays the single authority.
- *"Statistics contaminating runtime?"* — One nullable column on events; counts derived on demand.
- *"Installer complexity?"* — Deferred to design; the frozen guard/installer behavior is unchanged.
- *"Rare desktop contention solved at excessive complexity?"* — The solution removes complexity (no router, no modes) and adds one capability family plus one column.
- *"Explicit desktop lease?"* — Already exists: an active ComputerSession with `controller=agent` IS the lease; documented as such, not re-implemented.
- *"Can the product work without AUTO?"* — Yes; that is the design.

## 9. Implementation landing in this change set

1. Store schema **v3**: `events.channel`, `browser_sessions` table; forward-only migration.
2. `ExecutionChannel` on journal events; computer session events annotated `interactive`; browser events `background`.
3. Background browser: CDP-pipe engine + broker (policy gate, durable records, startup recovery, shutdown) + `browser_start/navigate/status/stop` MCP tools.
4. `runtime.health` channel-aware summaries; App menu-bar runtime status.
5. Tests: store migration/round-trip, broker flows with a fake engine, policy fail-closed, tool registration, wire tests.

Deferred: Policy v2 verbs for browser (gate is the computer-style flag until then), managed-profile human login, downloads/uploads/clipboard, preview (Phase 2), agent providers (Phase 3), token/cost metadata, installer auto-update.

## 10. Residual risks

| ID | Risk | Direction |
| --- | --- | --- |
| ER1 | The managed profile accumulates logins the agent can use; a granted `browser.start` is a stored-credential surface | documented; profile is per-session-dir under daemon control; no import path exists |
| ER2 | Headless Chrome anti-bot/fingerprint detection limits some sites | accepted cost; escalation to INTERACTIVE is the fallback |
| ER3 | Chrome binary updates may change CDP pipe behavior | minimal CDP surface (Target/Page/Runtime); smoke-gated |
| ER4 | `data:` URLs allow page-content injection into observations | harmless (no local read); `file:` remains refused |
