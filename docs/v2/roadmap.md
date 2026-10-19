# CodeBridge V2 Roadmap

P20 production update (2026-10-17): **PASS**, exact signed `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`, manifest `e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9`; Daemon/Tunnel/Runtime Only **30914/30930/31260** at acceptance. Original B/override/Tunnel identity/shared references/D-R/Docker preserved; schema6, all protected rows and original270-event prefix exact, only expected recovery event271 appended; no rollback. MCP32/29, Widget v2/v3/v4 and actual Inspector/inbox empty-state refresh PASS. **ModelPolicy/operator/browser_executor remain disabled; Files both false.** See [production evidence](evidence/phase3-p20-production-integration-20261017.md). C-widget, actual Keychain, role activation, OS banners and human observations remain separate OPEN/BLOCKED gates. Historical production/candidate paragraphs below retain their original checkpoint facts, not the latest deployment disposition.

P20 activation engineering update (2026-10-17): exact unpinned non-Once browse retirement、native management 与 Session-close active drainage 已完成CI/race/Swift、签名AppKit/IPC、旧→新→旧同schema6DB及独立安全/兼容复审；发现的“archive后无callback则Provider/lease滞留”已修复，cleanup unknown显式区分。精确本机签名候选为`b6a78d5fc919ba4dcfb50778da5a354a6bdb8d10`，manifest `6add45a55b2a0319846ebe70ddd150dd02b97b3b6408adf0decd823bcd8f5ffb`；**READY_FOR_CODE_RELEASE，NOT READY_TO_ENABLE**。生产仍为`09c39ea2`且browser_executor disabled。P27 external Apple Development memory harness以artifact identity sealing重验PASS、Keychain preflight STOP/78；不同Team Developer ID、real Keychain/no-prompt及byte-exact正式Daemon资格仍OPEN。

Approval UX production update (2026-10-18): **PASS**, exact signed `80f01e8124d88e7f9383d5a49c5bae00403c6fde`, manifest `eaa831e367cce15627d12c17e463f12b53a14a67a7b00f250f3fd848d9e885de`; Daemon 98030/Tunnel 98038/Runtime Only App 5698 at acceptance. Scope-contract parity (session tier mirrors Core for every gated verb), decision-then-continue for browser_start/browser_navigate/agent_start with full fail-closed regression coverage, ApprovalMonitor proactive notifications, and Widget v5 scope rendering are live in production. Old→new→old same-schema6-DB cycles, `-race` (2×), full Go/Swift/Widget suites and two independent reviewer approvals passed. ModelPolicy/operator/browser_executor remain disabled; zero authority; Files/Tunnel/Docker untouched. One manual action remains: enable notification authorization once in the menu to see real banners. See [release evidence](evidence/phase3-approval-ux-release-20261017.md). Role activation, real Keychain and C-widget gates unchanged.


Current execution status (2026-10-16): production A/B and C-core engineering/production PASS; D-R reversible retirement PASS. C-widget remains **BLOCKED on the formal Native Files app's receiver/UI-host evidence**, not general tool availability: health works, but the historical wrapped browser_start approval lacks a same-call iframe/Bridge trace. The [formal app disposition and ready support ticket](evidence/phase3-C-widget-formal-app-20261016.md) supersede the temporary-Probe plan. Fresh local diagnostics verify exact 4f0a6c6, Daemon10019/Tunnel10022, schema6, safe TCC, active Runs/Pending0 and Files both false; they are not a ChatGPT call. No new probe, production approval, candidate, metadata refresh or deployment. Probe zero-call findings remain scoped to that historical trial. Run Core/P20/media/human gates stay separate.

Source/isolated engineering acceptance for Inspector, completion/Follow-up, trusted native history and the security baseline is now integrated into the deployed build below. Real host, OS banner and remote-CI acceptance remain separate. Native source EOF is not proof of complete conversation coverage.

Previous integrated production checkpoint (2026-10-16): **PASS**, exact `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`; Inspector/inbox, schema6, MCP32/29 and v2/v3/v4 reads verified ([historical production evidence](evidence/phase3-integrated-production-20261016.md)), then10019/10022/10185. Superseded by the separately approved P20 code update above; retained as its exact signed recovery baseline. No widget/real-Keychain/role-enablement gate is waived.

Release history: `2a6de82` passed isolation but failed cached-v2 reads; `4f0a6c6` adds exact v2/v3 compatibility and passed the [final gate](evidence/phase3-final-release-gate-20261016.md) before this separately authorized deployment. Prior regression reuse is source-equivalence-backed, not blanket external-gate PASS.

P20-R update (2026-10-17, authorized exact DeepSeek execution): **A+B PASS; C isolated engineering qualification PASS; D-a synthetic PASS; D-b PARTIAL (one genuine cold/two warm native series, no WITH/WITHOUT claim); D-c production unapproved.** The owner explicitly authorized the configured models.yml binding; the historical credential incident remains OPEN, not proven rotated or externally exonerated. Exact `omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions / medium`, fallback disabled: three final Runs each completed with one POST, independently observed final DOM, model-visible commit, bound ProviderSession, consistent Journal/Inspector and cleanup. All failures retained; cumulative30/30 attempts, no outstanding reservations or more inference. Upstream/cost UNKNOWN advisory. [Current evidence](evidence/phase3-p20-deepseek-native-20261017.md), [D tracks](p20-phase-d-readiness-20261017.md). Production unchanged; C-widget BLOCKED.

Release-readiness update (2026-10-17): exact local signed candidate **`09c39ea2bc963f88950c5bf1ec4560b4ec8e080e` qualified for default-disabled code-update review, NOT deployed or enabled**. A confirmed P27 short-credential reflection defect is fixed with single-pass cached redaction; full noncached Go CI/race, signed AppKit/IPC controls, and actual old→new→old same-schema6-DB qualification pass. The initial `1d693e5` candidate is superseded, not an approved production artifact. [Evidence](evidence/phase3-p20-release-readiness-20261017.md), [guarded release/recovery plan](p20-integrated-release-plan-20261017.md), and [P27 system-identity gate](p27-release-readiness-20261017.md) distinguish code readiness from real credentials/role enablement. D-b is optional optimization qualification; C-widget and credential incidents remain independent OPEN. No new inference or production change.

Final P20 code-update gate: **READY within unchanged-B/default-disabled scope**, exact candidate/manifest preserved; [host-specific operation and guarded recovery card](evidence/phase3-p20-production-release-gate-20261017.md) includes all restart invalidations and exclusive same-current-DB rollback. No deployment or enablement. [P27 preparation](p27-keychain-qualification-plan-20261017.md) now has fixture safety repairs plus pure-memory race PASS; real Keychain fixtures SKIP and installed Developer ID/restart qualification remains OPEN, including a future reviewed acceptance harness. [Jenkins incident containment](evidence/phase3-jenkins-diagnostic-containment-20261017.md) adds tested metadata-only diagnostics without reading/probing credentials; owner account disposition remains OPEN. No product changes beyond exact signed09c39ea, no repeated model/Chromium qualification.

The long status paragraph below is the historical 2026-10-04 checkpoint, not the current production disposition above.

Status: **implementation roadmap — Phase 0 BLOCKED (external gates only); Phase 1 LOCAL live acceptance PASS 2026-10-04 (observe -> one harmless move -> re-observe, cursor displacement proven; five defects found and fixed by the run — [acceptance evidence](evidence/phase1-live-acceptance-20261004.json)); Phase 1.5 EXECUTION-MODEL FOUNDATION IMPLEMENTED and ROLLED OUT TO PRODUCTION 2026-10-04 (store v1→v3 live migration, background browser LIVE_PRODUCTION smoke PASS, interactive gate fail-closed — [production rollout evidence](evidence/production-foundation-rollout-20261004.json)); REMOTE ENGINEERING READY 2026-10-04 (production approval integration LIVE_LOCAL PASS with token-only-in-`_meta` and UI-only remote decide, tunnel-client v0.0.15 acquired + supervised with control-plane config, RR10 closed for the exposed surface after a live-found off-display injection defect was fixed with before/after proof, RR12 monitor implemented and deployed — [remote approval evidence](evidence/remote-approval-e2e-20261004.json), [tunnel readiness](evidence/remote-readiness-20261004.json), [RR10/RR12](evidence/rr10-rr12-20261004.json)).** `PHASE_1_REMOTE_E2E` remains **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS_OR_UI** (no tunnel credentials, no authenticated developer-mode surface). Local engineering PASS; FUS environment-blocked; external ChatGPT gates blocked. Phase 0 entry: [Phase 0 final closeout](evidence/phase0-final-closeout.md); Phase 1 engine entry:…

The architecture is Bridge-first with **Background-by-default execution and Desktop-on-demand** ([Architecture](architecture.md) §5.8). Computer Use is the first major interactive feature; the background channel (managed browser, host shell) is its counterpart so long-running agents do not occupy the visible desktop by default.

Each phase builds the long-term skeleton it needs and nothing more. Phase 1 builds the daemon, policy and journal foundation that Computer Use itself requires, so Computer Use never ships through a temporary architecture.

## Phase 0 — Baseline, decisions and spikes

Goal: close the evidence gaps that the architecture depends on, before feature code.

Documents:

- [x] V2 architecture baseline.
- [x] Provider contracts.
- [x] Migration strategy.
- [x] Architecture review and revision (2026-10-02).

Upstream:

- [x] Identify CodexBridge upstream: `Fanch-hui/codex-bridge`, public `win` development branch, Apache-2.0.
- [x] Pin the exact upstream commit and audit language/stack/module boundaries: `win` / `v1.3.4`, `7844bb608a9a4e96ed09c084589b7825db77aa3e` ([audit](evidence/phase0-upstream.md)).
- [x] Record Apache-2.0 LICENSE/NOTICE obligations for each proposed reuse; no upstream module imported in Phase 0.
- [x] Build upstream unchanged: SwiftPM core + native service smoke PASS; `.app` Xcode build stalled and is **not verified**; documented tests report no test targets.
- [x] Fill the capability matrix ([Migration](migration.md) §4.2) and choose a reuse mode per module ([complete observed matrix](evidence/phase0-upstream.md)).
- [x] Upstream decision recorded: no source imported in Phase 0; per-module package/copy/vendor/no-reuse choices recorded; no Phase 1 item depends on upstream.

Spikes:

- [ ] Ingress: `tunnel-client` → Streamable HTTP MCP over Unix-domain socket → `codebridged` → a `ping` tool answered in a real ChatGPT developer-mode conversation. *(2026-10-04 attempt: every human-free step completed — binary deployed to the production vendor path, control-plane config surface + staged LaunchAgent ready, doctor validated; the real ChatGPT invocation could not be attempted even once because no authenticated ChatGPT surface, no tunnel credential and no usable API key exist on this machine (empirically verified: Codex CLI ChatGPT-OAuth tokens are 403-rejected by both api.openai.com and chatgpt.com; the user's Chrome is not automation-attached; the omp relay extension needs one manual Load-unpacked). Exactly three human/external actions remain, recorded with the single-step cutover plan — [attempt evidence](evidence/remote-e2e-attempt-20261004.json).)*
- [x] Lifecycle: `SMAppService` LaunchAgent with `KeepAlive`; quitting the app leaves the daemon running; daemon crash restarts — **real signed acceptance PASS** ([lifecycle](evidence/phase0b-launchagent.md)). This is bundled-topology evidence, now **HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY**; the production lifecycle is the external `DaemonInstaller` + launchd LaunchAgent ([production F2](evidence/phase0c-production-f2.md)). Re-verified incidentally on 2026-10-03: App register started launchd-owned daemon PID 38655.
- [x] TCC attribution — **CLOSED via the independent-daemon topology**: the production daemon is installed outside the app bundle, launchd-owned, and denied on all three Computer services under its own path-based TCC subject, while the App holds the grants; D (daemon child) is likewise denied. Full lifecycle + clean A/C/D matrix + persistence PASS ([production F2](evidence/phase0c-production-f2.md), [record](evidence/phase0c-production-f2-20261003T104731270Z.json)).
- [x] Daemon protected-root TCC — **SUPPORTED**: the production external daemon (launchd-owned, own TCC subject) reads ~/Documents, ~/Desktop and ~/Downloads under `Allowed (User Consent)` grants attributed to the daemon itself; access survives SIGKILL-restart and same-identity updates; `permission_denied: host_permission_required` guidance defined ([protected roots](evidence/phase0b-protected-roots.md), [record](evidence/phase0c-protected-roots-20261003T125243Z.json)).
- [x] Native host: actual launchd daemon ran shell, git, Docker Desktop **Server**, SSH and kubectl ([parent smoke](evidence/phase0-parent-smoke.json)); cwd `/`, captured native PATH/HOME, no Manager or container execution.
- [x] Lock-state behavior — **executed scenarios PASS** (2026-10-03): LOCK_UNLOCK PASS, SCREEN_SAVER PASS_AS_LOCK_COUPLED, DISPLAY_OFF_AWAKE modeled as a separate awake state (runs/daemon continue; Computer fail-closed via lock), SYSTEM_SLEEP PASS (willSleep/didWake + pmset cross-evidence, daemon survived, fresh frame required), FAST_USER_SWITCH **BLOCKED_NO_SECOND_USER** (single-user host; on_console=false fail-closed path model-verified in every window). Stale-frame invalidation, pending-action non-replay, controller epoch and geometry revalidation PASS across all scenarios ([lock-state results](evidence/phase0b-lock-input.md)). FUS remains blocked on environment, not waived.
- [ ] Widget approval feasibility (gates Phase 1 remote approval only): UI-only approval tool round trip plus an approval token delivered through tool-result `_meta` on the supported ChatGPT surfaces; no WebRTC required. *(Engineering complete 2026-10-04: the production approval contract delivers the token only in `_meta`, the UI-only decide tool round-trips through the real ingress, and every negative boundary is proven ([remote approval evidence](evidence/remote-approval-e2e-20261004.json)); the gate itself stays open until the round trip happens on the real ChatGPT surface with a human decision — BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS_OR_UI.)*
- [ ] Widget media feasibility (gates Phase 2 only): **2026-10-11 overall BLOCKED**, not a WebRTC FAIL. Real ChatGPT Web rendering/local DataChannel/UI-only echo PASS is preserved; **actual Web Widget to independent Mac peer complete-gathering bidirectional SDP/ICE, ICE/DTLS, DataChannel, sentinel/ACK and Widget closure acknowledgment PASS**. Trickle ICE is not tested. STUN, forced TURN, actual sandbox/CSP/Permissions-Policy, Desktop/Mobile and real cross-Widget capability negatives remain independently OPEN. [Real result and restoration](evidence/phase2-independent-mac-peer.md#real-chatgpt-web-to-independent-mac-peer-pass-and-restoration). **Independent Mac Peer Acceptance + Cleanup PASS / complete**: acceptance processes reaped, original configuration/13 tools restored, native and actual post-restoration ChatGPT health PASS (PID 24249, schema 3, remote_ai, tunnel running). OAuth readiness separately remains 503/GET-405. No media subsystem or fallback selected; Phase 1.6 FROZEN.

- Phase 2 network/security follow-up: [STUN and actual-host evidence](evidence/phase2-network-host-security.md). Public STUN UDP Binding and configured-STUN **local** independent-peer diagnostic PASS, not actual ChatGPT/separate-network coverage. Actual Web DevTools directly verifies Skybridge CSP header/directive presence, child Widget sandbox/allow, inner RTC/bridge/callTool availability and Permissions-Policy API results. Those subchecks PASS; complete inner/ancestor policies, Report-Only and violation conclusions remain OPEN. Render-only processes/artifacts cleaned; original config/13 tools restored, native health PASS (PID 46695, Tunnel 46701, schema 3). **Post-cleanup actual ChatGPT Remote Health PASS**, independently operator-confirmed: status ok, daemon 46695, remote_ai, Tunnel running, schema 3. This temporary host-security acceptance/cleanup round is COMPLETE, not the overall gate. Forced TURN, actual cross-network, Desktop/Mobile and real cross-Widget negatives remain OPEN/BLOCKED. Overall **BLOCKED**, fallback unselected; Phase 1.6 FROZEN. Untested Trickle ICE is not an additional gate absent contrary evidence.

Definitions:

- [x] App identity: stable bundle/signing identifiers and a real Team ID; Apple Development preferred for development, Developer ID Application also accepted. Signing is verified with the user-approved Team `HXAV5ALQQG` ([signed acceptance](evidence/phase0b-signing.md)). **F2 persistence PASS (2026-10-03):** App rebuild, daemon SIGKILL restart and same-identity daemon update preserved both the App grants and the daemon denials ([production F2](evidence/phase0c-production-f2.md)). **A positive Computer baseline established 2026-10-03**: real SCK capture (1800×1169), real application-scoped AX reads via NSWorkspace frontmost (TEST_GATE_REFINEMENT), and 1488 real hardware input events — [baselines](evidence/phase0b-tcc.md).
- [x] Host IPC v1 schema: `host`, `computer`, `approval`, `notify`; real Go/Swift UDS handshake and negative security/version paths passed ([IPC](evidence/phase0-ipc.md)); only the Phase 0 hello/health surface is implemented.
- [x] Store schema v1: projects, sessions, runs, provider_sessions, computer_sessions, events (`stream`, `seq`, `pos`), artifacts, policy rules, grants, approvals, `schema_version` ([transaction/reopen smoke evidence](evidence/phase0-store.md)).
- [x] Capability descriptors for the Phase 1 tools ([schema smoke evidence](evidence/phase0-capabilities.md)); definitions only, Computer tools remain unavailable in Phase 0.

**Phase 0 outcome (current, 2026-10-04):** all local executable gates PASS — upstream audit, native host, Host IPC, store schema, capability definitions, signing, external-daemon installer and launchd lifecycle, peer authentication, `DAEMON_COMPUTER_TCC_MUST_BE_NONE`, App TCC baseline, **F2 CLOSED** + persistence, protected roots SUPPORTED, lock / screen-saver / display-off-awake / sleep, and input-preemption safety with `TWO_CLASS_INPUT_TRUST_MODEL`. `FAST_USER_SWITCH` live is `BLOCKED_NO_SECOND_USER`; Secure Input live-enable is `NOT_RUN_BY_DESIGN` (it would suppress event delivery system-wide). Phase 0 overall stays **BLOCKED** on external gates only: real Secure MCP Tunnel / ChatGPT credentials and the real approval widget need an authenticated human surface. Production `computer.input` and `computer.observe`/`computer.act` remain **not implemented**; input stays fail-closed unavailable. Widget media is **DEFERRED only because it gates Phase 2**. Single current-state entry: [Phase 0 final closeout](evidence/phase0-final-closeout.md).

**HISTORICAL (Phase 0/0B, superseded):** the paragraphs below are preserved as the record of that pass. Their `PHASE_0_BLOCKED`, `F2 NOT CLOSED` and `ARCHITECTURE_AMENDMENT_REQUIRED` statements were resolved by the external-daemon production topology and are not current.

**HISTORICAL (2026-10-02 outcome):** upstream audit, native host, IPC, Store and capability definitions passed. Manual LaunchAgent restart and local MCP/widget smoke do **not** satisfy signed SMAppService or actual ChatGPT acceptance. F2 was an architecture blocker: a real daemon-owned harness captured with daemon-attributed TCC authorization; original App-grant causality is unknown ([TCC](evidence/phase0-tcc.md) §7). Signed protected-root retention, real lock/saver/sleep/FUS transitions and reliable physical preemption were unresolved; input stayed unavailable. Widget media is **DEFERRED only because it gates Phase 2**, not Phase 1. See [complete task status and prerequisites](evidence/phase0-closeout.md).

**HISTORICAL (Phase 0B, 2026-10-03):** **PHASE_0_BLOCKED**, F2 **NOT CLOSED**, Phase 1 **NOT READY**. The exact Apple Development identity is now valid after importing Apple's WWDR G3 intermediate; signed App/daemon/probe and real SMAppService lifecycle acceptance passed with user-approved Team `HXAV5ALQQG`. The real A/B/C/D/E matrix ran, but App ScreenCaptureKit is denied, AX returns `kAXErrorCannotComplete`, and listen-only input delivery is unproven. C/D requests resolve to TCC subject `com.codebridge.app`; separate signing identifiers do not establish independent authorization subjects. No signed daemon/harness Computer API success was observed, so a signed authorization leak and **ARCHITECTURE_AMENDMENT_REQUIRED** are not established. Effective App-only authorization and persistence remain blocked; actual ChatGPT/Tunnel acceptance remains **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**. No architecture redesign or responsibility-disclaimer implementation was made. [Current evidence and next acceptance steps](evidence/phase0b-closeout.md) preserve the earlier daemon capture finding without treating it as proof of signed App-grant inheritance.

**HISTORICAL (2026-10-03, end of continuous run):** APP_TCC_BASELINE **PASS** — Screen (real 1800×1169 capture, `Allowed`, authValue=2), Accessibility (**TEST_GATE_REFINEMENT**: NSWorkspace frontmost → application-scoped AXRole/AXTitle reads, 3/3; SystemWide AXFocusedApplication intermittent −25204/−25212 even when fully trusted — instrumentation-lifecycle and API-path-specific, not a grant failure), Input Monitoring (listen-only tap, 1488 physical hardware events, 0 injected, preflight true). F2 matrix: **C daemon leak OBSERVED** → **ARCHITECTURE_AMENDMENT_REQUIRED**; the bundled daemon (inside CodeBridge.app, `com.codebridge.daemon` signing identifier, launchd-owned, parent 1) received ScreenCapture `Allowed (System Set)` with authorization **subject com.codebridge.app** and completed a real capture. AX trusted and Input listen preflight also leaked. Persistence matrix, protected roots, lock/input transitions and Phase 1 were halted pending the user's architecture decision. External gates: tunnel not configured (binary missing, token file present but no authenticated ChatGPT surface) → BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS. No commit, no push; evidence appended, never overwritten.

**Latest state (2026-10-03, production F2):** **F2: CLOSED.** `INDEPENDENT_DAEMON_PRODUCTION` implemented and accepted: payload-signed install (SecStaticCode-verified, atomic), LaunchAgent `com.codebridge.daemon` at `~/Library/Application Support/CodeBridge/bin/codebridged` (PPID 1), SIGKILL/restart/update/uninstall lifecycle PASS, `DAEMON_COMPUTER_TCC_MUST_BE_NONE` guard live in daemon health (passive-only, fail-closed), production debug gate verified, peer auth rejects bundled-topology daemons. Clean matrix: A ALLOW/ALLOW/ALLOW; C DENY/DENY/DENY (own path subject); **D DENY/DENY/DENY (clean Screen-DENY restored)**. Persistence: App rebuild + daemon update + restarts, denials/grants preserved. SMAppService acceptance remains HISTORICAL_PASS_FOR_BUNDLED_TOPOLOGY. The gates still open at that time (protected roots, lock/saver/sleep/FUS, input preemption) were subsequently closed; the survivors are `FAST_USER_SWITCH` (environment) and the external ChatGPT/Tunnel + approval-widget gates (**BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**). Checkpoint commit `83d2419`.

**Protected roots (2026-10-03): SUPPORTED.** Documents/Desktop/Downloads all readable by the external daemon with per-root Files & Folders grants attributed to the daemon itself; persistence across restart and update verified; the `DAEMON_COMPUTER_TCC_MUST_BE_NONE` guard caught a real user-granted Screen permission mid-gate (removed by the user) and its stale-cache display bug was fixed and redeployed (health now performs a fresh passive boundary check). Those remaining local gates were subsequently executed and passed (lock-state, input preemption); external gates remain **BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS**.

**Lock-state gate (2026-10-03): executed scenarios PASS; FAST_USER_SWITCH BLOCKED_NO_SECOND_USER.** Real human-triggered transitions on the production topology; assertion-free observer; pending fixture P0 discarded in every window (no replay); fresh post-transition frames required and obtained; daemon guard safe throughout. DISPLAY_OFF_AWAKE is now a first-class state distinct from SYSTEM_SLEEP (user's AC no-auto-sleep policy and agent idle assertions identified separately — neither blocks explicit Apple-menu sleep). Subsequently closed by the input-preemption gate below; the external ChatGPT/Tunnel gate remains.

**Input preemption safety (2026-10-03): PASS.** DECISION: **TWO_CLASS_INPUT_TRUST_MODEL** — selfSynthetic (own PID + per-session `kCGEventSourceUserData` marker) vs nonSelfInput (everything else, all preempt/fail closed); implemented in `InputTrustModel.swift` with 9 unit tests and live-wired into the tap observer. Live evidence: 1279 physical events all preempt; 4 same-process marker events trusted (not preempted) while 2 co-occurring physical events in the same window correctly preempted; cross-PID unmarked helper events fail closed. Human-only resume, tap-failure, secure-input, no-replay, frontmost/focus/hit-test revalidation, protected-surface and IPC-loss fail-closed all PASS. *(These revalidation results are fixture- and live-read-level; per-event revalidation inside a production injector is a Phase 1 gate, not satisfied here — see the [closure review](reviews/2026-10-04-architecture-closure-review.md) R5.)* First synthetic injection performed only after explicit user consent; throwaway helper deleted; no input content recorded. `computer.input` remains **UNAVAILABLE_IN_PHASE_0** ([gate results](evidence/phase0b-lock-input.md)). Local Phase 0 remaining: FAST_USER_SWITCH environment blocker only; external gates BLOCKED_EXTERNAL_CHATGPT_CREDENTIALS.

Exit:

- ChatGPT → Secure MCP Tunnel → `codebridged` runs a real host command natively, without Manager or Docker.
- The daemon survives app quit; the Host IPC handshake works.
- The upstream decision is recorded, even if it is "not used".

## Phase 1 — Computer Use MVP (**highest feature priority**)

Goal: ChatGPT can safely observe and control the real Mac.

### Phase 1 gates — local vs remote

Phase 1 is one milestone with two separately reported gates. **Neither is claimed by this checkpoint.**

- **`PHASE_1_LOCAL_E2E`** (engineering gate): `local_mcp` and `local_ui` callers drive the same Policy and the same Computer semantics as the remote path — observe → act → observe through the daemon and CodeBridge.app on the real Mac, with every negative path failing closed. It needs no ChatGPT credentials and is what engineering proceeds against.
- **`PHASE_1_REMOTE_E2E`** (mandatory final acceptance gate): a real ChatGPT conversation reaches the daemon through Secure MCP Tunnel and completes `computer_observe` → `computer_action` → `computer_observe`, including a policy-ask that a real remote human approves through the opt-in approval-only widget and that resumes the original operation. **This gate is not satisfied by local substitutes and cannot be waived by a local PASS.**

Current status: `PHASE_1_LOCAL_E2E` **PASS (2026-10-04, [live acceptance evidence](evidence/phase1-live-acceptance-20261004.json))** on the execution-model foundation build: the App (Launch Services, all three grants) reported available; observe captured a real 1800x1169 SCK frame; the single harmless move was accepted and the cursor displacement verified by re-observation; the session closed with controller none and human hold; every capability event was journaled channel=interactive. The run also served as live regression coverage for the browser smoke (channel=background, real Chrome over the CDP pipe). Historical blocked record: — the production `observe`/`act` engine, broker, Host IPC operation path and MCP tools are implemented and their fail-closed paths are verified end to end over the real ingress ([engine evidence](evidence/phase1-local-engine-20261004.json)). Two bounded live acceptance runs (2026-10-04T05:13Z and the retry after the reported manual re-toggle, 05:32Z) stopped at pre-verification: the App's own environment report (App launched via Launch Services, PPID 1, signature-verified handshake) reads **screen_recording, accessibility and input_monitoring all denied**. The first run's "AX/Input granted" readings were misattributed — the probe children were TCC-responsible to Visual Studio Code (confirmed in the tccd attribution log), not to CodeBridge.app ([blocked-run evidence](evidence/phase1-live-acceptance-blocked-20261004.json), including the corrected required human action: the System Settings toggle did not land on the com.codebridge.app identity; a real prompt-and-approve or a fresh drag-in is needed). Exposure sequencing: `move` + `wait` only; click/drag/scroll/type/keypress answer `unsupported_action_kind`. `PHASE_1_REMOTE_E2E` **BLOCKED** — the `tunnel-client` binary and ChatGPT credentials/authenticated surface are absent, and the approval widget needs human UI. `FAST_USER_SWITCH` live remains `BLOCKED_NO_SECOND_USER`; that environment block is recorded and MUST NOT be weakened or silently skipped.

**LIVE_REMOTE_CHATGPT milestone (2026-10-05, [live evidence](evidence/remote-e2e-live-20261005.json)):** a real ChatGPT conversation invoked the production CodeBridge V2 custom MCP tools through the real Secure MCP Tunnel — real tunnel created in the authenticated Platform UI (workspace-associated), runtime key 0600, supervisor control-plane auth live with crash-restart recovery, developer-mode app created via the real ChatGPT UI with Connection=Tunnel. ChatGPT rendered the real daemon health (caller_class=remote_ai for the bearer path), and a browser_start attempt was blocked live by the real Policy gate with a durable remote_human pending approval; ChatGPT verbatim reported it cannot see the approval decide/list tools — the model cannot self-approve, live-proven. The full `PHASE_1_REMOTE_E2E` (observe→act→observe + the real widget click resuming the operation) remains open at the single human approval click and the RR12 lock/unlock observation.

Also still open: **production host-monitor coverage** (RR12) — the public notifications used by the passive observer do not by themselves establish a full screen-lock / screen-saver / fast-user-switch discriminator, so the production monitor for those transitions is a Phase 1 gate. **Status 2026-10-04: the production monitor discriminator is implemented, unit-proven (17 tests) and deployed in the production App ([RR10/RR12 evidence](evidence/rr10-rr12-20261004.json)); the live lock/saver transition observation remains a human action (lock/unlock requires the user's password; no substitute is counted).**

### 1A. Daemon foundation (only what Computer Use needs)

- [ ] `codebridged` skeleton with the Bridge kernel: ingress, caller classes, capability registry, dispatch, audit events.
- [ ] Runtime store and journal: V2 schema in Application Support; transactional state + event; per-stream `seq` and global `pos` (lifting V1 journal code).
- [x] Policy v2 minimum: verbs + selectors, allow/deny/ask, `once` / `session` / `always` scopes, approvals presented by CodeBridge.app plus an opt-in approval-only `remote_human` widget path (`once` / `session` only). No model-callable grant tool. *(Implemented 2026-10-04: durable approvals/grants with the frozen schema CHECKs, in-memory single-use approval tokens delivered only in tool-result `_meta`, UI-only `approval_decide`/`approvals_pending` MCP tools on the remote_ai server, Host IPC `approval.decision` for the local UI channel, menu-bar Approvals surface, startup fail-closed expiry — [remote approval evidence](evidence/remote-approval-e2e-20261004.json).)*
- [ ] Project registration probes TCC-protected roots and surfaces `permission_denied: host_permission_required` instead of opaque I/O failure.
- [ ] Session resolution.
- [x] `tunnel-client` supervision. *(Daemon-supervised child with per-launch bearer env, bounded doubling backoff, MaxRestarts with a 5-minute stable-run counter reset, control-plane tunnel-id/api-key-file configuration, `tunnel doctor` presence-only reporting; live-validated against the real v0.0.15 binary without credentials — [tunnel readiness](evidence/remote-readiness-20261004.json).)*

### 1B. Native computer engine (CodeBridge.app)

- [ ] Production `CodeBridgeComputer` module: promote the pure `SuspensionModel` / `InputTrustModel` / `InputClassifier` primitives out of the Spike target with their tests and no compatibility re-exports; `ProbeReport` and the tap/AX injection observers stay acceptance-only. *(Verified in the [closure smoke](evidence/architecture-closure-local-20261004.json).)*
- [ ] Passive host observer + `computer.state` reporter: `NSWorkspace`/`NSApplication` notifications plus `kCGSessionOnConsoleKey` only (no private keys; initial console presence is `unknown`), queued on a bounded FIFO 128 and not coalesced, overflow → disconnect/reset; reports `sessions: []` (never fabricates a session; does not revoke local input, since no injection path exists) — no new permission request, no input tap, no injection — with serialized reporting, ordered receipts and suspend-on-loss. *(Verified in the [closure smoke](evidence/architecture-closure-local-20261004.json).)*
- [ ] Menu-bar app skeleton and Host IPC client.
- [ ] Permission detection: Screen Recording, Accessibility, Input Monitoring; re-checked on use.
- [ ] Display enumeration and geometry; `geometry_generation` driven by display reconfiguration, sleep and lock.
- [ ] ScreenCaptureKit still capture with CodeBridge windows excluded; dimension and byte bounds.
- [ ] Frame stamping: `frame_id`, `arbiter_instance`, `controller_epoch`, `geometry_generation`; image-space → logical → global coordinate mapping (Retina).
- [ ] InputArbiter: controller state machine, epoch, lease, one input holder per host.
- [ ] Single serialized CGEvent injector with per-event revalidation and held-input release.
- [ ] Local physical-input preemption (listen-only event tap); `computer.input` unavailable if the monitor cannot run.
- [ ] Emergency stop: menu bar and global shortcut.
- [ ] App-scope enforcement with per-event pointer hit-test and per-key focused/frontmost-app checks; protected surfaces (CodeBridge windows, OS security surfaces, configured apps) are re-checked immediately before injection.

### 1C. Tools and end-to-end

- [ ] `computer_start`, `computer_observe`, `computer_action`, `computer_status`, `computer_stop`.
- [ ] Observations as MCP image content plus frame metadata.
- [ ] Action primitives: move, click, double_click, drag, scroll, type, keypress, wait; ordered batches stop on first failure; every batch cites `frame_id`.
- [ ] Metadata-only computer events in the journal.

Required E2E (real ChatGPT through the tunnel) — these are the `PHASE_1_REMOTE_E2E` criteria:

- [ ] observe → act → observe on the real Mac.
- [ ] permission denied and approval-required paths; approval can come only from explicit local UI action or the opt-in `remote_human` widget path; the model cannot approve.
- [ ] remote-started session can obtain a `once` / `session` approval through the approval-only widget without WebRTC.
- [ ] stale frame rejected after a controller change.
- [ ] resolution/arrangement change invalidates frames.
- [ ] physical mouse/keyboard use preempts the agent immediately.
- [ ] pointer and keyboard input into a protected surface or out-of-scope/focused app is rejected.
- [ ] screen lock / screen saver / fast-user-switch behavior matches the Phase 0 decision and cannot replay queued input after return.
- [ ] app quit and daemon restart leave `controller = none`.

Exit:

> A real ChatGPT conversation can observe, click, type, scroll and drag on the user's Mac through Secure MCP Tunnel — without Manager, Docker Client or public MCP infrastructure — and every negative path above fails closed.

Phase 1 exit review: re-check positioning against first-party ChatGPT Computer Use ([Architecture](architecture.md) §1.1).

## Phase 1.5 — Execution model foundation (background channel, Client visibility)

Goal: make the background/interactive execution model concrete without forking the runtime. Decision record: [execution model review](reviews/2026-10-04-execution-model-review.md); rules: [Architecture](architecture.md) §5.8.

Implemented (2026-10-04):

- [x] Store schema v3: `events.channel` (`background` | `interactive`) and `browser_sessions`; forward-only migration.
- [x] Channel-annotated journal: computer session events `interactive`, browser events `background`; no per-Run channel state.
- [x] Background browser: daemon-internal CDP-pipe engine (dedicated managed profile, `file:` refused), broker with `ask`-default fail-closed policy gate, `browser_start/navigate/status/stop` MCP tools, startup recovery and shutdown cleanup.
- [x] `runtime.health` channel-aware summaries (nonterminal ComputerSessions with controller/hold, browser sessions, guard, host reporting) + App menu-bar runtime status.

Deferred:

- [ ] Policy v2 verbs (`browser.browse`) replacing the computer-style `ask`/`allow` flag gate. Proposed with (profile, site) selectors: Phase 1.6 (P23).
- [ ] Managed-profile human login (visible login window) for SSO/MFA. Proposed: Phase 1.6 (P24).
- [ ] Browser downloads/uploads/clipboard/file-chooser handling; anti-bot/fingerprint considerations.
- [ ] Managed-profile data retention/clearing controls in the Client. Proposed as explicit profile deletion: Phase 1.6 (P23).
- [ ] Installer first-run permission guide UI (design recorded in the review; TCC is never automated).
- [ ] Usage statistics beyond journal-derived counts (provider-supplied token/cost metadata lands with Phase 3).

Exit:

> An agent can browse headlessly through the daemon with its own managed profile while a ComputerSession on the same Run still obeys every Phase 1 safety rule — one Run, one Journal, one Policy, two channels.

## Phase 1.6 — Browser fast execution and durable managed identity (**FROZEN contract; release gates remain OPEN**)

Goal delivered: fewer routine Main-Agent browser round trips, managed identity continuity and authorized credential reuse, without an in-daemon model, second runtime or weaker Policy. The [corrected B15.5 baseline](reviews/2026-10-05-b155-omp-session-latency-audit.md) and [final output-safe matched A20](evidence/phase1.6-p21-boundary-final-result.md) support architectural freeze. The withdrawn Fast Execution Plane stays withdrawn; P20/browser_executor remains Phase 3, not part of this freeze.

Contract authority: [2026-10-06 browser contract](reviews/2026-10-06-browser-contract-detailed-design.md). P21–P27 implemented contracts/architecture are FROZEN; P24/P25 correctness CLOSED, P26 acceptance PARTIAL. Production Keychain and TCC/Local Network/prompt release/environment proofs remain OPEN; freeze is not release readiness.

Frozen scope:

- [x] P21 FROZEN: compact scopable observations and exact observation-bound refs; source-bound editable-content exclusion across excerpts/names/context, no raw HTML/default screenshots/input or password values.
- [x] P22 FROZEN: typed target-cited batches, per-action identity/eligibility/origin/Policy checks, stale/transition stops, guarded native/contenteditable fill and observed custom combobox flow; explicit uncertain effects, no caller selectors/JS/coordinates.
- [x] P23 FROZEN: ephemeral/named profile lifecycle, one nonterminal owner, canonical BrowserSite Policy, request interception plus independent output gate; no named wildcard or network-sandbox/rollback claim.
- [x] P24 Slice 5 correctness CLOSED: `auth_required`/`login`, local_ui Open Login on the same profile, caller closure during login/starting, graceful close through headless blank initialization with a new epoch and normal Policy gates. Real qualified Chromium proves cookie continuity, exclusive processes and the native headed window (A16 PASS); see the [design acceptance evidence](reviews/2026-10-06-browser-contract-detailed-design.md#slice-5-native-window-acceptance). Production Keychain proof remains an OPEN RELEASE gate.
- [x] Credential vault (P27) implementation: store v5 metadata, install-id Keychain namespace, local credential IPC, `secure_fill` with exact-origin ancestry and an isolated-world guard, known-secret redaction. Slice 4 correctness is CLOSED at `996c97a` (implementation gate and merge gate CLOSED; merge-ready). The production-signed external codebridged Keychain proof is a RELEASE gate, not a merge blocker: it remains OPEN until a Developer ID Application identity builds and installs a current Slice 4 daemon through `build-app.sh` / `DaemonInstaller` and that process silently reads, updates and deletes an isolated item across a LaunchAgent restart. An Apple Development signature is not that proof.
- [ ] Spike: TCC attribution of the headed managed browser, denial of page permission prompts in every managed-profile browser, no background Keychain/Local Network prompt from either launch mode, one browser identity and OSCrypt key mode per profile so headed-login cookies survive the headless relaunch, and production-signed daemon Keychain access (P26, P27, F2).
- [x] P25 FROZEN / Slice 5 correctness CLOSED: acceptance-only CoreGraphics PID-scoped enumeration proves background navigate/observe/act has zero native on-screen windows, explicit local Open Login has one, graceful close removes it and resumed headless has zero. No new Accessibility grant, AX/UI scripting/image capture or universal macOS focus claim. P26 remains PARTIAL with OPEN external gates.
- [x] A20 PASS / FREEZE (2026-10-11): [output-boundary-corrected final matched rerun](evidence/phase1.6-p21-boundary-final-result.md), 7/7 complete, 46 semantic caller turns / 46 browser calls versus 115 historical eval calls (60.0% fewer call round trips); editable-content exposures and wrong-target effects 0. P21/P22/P23/P24/P25/P27 contracts and P26 architecture FROZEN; P26 acceptance PARTIAL, production Keychain OPEN / RELEASE, TCC/Local Network/prompt classification OPEN. Optional worker not rerun; no Phase 2/3 work.
- Historical post-control-repair A20: [7/7, 45-call FAIL](evidence/phase1.6-a20-final-result.md) preserved for the P21 output leak. Dedicated output repair `0466555` and runtime-evidenced resumed PID correction `fb7dc1c` precede the final security-valid rerun; no old benchmark record overwritten.
- Pre-repair A20 matched checkpoint (2026-10-11): **FAIL**, 2/7 completed, ordinary contenteditable/custom-trigger actions unavailable. [Original result](evidence/phase1.6-a20-matched-result.md) is preserved; [control-completeness repair](evidence/phase1.6-control-completeness.md) at `893fbb7` made those controls executable. Earlier diagnostic below remains historical evidence.
- A20 measured checkpoint (2026-10-11): **INCONCLUSIVE / NOT_READY_TO_FREEZE**. [Evidence](evidence/phase1.6-a20-benchmark.md): local Main-Agent diagnostic 39 turns, external worker incomplete; corrected B15.5 has 219 browser-driving calls, not 653. No matched-workload performance claim. P24/P25 Slice 5 correctness remains CLOSED; P26 PARTIAL and release gates OPEN. P21–P27 remain implemented/DRAFT, not frozen.

Order: event-capable pipe and output gate → BrowserSite/Policy and profile lifecycle → ref/batch contract → vault and human-login handoff. Never expose named profiles without complete Policy/output gates. The `browser_executor` slice follows in Phase 3 on the run core alone.

Exit proposal:

> 50–80 semantic turns is an unvalidated benchmark target, not a measured reduction from 650 (the B15.5 classifier included non-browser tools); named identities survive across sessions under BrowserSite authority; credential injection is exact-origin with no direct Secret/value echo and an explicit trusted-page confidentiality limit; permission prompts reach no daemon TCC subject; background does not surface a managed-browser window; codebridged has no model. Publication requires the detailed A01–A20 matrix, migration recovery, headed TCC/Keychain spikes and supported-build interception coverage.

## Phase 2 — Live preview and remote takeover

Goal: the user watches from the ChatGPT widget and safely takes control.

Prerequisite: the real supported-surface widget-media gate passes. If actual Widget WebRTC or tool-based signaling infeasibility is demonstrated, evaluate the frozen stateless rendezvous fallback before feature implementation (Architecture §12). Missing authenticated UI, credentials or unexecuted tests leave the gate BLOCKED; they do not justify the fallback. Current entry status: **BLOCKED** ([2026-10-11 investigation](evidence/phase0-webrtc.md#phase-2-entry-gate-investigation--2026-10-11)).

**2026-10-12 security checkpoint:** isolated first-use Widget host fencing and strict private ICE-file validation defects are fixed with failing-before/passing-after repros, MCP negative/race checks and compiled Mac-process/Widget local smoke. This is not real cross-Widget acceptance. Complete effective host policies/Report-Only/violations, actual Widget STUN/separate-network, legitimate forced TURN and Desktop/Mobile remain BLOCKED/OPEN with [precise dependencies and operator prerequisites](evidence/phase2-network-host-security.md#principal-engineer-entry-review--2026-10-12). Prior temporary exposure is closed; new production/Tunnel changes require fresh explicit authorization. No feature/fallback implementation; Phase 1.6 remains FROZEN.

- [ ] Preview capability in the computer engine (same capture pipeline).
- [ ] View/control grants minted by the daemon, delivered in tool-result `_meta`, bound to the ComputerSession and widget instance.
- [ ] UI-only signaling tools through the tunnel.
- [ ] STUN; TURN with locally minted time-limited credentials.
- [ ] Adaptive resolution / FPS / bitrate; pause when the widget is hidden.
- [ ] ChatGPT Computer widget: Pause, Take over, Resume agent, Stop.
- [ ] Remote human input through the data channel into the arbiter (`controller = human(remote)`).
- [ ] Reuse the Phase 1 `remote_human` approval channel; adding live preview/control must not widen its scopes or trust level.
- [ ] Loss of the human link → `controller = none`, never back to agent.
- [ ] Resume requires a human action; old frames are invalid by epoch.

Exit:

> Human and agent never inject input concurrently, preview failure never affects model control, and no Manager or stateful public service is involved.

## Phase 3 — Runtime and agents on V2

Goal: long agent work runs under `codebridged` with the same Session, Policy and Journal as Computer Use.

Lift from V1:

- [x] RunManager state machine, concurrency, cancellation, timeouts (V2 Run Core).
- [x] Backend subscriptions and cursor replay over the V2 journal; host/client completion UX remains below.
- [x] OMP, Codex and OpenCode as AgentProviders (launch code + session adapters merged); ordinary provider/continuation acceptance retained.
- [x] Sensitive-path, patch and checkpoint file tools behind Project.

Add:

- [x] ProviderSession binding from live output; resume as a new Run on the same ProviderSession.
- [x] Process identity and orphan handling; all current providers intentionally report reattach=false (D10).
- [x] Autonomy modes per provider; `agent.start` granted per autonomy ceiling.
- [x] `agent_start`, `agent_status`, `agent_result`, `agent_cancel`, `runs_list`; UI-only `events_wait` backend.
- [x] Browser executor isolated qualification and default-disabled production integration (P20-R): exact DeepSeek/medium native Provider→RunManager→broker→signed Chromium→independent DOM/POST PASS; lifecycle/authorization/SIGKILL cleanup retained. Exact `b6a78d5` is deployed with original B/Tunnel/schema6 and role disabled; Session-close drainage plus pinned/unpinned exact retirement are live. Zero-inference current operator-model binding and signed isolated future-flags projection PASS; restricted production activation remains separately unapproved and must bind one Session/site/ephemeral profile/Run, exact human Grants, retained OMP18.10/Chromium, login-keychain prompt STOP and emergency retirement. D-a synthetic PASS; D-b PARTIAL/nonblocking; C-widget and credential incident independent OPEN. [Native evidence](evidence/phase3-p20-deepseek-native-20261017.md), [production/activation gate](evidence/phase3-p20-activation-production-20261017.md), [operation contract](p20-role-activation-qualification-20261017.md).
- [x] Completion delivery engineering PASS; deployed in `4f0a6c6`, actual empty production inbox verified. Signed-App retention/cursor replay retains isolated evidence; real ChatGPT events_wait/Follow-up and OS banner remain separate OPEN gates ([engineering](evidence/phase3-runtime-delivery-20261016.md), [production](evidence/phase3-integrated-production-20261016.md)).
- [x] Read-only Runtime inspector: signed-App IPC/isolated UI PASS; deployed in `4f0a6c6`, actual production menu and successful empty Run snapshot verified. Conversation/Activity/Artifacts/Computer/Raw are persisted local inspection, not execution ([engineering](evidence/phase3-runtime-inspector-20261016.md)).
- [x] Trusted native history deployed with actual Inspector controls accessible; production has no Run, so populated OMP/Codex/OpenCode paging retains isolated signed IPC/AppKit evidence, not invented production rows. Bounded revision-fenced ProviderSession projection is partial/unavailable/stale-aware, not complete or exact per-Run; hidden reasoning excluded ([evidence](evidence/phase3-native-history-20261016.md)).
  - [x] Native presentation contract and adapter projection completed previously; the trusted readonly reader/UI now implements it without a Runtime transcript store or remote history endpoint ([contract](provider-contracts.md#native-intermediate-conversation-presentation)).
- [x] Bounded local raw-event retention (7 days, 4096 records, 16 MiB; hidden reasoning excluded).
- [x] One-time read-only import of V1 `runs.db`, without permissions/process ownership.
- [x] Evaluate Codex `app-server` for approval routing (D7); evaluation complete, approval mapping intentionally unsupported until authority semantics are proved.

Exit:

> Long work survives ChatGPT/tunnel/UI disconnection. After a daemon restart, durable state is recovered and orphan execution is reconciled as interrupted, not transparently resumed; continuation requires a supported new Run. The model never polls.

## Phase 4 — Orchestration (minimal)

Goal: cross-provider work without CodeBridge re-implementing multi-agent protocols.

- [ ] Run tree: `parent_run_id`, `role`; children created by `agent_internal` callers are linked automatically.
- [ ] Permission attenuation and budget inheritance across the tree.
- [ ] ModelPolicy across multiple concrete roles; a generic role table is deferred until a second demonstrated role, not required by the single-role P20 slice.
- [ ] BudgetPolicy: wall-clock, token and cost ceilings.
- [ ] Cross-provider correlation in the journal.
- [ ] OMP-first orchestrator working through CodeBridge tools.
- [ ] Decide on CodeBridge-native TaskGraph / ReviewLoop only with evidence (D4).

Exit:

> A project routes planner / coder / reviewer / operator roles to different providers and models without Bridge kernel changes.

## Phase 5 — Local ↔ Cloud handoff

Goal: work continues while the laptop sleeps, without making CodeBridge a cloud platform.

- [ ] Git-based checkpoints on private refs, prepared incrementally while awake.
- [ ] Untracked-file allowlist; sensitive paths excluded.
- [ ] Define CloudProvider from the first real integration (D1).
- [ ] Codex Cloud path: push checkpoint branch → `codex cloud exec` → status → `codex apply` diff as artifact.
- [ ] Continuation chain: new Run `kind = cloud`, `continues_run_id`, single writer.
- [ ] Explicit local apply into a new branch/worktree; conflicts surfaced, never silently resolved.

Exit:

> A run hands off to one real cloud provider and returns a diff that the user applies locally without overwriting local changes.

## Phase 6 — Additional platforms

- [ ] `codebridged` on Windows and Linux.
- [ ] Windows ComputerProvider.
- [ ] Linux X11/Wayland ComputerProvider.
- [ ] Platform permission models mapped to the same verbs.

## Phase 7 — Optional sandbox execution

- [ ] Sandbox as an autonomy/environment capability of agent and shell tools.
- [ ] Docker / VM isolation with explicit capability differences from the native host.
- [ ] Never the default personal developer environment.

## Phase 8 — Fleet (only with demonstrated demand)

- [ ] Optional outbound fleet connector.
- [ ] Inventory, health, version metadata.
- [ ] Managed policy layer that can only restrict.
- [ ] Never in the request data path.

## Work explicitly stopped on the mainline

- public Manager MCP ingress;
- mandatory VPS;
- Caddy/Nginx MCP routing;
- self-built OAuth ingress for the personal path;
- Docker Client as the default Mac execution environment;
- Manager→Client gRPC routing as the personal execution path;
- model-callable permission grants;
- duplicating mature desktop/updater/credential features that a pinned upstream already provides;
- adding agent adapters only to increase adapter count.

## Priority rule

When priorities conflict:

1. correctness and security;
2. long-term maintainability of the boundaries in [Architecture](architecture.md) §19;
3. upstream syncability;
4. Computer Use;
5. Runtime durability;
6. orchestration;
7. cloud handoff;
8. additional platforms;
9. fleet.

## Verification

Parent verification is recorded in [architecture-closure-local-20261004.json](evidence/architecture-closure-local-20261004.json) (2026-10-04; temporary signed App + isolated external LaunchAgent; **production service unchanged**).

Executed PASS:

- `make fmt-check`; `go test ./...` (17 packages + 9 no-test); `go vet ./...`; `go build ./...`; `make build-daemon`; `go run ./cmd/store-smoke` (v2 + report/dedup/loss); `go test -race ./internal/hostipc ./internal/daemon ./internal/runtime`.
- `swift test` — 35 IPC + 30 Computer = 65 tests, zero failures; explicit `swift build -c release` and `build-app.sh` release build PASS; signed App + payload (Apple Development, Team `HXAV5ALQQG`) strict/deep verification; `bash -n` scripts. (Two pre-existing `AXBaselineDiagnostic` warnings remain.)
- Isolated installer: fresh install and update PASS, daemon `PPID 1` at a real external path; an injected logs-path regular-file failure **after** binary/plist swap cleaned binary, plist and job — PASS. (**Not exercised:** existing-version rollback, bootstrap failure, crash-atomic multi-file install.)
- Signed App with hostile env identity overrides (`hostile.invalid`/`BADTEAM`) — overrides ignored, real App report accepted and persisted (RR11 resolved at runtime).
- EOF → host suspended and permissions `unknown`; App restart → fresh UUID, `seq 1`; own external daemon SIGKILL → launchd `KeepAlive` restart and App EOF/reconnect → fresh UUID, `seq 1`; external daemon all three TCC preflights false across restarts.
- Host journal contiguous (3 report UUIDs + disconnect/recovery); state params validated as a real Swift report against Draft 2020-12 with a UUID format check.
- Local MCP actual initialize / tools/list / health over the Unix HTTP socket as `local_mcp` — PASS. **This is not `PHASE_1_LOCAL_E2E`.**
- Cleanup: the run-owned acceptance App/helper/scripts/db/logs/baseline repros were removed; the committed JSON retains the actual evidence. The production service/job was unchanged.

Explicitly **not** exercised: input, capture, permission requests, TCC-db mutation, lock/sleep/user switching, remote ChatGPT. The temporary App's passive Screen check was denied while AX and Input were granted — **not** a full App allow-three reacceptance and no regression of the historical F2 evidence. No ComputerSession existed in the live smoke. No menu-bar visual inspection. `git diff --check` was **not run** for this record; final staging covers only task files.

Still pending (not covered above): Phase 1 injection-scope gate (RR10) — **closed for the exposed action surface 2026-10-04 (live campaign, defect RR10-D1 found and fixed with before/after live proof; keyboard-action validation remains unexposed by design)**; host-monitor coverage (RR12) — **implemented, unit-proven and deployed; live lock/saver transition observation is the remaining human action**; production `observe`/`act` — superseded by the live acceptance and the production ask-gate smoke; **remote E2E remains blocked on external ChatGPT credentials/UI; the approval widget path awaits the real surface ([remote approval evidence](evidence/remote-approval-e2e-20261004.json))**.
