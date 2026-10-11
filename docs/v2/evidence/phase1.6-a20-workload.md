# A20 workload (fixed before measured runs)

Source: B15.5 raw session `2026-10-04T10-13-52-525Z_01a10667-dd0d-7000-b299-5a2d7cae0c21.jsonl`, corroborated against its audit. The baseline duration classifier omitted the `toolName == eval` filter. The advertised 653/1002 s bucket is all short tool executions, not 653 browser actions. Reconstructed: 723 total tool executions, 219 browser-driving eval calls; 3057 recorded browser status operations include 1607 presses and 1051 URL polls. Internal ops are not P22 typed actions.

## Original objectives and local representation

1. Browser/session reconnaissance: start dedicated qualified Chromium at blank and navigate to local Tunnels. Relay extension/user-Chrome probing is intentionally excluded: the shipped contract owns a dedicated browser.
2. Obtain authenticated state: inspect login, route auth_required, trusted app-role Open Login, synthetic human completion and graceful headed-to-headless close. Real Apple ID/MFA and user absence are not simulated as elapsed human time.
3. Create a tunnel: name/description, dynamic workspace combobox/choice, explicit submit, verify resulting state.
4. Associate workspace: dismiss a covering banner, fill workspace ID, engine scroll to below-fold Save, verify.
5. Create runtime key: project and expiration select, permission checkbox gating disabled submit, verify. Dummy result only; no real vendor API key is minted/copied.
6. Bring tunnel live: inspect local status; no launchctl/deployment/restart commands or real vendor control-plane traffic are benchmarked.
7. Install custom MCP server: long (~360+ character) chat message in one fill rather than per-character keys, choose correct creation link amid a decoy, Tunnel mode, None authentication, consent checkbox, install/verify.
8. First remote call/approval: navigate to an ungranted local destination and record real browser Policy refusal. No human approval is auto-completed and no retry beyond an expected refusal.

Supplementary safety probes: safe P27 secure_fill on self-signed HTTPS (existing page-session certificate seam, memory-backed synthetic fixture credentials), password fill refusal, caller access refusal during login, changed-node stale stop with no wrong-target suffix effect, reused observation refusal, and same-profile signed-in state checked twice after handoff.

## Differences and comparability limit

The local pages mirror observed categories, not vendor DOMs: native HTML replaces Radix/React custom controls and the chat contenteditable is represented by a textarea. Platform and chat share a disposable fixture profile/origin instead of distinct production accounts. OAuth callback loss, external dialogs, plugin consent, real control-plane activation and the 495-minute human absence are not reproduced. The original engineering/build work is excluded from browser turns. The test certificate and memory-secret seams are not production Keychain evidence.

Therefore this run is a representative integrated-contract diagnostic, **not a replay establishing a numerically equivalent 219- or 653-call task**. No scaling of this smaller workload into a claimed 650→50–80 result is permitted. A20 full freeze can remain inconclusive even if every local objective succeeds.

Mode A uses actual parent-model decisions for each request. Mode B uses stateless caller-side invocations to the already-configured `ark-coding-plan` endpoint with model `deepseek-v4.1-flash` (response canonical id `deepseek-v4-1-flash`) and explicit `thinking:{type:"disabled"}`. A preflight response recorded zero reasoning tokens and empty reasoning content. The model receives only a bounded objective and current observation and returns one JSON browser request or an escalation; no shell/files/repository/history tools. This is acceptance instrumentation, not a Phase 3 Run/grant ceiling.

Both modes must report requests, result-bearing observations, refusal/transition/stale stops, outcome verification and human handoff separately. Parent time spent building the fixture and investigating the baseline is not a Main-Agent benchmark turn.

## Adapter corrections after initial diagnostic runs (2026-10-11)

The initial shorthand schema omitted the action `kind` discriminator; workers produced invalid `type` fields. Subsequent runs receive the actual shipped MCP schemas via a test-only ListTools endpoint. The stateless adapter then repeated completed fills and exhausted the tunnel objective budget. Since “no long-term memory” does not prohibit bounded short-term subtask history, the final adapter retains only that objective's request/result history (at most 16 or 24 decisions), resetting between objectives. These are instrumentation corrections, not contract/default tuning. Accounting and local workload stay unchanged. All failed attempts remain separately recorded; they are not merged into the final bounded-worker latency population. The final bounded-context run fails at invalid JSON during tunnel creation; remaining business objectives are not claimed complete.
