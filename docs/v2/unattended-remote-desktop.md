# Unattended remote desktop on macOS

Status: deployed in `unattended-20261025-632435e` on 2026-10-25. Physical-display-off, authenticated remote graphical sessions, and real model recognition remain unverified; the user performs manual acceptance after deployment. Automated safety, native observation, and health smoke passed.

This document is the ADR, security boundary, operating procedure, and acceptance matrix for display-off and locked-host access. It distinguishes code behavior from macOS capabilities and from tests that have actually run.

## Decision

CodeBridge keeps one Computer media stack:

- CodeBridge.app owns ScreenCaptureKit capture, still images, VideoToolbox H.264, frame/geometry stamping, the input arbiter, and TCC checks.
- `codebridged` owns authenticated MCP, durable ComputerSession state, WebRTC transport, policy, and journaling. It never receives Computer TCC privileges.
- `computer_observe` and live preview share the existing ScreenCaptureKit source. No second screenshot or streaming protocol is introduced.

Two graphical-session paths are deliberately separate:

1. **Existing local console session.** `display_off_awake` may be observed only when ScreenCaptureKit produces a fresh `.complete` or `.started` frame with a pixel buffer. `.blank`, `.suspended`, `.stopped`, missing-status, and timeout outcomes are errors and never become model-visible frames. Input remains disabled while the physical display is off because ordinary synthetic input can wake the display and because no locked/unavailable desktop may receive input.
2. **Authenticated macOS remote graphical session.** A locked local console is not unlocked or bypassed by CodeBridge. Full locked-host operation requires the operator to enable and authorize Apple Screen Sharing or Remote Management. On supported Apple-silicon Macs, High Performance Screen Sharing can create virtual displays and keeps hardware displays blank when connecting as the logged-in user. Apple Remote Desktop can connect to a virtual display for another authenticated user. CodeBridge may enumerate a resulting display through ScreenCaptureKit, but it does not enable the service, store a macOS login password, inject a lock-screen password, or alter TCC.

This is a clean security boundary, not a fallback ladder: failure of the remote graphical-session path does not permit capture or input against the locked local console.

## Capability matrix

| State / path | Tunnel and background tools | Model screenshot | Live preview | Input | Physical display | Current evidence |
|---|---:|---:|---:|---:|---|---|
| Unlocked console, display on | Yes | Yes | Yes | Policy/TCC/arbiter gated | On | Previously accepted in production |
| `display_off_awake`, local ScreenCaptureKit | Yes | Conditional on a fresh non-blank SCK frame | Conditional; explicit capture health | No | Remains off during observation | Implemented; physical test BLOCKED |
| Screen locked, original local session | Yes | No desktop pixels | No operable desktop | No | Locked | Enforced by state machine |
| Apple High Performance Screen Sharing virtual display | Yes | Expected after the virtual display appears to SCK | Expected | Authenticated remote human path | Hardware display can remain blank | System setup and second Mac required; BLOCKED |
| Apple Remote Desktop virtual display for another user | Yes | Expected for that independent session | Expected | Authenticated remote human path | Local console may remain locked | System setup, another account/client required; BLOCKED |
| System sleep | Wake/configuration dependent | No until wake and fresh capture | No until recovery | No | Off | Assertion does not override explicit/system sleep |
| MacBook closed-display mode | Background only unless Apple closed-display conditions are met | Hardware/configuration dependent | Hardware/configuration dependent | Conditional | Lid closed | Current host has no external display; BLOCKED |

“Conditional” is not a pass. A display ID, a successful capture API call, a frame ID, or Base64 metadata does not prove useful pixels. Only a status-validated frame consumed by the real model closes visual acceptance.

## Host and ComputerSession state

```mermaid
stateDiagram-v2
    [*] --> Starting
    Starting --> Active: fresh valid observation
    Active --> Suspended: display off/on, lock, saver, sleep,
off-console, permission loss,
link loss, local takeover
    Suspended --> Active: fresh valid observation
(no human hold; observable environment)
    Suspended --> Active: explicit human resume +
fresh observation
(human hold)
    Active --> Closed: stop
    Suspended --> Closed: stop
    Starting --> Closed: stop
```

Environment capability rules:

| Environment | Observe | Input | Rule |
|---|---:|---:|---|
| `available` | Yes | Yes, subject to every existing gate | Normal console session |
| `display_off_awake` | Yes, only after fresh SCK status validation | No | Observation must not wake the physical display |
| `screen_locked` | No | No | Use authenticated macOS remote graphical session instead |
| `screen_saver` | No | No | Saver may be lock-coupled; fail closed |
| `off_console` | No | No | Never act in a different console session implicitly |
| `system_sleep` / `unknown` | No | No | No verified graphical environment |

Every display-off/on, geometry, lock, sleep, console, permission, link, or arbiter transition invalidates old frames, advances the relevant epoch/generation, releases held input, and discards queued actions. A new observation may restore observation after a non-human suspension. It never restores an input controller. Remote human takeover may recover active or suspended sessions when the environment is `available`, the preview is recent and complete, and no physical local takeover or Emergency Stop awaits local release.

## Capture health

Still capture uses a bounded one-shot `SCStream` so `SCFrameStatus` is available. Continuous preview accepts only `.complete` and `.started` callbacks with pixel buffers. The App reports a sanitized state through Host IPC:

- `starting`
- `available`
- `idle` — SCK is alive and the display has not changed; the last valid video frame remains correct
- `blank`
- `suspended`
- `stopped`
- `no_frames` — no callback for more than three seconds
- `invalid` — missing/unknown status

`preview_status` exposes capture state and last-complete-frame age to the widget. No pixel bytes, window text, SDP, addresses, or capability secrets are logged. Still images remain bounded to 2048 pixels on the longest edge and 4 MiB after PNG/JPEG encoding, travel as raw MCP `ImageContent`, and are not persisted by default.

## Transition sequences

### Physical display off

```mermaid
sequenceDiagram
    participant OS as macOS
    participant App as CodeBridge.app
    participant D as codebridged
    participant C as ChatGPT
    OS->>App: screensDidSleep
    App->>App: suspend; invalidate frame/epoch/geometry; release input
    App->>D: computer.state(display_off_awake, suspended)
    C->>D: computer_observe
    D->>App: computer.observe
    App->>OS: bounded one-shot SCStream
    alt fresh complete/started pixels
        OS-->>App: status + pixel buffer
        App->>App: resume observation only; controller remains none
        App-->>D: frame metadata + image attachment
        D-->>C: TextContent + raw ImageContent
    else blank/suspended/stopped/timeout
        App-->>D: explicit capture failure
        D-->>C: tool error; no historical frame
    end
```

### Locked host with authenticated remote graphical session

```mermaid
sequenceDiagram
    participant U as Remote user on another Mac
    participant S as macOS Screen Sharing / ARD
    participant V as Authenticated virtual display
    participant App as CodeBridge.app
    participant C as ChatGPT
    U->>S: authenticate using macOS-supported service
    S->>V: create/attach authorized graphical session
    Note over S,V: Original local console may remain locked
    App->>V: enumerate and capture through ScreenCaptureKit
    C->>App: observe / policy-gated control
    App-->>C: fresh pixels and frame-bound actions
    U->>S: disconnect
    S-->>App: display/session transition
    App->>App: invalidate frames/control and release resources
```

CodeBridge is not the authentication endpoint in this sequence. It must not claim that the original locked desktop was unlocked when the accessed target is a virtual/independent session.

### Reconnect

```mermaid
sequenceDiagram
    participant App as CodeBridge.app
    participant D as codebridged
    participant W as Widget / ChatGPT
    D-xApp: Host IPC or App loss
    D->>D: suspend durable sessions; clear lease/frame; set host unknown
    W-xD: WebRTC/tunnel loss
    D->>App: preview link_lost / stop when reachable
    App->>App: controller none; stop SCK/VT; release held input
    App->>D: new authenticated IPC + reset with new arbiter instance
    W->>D: reconnect and open a new observation/control context
    D->>App: fresh observe/preview start
    App-->>W: only new-epoch frames
```

## Bounded power availability

A local **Remote availability** window (Off, 1, 4, 8, or 24 hours) used to be configured from the Trusted Execution window, which has been removed from the App; no current surface can arm or extend it. A window armed before removal remains stored in the App's preferences and is reconciled at launch until its recorded expiry. It uses `kIOPMAssertPreventUserIdleSystemSleep`, not a display-sleep assertion and not `pmset` mutation.

Rules:

- disabled by default;
- IOKit receives the remaining deadline as its own timeout;
- App termination releases the assertion; process crash also releases it in the kernel;
- an App restart may restore only the unexpired user-selected deadline; it never extends it;
- an armed window cannot be renewed; it simply expires;
- battery operation requires explicit opt-in and is released below 30%;
- on-battery and AC state are re-evaluated each reconciliation interval;
- display sleep, explicit sleep, lid-close sleep, low-battery sleep, and OS thermal/safety decisions are not overridden;
- this keeps an already-awake daemon/tunnel available. Wake from system sleep still depends on supported macOS Wake for network access / Screen Sharing behavior.

## Trust boundaries and prohibitions

- No TCC database modification or reset.
- No new bundle ID, signing identity, system extension, display driver, virtual-display driver, or duplicate capture engine.
- No lock-screen password reading, storage, injection, or unlock simulation.
- No capture while `screen_locked`, `screen_saver`, `off_console`, `system_sleep`, or `unknown`.
- No input in `display_off_awake` or any locked/unavailable environment.
- No historical image returned as current; timeout and blank are failures.
- Read-only observation never starts the input event tap and never posts mouse/keyboard events.
- One principal-bound Desktop Access grant covers repeated remote observation/control until explicitly revoked; Computer never depends on a per-operation approval, a Shell grant or a legacy policy window.
- Native Computer scope, TCC preflight, app scope, protected surfaces, frame age, geometry generation, controller epoch, local takeover and emergency stop remain mandatory.
## System configuration gate

Apple Screen Sharing / Remote Management is an explicit operator-controlled system service. Before enabling it, record:

1. allowed macOS users and authentication method;
2. firewall exposure (High Performance Screen Sharing uses UDP 5900–5902);
3. whether access is the logged-in desktop or a virtual display for another user;
4. an independently tested disconnect/recovery path;
5. rollback: disable Screen Sharing/Remote Management and remove the specific allowed user.

CodeBridge does not perform this configuration. It requires separate approval because it expands remote login exposure and may add user/account authorization.

## Diagnostics

1. Confirm `host.health` reports the live production version and Computer reporting state.
2. Confirm CodeBridge.app—not the daemon—owns Screen Recording, Accessibility, and Input Monitoring; `computer_tcc.safe` must remain true.
3. Inspect the environment (`available`, `display_off_awake`, `screen_locked`, and so on).
4. For preview, inspect `capture_state`, `last_complete_age_ms`, WebRTC connection/ICE state, sent frames, and decoded widget frames separately.
5. Treat `blank`, `suspended`, `stopped`, `invalid`, and `no_frames` as capture failures. Do not infer success from a target list or incrementing metadata.
6. After reconnect, verify a new arbiter instance/epoch and reject old frame IDs and queued input.

No diagnostic step should record screenshot pixels or visible text.

## Rollback

No store migration is required by this change. Rollback is code-only:

1. disable the Remote availability window (releases the IOKit assertion);
2. stop ComputerSession/preview sessions created for testing;
3. restore the prior signed App/daemon/tunnel release as one product transaction;
4. verify host reporting reset, `computer_tcc.safe=true`, and no CodeBridge power assertion;
5. if the operator separately enabled Screen Sharing/Remote Management, roll it back through System Settings using the recorded allowlist.

## Model-visible still-image delivery

`computer_observe` and image-returning `computer_action` publish two ordered MCP content blocks: compact JSON metadata as `TextContent`, followed by raw PNG/JPEG `ImageContent`. They intentionally publish no output schema and no `structuredContent`; clients that prioritize structured results must not hide the image. A successful observation from `starting` returns only after the daemon has committed the App's `computer.state(active)` report. Cancellation, acknowledgement timeout, disconnect, or a new suspension discards the image and returns an explicit error. Details and verification are recorded in the [2026-10-25 vision repair](evidence/chatgpt-vision-repair-20261025.md).

## Acceptance matrix

| Acceptance item | Required proof | Current status |
|---|---|---|
| Display off, system awake, fresh screenshot | Physical display verified off; SCK valid status; real ChatGPT reads random visible text | **BLOCKED** — no independently recoverable remote client/configuration and no production deployment approval |
| Display off, changed UI | Authorized remote change; second real model observation identifies delta | **BLOCKED** |
| Display remains off during observation | Independent physical observation; no wake event | **BLOCKED** |
| Locked local console status | Real lock; remote health reports lock; no local pixels/input | **BLOCKED for live transition; implemented fail-closed** |
| Locked-host graphical access | Apple-authenticated Screen Sharing/ARD session; document local vs virtual session | **BLOCKED** — system service disabled and second Mac/user setup not authorized |
| Display off + locked | Authenticated virtual session remains usable while local hardware stays locked/off | **BLOCKED** |
| Browser/widget reconnect | Real remote widget close/open and WebRTC recovery | **BLOCKED until candidate deployment** |
| Tunnel/network/App/daemon recovery | Old frame/action rejection and fresh epoch after reconnect | Automated model coverage; real remote run **BLOCKED** |
| MacBook lid closed | Apple-supported closed-display conditions and independent recovery | **BLOCKED** — no external display on current host |

A blocked row must not be reported as PASS based on mocks, unit tests, static images, frame metadata, Base64, or local widget rendering.

## Apple references

- ScreenCaptureKit `SCFrameStatus`: <https://developer.apple.com/documentation/screencapturekit/scframestatus>
- `complete`: <https://developer.apple.com/documentation/screencapturekit/scframestatus/complete>
- `idle`: <https://developer.apple.com/documentation/screencapturekit/scframestatus/idle>
- `blank`: <https://developer.apple.com/documentation/screencapturekit/scframestatus/blank>
- macOS Screen Sharing connection types and virtual displays: <https://support.apple.com/guide/mac-help/screen-sharing-type-options-on-mac-mchl1883115d/mac>
- High Performance Screen Sharing requirements and privacy behavior: <https://support.apple.com/guide/remote-desktop/use-high-performance-screen-sharing-apdf8e09f5a9/mac>
- Apple Remote Desktop physical vs virtual display choice: <https://support.apple.com/en-kw/guide/remote-desktop/apd4f46319e/mac>
- Enable/allowlist Screen Sharing: <https://support.apple.com/guide/mac-help/turn-screen-sharing-on-or-off-mh11848/mac>
- Enable Remote Management: <https://support.apple.com/guide/mac-help/allow-apple-remote-desktop-to-access-your-mac-mh11851/mac>
- Apple-supported MacBook closed-display requirements: <https://support.apple.com/guide/macbook-pro/connect-an-external-display-apd8cdd74f57/mac>
