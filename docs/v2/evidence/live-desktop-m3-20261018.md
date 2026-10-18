# M3 Live Desktop candidate — 2026-10-18

Status: **live preview transport + remote-human arbitration PASS on the real Mac (isolated acceptance below) at `41e535a`; not deployed.** Production remains `f5a618c`, schema 8, Runtime Only.

## Architecture placement (amendment)

The daemon owns the WebRTC **transport only** (pion peer, UI-only MCP signaling, capability minted into tool-result `_meta`); the App owns capture, VideoToolbox encoding and the arbiter. This keeps every frozen invariant: pixels originate in the App (the daemon never captures and never injects), input terminates in the App arbiter over `computer.preview_event`, and the daemon holds no Computer TCC. The App-side `preview media (WebRTC, Phase 2)` box is realized as the capture/encode half; a Swift libwebrtc peer was infeasible to vendor, and the daemon-side peer is the exact pattern already proven on the real ChatGPT host by the [independent-peer spike](phase2-independent-mac-peer.md).

## Implemented surface

- Host IPC `computer.preview_start / preview_frame / preview_event / preview_stop` (schema `computer.json`/`methods.json` updated; frames ride the response binary attachment; `preview_frame` is a bounded long-poll).
- App: `PreviewStreamer` — continuous ScreenCaptureKit stream (1280-wide, 12 fps, cursor included) → VideoToolbox real-time H.264 (Main, 2.5 Mbps, keyframe every 60 frames) → Annex-B samples staged with a semaphore (memory-only, bounded 30-sample queue). Engine handlers route remote events into the arbiter: `pause` (suspend, no hold), `takeover` (`controller = human(remote)`, epoch invalidated, human hold cleared), `resume_agent` (human actor via the remote control grant; suspends active human control first, then fresh-observation resume — the model path can never reach it), `stop` (emergency-stop semantics → human hold), `link_lost` (controller → none, never agent), `input` (admitted only while `controller = human(remote)`, per-event live validation identical to the agent path, truthful `events_posted`).
- Daemon: preview broker — trust gate identical to computer verbs (durable ownership + native grant + engine connection), capability (10-min TTL, hashed, one offer, nonce bound on first signal only), pion H264 track + widget-created `control` data channel, frame pump, sanitized status (no SDP/addresses), link-loss handling.
- MCP: `preview_view` (model-callable UI bootstrap, capability only in `_meta`), app-only `preview_signal` / `preview_status` / `preview_stop`; bilingual live-desktop widget resource `ui://codebridge/live-desktop-v1.html` (video, latency/frames via getStats, Pause / Take over / Resume agent / Stop, receive-only transceiver).

## Defects found and fixed by the live run

- **M3D-1 — headless control channel:** the broker created its own `control` DataChannel; since the widget (offerer) creates the channel, the daemon's channel was a second negotiated stream nobody read — control messages never reached the arbiter. Fixed with `OnDataChannel` (label-gated).
- **M3D-2 — no frames delivered:** ScreenCaptureKit does not retain the `SCStreamOutput` object; the inline-created output deallocated immediately and `startCapture` still returned success. Fixed by retaining the output for the stream lifetime.
- Earlier the same live session also exposed the launch-attribution rule: running the App binary from a developer shell loses the Launch-Services TCC attribution (Screen Recording denied), while `open` retains it — recorded again as operator guidance.

## Observed verification (isolated, production untouched)

Topology: launchd `com.codebridge.m3e2e` at `/tmp/cb-m3/e2e` (schema 10, tunnel disabled, external signed daemon), signed App in `--desktop-host` mode (TCC all granted), MCP client as local_mcp. Production App/Daemon/tunnel/store were never modified; the production App was restored to `--runtime-only` and its health re-verified (schema 8, tunnel on, guard safe, sessions 6 / runs 0 / approvals 0).

- Grant + `computer_start` (control) + `preview_view` → real stream started: `1280×830@12 H264` (real display geometry), capability delivered only in result `_meta` (verified on the wire).
- Separate WebRTC peer (Go/pion, the same signaling a widget performs — offer over `preview_signal`, answer from `_meta`, receive-only transceiver): **connection + ICE connected; 2,477,283 bytes / 2132 RTP samples received; App-side encoder staged ~12 fps (observed in-stream IDR/SEI/P NAL units).** Link teardown at `stop` observed on both peers.
- **Control arbitration on the real Mac (data-channel replies + durable state):** `pause` → controller none, epoch 1; `takeover` → **controller `human`, channel `remote`, epoch 2** (agent path excluded); `resume_agent` → accepted, controller none, epoch 3 (fail-closed before the fix — resuming from active human control was refused, never silently agent); `stop` → epoch 4, final durable state `suspended` with `human_hold=true` (resume is human-only).
- Automated: `go test ./...` all packages PASS; `go test -race ./internal/daemon` PASS; `swift test --package-path desktop/macos` 73 tests, 0 failures; new broker tests cover trust gating (approval_required without grant, scope denial for control over observe-only), capability binding/nonce/expiry/lifecycle and the two-resource discovery surface.

## Remaining gates (honest boundaries)

- **Real ChatGPT widget host: not exercised** (no connector-mounted session — the same external gate as M1/M2). The bilingual widget HTML and its `_meta` contract follow the host-proven spike pattern; real-host rendering/CSP/ICE remain the Phase 2 entry-gate items.
- **Browser-decode proof: not claimed.** The managed headless Chromium bundle would not load the local harness page in this environment (page fetch never observed), and the throwaway dump's FU-A reassembly was imperfect, so a clean ffprobe decode of the dumped stream is not claimed. The encoded H.264 transport itself is proven by bytes/samples/connection state above; native WebRTC depacketization is the browser's job.
- STUN/forced-TURN, Desktop/Mobile hosts, actual widget latency and backpressure remain OPEN (unchanged from the Phase 2 entry gate).
