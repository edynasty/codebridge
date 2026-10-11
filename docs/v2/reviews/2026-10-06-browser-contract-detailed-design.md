# Phase 1.6 Browser Contract — Detailed Design (2026-10-06)

Status: **P21–P27 IMPLEMENTED CONTRACT / ARCHITECTURE FROZEN (2026-10-11). P26 acceptance PARTIAL; external release gates OPEN.** [Architecture §5.9](../architecture.md), [P20–P27 proposal](2026-10-05-fast-execution-architecture.md). This document is the implemented browser-contract authority; F1–F19 remain unchanged. Contract freeze is not production release readiness. P20/browser_executor remains outside this slice. [中文](2026-10-06-browser-contract-detailed-design.zh-CN.md).

## 1. Deliverable and authority

The first complete Phase 1.6 slice is a browser capability, not a decision loop: observation → caller-selected typed batch → code validation → effects and bounded observation. Implement in this order: event-capable pipe and output gate; BrowserSite/Policy and profile lifecycle; observations/refs/actions; local credential entry and secure fill; human-login handoff. Do not expose an intermediate persistent-profile surface without its Policy/output gates. Each stage below has a concrete contract, not a placeholder API.

`codebridged` alone owns engines, profile files, target maps, Policy decisions, secrets and Journal transactions. CodeBridge.app requests local profile/credential operations and Open Login. The caller owns business meaning and planning. `browser_executor` stays an AgentProvider/Run role outside the daemon; DeepSeek v4.1 Flash + thinking OFF remains editable ModelPolicy configuration, not a dependency of this slice. No new provider family, Run, execution channel or Fast Execution Plane.

Repository facts: the pipe reader discards events (`internal/daemon/browserengine.go:217–241`), `Navigate` polls readiness and returns title (`403–432`); `NewPage` attaches after creation (`375–401`). The broker gates start only, accepts browser ids without a principal check and never deletes profiles (`internal/daemon/browserbroker.go:72–253`). The four MCP tools have no observe/act contract (`internal/daemon/mcpbrowsertools.go`). Store head is v3, with `starting | active | closed | failed` (`internal/runtime/entities.go:128–160`, `browser_ops.go`, `schema/store/v3/schema.sql`). Policy uses exact selector matching and does not yet implement correct project/always matching (`internal/runtime/policy_ops.go:363–425`). SecretStore is a documented internal port, not an implemented Keychain service. These are migration obligations, not shipped capabilities.

Performance baseline: [B15.5 correction](2026-10-05-b155-omp-session-latency-audit.md) identifies 219 evals in the browser workstream and 3,057 internal status events, not 653 UI calls; the [per-objective reconstruction](../evidence/phase1.6-a20-original-objectives.json) separates 201 event-carrying turns from 18 eventless evals. Mean TTFT was about 14.9 s; historical wall residuals are not isolated human wait. The 50–80 target remains unvalidated. Initial [A20 diagnostic](../evidence/phase1.6-a20-benchmark.md) was INCONCLUSIVE; the subsequent [matched run](../evidence/phase1.6-a20-matched-result.md) is FAIL because required contenteditable input is unavailable, with only 2/7 leaves completed. No freeze or contract redesign follows.

Post-repair checkpoint: `893fbb7` restores ordinary contenteditable/custom-trigger capability. The [final unchanged preregistered rerun](../evidence/phase1.6-a20-final-result.md) completes 7/7 matched objectives in 45 caller turns / 45 browser calls versus 115 historical eval calls, but A20 remains **FAIL / NOT_READY_TO_FREEZE**: entered contenteditable contents appear in `text_excerpt`, violating §4's output exclusion. This measurement pass records the defect without fixing it or weakening the exclusion; Phase 1.6 remains NOT_FROZEN.

Current freeze checkpoint: [output-boundary-corrected matched A20](../evidence/phase1.6-p21-boundary-final-result.md) **PASS / FREEZE**, measured on `fb7dc1c` after dedicated P21 output repair `0466555`. Unchanged seven-objective workload: 7/7, 46 caller turns / 46 browser calls versus 115 historical eval calls, editable-content exposures and wrong-target effects 0. P24/P25 correctness CLOSED; P26 acceptance PARTIAL; production Keychain OPEN / RELEASE and TCC/Local Network/prompt classification OPEN. Earlier statements above are preserved historical checkpoints, not current status.

## 2. BrowserSite v1 and Policy selectors

**BrowserSite is CodeBridge's authorization grouping, not cookie scope, origin or a network sandbox.** Its canonical key is `(scheme, authority_host, effective_port)`, serialized as `scheme://authority_host:port` (IPv6 bracketed). This explicitly refines d644946's DRAFT scheme/domain grouping by retaining the port. A grant covers all subdomains grouped under `authority_host` on that scheme/port, not just the input host. The approval UI must show that breadth. Breadth is real: an identity provider or a SaaS registrable domain that the PSL does not split per tenant is one BrowserSite, so a grant reaches every service and tenant under it. v1 has no narrower host selector; a future exact-host selector would be an additive selector version, not a change to v1 grants.

Normalization algorithm, for both requests and grants:

1. Parse an absolute URL using browser-compatible URL semantics; reject credentials in URL, malformed authority, invalid ports and ambiguous numeric hosts. Only `http` and `https` acquire BrowserSite authority. Never classify by substring or suffix matching.
2. Lowercase scheme; DNS host uses IDNA ASCII canonical form (`golang.org/x/net/idna`), lowercase and one trailing root dot removed; reject invalid/empty labels. Cross-check with Chromium's parsed committed origin; disagreement fails closed.
3. Canonical IP literals use `net/netip` exact address (no zone id); single-label names, `localhost`, `*.localhost` and names without a registrable domain use the exact canonical host.
4. Otherwise use eTLD+1 from a **pinned Public Suffix List including PRIVATE rules** (`golang.org/x/net/publicsuffix`). `a.example.co.uk` → `example.co.uk`; `alice.github.io` and `bob.github.io` stay separate. An unregistrable public suffix is an exact-host group, not a wildcard over that suffix.
5. Effective port is explicit port or `80`/`443`; port is retained even when default. `http` never equals `https`; `https://example.com:443` never equals `https://example.com:8443`.

A selector is canonical compact JSON, with exactly these keys in this order:

```json
{"v":1,"profile_id":"bpr_example","site":"https://example.com:443"}
```

`site:"*"` is allowed only for an ephemeral profile, with explicit approval; no wildcard/default identity for named profiles. For start with no destination use `site:null`: this authorizes allocating one profile engine on internal `about:blank`, **not browsing any site**. Named profile selection is itself approved; an ephemeral id is minted in the pending request before launch, so approval names a stable resource. No paths or mutable labels in selectors. A named-profile grant may be `once | session | project | always`; remote_human remains limited to once/session and cannot grant secret.read. `project` requires a nonempty matching Project; `always` is local-only but still bounded by principal/role ceilings. Ephemeral grants cannot outlive their browser session.

Start approval returns the allocated ephemeral profile_id; retry browser_start with that id, not a fresh allocation. Only the same principal/Session may use this pending resource and only after approval; expiry/cancellation deletes its staged metadata without launching Chrome. Named profiles already exist locally. This avoids an unmatchable new selector on each retry.

`once` means one admitted API call (one navigation, observation or batch), not one engine lifetime or one action. Reserve/consume each needed grant once in the same transaction as operation admission; a reservation is usable only by that operation until its deadline, never by a background timer later. Revalidate deny/revocation/expiry and parent ceilings before every action and every paused Document request. No refund after admission or uncertain dispatch. Read-only status and owner stop need no browse grant. A batch may name targets at several origins but must have browse authority for their frame sites and the current top-level site. New redirect destinations are not covered by admission: fail the request and ask for that pair, never expand the old reservation. A session grant, unlike once, may cover subsequent page-initiated requests while the session is active. Deny wins; missing authority asks; inability to evaluate Policy denies.

Pin PSL/IDNA behavior as selector version 1 and record its dataset revision in policy metadata. A future dataset change that changes grouping invalidates affected grants for local reapproval; never silently broaden a stored grant. Cookie Domain/Path/Secure/SameSite/partitioning rules are different. Third-party-cookie denial is defense in depth; it does not prove that a page cannot send credentials, tokens or data to another site.

## 3. Navigation isolation: guarantee and limits

**Guarantee:** no page-derived content, targets, title, full URL or dialog text from an ungranted document reaches a caller. For instrumented HTTP(S) Document requests, request-stage interception refuses an ungranted destination before that request is continued. This is not a promise of old-document preservation, rollback, universal no-egress or isolation from hostile scripts at an authorized origin.

The current engine cannot guarantee either interception or caller isolation. `Page.frameNavigated`, `Network.requestWillBeSent`, post-navigation URL checks and `Page.stopLoading` are notification/cleanup, not pre-request authorization. The smallest new mechanism is **Fetch request pauses + paused target attachment + a separate broker output gate**. Do not add a proxy or a second browser runtime.

### 3.1 Pipe setup and event control

Serialize all NUL-delimited writes through one writer; response routing remains by command id. Route events by flattened CDP session id to an ordered control queue. The reader never waits for a command it must itself deliver; interception is never queued behind a caller's readiness wait. Bounded queue overflow, malformed policy-critical events, detach, pipe loss or an unresolved control pause beyond the control-pause limit (initial 2 s, §12) closes the affected engine and marks the session failed. Unknown targets are quarantined, not admitted optimistically.

Before exposing any page: enable browser-level `Target.setAutoAttach(autoAttach=true, waitForDebuggerOnStart=true, flatten=true)`; create only `about:blank`. Configure each attached page/iframe before `Runtime.runIfWaitingForDebugger`: `Page.enable`, `Network.enable`, `Network.setBypassServiceWorker(bypass=true)`, `Network.setCacheDisabled(cacheDisabled=true)`, and `Fetch.enable` with `patterns:[{urlPattern:"*",resourceType:"Document",requestStage:"Request"}]`, `handleAuthRequests:true`. Install recursive auto-attach before resuming descendants; tab-container target topology must be handled explicitly on the supported build. Enable DOM/Accessibility for collection, Page lifecycle and dialog events for invalidation. Deny downloads/file chooser and page permissions in both headed and headless engines. No `Target.activateTarget` in background mode.

Enable `Runtime.enable` before collecting executionContextCreated; create broker-owned isolated worlds with `Page.createIsolatedWorld` and never grant universal access. Use `Browser.setDownloadBehavior(behavior:"deny")`, `Page.setInterceptFileChooserDialog(enabled:true)` and deny/handle chooser events without selecting a file. Page lifecycle uses `Page.setLifecycleEventsEnabled(enabled:true)`; permission-denial setup must be proven against the supported browser in both launch modes, not inferred from a command returning success. Unknown non-page/iframe target types are never caller surfaces; worker traffic is outside this slice's Document authority guarantee. Worker targets (dedicated, shared, service) are resumed immediately after attach with no Fetch rule and no caller surface; leaving them paused would hang authorized pages without adding any Document guarantee.

Every engine launch, headless or headed, first verifies the browser bundle's code-signing identity and `Browser.getVersion` product/protocol against the qualified build range recorded for the profile (§8). An unqualified or changed build fails closed with unavailable/interception_unavailable before any page exists. An auto-updating installation can therefore make profiles unavailable until requalification; it never silently runs an unqualified build.

For `Fetch.requestPaused`, derive BrowserSite from the actual request URL, bind to frame/target/operation, reevaluate Policy and continue only if permitted. Every redirect is a new check; do not inherit permission from its initiator or its prior `redirectedRequestId`. Fail missing-authority requests with `Fetch.failRequest(BlockedByClient)` immediately; durably create/deduplicate the approval, return approval_required at the next caller boundary. Never keep a live network request paused for human approval. Unsupported schemes/unknown frames are denied, not continued. For HTTP auth challenges use `Fetch.continueWithAuth(CancelAuth)` and auth_required; do not send vault credentials to Basic/Proxy auth.

### 3.2 Popups, frames and non-network paths

Popup targets start quarantined and paused; initialize interception before resuming them. Stop the originating batch on any popup, even if its destination is granted. An approved popup becomes a new opaque `page_id`, never a CDP id; no implicit switch. An unapproved popup is closed after failing its request. Same-process frames use the parent's Fetch; OOPIFs require their own attached session. Unknown or ungranted frames are opaque site-labelled entries with no descendant text or actionable refs.

Fetch is not a universal navigation throttle. `about:blank`, `srcdoc`, `data:`, `blob:`, same-document navigation, BFCache restoration, prerender activation and already-running workers require the output gate regardless of request events. Reject caller data/blob navigation in this first typed surface; F19's scheme allowlist is an outer ceiling, not a requirement to implement every scheme. Internal blank has no identity; inherited-origin blank/srcdoc may be observed only after its resolved security origin and creator are granted. Sandboxed/opaque origins have no targets. `file:` and external-protocol launches are always refused. Disable speculation/prerender where supported; an unexpected activation is quarantined until origin/generation is established. Service-worker bypass and cache disabling apply on every attached frame, but do not establish a complete egress firewall.

Before returning any observation or metadata, broker checks principal, state, engine epoch, current frame tree and committed security origins again. Snapshot is discarded if those changed during capture. An unauthorized/unknown commit invalidates all refs, withholds content and closes the affected page (engine if mapping cannot be trusted). Return only the blocked BrowserSite and sanitized error, not Chrome's error-page title. Buffered lifecycle events and `TargetInfo.title/url` never flow directly to MCP or Journal. This output gate is mandatory even if interception tests pass.

Bind every collector/guard to `Runtime.executionContextCreated.context.uniqueId` via `Runtime.evaluate.uniqueContextId` (or resolved objects in that context). Obtain payload and location/security-origin evidence from the same capture, then compare against `Page.Frame.securityOrigin`, `urlFragment`/`unreachableUrl` classification and the unchanged frame epochs. Do not use a default-context evaluate after a separate origin check. `document.open`/context clear invalidates snapshots even without a new loader id. CORS preflight, browser-initiated/background loads and non-Document fetch/beacon/WebSocket/worker traffic are outside this Document interception guarantee; authorizing a page trusts its scripts' egress. This is deliberate: an all-resource Fetch rule would break ordinary CDN pages and still is not a complete firewall. Network isolation requires a separately designed sandbox, not an inflated browser.browse claim.

### 3.3 OAuth/SSO and proof

No transit exemption: identity-provider sites require the same grant even when they only redirect. A 302/303/307/308 chain is checked per actual Document request, including POST destinations. The blocked chain has already performed earlier permitted requests; those side effects cannot be undone. No daemon replay of POST, consent, OAuth code or callback URL. After approval, caller obtains fresh state and explicitly restarts the safe entry flow; if the code/nonce expired or interaction is needed, auth_required → human login. Approval does not automatically resume a failed request.

Human login is intentionally separate: during login, the human may navigate identity providers without agent site grants; all caller content access is closed. On return to headless, load internal blank first; any resume URL is policy-checked, and an ungranted final site stays withheld. URLs carrying OAuth code/state/fragments are memory-only, never journaled or echoed as errors.

[Observed pipe spike](../evidence/browser-navigation-design-spike-20261006.json): Chrome/154.0.8037.98, protocol 1.3, disposable profile and loopback fixtures. Ungated 302→307 returned DENIED_SENTINEL. Fetch Document Request pauses blocked the last redirect and a window.open popup; denied endpoint saw **zero requests**. Direct block left `chrome-error://chromewebdata/`, disproving “page stays where it was.” This proves those fixture paths only, not real OAuth, OOPIF, workers or all browser builds. Supported-build coverage is a release gate (§12), not an already-passed claim.

A separate form-POST fixture sent a 17-byte synthetic body to the granted entry, which returned 307 to an ungranted host. The next Document pause carried redirectedRequestId and was failed; the denied endpoint again saw zero requests. This exercises POST-preserving redirect denial, not a live OAuth account or replay implementation.

Primary protocol sources: [Fetch requestPaused/enable](https://chromedevtools.github.io/devtools-protocol/tot/Fetch/), [Target autoAttach definitions](https://raw.githubusercontent.com/ChromeDevTools/devtools-protocol/master/json/browser_protocol.json), [CDP support caveats](https://chromedevtools.github.io/devtools-protocol/). Redirects are new paused requests; auto-attachment alone is not a global network firewall.

## 4. Observation and ref contracts

Version 1 wire shapes below use TypeScript notation; discriminated unions are closed, all unknown fields rejected, optional fields shown by `?`. All times are integer milliseconds; public ids are opaque strings. No selector, JavaScript, CDP id, Keychain reference or profile path is public.

```ts
type BrowserSite = string; // canonical §2 key, never a page-provided label
type Scope = {kind:"page"} | {kind:"container", ref:string}
  | {kind:"query", role?:string, text?:string}; // literal substring, no regex
interface ObserveRequest {
  browser_session_id:string; page_id:string; scope:Scope;
  max_targets?:number; max_bytes?:number;
}
interface Observation {
  v:1; observation_id:string; browser_session_id:string; page_id:string;
  engine_epoch:number; document_epoch:number; captured_at_ms:number;
  origin:string; site:BrowserSite; url_display:string; title:string;
  scopes:Array<{frame_ref:string, origin?:string, blocked_site?:BrowserSite}>;
  targets:Array<{ref:string, frame_ref:string, role:string, name:string,
    context:string, enabled:boolean, visible:boolean, editable:boolean,
    checked?:boolean, selected?:boolean, input_kind?:string,
    allowed_actions:Action["kind"][], options?:Array<{ref:string, label:string}>}>;
  text_excerpt:string; dialog?:{ref:string, kind:"alert"|"confirm"|"prompt", message:string};
  truncated:boolean; omissions:string[]; // limits/opaque frames/unsupported controls
}
```

Initial daemon defaults (tunable, §12): 80 targets and 16 KiB total serialized observation; caller may lower max_targets (≥1) and max_bytes (≥1024) but never exceed the daemon-configured maxima. Excerpt ≤4096 UTF-8 bytes, names ≤160 and context ≤256; truncate only at UTF-8 boundaries, discard whole trailing entries to honor total bytes. Dialog text shares the same budget. Query text ≤256 bytes; require role or text. No pagination tokens in v1: truncated callers narrow by query/container. A scope ref is also observation-bound; scope failure is stale_ref, never fallback to the whole page.

Collect DOM-backed AX targets and a bounded visible-text excerpt per authorized frame. Exclude hidden/disabled targets from action eligibility but allow state-only entries; options belong to an observed native select, not arbitrary page strings. Open shadow roots participate; usable AX nodes from closed roots are supported only if a concrete DOM node can be resolved and validated, otherwise omissions says unsupported. Canvas/custom controls without resolvable targets are unsupported_surface, not coordinate fallback. Cross-origin granted frames have separate origin/frame scopes; ungranted/opaque frames have no children. No raw HTML, screenshots, input values, contenteditable contents, cookie/storage/network bodies or password values. Password **element metadata** can have a ref for secure_fill, never a value or ordinary fill action. Page-derived strings are untrusted data, never tool instructions.

Ordinary `fill` eligibility comes from actual native editability or DOM `isContentEditable`, not a textbox role alone. Explicit editing hosts and inherited accessible textbox targets are supported; disabled/read-only/inert or hidden controls remain ineligible, and native passwords still require `secure_fill`. Visible enabled custom combobox triggers and observed custom `option` nodes use exact-ref `click`; native `<option>` nodes remain selectable only through their owning native select. Opening a custom popup requires a fresh observation before choosing its newly exposed option; no hidden-select abstraction, option-index guessing or framework-specific dispatch.

Output capture prunes input/textarea, editing-host ancestry (including inherited and plaintext-only content) and textbox-content subtrees before collecting DOM text. The same source-bound exclusion applies to excerpts, DOM-derived accessible names/context and native option labels; independent non-editable labels and business results remain readable, even if they repeat input text. Read-only observation probes/excerpts run in a broker-owned isolated world, without mutating the page or entering child-frame documents. Work and text are bounded; unresolved sources fail closed. Explicit and Result-embedded observations share this capture path.

Only one live observation per page/principal, retained in memory under an idle TTL (initial default 120 s, §12); a new observation replaces it. Age bounds memory, not freshness: generation and per-action identity checks (§6) are the stale-state guarantee. B15.5 model turns had p90 28.9 s and max 73 s, so a 30 s TTL would expire a material share of ordinary decisions. TTL is checked at admission; an admitted operation keeps its cited refs until its own deadline. **Admission of browser_act consumes its cited observation, and admission of browser_act or browser_navigate invalidates every live observation of that page;** only a returned Result observation becomes live. After observation_unavailable or any admitted call without a Result observation the caller must browser_observe again, so a batch cannot be replayed against still-matching refs. A preflight refusal is not admission and leaves the observation live. A ref is a random 128-bit handle mapped internally to `(principal, Session, optional Run, bws, page, engine_epoch, frame, document_epoch, loader/context identity, backendNodeId, role, name, input_kind, form owner, eligibility)`. Never resolve an old ref by searching for a similar element. Engine replacement, detach, origin/document change, auth/login/terminal transition, policy revocation or expiry invalidates it. Scoping may use a still-current observation; issuing the scoped observation then invalidates the old one.

## 5. Typed actions, batching and results

Retain browser_start/navigate/status/stop names; add browser_observe, browser_act and browser_auth_required. `browser_navigate` takes `(browser_session_id,page_id,url,deadline_ms?)` and returns the same Result envelope as act; remove read_text/text_excerpt legacy bypass. All calls resolve their authenticated principal and the durable Session/Run binding before touching an engine. An id is never authority; browser_start takes session_id and optional profile_id, and allocates an engine at blank only under §2 start authority. Model callers cannot create/delete persistent profiles, manage secrets or open a visible window.

Principal means `(host uid, authenticated ingress identity, caller class)`, assigned by the daemon; never a request field or external-conversation hint. The existing per-class MCP server alone does not prove conversation identity: all clients of one authenticated tunnel identity share its principal. Cross-conversation isolation is not claimed without separate authenticated bindings. Run callbacks have their daemon-bound Run and attenuated parent principal, not a caller-supplied run_id. An explicit Session must match that binding; local_ui may administer resources but does not turn a guessed browser id into a model grant.

Start request: `{session_id, profile_id?}`; start result: `{v:1,browser_session_id,profile_id,state,page_ids,journal_cursor,error?,approval?}`. New pages get random opaque ids; authorized page ids may be listed in status, unknown/ungranted targets are not listed. Observe/act errors before admission have no operation_id; admitted Result always has one. Auth declaration request: `{browser_session_id,page_id,reason:"caller_declared"}`; result is safe status with journal_cursor, not page content. status/stop input is `{browser_session_id}` with implicit principal binding. Local profile create input is `{label}`; delete is `{profile_id}`; outputs are metadata/status. Local credential create/update takes `{label,origin,username,password}` and update also `{credential_id,expected_revision}`; delete takes `{credential_id,expected_revision}`. Those IPC inputs are never MCP inputs and never logged. Grant requests/decisions remain the existing approval API, not credential-entry defaults.

```ts
type Action =
  | {kind:"click", ref:string}
  | {kind:"fill", ref:string, text:string}
  | {kind:"select", ref:string, option_refs:string[]}
  | {kind:"press", ref:string, key:"Enter"|"Tab"|"Escape"}
  | {kind:"dialog", ref:string, decision:"accept"|"dismiss", text?:string}
  | {kind:"secure_fill", credential_id:string, username_ref:string, password_ref:string};
type Wait = {kind:"target_state", ref:string, state:"visible"|"hidden"|"enabled"}
  | {kind:"text_present", text:string}
  | {kind:"navigation"};
interface ActRequest {
  browser_session_id:string; page_id:string; observation_id:string;
  actions:Action[]; wait?:Wait; deadline_ms?:number;
}
interface Result {
  v:1; browser_session_id:string; state:string; operation_id?:string; // iff admitted
  actions:Array<{index:number, status:"completed"|"refused"|"unknown"|"skipped",
    effects:Array<"value_changed"|"navigated"|"dialog_opened"|"popup_opened"|"no_observable_change">}>;
  observation?:Observation;
  observation_unavailable?:"policy"|"auth"|"login"|"terminal"|"capture_failed";
  error?:{category:string, reason:string, action_index?:number,
    dispatch:"none"|"started"|"unknown", retry:"fresh_observation"|"approval_then_replan"|"human"|"new_session"|"none"};
  approval?:{approval_id:string, verb:string, selector:string};
  journal_cursor:number;
}
```

Initial defaults (tunable, §12): batch 1–16 actions; fill ≤8192 UTF-8 bytes, whole request ≤64 KiB; select 1–16 options from the same select; dialog text only for prompt. Default deadline 10 s, maximum 15 s, measured from admission; final capture separately capped at 5 s. Terminal wait optional, ≤3 s within the batch deadline: no intermediate replan, polling by the caller or repeated clicks. No key chords, upload, paste, evaluate, selector, coordinate or auto-submit action. Fill scrolls/focuses/clears/types in one operation; Enter or click is explicit. secure_fill never submits, uses §7 and cannot be combined with a different secure_fill in the same batch.

Preflight validates the **entire** shape, ref membership, action eligibility and initial authority before effects. Then execute sequentially. Stop on first stale/permission failure, document navigation (including same-document URL transition), origin change, new dialog/popup, auth boundary or deadline. Secure fill stops before a following action if its guard detects change. No rollback; completed prefix stays completed and remaining entries are skipped. No automatic retry after dispatched effects. Successful/no-op/refused results have a fresh observation only if output/state gates permit it; withheld results explicitly explain absence. Dialog accept/dismiss is itself a fresh cited action; prompt text is not journaled.

The engine port becomes event-aware and typed: start/stop, attach control, collect, validate-and-act and navigation. Evaluate remains private to constant broker-owned isolated-world collectors/guards; no caller string becomes code. Do not make credential strings into an evaluated source expression.

Plain-text contenteditable fill reuses the existing wire action and broker-owned isolated guard: exact node/document/origin, live eligibility and hit test are checked before dispatch and again after focus. The qualified Chromium editing command replaces the cited node's contents as literal text and drives native input notifications; change notification updates ordinary application state. No caller code, HTML assignment, rich-text formatting or direct-DOM fallback on unsupported editing commands. Transport/exception/unparsed outcomes after dispatch remain unknown. Auxiliary isolated-world creation does not replace the default document context; default-context replacement and context clearing still invalidate refs.

## 6. Freshness and the race boundary

Serialize operations per BrowserSession, not globally; login/stop/revocation can interrupt the lane. Before each action: drain earlier control events; check principal, Session/Run ceilings, grant reservation, state, deadlines, observation age, engine/page/frame/document/context generations; resolve the exact backend node; recalculate role/name/form/type, enabled/visibility and action eligibility. Scroll then revalidate again. For click: check layout/hit-test point and overlays immediately before CDP mouse dispatch; coordinates are engine-derived, never caller-supplied. Fill/select use a guarded isolated-world function with node identity and document/origin tests in the same synchronous invocation; arguments are data. Detached nodes are refused.

Expected value/checked/selected changes caused by a completed earlier action are effects, not new refs; role/name/form/type changes still stale. Filling field A does not invalidate field B just because any DOM mutation happened. A re-render that replaces B does. Monotonic frame document epochs are advanced by loader/context replacement, detach and navigation, not by every mutation; BFCache return receives a new epoch even when a loader id is reused. Capture reads generations before/after and rejects a mixed snapshot. No stale node rematching.

CDP commands are not a transaction with the renderer. A hostile/dynamic page can change between hit test and mouse dispatch; immediate checks reduce risk, **do not prove atomic click targeting**. If dispatch began and acknowledgment/events are lost, report unknown; never “not executed.” A post-dispatch transition stops the suffix even when the effect was intended. Complex surfaces whose identity/hit test cannot be validated are refused, not guessed. Acceptance must quantify wrong-target actions, not merely absence of exceptions.

## 7. Credential flow and confidentiality boundary

Local IPC operations are `credential.create | update | delete` and `profile.create | delete`; only signature-verified local_ui with an explicit gesture can call them. Metadata operations never return secret material. Credential record: `(sec_id, label, canonical_exact_https_origin, keychain_ref, revision, created_ms, updated_ms, lifecycle)`; Keychain payload contains username/password. No page capture, browser password manager, export or model registration API. Invalid TLS/certificate override is refused. Origin is scheme + **full** host + effective port, not BrowserSite. Require real native username/password fields in the same form/frame; staged password-only flows are unsupported in v1 and use human login.

Flow: caller cites two refs and sec_id → validate browse/secret.read (local_ui-granted, attenuated to this Run) → check credential revision and targets without reading values → reserve admission and journal started → read Keychain into short-lived daemon memory → execute one guarded isolated-world call bound to the exact execution context → recheck top/frame origin, node connectivity, form owner and types inside that same call → write username/password as data arguments → return only booleans/effect codes → journal outcome → bounded redacted capture. A navigation/context replacement before invocation means no writes. Revoke/update after admission stops any further dispatch. Keychain denial/lock cancels before writing and requests human action; no OS prompt initiated by background work.

The write guard requires the top document, **every ancestor frame** and the target frame to equal the credential origin, checked against the frame tree before invocation and with `location.ancestorOrigins` inside the same call; an intermediate cross-origin ancestor refuses with dispatch none. Keychain items belong to the production-signed external daemon only, under a daemon-scoped service name carrying the store install id. A bare LaunchAgent executable carries no provisioning profile, so the Keychain spike chooses and proves the item class (login file keychain with an ACL bound to the daemon's designated requirement, or the data-protection keychain only if its entitlement is actually available): daemon-created items are read without a prompt after restart and same-identity update; user interaction is disabled, so a mismatched, ad-hoc or development identity gets keychain_unavailable instead of a prompt; the App and harness processes cannot read silently. A same-uid process can still raise a user-visible Keychain prompt; allowing it is a human decision, not a daemon guarantee.

Native value setters and input/change events may trigger page script between the two writes. Write both fields before delivering events; report partial/unknown if execution fails after a write. No claim of all-or-nothing secure fill once dispatch began. Origin mismatch detected before the guard always reports dispatch none. Never send credential source or raw CDP exceptions to log/MCP, and never include plaintext in journaled operation args. Clear transient buffers as practical; Go/renderer copies cannot be promised secure erasure.

Suppress all input values in observations, including the username field; apply known-secret exact-string filtering to every page-derived title/text/name/URL display/error before model egress. `url_display` is canonical origin only, never path/query/fragment/userinfo; callback URLs stay memory-only. Journal contains no page strings at all (§10). Refuse page-controlled exception text and arbitrary screenshots. **Confidentiality limit:** the trusted destination origin and its scripts necessarily receive the credential and can encode, reflect or exfiltrate it. Redaction cannot prove information-flow secrecy against that origin, especially for transformed strings. P27 means no direct Secret/CDP-value disclosure by CodeBridge, not a guarantee against hostile authorized pages. A product demanding the latter cannot combine secret fill with arbitrary page observations; it must close model access and use human-only completion. Exact origin, HTTPS and explicit local approval are the trust boundary, not a DLP sandbox.

## 8. Profile and session lifecycle

BrowserProfile is a resource, BrowserSession a capability session, neither an objective/Run. Use public profile ids `bpr_` (random 128 bits); label is not authority. Profile metadata: `(id, kind:ephemeral|named, label, lifecycle:ready|deleting|deleted|unavailable, browser_identity, oscrypt_mode, created_ms, last_used_ms)`. Session metadata: `(bws_id, session_id, owner_principal, run_id?, profile_id, state, reason_code?, engine_epoch, pid, created_ms, updated_ms)`. Files live in `<data>/browser/profiles/<bpr_id>`, 0700. Caller never supplies a path.

One nonterminal session owns one profile, across starting/active/auth_required/login/closing, even when its engine is stopped for handoff. Enforce both an atomic store uniqueness reservation and Chromium's lock. Profile busy returns invalid_state/profile_busy without creating a second engine; never delete Chromium lock files blindly. Persistent identity grants do not imply concurrent sharing or access to other sessions. Probe the Chromium profile lock before every launch; a live holder makes the profile unavailable. Chrome's process-singleton forwarding into an existing instance is a launch failure, never a started engine.

Each profile records at creation its browser identity (bundle id, signing Team ID, qualified build range) and OSCrypt key mode; every headless and headed launch of that profile uses the same identity, key mode and hardened launch baseline. [Observed](../evidence/browser-oscrypt-keymode-spike-20261006.json): Chrome 154 `--headless=new` with today's flags encrypted cookies with a non-mock key (inferred: that bundle's login-Keychain Safe Storage item, shared with the user's daily Chrome), while `--use-mock-keychain` used the public mock key; mixing modes makes human-login cookies unreadable headless. Engine launch is therefore background Keychain use under the same no-prompt gate as §7, and a mock mode would protect profile data at rest only by file permissions. [Observed, 2026-10-06 production-topology spike](../evidence/browser-spike-20261006/README.md): the production engine uses a **dedicated CodeBridge-controlled Chromium bundle signed with the production signing identity**, never the user's auto-updating Chrome (shared Safe Storage key and LaunchServices identity; live Keystone/GoogleUpdater agents observed). A dedicated bundle requires **one-time local human Keychain provisioning per qualified build identity**: the first launch prompts twice (XARA team-id validation and the Safe Storage item secret; two `Always Allow`s); afterwards all background/headless/headed launches of that same signature are prompt-free across daemon restarts, and each browser update that changes the code signature requires exactly one new local approval — an explicit local_ui step, never a background prompt. The bundle must ship with all nested code (framework, helpers, Libraries dylibs) signed coherently; a partial re-sign crashes at first use (observed, fixed, re-verified). One-time `Allow` (not Always) never persists across processes.

**Same-uid limit:** profile files live under the user's own account. Until optional sandbox execution (Architecture §13.4), any same-uid process, including harness Runs with shell, can copy a profile and use it with the same browser. P23/P26 bound CodeBridge's browser surface and caller grants, not same-uid host processes.

Profile delete: local confirmation → deny new reservations/revoke its grants → state deleting plus event → interrupt/close owner session and verify process exit → remove only daemon-owned non-symlink directory by validated id → deleted plus event. Failure retains deleting/unavailable and prevents reuse; cleanup is restart-recoverable. Ephemeral stop/crash cleanup uses the same safe path; never delete a named profile on session end. No secure-erasure promise for SSDs/backups. A busy persistent profile cannot be forcibly reused by another Run.

Auth/login stops one engine and starts another on **the same** profile, increments engine_epoch and discards all refs. Session id remains; no concurrent headed/headless use. Startup makes every old nonterminal session failed/daemon_restart, expires pending approvals, drops in-memory reservations/refs and deletes owned ephemeral profiles once processes have exited. Never resurrect sessions or trust stale pid as identity; use process exit/pipe ownership and the Chromium profile lock. Named profile state stays ready unless exit/lock/cleanup is uncertain; then unavailable. Run cancellation/Session archive closes bound browser sessions; a top-level caller must stop explicitly or reach Session close policy. MCP disconnect alone does not end work (Architecture §5.5).

## 9. State machines and login sequences

```text
BrowserSession:
starting --initialized and journaled--> active
active --password fill refused / caller declares / HTTP auth / Keychain lock--> auth_required
active --local Open Login--> login
 auth_required --local Open Login--> login
login --last human window closed--> starting --headless gates ready--> active
starting/active/auth_required/login --owner stop or cancellation--> closing --> closed
any nonterminal --engine/pipe/interception/journal failure or restart--> failed
closed/failed are terminal; restart means a NEW bws id

BrowserProfile:
ready --local delete or ephemeral owner end--> deleting --files removed--> deleted
ready/deleting --uncertain process/lock/removal--> unavailable
unavailable --verified local/recovery repair--> ready or deleting
```

`auth_required` is not proof that a site is logged out: reasons are password_input_refused, caller_declared, http_auth, keychain_locked; no heuristic CAPTCHA/payment/consent classifier. Its engine may remain headless, but no caller observe/act/navigate while waiting. status/stop and cursor events remain available. secure_fill with valid grants can finish in active; an ordinary password fill fails before writing and triggers auth_required. WebAuthn/CAPTCHA that the caller cannot resolve is declared by caller, not auto-solved.

Open Login sequence: local_ui gesture → persist login (immediately gate callers, invalidate refs) → cancel current operation and close/reap headless → launch headed with same profile, browser identity, key mode and hardened baseline (§8), permission/file/download guards but no agent site restriction → human works → last login window closes → verify headed process exit → persist starting/increment epoch → reverify baseline, launch headless at blank without session restore, install gates → active → policy-check any retained resume location → caller gets fresh observation or approval_required. No full resume URL in store, events or caller errors. Closing the window means the human finished, **not proof of authentication**. Failed launch/reopen is failed; restart does not reopen a visible window.

Authority during all transitions stays in daemon. The App disconnect during login does not authorize resume; engine window lifecycle drives close. Human force-quit is not a successful close: fail the session. Until Phase 2, require physical presence at Mac. Headed daemon-child launch is the proposed method; no automatic fallback to App-owned Chrome. It cannot ship until the TCC/prompt spike passes F2. That spike also proves no background Keychain or Local Network privacy prompt from either launch mode (IP-literal and LAN BrowserSites are allowed) and that headed-login cookies are readable after the headless relaunch. [Observed, 2026-10-06](../evidence/browser-spike-20261006/README.md): headed daemon-child launches, cookie continuity both directions and prompt-free post-provisioning Keychain use all passed on the production topology; the no-background-prompt claim is scoped to launches after the §8 one-time local provisioning, and screen capture must be refused at the engine surface because CDP `Browser.setPermission(display-capture, denied)` leaves `getDisplayMedia` pending while Chrome polls ScreenCapture TCC.

## 10. Journal and error semantics

Use existing Event envelope/seq/pos and `browser:<bws_id>` stream, source runtime, session_id/project_id and optional run correlation, channel background; profile lifecycle uses system stream with profile_id. Login events describe a browser capability transition, not an interactive Computer channel. Tokens only in existing approval `_meta`; model-visible results carry approval id/selector, never the token. State and event commit in one transaction. No `fast_execution.*` or CDP raw-event stream.

| Event | Payload (bounded metadata only) |
| --- | --- |
| browser.session.opened / active / closed / failed | profile_id, old/new state, epoch, stable reason |
| browser.session.auth_required / login / closing | old/new state, reason, epoch |
| browser.profile.created / deleting / deleted / unavailable | profile_id, kind, lifecycle, reason |
| browser.action | operation_id, index, kind, observation_id, credential_id if applicable, origin, phase started/completed/unknown, effect codes |
| browser.page.navigated | page_id, document_epoch, origin, site; no title or URL path/query/fragment |
| browser.navigation.blocked | operation_id if any, page_id, blocked_site, reason, approval_id if created |
| policy.approval.requested / decided / expired | existing sanitized stored selector and decision metadata |

Admission writes browser.action started and consumes/reserves grants before effect dispatch. Completion writes effect/outcome; unfinished started entries after crash are unknown, not automatically replayed. Batch suffix refusals are outcomes, not invented execution events. Observation content/refs/typed strings, arbitrary page text, cookies/storage, URLs with paths, protocol errors and credentials never enter the Journal. Profile labels and credential labels are local metadata, not event payloads.

Retain existing error envelope categories; add stable reasons, not another exception framework:

| Category | Reasons | Caller action |
| --- | --- | --- |
| invalid_state | invalid_params, stale_ref, profile_busy, session_state, unsupported_surface | fix input or fresh observation; no implicit retry |
| permission_denied | session_not_owned, policy_deny, origin_mismatch, daemon_tcc_unsafe | no effects before dispatch; local policy/human correction |
| approval_required | site_not_granted, credential_not_granted | approval then fresh state/replan; never resume failed request |
| unavailable | engine_failed, interception_unavailable, capture_failed, journal_unavailable, keychain_unavailable | new session if terminal; unknown if dispatch started |
| invalid_state | auth_required, deadline_exceeded, effect_unknown | human or fresh state; never repeat unknown effects |

Missing/forged ids return the same permission_denied/session_not_owned externally to avoid existence leaks. No authorization from a record's state or a model-supplied principal. Journal failure before dispatch prevents effects. Failure after dispatch withholds page output, tears down engine and returns unknown/journal_unavailable; store recovery reconciles started entries. It is impossible to atomically commit SQLite and browser effects, so no exactly-once effect claim. Read status includes safe state/liveness/profile_id/page ids only; no filesystem path, arbitrary title, URL or secret metadata without the corresponding grants.

## 11. Migration and clean cutover

Plan the next forward-only store migration (v4 if no intervening migration): new browser_profiles and credential metadata tables; rebuild browser_sessions to add profile_id/owner/run/epoch/reason and widen state CHECK; retain session ids and event positions. Enforce Session/profile relationships and one nonterminal owner with FK/partial unique index. Do not edit v1–v3 schema. Existing grants/approval tables already have verb/selector/scope columns; implement correct scope/principal matching instead of adding a parallel policy store.

On upgrade, terminate/recover legacy sessions, create ephemeral profile metadata for recognized old owned `bws_` directories, and schedule deletion; no old profile is silently promoted into durable identity. Validate canonical managed paths, no symlinks; unknown paths are quarantined for local review, not recursively deleted. Keep old terminal records for audit with retired profile metadata, not active engine attachments. Clear legacy empty-selector browser grants/expire pending browser approvals; do not interpret them as all-site grants. Do not migrate unrelated Computer grants. Persist selector version; PSL revisions never silently widen scope.

Rollback follows the production rollout model: forward-only migration after automatic backup, downgrade unsupported, forward-fix preferred. Filesystem and Keychain effects (deleting legacy `bws_` directories, creating named profile directories or credential items) happen only after the store commit and are idempotent on restart. A coordinated restore of the pre-migration backup orphans Keychain items and `bpr_` directories created later; the restore runbook enumerates daemon-scoped items and profile directories without store references and deletes or quarantines them, and a later upgrade never adopts them as identities or credentials.

MCP cutover removes read_text/body.innerText/title echo path and changes browser_navigate to Result; adds observe/act/auth_required and safe pages/status. Update all tool registrations, daemon/store ports, runtime adapters, IPC health/App projections, providers/tool consumers, migrations and behavioral tests together. No dual old/new surfaces or `-browser-policy allow` bypass for named profiles; any local development wildcard rule applies only to explicitly ephemeral profiles. Bump the relevant protocol/tool capability revision so old consumers reject incompatible shapes. No compatibility shim. Website Secret service is greenfield: staged metadata/keychain entry with cleanup tombstones recovers interrupted create/update/delete; Keychain and SQLite are not transactional together. Secret revision change invalidates pending fill, deletion revokes secret grants. Account secret grant is never implied by profile grant.

## 12. Acceptance matrix and gates

All rows are **required future implementation acceptance unless marked observed spike**. No production tests/acceptance are claimed by this design checkpoint.

| ID | Scenario | Required observable result |
| --- | --- | --- |
| A01 | IDNA/case/root dot, private PSL, IP/localhost, scheme/port difference | deterministic selectors; no sibling private-tenant or port grant widening |
| A02 | named wildcard, stale PSL mapping, project mismatch, wrong principal | refused before engine/content access; old empty-selector grant never matches |
| A03 | observe long DOM/query/container/frames/shadow/canvas | bounded valid UTF-8, explicit omissions; zero values/raw HTML; unsupported never coordinates |
| A04 | expired/ref from another observation/session/page/Run or replaced node; reuse of an observation consumed by an admitted act | stale/ownership refusal; consumed observation refused; no similar-target rematch |
| A05 | fill A then click B; unrelated mutation versus B replacement/rename | valid prefix succeeds; replacement stops before B, suffix skipped |
| A06 | forged action/oversized batch/bad option/password ordinary fill | whole preflight refusal; password route auth_required; no plaintext effects |
| A07 | navigation/dialog/popup after first action; timeout/transport loss mid-action | stop suffix; completed/unknown distinguished; no replay |
| A08 | direct GET, JS/meta navigation, 302/303/307/308 GET/POST cross-site chains | instrumented ungranted Document request failed before continue; no content/URL/token echo; no old-page/rollback claim |
| A09 | paused popup, cross-site OOPIF, same-process iframe, nested popup, noopener | interception installed before managed resume; unapproved targets opaque/closed; no descendant text leak |
| A10 | worker/cache/BFCache/prerender/srcdoc/blob/data/unknown target/scheme | unsupported quarantined; output gate blocks ungranted content even without Fetch event |
| A11 | granted A fetches B / third-party cookie / hostile authorized script | measure residual egress; no false network-sandbox claim; cookie denial verified separately |
| A12 | approved IdP OAuth roundtrip; ungranted IdP; consumed code/POST | no transit exception; blocked flow asks/replans or human login, never auto-replayed |
| A13 | secure fill wrong origin/port/form/frame, invalid TLS, stale context/secret revision | dispatch none and zero writes; no Keychain read before authorization |
| A14 | secure fill valid; Keychain lock; input event navigates between writes; reflected secret | no direct secret/value/error echo; lock human; partial/unknown reported; hostile-origin limit documented |
| A15 | two starts/delete busy/lock orphan/live lock holder and singleton forwarding/crash/close/Run cancel/legacy migration/backup restore orphans | one profile owner; never launches onto a live holder; only ephemeral auto-deleted; orphans not adopted; terminal session never resurrected |
| A16 | login window, caller access during login, close/reopen, App disconnect/force quit, human settings drift and restored tabs | no caller content; same profile, new epoch; headed-login cookies readable headless; baseline reapplied; no restored tab/request before gates; only graceful human close resumes, auth not assumed |
| A17 | page permission prompts, headed TCC, Keychain and Local Network prompts in both modes, file chooser/download, foreground app | F2 holds; no background-initiated OS prompt; background never activates; only local Open Login creates window |
| A18 | deny/revoke/once/session/project/always across actions and idle navigation | consumed once per admission; correct scope checks; revoked suffix never dispatches |
| A19 | Journal failure before/after effects and daemon restart | no effects before failed admission; started becomes unknown; no token/page/value in event/error |
| A20 | B15.5-shaped workflow with/without external worker | **PASS / FREEZE (output-safe final rerun):** unchanged 7/7 matched objectives, 46 calls versus 115 historical eval calls (60.0% fewer call round trips); editable-output exposures/wrong-target effects 0, stale/Policy/auth/profile continuity intact. Prior INCONCLUSIVE/FAIL records preserved. Worker not rerun; final evidence linked §1. Release/environment gates remain OPEN. |
| S01 | 302→307 redirected fixture and popup over real CDP pipe | **Observed spike:** zero denied endpoint requests, ungated title exposed, error page replaced old document; evidence linked §3.3 |

### Slice 5 native-window acceptance

2026-10-11: P24/P25 Slice 5 correctness CLOSED; A16 real headed-window case PASS. `TestFixtureSlice5LoginHandoff` exercises the app-role credentials IPC Open Login handler (existing test peer-verification seam, no production gate change), real qualified Chromium and a disposable local profile. The acceptance-only `internal/daemon/testdata/native_windows.c` uses `CGWindowListCopyWindowInfo(OnScreenOnly | ExcludeDesktopElements)`, matching owner PID, on-screen flag, layer zero and positive bounds. It reads metadata only: no titles, image capture, AX or new Accessibility/Computer-TCC grant. Missing required metadata fails the proof. The fixture harness retains its existing shell-TCC guard/signature test seams; this is not a production-daemon TCC attribution rerun.

| Stage | Browser PID | On-screen native windows |
| --- | ---: | ---: |
| Background blank, then navigate/observe/act | 22130 | 0 |
| Trusted local Open Login | 22164 | 1 |
| Graceful close, headed process reaped | 22164 | 0 |
| Resumed headless blank, then navigate/observe | 22187 | 0 |

Process arguments support rather than replace the window proof. Headless/headed use the same profile, the old PID exits before headed launch, and graceful `Browser.close` is the existing acceptance representation of human close. A channel gate exposes durable `starting` without sleeps; observe/act/navigate/secure_fill refuse during login and starting. Resume is active at fresh blank, uses a new PID/epoch/page, rejects old refs and preserves the synthetic cookie. Close is not authentication success.

A17 now has real native-window boundary evidence: background execution does not surface the managed browser; only explicit Open Login does. Window readiness is bounded state polling, not a sleep assertion. No universal frontmost-app/focus claim is measured. Existing 2026-10-06 daemon-child/TCC spike evidence is reused, not rerun. P26 remains PARTIAL: caller page/cookie/password isolation and existing permission/download/file-chooser guards are preserved; production Keychain remains an OPEN RELEASE gate, and TCC/Local Network/prompt classification remains OPEN. A20 is separate and P21–P27 remain DRAFT, not frozen.

Release gates: A01–A19 are all release-blocking for the slice that ships their surface; no row is waived by a later one. A supported build passes A08–A12 including OOPIF/worker/non-network coverage and fail-closed faults, and every launch enforces that qualified build (§3.1); visible login passes A16–A17; secure fill passes A13–A14 and the production-signed Keychain proof (§7); migration backup/restore and rollback cleanup pass A15/A19. Deterministic fixtures require zero wrong-target dispatches; the hostile hit-test race fixture reports a measured rate because atomic click targeting is not claimed (§6). A20 is the P21–P27 freeze gate with the B15.5 benchmark, not a per-release functional gate. A01–A20 prove capability behavior, not source text or mocks. No freeze of P21–P27 before these plus A20. The pipe and OSCrypt spikes do not close these gates.

Numeric limits are tunable defaults, tuned from A20 measurements (stale_ref by cause, truncation, capture bytes/time, deadline expiries). Changing one is configuration, not a contract version, unless it breaks an invariant column:

| Parameter | Initial default | Invariant (not tunable) |
| --- | --- | --- |
| observation size | 80 targets, 16 KiB; excerpt 4096 B, name 160, context 256, query 256 | finite daemon maxima; caller may only lower; valid UTF-8, whole-entry drop, explicit truncation |
| observation idle TTL | 120 s | checked at admission; consumed by admitted act; freshness by generation/identity, never age |
| batch | 1–16 actions, fill 8192 B, request 64 KiB, 1–16 options | whole-batch preflight; sequential; stop at first transition; no replay |
| deadlines | 10 s default, 15 s max; capture 5 s; terminal wait 3 s | measured from admission; capture inside the deadline; expiry after dispatch is unknown |
| control-pause limit | 2 s | paused requests never wait for human approval; overrun closes the engine |

## 13. Remaining open decisions

1. ~~Supported Chromium build range and update/requalification policy~~ **Resolved by the 2026-10-06 spike** (§8): a dedicated CodeBridge-controlled, production-identity-signed Chromium bundle; per-launch DR plus `Browser.getVersion` verification against the profile's qualified build range; each signed update requires requalification plus one new local Keychain approval. The user-installed auto-updating Chrome is rejected.
2. ~~Headed daemon-child TCC/Local Network/permission behavior and background-prompt feasibility~~ **Resolved by the 2026-10-06 spike** (§9): feasible on the production topology after §8 one-time provisioning; no background prompts, Local Network works for LAN BrowserSites, headed windows only via local Open Login. Screen capture is refused at the engine surface. No F2 weakening.
3. Whether BrowserProfile/BrowserSession are added to F5's frozen core list; this slice needs concrete resource records regardless, no shadow Run.
4. External browser_executor budget defaults and first-use provider confirmation; outside this slice, unchanged from P20.
5. Optional Touch ID/user presence for high-value credential fills; baseline remains explicit local grants, no mandatory background prompt.

Resolved and frozen by implementation proof and final matched A20: BrowserSite differs from cookie scope and retains port; no OAuth transit exception; source-bound output exclusion, observation scopes/refs and consumption; typed action set/guarded control semantics and bounded defaults; objective auth_required signals; no old-page preservation/automatic redirect replay; one browser identity/key mode per profile. P26 acceptance remains PARTIAL; production Keychain and TCC/Local Network/prompt gates remain OPEN.
