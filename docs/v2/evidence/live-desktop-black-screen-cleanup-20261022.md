# Live Desktop black-screen and test-lifecycle closeout — 2026-10-22

Status: **source candidate fixed and verified; not deployed. Real post-fix desktop video in Chrome and iPhone remain BLOCKED because this task forbids production replacement and no separate TCC-authorized candidate App identity was created.** Production App, daemon, database, LaunchAgent and grants were not modified.

## Baseline and scope

- Worktree: `codebridge-v2-final`, branch `fix/v2-preview-mobile-plugin-20261019`, starting revision `d410624`.
- Production App: `/Applications/CodeBridge.app`, PID 57955, bundle id `com.codebridge.app`, Team `HXAV5ALQQG`.
- Production daemon: `~/Library/Application Support/CodeBridge/bin/codebridged`, PID 62538, signing id `com.codebridge.daemon`, Team `HXAV5ALQQG`; tunnel child PID 62539.
- LaunchAgent: `~/Library/LaunchAgents/com.codebridge.daemon.plist` → the stable daemon path above.
- No production stop, restart, replacement, database write, TCC reset or permission prompt was performed.

## Root causes and evidence

### Durable ComputerSession remained `starting`

`ComputerEngine.handleObserve` activated the in-memory model after receiving a real frame but did not notify `HostStateReporter`. The App could therefore be active while the daemon's durable projection remained `starting`. Preview startup had the same missing transition path.

Fix: report the transition exactly when `starting -> active` succeeds for observe and for preview's first encoded frame. No fabricated state is reported before a frame exists.

### Permanent black-screen behavior

Three independent defects combined:

1. ScreenCaptureKit emits non-image lifecycle samples (`started`, `idle`, `blank`, `suspended`). The callback treated every sample without a pixel buffer as an error instead of admitting only `SCFrameStatus.complete` frames.
2. `computer.preview_start` returned success after `SCStream.startCapture`, without proving that ScreenCaptureKit delivered a complete frame or that VideoToolbox produced an H.264 sample.
3. The widget hid its connecting overlay in `RTCPeerConnection.ontrack`. Track negotiation is not decode/render proof, so a connected track with zero decoded frames displayed an unexplained black video forever.

Observed production evidence before the fix:

- App log: `ScreenCaptureKit delivered a frame without a pixel buffer`.
- No corresponding first encoded-sample diagnostic.
- Recent durable ComputerSessions opened and later closed without a reported active transition.

Fixes:

- filter ScreenCaptureKit output by `.complete` before reading the pixel buffer;
- bound stream start to 5 seconds and first encoded H.264 sample to 8 seconds;
- retain the first encoded sample for the daemon instead of consuming it as startup proof;
- hide the widget overlay only after `loadeddata`, `playing`, or inbound WebRTC `framesDecoded > 0`;
- stop preview and its owning ComputerSession after a 12-second first-frame timeout;
- close preview/ComputerSession resources on explicit stop, link loss, capability expiry, signaling failure and daemon shutdown; handoff is the only path retaining the ComputerSession.

The current source returns an explicit startup error instead of claiming a usable preview when no encoded frame exists.

## Persistent capture entitlement investigation

Apple documents `com.apple.developer.persistent-content-capture` for VNC apps that need persistent screen-capture access. A signed probe requesting it was rejected by taskgated/amfid because Team `HXAV5ALQQG` has no eligible provisioning profile. The probe and all temporary files were removed.

This entitlement is **not** imposed as a blanket runtime gate in the candidate. Prior CodeBridge evidence on this same architecture received real ScreenCaptureKit/H.264 frames without it, so absence of the restricted entitlement does not prove that ordinary authorized ScreenCaptureKit capture must be refused. If the product later requires Apple's persistent VNC mode, release engineering must obtain Apple's approval and an authorizing profile; it must not synthesize the entitlement or edit TCC.

## `codebridged` identity investigation

`sfltool dumpbtm` reports one current valid item:

- name `codebridged`;
- identifier `8.com.codebridge.daemon`;
- Team `HXAV5ALQQG`;
- executable `~/Library/Application Support/CodeBridge/bin/codebridged`;
- LaunchAgent `~/Library/LaunchAgents/com.codebridge.daemon.plist`;
- generation 23.

Unified TCC attribution records identify the daemon by absolute executable path. Historical backups, temporary acceptance directories and development copies therefore can appear as separate same-name path identities. The name or icon alone is not sufficient to classify an entry.

No TCC database was read or edited, and no `tccutil reset` was run. Supported `tccutil` only resets a service/bundle scope; it cannot safely delete one historical path row. Historical rows require identity-by-path confirmation and, where System Settings offers no individual removal, manual OS-supported cleanup. The official `com.codebridge.app` and `com.codebridge.daemon` grants must not be reset for cosmetic cleanup.

## Verification

- `go test ./...`: 22 packages PASS, 18 packages without tests.
- `go vet ./...`: PASS.
- `go test -race ./internal/daemon`: PASS; final preview-only race run also PASS.
- Preview lifecycle tests include first-frame timeout → preview closed → durable ComputerSession closed.
- `swift test --package-path desktop/macos`: 77 tests PASS, including Input Monitoring delivery and PreviewStreamer tests.
- `node --test internal/daemon/previewwidget.test.cjs internal/daemon/approvalwidget.test.cjs`: 16/16 PASS. Track negotiation alone retains the overlay; setup failure and first-frame timeout both invoke `preview_stop` and expose an explicit failure.
- Isolated signed candidate build: Team `HXAV5ALQQG`; App, probe and daemon strict/deep verification PASS; `NSScreenCaptureUsageDescription` present. Bundle was deleted after verification and never launched or installed.
- Real Google Chrome rendered the current widget loading surface; the tool-owned tab/process was closed. This is UI inspection only, not video E2E.

## Resource lifecycle

| Resource | Before | After | Delta |
|---|---:|---:|---:|
| ComputerSession total / active | 37 / 0 | 37 / 0 | 0 / 0 |
| BrowserSession total / active | 1 / 0 | 1 / 0 | 0 / 0 |
| Agent Run total / active | 2 / 0 | 2 / 0 | 0 / 0 |
| Current `codebridged` BTM items | 1 | 1 | 0 |

All task-owned signing probes, candidate bundles and entitlement-validation directories under `/private/tmp` were removed. Production PIDs remained App 57955, daemon 62538 and tunnel 62539. No new CodeBridge BrowserSession, Agent Run, ComputerSession, TCC grant or `codebridged` background identity was created.

## Acceptance disposition

| Check | Result |
|---|---|
| `starting -> active` durable reporting | PASS — behavior fixed and covered by engine/broker verification |
| non-image ScreenCaptureKit sample handling | PASS — lifecycle samples filtered; complete frames only |
| first H.264 sample required before startup success | PASS — bounded App startup contract |
| zero-frame WebRTC timeout and cleanup | PASS — Go + real JavaScript behavior tests |
| signed candidate build | PASS — isolated, deleted, not launched |
| real Mac post-fix video frames | BLOCKED — deployment/alternate authorized App launch prohibited in this task |
| Chrome real H.264 decode/render | BLOCKED — depends on a running post-fix capture candidate; static/UI checks are not counted |
| iPhone video/fullscreen/control UI | USER ACCEPTANCE PENDING / BLOCKED — no device session; not signed off |
| production deployment | NOT PERFORMED — separate approval required |

Release gate: build a signed candidate with the stable App identity, deploy only after explicit approval, then run one bounded observe-only session (`input=false`, `control=false`) with an unconditional cleanup path. Require complete ScreenCaptureKit frame, encoded sample, WebRTC frames sent, browser `framesDecoded > 0`, changing rendered pixels, explicit stop and return to the 0-active baseline before claiming video E2E PASS.
