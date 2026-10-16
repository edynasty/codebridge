# 2026-10-05 Fast Execution Architecture Proposal (revised 2026-10-06)

Status: **DRAFT / FOR REVIEW — revised 2026-10-06 by the principal architecture review. The 2026-10-05 Fast Execution Plane (an in-daemon decision model) is withdrawn; this document states the proposed design P20–P27. Architecture only: no implementation, no freeze, no change to F1–F19.**

2026-10-16 status correction: the browser delegate now has source and partial acceptance evidence. The [P20-R architecture decision proposal](2026-10-16-p20-architecture-decision.md) supersedes this document's next-phase recommendations for P20 only (generic role table, default model, inherited budget). It remains a proposal, not implementation authorization; frozen P21–P27 contracts are unchanged. Historical benchmark and gate statements below are retained as historical evidence.

Scope: browser capability authority and delegated decision ownership, grounded in the [B15.5 latency audit](2026-10-05-b155-omp-session-latency-audit.md), frozen register [Architecture](../architecture.md) §19.1, [execution model review](2026-10-04-execution-model-review.md) and current code. Schemas, tool contracts, observation format and migration are now specified by the detailed design linked below. "Architecture §N" refers to the architecture document.

Implementation detail: [2026-10-06 browser contract](2026-10-06-browser-contract-detailed-design.md). It defines the first Phase 1.6 slice and takes precedence over DRAFT claims corrected by the real CDP spike: BrowserSite is CodeBridge's own scheme/PSL-host/port authorization grouping, not cookie scope; caller-content isolation is guaranteed, not universal no-egress or old-page preservation. P20–P27 remain DRAFT.

## 1. Evidence

### 1.1 Where the B15.5 session spent its time

| Measured (B15.5) | Value |
| --- | --- |
| Wall time | 15.18 h |
| Human wait | not isolated; the historical ≈495 min residual includes unassigned gaps |
| Model wait | 173 min, 19%; mean turn 15.0 s, of which TTFT 14.9 s; context 152K → 352K |
| Browser calls | 219 browser-driving eval calls; 3,057 internal status events; the original 653/1.53 s bucket included non-browser tools |
| Model turns between consecutive browser actions | median 1.0 |
| Consecutive same-intent eval repeats | 206/219 |

What each lever can recover:

1. **Round-trip reduction remains the hypothesis, not a measured saving.** The corrected B15.5 baseline has 219 browser-driving caller calls. The 50–80 semantic-turn target is unvalidated; the previous 650-action/2.4 h recovery calculation is withdrawn.
2. **Decision latency matters independently.** A bounded delegate can reduce context/prefill costs without moving a model into the daemon. A20 measures this separately from browser execution and does not attribute all session model time to browser work.
3. **Human wait is not browser execution.** Login and approval interruptions remain explicit events. Historical residual gaps are not precise human-wait durations; persistent identity and cursor-based waiting cannot be credited with an invented time saving.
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
- explicit managed identities remove repeat sign-ins, and Policy scopes each one per site (P23);
- authentication is human-only, notified rather than polled, and never takes the foreground (P24, P25);
- profile credentials and page permission prompts never reach a model or a daemon TCC subject (P26);
- reusable website passwords live in the existing Keychain-backed Secret service and are filled by the daemon only into their exact origin (P27).

## 3. Proposed design

### 3.1 P20 — No decision model inside `codebridged`; routine browser decisions are delegable

The daemon hosts no LLM; every browser action is decided by the caller or by a Run holding the browser grant. P20 does not require routine semantic steps to return to the Main Agent:

- **Standard `browser_executor` role.** A ModelPolicy role (Architecture §14) beside planner/coder/reviewer/operator, run as an ordinary AgentProvider Run through a provider harness — started by the caller with `agent_start` or as an `agent_internal` child — never inside the daemon.
- **Bounded by contract.** Its context is the parent's bounded browser subtask (instructions or a short plan, success condition, profile), the current observation and the browser tools — no Main-Agent transcript, repository context or long-term memory, and no planning beyond the subtask. Anything outside it — an unexpected page, an ambiguous choice, a judgment with business meaning, `auth_required` — ends the Run with its reason and the last observation, and the parent decides.
- **Inherited controls.** Grants attenuate to the (profile, site) `browser.browse` grants and P27 credential grants the parent names (no shell, files or Computer); a wall-clock ceiling applies from the start, token and cost ceilings once BudgetPolicy lands; it is cancellable like any Run; its actions are journaled under its own Run, which records provider and model.
- **Model binding is configuration.** Default ModelPolicy binding: DeepSeek v4.1 Flash, thinking off — a shipped default the user can see and change, never hard-coded. The prompt and minimal tool profile belong to the provider (§14).
- **Availability.** A Phase 3 slice: it needs the Phase 3 run core, the `agent_internal` callback, the ModelPolicy role table and a role grant ceiling at Run start — not Phase 2, and not the Phase 4 run tree or orchestrator. Until then callers get the same split from their own subagents; the Phase 1.6 benchmark uses one to measure the executor's latency early.

This is the existing orchestration model applied to one role, not a plane: no daemon loop, no new outcome states, no new channel. The model that reads signed-in page content is the one ModelPolicy binds to this role, recorded per Run.

### 3.2 P21 — Target-cited actions

- `observe` returns a bounded snapshot: canonical origin-only URL display, title, origin, dialogs and actionable target role/name/state/context, scopable to a container ref or literal text/role query. No raw HTML, default screenshot or input value. Granted frames have origin-labelled scopes; ungranted frames have opaque site-labelled scopes. Concrete bounds and capture isolation are in detailed design §4.
- Each target carries a ref bound to that observation (document, node, recorded role and name). Actions name a ref. No caller supplies CSS/XPath selectors, coordinates or JavaScript: page-context script in a signed-in profile is equivalent to reading its cookies and tokens.
- Navigation and action results include a fresh observation only when state and output Policy allow it; otherwise they explicitly report observation_unavailable. A separate `observe` is rarely needed.
- This refines B15.5's compound primitives (`ui_fill_and_submit(selector, …)`): observation-bound refs make the target set closed and freshness-checkable.
- Cost: the engine needs the CDP `Accessibility`, `DOM` and `Input` domains; the ER3 smoke gate grows with them.

### 3.3 P22 — Batches with per-action revalidation (F7 semantics)

A call may carry an ordered batch planned from one observation, exactly as Computer action batches cite one frame (F7, Architecture §11.5). Immediately before each action the daemon checks: same document; target present, enabled and visible; role and accessible name unchanged since the cited observation; origin unchanged and granted; Policy. The first failure, navigation, new dialog or tab, or origin change stops the remainder. Mechanics — scroll into view, focus, clear, type, select, settle — and bounded waits (text, target or URL appears, deadline-capped) are fused inside each action; nothing retries past its bound and nothing re-plans. The result reports each action's effect (navigated, dialog opened, value changed, no observable change), so a caller sees a no-op instead of repeating it.

The draft's "one semantic action per observation" is rejected as a rule: it costs one round trip per field on an ordinary form — the B15.5 pattern — while per-action revalidation already provides the staleness safety it was meant to buy.

### 3.4 P23 — Managed identities and site-scoped authority

- **Ephemeral by default.** `browser_start` without a profile gets a fresh profile that is deleted when the session ends and at startup recovery. It carries no identity across sessions and replaces today's never-deleted per-session dirs.
- **Named persistent profiles are the only durable identities.** User-level, daemon-owned profiles ("work", "personal", "client-x") are created and deleted only by a local action in CodeBridge.app; deletion removes the data dir. None exists implicitly and none belongs to a Project, so one identity serves several projects without signing in again, and a user who wants isolation creates a profile for it. Metadata (id, label, created, last used) lives in the store; the Chromium user-data dir stays under the daemon data dir, `0700`. A profile never reads, imports or attaches to the user's daily browser (F19).
- **BrowserSession** is one headless engine on one profile; the existing `bws_` record gains a profile reference. Chromium's profile lock allows one live engine per profile; a second start on a busy profile fails closed.
- **Authority is a (profile, BrowserSite) grant.** BrowserSite v1 is CodeBridge's own grouping: scheme + pinned PSL registrable domain (including PRIVATE rules; exact canonical host for IP/localhost/unregistrable names) + effective port. It is not cookie scope; a grant covers the grouped subdomains at that scheme/port. Grants use existing scopes; projects get a named identity only for granted sites. Only ephemeral profiles may take an explicitly approved wildcard. Detailed normalization, start-only authority and once consumption are in the detailed design §2.
- **Request interception plus caller-output isolation.** Instrumented HTTP(S) Document requests, each redirect hop and attached popup are checked through request-stage Fetch and paused recursive Target attachment. Ungranted requests fail before continue and produce approval_required; all ungranted/unknown document content is withheld independently at the output gate. Cancellation can replace the old document with an error page. Non-network commits and browser/background egress are not universally preventable by CDP; no rollback, no auto-replay, no OAuth transit exemption. See detailed design §3 and its real-pipe evidence.
- **Other sites stay out of caller observations.** Ungranted frames are opaque site-labelled scopes and refuse actions. Third-party-cookie denial is defense in depth, not proof that authorized page scripts cannot exercise or exfiltrate identity/data on other sites; browser.browse is not a network sandbox.

### 3.5 P24 — Human-only authentication and visible login

- Password inputs are closed to callers: observations never contain their values and a caller's typed fill into one is refused; only P27 secure fill writes them. The daemon never reads a password value, in the headless session or the login window.
- When a flow needs a human sign-in — a refused password fill, or the caller declaring it — the BrowserSession enters `auth_required`: journaled, surfaced by the App as a notification, never as a window. Callers wait on the journal cursor (Architecture §10) instead of polling with model turns.
- Only a `local_ui` **Open Login** stops the headless engine and opens the same profile headed. During `login` no caller observes/acts/navigates; the human may visit identity providers freely. Graceful human window close is the resume signal, not authentication proof: reap headed, pass through `starting`, reopen headless at blank with fresh gates/epoch, then policy-check any memory-only resume location before output. An ungranted final site stays withheld. Force quit or failed reopen fails the session; restart never opens a window automatically.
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
- A (profile, site) grant is a grant on that site's signed-in identity. ER1 grows from "per-session profile" to "persistent signed-in identity" for named profiles only; its mitigations are site-scoped grants, no wildcard on persistent profiles, third-party cookie blocking, the `ask` default, `remote_human` limited to `once`/`session` (Architecture §13.2), Client visibility and explicit deletion.
- Page permission prompts (camera, microphone, screen capture, …) are denied in every managed-profile browser, so no daemon child becomes a Computer-TCC subject (F2). The headed instance's TCC attribution and launch method are spike-verified before visible login ships.
- File chooser and downloads are refused in this version; `file:` stays refused (F19).
- Website passwords exist only as P27 vault entries; the daemon never reads one out of a page.

### 3.8 P27 — Credential vault and secure fill

Persistent profiles keep sessions, not reusable credentials. Website credentials belong to the existing Secret service (Architecture §4, §13.5: Keychain, store references only), with the browser broker as their only sink.

- **Entry.** A website credential is a Secret entry: username and password bound to one exact origin (`https`, host, port), plus a label. It is created, edited and deleted only by explicit local entry in CodeBridge.app. Nothing is captured from pages: the daemon never reads password values, so a human sign-in is never saved silently.
- **Keychain.** The daemon owns the items, their access is restricted to the signed `codebridged`, and there is no export and no copy in `runtime.db`.
- **What models see.** Credential id, label and origin — never the username or password. A caller (Main Agent or `browser_executor`) can only name a credential id in a `secure_fill` action against observed username and password refs.
- **Authority.** `secret.read` with the credential id as selector, grantable only through `local_ui` (never `remote_human`, Architecture §13.2) — normally at entry, with project scope — plus the session's (profile, site) browse grant.
- **Injection at the final boundary.** Immediately before writing, on top of P22 revalidation, the daemon requires the top-level document and the target frame to be exactly on the credential's origin over `https`, and the targets to be a password input and its username input in the same form. Any mismatch — lookalike or `http` origin, cross-origin frame, a redirect since the cited observation — refuses with nothing written. Only then does the daemon read the item from Keychain and write it into the page over CDP.
- **Never directly echoed.** Filled field values and Secret material never appear in observations, the journal or MCP results. All input values are suppressed and known-secret exact strings are filtered from page-derived output. The authorized origin necessarily receives the secret and can encode/reflect/exfiltrate it: no information-flow guarantee against that origin; details and partial-write semantics are in the detailed design §7.

Rejected: model-visible passwords; capturing what a human types; Chromium's built-in password manager (opaque to Policy and the journal, no per-use grant, unreliable under headless automation); site-level fill matching (navigation authority is per site, but fill is the phishing-sensitive point and stays exact-origin). Residual risk: once filled, the page and its scripts hold the password, as with any password manager; exact origin plus `https` confine that to the intended site.

### 3.9 Journal

Facts, not microsteps. `browser.session.*` gains the `auth_required`, `login` and back-to-`active` transitions; `browser.action` records one executed action (kind, cited observation, origin, outcome — never typed values or page text), a secure fill recording only the credential id and origin; a navigation blocked at an ungranted site is recorded with its approval request; `browser.profile.*` records profile creation and deletion. Capability events carry `channel = background`.

## 4. Consistency with frozen decisions

| Decision | Effect |
| --- | --- |
| F1 | Unchanged: profiles, engines, the headed login instance and all state stay in the daemon; the App only requests Open Login. The draft's App-side "visible-login launcher" is removed. |
| F2 | Holds only with P26's permission-prompt denial and the headed-instance TCC spike; a headed daemon child is new ground. |
| F5 / Architecture §7 | No shadow Run: the draft's ExecutionIntent with lifecycle events is deleted. BrowserSession (durable since schema v3) and BrowserProfile are not F5 entities yet — open (§8). |
| F7 / F8 | Browser batches adopt F7's cited-batch semantics; no script or workflow action; the draft's "Computer adapter later" is deleted. |
| F10 / Architecture §14 | Prompting stays with providers; a faster model is reached as an AgentProvider run under ModelPolicy, never as a CodeBridge-prompted loop. |
| F18 | Unchanged: no new channel; visible login is a human action. |
| F19 | Refined, not amended: the dedicated managed profile stays per session by default (now deleted at close) and becomes durable only as an explicit named identity; the agent-driven engine stays headless over the CDP pipe; `file:` refused; `ask` default. |
| Architecture §13.2 | Secure fill (P27) is `secret.read`, which `remote_human` can never grant. |
| Architecture §13.5 | Refined, not amended: website credentials are Secret entries in Keychain with store references; their only sink is the browser broker's secure fill on the bound origin. |

## 5. Withdrawn from the 2026-10-05 draft

| Draft element | Disposition | Reason |
| --- | --- | --- |
| Fast Execution Plane, Fast Executor | withdrawn | an agent run outside Run/ModelPolicy/BudgetPolicy inside the single authority; its latency gain is delivered by the `browser_executor` role (§3.1) |
| `FastDecisionProvider`; default DeepSeek v4.1 Flash, thinking OFF | moved to configuration | the model survives as the default ModelPolicy binding of the `browser_executor` role (§3.1), visible and changeable per Run; it never runs in the daemon |
| `ExecutionIntent` (goal, plan, inputs, constraints, max steps) | deleted | needed only by the in-daemon loop; origin limits belong in Policy selectors, not in a caller-supplied intent |
| WHAT / WHICH / MAY; `DONE` / `BLOCKED` / `NEEDS_REASONING` / `NEEDS_HUMAN` / `AUTHENTICATION_REQUIRED` | deleted | collapses into the existing split (caller decides, Policy authorizes, Runtime validates and executes) plus `auth_required` and `approval_required` |
| Observation Adapter, Execution Guard, Capability Executor as components | deleted | they are the browser broker's observe, validate and execute functions |
| Loop guards (oscillation, repeated WAIT, inert-target withdrawal, …) | deleted | no loop in the daemon; per-action effects let any caller detect a no-op |
| Code-owned detection of payment, irreversible deletion, consent | rejected as a safety claim | not decidable by code on arbitrary pages; the boundary is the (profile, site) grant and the human approver |
| One semantic action per observation | replaced by P22 | §3.3 |
| Project-bound profile ownership | replaced by P23 | identities are ephemeral or user-level named profiles; authority is a (profile, site) grant (§3.4) |
| Keychain secure fill of website credentials | kept as P27 | without the Fast Executor: exact-origin fill by the daemon from the Secret service (§3.8) |
| `fast_execution.*`, `fast_action.*`, `credential.used`, debug trace | deleted | §3.9 |
| `browser_execute(intent)` | deleted | it is the plane's entry point |
| "Interactive Computer should not raise windows" | removed | Computer is out of scope; F7 is unchanged |

Jev/Laya-style systems contributed ideas that survive as browser-capability rules (closed candidate set, typed actions, code-owned validation). CodeBridge takes no dependency on them, on Stagehand, or on a workflow DSL.

## 6. Deferred, with triggers

| Item | Trigger and fixed constraints |
| --- | --- |
| In-daemon decision model | A B15.5-shaped benchmark on the shipped P21–P22 contract shows Main-Agent waits on routine browser steps still dominate model time, **and** the `browser_executor` role (§3.1) cannot meet the target. It is then designed as an AgentProvider run under Architecture §14, not as a plane. |
| Vault entry from the login window; one-time codes and passkeys | Entry friction measured as a real cost. Saving a human sign-in needs explicit per-save consent and is the only path on which the daemon would read a typed value; TOTP seeds and passkeys would hand agents the second factor, so MFA stays human (`auth_required`). |
| Visual (screenshot + coordinate) actions inside the managed browser | A required site exposes no usable accessibility targets (canvas applications). Frame-cited like F7; CDP input into the page, never OS input. |
| File upload and download | A concrete task needs it. Upload is `filesystem.read` on an exact path; downloads become artifacts only explicitly. |

## 7. Freeze gate

P20's no-model rule follows from existing rules (F1, Architecture §14) and needs no new evidence. Its `browser_executor` role and default binding, and P21–P27, freeze only after:

1. a B15.5-shaped benchmark on the implemented contract with preregistered turns/actions/observations, latency, stale/wrong-target, human waits and login continuity; 50–80 is a target, not an established reduction from 650. Measure an external caller-side worker separately without implementing Phase 3. Initial [A20 diagnostic](../evidence/phase1.6-a20-benchmark.md) was INCONCLUSIVE; the subsequent [matched run](../evidence/phase1.6-a20-matched-result.md) is FAIL (contenteditable input unavailable; only 2/7 matched leaves complete). P21–P27 remain unfrozen; no repair/redesign occurs in the benchmark pass;
2. a spike proving the headed instance's TCC attribution and the denial of page permission prompts (F2);
3. live negative paths: stale ref, origin change mid-batch, refused password fill, action during `login`, second engine on a busy profile, no window raised by background work, redirect or popup to an ungranted site, ungranted frame withheld, wildcard grant refused on a persistent profile, secure fill refused on a lookalike, `http`, cross-origin-frame or post-redirect origin with nothing written, and filled values absent from observations, the journal and MCP results.

## 8. Open decisions

The detailed design resolves observation scopes/bounds, frame/ref semantics, the first action set and batch limits, auth_required signals, and rejects OAuth transit exemptions. Remaining decisions:

1. Supported Chromium build range and requalification/update policy; full interception/output-gate coverage remains unproven.
2. Headed daemon-child TCC/permission behavior and signed Keychain access, gated by spikes before shipping; no fallback weakening F2.
3. Whether BrowserSession and BrowserProfile join the F5 entity list.
4. `browser_executor` defaults: budget ceilings and first-use confirmation of the provider/model binding.
5. Optional Touch ID/user presence for high-value credentials; baseline explicit local grants, no mandatory background prompt.

## 9. Out of scope this round

No implementation, store migration, MCP surface change, Tunnel or remote-E2E change, Computer/TCC/HUMAN_HOLD change, Jev/Laya/Stagehand dependency, or push.
