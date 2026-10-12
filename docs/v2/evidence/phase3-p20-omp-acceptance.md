# P20 OMP executor retarget and acceptance — 2026-10-12

**P20 overall BLOCKED. Exact native model invocation PASS; effective thinking-off FAIL; installed model-visible browser tool boundary PASS; real browser smoke and seven-objective comparison BLOCKED / NOT EXECUTED.** Starting commit `6df8acf2719119193b85d127ce4b774f0f2a8a46`, worktree `codebridge-phase-3`, branch `phase-3-run-core`. This operator selection supersedes Ark/OpenCode qualification as P20 prerequisites; historical ordinary-provider acceptance remains PASS. No Phase 1.6 contract, Phase 2 implementation, Run Core architecture, production daemon/Tunnel, signing, Keychain ACL or TCC changes. No push/deployment.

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

The standard none-field diagnostic was justified by installed native support (`none-effort`) and the local gateway source's Chat Completions-to-Responses effort propagation. It was not a guessed model fallback. Both observed failures are preserved. The deployed gateway's exact upstream routing/translation was not proven by reading a checkout; no backend defect location is asserted from that alone. No Ark subscription/AgentPlan or OpenCode executor qualification work is required or performed.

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

1. Resolve the configured local gateway's demonstrated failure to honor thinking-off for the exact alias, without model fallback; authorize any actual gateway service/configuration change separately. Repeat acceptance only after a justified correction, observing raw identity and reasoning behavior.
2. Separately authorize qualified temporary Chromium runtime/signing evaluation if needed, then a fresh controlled launch with live inspection of the exact Keychain requester/item. Previous temporary authorization/prompt evidence is not reusable permission. Production prompt-free Keychain release remains separate.

Until then, no full P20 PASS is possible even though native model invocation and the installed model-visible restricted tool boundary are proven.
