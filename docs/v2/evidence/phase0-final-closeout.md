# Phase 0 Final Closeout — 2026-10-04 / 最终收尾

**This is the single current-state entry for Phase 0.** Historical closeouts ([2026-10-02](phase0-closeout.md), [Phase 0B](phase0b-closeout.md)) are preserved HISTORICAL evidence, each headed by a SUPERSEDED banner. [中文版](phase0-final-closeout.zh-CN.md).

```text
Architecture:               INDEPENDENT_DAEMON_PRODUCTION
Code Signing:                PASS (Apple Development, Team HXAV5ALQQG, strict/deep)
Installer:                   PASS (SecStaticCode-verified payload, staged atomic install,
                              0700 staging recreated per install, rollback on failure)
LaunchAgent Lifecycle:       PASS (launchd-owned, PPID 1, KeepAlive restart, atomic update)
Host IPC:                    PASS
Peer Authentication:         PASS (Apple-anchored identifier+Team requirement; bundled-daemon
                              location policy; never path/PID-only trust)
DAEMON_COMPUTER_TCC_MUST_BE_NONE: PASS (passive guard at startup + every execution boundary;
                              fail-closed, not just health display)

APP Screen:                  PASS (real SCK capture 1800×1169)
APP Accessibility:           PASS (TEST_GATE_REFINEMENT: NSWorkspace frontmost → app-scoped AX read)
APP Input Monitoring:        PASS (listen-only tap, real hardware delivery)
APP_TCC_BASELINE:            PASS

F2:                          CLOSED (A ALLOW×3; C external daemon DENY×3 own-path subject;
                              D harness DENY×3)
F2 persistence:              PASS (App restart/SIGKILL restart/same-identity updates)
Protected Roots:             SUPPORTED (Documents/Desktop/Downloads, daemon-attributed grants,
                              survives restart + update; host_permission_required guidance)

LOCK_UNLOCK:                 PASS
SCREEN_SAVER:                PASS_AS_LOCK_COUPLED
DISPLAY_OFF_AWAKE:           PASS (separate state; runs/daemon continue; fail-closed via lock)
SYSTEM_SLEEP:                PASS (willSleep/didWake + pmset cross-evidence)
FAST_USER_SWITCH live:       BLOCKED_NO_SECOND_USER
FUS fail-closed model path:  PASS (unit-proven: console change → suspend/discard/no-auto-resume)

Input Preemption:            PASS
Input Trust Model:           TWO_CLASS_INPUT_TRUST_MODEL
  selfSynthetic  = own PID + per-session kCGEventSourceUserData marker → trusted
  nonSelfInput   = everything else (hardware/third-party/stripped/unknown) → preempt, fail closed
Secure Input:                 POLICY_GATE PASS + PUBLIC_DETECTION_PATH PASS;
                              LIVE_ENABLE_SECURE_EVENT_INPUT: NOT_RUN_BY_DESIGN
                              (system-wide side effect; would degrade the user session)
Production computer.input:    UNAVAILABLE_IN_PHASE_0

Widget Media:                 DEFERRED_TO_PHASE_2_GATE
```

## Gate taxonomy / 门槛分类

- **LOCAL_EXECUTABLE_GATES: PASS** — signing, installer, lifecycle, peer auth, guard, APP TCC baseline, F2 + persistence, protected roots, lock/saver/display-off/sleep, input preemption safety.
- **ENVIRONMENT_BLOCKED_GATES: FAST_USER_SWITCH (BLOCKED_NO_SECOND_USER)** — single-user host; no test user created, no waiver granted. Fail-closed model path unit-proven.
- **EXTERNAL_HUMAN/CREDENTIAL_GATES: BLOCKED** — Secure MCP Tunnel (tunnel-client binary absent; daemon `not_configured`; token file present but no authenticated ChatGPT developer-mode surface) and Real Approval Widget (requires human UI interaction).

## Phase 1 readiness / Phase 1 就绪

```text
Phase 0 local engineering:     PASS
Phase 0 environment:           PASS_WITH_ENVIRONMENT_BLOCKER (FAST_USER_SWITCH)
Phase 0 external integration:  BLOCKED (tunnel/ChatGPT credentials + human UI)
Phase 0 overall:               BLOCKED
Phase 1:                       NOT READY
```

Per the frozen roadmap, real ChatGPT ingress and the real approval widget are Phase 0 exit gates; local completion does not relax them.

## Final production state / 最终生产状态

- Production daemon: launchd-owned, PID 75517 (PPID 1), `~/Library/Application Support/CodeBridge/bin/codebridged` (external realpath), `com.codebridge.daemon` / HXAV5ALQQG, health `ok`, store wired, guard `safe=true` (screen/ax/input all false).
- Final signed App: CDHash `f37819b905a664cfe97fdfb81ecbc127c36d59c1`; payload daemon CDHash `785070f68dd0417184cacefbc1244fad9f723779`.
- No Phase0C residue (job/PID/directory removed); no staging leftovers; only the expected `com.codebridge.daemon.plist` LaunchAgent remains. Stale TCC entries for deleted old paths may remain; harmless, user-removable.

## Autonomous closeout audit (2026-10-04) / 自主收尾审计

- **Guard hardening (fix):** health now runs a fresh passive boundary check (was cached), and `RunPhase0Probe` fail-closes when the daemon holds any Computer privilege (`host_permission_conflict`), not merely reporting degraded health. Test-only bypass field documented; production never sets it.
- **Installer hardening (fix):** staging directory recreated 0700 each install (destroys pre-planted symlinks); staged copy signature-verified (closes payload→destination TOCTOU); previous-binary rollback on plist-write and bootstrap failure.
- **Peer auth tests added:** `DaemonLocationPolicyTests` pin the bundled-daemon refusal predicate and the identifier+Team-anchored requirement shape (never path-based).
- **FUS model tests added:** `FastUserSwitchFailClosedTests` — console-user change → suspend, discard, no auto-resume, fresh-observation re-acquisition; session-resign mapping pinned.
- **Docs:** historical closeouts marked SUPERSEDED; Secure Input wording split into POLICY_GATE/PUBLIC_DETECTION/LIVE_ENABLE_NOT_RUN_BY_DESIGN; fixture-level rows labeled (STATE-FIXTURE vs LIVE_API).
- **Secrets/privacy:** no credential patterns in evidence; product docs contain no user absolute paths; raw evidence paths preserved as observed.
- **Debug surface:** `host.phase0_probe` is Host-IPC-only + env-gated (−32601 without gate, test-pinned) + guard-fail-closed; MCP (remote_ai/local) exposes only ping/health (+opt-in widget spike); App acceptance probes require local LaunchServices flags.

## Verification / 验证

`make fmt-check` · `go test ./...` (17 packages ok) · `go vet ./...` · `go build ./...` · `make build-daemon` · `swift build -c release` (0 errors) · `swift test` (24+24, 0 failures) · `bash -n` build script · `plutil -lint` LaunchAgent · final signed rebuild + strict/deep verify · `git diff --check` clean.

## Commit chain / 提交链

```text
8bcc5ba  Define CodeBridge V2 architecture and migration plan
8d1fcdf  Freeze CodeBridge V2 architecture
702bca2  Build Phase 0 native bridge baseline and blocker evidence
83d2419  Phase 0C: verify external-daemon TCC isolation and amend F2 architecture
630adf6  Implement independent daemon lifecycle for F2 isolation
9a16fca  Close protected-roots gate: SUPPORTED via external daemon Files & Folders grants
c5ded03  Phase 0: validate lock, sleep and user-session fail-closed behavior
18c531c  Phase 0: validate physical preemption and input fail-closed safety
+ this round: Finalize Phase 0 local safety and runtime hardening
+ this round: Finalize Phase 0 evidence and readiness closeout
```

## Current remaining blockers / 当前剩余阻塞

1. **FAST_USER_SWITCH live test** — no second real user on this host (environment).
2. **Real Secure MCP Tunnel E2E** — tunnel-client binary absent + no authenticated ChatGPT developer-mode surface (external credentials/UI).
3. **Real approval widget E2E** — requires human UI interaction in a real ChatGPT surface (external + human).

No other unresolved blockers. All historical PHASE_0_BLOCKED / F2 NOT CLOSED / APP_TCC_BASELINE FAIL findings were resolved within Phase 0C and are retained as superseded evidence.
