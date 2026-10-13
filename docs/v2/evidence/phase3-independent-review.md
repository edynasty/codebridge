# Phase 3 independent implementation and security review

2026-10-12. Reviewed branch `phase-3-run-core`, commit `c3e7ec7aa2dbf0e7f8b6c5ec3059aa81044d7268`, against `b027515d3700d9d55af4f8495423e6f85a65da86`. Reviewed actual commits `329c82c`, `f0a2ccc`, `f2d5277`, `c3e7ec7`, implementation, frozen provider/architecture contracts, Phase 3 design/result, and corresponding tests. Corrections: **`abdfb70`**.

## Verdict and boundaries

The reviewed commit was not acceptance-complete: ten implementation defects reproduced in an isolated archive of `c3e7ec7`. Focused fixes and regressions now pass. The closure review of **`7b6c99a`**, with thinking restriction correction **`4b18877`**, is recorded below: all three ordinary providers passed real strict Run/continuation acceptance. P20 real execution and performance remain **BLOCKED**, not failed or proven. Phase 1.6 remains **FROZEN**; Phase 2 remains independently **BLOCKED** until its own gates pass. No production daemon, Tunnel, Keychain ACL, TCC permission, signed App identity or Phase 2 worktree was changed. No push or deployment.

Provider restrictions, descriptor checks and process groups are not OS isolation. No new sandbox, native approval router, process reattachment or orchestration architecture was introduced.

**Current P20 objective supersedes the historical fixed-model/zero-reasoning gate below:** lower task completion time while preserving success/security/autonomy. Operator ModelPolicy chooses OMP local model/thinking; normal reasoning does not abort execution. [Current P20 evidence](phase3-p20-omp-acceptance.md) records real native `local/deepseek-v4-flash` controlled-engine Run/callback completion; actual Chromium/Keychain and comparable performance remain unproved. No gateway or global OMP/key change is needed. Ordinary-provider PASS and historical observations remain preserved.

## Confirmed findings

All before-results below were observed against the isolated reviewed commit, not inferred from source. All fixes are in `abdfb70`.

| ID / severity | Evidence at reviewed commit | Correction and behavior regression |
|---|---|---|
| F1 **High** — hard-link confidentiality | `projectops/files.go:56–75` used `O_NOFOLLOW` but accepted multiply linked inodes. An allowed alias to `.env` or an outside-Project file exposed unknown secrets in Read/ReadText and MCP, retained forbidden write preimages in patch artifacts, and retained checkpoint bytes. | Descriptor `Fstat` refuses `Nlink != 1` before reading bytes. `TestHardLinkAliasesCannotReadOrRetainSensitiveBytes`, `TestCheckpointRejectsHardLinkedSensitiveAlias`, `TestProjectReadRejectsHardLinkedSensitiveAlias`. |
| F2 **High** — native conversation identity changes | `agentprovider/execution.go:234–265` checked requested continuation identity, but not a different second identity on a fresh Run. Codex projected `foreign-secret`; OpenCode accepted the foreign frame and later output. Runtime never received a second binding to reject. | Latch binding rejection, clear final output, withhold subsequent frames and terminate the verified group. `TestFreshRunRejectsSecondNativeIdentityAndWithholdsOutput`. |
| F3 **High** — unchecked live group signals | `execution.go:97–119,234–237` signalled numeric groups without checking recorded start identity; normal finish reaped before signalling. The mismatched-identity cancellation reproducer returned success and signalled its real fixture child. | Exact kernel start/group verification while the owned child is unreaped; exit observation before `cmd.Wait`; signal once under the execution mutex. `TestCancelRejectsMismatchedOwnedIdentityBeforeSignal`, plus concurrent cancellation coverage. |
| F4 **High** — surviving group released on recovery | `runengine/process_unix.go:14–23` treated an absent leader as disposal. A real fixture's leader exited while its child survived; Inspect returned `false,nil`. | An absent/mismatched leader with a surviving numeric group requires reconciliation, without signalling unverifiable processes or releasing admission. `TestRecoveryAbsentLeaderDoesNotReleaseSurvivingGroup`. |
| F5 **High** — launch/binding crash window | `manager.go:147–175,706–724`: native launch occurs before durable process identity binding. Recovery released a running Run with no recorded identity despite being unable to prove no process had launched. | Running/missing-identity recovery fails closed and preserves native ownership. `TestRecoveryWithoutDurableProcessIdentityDoesNotReleaseNativeOwner`. This contains the window; it does not make launch and SQLite binding atomic. |
| F6 **High** — authority-cleanup failure acknowledged | `manager.go:590–594,628–631`: a cleanup panic still persisted `interrupted` with output `done`, releasing native ownership and making terminal cancellation acknowledgeable. | Preserve the cleanup failure through process disposal; do not publish terminal state/output or release ownership. `TestCleanupFailureRetainsNativeOwnershipAndRefusesAcknowledgment`. |
| F7 **Medium** — successful leader exit becomes failure | `execution.go:114–119` called Wait before retiring descendants holding inherited pipes. Real fixture returned `exec: WaitDelay expired before I/O complete`. | Observe leader exit independently, retire its verified group, then reap/drain. `TestNormalLeaderExitRetiresPipeHoldingDescendantsBeforeWait`. |
| F8 **Medium** — stale migration plan | `runtime/migrate.go:306–315` selected migration steps before the SQLite writer lock. A stale v5 opener following a completed peer upgrade repeated v6 DDL: `duplicate column name: root`. | Re-read locked schema ledger after `BEGIN IMMEDIATE`; recognize completed peer upgrades and refuse newer schemas. `TestMigrateV6StaleOpenerRechecksLockedLedger`. |
| F9 **Medium** — backup destination safety | `migrate.go:290–300` used Stat and applied private mode only after copying. The isolated dangling-symlink backup was accepted, rather than refused. | Reserve destination with exclusive creation and mode 0600 before `VACUUM INTO`. `TestMigrationBackupRefusesDanglingSymlink`. Same-UID filesystem tampering is not an OS-isolated threat boundary. |
| F10 **Medium** — import replay poisoned by equivalent path | `runtime/import_v1.go` authorized/keyed a cleaned workspace but queried using the unclean spelling. `root/.` imported zero Runs and committed the canonical workspace's replay identity. | Use one cleaned workspace for authorization, replay key, source query and stored Run root. `TestV1ImportEquivalentWorkspaceDoesNotPoisonReplay`. |

Integration verification exposed Darwin-specific errors in the first process fix: `Getpgid` failed on unreaped zombies and repeated/no-live-member group signals returned EPERM. These were corrected before committing: one kinfo identity snapshot, single-shot signals, and kernel enumeration confirming a zombie-only group before treating that EPERM as absence. A live permission failure remains an error. No test was weakened to accept failed cleanup.

## Lifecycle and ownership assessment

Durable admission/result+journal transactions, queued/running native-owner reservation, idempotency fingerprinting, new-Run continuation, request-disconnect independence, cancellation precedence and fail-closed persistence handling have behavior coverage. The review added failed-authority-cleanup and missing-identity ownership cases absent from the original claims.

Residual limits:

- Across restart, inspect-to-group-signal is still a TOCTOU operation, not an atomic kernel identity-bound kill. Live execution's unreaped-child pin is not available after daemon death.
- Process start identity is persisted at millisecond precision. A group is lifecycle hygiene; descendants can escape through another session/group.
- Missing durable identity or unattributable surviving groups now block admission and require explicit process reconciliation. Never delete ownership rows or signal a PID solely to make recovery succeed.
- Reattach and native approval routing remain false. Controlled recovery/process tests do not prove a hard-killed production/native-provider recovery scenario.

## AgentProvider autonomy and P20 authority

OMP and ordinary OpenCode truthfully declare host-full, not read-only or workspace sandboxes. Installed OMP source maps auto-approve to yolo; allow-home is a startup-directory choice, not a filesystem permission boundary. Installed Codex exec/resume help accepts explicit config overrides; adapter sets sandbox mode and `approval_policy=never`. The native mode is not CodeBridge-wide isolation of all configured integrations.

P20 reconstructs and probes native configuration with deny-all/exact six-tool permissions; rejects extra MCP/agents/plugins/skills/overrides; checks exact model listing; uses an empty root and a same-UID, bearer-authenticated Run UDS callback. Callback authorization rechecks the live Run, Session/Project/BrowserSession/profile/site, non-once parent grants, named credential IDs, expiry/revocation/cancellation and credential LOCAL_UI intersection. Secure-fill has a further effect-boundary check. Cleanup cancels and waits for active callback work.

This limits the **model-visible provider tool surface**, not the native process's OS authority. A compromised provider or another same-UID process can access native auth/config, callback credentials and host resources. Page prompt injection cannot create a callback tool or expand the named binding/grants; it can still steer damaging actions inside the authorized signed-in site. Task framing is not an intent-security boundary.

**Closure supersedes this prerequisite:** actual installed OpenCode request capture confirmed that `--variant none` alone omitted Ark `thinking` (a confirmed restriction defect). `4b18877` supplies and verifies both selected-model `options.thinking.type=disabled` and `variants.none.thinking.type=disabled`. Request serialization is now proved; successful upstream acceptance and zero returned reasoning remain blocked by `InvalidSubscription`, as detailed below.

## Project and migration evidence limits

Project coverage proves ownership, Policy denial/grant scopes, sensitive names, symlink/traversal refusal, conflict checks, artifact ownership/integrity and checkpoint branch/index/tree preservation. Added hard-link coverage proves byte refusal and no retained artifact. These do not freeze inodes against a hostile same-UID writer creating links after Fstat or moving opened directories.

Patch/rollback uses compensated sequential publication, not filesystem-wide atomic visibility or crash atomicity. External processes can observe intermediate state; compare-before-rename/root-swap races are not independently qualified. Checkpoint WIP exclusion does not sanitize earlier Git history.

Schema v6 adds safe empty/zero defaults and excludes empty legacy idempotency keys; it does not rebuild browser/credential tables. Added v1–v5 matrix preserves existing completed Runs, injects failure after v6 DDL, proves ledger/DDL rollback, successfully reopens/upgrades and preserves install identity across current reopen. Backup uses SQLite `VACUUM INTO`, rather than copying only a WAL main file.

Injected transactional failure is **not** power-loss/hard-kill proof. Committed WAL-only snapshot contents under another live writer and active V1 WAL/SHM sidecar immutability were not independently exercised. Newer-schema tests prove logical refusal, not byte-for-byte immutability after SQLite connection pragmas.

## Exercised verification

- Focused failing-before tests ran only in an owned archive of `c3e7ec7`; no production data was opened.
- Integrated focused tests passed for runengine, runtime, projectops, daemon and run-smoke. Process fixes were then corrected for the real Darwin failures above.
- Final core `go build ./... && go vet ./... && go test -race ./... -count=1`: **PASS, 22 packages with tests; 13 without**. Native provider race package also passed independently after the Darwin correction.
- Fresh standalone binary refused a real-browser invocation lacking `-authorize-real-browser` before any browser launch.
- Historical pre-closure launchd-owned Codex read-only/low execution reached durable `completed`, Run `run_c5bcc8a30c2e307346d876881381c333`, ProviderSession `psn_0a41e904fa841185472b9ba4bb49c1e2`, sequence 16. Strict `run-smoke` acceptance **FAILED** because output was `CODEBRIDGE_PHASE3_OK` followed by `OpenViking · 1 source · 1 work memory`; the harness stopped before restart/continuation. The closure below identifies the final-answer instruction and proves fresh strict continuation without footer filtering or a weaker marker assertion.
- Real browser/delegate execution, website credentials, Keychain prompts/approvals, benchmark performance and production acceptance were not exercised.

## Exact pending Keychain request and minimum action

A read-only unified-log inspection confirms **2026-10-12 13:17:02.202 +0800**, `securityd`, **action 24**, PID **14434**, requester:

`/private/tmp/codebridge-phase3-qualified-browser/chrome-mac-arm64/Google Chrome for Testing.app`

Read-only signature inspection of the current requesting bundle reports identifier **com.codebridge.chromium**, Team **HXAV5ALQQG**, CDHash **78d4ddc2acf6d4ccddde95cd8195ed1a5c2251d4**. This inspection did not sign or approve anything.

The event does **not** identify the Keychain item label. Historical Chromium Safe Storage evidence is not proof of this exact pending item. Do not approve a stale PID blindly.

Exact operator request: explicitly authorize one controlled independent acceptance launch; inspect the newly displayed prompt's requester, signature/path and item; only if they match the intended qualified browser, the operator may choose **Allow once** for that process. **Do not choose Always Allow, add trusted apps, edit ACLs, export secrets, change TCC or touch daily Chrome.** If another distinct request appears, stop and classify it rather than blanket-approving it. A one-process allowance does not prove persistent prompt-free production operation.

## Prepared real acceptance and two-arm matched workload

**`59a0a0c`** prepares real P20 smoke plus fresh WITH/ WITHOUT-delegate semantic arms. Both retain the frozen seven partitions **O1/O3/O5/O7/O8/O11b/O11c**, exact fixture dependencies/values, two-site logged-out boundary and independent business POST oracles. O1 has two measurements and must aggregate to one objective. Identity setup is synthetic and excluded, not human-login evidence. O7 must discover and recover the first acknowledged save's nonpersistence; GET navigation cannot forge business completion.

The WITHOUT arm is a **scripted target-cited caller**, not a Main-Agent model. It obtains fresh eligible refs, refuses ambiguity and stops on unknown effects without replay. WITH uses actual native browser_executor Runs. Each invocation reports one arm and `paired_with_without_delegate=false`; pair only two genuinely completed fresh reports. Counts/wall are observable workload measurements, not model parity, TTFT or speed attribution. The historical 115 B15.5 eval calls and 46 A20 browser calls are reference counts only. No performance PASS is emitted.

Final `go test -race ./cmd/run-smoke -count=1`, `go build ./...` and `go vet ./...` passed after adding the direct arm. The fresh binary refused the direct benchmark invocation without explicit authorization, exit 1, before setup/launch. Linux/amd64 non-cgo cross-build also passed for the corrected process adapters; no Linux runtime acceptance is claimed. Oracle and unknown-effect/eligibility regressions ran; no real browser arm ran.

Prepared owned binaries: `/tmp/codebridge-phase3-reviewed.pjxT7l/{run-smoke,agent-shim}`, rebuilt with the `4b18877` correction. Rebuild from this branch if these temporary binaries have been removed. They are not installed services and do not change a signed production identity.

**Do not execute these commands yet.** First restore a valid AgentPlan subscription for the exact selected model/provider, qualify the static browser runtime-permission concern below, and obtain explicit authorization for controlled browser launches. Only then, with the operator ready to inspect the newly displayed prompt, use:

```sh
SMOKE=/tmp/codebridge-phase3-reviewed.pjxT7l/run-smoke
SHIM=/tmp/codebridge-phase3-reviewed.pjxT7l/agent-shim
BROWSER='/private/tmp/codebridge-phase3-qualified-browser/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing'
COMMON=(-launchd -provider opencode -binary /Users/tangxingpeng/.opencode/bin/opencode
  -model ark/deepseek-v4-1-flash -thinking off -timeout-seconds 120
  -browser-binary "$BROWSER" -browser-shim "$SHIM" -authorize-real-browser)

# Actual P20 smoke, independent POST completion oracle.
"$SMOKE" "${COMMON[@]}"

# Same seven-objective protocol, fresh native delegate arm.
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark

# Same protocol, fresh scripted caller WITHOUT delegate.
"$SMOKE" "${COMMON[@]}" -browser-matched-benchmark -browser-baseline
```

Each independent launch may need its own one-process human allowance. Stop on any unexpected requester, item, prompt or refusal. The flag records operator intent; it cannot approve a macOS prompt. Production Keychain/TCC/Local Network gates remain separate.

Before crediting full P20: verify configured model identity, six-tool boundary and Run authorization; run real Chromium smoke and all seven objectives with independent oracles and zero wrong-target effects; independently inspect output confidentiality, preserving failures and setup exclusions. Compare same-task time, success, decision rounds and repeated operations before selecting defaults. Reasoning presence/usage is not a failure criterion. A scripted WITHOUT arm does not supply Main-Agent model-parity/latency evidence.

## Closure review of `7b6c99a`

### Codex final answer, not metadata

Native Codex `0.162.0-alpha.17.2`, configured `gpt-6.1-sol` / `openai`, recorded the contaminated original answer in **both** `response_item.payload` (`message`, `assistant`, `phase=final_answer`, `content[].text`) and `event_msg.payload` (`task_complete`, `last_agent_message`). Original native conversation: `01a12f33-2dad-7f31-8ef5-a6e5c4fac8be`. Removing a suffix in CodeBridge would hide real provider output, not discard metadata; no parser or strict output assertion was changed.

Installed OpenViking plugin `0.11.8`, under `~/.codex/plugins/cache/openviking/openviking-memory/0.11.8`, explains the output: `scripts/usage/display.mjs:18` instructs the final answer to append the usage report; line 13 skips that instruction when usage is disabled. `scripts/usage/settings.mjs:11–12` recognizes `off`; `README.md:569` documents the per-invocation `OPENVIKING_USAGE_VIEW` override. Acceptance uses only `OPENVIKING_USAGE_VIEW=off` before executing the exact installed Codex binary; existing credentials, endpoint, recall and tool configuration are preserved. No global provider configuration or captured answer bytes were modified.

Independent native capture conversation `01a12f53-838e-7830-8928-e82fe79e5811` produced exact `CODEBRIDGE_PHASE3_OK`, then exact `CODEBRIDGE_PHASE3_RESUMED` on the same native identity, both exit 0. Live message, durable final-answer text and task-complete text agreed. Each successful capture turn reported four native reconnect/request-timeout events before success; this is not latency or retry-free evidence. A plugin-enabled=false trial failed to suppress recall/skills and timed out; it is not the accepted isolation method.

### Fresh ordinary provider acceptance

These are **real** launchd-owned `run-smoke -restart-between-runs` executions from an owned exact `7b6c99a` archive. Each first Run and NEW continuation Run completed with output exactly `CODEBRIDGE_PHASE3_OK`; same ProviderSession, separate Run IDs, Policy grants and durable journal/reopen were checked. `4b18877` changes only browser-executor preparation/effective verification, so these ordinary paths remain unchanged. Historical runs above are not substituted for these results.

| Provider / actual selection | First Run → continuation | Same ProviderSession | Cursors | PID / PPID | Wall |
|---|---|---|---|---|---|
| OMP, native configured model; host-full / off | `run_fe7ce07102a500e61cf5bc43a21c655c` → `run_f9b3f809bde8d06ec412da34961fc66d` | `psn_4a73f31bf453c322d1a80f20a4115a96` | 58 → 111 | 39796 / 1 | 53.39 s |
| Codex, native configured model; read-only / low; usage instruction disabled | `run_360237ad9480aeee40ac697b0e8a11b0` → `run_d83ccfe2b69ae39c504d2741080a1d29` | `psn_42189ea746173f0a7eacb9b144ed131f` | 19 → 35 | 48487 / 1 | 62.76 s |
| OpenCode; `ark-coding-plan/deepseek-v4-flash`; host-full / off | `run_02c2c75e6c8d94ca751f79afb21a933c` → `run_714fec0429eb251af84fc4faf113564f` | `psn_9a99b56a62cee7d56e0d725bc26fce58` | 13 → 24 | 39797 / 1 | 21.67 s |

The ordinary OpenCode provider/model differs from P20's `ark/deepseek-v4-1-flash`; its PASS cannot close that model's subscription or thinking gate. These are clean restarts **between completed Runs**, not live process reattachment or hard-kill production recovery.

Reproduce strict Codex acceptance with the retained `codex-strict-output` wrapper (exports only `OPENVIKING_USAGE_VIEW=off`, then `exec`s the installed Codex with unchanged arguments). This sets the variable inside the launchd-owned invocation; arbitrary parent environment variables are not forwarded. The wrapper does not filter output:

```sh
/tmp/codebridge-phase3-reviewed.pjxT7l/run-smoke \
  -launchd -restart-between-runs -provider codex \
  -binary /tmp/codebridge-phase3-reviewed.pjxT7l/codex-strict-output \
  -autonomy read-only -thinking low -timeout-seconds 120
```

### Confirmed thinking restriction defect — Medium

Installed OpenCode `1.18.32`, binary SHA256 `a3c45d4e1d6620b436851f1ef6b25c71befcf06a382e279a1eb1c2196424395e`, selects `@ai-sdk/openai-compatible` for the operator's `ark/deepseek-v4-1-flash`. Embedded native source offsets 67452475/67453297 explain why no Ark disabled variant is generated; offset 65876339 merges model options into small/title calls but omits the selected variant there; offset 64342657 serializes extra compatible provider options. These observations were challenged with actual requests, not inferred from a config name.

A transparent loopback POST capture forwarded real native CLI requests to `https://ark.cn-beijing.volces.com/api/plan/v3/chat/completions`, with upstream TLS verification enabled. Credentials stayed in memory; private raw captures/configs were removed. No browser or Keychain test ran.

| Native configuration | Small/title request | Main task request | Actual upstream outcome |
|---|---|---|---|
| Existing `--variant none` only | `thinking` absent; `reasoning_effort=low` | `thinking` absent | Both HTTP 400 `InvalidSubscription` |
| Explicit disabled `none` variant only | `thinking` absent; `reasoning_effort=low` | `thinking.type=disabled` | Both HTTP 400 `InvalidSubscription` |
| Selected model options plus disabled `none` variant | `thinking.type=disabled`; `reasoning_effort=low` | `thinking.type=disabled` | Both HTTP 400 `InvalidSubscription` |

`4b18877` reconstructs both fields for the exact selected model and refuses effective native configurations missing either restriction or enabling thinking. It retains unrelated options/variant fields and leaves ordinary provider paths/default model selection unchanged. `TestBrowserDelegateRefusesEffectiveThinkingWidening` failed all three unsafe cases against isolated `7b6c99a` and passes after the correction; existing effective CLI mutation coverage now also refuses absent/enabled model thinking and enabled task-variant thinking. Real installed `prepareBrowser` config/model preflight passed through the changed adapter (3.04 s); that probe does not execute its command or call a model/browser.

**Still BLOCKED:** actual upstream acceptance of disabled thinking, response model identity and absence of reasoning output/tokens. All native capture attempts exited 1 with `APIError`: this exact account has no valid AgentPlan subscription, or it has expired. Restore entitlement for the exact selected provider/model; do not silently substitute the separately working ordinary provider, endpoint, key or model. A serialized disabled field plus HTTP 400 is not successful thinking-off acceptance.

### Static P20 browser qualification and minimum operator action

The temporary bundle passes `codesign --verify --deep --strict` and the exact requirement `identifier "com.codebridge.chromium" and anchor apple generic and certificate leaf[subject.OU] = "HXAV5ALQQG"`. Main executable SHA256 is `d82b6972fd0cd81c9e916e6cc15a2018ae11c07147cb70675d94e9b708d399a5`. Its signing identifier differs from the retained vendor plist identifier `com.google.chrome.for.testing`; display name is `Google Chrome for Testing`, version `154.0.8037.92`. This is an Apple Development temporary qualification, not a production Developer ID release proof. Bundle/temp-parent mode 0755 and owner UID 501 prevent other users writing it, not same-UID mutation.

**[INFERENCE] Runtime-permission risk; not a reproduced browser failure:** Security.framework static inspection reports `signature_flags=65536` (hardened runtime) for both temporary main executable and renderer, with no entitlements: `allow-jit`, `allow-unsigned-executable-memory` and `disable-library-validation` are all absent. The exact pinned vendor renderer, extracted via verified HTTPS range responses from the 154.0.8037.92 mac-arm64 archive with ZIP CRC validation, instead has `flags=0x20002` (ad-hoc/linker-signed, not hardened runtime). No whole-archive checksum equivalence is claimed. Re-signing therefore changed runtime policy; signature validity alone is not execution qualification. [Apple's allow-jit documentation](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.security.cs.allow-jit) describes JIT restrictions and possible fallback/crash without the entitlement. Do not re-sign, widen entitlements or launch to resolve this without explicit authorization; do not claim an observed crash.

A metadata-only Keychain lookup, with interaction disabled and **without** requesting secret data or reading/changing ACLs, found generic-password service/label `Chromium Safe Storage`, account `Chromium`; the default Keychain was unlocked. This proves item presence, **not** this browser's read permission or the historical action-24 event's item binding. No prompt was approved.

Minimum safe handoff:

1. Restore the exact Ark subscription and resolve browser qualification through an explicitly authorized controlled evaluation; the current artifact was not launched. Do not treat Keychain as the only remaining gate.
2. Explicitly authorize a fresh controlled invocation, not permanent Keychain trust or production service changes. Static signature/path/hash must still match at execution time. The operator must be ready: the browser request and MCP probe timeouts are **30 seconds**; a timed-out/killed requesting process is not successful acceptance.
3. Inspect the **new** prompt's live requester/path/identity and item. The expected item is `Chromium Safe Storage`, but its association must be checked on that prompt, not assumed from the log. Only a matching intended request may receive **Allow once**. Never Always Allow, add trusted applications, change ACL/TCC, export secrets or use a daily browser profile. A distinct XARA/team-validation or other item request requires separate classification/authorization, not blanket permission.
4. Each fresh smoke/benchmark process may request access again. A one-process allowance is neither repeatable prompt-free production operation nor authorization of subsequent prompts. Preserve login-Keychain behavior, synthetic credentials and the same qualified artifact; no mock-OSCrypt, permission bypass or signing seams.

The prepared binary was exercised without `-authorize-real-browser` using the real configured path and direct benchmark flags: exit 1, `real browser execution requires explicit -authorize-real-browser; no browser has been launched`. No setup/browser/model launch was performed by that refusal.

### Final closure verification

`go test ./... && go test -race ./... && go vet ./... && go build ./...`: **PASS**, 22 packages with tests, 13 without, wall 164.69 s; unchanged packages include cached results. Existing security behavior regressions remain enabled. Fresh prepared binaries built successfully after the correction. Throwaway native preflight tests, captures and static-inspection scaffolds are removed; prepared acceptance binaries are intentionally retained. No production/App/Tunnel/ACL/TCC change, browser launch, push or deployment was performed. Phase 1.6 remains FROZEN; Phase 2 remains independently BLOCKED.

## Commit inventory

- Reviewed input: `c3e7ec7` based on `b027515d`; historical implementation commits above remain unchanged.
- `abdfb70`: ten confirmed Run/provider/process/Project/migration/import fixes and focused behavior regressions.
- `59a0a0c`: explicit operator gate, real P20 smoke preparation and fresh two-arm seven-objective workload, with behavior/oracle regressions.
- `7b6c99a`: closure review baseline; fresh ordinary-provider Runs and exact native request/signature evidence recorded above.
- `4b18877`: browser-only explicit Ark thinking-disabled model/variant configuration and fail-closed effective-policy behavior regressions.
- Independent review documentation records current evidence/limits and narrows original acceptance claims; no shared frozen architecture/roadmap or Phase 2 file changes.
