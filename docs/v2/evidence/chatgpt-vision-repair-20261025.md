# ChatGPT vision screenshot repair — 2026-10-25

Status: **deployed in `unattended-20261025-632435e` under the user's later explicit controlled-upgrade authorization.** Two real native screenshots passed production MCP smoke with immediate durable active state; real ChatGPT recognition remains unverified. The user's final request makes manual model/UI acceptance non-blocking. See [integrated release evidence](trusted-unattended-20261020.md#controlled-integrated-release--2026-10-25). The following original investigation and temporary-route proposal are historical.

## Root cause

`computer_observe` already captured a real ScreenCaptureKit frame and delivered its binary attachment from the signed App to `codebridged`. The loss happened at the daemon's MCP adapter. The generic typed MCP wrapper populated non-empty `structuredContent` from `computerObserveOutput` while the handler also appended `ImageContent`. The ChatGPT adapter selected the structured result and the model received only frame metadata. A frame ID, image dimensions, Base64 transport, or Widget rendering therefore did not prove model-visible pixels.

A separate race allowed `computer_observe` to return before the App's asynchronous `computer.state(active)` report committed. Immediate `computer_status` could still report `starting`. Disconnect during that gap could also leave a captured image paired with a newly suspended durable session.

## Repair

- `computer_observe` and image-returning `computer_action` use a dedicated multimodal registration path: SDK-validated typed input, no output schema, no `structuredContent`, and ordered sibling content blocks `[TextContent(frame/action metadata), ImageContent(raw bytes, MIME)]`.
- Images remain in memory, bounded to PNG/JPEG, 2048 pixels on the longest edge, and 4 MiB. Pixels and visible text are not written to the journal or logs; only bounded frame metadata is journaled.
- A successful observation from `starting` does not return until the daemon observes a committed `computer.state` projection for the same session in `active`. State commits notify waiters without polling. The wait is bounded to five seconds and respects request cancellation.
- A disconnect or new suspension before acknowledgement returns `state_sync_lost` and discards the image. A session already under human hold may still be observed read-only; observation never clears the hold or grants control.
- The App uses one bounded ScreenCaptureKit capture path, validates frame status/pixel buffers, downsizes before encoding, and keeps frame ID, model-facing image dimensions, logical display geometry, scale, origin, controller epoch, and geometry generation together for subsequent coordinate mapping.
- Read-only observation does not start the input event tap or post mouse/keyboard events. Existing TCC, Desktop Access, app scope, protected-surface, frame-age, controller epoch, geometry generation, human takeover, cancellation, and connection-loss gates remain in force.

## Verification

Observed on the source candidate:

- `go test ./... -count=1`: 22 packages passed; 19 packages had no tests.
- `swift test --package-path desktop/macos`: 79 tests passed, 0 failures.
- `go vet ./...` and `go build ./...`: pass.
- `CGO_ENABLED=1 go test -race ./internal/daemon ./internal/hostipc -count=1`: pass (`internal/daemon` 388.784 s; `internal/hostipc` 1.448 s).
- Targeted multimodal/state tests and targeted race: pass. The real MCP client observes no output schema, `structuredContent == nil`, metadata as content item 0, raw `ImageContent` as item 1, different frame IDs across two observations, and immediate durable state `active` after each successful return. Missing parameters, oversized images, cancellation, and engine disconnect fail closed.
- Disposable unified smoke: pass, including remote/local MCP classification, tool discovery, Computer cross-principal refusal with unchanged SQLite/journal, local owner stop, Host IPC isolation, bearer rotation, and private-resource cleanup. It does not capture a screen or invoke ChatGPT.

The existing installed identities remain unchanged and valid: App `com.codebridge.app`, daemon `com.codebridge.daemon`, Team `HXAV5ALQQG`. Production remained on `vision2-20261024-d410624`; the read-only check observed daemon PID 41419 and the original tunnel running.

## Real ChatGPT acceptance gate

Not executed. The existing ChatGPT custom MCP connection reaches the single production tunnel, while this candidate is not deployed. Running a second client against the same tunnel binding is forbidden. A real test therefore requires one separately approved, reversible maintenance window:

1. Capture the exact production plist/config hashes and read-only health; confirm zero active ComputerSessions and no pending protected work.
2. Build/sign the candidate with the existing `com.codebridge.app` and `com.codebridge.daemon` identities. Do not install a new bundle ID and do not reset or request TCC.
3. Stop the original tunnel/daemon once, launch the candidate against a private acceptance store/socket while reusing the existing signed App identity and existing tunnel binding, then verify daemon TCC remains safe and App permissions remain granted.
4. Show a deterministic window containing a random acceptance string, a labeled button, and a visible state marker. In a new ChatGPT conversation call `computer_start(input=false)` and `computer_observe`; require the model to report the exact string and UI elements.
5. Change the string and state marker without using Computer Action. Call `computer_observe` again; require a new frame ID and an accurate description of the delta. Verify `computer_status` is `active` immediately after each result.
6. Stop the ComputerSession, candidate App/daemon/tunnel, remove acceptance-owned private files, restore the exact original plist/config, restart production, and verify local plus real ChatGPT health and the original tool set.

Until steps 1–6 run successfully, real ChatGPT visual recognition and change detection remain **PENDING**, not inferred from MCP bytes, mocks, metadata, or local image decoding.
