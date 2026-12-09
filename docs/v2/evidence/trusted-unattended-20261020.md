# Trusted unattended execution — local verification evidence (2026-10-20)

Status: **deployed as `unattended-20261025-632435e` on 2026-10-25**, based on
branch `feat/trusted-unattended-20261020`, HEAD `632435e` plus uncommitted integration changes.

## Commits

| Commit | Scope |
| --- | --- |
| `a0a7710` | runtime policy, schema 11, principal-bound Sessions, transactional authority |
| `1e67648` | daemon enforcement across Agent/Browser/Computer/Files/Shell, approval principal binding, Full Development Access removal |
| `c0e6694` | macOS Trusted Execution window, bilingual strings, dead UI removal |
| `916f49b` | architecture §13.3, operator runbook, plugin 2.2.0 and skills |

## Executed checks

| Check | Result |
| --- | --- |
| `go build ./...` / `go vet ./...` | PASS |
| `go test ./...` | PASS (all packages) |
| `go test ./internal/daemon -run TrustedExecution` | PASS |
| `swift build --package-path desktop/macos` | PASS |
| `swift test --package-path desktop/macos` | PASS (75 tests) |
| `node --test internal/daemon/approvalwidget.test.cjs` | PASS (13 tests) |
| `deploy/agent-plugin/scripts/verify-plugin.sh` | 14 manifest/skill checks PASS; live MCP check SKIPPED (no admin password) |

## What the tests prove

- Policy replacement/revocation is atomic, persists across store reopen, and a
  daemon restart preserves the policy, Files and Shell grants. A new Session
  after restart is admitted without a human decision; an unlisted Project is not.
- Agent admission enforces Project, provider, model, autonomy and timeout, and
  `authorizeAgent` returns no approval request for a matching policy. An explicit
  deny rule still wins.
- Browser admission accepts a listed canonical site for an ephemeral profile and
  refuses an unlisted site or a named profile when the policy allows only
  ephemeral. The start gate returns allow without creating an approval.
- Computer observation cannot be granted by policy alone: applying a policy with
  `computer_observe` and no Native Computer grant fails with
  `native_computer_grant_required`, and a policy without Computer bits reports
  configured-but-not-allowed.
- Project Shell runs the real `/bin/bash` under `sandbox-exec`: writing and
  reading inside the Project root succeeds; reading an outside file, a symlinked
  cwd outside the roots, and a network request all fail. The process group is
  reaped on timeout and revocation.
- Remote approval tokens are principal-bound; a cross-principal attempt returns
  `approval_principal_mismatch`, consumes the token, and leaves the approval
  pending. Replay, expiry and scope widening keep their existing coverage.
- Interactive save carries no Project, file, Shell, Agent, Browser or Computer
  scope; Trusted save requires a Project and file access; Restricted disables
  Shell and Computer input (AppKit window test).

## Not proven here

- Real ChatGPT/Tunnel discovery, host widget rendering and a remote human
  decision. These need the deployed daemon and a connector-mounted session.
- A real model-driven Agent run that edits code, builds, tests and returns a
  result. The automated provider is a test double; admission and cleanup are
  proven, model behavior is not.
- macOS TCC-gated Computer observation/input on a real display.
- Production migration of a live schema-10 store. The migration and restore
  rehearsal pattern is unchanged; this branch adds schema 11 only.

## Deployment impact and rollback

- A deployed daemon migrates `runtime.db` to schema 11. Migration is forward-only
  and creates no authority: pre-existing full-user grants keep their documented
  scope; pre-existing Sessions have no principal and no trusted authority.
- Rollback requires revoking in the App first, then restoring a store backup or
  forward-fixing; a downgraded binary cannot read schema 11.
- Superseded by the controlled release below; the earlier checks remain historical evidence.

## Controlled integrated release — 2026-10-25

The user's final unattended-operation request explicitly authorized one production upgrade
after automated checks and removed manual ChatGPT/two-Mac acceptance as a release gate.

- Production App and daemon: `unattended-20261025-632435e`; schema **11**;
  observed daemon PID **95233**, healthy Computer reporting, no fault latch.
- Existing `com.codebridge.app` / `com.codebridge.daemon`, Team `HXAV5ALQQG`,
  and Apple Development signing identity retained. All three App Computer TCC
  permissions stayed granted; the daemon's Computer TCC guard stayed safe.
- Original LaunchAgent and Tunnel/ICE/API configuration bytes unchanged.
  Tunnel health returned `live=true, ready=true`; zero supervisor restarts.
- Original Files, Shell and Desktop grants preserved by exact comparison of
  every pre-migration column. Historical Sessions retained their empty principal;
  new Sessions bind the authenticated principal. No authority was created.
- Native production MCP smoke: ping, health, display enumeration, Files read,
  Shell `printf`, two read-only ScreenCaptureKit observations, immediate durable
  active status, unique frame IDs, one bounded ImageContent and no structured
  shadow. Smoke ComputerSessions were closed and parent Sessions archived.
  No pixels were saved and no mouse/keyboard events were posted.
- Real ChatGPT model recognition, live WebRTC control and physical-display-off
  acceptance were not performed; they remain user acceptance, not inferred passes.

Verification: `go test ./...` passed (22 packages with tests), vet/build passed;
Swift IPC 102 + Computer 71 + App 79 = **252 tests, zero failures** using an
isolated scratch directory. Native state executable smoke passed. Final daemon
race rerun passed in 330.023 s; runtime/hostipc race passed in 196.201/1.590 s.
One earlier combined race run failed credential IPC startup with an unavailable
completion baseline. Thirty diagnostic credential runs and the full daemon race
rerun passed; its cause remains unconfirmed. Temporary diagnostics were removed.
An earlier concurrent Swift build/test collision was resolved by isolated output.

V2 plugin **1.0.13** ZIP passed all 20 offline manifest/Skill checks. Packaging now
preserves the optional App binding. Existing plugin/App IDs, endpoint, six Skills,
and the current-chat explicit OMP invocation rule remain. No remote marketplace
publication or ChatGPT connector refresh is claimed.

Recovery directory:
`~/Library/Application Support/CodeBridge/backups/unattended-20261025/`.
Contains original signed App/daemon, writer-free v10 snapshot, LaunchAgent,
private configurations, checksums, health snapshots and executable `rollback.py`.
`rollback.py --verify` passed; the restore function was exercised against isolated
candidate paths and restored the v10 database/original signed binaries. Service
commands were isolated in that rehearsal. Actual production rollback was not needed.
Run `rollback.py --restore` locally only when a rollback is intended: it stops the
new runtime and restores the matching v10 snapshot before starting the old daemon.
Post-upgrade writes would be lost. Never open schema 11 using the old binary.

Root fixes: policy-matching Agent/Browser admission no longer asks for a new
approval; Desktop Access is independent of Trusted Execution; own Run cancellation
survives policy denial/revocation; emergency revocation drains principal-owned work.
Derived Files/Shell authority expires with its policy. Suspension provenance
distinguishes remote pause/link loss from physical input/Emergency Stop; authenticated
Widget Take over/Resume agent can recover the former. Epoch advances on initial
observation activation and resume, and active-session observation rechecks the final
durable state/connection before returning an image. Existing multimodal bounds remain.

Operational state: Trusted Execution Policy is currently **disabled**; existing
independent grants still work. Configure project/provider/model/autonomy/site/profile
ceilings once in the signed App to enable policy-based Agent/Browser admission.
No OMP run was started. Following App/daemon restart, open a new owned Session.
Local physical takeover and Emergency Stop still require local release.
Display-off observation is conditional on fresh valid SCK frames; display-off
input remains disabled. Locked-console operation and independently authenticated
virtual desktop sessions are not implemented by this release.

## Shell Access App-only release — 2026-10-25

Installed App version **`shell-access-20261025-632435e`**. Daemon remains
`unattended-20261025-632435e`, PID **95233**; Tunnel remains PID **95257**,
same instance and zero restarts. Schema remains **11**. This supersedes the
earlier instruction to configure Trusted Execution in the signed App.

- Reused the existing uncommitted main-menu Shell Access change. Removed the
  unused TrustedExecutionWindowController, its exclusive tests and all 48
  Trusted Execution localization keys per language. No policy form remains.
- Menu and tooltip connection state now query authenticated Host IPC health,
  independently of Shell grants and policies; initial state is Connecting,
  failed query is Not connected, and recovery is Connected. Removed the
  settings submenu's unconditional Connected label.
- NativeShellTrustClient, principal-bound grants/revocation, native Bash,
  process cleanup, Computer input safety and explicit-chat OMP rule retained.
  Schema-11 policy DTOs/Host IPC/backend remain for existing stored data and
  protocol compatibility. Agent/Browser retain independent approval/grant
  admission without any configured Trusted Execution policy.
- Release source reconstructed from the previous deployed HEAD/index snapshot
  plus saved integration patch, overlaying only this menu/resource/test change.
  Unrelated staged/unstaged capture/input changes were not included in release.
  App replaced in place with the same Bundle ID, Team, designated requirement
  and entitlements. Probe and embedded daemon payload bytes unchanged.
- Swift release build and full tests passed: IPC 102 + Computer 71 + App 79 =
  **252 tests, zero failures**. Includes main-menu placement/uniqueness, restricted
  modes, preserved Files/Desktop entries and health disconnect/reconnect.
- Targeted daemon tests passed (11.240 s): native Bash execution/restart,
  no-policy grant reuse, revocation/in-flight cleanup, principal isolation,
  real Unix MCP registration/lifecycle and Agent/Browser independent approvals.
  Runtime grant/policy tests passed (0.505 s). Localization plutil and both
  staged/unstaged `git diff --check` passed.
- Actual installed menu via Accessibility before: Connected, Trusted Execution,
  Projects, Desktop Access. After: Connected, Shell Access, Projects, Desktop
  Access. Opened Shell Access and observed Keep Access / Revoke and Stop Active
  Commands; chose **Keep Access**, without changing authority.
- Production Bash returned `shell-access-before` and `shell-access-after` with
  exit 0 using the original grant. Files/Shell/Desktop grants and policy rows
  compared exactly before/after; all three Computer TCC grants remained granted.
  App reporting healthy, daemon hash/LaunchAgent unchanged, Tunnel live/ready.
  No ChatGPT human acceptance, new OMP session or remote plugin publication.

Recovery: `~/Library/Application Support/CodeBridge/backups/shell-ui-20261025/`
contains the previous signed App, checksum manifest and `rollback.py`.
`rollback.py --verify` passed. `--restore` restores only that App; daemon,
Tunnel and database remain untouched. Temporary build trees/candidate copies
were removed after verification. Source workspace changes remain uncommitted.
