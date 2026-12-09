# Desktop preview controlled deployment and rollback — 2026-10-24

Status: **ROLLED_BACK.** Candidate `205f4dc4182e0fcb827caba60c9d438159f9a017` was built with the real `HXAV5ALQQG` Apple Development identity and briefly installed. Static install, version, signature, schema, Host and Tunnel checks passed. Independent post-install acceptance found the daemon Computer TCC guard had changed from `safe=true` to `safe=false` with `screen_preflight_granted=true`; Computer therefore failed closed with `permission_denied/daemon_tcc_unsafe`. The original App, daemon, plist and consistent database snapshot were restored. Full Computer functionality remains blocked because the restored daemon reports the same unsafe grant after restart.

Detailed operator evidence, scripts, backups and logs are under:

`~/Library/Application Support/CodeBridgeReleaseRuns/preview-live-acceptance-20261024/`

No secret or token content is recorded below.

## Release boundary and baseline

- Isolated worktree: `fix/v2-desktop-preview-lifecycle-20261024`, clean HEAD `205f4dc4182e0fcb827caba60c9d438159f9a017`.
- The protected source worktree at `codebridge-v2-final` was read only; its existing modifications were not changed, cleaned, stashed, reset or merged.
- Original production: App PID 57955, daemon PID 62538, Tunnel PID 62539; identifiers `com.codebridge.app` / `com.codebridge.daemon`, Team `HXAV5ALQQG`.
- Original App/daemon version: `d410624ce31b457c5bdc8393afe11903f563b081`.
- Original App executable SHA-256: `ef4d7ac581747166bf8efe42226ced88e8595acb9d359c39db1ae1b230c69c7e`.
- Original daemon SHA-256: `588f368bd31afd6e77993fabfa4fff19b9fe2c7f58c08537753000936399d3d4`.
- LaunchAgent plist SHA-256 remained `8c08cbdeca06cb5753b02c1671f2a54728475150901035f71318f1508493c9e9` through deploy and rollback; the existing argv and environment were not regenerated.
- Baseline Host reporting/environment and all three App permissions were ready, daemon TCC guard was safe, Tunnel was running, and active Runs/BrowserSessions were zero.
- The one existing suspended/human-hold ComputerSession was explicitly stopped before switching, producing a zero-nonterminal session gate.

## Backup and rollback assets

`backup-production-before-205f4dc/` is mode 0700 and contains the original App, daemon, plist, protected preview ICE config and a SQLite `VACUUM INTO` snapshot. The DB snapshot has schema 10, `integrity_check=ok`, no foreign-key violations and SHA-256 `c4ff4974acb9d1f2c5b623b25566f75bbe67a58ed6ab15715fb37136b870ab53`.

Additional snapshots:

- quiesced pre-install DB: `381b7817d3659bd4fce3a38b943f2a46509e8d1a54ec39c79eb3978e8523b517`;
- failed-candidate incident DB: `891cb2ac3c828a1da507964c287967bab5a6ea1bc81c7ffe7cb14bccc12f09f7`;
- rollback procedure: `rollback.sh`;
- preserved failed candidate state: `rollback-incident-20261024T010806Z/`.

## Candidate qualification

- App, probe and daemon: genuine Apple Development signing, Team `HXAV5ALQQG`, hardened runtime, timestamp present.
- Strict/deep signature checks and exact Team/identifier requirements passed.
- Candidate App executable SHA-256: `4e5bae9775dce7b23feaf8df18ffdf9244547cfc88cbe4546bb6ac4880c0e3c0`.
- Candidate signed daemon SHA-256: `28d335dca04eeccf7b289dc4ce246ba6df2d8ff4fbf79b9b74ac08d7f8f059a2`.
- Embedded and external daemon bytes matched; App CFBundleVersion and daemon `version` matched the full target commit.
- `NSScreenCaptureUsageDescription` was present. No restricted entitlement, ad-hoc signature or TCC reset was used.

## Deployment observation

`DEPLOY.log` records `deploy_result=PASS`; candidate PIDs were daemon 91863, Tunnel 91877 and App 91866. Installed hashes/signatures/version, byte-identical daemon payload, schema 10, store wiring, Host reporting and Tunnel running/restarts=0 all passed. The one-off deployment transaction did not include `.computer_tcc_guard.safe` in its initial success predicate. The immediately following independent health check did and observed:

- App permissions: Screen Recording, Accessibility and Input Monitoring all granted;
- daemon guard: `safe=false`, `screen_preflight_granted=true`, AX/input false;
- stable guard reason: `host_permission_conflict`;
- `computer_start`: `permission_denied/daemon_tcc_unsafe`.

This met the mandatory severe-regression rollback threshold. No candidate ComputerSession, capture, H.264 stream, WebRTC peer, browser decode or input action was started.

## Acceptance disposition

| Check | Result |
|---|---|
| service/schema/version/signature/Tunnel | PASS after candidate install |
| signed App engine reporting and App TCC | PASS |
| daemon Computer TCC guard | FAIL — unsafe Screen Recording grant |
| `computer_start` and starting→active | BLOCKED before session creation |
| real observe frame / first H.264 sample | NOT RUN |
| widget/WebRTC `framesDecoded` / changing pixels | NOT RUN |
| no-first-frame, reset stale-session and human-hold live scenarios | NOT RUN |
| zero nonterminal ComputerSessions before cutover | PASS |

Unit or static evidence was not substituted for the unexecuted live stages.

## Rollback result

Original App, daemon, plist and DB bytes were restored and strict signature, schema 10, SQLite integrity, Host reporting and Tunnel health were rechecked. Current PIDs after rollback: daemon 92281, App 92287, Tunnel 92290. Tunnel is running with zero restarts and active Runs are zero.

Full functional rollback did not pass: restarting the exact original daemon still yielded `screen_preflight_granted=true/safe=false`. A bounded post-rollback `computer_start` again failed closed with `daemon_tcc_unsafe` and created no new nonterminal session. The consistent database rollback intentionally restored the original suspended/human-hold session.

[INFERENCE] The restart exposed a Screen Recording authorization associated with the stable daemon path that the long-running pre-deploy process had not reported. This run did not read or edit the TCC database, so it does not establish when or how that authorization was created.

### Independent post-rollback recheck

At `2026-10-24T01:17:23Z`, a separate read-only recheck confirmed the restored App/daemon/plist hashes still match the recorded originals, strict Apple signature verification still passes with Team `HXAV5ALQQG`, the LaunchAgent is running at PID 92281, and Tunnel PID 92290 remains `running` with zero restarts. Both the live and backup databases report `integrity_check=ok`, schema 10, and no foreign-key violations. The guard remains stably fail-closed (`screen_preflight_granted=true`, `safe=false`), so no second deployment or Computer session was attempted.

## Required local recovery gate

The operator must use macOS System Settings locally; no password should be sent through chat:

1. In **Privacy & Security → Screen & System Audio Recording**, remove/disable only the daemon entry corresponding to `~/Library/Application Support/CodeBridge/bin/codebridged`. Keep `/Applications/CodeBridge.app` enabled.
2. If the UI cannot distinguish those identities, stop rather than guessing. Do not run `tccutil reset All` and do not reset the official App grant.
3. Restart only `com.codebridge.daemon` and require daemon `safe=true` with all daemon preflights false, App permissions still granted, and Tunnel running before another deployment attempt.

No lock-screen bypass, password automation, mouse/keyboard input, system-wide TCC reset, remote push, or destructive operation on the protected worktree occurred.
