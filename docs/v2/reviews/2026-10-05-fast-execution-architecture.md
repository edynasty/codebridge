# 2026-10-05 Fast Execution Architecture Proposal (revised 2026-10-06)

Status: **DRAFT / FOR REVIEW — revised 2026-10-06 by the principal architecture review. The 2026-10-05 Fast Execution Plane (an in-daemon decision model) is withdrawn; this document states the proposed design P20–P26. Architecture only: no implementation, no freeze, no change to F1–F19.**

Scope: how CodeBridge removes Main-Agent round trips from routine browser work and keeps a signed-in browser identity, judged against the [B15.5 latency audit](2026-10-05-b155-omp-session-latency-audit.md), the frozen register in [Architecture](../architecture.md) §19.1, the [execution model review](2026-10-04-execution-model-review.md) and the current code. Schema, tool names and the observation format remain for the next review. "Architecture §N" below refers to the architecture document.

## 1. Evidence

### 1.1 Where the B15.5 session spent its time

| Measured (B15.5) | Value |
| --- | --- |
| Wall time | 15.18 h |
| Human wait (sign-ins, approvals; user absent) | ≈495 min, ≈54% |
| Model wait | 173 min, 19%; mean turn 15.0 s, of which TTFT 14.9 s; context 152K → 352K |
| Browser mechanics | 653 actions, 17 min, mean 1.53 s, 1.9% |
| Model turns between consecutive browser actions | median 1.0 |
| Consecutive same-intent eval repeats | 206/219 |

What each lever can recover:

1. **Round trips, not reasoning depth, dominate model wait.** About 650 browser actions each paid ~15 s of TTFT, ≈2.7 h. Executing deterministic mechanics locally, one call per semantic step, leaves ~50–80 Main-Agent turns and recovers ≈2.4 h (B15.5 conclusions 3 and 6).
2. **The remainder is what a user watches.** After batching, ~50–80 semantic decisions at ~15 s TTFT still cost ~12.5–20 min — roughly half or more of the ≈29 min of model wait left (173 min − ≈2.4 h), and the latency visible during active automation *(derived)*. Their whole-wall share (≈1.4–2.2%) understates them, because ≈495 min of that denominator is human absence. A small-context model without thinking targets the latency of each decision, not their number (unbenchmarked); §3.1 delivers it through delegation, not through a model in the daemon.
3. **Human wait is the largest class.** ≈495 min — almost three times all model time — went to sign-ins and approvals while the user was away, partly burned in 29 polling cells (219 min). A durable signed-in identity removes repeat sign-ins, and notification plus cursor-based waiting replaces model-driven polling; a faster model shortens neither.
4. **Context isolation is real, but it is a property of delegation.** Keeping observations out of a 300K Main-Agent context lowers TTFT for later turns. Any delegate with its own context provides it — a harness subagent or a CodeBridge agent Run — not specifically a model inside the daemon.

### 1.2 Repository facts

- The browser capability is `browser_start` / `browser_navigate` (optional text excerpt) / `browser_status` / `browser_stop` over the CDP `Target`, `Page`, `Runtime` and `Browser` domains only (`internal/daemon/browserengine.go`, `internal/daemon/mcpbrowsertools.go`). It has no element actions; the B15.5 session drove a browser through arbitrary JavaScript cells instead.
- Every `browser_start` creates a fresh profile `<data>/browser/profiles/<bws_id>` (`browserbroker.go:103`, `browserengine.go:511-515`) and no production code deletes it: no sign-in survives a session, yet every session's cookies stay on disk.
- The gate is the approval verb `browser.browse` with an empty selector (`approvalservice.go:54`, `mcpbrowsertools.go:103`); browser Policy v2 selectors are deferred (roadmap Phase 1.5).
- `codebridged` contains no model client and no Secret/Keychain implementation.

## 2. Verdict

The 2026-10-05 draft diagnosed the problem correctly — Main-Agent round trips, code-owned validation, closed candidate sets — and then put a model inside the daemon to deliver a gain the architecture already delivers through delegated Runs. Its Fast Execution Plane (goal, optional plan, step and deadline limits, terminal states, loop guards, lifecycle events and a model provider inside the daemon) is an agent run in all but name, outside Run, ModelPolicy, BudgetPolicy, attenuation and cancellation. It would place a probabilistic actor, model credentials and third-party egress of signed-in page content in the single authority (F1), and CodeBridge-owned prompting where Architecture §14 assigns prompting to providers.

The design below keeps the draft's valid kernel as **properties of the browser capability** and adds nothing that is not a browser fact:

- decisions stay with the caller or a Run it delegates to, never with the daemon (P20);
- actions cite targets from an observation and are revalidated by code (P21, P22);
- a durable managed identity removes repeat sign-ins (P23);
- authentication is human-only, notified rather than polled, and never takes the foreground (P24, P25);
- profile credentials and page permission prompts never reach a model or a daemon TCC subject (P26).

## 3. Proposed design

### 3.1 P20 — No decision model inside `codebridged`; routine browser decisions are delegable

The daemon hosts no LLM; every browser action is decided by the caller or by a Run holding the browser grant. P20 does not require routine semantic steps to return to the Main Agent:

- **Standard `browser_executor` role.** A ModelPolicy role (Architecture §14) beside planner/coder/reviewer/operator, run as an ordinary AgentProvider Run through a provider harness — started by the caller with `agent_start` or as an `agent_internal` child — never inside the daemon.
- **Bounded by contract.** Its context is the parent's bounded browser subtask (instructions or a short plan, success condition, profile), the current observation and the browser tools — no Main-Agent transcript, repository context or long-term memory, and no planning beyond the subtask. Anything outside it — an unexpected page, an ambiguous choice, a judgment with business meaning, `auth_required` — ends the Run with its reason and the last observation, and the parent decides.
- **Inherited controls.** Grants attenuate to `browser.browse` on the profile the parent holds (no shell, files or Computer); BudgetPolicy ceilings are inherited and small by default; it is cancellable like any Run; its actions are journaled under its own Run, which records provider and model.
- **Model binding is configuration.** Default ModelPolicy binding: DeepSeek v4.1 Flash, thinking off — a shipped default the user can see and change, never hard-coded. The prompt and minimal tool profile belong to the provider (§14).
- **Availability.** Needs agent Runs (roadmap Phase 3) and ModelPolicy (Phase 4); until then callers get the same split from their own subagents.

This is the existing orchestration model applied to one role, not a plane: no daemon loop, no new outcome states, no new channel. The model that reads signed-in page content is the one ModelPolicy binds to this role, recorded per Run.

### 3.2 P21 — Target-cited actions

- `observe` returns a compact, bounded snapshot: URL, title, origin, open dialogs and the actionable targets (role, accessible name, value/state, short context), scopable by the caller to a container ref or a text/role query. Never raw HTML; no screenshot by default. Cross-origin frames appear as scopes carrying their origin.
- Each target carries a ref bound to that observation (document, node, recorded role and name). Actions name a ref. No caller supplies CSS/XPath selectors, coordinates or JavaScript: page-context script in a signed-in profile is equivalent to reading its cookies and tokens.
- Navigation and action results end with a fresh observation, so a separate `observe` is rarely needed.
- This refines B15.5's compound primitives (`ui_fill_and_submit(selector, …)`): observation-bound refs make the target set closed and freshness-checkable.
- Cost: the engine needs the CDP `Accessibility`, `DOM` and `Input` domains; the ER3 smoke gate grows with them.

### 3.3 P22 — Batches with per-action revalidation (F7 semantics)

A call may carry an ordered batch planned from one observation, exactly as Computer action batches cite one frame (F7, Architecture §11.5). Immediately before each action the daemon checks: same document; target present, enabled and visible; role and accessible name unchanged since the cited observation; origin unchanged and granted; Policy. The first failure, navigation, new dialog or tab, or origin change stops the remainder. Mechanics — scroll into view, focus, clear, type, select, settle — and bounded waits (text, target or URL appears, deadline-capped) are fused inside each action; nothing retries past its bound and nothing re-plans. The result reports each action's effect (navigated, dialog opened, value changed, no observable change), so a caller sees a no-op instead of repeating it.

The draft's "one semantic action per observation" is rejected as a rule: it costs one round trip per field on an ordinary form — the B15.5 pattern — while per-action revalidation already provides the staleness safety it was meant to buy.

### 3.4 P23 — Durable managed identity

- **BrowserProfile** is the F19 trust domain made durable: a daemon-owned, user-level managed profile. Metadata (id, label, created, last used) lives in the store; the Chromium user-data dir stays under the daemon data dir, `0700`. It never reads, imports or attaches to the user's daily browser (F19).
- **BrowserSession** is one headless engine on one profile; the existing `bws_` record gains a profile reference. Chromium's profile lock allows one live engine per profile; a second start on a busy profile fails closed.
- **Authorization is Policy, not ownership.** `browser.browse` names the profile as its selector; origin scoping belongs to browser Policy v2. A Project or Session uses a profile only through a grant, and a grant on one profile never transfers to another.
- **Lifecycle.** Creating and deleting a profile are explicit local actions; deletion removes the data dir. The per-session profile dirs are retired at cutover.

### 3.5 P24 — Human-only authentication and visible login

- Password inputs are human-only: observations never contain their values and a caller's fill into one is refused.
- When a flow needs a human sign-in — a refused password fill, or the caller declaring it — the BrowserSession enters `auth_required`: journaled, surfaced by the App as a notification, never as a window. Callers wait on the journal cursor (Architecture §10) instead of polling with model turns.
- Only a `local_ui` **Open Login** makes the daemon stop the headless engine and open the same profile headed at the current page. While it is open the session is in `login`: no caller observes or acts and no page content is returned. When the human closes the window, the daemon reopens the profile headless, the session returns to `active`, and the caller continues from a fresh observation. The human's close is the resume, as with F7's human-only resume.
- The App only requests; the daemon owns the profile, the engine and the headed instance (F1, F19).
- Sign-in requires presence at the Mac until Phase 2 takeover can reach the login window. Visible login is a human action, not an agent capability, so it has no execution channel (F18).
- When frozen, this replaces Architecture §5.8's deferred "escalate to INTERACTIVE for login", which cannot sign in a headless managed profile anyway.

~~~text
caller --act--> daemon: revalidate -> execute -> fresh observation
                  |
       password needed, or the caller declares sign-in
                  v
   BrowserSession auth_required --> journal + App notification (no window)
                  |   caller waits on the journal cursor
   human: Open Login in CodeBridge.app (local_ui)
                  v
   daemon stops the headless engine and opens the same profile headed
   (state login: no caller access; page permission prompts denied)
                  |   human signs in and closes the window
                  v
   daemon reopens the profile headless -> active -> caller re-observes
~~~

### 3.6 P25 — Background never takes the foreground

Background capabilities never create, raise or activate a window or change the frontmost app. The agent-driven browser is always headless; the only managed-browser window is the login window a human requested. Notifications are the only background-to-human signal. When frozen, this extends Architecture §20 invariant 15.

### 3.7 P26 — Credential and data boundary

- Profile cookies and storage never leave the daemon: no tool returns them; the journal never records them, typed values or page text; there is no import or export; no caller JavaScript (P21).
- A grant on a profile is a grant on everything that identity can reach. ER1 grows from "per-session profile" to "persistent signed-in identity"; its mitigations are the profile selector, the `ask` default, `remote_human` limited to `once`/`session` (Architecture §13.2), Client visibility and explicit deletion.
- Page permission prompts (camera, microphone, screen capture, …) are denied in every managed-profile browser, so no daemon child becomes a Computer-TCC subject (F2). The headed instance's TCC attribution and launch method are spike-verified before visible login ships.
- File chooser and downloads are refused in this version; `file:` stays refused (F19).
- CodeBridge stores no website passwords (deferred, §6).

### 3.8 Journal

Facts, not microsteps. `browser.session.*` gains the `auth_required`, `login` and back-to-`active` transitions; `browser.action` records one executed action (kind, cited observation, origin, outcome — never typed values or page text); `browser.profile.*` records profile creation and deletion. Capability events carry `channel = background`.

## 4. Consistency with frozen decisions

| Decision | Effect |
| --- | --- |
| F1 | Unchanged: profiles, engines, the headed login instance and all state stay in the daemon; the App only requests Open Login. The draft's App-side "visible-login launcher" is removed. |
| F2 | Holds only with P26's permission-prompt denial and the headed-instance TCC spike; a headed daemon child is new ground. |
| F5 / Architecture §7 | No shadow Run: the draft's ExecutionIntent with lifecycle events is deleted. BrowserSession (durable since schema v3) and BrowserProfile are not F5 entities yet — open (§8). |
| F7 / F8 | Browser batches adopt F7's cited-batch semantics; no script or workflow action; the draft's "Computer adapter later" is deleted. |
| F10 / Architecture §14 | Prompting stays with providers; a faster model is reached as an AgentProvider run under ModelPolicy, never as a CodeBridge-prompted loop. |
| F18 | Unchanged: no new channel; visible login is a human action. |
| F19 | Refined, not amended: the dedicated managed profile becomes durable and explicit; the agent-driven engine stays headless over the CDP pipe; `file:` refused; `ask` default. |
| Architecture §13.2 | Any future website-credential fill is `secret.read`, which `remote_human` can never grant. |

## 5. Withdrawn from the 2026-10-05 draft

| Draft element | Disposition | Reason |
| --- | --- | --- |
| Fast Execution Plane, Fast Executor | withdrawn | an agent run outside Run/ModelPolicy/BudgetPolicy inside the single authority; its latency gain is delivered by the `browser_executor` role (§3.1) |
| `FastDecisionProvider`; default DeepSeek v4.1 Flash, thinking OFF | moved to configuration | the model survives as the default ModelPolicy binding of the `browser_executor` role (§3.1), visible and changeable per Run; it never runs in the daemon |
| `ExecutionIntent` (goal, plan, inputs, constraints, max steps) | deleted | needed only by the in-daemon loop; origin limits belong in Policy selectors, not in a caller-supplied intent |
| WHAT / WHICH / MAY; `DONE` / `BLOCKED` / `NEEDS_REASONING` / `NEEDS_HUMAN` / `AUTHENTICATION_REQUIRED` | deleted | collapses into the existing split (caller decides, Policy authorizes, Runtime validates and executes) plus `auth_required` and `approval_required` |
| Observation Adapter, Execution Guard, Capability Executor as components | deleted | they are the browser broker's observe, validate and execute functions |
| Loop guards (oscillation, repeated WAIT, inert-target withdrawal, …) | deleted | no loop in the daemon; per-action effects let any caller detect a no-op |
| Code-owned detection of payment, irreversible deletion, consent | rejected as a safety claim | not decidable by code on arbitrary pages; the boundary is the profile/origin grant and the human approver |
| One semantic action per observation | replaced by P22 | §3.3 |
| Project-bound profile ownership | replaced by P23 | authorization belongs to Policy selectors; the default cardinality stays open (§8) |
| Keychain secure fill of website credentials | deferred | §6 |
| `fast_execution.*`, `fast_action.*`, `credential.used`, debug trace | deleted | §3.8 |
| `browser_execute(intent)` | deleted | it is the plane's entry point |
| "Interactive Computer should not raise windows" | removed | Computer is out of scope; F7 is unchanged |

Jev/Laya-style systems contributed ideas that survive as browser-capability rules (closed candidate set, typed actions, code-owned validation). CodeBridge takes no dependency on them, on Stagehand, or on a workflow DSL.

## 6. Deferred, with triggers

| Item | Trigger and fixed constraints |
| --- | --- |
| In-daemon decision model | A B15.5-shaped benchmark on the shipped P21–P22 contract shows Main-Agent waits on routine browser steps still dominate model time, **and** the `browser_executor` role (§3.1) cannot meet the target. It is then designed as an AgentProvider run under Architecture §14, not as a plane. |
| CodeBridge-managed website credentials (Keychain secure fill) | Measured sites whose sessions expire faster than a human can reasonably sign in again. Fixed now: `secret.read` with secret id and exact origin; never grantable by `remote_human`; injected at the final boundary; models see metadata only. |
| Visual (screenshot + coordinate) actions inside the managed browser | A required site exposes no usable accessibility targets (canvas applications). Frame-cited like F7; CDP input into the page, never OS input. |
| File upload and download | A concrete task needs it. Upload is `filesystem.read` on an exact path; downloads become artifacts only explicitly. |

## 7. Freeze gate

P20's no-model rule follows from existing rules (F1, Architecture §14) and needs no new evidence. Its `browser_executor` role and default binding, and P21–P26, freeze only after:

1. a B15.5-shaped benchmark on the implemented contract — Main-Agent turns per logical browser step, browser actions per Main-Agent turn, observation tokens, stale-stop rate, wrong-target actions, sign-ins repeated across sessions or lost at the headed → headless switch (ER2), human-wait events — reaching ~50–80 Main-Agent turns where B15.5 needed ~650, and no repeated sign-in while a profile stays signed in; run with and without the `browser_executor` role (per-decision latency, wrong-target actions, returns to the parent);
2. a spike proving the headed instance's TCC attribution and the denial of page permission prompts (F2);
3. live negative paths: stale ref, origin change mid-batch, refused password fill, action during `login`, second engine on a busy profile, no window raised by background work.

## 8. Open decisions

1. Profile cardinality: one default user-level profile plus explicit named profiles (recommended), or one profile per Project (isolation versus repeated sign-in).
2. Browser Policy v2 selector granularity: profile only, or profile plus origin/site; whether a redirect to an ungranted origin asks again or stops.
3. Observation budget and scoping API; frame and shadow-DOM representation.
4. The first action set and batch bounds (length, deadline).
5. Headed-instance launch method (daemon child or LaunchServices), settled by the §7 spike.
6. Whether BrowserSession and BrowserProfile join the F5 entity list.
7. Objective signals beyond a refused password fill that raise `auth_required` (WebAuthn request, known CAPTCHA frames).
8. `browser_executor` defaults: budget ceilings, and whether its model binding is active on install or confirmed at first use (signed-in page content goes to that provider).

## 9. Out of scope this round

No implementation, store migration, MCP surface change, Tunnel or remote-E2E change, Computer/TCC/HUMAN_HOLD change, Jev/Laya/Stagehand dependency, or push.
