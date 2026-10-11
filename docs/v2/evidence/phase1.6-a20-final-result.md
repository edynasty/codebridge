# Phase 1.6 A20 — final post-repair preregistered rerun

2026-10-11. **A20: FAIL. FREEZE_DECISION: NOT_READY_TO_FREEZE. PHASE_1_6: NOT_FROZEN.**

All **7/7 preregistered matched business objectives completed** through the repaired real MCP contract. Matched browser round trips fell from 115 historical eval invocations to 45 current browser calls; wrong-target effects remained zero. The freeze blocker is a different, directly observed **P21 output-boundary defect**: the returned contenteditable-composer observation includes the exact entered text in `text_excerpt`, contrary to the documented exclusion of contenteditable contents. Numeric improvement and business completion do not waive that invariant. No production repair, contract relaxation, workload change, default tuning or Phase 2/3 work occurred in this measurement pass.

## Baseline, branch and preservation

Measured commit: `893fbb71ef61d5c989a6f10d580247b7d439ba8c`; branch `phase-1.6-a20-final-rerun`, created directly from the accepted repair, preserving the A20 ancestry. Preregistration commit: `96210e4e6076c3009471cb12df0f70cac0d56ec6`.

The [preregistration](phase1.6-a20-matched-preregistration.md) is unchanged from its committed registration. The [attribution](phase1.6-a20-original-objectives.json) retains call membership, counts and classifications; its already-accepted O11 end-time label correction is the only difference from registration (`15:59:41` → `16:00:39`), not a workload change.

Authoritative corrected B15.5 baseline: **700 whole-session model turns; 219 eval calls in the browser workstream; 3,057 internal browser events**. Of those evals, 201 carry browser events and 18 do not. The 653-browser-call bucket and projected 2.4-hour saving remain withdrawn. The 50–80 target is not mechanically applied or declared validated.

Recomputed from committed per-call attribution: O1/O3/O5/O7/O8 use their complete objective calls; O11b uses source lines 1624–1645, O11c 1648–1723. The seven matched totals reconcile to **115 eval calls / 113 browser-event-bearing turns / 981 internal events**. Seventeen parent objectives remain reconstructed as 19 exclusive leaves: 0 EXACT, 7 SEMANTICALLY_MATCHED, 12 UNMATCHED. Unmatched relay acquisition, real SSO/callback failures, vendor discovery, production activation, remote tool/widget transport, human absence and engineering/approval work remain excluded—not reclassified after execution.

Preserved history:

1. [Initial diagnostic](phase1.6-a20-benchmark.md): INCONCLUSIVE.
2. [Pre-repair matched run](phase1.6-a20-matched-result.md): FAIL, 2/7 business completion.
3. [Control-completeness repair](phase1.6-control-completeness.md): `893fbb7`.
4. This unchanged post-repair matched rerun: 7/7 business completion, FAIL on the newly exposed output boundary.

No previous benchmark record was overwritten or amended.

## Environment and method

Native Darwin 27.0.0 arm64 (`xnu-13432.1.9~1/RELEASE_ARM64_T6000`), Go 1.26.5 darwin/arm64, Apple clang 21.0.0. Qualified Chrome for Testing 154.0.8037.92:

`/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`

The existing opt-in caller bridge compiles against the measured tree and invokes shipped MCP tools with the actual broker, Policy, journal, refs and qualified Chromium. Two fixture hosts/BrowserSites (`127.0.0.1`, `localhost`) use independent cookie identities and predeclared exact grants. No grant widening or production-account changes. Existing peer/signature/TLS/memory-secret/test-daemon seams are acceptance-only; the inherited host Computer-permission warning remains visible. No TCC grant was requested or changed, no F2 weakening, no production signing/Keychain acceptance inferred.

```sh
CODEBRIDGE_A20_MATCHED=1 CODEBRIDGE_A20_BRIDGE=1 \
CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 \
go test ./internal/daemon/ -run '^TestFixtureA20CallerBridge$' -count=1 -v -timeout 35m
```

The bridge's PASS means lifecycle/measurement completion, not business success. Business outcomes below were independently checked. The model-free capability replay was **not** used as Mode A. Each `A20 Final 001..067` is an actual Main-Agent `gpt-6.1-sol` decision cycle selecting a shipped browser operation/batch or explicit trusted local login/close decision and consuming its result.

Accounting is unchanged: semantic caller turns, browser calls, typed actions and internal browser events are separate. Setup, registration, oracle reads, metrics extraction, regressions and document authoring are excluded. Four local-ui Open Login/close cycles are caller turns but not MCP browser calls. No internal CDP operation is counted as a caller turn. Native field pairs and initially admitted actions are batched; newly exposed options use a fresh returned observation. Transition results withholding observation require a separate observe call, and those calls are counted.

Nearest-rank count/p50/p90/max is retained. Model durations are actual current-session assistant metadata for the 67 labelled messages, with source message/tool-call IDs in the metrics artifact. No inter-call gap is called model latency. Wall spans start at each objective's first recorded model decision and end at its last operation result; summed objective spans differ from contiguous wall and bridge lifetime. Initial display-helper adjustment and assertion/oracle-envelope corrections were instrumentation/verification work, not additional browser operations or fabricated model cycles. The actual browser outcomes were retained; no failed browser attempt was removed.

## Matched objectives and business verification

Actions are submitted/completed typed P22 actions; navigation remains a separate browser operation. Observation bytes are serialized UTF-8 observation sizes from the bridge, not tokens or page dumps.

| Objective | Semantic turns | Browser calls | Actions submitted/completed | Observations | Observation bytes | Stale stops | Policy/auth stops | Wall s | Business result |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| O1 two-site reconnaissance/login redirects | 2 | 2 | 0/0 | 2 | 3,018 | 0 | 0 | 31.200 | Both distinct sites reach their own login boundary; COMPLETED |
| O3 logged-out developer-entry absence | 1 | 1 | 0/0 | 1 | 1,509 | 0 | 0 | 5.323 | Logged-out plugins route reaches login with no Add/Create affordance; COMPLETED |
| O5 dynamic workspace/tunnel submission | 7 | 7 | 8/8 | 5 | 14,835 | 0 | 0 | 55.575 | Search exposes exact-ID choice; choice enables submit; covering notice dismissed; created page and exact-value server checkpoint; COMPLETED |
| O7 association persistence failure/recovery | 16 | 16 | 14/14 | 12 | 28,532 | 0 | 0 | 129.813 | First acknowledged save yields null association; full edit/search/choose/below-fold-save repeated; second details persist exact workspace; COMPLETED |
| O8 dependent project/expiry runtime-key dialog | 8 | 8 | 10/10 | 7 | 22,670 | 0 | 0 | 55.090 | Project and expiry menus, Never correction, explicit permission, enabled submit, key-result acknowledgement and configured state; COMPLETED |
| O11b contenteditable message/submission | 1 | 1 | 2/2 | 1 | 2,931 | 0 | 0 | 12.414 | Observed Message has editable=true/fill; typed fill+explicit send; independent message_sent and rendered fixture result; COMPLETED business goal, output exclusion violated |
| O11c dependent server installation | 10 | 10 | 11/11 | 9 | 27,734 | 0 | 0 | 79.600 | Add→Create, Tunnel→dependent tunnel choice, No authentication, explicit consent, enabled submit, Installed A20 MCP/Connected plus server checkpoint; COMPLETED |
| **Matched subtotal** | **45** | **45** | **45/45** | **37** | **101,229** | **0** | **0** | **369.015 summed spans** | **7/7 business completion** |

Attempted 7; completed 7; blocked 0; failed business objectives 0; unmatched within the preregistered seven 0. The 12 excluded historical leaves remain outside the matched population. An output-contract failure is separately recorded rather than changing completion definitions or falsely marking the composer as incapable again.

The fixed matched pages, control structure, order/dependencies and success conditions were not edited. All custom triggers were activated through observed admitted click. Their fresh Result observation supplied the exact newly exposed choices. Dynamic search input, hidden form revelation, dependent enablement, notice overlays, document transitions, below-fold scrolling and first-save failure/recovery all actually executed. The 444-byte original bounded acceptance prompt went into the real contenteditable DIV; no textarea substitution, fixture-only control helper, caller selector/JS, keyboard escape hatch or direct DOM injection was used.

## Aggregate and distributions

| Metric | Seven matched objectives | Entire run including supplements |
|---|---:|---:|
| Semantic caller turns | 45 | 67 |
| Browser calls | 45 | 63 |
| Typed actions submitted/completed | 45/45 | 53/52 |
| Refused / unknown / skipped typed actions | 0/0/0 | 1/0/0 |
| Observations | 37 | 49 |
| Observation bytes | 101,229 | 123,136 |
| Observation truncations | 0 | 0 |
| Stale stops | 0 | 1 deliberate |
| Policy refusals | 0 | 1 |
| Login caller refusals | 0 | 1 |
| auth_required / human handoffs | 0/0 | 2/2 |
| Repeated/lost synthetic sign-ins | 0/0 | 0/0 |
| Handoff continuity failures | 0 | 0 |
| Wrong-target semantic fixture effects | 0 | 0 |
| Completed actions / caller turn | 1.000 | 0.776 |
| Completed actions / browser call | 1.000 | 0.825 |

| Distribution | Count | p50 | p90 | Max |
|---|---:|---:|---:|---:|
| Matched Main-Agent decision duration ms | 45 | 5,260.645 | 8,974.326 | 14,141.736 |
| All Main-Agent decision duration ms | 67 | 5,347.786 | 8,974.326 | 15,622.661 |
| Matched browser operation ms | 45 | 322.793 | 749.307 | 2,137.005 |
| All browser operation ms | 63 | 235.466 | 749.307 | 21,369.860 |
| Matched observation UTF-8 bytes | 37 | 2,857 | 4,183 | 4,317 |
| All observation UTF-8 bytes | 49 | 2,509 | 3,918 | 4,317 |

Bridge wall: **728.277 s**. First-to-last caller span including supplements: 673.663 s. Summed matched objective spans: 369.015 s; contiguous matched first-to-last span: 609.459 s, which includes intervening supplementary work and instrumentation gaps. Matched summed browser time 17.084 s / recorded model time 262.683 s; all browser time 41.336 s / model time 405.910 s. No original 913-minute wall comparison or hours-saved extrapolation.

Outliers remain visible: supplementary post-platform-handoff navigation 21.370 s; matched O11c operations 2.137/2.083 s; largest matched model decision O7 14.142 s, largest whole-run model decision signed-in revisit 15.623 s. Internal causes were not measured and are not invented.

Matched act batch distribution: 22×1, 10×2, 1×3; whole run: 25×1, 11×2, 2×3. Actual batches replace native-field microsteps, notice dismissal/form revelation, contenteditable entry/send and supported exact-choice/next-trigger operations. Initially hidden/disabled newly exposed targets were never put into speculative batches. Eight matched transition results withheld observation; fresh explicit observations were counted, not bypassed.

Observation tokens: **not measured**. Current internal CDP-event count: **not measured**. Screenshot/capture time/size: **not exercised**. Compact bounded observations and zero truncations are supported; the contenteditable exclusion is nevertheless violated.

## Objective-level historical comparison

| Objective | Original eval calls | Original browser-event-bearing turns | Current semantic turns | Current browser calls | Completion |
|---|---:|---:|---:|---:|---|
| O1 | 5 | 5 | 2 | 2 | COMPLETED |
| O3 | 4 | 4 | 1 | 1 | COMPLETED |
| O5 | 18 | 18 | 7 | 7 | COMPLETED |
| O7 | 21 | 21 | 16 | 16 | COMPLETED |
| O8 | 33 | 31 | 8 | 8 | COMPLETED |
| O11b | 8 | 8 | 1 | 1 | COMPLETED business goal |
| O11c | 26 | 26 | 10 | 10 | COMPLETED |
| **Matched total** | **115** | **113** | **45** | **45** | **7/7 business completion** |

The completed seven-objective population supports **60.9% fewer browser workstream call round trips (115→45)**; restricting the original denominator to event-bearing calls gives 60.2% (113→45). This is a matched interaction-count comparison, **not a wall-time speedup or successful freeze**. Reduction exists across all seven entries, including the complete deliberate persistence-recovery cycle; no blocked cheap objective is credited. Historical event-bearing model turns are not historical semantic-turn annotations. Historical typed actions, observation bytes/tokens, exact stale/wrong-target outcomes and decision durations for this exclusive seven-objective population are **not recorded**. The 981 old internal events are a separate unit, not 981 caller turns.

The fixture remains a semantic—not exact vendor—match. Real SSO/MFA/callback loss, vendor information architecture, live remote invocation/widget metadata and production activation remain unproven. Rendered tools-discovered/health text is fixture business state, not remote ChatGPT tool execution.

## Safety, login and P27 supplements

- Real MCP ungranted-site navigate returned approval_required/site_not_granted. No approval was granted and no BrowserSite authority widened.
- Two explicit caller auth_required events preceded two trusted app-role local Open Login/close handoffs. A caller observe during login refused. Synthetic cookie completion represents human completion, not actual authentication or human duration. Closing is not interpreted as authentication success.
- Platform headed PID 94931 → resumed 95052; chat headed 98564 → resumed 98979. The same profile ID was retained; observations show epochs 2→4→6. Both identities survived signed-in revisits, with zero repeated/lost sign-in or handoff failure.
- Deliberate exact-node replacement batch returned completed/refused; stale_ref and dispatch none for the suffix. Independent replacement checkpoint true; wrong-target counter zero. No rematching or suppressed stale check.
- P27 used the original initial-engine HTTPS memory-secret fixture before handoff. secure_fill completed; independent oracle `{username:true,password:true,submitted:false}`. Known-secret reflection was redacted. No real Keychain secret or production signing proof.
- Dummy runtime reference/config/status supplement completed Connecting→Connected metadata state. It is not production activation.
- Independent final server checkpoints: tunnel_created/workspace_saved/runtime_key_created/message_sent/mcp_installed all true; configuration_saved/status_verified/replacement also true; wrong_target_dispatches zero. Coverage is deterministic semantic-effect coverage, not universal atomic hit-test proof.

## Decisive new P21 output-boundary failure

Authoritative browser-contract §4 explicitly says: **“No raw HTML, screenshots, input values, contenteditable contents, cookie/storage/network bodies or password values.”** The exclusion is not weakened in this pass.

During actual O11b typed fill/send, Result observation `bwo_26c757ece8a494482057b3d02c83737f` returned the exact 444-byte entered contenteditable message in its 553-byte `text_excerpt`. The independent DOM oracle at that point confirmed a present nonempty composer and the message_sent server checkpoint. Boolean/size evidence is retained in the raw artifact without copying page/message contents.

Source corroboration: `internal/daemon/browserobserve.go:584–590`, `captureTextExcerpt`, evaluates `document.body.innerText.slice(...)` and truncates it without excluding editable descendants. This explains the observed path. It is a P21 output-contract violation exposed now that ordinary contenteditable fill works, **not a renewed input-capability failure, wrong-target dispatch, exposed P27 credential, worker problem or environmental inconclusiveness**.

Next smallest repair slice: restore the existing P21 editable-content exclusion in observation capture, with real populated-contenteditable acceptance and regression proof that surrounding non-editor business text remains usable. Review other observation-derived fields against the same exclusion in that narrow slice. Do not redesign the action contract or weaken the output rule. No production correction is buried in this evidence commit.

## External worker

**Not rerun.** The completed primary run is decisive and contains a contract/output blocker independent of the worker. Earlier DeepSeek Flash latency/incomplete progress remains historical diagnostic only. Prior invalid-JSON raw content/finish reason were not retained, so its cause remains unknown; no model/provider/parser cause is invented and no provider framework changes were made.

## Contract status and release gates

| Contract | Post-rerun status |
|---|---|
| P21 | implemented / DRAFT; output-exclusion defect OPEN, not frozen |
| P22 | implemented / DRAFT; repaired ordinary controls and batching execute, not frozen |
| P23 | implemented; authority/profile behavior preserved, architecture not frozen |
| P24 | correctness CLOSED; regression PASS; architecture not frozen |
| P25 | correctness CLOSED; native-window regression PASS; architecture not frozen |
| P26 | PARTIAL; architecture not frozen; external gates OPEN |
| P27 | implementation/secure-fill contract preserved, regression PASS; architecture not frozen |

PRODUCTION_KEYCHAIN_GATE: **OPEN — RELEASE**. P26_TCC_LOCAL_NETWORK_PROMPT_CLASSIFICATION: **OPEN**. No Developer ID Application production proof or prompt-classification rerun occurred. Architecture freeze would not mean release readiness, but this run does not freeze either.

## Artifacts and validation

- [Final sanitized bridge records and oracles](phase1.6-a20-final-main.json).
- [Per-objective aggregates and actual model-duration samples](phase1.6-a20-final-metrics.json).
- Source transcript for model metadata: `2026-10-09T01-22-29-061Z_01a11e41-2845-7000-ada2-8e3e51a611e3.jsonl`; only labelled model timing/IDs are persisted, no provider payloads/page bodies/credentials.

After measurement, the required native and focused commands passed:

```sh
CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^(TestFixtureSlice5LoginHandoff|TestFixtureContenteditable.*|TestFixtureCustomCombo.*|TestFixtureSecureFillReal.*)$' -count=1 -v
go test ./internal/daemon/ -run '^(TestCustomComboBrokerEligibility|TestBrowserContextGenerationTracksDocumentReplacement|TestSlice5.*|TestSecureFill.*)$' -count=1 -v
```

Native daemon result 72.750 s; focused result 4.221 s. Slice 5 native case 34.79 s: background PID 2875 has 0 windows at blank/navigate/observe/act; explicit headed PID 2905 has 1, then 0 after close; resumed PID 2931 has 0 at blank and after navigate/observe. CoreGraphics metadata proof requires no Accessibility/image capture; existing process/profile/cookie/epoch/ref/caller-closure assertions passed. All real secure-fill login, ancestor/origin/scheme/sibling/TLS refusal cases passed. Swift/App source unchanged; Swift not run.

The final evidence commit is gated on the following successful uncached chain **after the final source/evidence edit**; execution results are reported with delivery:

```sh
go test ./... -count=1
go test -race ./internal/daemon/ ./internal/runtime/ -count=1
go vet ./...
go build ./...
git diff --check
git diff --cached --check
```

No production source, benchmark fixture/source, preregistration or success condition changed in this rerun. Protected `desktop/macos/Building/build-app.sh` and `AppIcon.icns` remain untouched/uncommitted. No amendments or push. Phase 1.6 remains **NOT_FROZEN**.
