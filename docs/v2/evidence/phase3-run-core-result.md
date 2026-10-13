# Phase 3 Run Core implementation and acceptance evidence

2026-10-13. **Run Core implemented; ten independently reproduced defects corrected in `abdfb70`; ordinary OMP/Codex/OpenCode Run/continuation PASS is retained. P20 remains BLOCKED after two actual attended starts from `dbe9d78`: Renderer CodeRange failure, including failure of an initial JIT correction applied to the wrong Renderer variant. The failing PID's UUID identifies Aperitif Renderer, still missing allow-jit. Both variants were then minimally signature-qualified under explicit operator authorization, but the operator chose stop before further runtime verification.** Old PID 84631 had received user Allow before timeout, correcting earlier missing-approval attribution. The current requests received Allow after their processes stopped. No real browser task/ProviderSession, physical safety or seven-objective performance PASS is claimed. Prior native controlled-engine/exact-six PASS remains separate. Normal reasoning is allowed; no fastest-default selection, production/global changes, frozen/Phase 2 mutations, push or deployment. See [attended evidence](phase3-p20-keychain-attended-diagnosis.json) and [current P20 report](phase3-p20-omp-acceptance.md).

## Isolation, baseline and ownership

- Shared baseline: `b027515d3700d9d55af4f8495423e6f85a65da86`.
- Owned branch/worktree: `phase-3-run-core`, `/Users/tangxingpeng/IdeaProjects/me/codebridge-phase-3`.
- Original Phase 2 worktree remained on `phase-2-widget-media-entry-gate`; it advanced independently to `db3fa66e84f0a92102d2d25066b2cd645e8893ca` during this work.
- No production App, daemon, Tunnel, network configuration or Widget was deployed, restarted or changed. Acceptance used owned temporary data/Projects/sockets/binaries/processes. Temporary launchd jobs had unique labels and no KeepAlive; their processes had PPID 1 without changing TCC.
- Protected original `desktop/macos/Building/build-app.sh` and `AppIcon.icns` were not touched. No push.
- Shared roadmap/architecture documents were intentionally unchanged; this branch owns these Phase 3 design/evidence documents. One narrow frozen browser implementation correction is separately committed, not a P26 redesign.

## Reuse versus new implementation

| Area | Reused/adapted | New V2 implementation |
|---|---|---|
| Native providers | V1 `agentops` OMP/Codex/OpenCode native history and live JSONL normalization adapters | Frozen `agentport`, truthful CLI launch/autonomy mapping, native-output binding, process identity/group handling, cancellation and bounded output |
| Run lifecycle | V1 queued/running/terminal semantics, concurrency/deadline/cancellation behavior | `runengine.Manager`, durable admission/idempotency/continuation, verified-identity D10 disposal and fail-closed persistence handling |
| State and events | Existing V2 Project/Session/Run/ProviderSession, FULL-synchronous SQLite WAL, transactional journal and active-native-owner index | Forward backed-up schema v6, bounded Run fields/results/local record retention and V1 import ledger; no second runtime database/journal |
| Authority | Existing caller classes, Policy/grants/approvals, Session/Project ownership and TCC guard | Exact autonomy-scoped `agent.start`, actual Run-bound grant matching, UI replay capability, authorized agent and Project MCP surfaces |
| Project operations | V1 file/patch/checkpoint semantics and sensitive-path requirements | Descriptor-walked no-symlink/single-link Project implementation, conflict-aware compensated patch/rollback publication, isolated-index checkpoint and authorized artifact metadata |
| Browser | Frozen P21–P27 broker/Policy/profile/output/credential operations | ModelPolicy role binding, bounded delegate brief, native effective-config verification, exclusive Run lease and six-tool attenuated callback; no decision model in daemon |

The V1 RunManager database, permission globals and raw journal were **not** imported into ordinary V2 execution. An explicit read-only V1 import preserves selected workspace Run/event identity, interrupts unfinished historical Runs, redacts/bounds historical output and never imports permissions, raw content or live process ownership.

## Decisions and repository authority

See [implementation design](phase3-run-core-design.md), [provider contracts §5](../provider-contracts.md), [architecture](../architecture.md), [Chinese architecture](../architecture.zh-CN.md), [migration](../migration.md), and [roadmap Phase 3](../roadmap.md).

- Current architecture §5.9 and the roadmap freeze take precedence over stale DRAFT banners/§19.3. P21–P27 contract semantics remain frozen.
- Session is working context; Run is one terminal execution; native ProviderSession binds from real output. Continuation creates a new Run and reserves queued/running native ownership atomically.
- D10: all three current CLI providers advertise `Reattach=false`. Recovery disposes only a verified PID/start-time/isolated-group identity before releasing native ownership. Reused/mismatched identities are not signalled. A failed disposal does not fabricate a terminal result.
- Ordinary OMP and OpenCode are host-full. Codex reports its native read-only/workspace-write/host-full modes. No unsupported native approval routing or universal sandbox is claimed.
- P20 uses provider-side restriction, **not an OS sandbox**. Selected OMP uses an inspected native SDK exact-six registry; retained OpenCode uses isolated deny-all effective configuration. Only `browser_observe`, `browser_act`, `browser_navigate`, `browser_status`, `browser_stop`, `browser_auth_required` are available through the delegate interface; no shell, Project files, Computer, approvals, credential enumeration, unrelated MCP, memory, skills/plugins or Main-Agent history. Native dispatch negatives are distinguished from real browser evidence in the OMP report.
- ModelPolicy controls exact OMP local-model/thinking selection; role disabled without the absolute shim. Native policy and raw gateway-facing response identity remain checked, with no silent fallback. Reasoning is allowed and kept out of public Run output through the existing projection, not hidden to fabricate zero-reasoning success. Real `local/deepseek-v4-flash` controlled-engine completion is recorded; model/effort performance selection awaits comparable browser runs.

## Working vertical slices

1. Signed, live App-only `runtime.command` Project registration, Session creation and explicit V1 import; no shell execution or Policy bypass.
2. MCP `agent_start` → real native process/live ProviderSession → durable progress → UI-only `events_wait` cursor replay → bounded/redacted `agent_result`.
3. Detached lifetime, bounded scheduling, cancellation/deadlines, terminal durability, continued native conversations and D10 recovery.
4. Project-authorized read/write/patch/rollback/checkpoint with artifacts, sensitive-path/output protection and exact grant preflight/consumption.
5. Browser executor Run admission → isolated native tool policy → live attenuated callback → cancellation/revocation/expiry cleanup before terminal acknowledgment. Controlled lifecycle acceptance consumes the delegate-visible IDs to perform an actual callback; it is not model/browser benchmark evidence.

## Actual provider executions
The table below is historical implementation acceptance. Fresh closure executions on `7b6c99a` and the browser-only correction `4b18877` are distinguished in the independent review; its closure table supersedes historical evidence for current ordinary-provider regression. Codex reproduction must disable the native OpenViking usage instruction per invocation before generation, not strip final-answer bytes; the review records the proven wrapper for launchd execution.


`cmd/run-smoke` exercised real MCP Policy requests and local operator approval tokens, journal/UI replay, results, shutdown/reopen of the same isolated database, and NEW-Run continuation on the SAME live-discovered ProviderSession. Both Runs below completed with output `CODEBRIDGE_PHASE3_OK`; no fixtures/mocks substituted for these providers.

| Provider / actual selection | First Run → continuation Run | Same ProviderSession | Journal cursors | Acceptance PID / PPID |
|---|---|---|---|---|
| OMP, native configured model, host-full / off | `run_861b1b633397bff1896bac7997271939` → `run_b0ce8c50ebc4e4037646935f140ddaf4` | `psn_f980aa7f6ffa83265e53bb2d0d19c89f` | 57 → 110 | 72910 / 1 |
| Codex `0.162.0-alpha.17.2`, native configured model, read-only / low | `run_600407b9190f4ec6fc35951f107c986b` → `run_680c439786ec91cdd91087d4424b36c0` | `psn_587b1b3446d4ab00838caaedbb16cd37` | 19 → 35 | 63168 / 1 |
| OpenCode, `ark-coding-plan/deepseek-v4-flash`, host-full / off | `run_976b75e64ac2b6fda1b94ac2573bc6e9` → `run_03611a2704a0f7aff32a186b760436e8` | `psn_ec54408d214d12cf6bff239edb4bbf39` | 13 → 24 | 62796 / 1 |

These prove **clean isolated daemon restart between completed Runs**, not active-process reattachment. OMP's last execution followed the Run-bound-grant correction. Hard-killed native-provider/production-daemon recovery is not claimed; recovery tests separately exercise controlled real process identities and orphan groups.

Reproduction commands (build an owned binary first):

```sh
go build -o /tmp/codebridge-phase3-run-smoke ./cmd/run-smoke
/tmp/codebridge-phase3-run-smoke -launchd -restart-between-runs -provider omp
# Use the per-invocation native usage-instruction wrapper documented in the review;
# launchd forwarding does not preserve arbitrary caller environment variables.
/tmp/codebridge-phase3-run-smoke -launchd -restart-between-runs -provider codex \
  -binary /tmp/codebridge-phase3-reviewed.pjxT7l/codex-strict-output \
  -autonomy read-only -thinking low
/tmp/codebridge-phase3-run-smoke -launchd -restart-between-runs -provider opencode \
  -binary /Users/tangxingpeng/.opencode/bin/opencode \
  -model ark-coding-plan/deepseek-v4-flash
```

Native provider homes supply their existing credentials; daemon tunnel secrets are stripped after every override, including Health subprocesses. No real-account browser credential was accessed by these Runs.

## Checks and defects corrected

Final exercised command:

```sh
go build ./... && go vet ./... && go test -race ./...
```

**PASS: 21 packages, 14 with no tests.** Final wall 116.58 s; unchanged packages include Go test cache results, daemon ran 102.653 s. Earlier full build/vet/race passes also exercised runtime, provider, Project and daemon changes. No Swift/App build was run.

Coverage includes concurrent native continuation ownership, native binding collision/output withholding, disconnect-independent lifetime, queued/running duplicate cancellation, deadlines, shutdown, journal transaction rollback, bounded/private output and replay, once-grant races and Run binding, recovery before native-owner release, real process identity mismatch, PID reuse, sensitive aliases, symlink/traversal rejection, patch/rollback conflicts and artifact ownership, checkpoints preserving branch/index/tree and refusing hooks/filters/inherited Git index, cross-page secret redaction, delegate scope/tool denial, revocation/expiry/cancellation and callback cleanup.

Observed failures were corrected rather than hidden:

- **Darwin exited-process inspection:** real provider terminalization was withheld because zero-length `SysctlKinfoProc` returns EIO. A real Start/Wait/absence regression failed before and passed after the non-signalling ESRCH confirmation fix; live/reused errors remain fail-closed.
- **OpenCode ambient lifecycle:** actual marker output did not imply process completion; the plugin-loaded CLI timed out. A wrapper changing only `--pure` completed and continued correctly; the permanent adapter uses that mode. Wrapper removed.
- **Rejected native binding output:** regression now proves foreign conversation output is withheld even when provider completion/cancellation races finalization.
- **Sensitive custom path aliases:** patterns and candidate paths are conservatively case-folded; matching consumer-visible reads are refused.
- **Import workspace replay identity:** source identity now includes selected canonical workspace, avoiding false no-op imports into the same Project.
- **Run-bound Policy grants:** failing-before regression showed the wrong Run could consume a grant. Admission, cancellation and Project preflight/consumption now match the actual owned Run; mismatches leave once grants unspent.
- **Native OpenCode config introspection:** actual 73,371-byte native JSON was truncated to 65,536 bytes through a pipe. Private bounded temporary capture fixes this without logging config/secrets. Native empty `options: {}` is inert; nonempty/unknown overrides remain rejected. Throwaway actual native preflight passed with explicit `ark/deepseek-v4-1-flash`, then was removed.
- **Qualified signature invocation:** restored coherent nested signing passed deep strict verification, but the Go path failed because `-R` lacked `=` and referenced an intermediate certificate instead of leaf Team OU. Real opt-in signature regression failed before and passed after; wrong Team and wrong identifier remain rejected. Separate correction commit preserves the frozen authority contract.
- Obsolete incidental Phase 0/default metadata assertions were deleted, not re-pinned. Initial importer output-bound mismatch and context/compile errors were fixed; final checks above pass.

## P20 actual acceptance and benchmark boundary

The old A20 temporary bundle and managed browser bundle were absent. Rather than treating that as an unreachable dependency, the exact vendor archive was retrieved into an independent `/tmp` path:

- Chrome for Testing **154.0.8037.92**, official archive MD5 `beae284e543c4538792c68f39a02d1ef`.
- All 26 nested code items plus outer app coherently signed using the existing Apple Development identity, Team `HXAV5ALQQG`, identifier `com.codebridge.chromium`.
- Real deep strict verification and exact DR checks pass; negative identity tests pass. Daily Chrome was neither selected nor mounted.

The installed OpenCode actual source/effective configuration/model probes pass for operator binding `ark/deepseek-v4-1-flash`. The documented `ark-coding-plan/deepseek-v4.1-flash` alias was not in its actual list; no substitution occurs.

`cmd/run-smoke -browser-binary … -browser-shim …` supplies an owned HTTP fixture, exact real Policy approvals, a real native delegate Run, and an independent POST oracle. The actual isolated attempt reached `browser_start` but timed out awaiting headers. Unified logs at **2026-10-12 13:17:02.202 +0800** record `securityd` displaying a Keychain prompt (action 24) for the exact temporary bundle, PID 14434. No prompt approval, ACL mutation, mock OSCrypt, signature/TCC guard seam, certificate bypass or fake browser was used. The owned acceptance/browser/helper PIDs 14432/14434/14510/14514 were absent after cleanup.

**No real Chromium P20 task completion or performance improvement is claimed.** The earlier attempt predates P0 authorization; that authorization is now valid and the shared Mac window is released while Phase 2 TURN waits for PVE network. One newly authorized actual attempt from `3e2d93e` launched the dedicated signed Chromium PID 84631 and produced a correlated action-24 Keychain prompt, but the log omitted its item and the user selected “请求不匹配或无法确认”. `browser_start` timed out, exit 1 / 36.28 s; observe/act/agent_start and benchmark were not reached. Only the user may Allow once for a fresh confirmed requester/item while live; do not approve the expired request, modify ACL/TCC or use Always Allow. Earlier metadata is not live-item attestation. Normal reasoning is allowed; prior native controlled-engine Run PASS is not Chromium proof. Cleanup and fresh controlled native negative PASS are recorded in the [live evidence](phase3-p20-p0-live-attempt.json).

The [corrected B15.5 audit](../reviews/2026-10-05-b155-omp-session-latency-audit.md) records 700 whole-session turns, 219 browser-workstream eval calls and 115 calls in the seven matched partitions; the withdrawn 653-call/2.4-hour claim is not reused. [Final A20](phase1.6-p21-boundary-final-result.md) proves 7/7 objectives, 46 semantic/browser calls, zero editable exposures and wrong-target effects. A20 is a caller bridge, not this delegate Run. Comparing a new trivial smoke or config probe to those objectives would fabricate a benchmark.

## D7 evaluation and remaining dependency priority

Actual installed Codex app-server initialize/initialized over stdio completed and exited 0 using a temporary `CODEX_HOME`; no task or production config/auth was loaded. Its generated schema includes command/file/additional-permission approval requests, session caches and persistent execution/network amendments; file `grantRoot` is explicitly unstable. A full Policy translation needs exact item/path correlation, pending-approval cancellation and no implicit native widening. Current `ApprovalRouting=false` is intentional; no approval round trip is claimed. The exported schema and temporary server home were removed.

1. **Runtime qualification/execution gate:** P0 consent remains valid and Mac resources are available; PVE recovery is not a Phase 3 prerequisite. Repeated Keychain approval alone does not address the captured V8 failure. Actual Aperitif Renderer lacked JIT authority; the first signature fix only covered ordinary Renderer. Minimal same-Team correction for both variants passed static signature checks, not runtime acceptance. The operator explicitly stopped further execution. A future reopened attempt must rebuild the disposable qualified copy, capture actual live helper path/UUID, and require any manual Allow to match the current live requester/item. Real task/safety/seven-objective measurement and successful timely prompt closure remain unproved. Native identity/tool/grant/reasoning policies stay intact; production prompt-free Keychain and P26 are separate. No gateway/key/TCC/ACL or production change is authorized by this finding.
2. **Phase 2/UI ownership:** consume Session-scoped `events_wait` and terminal events for Widget long-poll/follow-up and local notifications. The backend exists; no Phase 2 client/service acceptance was performed here.
3. **Local UI owner:** native Conversation/Activity/Artifacts/Computer/Raw views are outside this initial Run Core boundary. App-only setup/read contracts are available; no large UI expansion was performed.
4. **Provider integration:** implement Codex app-server approval mapping only after its authority semantics are proved. Native process reattachment remains false unless a provider offers and tests a real mechanism.
5. **Later scope:** Phase 4 Run tree/orchestration, cloud/fleet, token/cost budgets and OS-level universal subprocess isolation remain outside this assignment's initial implementation boundary.

No browser benchmark substitution, automatic human login, daemon decision model or Phase 4 scheduler was introduced to evade these gates.

## Commits and file ownership

| Commit | Scope |
|---|---|
| `329c82c` | Narrow `internal/daemon/browseridentity.go` correction and real opt-in identity regression |
| `f0a2ccc` | `internal/{agentport,agentprovider,runengine,runtime}` and `schema/store/v6`; 33 files |
| `f2d5277` | `cmd/{codebridged,run-smoke}`, authorized daemon surfaces and attenuation hooks, `internal/projectops`, Host IPC runtime setup contract; 42 files |

Full changed-path inventory is the committed Git manifest for those commits; Phase 3-specific design/evidence documents are a separate documentation commit. No shared roadmap or architecture edits. Phase 2 changes through `db3fa66` were confined to its evidence/roadmaps and `tools/widget-peer-spike`; no overlapping implementation paths were observed. Integration must include runtime backend before daemon composition, apply the isolated identity correction, migrate via the backed-up v6 path, and coordinate any real App/Widget/shared-service deployment with the operator. No push or production integration was performed.
