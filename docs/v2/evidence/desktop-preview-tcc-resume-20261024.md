# Desktop preview daemon TCC resume investigation — 2026-10-24

Status: **BLOCKED_WAITING_FOR_LOCAL_USER.** The installed stable daemon's own passive `CGPreflightScreenCaptureAccess()` is true. Product health and macOS `tccd` unified logs independently attribute the allowed ScreenCapture preflight to `com.codebridge.daemon` at `~/Library/Application Support/CodeBridge/bin/codebridged`, distinct from the allowed `com.codebridge.app` subject. No product false positive was found, no safe programmatic per-path revocation exists in the inspected public interfaces, and no second deployment was attempted.

Detailed Chinese operator result:

`~/Library/Application Support/CodeBridgeReleaseRuns/preview-tcc-resume-20261024/RESULT.md`

## Live state

- Installed App and daemon version: `d410624ce31b457c5bdc8393afe11903f563b081`.
- App PID 92287; daemon PID 92281 with PPID 1; Tunnel PID 92290.
- Tunnel `running`, restarts=0; active Runs 0; active ComputerSessions 0. One restored `suspended/human_hold` session remains.
- App: identifier `com.codebridge.app`, Team `HXAV5ALQQG`, SHA-256 `ef4d7ac581747166bf8efe42226ced88e8595acb9d359c39db1ae1b230c69c7e`.
- Daemon: identifier `com.codebridge.daemon`, Team `HXAV5ALQQG`, SHA-256 `588f368bd31afd6e77993fabfa4fff19b9fe2c7f58c08537753000936399d3d4`.
- LaunchAgent plist SHA-256 remains `8c08cbdeca06cb5753b02c1671f2a54728475150901035f71318f1508493c9e9`.
- Strict Apple signature requirements passed for both identities.

At `2026-10-24T01:40:59Z`, signed-App `runtime-health` reported:

- daemon: screen=true, AX=false, input=false, safe=false, reason `host_permission_conflict`;
- App Host read model: Screen Recording, Accessibility and Input Monitoring all granted;
- Tunnel: running, PID 92290, restarts=0.

The fields are separate by design. `host.perm_*` is App state reported by `HostEnvironmentObserver`; `computer_tcc_guard` is freshly evaluated inside the daemon process.

## Detection path

- `SignedRuntimeCLI.swift` calls real Host IPC `runtimeHealth()` as the signed App role.
- `hostipcapi.go` calls `ComputerTCCBoundaryCheck()` on every runtime-health request.
- `guard.go` computes safe as the negation of any daemon Screen/AX/Input privilege.
- `permissions_darwin.m` calls only `CGPreflightScreenCaptureAccess()`, `AXIsProcessTrusted()` and `CGPreflightListenEventAccess()` in the daemon process. It never requests permissions.
- `computerbroker.go` executes the guard before ComputerSession creation and returns `permission_denied/daemon_tcc_unsafe` when unsafe.

Apple's installed SDK documents `CGPreflightScreenCaptureAccess()` as returning whether the current process already has screen-capture permission without prompting. No database or App permission value participates in the daemon result.

## macOS unified-log evidence

Read-only `log show` over the deployment window produced process-level TCC evidence without reading the TCC database:

- `09:06:51.033`, candidate daemon PID 91863: `kTCCServiceScreenCapture`, `preflight=yes`; requesting identifier `com.codebridge.daemon`; binary and subject are the stable external daemon path; result allowed.
- `09:06:51.682`, candidate App PID 91866: separate ScreenCapture request with identifier/subject `com.codebridge.app`; result allowed.
- `09:08:12.200`, restored old daemon PID 92281: its own ScreenCapture preflight is again attributed to `com.codebridge.daemon` at the stable external path; result allowed.
- `09:08:13.112`, restored App PID 92287: separate ScreenCapture preflight with subject `com.codebridge.app`; result allowed. Its Accessibility and ListenEvent checks also remained allowed.

Restoring the old daemon bytes did not change the daemon preflight. This rules out a candidate-only guard computation defect. It does not establish when or how the grant was created.

The previous run recorded pre-deploy daemon `safe=true`, but did not retain the raw baseline health JSON and its one-off deploy script did not include guard safety in its initial success predicate. Treat that baseline as a structured prior observation, not independently replayable raw evidence. [INFERENCE] Restart exposed an already-effective grant for the stable daemon identity; there is no evidence that the candidate install itself created the grant.

## Remediation decision

No product code change is justified:

- the official preflight result is real and corroborated by `tccd` attribution;
- runtime health refreshes the check;
- App and daemon subjects are not conflated;
- fail-closed behavior occurs before session creation.

Weakening or bypassing the guard would violate `DAEMON_COMPUTER_TCC_MUST_BE_NONE`. No regression test was added because safely reproducing/removing a real TCC grant requires external user-controlled system state; tests must not manipulate it. Existing build/test results from the prior candidate remain unchanged and were not repeated.

The release-process lesson is concrete: both pre-install and post-install gates must require `.computer_tcc_guard.safe == true`. The independent post-install check caught the omission and triggered rollback.

## Deployment disposition

- Candidate remains `205f4dc4182e0fcb827caba60c9d438159f9a017`; not rebuilt or reinstalled.
- Production remains the restored `d410624…` App/daemon with Tunnel online.
- ScreenCaptureKit complete frame, first H.264, WebRTC `framesDecoded`, pixel change, starting→active and cleanup acceptance remain **OPEN / not run**.
- Backups and rollback assets remain under `preview-live-acceptance-20261024/`.

## Required local action

Use Apple's supported UI: **System Settings → Privacy & Security → Screen & System Audio Recording**.

Disable/remove only the daemon entry corresponding to `~/Library/Application Support/CodeBridge/bin/codebridged` / `com.codebridge.daemon` (typically shown as `codebridged`). Keep `/Applications/CodeBridge.app` / `com.codebridge.app` and its three permissions enabled. If the UI cannot distinguish the entries, stop rather than guessing. Do not use `tccutil reset All`, reset `com.codebridge.app`, edit the TCC database, automate authentication, or send a password through chat.

After the local action, one controlled daemon restart must prove daemon screen/AX/input all false, guard safe=true, App permissions still granted, and Tunnel running before any redeployment.

No launchctl submit, service restart, TCC mutation, credential/database/power/lock-screen change, or remote push occurred in this investigation.
