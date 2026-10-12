# P20 OMP executor retarget and acceptance — 2026-10-12

**P20 overall BLOCKED. Exact native model invocation PASS; installed model-visible browser tool boundary PASS; unchanged loopback route thinking-off FAIL. The `43f6067` follow-on investigation below identifies a source conversion defect and independently demonstrates that the exact mapped upstream alias honors disabled thinking on Chat Completions but not the observed Responses rail. This is not an integrated P20 PASS. Real browser smoke and seven-objective comparison remain BLOCKED / NOT EXECUTED.** Starting implementation commit `6df8acf2719119193b85d127ce4b774f0f2a8a46`, worktree `codebridge-phase-3`, branch `phase-3-run-core`. This operator selection supersedes Ark/OpenCode qualification as P20 prerequisites; historical ordinary-provider acceptance remains PASS. No Phase 1.6 contract, Phase 2 implementation, Run Core architecture, active gateway configuration, production daemon/Tunnel, signing, Keychain ACL or TCC changes. No push/deployment.

## Exact binding and native authority decision

ModelPolicy defaults to **provider `omp`, model `local/deepseek-v4.1-flash`, thinking `off`**, still disabled unless an absolute `--agent-browser-shim` is supplied. Requests cannot override provider/model/thinking/autonomy. Operator OMP bindings to another model or enabled thinking are refused, not silently replaced. `--agent-browser-provider` permits explicit legacy OpenCode selection with its explicit model; working OpenCode support and ordinary OMP/Codex/OpenCode paths are retained.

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

## Real selected model and thinking-off evidence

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

## Effective negative authorization proof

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

After thinking-off is genuinely honored and browser runtime/Keychain prerequisites are safely satisfied, use newly built independent binaries:

```sh
COMMON=( -provider omp -model local/deepseek-v4.1-flash -thinking off \
  -browser-binary "$QUALIFIED_BROWSER" -browser-shim "$ISOLATED_SHIM" \
  -timeout-seconds 120 -launchd -authorize-real-browser )
"$SMOKE" "${COMMON[@]}"
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark -browser-baseline
```

These commands are a gated procedure, **not authorization to bypass current prerequisites**. Require fresh inspection/explicit permission for the controlled browser/Keychain request; no Always Allow, ACL/TCC changes, daily-browser profile, mock OSCrypt, production daemon/Tunnel or signing exception. If signing/runtime correction is needed, it requires separate explicit authorization. Preserve failed/incomplete measurements and require independent output confidentiality review before acceptance.

## Next necessary operator action

1. Approve the prepared **dedicated account-30 clone with an exact singleton mapping**, plus removal of that exact mapping from accounts **28/30/36**, as specified in the routing preparation below. Do **not** apply account-wide `force_chat_completions` to account 30. The existing raw Chat rail preserves the demonstrated supported `thinking.type=disabled` form; the separate converter patch is not a substitute for routing. After an approved change and coordinated local-key rotation, repeat real native OMP / exact model / six-tool runner acceptance and preserve raw upstream identity/usage; no reasoning suppression or model fallback.
2. Separately authorize qualified temporary Chromium runtime/signing evaluation if needed, then a fresh controlled launch with live inspection of the exact Keychain requester/item. Previous temporary authorization/prompt evidence is not reusable permission. Production prompt-free Keychain release remains separate.

Until then, no full P20 PASS is possible even though native model invocation and the installed model-visible restricted tool boundary are proven.

## Gateway trace from `43f6067` — 2026-10-12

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

## Routing preparation from `a05860e` — 2026-10-12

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
