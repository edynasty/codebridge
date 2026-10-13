# P20 OMP execution and latency acceptance — 2026-10-12

**Current verdict from `dbe9d78`: P20 BLOCKED. Two explicitly authorized attended Chromium starts failed; captured stderr proves Renderer CodeRange failure. The first JIT correction targeted ordinary Renderer, but the failing PID's Mach-O UUID identifies Aperitif Renderer, whose JIT entitlement was still missing. Both Renderer variants were then minimally signature-corrected and strict/deep verified; the operator chose stop before another real launch. No final Chromium runtime PASS, native browser Run or seven-objective performance is claimed.** Keychain prompts are visible and the actual item was user-identified as Chromium Safe Storage; the two current Allow events occurred after the respective processes stopped. Old PID 84631 had actually received Allow before its timeout, correcting earlier missing-approval attribution. See [attended diagnosis](phase3-p20-keychain-attended-diagnosis.json). Ordinary-provider and prior native controlled-engine/exact-six results remain PASS, not rerun or mislabeled as browser proof. Normal reasoning remains allowed; no production/global/frozen/Phase 2 changes, push or deploy.

## Exact binding and native authority decision

ModelPolicy's inherited **OMP / `local/deepseek-v4.1-flash` / off** default remains provisional, not a fastest-model claim. Operators may select an exact configured `local/<model>` and native thinking level through `--agent-browser-model` / `--agent-browser-thinking`; role requests cannot override model/provider/thinking/autonomy. OMP uses native configured thinking semantics instead of forcing an off serialization override. Legacy OpenCode/Ark compatibility remains off-only; ordinary OMP/Codex/OpenCode paths are unchanged.

Installed OMP is **18.10.0**, resolved from its real executable to `@oh-my-pi/pi-coding-agent`. Ordinary OMP remains honestly `host-full`. CLI `--no-tools` does not by itself establish this authority boundary. The installed SDK provides `restrictToolNames` and `allowRestrictedCustomTools`; this is the smaller native enforcement mechanism, not a new agent runtime or public service.

The new restricted path:

- Uses the installed native SDK/agent/model transport/RPC in an owned Bun subprocess; pins inspected version/layout and four security-critical source digests. An unsupported upgrade/source drift fails closed pending reinspection, rather than falling back to CLI host-full.
- Registers **only** `browser_observe`, `browser_act`, `browser_navigate`, `browser_status`, `browser_stop`, `browser_auth_required` as explicit custom proxies to the existing Run callback. Verifies callback discovery and native registered/enabled/active lists exactly before RPC admission; no mounted xd tools or discovered/inherited MCP manager.
- Uses empty delegate HOME/root, private agent/session state, isolated settings, no discovered extensions/custom tools, Project context files, skills, rules, memory, LSP, IRC, title generation or cache warming. The selected catalog/auth are internal native transport inputs, never model-visible enumeration tools. No Main-Agent transcript or Project root is passed.
- Reuses the existing private callback envelope internally; its `OPENCODE_CONFIG_CONTENT` name does not enable ambient OpenCode configuration in OMP. Only fixed absolute shim command and exact socket/token environment survive validation. Callback credentials are not prompt text.
- Retains the existing Session/Project/BrowserSession/profile/site and named-credential checks, non-once parent grant attenuation, credential LOCAL_UI intersection, secure-fill effect-boundary checks, exclusive browser operation lease, cancellation/deadline, callback Journal and cleanup.
- Rejects OMP browser-mode native resume rather than importing unrestricted history. Ordinary OMP Resume/History remain unchanged. Subsequent bounded browser subtasks can start fresh Runs on the existing BrowserSession; this does not claim browser native-session continuation.

Native source evidence in the installed package: `src/sdk.ts` restricted MCP path around 2474–2478, restricted discovery/extension path around 2593–2658, explicit custom registration around 3353–3356 and settings-gated tool refusal around 3440; `src/tools/index.ts` restricted planning/device suppression; sibling `pi-agent-core/src/agent-loop.ts` unregistered tool refusal around 2891–2900. These are implementation observations, not an OS sandbox attestation.

**Boundary limitation:** the native subprocess still has its OS UID's authority and the internal auth/catalog necessary to call the selected provider. A compromised native SDK, Bun or hostile same-UID process is not isolated by a model tool registry, source pins, private files or process groups. Page/model instructions cannot register shell/files/Computer/memory/plugin tools through this authorized interface; they can still steer damaging actions inside an already authorized signed-in site. Task framing is not intent-security proof.

## Historical selected-model thinking-off investigation — superseded acceptance gate

Read installed model configuration privately: exact `local/deepseek-v4.1-flash` is registered as `openai-completions`, reasoning-capable, with credentials available. Endpoint is loopback; read-only socket/container inspection identifies the existing local `sub2api` container, image `sub2api-local:0.2.14-merged-v50`, healthy. Endpoint address, credentials, raw config and response content/reasoning are omitted. No service configuration/restart was performed.

Installed generic local compatibility resolves off to `lowest-effort`, which is not a hard disable. The restricted adapter explicitly pins the native disable mode per dispatch, verifies the final request model, disabled field and exact six tool definitions, and refuses returned model mismatch/nonempty reasoning/positive reported reasoning tokens. Callback effects cannot execute before a complete verified response. It does not hide or strip reasoning to create a PASS.

Two bounded, single-request executions used the **installed OMP native OpenAI transport**, exact model and no tools/fallback:

| Actual request control | Returned wire model | Requested marker | Raw reasoning characters | Classification |
|---|---|---|---|---|
| `thinking.type=disabled`, no reasoning effort | `deepseek-v4.1-flash` | Exact match | 63 | Model invocation PASS; thinking-off FAIL |
| Standard `reasoning_effort=none` | `deepseek-v4.1-flash` | Exact match | 74 | Model invocation PASS; thinking-off FAIL |

Both normalized responses also contained one thinking block. Raw reasoning-token usage was not reported, so zero tokens is **not** claimed. Returned identity came from raw SSE, not the normalized SDK model field (which can reflect the requested selector). These show availability through the configured gateway; they do not independently attest the gateway's physical upstream model. No alternative model/endpoint/key was substituted.

The standard none-field diagnostic was justified by installed native support (`none-effort`) and the local gateway source's Chat Completions-to-Responses effort propagation. It was not a guessed model fallback. Both observed failures are preserved. The follow-on investigation below resolves the actual gateway instance/routing and isolates the converter defect, while distinguishing checked-out source from deployed-binary attestation. No Ark subscription/AgentPlan or OpenCode executor qualification work is required or performed.

The integrated current runner was also exercised with the **real selected native model**, real RPC and a synthetic exact-six stdio MCP peer (no browser). `get_state` bound provider `local`, model `deepseek-v4.1-flash`, thinking off; the final request contained exactly six tools and explicit disabled thinking. On the first 3 raw reasoning characters the guard latched failure/aborted. Correlated prompt status `aborted`, callback effects **0**, stdin-EOF teardown exit0 and callback helper reaped. This verifies fail-closed compatibility with the actual backend, not successful task completion.

Initial integrated smoke failed before dispatch (`requests=0`): the native concurrency wrapper returns a Promise of the stream, which the newly added terminal guard initially iterated directly. Corrected by awaiting native stream construction; the subsequent real request reached the backend and reproduced the thinking violation above. The pre-dispatch failure is retained as an adapter defect, not mislabeled as backend failure.

## Historical negative authorization proof and former reasoning guard

`CODEBRIDGE_TEST_OMP_NATIVE=1 go test ./internal/agentprovider -run '^TestOMPBrowserInstalledNativeDispatch$' -count=1 -v -timeout=90s`: **PASS**, 1.85 seconds test time.

This test creates the actual installed native restricted session and dispatches **simulated assistant tool calls**. Native dispatch rejects all twelve: `bash`, `read`, `write`, `edit`, `computer`, unrestricted `browser`, `recall`, `memory`, `task`, `eval`, `plugin_tool`, `mcp_extra_attack`. All six approved callback stubs execute. Hostile ambient extension/custom-tool/MCP fixtures have an observable sentinel side effect; none execute. No shell marker appears. This is real native registry/dispatch proof with simulated model/callback outputs, **not real browser acceptance or model compliance**.

Daemon authority/lifecycle regressions now use the selected OMP policy and retain real callback transport/store/grants around a controlled browser engine. They cover unauthorized Session/Project/site/profile/credential, model/provider/thinking override, task/wall budget, once-grant inheritance, parent exclusion, second lease, policy revocation, terminal invalidation and Run-owned cancellation cleanup. Operator-binding negatives reject alternate OMP model/provider/thinking while explicit legacy OpenCode remains usable. Neither prompts nor a count-only registry assertion substitute for the executed dispatch/effect negatives.

`TestOMPBrowserNativeWireEffectBoundary` adds a deterministic **installed-native SDK/RPC/HTTP transport** vertical slice with simulated HTTP model and MCP peer, not a real backend/browser. Valid exact-model/no-reasoning response executes exactly one authorized `browser_status` effect and completes `WIRE_GUARD_OK` in two requests. Reasoning and wrong-model responses fail with one request and **zero** effects. This caught and corrected two implementation defects: the native custom-tool signature's abort signal is fifth, not third (third is `onUpdate`); and the adapter-owned MCP transport must be disconnected during session disposal because a restricted SDK session has no MCP manager to own it. The old valid case respectively had no callback effect and a process-cleanup failure. Final valid/reasoning/wrong-model cases all PASS, as does the twelve-name installed dispatch test. No production/browser or auth backend is contacted by these deterministic cases.

Final verification after the stream, callback signature and teardown corrections: `CODEBRIDGE_TEST_OMP_NATIVE=1 go test -race ./internal/agentprovider -count=1 -timeout=120s` PASS (41.691s); `go test ./...` PASS (22 tested packages, 13 without tests); `go vet ./...` and `go build ./...` PASS. Earlier changed-slice race coverage for `internal/daemon` and `internal/runengine` also passed. Cached unchanged packages are not fresh ordinary-provider executions; previously proven ordinary-provider PASS is preserved, not needlessly rerun.

## Real browser and benchmark gate

Static reinspection, without launching: retained temporary browser at `/tmp/codebridge-phase3-qualified-browser/chrome-mac-arm64/Google Chrome for Testing.app` passes `codesign --verify --deep --strict`; identifier `com.codebridge.chromium`, Team `HXAV5ALQQG`, executable SHA-256 `d82b6972fd0cd81c9e916e6cc15a2018ae11c07147cb70675d94e9b708d399a5` matches the prior evidence. Hardened-runtime flag remains `0x10000`; no main-executable entitlements are emitted. Prior renderer/JIT qualification risk and actual Keychain prompt evidence remain independent gates. Static signature validity is not runtime/JIT or Keychain read permission. No launch, re-signing, entitlement, ACL/TCC change or prompt approval occurred.

Prepared `cmd/run-smoke` now accepts OMP or explicit OpenCode for browser mode, propagates provider/model/thinking into ModelPolicy and reports selected identity. It retains the explicit `-authorize-real-browser` gate. The WITH/ WITHOUT protocol, fixture values, fresh independent POST oracles, setup exclusions and effect/confidentiality requirements remain unchanged.

Compiled the updated smoke and shim in an owned temporary directory. Invoked the smoke with exact OMP/model/off, retained qualified browser path and benchmark flag **without** the authorization flag: exit1, `real browser execution requires explicit -authorize-real-browser; no browser has been launched`. This is executed gate proof, not a browser acceptance attempt. Owned compilation/diagnostic/private scaffolds are removed; no browser was launched.

| Objective | WITH OMP delegate | WITHOUT scripted caller |
|---|---|---|
| O1 (two site measurements aggregate to one objective) | BLOCKED / not executed | BLOCKED / not executed |
| O3 | BLOCKED / not executed | BLOCKED / not executed |
| O5 | BLOCKED / not executed | BLOCKED / not executed |
| O7 (acknowledgment versus persistence/recovery) | BLOCKED / not executed | BLOCKED / not executed |
| O8 | BLOCKED / not executed | BLOCKED / not executed |
| O11b | BLOCKED / not executed | BLOCKED / not executed |
| O11c | BLOCKED / not executed | BLOCKED / not executed |

No fresh paired measurements, turn/call reduction, latency improvement, wrong-target zero or confidentiality PASS is claimed. Historical 115 matched eval calls and 46 A20 browser calls remain reference measurements, not new P20 results. WITHOUT is scripted, not Main-Agent model parity. Actual browser smoke is BLOCKED, not failed by the model transport or presumed Keychain behavior.

After exact selected-model availability and browser runtime/Keychain prerequisites are safely satisfied, use newly built independent binaries. Choose `$P20_MODEL` and `$P20_THINKING` from verified operator configuration, not a zero-reasoning criterion:

```sh
COMMON=( -provider omp -model "$P20_MODEL" -thinking "$P20_THINKING" \
  -browser-binary "$QUALIFIED_BROWSER" -browser-shim "$ISOLATED_SHIM" \
  -timeout-seconds 120 -launchd -authorize-real-browser )
"$SMOKE" "${COMMON[@]}"
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark -browser-baseline
```

These commands are a gated procedure, **not permission to bypass runtime or coordination prerequisites**. P0 authorization is already present; after the shared window is released, inspect the actual controlled browser/Keychain request and leave any one-time approval to the user. No Always Allow, ACL/TCC changes, daily-browser profile, mock OSCrypt, production daemon/Tunnel or signing exception. If signing/runtime correction is needed, it requires separate explicit authorization. Preserve failed/incomplete measurements and require independent output confidentiality review before acceptance.

## Current authorization and coordinated execution window

1. No gateway routing change or key rotation is required to satisfy a zero-reasoning P20 gate: that gate is withdrawn. The historical route manifest is marked **SUPERSEDED / NOT APPLIED**. The exposed-key incident remains an independent security risk; this session does not authorize or perform remediation.
2. **P0 remains authorized; Mac use is released and PVE recovery is not a Phase 3 gate.** The operator confirmed desktop attendance and actual Chromium Safe Storage items. System logs show old PID 84631 received Allow before timeout, while new PIDs 7975/41711 received Allow after startup failure had already stopped their processes. Thus repeated Keychain approval is not a sufficient fix. Captured V8 failures and the UUID-selected Aperitif Renderer identify a test-browser JIT signing qualification defect. The operator additionally authorized minimal Renderer-only JIT correction, then explicitly chose stop after the single verification failed on the still-uncorrected variant. Final variant correction is signature-verified only, not runtime accepted. No further launch, Always Allow, ACL/TCC change, global/service or Phase 2 mutation.

Until then, no full P20 PASS is possible even though native model invocation and the installed model-visible restricted tool boundary are proven.

## Historical gateway trace from `43f6067` — 2026-10-12

### Exact instance and deployed/source provenance

OMP's registered `local` endpoint is **`http://localhost:8080/v1`**, API `openai-completions`. Mac Docker publishes port 8080 from container **`89845f4c3070`**, name `sub2api`, image `sub2api-local:0.2.14-merged-v50`, image ID `sha256:a91b8ffa3efa1c278eb58f51c23cbcfc3f1710dd4e29211c6f9ab2060568321f`. Compose metadata points to `/Users/tangxingpeng/IdeaProjects/learn/sub2api/deploy/{docker-compose.yml,docker-compose.override.yml}`. It is **not** the separate VM103/AIO gateway. No container restart or active configuration change occurred.

Read-only version inspection reports Sub2API `0.2.14`, build `2026-10-08T02:24:56Z`, commit string `docker`. Copied deployed executable SHA256: `b33d61718fdccac5e8d6f91e42cd677984053884975f827dc9a89e26e55a1725`. The executable is stripped and lacks embedded VCS identity. Source checkout HEAD is `77e5353c1b016a11e7a836d6bed789582ac97443`; the time-correlated previous commit `f99989d33b011c04c6d215130fcee14a6b84f32a` was archived for isolated reproduction. **[INFERENCE]** That previous commit is the likely build input, not an attested deployed commit. Both inspected commits have byte-identical converter/type files. No checkout or active image was replaced.

### Actual routing, not model-name inference

Bounded read-only SQL on the Mac container's Postgres (explicit read-only session and 5-second statement timeout) found **9** target usage rows between 18:00 and 21:13 +0800, all resolving to the same route:

`local/deepseek-v4.1-flash` → loopback `/v1/chat/completions` → group **2** / channel **1** / account **30** (`openai`, `apikey`) → account mapping **`combo/deepseek-v4-1-flash`** → **`https://api.inferhub.dev/v1/responses`**.

Account 30 has `extra.openai_responses_supported=true`; its model mapping owns the alias rewrite. Channel 1 has no exact rewrite for this model. Group 2 has no maximum-effort setting, no effort mappings and model routing disabled. Usage records store both mapped request and raw upstream response model as `combo/deepseek-v4-1-flash`. No account secret, channel/key change, scheduling mutation or raw user payload was requested in SQL output.

### Boundary attribution

| Boundary | Evidence | Finding |
|---|---|---|
| OMP native serialization | Installed `pi-ai/src/providers/openai-shared.ts:1089–1100`; existing real native request evidence; restricted `onPayload` validation | `zai-thinking-disabled` removes `reasoning_effort` and sets `thinking.type=disabled`; OMP does not discard the final disable field. |
| Ingress/group/channel | `handler/openai_chat_completions.go:84–89,252–263`; route/group/account observations above | No configured group effort rewrite; account mapping changes the model alias and selects the Responses-capable path. |
| Chat → Responses source conversion | `internal/pkg/apicompat/types.go:660–682`; `service/openai_gateway_chat_completions.go:194–197,274–280` | **Medium, confirmed source defect:** typed request lacks `thinking`; JSON decode silently loses disabled intent before rebuilding the upstream body. The same defect exists in both inspected source commits. Exact deployed request bytes were not intercepted; source equivalence alone is not wire attestation. |
| Surviving none-effort form | `apicompat/chatcompletions_to_responses.go:71–77` | Existing `reasoning_effort=none` becomes `reasoning.effort=none`, with `summary=auto`. Direct upstream testing below proves `none` is not effective off on the observed Responses rail, even without requesting a summary. |
| InferHub upstream routing/capabilities | Two direct bounded probes; authenticated model discovery; public API docs | Responses and Chat differ. Exact mapped alias can honor disabled thinking over Chat. Physical publisher selection and vendor model internals behind the Responses alias remain undisclosed; do not label the entire model incapable or assert where inside InferHub the intent is lost. |
| Response conversion | `apicompat/responses_to_chatcompletions.go:161–165,323–329`; isolated real gateway function smoke | Converts actual upstream reasoning deltas into `reasoning_content`; no manufactured reasoning. Tests retain upstream reasoning and retain its absence. |
| Response identity | Converted state uses original requested model; raw `replaceModelInSSELine` also rewrites protocol model fields | Loopback raw SSE identity is a gateway-facing alias, not physical-model attestation. Direct Chat revealed `cb/deepseek-v4.1-flash`; do not silently relabel that evidence as `combo/` or the local selector. |

The installed OMP SDK parses the wire `reasoning_content` into thinking blocks; the selected `openai-completions` path does not invent the observed wire reasoning. No changes to OMP source pins, six-tool registry, callback authorization, response guards, ordinary providers or frozen contracts were needed.

### Minimum additional paid observations: exactly two

Existing native failure evidence was reused. The following probes used the **same account's existing upstream credential, host and mapped alias**, verified TLS, one POST per protocol, no tools/fallback and a 128-token requested output bound. They bypassed the local conversion only to isolate the boundary; neither changed the registered OMP endpoint or qualifies as integrated native acceptance. Raw payloads/reasoning were retained only in investigation memory, not committed.

| Direct upstream protocol / timestamp +0800 | Actual request control | Raw returned identity | Raw reasoning characters | Marker | Reasoning token accounting |
|---|---|---|---|---|---|
| `/v1/responses`, 21:18:40 | `reasoning.effort=none`, no summary requested | `combo/deepseek-v4-1-flash` | **50** | Exact `P20_TRACE_OK` | Not exposed; zero not claimed |
| `/v1/chat/completions`, 21:20:05 | `thinking.type=disabled`, no effort | `cb/deepseek-v4.1-flash` | **0** | Exact `P20_TRACE_OK` | `completion_tokens_details.reasoning_tokens=0`; `completion_thinking_tokens=0` |

Both returned HTTP 200. Responses emitted `response.reasoning_summary_text.delta`; this reasoning existed before local response conversion. Chat contained no reasoning deltas and exposed zero counters in a usage frame; a later usage frame omitted those counters, so accounting shape is not assumed uniform. Reported totals do not equal the simplified input/output sums; no private token accounting was inferred from those discrepancies. No third paid model probe was sent.

Authenticated `GET /v1/models` returned 341 model entries, but **no exact `combo/deepseek-v4-1-flash` entry** and thus no disable-capability declaration for that consumer alias. Sibling labels were not selected or tested. [InferHub API docs](https://inferhub.dev/docs) state that effort support is upstream-specific and `none` can map to `low` where off is unavailable. Those generic docs do not prove the hidden publisher/mechanism for this particular Responses request. Physical model identity, the remote gateway's private builder and the actual vendor-bound request cannot be independently established without upstream trace/support evidence. The supported Chat behavior is observed, not inferred from these docs.

### Isolated correction and verification

Prepared **[sub2api-thinking-disable.patch](sub2api-thinking-disable.patch)** against the isolated `f99989d33` archive, also application-checked without mutation on clean current checkout `77e5353`. It adds the existing `AnthropicThinking` shape to `ChatCompletionsRequest`, gives explicit disabled intent precedence over effort before validation, maps it to Responses `none`, and does not request a reasoning summary under explicit off. This reuses the sibling Anthropic bridge's convention. Other effort/default handling remains unchanged; unsupported-model validation still applies. The patch was **not applied to the live checkout, image or service**.

`TestChatThinkingDisabledSurvivesResponsesConversion` failed before: no upstream Reasoning object when disabled alone, and `high` survived disabled+high. After correction, explicit off wins and requests no summary; `TestChatThinkingWithoutDisableKeepsExistingEffort` preserves low/enabled/default behavior. Full apicompat tests and race tests passed. **This source correction alone does not fix the demonstrated InferHub Responses limitation.** It is a valid loss-of-intent fix, not acceptance evidence for the live route.

A throwaway `TestP20IsolatedProtocolBoundaries` invoked actual `OpenAIGatewayService.ForwardAsChatCompletions` with isolated account metadata and controlled upstream HTTP responses. Four cases (Responses/Chat × reasoning/no-reasoning) passed: actual outgoing endpoint/model/control were checked; emitted reasoning was preserved exactly when present; absent reasoning stayed absent; response alias rewriting was observed. This is production-function smoke with simulated upstreams, not real upstream completion. The final isolated check also passed applicable existing `TestForwardAsChatCompletions_*` and GPT-6.1 disabled-reasoning refusal tests. Throwaway smoke and copied binaries/source archive were removed after verification; the applicable patch and behavior regression remain in this branch's evidence artifacts.

Fresh installed-native tests:

```sh
CODEBRIDGE_TEST_OMP_NATIVE=1 go test ./internal/agentprovider \
  -run '^(TestOMPBrowserInstalledNativeDispatch|TestOMPBrowserNativeWireEffectBoundary)$' \
  -count=1 -v -timeout=120s
```

**PASS**, package 8.142 s. Exact six callbacks remain available, all twelve forbidden names remain refused; the valid synthetic HTTP case completes with its authorized effect, reasoning/wrong-model cases cause zero effects. These are actual installed SDK/RPC tests with controlled model responses, not a fresh successful real OMP backend request. The previously observed real-backend abort is preserved rather than unnecessarily repeated.

Final CodeBridge checks: `go test ./... && go test -race ./internal/daemon/ ./internal/runtime/ && go vet ./... && go build ./...` **PASS**, 22 tested packages / 13 without; cached unchanged results are identified. `git diff --check` also runs before the evidence commit. Ordinary-provider real acceptance PASS is preserved, not replaced by these cached tests. No CodeBridge runtime source changed in this investigation.

### Approval and remaining acceptance

The existing account lever `extra.openai_responses_mode=force_chat_completions` (see `internal/pkg/openai_compat/upstream_capability.go`) can use the supported protocol without changing OMP's registered model/endpoint. **It is account-wide.** The follow-on preparation below isolates it on a dedicated single-model clone, rather than changing account 30's other models. Use existing account-management APIs and verify scheduler projection, not direct SQL or cache writes. No active mutation was performed. Deployment of the separate converter patch requires separate approval and does not remove the remote protocol constraint.

After a separately approved correction, the real native OMP request must retain exact `local/deepseek-v4.1-flash`, demonstrate the supported outgoing Chat disabled mechanism, record upstream raw identity as well as the loopback alias, emit no raw reasoning, and report zero tokens when exposed. Then the **unchanged** restricted runner must complete without guard or six-tool weakening. That full live acceptance is **BLOCKED** under this session's read-only gateway authority, not claimed PASS from a direct probe or synthetic runner. No Chromium/Keychain test may follow without its separate authorization.

Secret-handling incident: the first configuration-summary tool output accidentally disclosed a local gateway API key due to an incorrect redaction call. It is not copied into committed evidence/patches; later reads kept credentials in memory and summaries sanitized. No rotation, key/database edit or authentication change was performed. The coordinated rotation below identifies exposed key record **1** and both matching local consumers; it requires explicit approval, not another disclosure or an uncoordinated revocation.

Machine-readable sanitized observations: [phase3-p20-gateway-trace.json](phase3-p20-gateway-trace.json). Phase 1.6 remains FROZEN; Phase 2 remains independently BLOCKED; ordinary-provider and native six-tool PASS remain intact. No active Sub2API/container/database/channel/account/key/config change, production daemon/Tunnel change, qualified-browser launch, ACL/TCC/signing change, push or deployment.

## Historical routing preparation from `a05860e` — SUPERSEDED / NOT APPLIED

**Decision: one dedicated paused clone of account 30, singleton target mapping, manual Chat mode; remove only the target mapping from 28/30/36. PREPARED, NOT APPLIED.** OMP 18.10.0 / `local/deepseek-v4.1-flash` / thinking off / exactly six callbacks remain fixed. No new routing implementation, CodeBridge runtime change, paid model request or browser launch was made in this preparation.

Approval manifest with exact request bodies, mapping hashes, preconditions and rollback: [phase3-p20-routing-preparation.json](phase3-p20-routing-preparation.json). Runnable sanitized fixture/regressions: [sub2api-p20-routing-preparation.patch](sub2api-p20-routing-preparation.patch). Both source patches application-check against the inspected `77e5353` checkout without modifying it; `sub2api-thinking-disable.patch` remains a separate, unmodified converter fix.

### Existing capability and current records

Source inspection found **no model-scoped protocol override for these OpenAI accounts**. `shouldForwardOpenAIResponsesViaRawChatCompletions` selects account-wide mode (`openai_gateway_forward.go:1353–1374`); `openai_compat/upstream_capability.go:78–114` gives explicit `force_chat_completions` precedence over cached capability verdicts. The similarly named per-model rules apply to other provider/platform paths, not this OpenAI account.

Group `model_routing` is not a safe substitute: the generic gateway treats it as priority with fallback (`gateway_scheduling.go:276–520`), while the actual OpenAI scheduler does not consume that map. Its candidate/sticky/failover checks do enforce `Account.IsModelSupported` (`account.go:848–908`, `openai_account_scheduler.go:1775–1831`). A **nonempty** exact mapping is a whitelist; an empty map would allow all models. Keep every edited map nonempty and reject wildcard/passthrough/drift during the execution preflight.

Read-only Mac Postgres inspection found group **2** active/openai, model routing disabled, no fallback; channel **1** active, `restrict_models=false`, billing source `channel_mapped`, no exact target rewrite. All of 28/30/36 belong only to group 2. No channel, group or key binding needs changing for the routing correction.

| Existing account | State / schedulable | Original target mapping | Mappings before → after | Protocol for other models |
|---|---|---|---|---|
| 28 | error / false | `deepseek-v4.1-flash` | 319 → 318 | Unchanged |
| 30 | active / true | `combo/deepseek-v4-1-flash` | 92 → 91 | Unchanged |
| 36 | active / true | `deepseek-v4.1-flash` | 3 → 2 | Unchanged |

Group-2 accounts 11/26/32 have no target or wildcard entry. Account 28 is currently unschedulable but must lose the old candidate too, so later recovery cannot restore the wrong rail. Merely adding a prioritized clone would permit old sticky/failover candidates; removing the exact selector excludes them. The new clone maps **only** `deepseek-v4.1-flash` → `combo/deepseek-v4-1-flash`, uses `extra.openai_responses_mode=force_chat_completions`, group 2, inherited priority 50/rate multiplier 1, concurrency **1**, and disables inherited periodic billing probes. The live ID is allocated by the service; test ID `900030` is not reserved or usable as a live ID.

Account-wide force-Chat on 30 was rejected: it would affect all 92 mappings and consumers. One bounded 24-hour usage snapshot saw 588 account-30 requests on local key 1/group 2, including three `glm-5.3-flash` requests; this is evidence of non-P20 impact, not an exhaustive consumer census. Traffic continued during inspection. Other model routes are unchanged by the selected plan, but all group-2 consumers of **this exact alias**, regardless of P20 role or ingress protocol, receive the corrected route. Shared upstream quota/capacity and the clone's independent concurrency/billing ledger remain operational effects.

### Mutation primitive, ordering and rollback

Use **`POST /api/v1/admin/accounts/30/duplicate`** with a stable Idempotency-Key. `admin_account.go:244–345` copies the upstream credential internally and creates the clone **unschedulable**, retaining group bindings; it does not require extracting or printing its key. Inspect the returned real ID privately. Then configure the paused clone using **one-ID `POST /api/v1/admin/accounts/bulk-update`** with the manifest body.

Use three **separate** one-ID bulk updates for 28/30/36, each supplying its own full remaining `credentials.model_mapping`. Do not submit one shared map for all IDs. `account_repo.go:3096–3105` merges credentials at the **top level**, so replacing only `model_mapping` preserves API key/base URL and account 36's other capability metadata. A read-only SQL evaluation of the actual JSONB merge confirmed all other credentials identical, target absent, maps nonempty with the counts above. No SQL write occurred.

The bulk handler (`account_handler.go:2322–2403`) does **not** schedule the OpenAI Responses capability probe that ordinary account create/update can trigger. Keep key/base URL/proxy/header override untouched; mapping-only changes also do not reset upstream billing identity. Bulk updates are not replay-protected by the duplication idempotency wrapper; retry only the same desired values under revalidated preconditions, not stale whole-record state.

These are multiple administration calls, **not an atomic route cutover**. Quiesce/drain affected local consumers, serialize administration, and keep the clone paused until all three exclusions and metadata are verified. Bulk changes commit scheduler-outbox events; mapping changes and enable are **asynchronously** projected, whereas pause/error changes additionally attempt immediate snapshot synchronization (`account_repo.go:3271–3316`). Verify account snapshots and outbox consumption before enabling, and again before resuming requests. Do not flush or write Redis. Group-binding replacement is also not atomic with all bulk fields; pause protects this intermediate state.

Rollback: pause the clone, verify projected pause and drain; restore only each account's original target entry into its **freshly read current** nonempty map using three separate bulk updates, preserving unrelated intervening edits; verify scheduler projection. Leave the clone paused until removal of that newly created record is approved. Original account statuses/groups/modes are never modified. Restoring the old route restores the demonstrated thinking-off failure, so P20 stays BLOCKED. Routing rollback must never reactivate the exposed key.

### Coordinated local key rotation — approval required

The exposed credential is local API-key record **1**, owner **user 1**, group **2**, active, name `opencode`; it is not account 30's upstream key. Privately verified exact matching consumers:

- `/Users/tangxingpeng/.omp/agent/models.yml`: `providers.local.apiKey`.
- `/Users/tangxingpeng/.config/opencode/opencode.jsonc`: `provider.local.options.apiKey`.

Existing key policy has unlimited quota/rate limits (`0`), no expiry and null IP lists. The manifest preserves that policy and group/user ownership. The key string is not mutable through the supported update API. Under an authenticated **owner-user-1** session, create one replacement with **`POST /api/v1/keys`**, mandatory Idempotency-Key, generated rather than custom key; capture its key/record ID privately. API DTOs can contain raw credentials, including update responses; suppress them rather than relying on field-name redaction. Admin account credentials and gateway inference keys are not owner-session substitutes.

Verify new-key authentication with unpaid `GET /v1/models`; surgically update only the two matched consumer fields, preserving file ownership/mode and unrelated content. Drain local consumers and start fresh native processes before proof. Installed OMP supports mtime-triggered offline `refreshIfStale()` and clears config-sourced keys during refresh (`model-registry.ts:657–674,924–927`); fresh processes avoid depending on a particular already-running caller refreshing. Existing in-flight admissions are not cancelled by key revocation.

Then **`PUT /api/v1/keys/1` with `{"status":"inactive"}`**, using the existing cache-invalidation path; verify fresh old-key auth is refused (`401` / `API_KEY_DISABLED`) and new-key auth works. A later tombstone `DELETE` is a separate decision, not required for initial revocation. Do not restore the compromised key on rollback; keep a working replacement or fail closed and prepare another fresh key. The bounded usage/config inspection does not prove there are no other consumers: reconcile those before revocation. No live key, account or consumer file was changed.

### Exercised checks and acceptance limits

Isolated source archive at `77e5353` with sanitized six-account public mapping fixture:

```sh
go test -tags unit -race ./internal/service \
  -run '^(TestP20PreparedRoute|TestAPIKeyService_InvalidateAuthCacheByKey|TestApiKeyService_Delete_(Success|OwnerMismatch)|TestAdminService_BulkUpdateAccounts_AllSuccessIDs)' \
  -count=1 -v -timeout=120s
```

**PASS**, package 3.474 s (129.21 s command wall time including compilation). Earlier non-race route smoke also passed, package 1.681 s. Actual scheduler/forwarder behavior exercised:

- All **425 distinct non-target aliases** retain their eligible account IDs, per-account mappings and protocol predicates; adjacent target spelling is refused by the singleton.
- Existing sticky accounts 30/36 are rejected for the target in both legacy load-batch and priority/LRU selections; exclusion of the new candidate fails instead of falling back to Responses.
- `ForwardAsChatCompletions` selects the Chat endpoint, forwards exact disabled thinking/model and six tool definitions, preserves tool-call ID/name and following tool result, and preserves both presence and absence of injected upstream reasoning. Synthetic ingress/upstream credentials are distinct; only the mapping changes. Captured upstream identity `cb/deepseek-v4.1-flash` remains separate from the emitted local alias. A fixture's zero-token counter is **not** real upstream accounting evidence.
- Existing bulk-success and key cache/delete ownership tests pass. This does not execute live account/key mutations or prove new-key authentication.

The test patch adds only isolated tests/fixture. To reproduce, archive the specified gateway source commit into an owned temporary directory, apply **only** `sub2api-p20-routing-preparation.patch` there, and run the command from `backend/`. Do not apply it or the converter patch to the active checkout/image as part of this preparation.

Fresh installed-native `TestOMPBrowserInstalledNativeDispatch` and `TestOMPBrowserNativeWireEffectBoundary`: **PASS**, package 28.918 s. Native six-tool positive/forbidden dispatch and reasoning/wrong-model zero-effect guards remain intact. These use controlled model/callback responses, not a new paid completion. `go test ./... && go test -race ./internal/daemon/ ./internal/runtime/ && go vet ./... && go build ./...`: **PASS**, 22 tested packages / 13 without tests; unchanged results cached. Ordinary-provider real acceptance PASS is preserved, not newly inferred from cached results.

After approval and corrected live routing/key cutover, perform one bounded real installed OMP restricted-runner smoke with a controlled six-callback peer and exact-output oracle; it must complete without weakening guards. Observe the actual supported outgoing Chat disabled form, record raw upstream protocol identity separately from the gateway alias, and require no raw reasoning plus zero reasoning tokens where exposed (explicitly record missing counters). Reuse the prior real Chat probe only as protocol/capability evidence: it does not prove this unmodified live route or physical model identity. Preserve failures; no automatic paid retries. **P20 remains BLOCKED until that integrated live proof succeeds.** Chromium/Keychain/runtime and matched benchmark still require separate authorization and execution. No push/deploy; Phase 1.6 FROZEN and Phase 2 independently BLOCKED.

## Current realignment from `719d937` — native execution before performance selection

### Corrected scope and retained boundaries

The original P20 role delegates bounded routine browser decisions to an ordinary AgentProvider Run; the daemon hosts no model. Its model/effort binding was always configuration, not a universal model-capability requirement. Hardcoded selection, forced disable serialization, nonempty reasoning/positive-token aborts and normalized thinking-block refusal were overconstraints and are removed from the OMP restricted path.

The configured native model/API and thinking level are checked at session creation, every dispatch and before callback admission; exact request model and six tool names remain checked. Missing/mismatched raw returned model fails closed. Terminal decisions are held until the native stream completes and identity/cancellation checks pass, including a late wrong-model frame. Normal reasoning is processed by the native SDK; only the existing safe presentation projection reaches public Run output. No reasoning is suppressed or relabeled to claim thinking-off success.

The installed source pins, denied tool/MCP/extension discovery, empty context/root, Run UDS bearer boundary, grant attenuation, owned Session/Project/profile/site, credential LOCAL_UI intersection, secure-fill effect checks, cancellation and cleanup remain. Native tool restriction is **not OS isolation**, nor protection against all harmful instructions inside an authorized site.

### Exact model availability without global edits

One unpaid authenticated loopback `GET /v1/models` returned HTTP 200 and listed exact **`deepseek-v4-flash`**. The existing global OMP file has no explicit entry for it and has no discovery setting; registry resolution cannot assume catalog listing implies native readiness. A **private temporary** copy of the already-configured local provider, with the installed SDK's existing `openai-models-list` discovery, resolved exact `local/deepseek-v4-flash`, `openai-completions`, reasoning-capable. Native discovery populated only the private cache. Neither global `models.yml`, gateway routing nor keys changed. No fuzzy alias or `v4.1` fallback was used.

The inspected native discovery returned context/max-token metadata; these are SDK catalog values, not independently verified physical-model capabilities. The successful real Run below verifies actual inference and raw gateway-facing identity through unchanged response guards. It does **not** attest the gateway's physical upstream publisher/model. Do not equate rewritten aliases with physical identity.

### Real native model + durable Run + six-callback authority closure

Executed two bounded native Runs using OMP **18.10.0**, exact `local/deepseek-v4-flash`, ModelPolicy thinking **off**, and the existing local gateway credential/endpoint. Thinking off uses native semantics; zero reasoning was not required or asserted. No separate direct paid model probe was sent.

The isolated test daemon used the actual Run manager/store/ProviderSession binding, inspected native provider, real callback shim, authenticated Run UDS, Session/Project and profile/site grants. The model independently requested `browser_status` → `browser_observe` → `browser_act` and verified the returned completion title before replying exactly **`P20_NATIVE_OK`**. The entire native registry still contained exactly six callbacks, not only the three used by this task. Unneeded navigation/stop/auth tools were not forced into a task merely to increase coverage.

First Run completed with the exact output, one independent click effect, **29.253 s** task wall, but the throwaway driver's count assertion failed: each callback appeared three times through native assistant/tool-start projections plus actual callback admission. This was an accounting defect, not three repeated operations or a failed model task. The implemented smoke/benchmark correction counts authoritative callback admissions (no native TurnRef), not lifecycle projections. A regression preserves two genuinely repeated admissions while excluding duplicate native lifecycle records. Benchmark task wall now ends at observed terminal state, excluding subsequent journal audit, and failures retain elapsed time instead of zero.

After that correction, the second real Run **PASS**: completed, exact output, ProviderSession bound, **one `browser_status`, one `browser_observe`, one `browser_act`, one independent click effect**, **9.252 s** task wall; terminal acknowledgment had no remaining callback lease. Preserve the first instrumentation failure. These two times are **not** a comparison between models/efforts or proof of latency improvement.

**Controlled-engine limit:** the browser engine is the existing fake DOM/state fixture; signature/host-guard seams are acceptance-only, not production qualification. Real native model/Run/callback execution is proven, but no real Chromium, independent HTTP business POST, Keychain read, TCC attribution, production spawn guard or actual website success is proven. The test host emitted existing Computer-preflight warnings; a fixture guard bypass does not resolve them or attest the production daemon's permissions. No permissions changed. Raw real-run reasoning/token accounting and complete model decision-round/repeated-operation ledgers were not collected; record those as unmeasured, not zero.

Reproduction source is retained in [phase3-p20-native-controlled-smoke.patch](phase3-p20-native-controlled-smoke.patch), application-checked, not installed as an always-running paid test. Apply only in an owned Phase 3 archive, compile `cmd/codebridged` as its callback shim, and explicitly set `P20_SMOKE_SOURCE` to a private native-resolvable catalog plus `P20_SMOKE_SHIM`/`P20_SMOKE_EVIDENCE`; run `go test ./internal/daemon -run '^TestP20RealNativeControlledBrowser$' -count=1 -v -timeout=150s`. It performs real model requests and requires an explicit isolated setup; it must not be described as real-browser acceptance. The exercised throwaway source and private state are removed after evidence retention.

### Focused regressions

Installed-native `TestOMPBrowserInstalledNativeDispatch` and expanded `TestOMPBrowserNativeWireEffectBoundary` **PASS**, package **19.284 s**. Valid, configured-high, ordinary reasoning and positive reasoning-token cases complete their authorized effect. Wrong/missing/late-wrong raw identity, forbidden tool, unavailable model and wrong API refuse effects. All twelve forbidden tool names remain refused and six approved callbacks remain available. Daemon policy tests cover alternate local model/high thinking, request override refusal, changed policy, exact execution binding and existing grant/lease/credential/cancellation paths. Callback accounting regression and frozen business-oracle tests pass. These deterministic native cases use controlled model HTTP responses, not additional real paid tasks.

### Same-task performance protocol — prepared, not executed

Reuse the existing **O1/O3/O5/O7/O8/O11b/O11c** matched workload unchanged; O1 has two site measurements aggregated as one objective. Keep task text, fixture dependencies, page initial state, auth/grants, observation/action contract, shim/SDK build, wall ceiling and success oracle identical. Fresh independent fixtures/profile state per arm; exclude fixture/sign-in/compilation setup and journal audit, separately report cold-start versus warm native setup. No Main-Agent intervention inside a bounded task; auth/ambiguity/out-of-scope termination is classified, not silently helped into success.

Initial bounded candidate set: verified `local/deepseek-v4-flash` with **off vs low**, then the existing `local/deepseek-v4.1-flash` / off as reference if needed. Verify actual native availability of each exact pair first; unsupported/clamped levels are unavailable, not fallback. Thinking content/character counts are not a ranking criterion. Do not expand into a provider/subscription survey. Alternate candidate order over at least three complete repetitions per task/pair; record every failure and timeout, with no hidden retry. This sample supports an exploratory choice, not a statistically established SLA.

Required ledger per task/pair: admission-to-terminal end-to-end time; independently verified success/attempts; complete native assistant decision rounds; actual browser callback operations/refusals; repeated typed operations classified as required recovery (notably O7) versus unnecessary redoing/polling; wrong-target effects and confidentiality refusals/exposures. Retain a private bounded native event/callback audit for rounds/repetitions, publishing only counts/classifications, never page values, tokens or raw reasoning. Do not infer rounds from tool count: one decision can batch several tools. Existing public journal deliberately lacks arguments/complete turn boundaries; current report's `model_turns=null` is honest. Collect and independently review the supplemental acceptance-only ledger before selecting defaults; do not add production telemetry or widen public journal disclosure merely to count repetitions.

Selection order: **security/confidentiality violations disqualify; success must not regress; then compare per-objective and whole-workload time (median/range, failures/timeouts included separately), decision rounds and unnecessary repeated operations.** Preserve failure latency rather than selecting only fast successes. The scripted WITHOUT arm remains a mechanics reference, not a Main-Agent-model baseline; a claim that delegation is faster than Main-Agent execution needs a genuinely matched model-driven caller arm. Historical 115/46 counts are not fresh performance evidence.

No default-model/effort change is justified by two trivial native smokes. The inherited default remains provisional; `local/deepseek-v4-flash` is the first **verified candidate**, not declared fastest. Real Chromium and matched task measurements remain **BLOCKED / NOT EXECUTED**: P0 authorization is present, but the operator-confirmed Phase 2 window is still active, and actual runtime/live Keychain proof is outstanding. Former zero-reasoning routing preparation is superseded and must not be executed for this objective. Exposed local-key remediation remains a separate risk, explicitly unperformed under the current no-key-change instruction.

### Final verification and untouched boundaries

`go test ./... && go test -race ./internal/daemon/ ./internal/runtime/ && go vet ./... && go build ./...` **PASS**: 22 tested packages / 13 without tests; changed daemon race package **114.510 s**, unchanged runtime race cached. Focused installed-native cases above ran explicitly, not as skipped default tests. Callback accounting/frozen business-oracle tests also passed in the fresh `cmd/run-smoke` package run. Ordinary-provider real acceptance remains prior PASS, not newly inferred from cached checks.

Built the actual updated smoke and invoked `local/deepseek-v4-flash` / low with qualified-browser path and matched-benchmark flag **without** `-authorize-real-browser`: exit **1**, `real browser execution requires explicit -authorize-real-browser; no browser has been launched`. This exercises the unchanged authorization gate, not real-browser startup or benchmark. The isolated smoke patch passes `git apply --check`; changed evidence is checked for the known exposed key's absence and whitespace before commit. Throwaway source, compiled binaries and private credential/catalog/cache state are removed; no production/global mutation, browser launch, ACL/TCC/signing change, push or deployment. Phase 1.6 FROZEN; Phase 2 independently BLOCKED.

## P0 authorized preparation from `8d16bb8` — 2026-10-13

**Authorization is present; the immediate blocker is coordination, not missing P0 consent.** The operator explicitly authorized isolated dedicated Chromium/profile, legitimate signature verification, user-confirmed one-time Keychain requests, real restricted tasks/safety/benchmark, and owned cleanup. They then confirmed **Phase 2 TURN still executing** when asked only about the shared Mac window. No browser or Keychain prompt is launched while that window is held. No network/proxy/capture/VPS resource was touched. An empty private process-marker check is not evidence that their window ended.

Static preflight **PASS**: `codesign --verify --deep --strict` plus exact identifier/Apple anchor/leaf Team-ID requirement passes for retained dedicated bundle; main SHA256 remains `d82b6972fd0cd81c9e916e6cc15a2018ae11c07147cb70675d94e9b708d399a5`, signing ID `com.codebridge.chromium`, Team `HXAV5ALQQG`, Apple Development signature. Renderer is same Team, ID `com.google.chrome.for.testing.helper.renderer`. Both retain hardened-runtime `0x10000`, no emitted entitlements. JIT/runtime behavior remains an **unexercised risk**, not a reproduced failure. No re-signing was performed. The bundle predates this invocation and is not an owned resource to delete.

A Security.framework lookup used only `kSecReturnAttributes`, **no `kSecReturnData`**, with authentication UI explicitly forbidden. `Chromium Safe Storage` / account `Chromium` metadata matches; default Keychain reports unlocked. This does not read its secret/ACL, trigger a prompt, prove browser permission or bind a future request to that item. **No fresh Keychain request exists yet.** After window release, correlate the actual test process/path/identity and displayed item; user may Allow once only for the intended request. A timed-out/killed process does not retain a reusable grant. Unexpected items/requesters are not automatically accepted.

### Prepared real entry points

`cmd/run-smoke` now accepts **`-provider-state-dir`** to select an existing private acceptance catalog without global edits, and **`-browser-safety-checks`** for a separate real qualified-engine safety invocation. The existing `-authorize-real-browser` and `-launchd` boundaries remain. Browser smoke now requires explicit successful stop plus closed/not-live status before reporting PASS, and times task admission through terminal observation rather than excluding admission or including later audit work.

The safety entry point uses actual shipped MCP/qualified engine/real fixture POST oracles: old observation invalidated by same-site navigation must refuse without POST; fresh positive control must submit exactly once; the single real approval-backed **owned fixture grant** is revoked, observe/act and named Run admission must refuse; restoration is restricted to that exact unchanged fixture grant only for a separate finite read-only real OMP cancellation exercise. Cancellation requires a bound ProviderSession, actual durable cancel fence then terminal cancelled, no callbacks after that fence, no browser-effect/POST increase, owner observation proving lease release, and verified browser stop/status. Racing to normal completion is explicitly **missing cancellation proof**, never a substituted PASS. No production store, secret grant or native consent automation is used.

Wrong-model/forbidden-tool negatives continue through actual installed SDK/RPC with controlled HTTP responses. Those are not physical-browser negatives. The safety report distinguishes them from physical stale/revocation/cancellation evidence and emits partial failures. Its independent oracle/contradictory-refusal/exact grant/cancel-fence regressions are deterministic; they cannot certify real Chromium by themselves.

### Private measurement completeness

Only the explicit acceptance provider sets `Config.BrowserEvidenceDir`, an existing owner-only directory, with exclusive 0600 `<RunID>.json` files. The native runner counts **complete verified assistant decisions**, serialized requests, admitted proxy callbacks and per-tool attempted/returned/refused/transport-failed outcomes. It counts occurrences after the first **identical full callback arguments**, separately for `browser_act`, using transient fingerprints; neither arguments, fingerprints, text, reasoning nor credentials are retained. Ordinary execution leaves instrumentation unset. Evidence errors fail explicit acceptance; missing/old-schema counters are unavailable, never zero. Returned error results count as returned callbacks with a separate refusal count, not successful browser effects.

The same seven-objective report carries per-Run native counters, actual callback journal counts, task wall, independently checked task success and objective success rate. **O1 requires both site parts** before crediting its one objective. Missing measurements remain null; scripted WITHOUT remains no-model. Exact-repeat counts preserve refs, so redoing a semantic operation with a fresh ref is not counted as an exact repeat; they are a measured lower bound, not an unnecessary-retry classification. Required O7 recovery must not be penalized as an error. Actual comparative performance and semantic-repeat interpretation remain pending real runs.

Prepared future invocation, only after shared-window release (P0 authorization already granted):

```sh
COMMON=( -provider omp -model local/deepseek-v4-flash -thinking off \
  -provider-state-dir "$PRIVATE_NATIVE_SOURCE" \
  -browser-binary "$QUALIFIED_BROWSER" -browser-shim "$ISOLATED_SHIM" \
  -timeout-seconds 120 -launchd -authorize-real-browser )
"$SMOKE" "${COMMON[@]}"                         # real native task + POST + stop proof
"$SMOKE" "${COMMON[@]}" -browser-safety-checks # separate real safety/cancel task
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark -browser-baseline
```

Private source must first resolve the exact model using existing native discovery as above; do not rewrite global OMP catalog or substitute an alias. Each new browser process may require a new one-time user confirmation. Proceed to off/low same-task comparisons only after actual success/safety/runtime gates; no repeat paid request merely to manufacture a PASS. No model-default/effort-speed decision is made from preparation or reasoning length. Phase 1.6 FROZEN, Phase 2 independently BLOCKED; no production/global change, push or deployment.

### Exercised preparation checks (not real browser results)

`GOMAXPROCS=2 CODEBRIDGE_TEST_OMP_NATIVE=1 go test -p 1 ./internal/agentprovider -run '^(TestOMPBrowserInstalledNativeDispatch|TestOMPBrowserNativeWireEffectBoundary)$' -count=1 -v -timeout=180s` **PASS**, package **18.109 s**: actual installed SDK dispatch and controlled native HTTP/RPC, including normal reasoning, positive reasoning-token usage and repeated-action accounting. Wrong/missing/late-wrong model, unregistered tool, unavailable selector and wrong API retain zero-effect refusals. These responses/callbacks are controlled, not real Chromium or additional paid model calls.

`GOMAXPROCS=2 go test -p 1 ./... && GOMAXPROCS=2 go test -race -p 1 ./cmd/run-smoke ./internal/agentprovider && GOMAXPROCS=2 go vet -p 1 ./... && GOMAXPROCS=2 go build -p 1 ./...` **PASS**: 22 tested packages, 13 without tests; fresh changed-path race runs **2.325 s** / **34.072 s**. Actual smoke/shim binaries also built. Safe actual CLI probes both exit **1** before daemon/browser launch: matched benchmark without `-authorize-real-browser` reports `real browser execution requires explicit -authorize-real-browser; no browser has been launched`; safety flag without a qualified browser reports its separate-invocation requirement.

Preparation initially exposed defects in the new harness, not Run Core: exact grant restoration compared local-time versus persisted UTC timestamps; restoration now uses UTC millisecond precision and retains full unchanged-record matching. Private-metrics test directories needed explicit 0700, and the native wire fixture needed a real safe Run ID. Initial failures are retained; focused and full checks above pass after correction. Temporary Swift metadata source and compiled smoke/shim are cleaned; the pre-existing qualified bundle is retained. No actual task success rate, wall-time comparison, live Keychain request, Chromium effect or browser safety PASS is claimed by these checks.

## Actual P0 attempt from `3e2d93e` — 2026-10-13

The operator's new coordination decision supersedes the previous window hold: Phase 2 second TURN measurement is paused for PVE network recovery; Phase 3 may use independent Mac resources without waiting for that recovery. Read-only `ps` classification found no packet-capture/Phase 2 test/old qualified acceptance process; read-only Docker inventory found existing services only, no Phase 2 test container. No container, network, proxy, capture, remote resource or Phase 2 worktree was changed.

Built current isolated smoke/shim. Before launch, actual deep/strict exact-identity verification and executable SHA256 again passed. A 0700 private source copied only the existing local provider into a 0600 catalog, enabled existing `openai-models-list` discovery and refreshed only `local` through the installed SDK. Exact `local/deepseek-v4-flash` resolved as `openai-completions` with native credentials available. This was unpaid catalog discovery, not inference or physical-upstream model attestation; the global catalog digest remained unchanged.

Executed the actual `run-smoke` with private catalog, exact model, ModelPolicy off, qualified binary, isolated shim, `-timeout-seconds 120 -launchd -authorize-real-browser`. No fake engine, OSCrypt override, permission/signature seam or certificate bypass was used. Actual Chromium PID **84631**, parent acceptance PID **84626**, launched `--headless=new --remote-debugging-pipe` with fresh profile **`bpr_64e5a4e3c0a72be0e4e8df184b481533`** under the owned `cbr2086311362` temporary runtime.

At **2026-10-13 10:08:16.544360 +0800**, `securityd` recorded **“displaying keychain prompt”**, action **24**, for that exact PID and dedicated bundle (`/private/tmp` is the `/tmp` alias). The requester identity was correlated; **the log did not identify the item**. Earlier `Chromium Safe Storage` / `Chromium` metadata is only an expected item, not this request's item attestation. The user was asked only for the necessary live manual verification/action and selected **“请求不匹配或无法确认”**. No Allow was confirmed; no automatic approval, Always Allow or ACL/TCC change was made.

The actual smoke exited **1** after **36.28 s**: `mcp call browser_start` → transport `Post "http://localhost/mcp": context deadline exceeded`. The prompt/timeout are correlated; this does not independently prove a mismatched item, JIT failure, model failure or gateway defect. Actual browser-start acceptance **FAIL**, P20 **BLOCKED**. Observation/action/independent business-result/explicit stop checks and `agent_start` were **not reached**. No real native inference or ProviderSession binding occurred in this attempt. **36.28 s is failed startup-attempt wall, not browser task latency.** Seven-objective WITH/WITHOUT attempts are **0**; task success rate, model decision rounds, delegate calls and repeats remain unavailable/null, not zero-valued performance evidence. No default model/effort change is justified.

After failure, actual owned browser/acceptance/helper processes and temporary launchd job were absent. The automatic-cleanup path left/recreated profile preference files; its cause is not established. With no owned process remaining, the exact owned residual runtime was manually removed. Private catalog/cache/probe and smoke/shim were removed, and absence checked. The pre-existing qualified bundle was retained; no frozen browser implementation was changed to speculate about residue causality.

Reachable safety verification completed separately: fresh installed-native dispatch and wire regression **PASS**, package **17.256 s**. All six approved callbacks remain available; forbidden names and wrong/missing/late-wrong identity refuse effects. Valid/high/normal-reasoning/positive-usage/repeated-action cases pass against controlled HTTP/MCP. This is actual SDK/RPC enforcement, **not physical-browser negative proof**. Real stale-observation/revocation/cancellation and seven-objective measurement remain blocked behind successful runtime plus confirmed intended live Keychain item.

**Resume boundary:** P0 consent is already valid and Mac coordination is no longer blocked. Do not reuse or approve the expired PID/request. A fresh controlled attempt requires the user to identify the actual requester/item and personally Allow once while that process remains live. If the item or application differs, retain refusal and investigate that specific discrepancy; do not provision keys, edit ACL/TCC, alter signing entitlements or relax guards. Normal reasoning is not a blocker. Phase 1.6 FROZEN; Phase 2 independently BLOCKED/paused for PVE recovery; production/global services untouched, no push/deploy.

## Attended diagnosis from `dbe9d78` — corrected attribution and Renderer variant

Read-only GUI preflight: console UID matches 501, `gui/501` exists, CG session is on-console/login-done; default Keychain status/state/metadata lookup all return 0 and unlocked. Screen-lock state was unavailable, not inferred; the operator separately confirmed desktop visibility. No capture or Phase 2 test process/container conflicts were observed. Actual metadata queries forbade authentication UI and secret data. Exact `local/deepseek-v4-flash` native discovery succeeded in a private catalog; no paid inference occurred.

**Retrospective correction:** `securityd` recorded `user approved 'allow'` for old PID **84631** at **10:08:30.115566**, after its **10:08:16.544360** prompt and before the older attempt ended. The previous answer did not confirm that action, but the system event does. Do not continue claiming that missing approval alone caused the old timeout. Its actual item was not attested.

The attended unchanged-browser attempt used PID **7975**, parent **7973**, isolated profile `bpr_3c37e3b6cda01a1990c45396cd80b997`. Prompt **10:42:43.911224**; V8 CodeRange errors began **10:42:44.598498**; daemon stopped **10:43:19.950**; user Allow was logged **10:45:31.933202**. Exit **1**, attempt wall **40.53 s**. User confirmed the actual item as Chromium Safe Storage, but this Allow was late/expired. The first temporary diagnostic extended only some startup waits and failed to preserve the promised 8-minute window because page creation retained 30 seconds. This is an acceptance-harness limitation, not a successful prompt closure.

Both attempts captured `V8 process OOM (Failed to reserve virtual memory for CodeRange)` and `sandbox_extension_issue_file_to_process ... Operation not permitted`. No kernel/amfid syscall-denial record or current Chromium crash report was found. A later read-only memory snapshot reported 32 GiB physical memory / 63% free; that is not a contemporaneous virtual-memory proof. An isolated 64 KiB `MAP_JIT` probe under ad-hoc Hardened Runtime returned **EINVAL 22** without entitlements, but succeeded with only `com.apple.security.cs.allow-jit`. No generated code was written/executed, no Developer private key or Keychain was used by the probes, and no browser was substituted. This directly proves the OS JIT entitlement mechanism, not Chromium's exact mmap errno or complete runtime success. Apple's [JIT entitlement contract](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.security.cs.allow-jit) states that Hardened Runtime disallows MAP_JIT by default.

The operator explicitly authorized a new isolated browser copy, same Team/identifier, only Renderer `allow-jit`, coherent enclosing signatures and one bounded verification. Ordinary Renderer was initially corrected, but Aperitif Renderer was missed. Deep/strict verification passed; first corrected main SHA256 `0b17c308cec54854d9b5b8ef2c60b6bc5fdbc8ebf2fae2f0a5f0c60779f4537f`. Original bundle was untouched. Startup/first-page waits and a PID/profile-specific operator release were confined to an owned source archive; production/frozen deadlines and guards were not edited. Error reporting in that archive exposed MCP error text instead of a blank structured error.

The authorized verification used PID **41711**, parent **41709**, profile `bpr_40d2b2ecfc42bd1f11770e7a8d106cdc`. Prompt **11:36:31.091979**; first CodeRange failure **11:36:32.542750**; daemon stopped **11:37:08.080**; user Allow logged **11:37:32.438946**. Exit **1**, attempt wall **46.73 s**, actual result `computer unavailable: browser_page_failed`. The guarded page failed before operator release; neither `agent_start` nor the release gate was reached. Retaining a failed/quarantined page was not used to manufacture startup success.

**Actual variant evidence:** failing PID **41828** has unified-log `processImageUUID` **`4C4C44D6-5555-3144-A171-F5B43C55227E`**, exactly the owned **Aperitif Renderer** executable's Mach-O UUID. Ordinary Renderer UUID is **`4C4C4427-5555-3144-A18F-4930FC2AF9C2`**. Aperitif Renderer still had Hardened Runtime with no entitlements during that verification. Both variants share the Renderer signing identifier, so identifier-only inspection missed the distinction. [Chromium's signing roles](https://chromium.googlesource.com/chromium/src/+/cfaadc5a132d78e1828635aa8405a499f3e14864/chrome/installer/mac/signing/parts.py) assign both the Renderer entitlement file; this source reference is corroboration, not an attestation of the installed build's source commit.

The unified log renders an older Phase 2-worktree path for the matching image UUID. All inspected owned framework links resolve inside the isolated bundle and the main executable load commands have no such absolute dependency. **UUID proves variant, not physical helper path.** No live helper `proc_pidpath` was captured; do not claim execution of Phase 2 files, or claim that descendant-path containment passed. A future permitted launch must record the actual live helper path as well as role/UUID/signature.

Within the already authorized Renderer-only scope, Aperitif Renderer was then given the same sole `allow-jit` entitlement; Framework and outer app were coherently re-signed with Team `HXAV5ALQQG`, retaining runtime and identity. Strict/deep exact requirement **PASS**; final main SHA256 **`9ce077ba9795b8f3b77d401cce28e8074550e351f9d611027705d00b43ac039c`**. No unsigned-executable-memory, disable-library-validation, sandbox disable or new tool authority was added. The operator was offered one additional causal verification and selected **“停止并提交现有证据”**. It was **not executed**. The final correction has no real Chromium failing-before/passing-after proof and is not accepted for deployment.

Owned processes/jobs were absent. Private source/catalog/cache, probes, signed copy and both owned residual runtime/profile trees were removed; the pre-existing bundle retains its original digest. Actual model Runs/ProviderSessions/physical safety scenarios and all seven-objective arms were not reached; decision/call/repeat/latency/success-rate values remain null/unmeasured, with **zero paid inference**. Existing SDK regressions remain prior PASS, not new physical-browser evidence. **Next minimum action:** only if the operator reopens execution, rebuild the isolated copy with both actual Renderer variants minimally qualified, retain all guards, attest the live helper executable, and allow only a fresh matched current request once while live. No P0 reauthorization, global/gateway/key change or PVE recovery is needed. Phase 1.6 FROZEN, Phase 2 independently BLOCKED/paused; no production changes, push or deployment.
