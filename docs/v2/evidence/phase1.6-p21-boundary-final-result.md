# Phase 1.6 A20 — output-boundary-corrected final matched rerun

2026-10-11. **A20: PASS. FREEZE_DECISION: FREEZE. PHASE_1_6: FROZEN (architecture/implemented contract, not production release readiness).**

## Provenance and unchanged workload

Starting accepted evidence commit `2eea55deff658b45d47bcabf7b12bad3215b8c41`. Production repairs are separate commits: `0466555` (P21 source-bound output exclusion) and `fb7dc1c` (runtime-evidenced resumed-engine PID metadata). Final measured tree: **fb7dc1c**, branch `phase-1.6-p21-output-boundary`. Preregistration remains `96210e4e6076c3009471cb12df0f70cac0d56ec6`: [workload](phase1.6-a20-matched-preregistration.md), [original attribution](phase1.6-a20-original-objectives.json). No objective/control/success condition/accounting change; no grant widening, safety bypass, default tuning or new action.

Corrected original: 700 whole-session model turns; 219 eval calls in the browser workstream; 201 event-bearing turns and 18 eventless evals; 3,057 internal events. The seven matched partitions were recomputed from committed objective membership and O11 source-line partitions: 115 eval calls, 113 event-bearing turns, 981 events. These units are not interchangeable. The withdrawn 653-call classification and 2.4-hour saving stay withdrawn; 50–80 is not mechanically required.

History is preserved: diagnostic INCONCLUSIVE → pre-control-repair matched FAIL (2/7) → control repair `893fbb7` → 7/7 post-control-repair FAIL on output exclusion (`2eea55d`) → output repair `0466555` → [first output-safe rerun](phase1.6-p21-boundary-rerun-first.json), 7/7 but stale durable status PID → [small PID correction](phase1.6-resumed-engine-pid.md) `fb7dc1c` → this final PASS. No old record was overwritten.

## Environment and method

Native Darwin 27.0.0 arm64, Go 1.26.5, Apple clang 21.0.0. Qualified Chrome for Testing 154.0.8037.92: `/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`.

```sh
CODEBRIDGE_A20_MATCHED=1 CODEBRIDGE_A20_BRIDGE=1 CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^TestFixtureA20CallerBridge$' -count=1 -v -timeout 35m
```

Existing bridge PASS and exit 0 observed. The bridge drives the real shipped MCP/broker/Policy/journal/qualified Chromium surface. Every `A20 Boundary Final 001..068` is an actual Main-Agent decision consuming a real operation result, not a scripted decision loop. Source message IDs, tool-call IDs and durations are in the [metrics](phase1.6-p21-boundary-final-metrics.json); sanitized operation ledger/oracles in [main evidence](phase1.6-p21-boundary-final-main.json). Oracle/setup/reporting/registration/regression work is excluded. Four trusted local Open Login/close decisions count as semantic turns, not MCP browser calls. Navigation envelope statuses are not typed actions. Nearest-rank distributions unchanged; model durations are recorded model metadata, not inter-call gaps.

Two fixture BrowserSites have independent cookies, existing exact grants and the predeclared synthetic local human completion. No production account/key changes or automatic MFA/login. Existing test-only signature/peer/TLS/memory-secret/guard seams remain acceptance-only. The inherited host Computer-permission warning stays visible; no new TCC grant or F2 weakening, and no production-signed Keychain proof is inferred.

## Matched objective metrics

| Objective | Semantic turns / browser calls | Actions submitted/completed | Observations / bytes | Stale stops | Wall s | Verified business result |
|---|---:|---:|---:|---:|---:|---|
| O1 | 2 / 2 | 0/0 | 2 / 3,000 | 0 | 26.249 | COMPLETED — Both distinct sites reach own login boundary |
| O3 | 1 / 1 | 0/0 | 1 / 1,500 | 0 | 5.887 | COMPLETED — Logged-out plugins page has no Add/Create affordance |
| O5 | 6 / 6 | 7/7 | 5 / 13,103 | 0 | 75.090 | COMPLETED — Dynamic search/exact-ID choice, covering notice dismissal, exact-value tunnel_created checkpoint |
| O7 | 16 / 16 | 14/14 | 12 / 25,638 | 0 | 141.158 | COMPLETED — First save acknowledged but null; full edit/search/choice/below-fold save repeated; second association persists |
| O8 | 8 / 8 | 10/10 | 7 / 20,307 | 0 | 72.758 | COMPLETED — Project/expiry correction and permission dependency; key-result acknowledgement; runtime_key_created |
| O11b | 3 / 3 | 2/2 | 3 / 5,373 | 0 | 29.787 | COMPLETED — Real populated contenteditable fill/send; message_sent; non-editable confirmation retained; input absent |
| O11c | 10 / 10 | 11/11 | 9 / 24,294 | 0 | 90.280 | COMPLETED — Add/Create, Tunnel/dependent choice, auth/consent eligibility, Installed A20 MCP/Connected; mcp_installed |

Attempted/completed/blocked/failed/unmatched within the preregistered seven: **7/7/0/0/0**. Original registry still has 17 parent objectives / 19 exclusive leaves: 0 EXACT, 7 SEMANTICALLY_MATCHED, 12 UNMATCHED. Excluded vendor relay, SSO/callback loss, discovery, remote transport/widget metadata, production activation and engineering/human absence are not silently credited.

All dynamic controls were activated using observed admitted actions. Newly exposed choices came from a fresh returned observation. Below-fold scrolling, overlay removal, dependent enablement and failed-persistence recovery were exercised. No direct fixture control helper or selector/JS bypass. Returned observations are reused only while live. Transition results withhold content until fresh observe; actual withholding is counted, not tuned. O11b includes an additional explicit security re-observation, counted as work, with the unchanged 444-byte bounded acceptance prompt.

## Aggregate and distributions

| Metric | Matched seven | All including supplements |
|---|---:|---:|
| Semantic caller turns | 46 | 68 |
| Browser calls | 46 | 64 |
| Typed actions submitted/completed | 44/44 | 52/51 |
| Refused/unknown/skipped typed actions | 0/0/0 | 1/0/0 |
| Observations | 39 | 49 |
| Observation bytes | 93,215 | 109,997 |
| Truncations | 0 | 0 |
| Stale stops | 0 | 1 deliberate |
| Policy refusals | 0 | 1 |
| auth_required / human handoffs | 0/0 | 2/2 |
| Login caller refusal | 0 | 1 |
| Repeated/lost sign-ins | 0/0 | 0/0 |
| Continuity failures | 0 | 0 |
| Editable-content exposures / wrong-target semantic effects | 0/0 | 0/0 |

| Distribution | Count | p50 | p90 | Max |
|---|---:|---:|---:|---:|
| Matched Main-Agent decision ms | 46 | 5674.695 | 9429.406 | 16628.015 |
| Matched browser operation ms | 46 | 1103.659 | 4015.636 | 12048.683 |
| Matched observation bytes | 39 | 2343.000 | 3747.000 | 4230.000 |
| All Main-Agent decision ms | 68 | 5515.131 | 8446.189 | 16628.015 |
| All browser operation ms | 64 | 866.399 | 3940.871 | 12048.683 |
| All observation bytes | 49 | 2005.000 | 3742.000 | 4230.000 |

Bridge wall **660.774 s**; first-to-last caller/model-start span **641.387 s**; matched contiguous span **603.899 s** includes intervening supplements. Sum of per-objective spans **441.209 s**. These are not compared to the original approximately 913-minute engineering/user session as a speedup ratio.

Outliers are explicit: O5 navigate 12,048.683 ms; O7 operation 6,536.881 ms; largest model decision O1 16,628.015 ms. Browser operation p90 is 4,015.636 ms for matched work. The secure source collector/isolated probes add read-only protocol work; these timings do not establish unchanged capture latency versus earlier trees. No internal attribution or unsupported latency improvement is claimed. All final observations are bounded, usable, zero-truncation, and all objectives complete; no default/deadline change was made to improve the numbers.

Matched act batch distribution: 21×1, 10×2, 1×3; whole run 24×1, 11×2, 2×3. Batches collapse evidenced native-field fills, popup choices plus next admitted trigger, notice/form revelation and composer fill/send. No initially hidden/disabled option is speculatively batched. Completed actions/caller turn: 44/46 matched, 51/68 overall; actions/browser call: 44/46 matched, 51/64 overall. Observation tokens and current internal CDP event count: **not measured**; screenshots/capture: **not exercised**.

## Historical matched comparison

| Objective | Original eval calls | Original event-bearing turns | Current semantic turns | Current browser calls | Completion |
|---|---:|---:|---:|---:|---|
| O1 | 5 | 5 | 2 | 2 | COMPLETED |
| O3 | 4 | 4 | 1 | 1 | COMPLETED |
| O5 | 18 | 18 | 6 | 6 | COMPLETED |
| O7 | 21 | 21 | 16 | 16 | COMPLETED |
| O8 | 33 | 31 | 8 | 8 | COMPLETED |
| O11b | 8 | 8 | 3 | 3 | COMPLETED |
| O11c | 26 | 26 | 10 | 10 | COMPLETED |
| **Total** | **115** | **113** | **46** | **46** | **7/7** |

**60.0% fewer matched browser call round trips (115→46)**; event-bearing-only denominator: 59.3% (113→46). Reduction exists in every matched objective, including complete association recovery and actual contenteditable controls. Historical event-bearing model turns are not historical semantic annotations. Historical typed actions, per-objective observation bytes/tokens, exact stale/wrong-target effects and exclusive matched decision durations: **not recorded**. No unsupported wall-time or cost saving is claimed.

## Output boundary and safety

- P21 repair [evidence](phase1.6-p21-output-boundary.md): bounded source-pruned excerpts, DOM-derived names/context and editing-host option labels; readonly isolated probes; explicit and action/navigation-embedded MCP results share the exclusion. The populated composer oracle was checked before navigation; editor present/nonempty and message_sent true while both embedded and explicit observations expose only business results. No entered prompt appears in returned observation text/name/context. The diagnostic submitted-input comparison is acceptance-only, not the production security boundary.
- Focused real MCP fixture separately proves native/password/readonly, nested/inherited/empty-attribute/plaintext-only, ARIA textbox, open-shadow/host, editor-backed labelledby/context and option exclusion; nearby independent text remains. Replacement and page getter poisoning do not bypass capture. Closed-shadow excerpt content remains omitted, not serialized; assigned-slot capture is implemented but not separately exercised by this fixture.
- Existing per-action exact-node/document/origin/Policy/hit-test guards remain. The deliberate replacement batch completes the first action, refuses the old-ref suffix with stale_ref / dispatch none; independent replacement checkpoint true, wrong-target counter 0. No rematching or stale suppression.
- Ungranted-site navigation returns approval_required/site_not_granted; no approval granted. Two valid caller_declared auth transitions and two trusted local handoffs preserve caller closure. Login is not inferred from close; synthetic cookies only.
- Platform headed/resumed PIDs 39739/39896; chat 42732/42806. Real MCP status after each resume independently matches 39896/42806 and the same profile. Epochs 2→4→6 and signed-in revisits remain intact.
- P27 real MCP secure_fill completes with independent `{username:true,password:true,submitted:false}`. Existing secret reflection redactor remains; no direct credential/value output. Production Keychain not exercised.
- Native Slice 5 regression after the final production edit proves background PID 36857:0 → headed36891:1 → resumed36914:0, durable/status PID matches, cookie continuity/new epoch/old-ref/caller closure pass. CoreGraphics is acceptance-only, no new Accessibility permission.

## Decision and release boundary

**A20 PASS / FREEZE.** The fixed matched workload is complete; ordinary interaction causes preserved; materially lower call counts across all seven; output exclusion now verified; wrong-target effects zero; stale stops before unintended dispatch; Policy/auth/profile continuity intact; observations bounded and usable. Contract/default redesign or future worker role is unnecessary for this decision.

P21/P22/P23: FROZEN implemented contracts. P24/P25: FROZEN, correctness CLOSED. P26: FROZEN architecture, acceptance **PARTIAL**. P27: FROZEN implementation contract, production Keychain proof still OPEN. This is not production release readiness, universal macOS focus proof, adversarial site information-flow isolation or exact vendor end-to-end acceptance.

**PRODUCTION_KEYCHAIN_GATE: OPEN — RELEASE. P26_TCC_LOCAL_NETWORK_PROMPT_CLASSIFICATION: OPEN.** No Developer ID Application production proof, TCC reset or new grant. Existing permission/download/file-chooser guards unchanged. Optional external worker **not rerun** to close this P21 task; historical JSON failure remains unclassified without retained raw response. Phase 2/3/browser_executor are not implemented.

## Validation

Production repair validation and native fixture logs are recorded in the separate repair artifacts. Final evidence-tree uncached full/race/vet/build and diff checks are executed before the evidence commit; results are reported with the commit, not inferred from cached tests. No Swift/App source changed. One earlier unrelated Host IPC response/close timing failure and successful focused/full rerun remain documented in the PID repair artifact. Protected build-app.sh/AppIcon.icns untouched/uncommitted; no amend or push.
