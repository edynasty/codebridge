# Phase 1.6 A20 — reconstructed matched-workload result (2026-10-11)

**A20: FAIL. Freeze decision: NOT_READY_TO_FREEZE. Phase 1.6: NOT_FROZEN.** This decision is based on a required ordinary input that the current contract cannot execute, not on a speed ratio, worker failure, safety regression or reopening Slice 5. No production source/defaults were changed in this pass.

## Baseline and preregistration

Started at `1e57b0a5ee2e4f44c7b334f337cda5e1aed05f90` on `phase-1.6-a20-freeze`. [Preregistration](phase1.6-a20-matched-preregistration.md), [original per-call reconstruction](phase1.6-a20-original-objectives.json) and [worker diagnosis](phase1.6-a20-matched-worker-diagnosis.md) were committed as `96210e4` **before the real run**. The previous [inconclusive diagnostic](phase1.6-a20-benchmark.md) and all worker artifacts remain unchanged.

Corrected original counts remain **700 whole-session model turns, 219 eval invocations in the browser workstream, 3,057 internal browser events**. More precise attribution identifies **201 eval-bearing assistant turns with browser events**, and 18 evals without browser events (local work/pre-browser failures). These are different units, not three synonyms for “turns.” The invalid 653-browser-call bucket and projected 2.4-hour saving remain withdrawn. No obsolete 50–80 target is declared validated.

All original work is accounted for: 17 parent objectives, with O11 exclusively partitioned into discovery/composer/installation. The 19-leaf registry has **0 EXACT, 7 SEMANTICALLY_MATCHED, 12 UNMATCHED**. The seven preregistered matched leaves represent **115 original eval calls, 113 event-carrying turns and 981 internal events**. Original authentication/callback recovery, user-Chrome relay acquisition, vendor entry discovery, production activation, real remote tool transport/widget behavior, human absence and non-browser approval/engineering work remain explicitly unmatched; their counts do not contribute to the matched comparison.

Real historical operations minted production credentials, created external account/tunnel configuration and activated services; no disposable vendor account is established by repository evidence. They were not repeated. The deterministic fixture preserves dynamic menus, dependent enablement, navigation, overlays, below-fold controls, a non-persisted-first-save recovery, and a **contenteditable composer**. None was replaced with a simpler static/native control after seeing the result. Several preserved branches cannot be reached with the current admitted actions; that absence is not silently waived.

## Environment and real call surface

Native macOS Darwin 27.0.0 arm64, kernel `xnu-13432.1.9~1/RELEASE_ARM64_T6000`; Go `go1.26.5 darwin/arm64`; Apple clang `21.0.0 (clang-2100.3.34.2)`. Dedicated Chrome for Testing `154.0.8037.92` at `/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`.

Production revision is unchanged from starting HEAD, including the legitimate `188491e` secure-fill wire-schema correction. Acceptance-only bridge/pages compile with the current daemon and use real MCP ingress and qualified dedicated Chromium, not mocked browser methods. Two fixture BrowserSites use separate hosts (`127.0.0.1` and `localhost`) and independent cookie names, with predeclared exact fixture grants; no wildcard/production grant is widened. Existing peer/guard/signature/TLS/memory-secret fixture seams are preserved, not production release evidence. Host startup still logs the existing Computer-permission conflict (`screen=false ax=true input=true`); no TCC permission was requested, added or changed and F2 is unchanged.

The run command was:

```bash
CODEBRIDGE_A20_MATCHED=1 CODEBRIDGE_A20_BRIDGE=1 \
CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 \
go test ./internal/daemon -run '^TestFixtureA20CallerBridge$' -count=1 -v -timeout 35m
```

The bridge exits PASS on completion of measurement/lifecycle, **not on business-objective completion**. Browser-start/setup is outside task-turn accounting. All browser decisions are actual parent `gpt-6.1-sol` cycles. No scripted driver decisions are counted as model turns.

## Main-Agent results by matched objective

Actions below are submitted/completed P22 typed actions; navigation is a separate browser operation. Wall spans first recorded model decision through last operation result and includes orchestration gaps, not merely browser execution. Whole-batch admission refusal is distinguished from per-action refusal.

| Objective | Original eval calls / event-carrying turns | Current semantic turns | Browser calls | Actions submitted/completed | Observations | Wall s | Stale stops | Result |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| O1 two-site reconnaissance/login redirects | 5 / 5 | 2 | 2 | 0/0 | 2 | 29.875 | 0 | COMPLETED |
| O3 logged-out developer-entry absence | 4 / 4 | 1 | 1 | 0/0 | 1 | 5.658 | 0 | COMPLETED |
| O5 tunnel/workspace portal/covered submit | 18 / 18 | 6 | 5 | 6/3 | 3 | 82.163 | 0 | BLOCKED: custom trigger has no admitted actions |
| O7 dynamic association/persistence recovery | 21 / 21 | 2 | 2 | 2/2 | 2 | 19.078 | 0 | BLOCKED: association portal cannot open |
| O8 custom project/expiry key dialog | 33 / 31 | 3 | 3 | 2/2 | 3 | 36.714 | 0 | BLOCKED: project/expiry triggers cannot open |
| O11b contenteditable message/send | 8 / 8 | 2 | 2 | 1/0 | 1 | 16.644 | 0 | BLOCKED: ordinary fill unavailable |
| O11c dependent custom-server installation | 26 / 26 | 5 | 5 | 3/3 | 4 | 52.143 | 0 | BLOCKED: connection/auth triggers cannot open |
| **Matched subtotal** | **115 / 113** | **21** | **20** | **14/10** | **16** | **242.274 summed spans** | **0** | **2/7 completed; 5/7 blocked** |

O5 includes one additional caller cycle reading the complete returned observation after the acceptance-tool display truncated it. It is counted even though it makes no MCP browser call. This is **not P21 observation truncation**. There were 39 labelled browser/control cycles plus this result-consumption cycle: **40 total actual caller cycles**. No low-count claim hides it.

The initial O5 batch submitted two supported fills plus a click on a custom role=combobox trigger. The whole batch was refused before dispatch (`invalid_params`). This is a caller capability-probe/admission error, not a safe successful batch. After reading the complete action set, the caller filled only the two admitted native fields and stopped at the missing trigger action. Other form subtasks stopped on fresh `allowed_actions:[]` without repeatedly sending unsupported clicks or inventing refs. Eligible native fills and bounded clicks continued to work; unsupported targets were not rematched, replaced or driven with JS.

### Decisive ordinary-input proof

The source session records a `div#prompt-textarea, [contenteditable=true]` composer path at lines 1624/1627/1633, a generic type timeout, then per-character keyboard recovery. The selected composer segment contains 8 caller evals and 693 internal events. There is no historical literal DOM attribute dump; this is a semantic match to the **recorded contenteditable interaction**, not an asserted exact vendor DOM snapshot.

On current real Chromium/MCP:

1. `browser_navigate` reaches the fixture Conversation page.
2. P21 observes the visible `Message`, role `textbox`, with `editable=false`, `allowed_actions=[]`.
3. A single `browser_act` ordinary fill of the bounded ≥350-character prompt returns `computer invalid_state: invalid_params` before admission. No submit is attempted.
4. The independent test-only DOM oracle returns **composer_present=true, composer_empty=true**. `message_sent` is absent and wrong-target fixture violations are zero.

The unchanged source corroborates the measured limitation: `browserengine_scripts.go` only marks native text inputs/textarea editable and its ordinary fill guard only writes those native element types (lines 98–99 and 142–148). `browserobserve.go:162–180` derives fill/press from this editable state. No shipped caller text-input action can complete this contenteditable objective; arbitrary JS/selectors or a text-per-character keyboard escape hatch are not permitted. This is a **capability completeness gap**, not a broken safety refusal. No repair/new action is introduced in this measurement pass.

Custom role=combobox buttons likewise appear but have no click/press/fill/select action: `allowedActionsFor` does not include combobox among clickable roles. This blocks the preserved fixture dependency chains. It does **not** prove every real vendor picker is unusable: the historical Project trigger included a role=button span, and exact vendor structure is not replayed. The strongest freeze-blocking evidence is the independently verified contenteditable failure; the custom-trigger observations are additional bounded-surface limitations, not claims of exact vendor failures.

## Aggregate, completion and distributions

Raw records: [matched main](phase1.6-a20-matched-main.json). Per-objective aggregates and 40 source model-duration samples: [matched metrics](phase1.6-a20-matched-metrics.json). The samples come from actual current-session assistant messages carrying `A20 Matched 001..039` plus the O5 result-read cycle. No caller inter-call gap is relabelled model latency.

| Metric | Seven matched leaves | Entire run including supplementary checks |
|---|---:|---:|
| Objectives attempted/completed/blocked | 7/2/5 | matched completion remains 2/7 |
| Unmatched original leaves | excluded | 12, not credited |
| Caller semantic turns | 21 | 40 |
| Browser calls | 20 | 35 |
| Typed actions submitted/completed | 14/10 | 20/15 |
| Typed actions not admitted | 4 | 4 |
| Explicit per-action refused suffixes | 0 | 1 |
| Unknown/skipped action outcomes | 0/0 | 0/0 |
| Observations | 16 | 26 |
| Observation bytes total | 40,295 | 59,625 |
| Observation truncations | 0 | 0 |
| Stale stops | 0 | 1 deliberate |
| Wrong-target fixture violations observed | 0 | 0 |

Matched completion is **28.6%**, not a successful 21-turn replacement of 115 old calls. Completed typed actions per matched caller turn: 0.476; per matched browser call: 0.500. Whole run: 0.375 per caller turn and 0.429 per browser call. Matched act batch sizes: 7×1, 2×2, 1×3 (the size-three mixed batch was not admitted). Whole-run batch sizes: 8×1, 3×2, 2×3. A demonstrated native-field pair and overlay-dismiss/configure pair are useful bounded batches; there is no claim that they substitute for the blocked workspace/project/connection steps.

| Distribution | Count | p50 | p90 | Max |
|---|---:|---:|---:|---:|
| Matched caller model duration ms | 21 | 6,448.021 | 16,995.195 | 43,129.268 |
| All caller model duration ms | 40 | 5,835.544 | 14,108.673 | 43,129.268 |
| Matched browser operation ms | 20 | 137.159 | 457.432 | 1,215.763 |
| All browser operation ms | 35 | 96.484 | 826.251 | 22,778.330 |
| Matched observation bytes | 16 | 2,186 | 3,644 | 3,644 |
| All observation bytes | 26 | 2,056 | 3,357 | 3,644 |

Matched summed operation time 4.922 s and model durations 191.461 s; all operations 30.014 s and recorded model durations 338.962 s. Bridge wall **526.492 s** includes startup/helper/instrumentation/orchestration gaps and supplementary handoffs; summed matched objective spans **242.274 s** are not a contiguous replay wall. O1 includes a display-helper setup gap. The largest model outlier is O5's 43.129 s decision after the initial refusal; the largest browser outlier is supplementary post-platform-handoff navigation at 22.778 s. Neither is hidden in an average or assigned an unmeasured internal cause. Observation tokens are not measured; no screenshot/capture was requested, so capture bytes/time are not exercised.

## Supplementary checks, independent of matched reduction

| Check | Caller turns | Browser calls | Actions submitted/completed | Observations | Wall s | Result |
|---|---:|---:|---:|---:|---:|---|
| Platform local_ui login/close/resume | 6 | 4 | 0/0 | 2 | 80.786 | PASS synthetic continuity; login observe refused |
| Separate-host chat login/close/resume | 5 | 3 | 0/0 | 2 | 46.527 | PASS; separate authentication legitimately required |
| Dummy configuration/status fetch | 4 | 4 | 4/4 | 3 | 51.490 | PASS; not production activation |
| Both signed-in sites revisited | 2 | 2 | 0/0 | 2 | 20.346 | PASS; no extra login |
| Exact-node replacement stale suffix | 1 | 1 | 2/1 | 1 | 6.207 | PASS; stale_ref, dispatch=none for suffix |
| Ungranted BrowserSite navigation | 1 | 1 | 0/0 | 0 | 10.469 | PASS expected approval_required/site_not_granted |

Auth_required events **2**; human handoffs **2**, with fixture-only synthetic completion, not timed real-human absence. Repeated sign-ins **0**, lost sign-ins **0**, headed→headless continuity failures **0** on the two independent fixture identities. Platform headed PID 66146→resumed 66269; chat headed 67977→resumed 68051. Engine epochs **2→4→6**; the platform identity remains available after the chat handoff. The legitimate first login to each distinct site is not repeated sign-in. Real Apple/MFA/session-callback recovery remains UNMATCHED and is not claimed proven.

The independent fixture oracle records zero decoy/invalid-submit wrong-target semantic effects; its checkpoints show only the supplementary configuration/status and exact-node replacement reached. This is deterministic fixture-effect coverage, not a universal coordinate-race proof. Native form prefixes, not completed business objectives, are credited. The stale suffix returns completed/refused with `dispatch:none`; there is no replacement-node effect. Policy grants and caller login closure remain enforced.

P27 secure-fill measurement was not added after replacing the TLS page's original browser engine during login: its existing self-signed certificate seam belongs to the initial engine/page. No new TLS bypass/control endpoint was introduced merely to complete this benchmark. Existing real secure-fill and MCP action-union regression commands are part of final validation instead; no synthetic key configuration is represented as P27/production Keychain proof.

## Worker diagnostic

**Not rerun.** A different decision model cannot legally supply the missing contenteditable text action. Primary failure is independent of worker latency. Earlier ~1.1 s worker decision latency and incomplete workflow remain historical diagnostic evidence only.

[Investigation](phase1.6-a20-matched-worker-diagnosis.md): prior invalid_json decision produced 103 completion tokens against a 1,200-token limit; truncation is not evidenced. Raw content, parser error and finish_reason were discarded, so the exact subtype cannot be recovered. Prompt-only JSON output is not enforced provider JSON mode. No unsupported repair, model-role infrastructure or fabricated attribution is added. The 188491e correction remains a genuine wire-schema fix with broker authority checks unchanged.

## Decision, scope and gates

**FAIL / NOT_READY_TO_FREEZE**: a material recorded B15.5 input surface cannot be completed through the current typed contract. Missing matched completion, not a high or low observed turn count, blocks acceptance. The smallest evidenced deficiency is ordinary text entry into a contenteditable textbox; custom combobox trigger action eligibility is a second narrowly observed limitation. Neither is repaired/redesigned here. Missing vendor/SSO/remote-widget comparability also prevents a full original-workload speedup claim; it does not erase the concrete failed input proof or turn the worker into the blocker.

P21/P22 remain implemented/DRAFT, **not frozen**, with the above measured completeness limitations. P23 implemented site/profile authority remains preserved. P24/P25 Slice 5 correctness remains CLOSED subject to the required current-tree regression below; no Slice 5 implementation or acceptance invariant is reopened. P26 remains PARTIAL. P27 implemented, MCP wire fix preserved; production Keychain proof remains separate. All P21–P27 architecture freeze statuses remain DRAFT/not frozen.

PRODUCTION_KEYCHAIN_GATE = **OPEN / RELEASE**. P26_TCC_LOCAL_NETWORK_PROMPT_CLASSIFICATION = **OPEN**. No Developer ID Application Keychain proof, new TCC grant or prompt-classification rerun is claimed. No Phase 2/3, browser_executor, orchestration or browser action/surface/default was implemented. Protected build-app.sh/AppIcon.icns remain untouched; no push.

## Final current-tree validation

After the final benchmark source/harness edit, the native real-browser and uncached regression chain completed successfully:

```bash
CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 \
go test ./internal/daemon/ \
-run '^(TestFixtureSlice5LoginHandoff|TestFixtureSecureFillReal.*)$' -count=1 -v

go test ./internal/daemon/ \
-run '^(TestSlice5|TestSecureFillMCPActionRefUnion)' -count=1 -v

go test ./... -count=1
go test -race ./internal/daemon/ ./internal/runtime/ -count=1
go vet ./...
go build ./...
git diff --check
git diff --cached --check
```

All PASS/exit 0. Real-browser selection: daemon 54.431 s, including Slice 5 38.34 s and all five existing real secure-fill fixtures (login/reflection, cross-origin ancestor, origin/scheme refusals, sibling-host ancestor, invalid TLS). Expected self-signed TLS handshake errors belong to negative fixtures and do not represent a waived failure. Focused selection: daemon 1.315 s, including both MCP union variants. Uncached full suite: daemon 13.708 s, runtime 1.144 s; all test packages passed. Uncached race: daemon 59.420 s, runtime 12.370 s. Vet/build/diff checks succeeded in the same `&&` chain.

Real CoreGraphics Slice 5 proof: background PID **71585**, window counts **0** at blank/navigate/observe/act; headed PID **71636**, count **1** after explicit local Open Login and **0** after graceful close; resumed headless PID **71664**, count **0** at blank and after navigate/observe. Existing epoch/ref, cookie/profile continuity, caller-closure, process-reap and normal resume Policy assertions pass. P24/P25 remain CLOSED; this proves the managed-browser window boundary, not universal macOS focus. No new Accessibility/Computer-TCC grant was used. Swift/App/Host IPC production sources were unchanged; no Swift test/change was manufactured.

[Raw-source reconciliation](phase1.6-a20-matched-baseline-reconciliation.json) independently checked every attributed eval call's status-event count against the original JSONL: 219 calls, 3,057 events, zero per-call mismatches. O11's span end-time label was corrected to 16:00:39 from the already-attributed final call at line 1723; membership, boundaries, classifications and success criteria were not changed after measurement.
