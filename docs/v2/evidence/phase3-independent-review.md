# Phase 3 independent implementation and security review

2026-10-12. Reviewed branch `phase-3-run-core`, commit `c3e7ec7aa2dbf0e7f8b6c5ec3059aa81044d7268`, against `b027515d3700d9d55af4f8495423e6f85a65da86`. Reviewed actual commits `329c82c`, `f0a2ccc`, `f2d5277`, `c3e7ec7`, implementation, frozen provider/architecture contracts, Phase 3 design/result, and corresponding tests. Corrections: **`abdfb70`**.

## Verdict and boundaries

The reviewed commit was not acceptance-complete: ten implementation defects reproduced in an isolated archive of `c3e7ec7`. Focused fixes and regressions now pass. P20 real execution and performance remain **BLOCKED**, not failed or proven. Phase 1.6 remains **FROZEN**; Phase 2 remains independently **BLOCKED** until its own gates pass. No production daemon, Tunnel, Keychain ACL, TCC permission, signed App identity or Phase 2 worktree was changed. No push or deployment.

Provider restrictions, descriptor checks and process groups are not OS isolation. No new sandbox, native approval router, process reattachment or orchestration architecture was introduced.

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

**Unproved prerequisite, not a confirmed defect:** `--variant none` and effective `agent.variant=none` do not by themselves prove a thinking-disabled Ark request. The selected local `ark/deepseek-v4-1-flash` definition reports reasoning support without explicit variants/options. Installed OpenCode is `1.18.32`; exact native request-transform evidence was unavailable in the local source inspected. Before crediting P20, establish the selected model's generated variant/request semantics without logging credentials or assuming an SDK is the installed native implementation.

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
- Actual launchd-owned Codex read-only/low execution reached durable `completed`, Run `run_c5bcc8a30c2e307346d876881381c333`, ProviderSession `psn_0a41e904fa841185472b9ba4bb49c1e2`, sequence 16. Strict `run-smoke` acceptance **FAILED** because output was `CODEBRIDGE_PHASE3_OK` followed by `OpenViking · 1 source · 1 work memory`; the harness stopped before restart/continuation. No footer filtering or weaker marker assertion was added. Historical c3e7ec7 provider results are not fresh reviewed-commit continuation evidence.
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

Prepared owned binaries: `/tmp/codebridge-phase3-reviewed.pjxT7l/{run-smoke,agent-shim}`. Rebuild from this branch if these temporary binaries have been removed. They are not installed services and do not change a signed production identity.

**Only after explicit authorization and exact prompt inspection**, the operator can run:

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

Before crediting P20: prove actual thinking-disabled native request semantics; run the real smoke and both objective arms; require all seven objectives and zero wrong-target effects; independently inspect output confidentiality instead of inferring it from completion; preserve failed/incomplete measurements and setup exclusions. Full Main-Agent model-parity/latency comparison is not supplied by a scripted WITHOUT arm and remains unproved.

## Commit inventory

- Reviewed input: `c3e7ec7` based on `b027515d`; historical implementation commits above remain unchanged.
- `abdfb70`: ten confirmed Run/provider/process/Project/migration/import fixes and focused behavior regressions.
- `59a0a0c`: explicit operator gate, real P20 smoke preparation and fresh two-arm seven-objective workload, with behavior/oracle regressions.
- Independent review documentation records current evidence/limits and narrows original acceptance claims; no shared frozen architecture/roadmap or Phase 2 file changes.
