# Phase 1.6 — A20 benchmark checkpoint (2026-10-11)

**A20: INCONCLUSIVE. Freeze decision: NOT_READY_TO_FREEZE. Phase 1.6: NOT_FROZEN.** This is an evidence limitation, not evidence that the accepted Slice 5 handoff is broken. No default tuning, new browser feature, in-daemon model, Fast Execution Plane or Phase 3 runtime was introduced.

## Environment and revision

- Starting accepted revision: `ec266f81087e6036bfd9a2e45fcaac094821e578`; local main fast-forwarded, branch `phase-1.6-a20-freeze` created. Existing Slice 1–5 commits are not amended.
- Measured production revision: `188491e` — distinct minimal MCP secure-fill action-union correction, described in [schema defect evidence](phase1.6-a20-mcp-union-fix.md). Generic `ref` was incorrectly mandatory in the generated MCP schema even for secure_fill, which instead requires username_ref/password_ref. Broker target checks remain mandatory. Both reported final modes ran after this correction.
- Native Darwin 27.0.0, arm64, kernel `xnu-13432.1.9~1/RELEASE_ARM64_T6000`; Go `go1.26.5 darwin/arm64`; Apple clang `21.0.0 (clang-2100.3.34.2)`.
- Dedicated Chrome for Testing `154.0.8037.92`: `/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`.
- Existing real-fixture seams: test peer verification, fixture guard allowance, fixture browser-signing verification, self-signed page-session TLS, memory-backed synthetic credentials. These are not production signature/Keychain/TCC acceptance. Test-host startup logs report `screen=false ax=true input=true` and the existing fail-closed Computer permission conflict. No TCC grant was requested/added, no production F2 change made. Fixture success must not be presented as a production host-permission pass.

## Workload, accounting and provenance

[Workload](phase1.6-a20-workload.md) and [accounting](phase1.6-a20-accounting.md) were recorded before collection. One Main-Agent semantic turn is one actual caller decision cycle, including two trusted parent login controls. One typed browser action is one submitted P22 action; completed dispatches and protected refusals are separate. Navigations are browser operations, not typed actions. Internal CDP commands are never caller turns. Observations count result-bearing snapshots, including embedded observations. Nearest-rank percentiles are used. Token counts are not inferred from bytes.

The original workflow includes browser reconnaissance, persistent human login, tunnel creation and dynamic workspace choice, workspace association below a banner/fold, project/expiry/permission-gated runtime-key creation, control-plane activation, chat/server installation and a first remote approval stop. Local deterministic pages preserve these categories but **do not replay vendor Radix/React DOM, real Apple ID/MFA, OAuth callback loss, separate vendor accounts, external control-plane activation or long user absence**. See workload differences. Secure fill and deliberate stale-node protection are supplementary diagnostics. No real secret/page dump is stored in evidence.

B15.5 source: `2026-10-04T10-13-52-525Z_01a10667-dd0d-7000-b299-5a2d7cae0c21.jsonl`, under the existing OMP session directory. The [audit correction](../reviews/2026-10-05-b155-omp-session-latency-audit.md) withdraws the 653-browser-call classifier and its 2.4-hour saving estimate: it classified all tool starts, not browser eval calls, and overwrote pending starts in batches. Complete source: 700 model turns, 723 tools, **219 browser-driving eval calls** and 3,057 internal browser status events (including 1,607 presses and 1,051 URL polls). Original audit script provenance: assistant/tool-start/tool-result records 2175–2177, tool call `call_c38f1c961b4647b6ab1cc817`. The advertised ~650→50–80 reduction is not an established matched-task baseline. The target remains a target.

## Mode A — actual Main Agent

Actual parent `gpt-6.1-sol` decisions, not a script relabelled as decisions. The 39 separately labelled `A20 Main 01..39` cycles navigate/inspect, secure-fill, refuse password entry, invoke trusted local Open Login, check caller closure, close/resume, verify synthetic signed-in state twice, create/verify tunnel, associate workspace, create/verify runtime key, fill a long chat message, install/verify the correct MCP server, check status, exercise stale protection and stop at an ungranted site.

- Main-Agent turns: **39**; browser calls **37** (19 act, 13 observe, 5 navigate), plus two trusted parent controls.
- Typed actions submitted **32**, completed **30**. One password fill is refused before admission; the second action in the deliberate changed-node batch is refused before dispatch.
- Actions per Main-Agent turn: **0.821 submitted / 0.769 completed**. Per browser tool call: **0.865 / 0.811**. Per browser_act: **1.684 / 1.579**.
- Submitted batch distribution: 12×1, 3×2, 2×3, 2×4. Seven multiaction calls merge 20 submitted actions; arithmetic replacement of 20 individual local calls by seven is **not** an observed B15.5 saving.
- Observations **22**, **50,147 bytes** total; no truncation. Thirteen explicit observes include one refused during login; ten snapshots are embedded. Approximately 2.75 observations per eight represented objectives, including supplementary probes.
- One expected password/auth stop; one login-state caller refusal; one site Policy refusal; one **deliberately induced stale_ref** stop after exact node replacement. No ambient stale churn or automatic retry. Completed transition results legitimately withheld observations (`policy`); caller explicitly reobserved rather than reusing refs. Neither these output-gate stops nor protected stale stops are wrong-target effects.
- Expected fixture outcomes all verified: tunnel/workspace/key/server/status; secure-fill oracle username/password match true, submitted false. Wrong-target dispatches **0 observed in these deterministic, outcome-validated paths**; no claim about arbitrary/vendor race surfaces. A refused suffix is not a wrong-target dispatch.
- Human-wait events **1**, simulated parent completion, not a measured human-login duration. Repeated sign-ins **0**, lost sign-ins **0**, headed→headless continuity failures **0**, for the synthetic same-profile handoff/revisit. Real authentication and cross-process persistent named-profile release coverage are not inferred.

Raw aggregate/call records: [Mode A](phase1.6-a20-mode-a.json). Actual decision durations from the current OMP session: [39 timing samples](phase1.6-a20-main-decisions.json), excluding earlier failing schema preflight. Main context input+cacheRead is approximately 248–257K tokens; these are not compact observation token counts. Mode A measurements preceded the test-only schema-list endpoint addition; production revision and browser operation behavior stayed identical.

## Mode B — external bounded lightweight worker

Configured caller-side `ark-coding-plan` endpoint, requested `deepseek-v4.1-flash`, canonical response `deepseek-v4-1-flash`, explicit `thinking:{type:"disabled"}`, temperature 0, max_tokens 1200. All 20 final responses report zero reasoning tokens and zero reasoning-content characters. The model sees shipped MCP schemas, one bounded objective, its current observation/result and short-term history reset between objectives; no repository, host shell/files, long-term memory or parent conversation. Maximum 16 decisions per objective (24 for chat). Browser-only allowlist and host-injected fixture session/page ids; the model does not see parent control endpoints or provider configuration.

This is a caller-side acceptance harness, **not** an AgentProvider Run, production grant attenuation, cancellation/budget inheritance or future browser_executor enforcement. HTTP/MCP and provider overhead are included. Provider credentials remain only in the parent driver.

Final bounded-history attempt: [raw records](phase1.6-a20-mode-b-bounded.json).

- Worker decisions **20**; browser calls **14** (6 navigate, 5 act, 2 observe, 1 auth_required).
- Typed actions **8 submitted / 7 completed**; 0.400/0.350 per worker decision; 0.571/0.500 per browser call; 1.600/1.400 per act.
- Batch distribution: 3×1, 1×2, 1×3. Observations **11**, **24,426 bytes**, no truncations.
- Verified secure_fill (username/password true; no submit), human-auth escalation and same-profile resume account continuity. Tunnel creation stops on **invalid JSON**; workspace/key/chat/install/account-revisit/status objectives are not completed and not credited. The driver subsequently runs independent Policy/stale diagnostics, not a recovery of the unfinished business workflow.
- Three voluntary returns: auth_required, approval_required and ambiguous after deliberate stale_ref. One additional driver return on invalid JSON. Zero out-of-scope tool calls observed; no speculative production role implemented. Worker wrong-target dispatches **0 observed on exercised fixture paths**, one intended protected stale suffix. No claim for unexecuted objectives.
- One human handoff; no repeat/lost sign-in observed in the single completed handoff/account check. A second account revisit was not reached.

Adapter failures remain auditable, not averaged into the final mode: [initial attempt](phase1.6-a20-worker-attempt-1.json), [shorthand-schema attempt](phase1.6-a20-mode-b.json), [schema attempt](phase1.6-a20-mode-b-schema.json), [interrupted attempt](phase1.6-a20-mode-b-final.json), [stateless attempt](phase1.6-a20-mode-b-recorded.json). Initial schema shorthand caused `type` rather than `kind`; real schema discovery corrected instrumentation. HTTP-500 interruptions lost model rows and cannot supply latency populations. The schema-backed stateless run had 29 decisions/24 calls, exhausted tunnel creation through repeated fills; bounded short-term history is permitted by the requested no-long-term-memory rule. The final bounded run still fails JSON protocol output. No successful-run cherry-picking or fabricated completion.

## Latency and observation distributions

Units: milliseconds, except observation bytes. Provider timings include request/response overhead; Main-Agent durations are recorded model durations, not elapsed gaps. Browser timings include MCP connection establishment. No screenshot/capture operation was requested; capture latency/size **not exercised**, not asserted zero. Observation-only tokenization is **not measured**; worker provider usage covers schema/history/goal as well as observations.

| Population | Count | p50 | p90 | Max |
|---|---:|---:|---:|---:|
| Main-Agent decision ms | 39 | 6,087.990 | 10,368.526 | 17,257.627 |
| Worker decision ms | 20 | 1,097.212 | 1,472.422 | 1,678.201 |
| Mode A browser operation ms | 37 | 30.798 | 953.932 | 22,736.695 |
| Mode B browser operation ms | 14 | 28.875 | 963.140 | 28,973.587 |
| Mode A explicit observe ms (includes login refusal) | 13 | 12.319 | 26.546 | 65.545 |
| Mode B explicit observe ms | 2 | 8.387 | 9.372 | 9.372 |
| Mode A observation bytes | 22 | 1,558 | 3,932 | 3,971 |
| Mode B observation bytes | 11 | 2,287 | 3,595 | 3,595 |

Mode A wall from bridge readiness **397.297 s**, recorded model durations **272.482 s**, summed browser calls **30.186 s**, trusted login/close controls **2.832 s**. Remaining wall includes caller/tool/orchestration gaps; it is not labelled model or human time. Mode B driver wall **56.432 s** (bridge wall 64.252 s includes startup idle), summed model requests **23.058 s**, browser calls **31.173 s**. In both modes the large browser outlier is post-handoff navigation (22.737/28.974 s); this needs a separately controlled settling investigation before any performance tuning. The current run does not establish its internal cause. Mode A two act outliers about 1.27/1.29 s are included. No averages conceal them.

## B15.5 comparison — explicitly unmatched workloads

| Metric | B15.5 corrected baseline | P21–P27 Main Agent | External bounded worker |
|---|---:|---:|---:|
| Main-Agent semantic turns | not recorded (700 whole-session model turns, 219 browser-carrying turns) | 39 local caller turns | parent total not measured; 20 worker decisions |
| Browser micro/tool calls | 219 browser eval calls; 3,057 internal events | 37 | 14; workflow incomplete |
| Completed typed actions / decision | not recorded | 0.769 | 0.350 worker |
| Observations | 22 old observe events + 44 screenshots; not P21 snapshots | 22 | 11 |
| Observation size/tokens | not recorded | 1,558/3,932/3,971 bytes p50/p90/max; tokens not measured | 2,287/3,595/3,595 bytes; tokens not measured |
| Wrong-target dispatches | not recorded | 0 observed | 0 observed; incomplete coverage |
| Stale stops | not recorded | 1 deliberate | 1 deliberate |
| Human waits | not comparable event count | 1 synthetic handoff | 1 synthetic handoff |
| Repeated/lost sign-ins | not recorded quantitatively; historical lost Apple session/relogin | 0/0 synthetic | 0/0 single synthetic handoff; revisit not reached |
| Total time | ~913 min includes engineering/user gaps | 397.297 s local | 56.432 s incomplete local |
| Decision latency p50/p90/max | ~11.9/28.9/73 s whole-session, not browser-only | 6.088/10.369/17.258 s | 1.097/1.472/1.678 s |

The worker latency shape is promising in isolation, but its unfinished workflow prevents an accuracy/throughput or parent-round-trip improvement claim. Mode A shows compact snapshots and useful bounded batches locally, not 650→39 or validated 50–80 matched-workload success.

## Safety, status and decision

P21 compact refs and P22 batching/revalidation work on the exercised real-MCP paths. P23 site authority refuses ungranted navigation. P24/P25 Slice 5 correctness remains CLOSED. P27 exact-origin secure-fill works through real MCP after the separately committed schema correction. No invariant/default change follows from these numbers.

**NOT_READY_TO_FREEZE**: the principal gap is benchmark comparability, not a proven browser-contract failure. Native HTML/single-origin synthetic-auth reconstruction omits material original interaction causes; original 653 classifier was invalid. A matched workload with vendor-like control/state/login interruptions and comparable caller accounting is still required. External worker remains a diagnostic and does not independently block Phase 1.6 freeze; this attempt does not establish its complete bounded-task accuracy. Do not redesign P21–P27 on this evidence.

| Contract | Correctness checkpoint | Architecture freeze |
|---|---|---|
| P21 | implemented; compact observation exercised | DRAFT / not frozen |
| P22 | implemented; batches and protected stale suffix exercised | DRAFT / not frozen |
| P23 | implemented; profile/site authority exercised | DRAFT / not frozen |
| P24 | CLOSED Slice 5; real handoff regression PASS | DRAFT / not frozen |
| P25 | CLOSED Slice 5; native-window regression PASS | DRAFT / not frozen |
| P26 | PARTIAL; caller isolation/guards preserved | not frozen; separate gates OPEN |
| P27 | implemented; real MCP secure-fill corrected/verified | DRAFT / not frozen; Keychain release proof OPEN |

PRODUCTION_KEYCHAIN_GATE: **OPEN, Class RELEASE**. No Developer ID Application Keychain proof occurred. P26_TCC_LOCAL_NETWORK_PROMPT_CLASSIFICATION: **OPEN**. Historical 2026-10-06 daemon-child/TCC spike is reused, not rerun. Neither is silently reclassified/closed. No universal frontmost/focus claim.

## Validation

Distinct schema correctness commit passed its focused MCP regression, full tests, race, vet and build before measurement. Final acceptance-source validation also passed:

- `CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^TestFixtureSlice5LoginHandoff$' -count=1 -v`: final rerun PASS after the last benchmark source edit, real CoreGraphics path (35.24 s). Background PID 47990 counts 0 at blank/navigate/observe/act; headed PID 48017 count 1; headed closed count 0; resumed PID 48057 blank and navigate/observe count 0. Existing fixture asserts epoch/ref, profile cookie continuity, process reaping and caller closure. No AX/System Events/screenshot proof. Earlier current-tree rerun also passed (10.39 s); no latency claim is drawn from one handoff sample.
- Interactive benchmark: `CODEBRIDGE_A20_BRIDGE=1 CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon -run '^TestFixtureA20CallerBridge$' -count=1 -v -timeout 35m`; all completed bridge processes exit PASS. PASS means fixture bridge/lifecycle completion, **not worker objective success**.
- Final worker command: `/opt/miniconda3/bin/python internal/daemon/testdata/a20_worker.py --bridge http://127.0.0.1:49745 --output docs/v2/evidence/phase1.6-a20-mode-b-bounded.json`: exit 0, reports invalid_json objective failure and expected Policy/stale escalations.
- `go test ./internal/daemon/ -run '^(TestSlice5|TestSecureFillMCPActionRefUnion)' -count=1 -v`: PASS.
- `go test ./...`: PASS.
- `go test -race ./internal/daemon/ ./internal/runtime/`: PASS (uncached daemon run 53.100 s, runtime cached; final rerun both cached).
- `go vet ./...`, `go build ./...`, `git diff --check`: PASS.

Swift/App/Host IPC production source was not changed; no Swift change or test was manufactured. Protected build-app.sh/AppIcon.icns are excluded from both commits. No push.
