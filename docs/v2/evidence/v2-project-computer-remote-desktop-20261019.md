# CodeBridge V2 final delivery evidence — 2026-10-19

Production functional source: `7215c0142a0fa53385f14484bd6cc84fc7c37794`. The final Apple Development-signed bundle is built from the repository HEAD containing this evidence record, so the deployed bundle and daemon report that same HEAD via `CFBundleVersion`, MCP server metadata and `health.daemon_version`. `/Applications/CodeBridge.app` embeds the byte-identical daemon payload installed at `~/Library/Application Support/CodeBridge/bin/codebridged`.

## Product acceptance

| Module | Implementation | Automated verification | Real environment |
|---|---|---|---|
| Project Management | Project add/list/get/rename/remove; Session list/open/archive; durable ownership and path-bound authorization; native macOS project window and folder picker | Go project-management tests and complete Go suite pass | Production MCP listed the registered CodeBridge V2 project and opened an owned Session; roots reported availability/writability |
| Computer Use | Signed-App ScreenCaptureKit observation, CGEvent input, fresh-frame/epoch validation, app scope, human preemption, resume and emergency stop | Complete Go suite: 22 packages pass; complete macOS suite: 75 tests pass | `health.computer.reporting=true`; two real displays enumerated; real 1800×1169 frame captured; TextEdit move/click/type/double-click/drag/scroll/⌘Z/⌘W accepted and visually observed; no-save close completed; stop returned closed |
| Remote Desktop | Shared ComputerSession/InputArbiter; ScreenCaptureKit → VideoToolbox H.264 → Host IPC attachment → Pion WebRTC; Widget Pause/Take over/Resume/Stop | Preview lifecycle, ownership, codec-negotiation and widget tests pass in complete suites | Direct stream decoded 79 frames at 1184×768; forced TURN connected with relay candidates and decoded H.264; final production policy restored to `all`; Widget takeover, remote input, resume and stop exercised; stale ComputerSessions cleaned to zero |
| ChatGPT native integration | `preview_view` MCP App resource plus UI-only signaling/status/stop tools; capability remains in result metadata only | MCP schemas, trust/ownership and capability-binding tests pass | Tunnel reports running and production tool path is live. Native ChatGPT host rendering remains externally blocked because the OMP Chrome relay extension is not connected; local real Widget/WebRTC acceptance is complete and is not presented as native-host proof |

## Remote Desktop defects fixed

- Serialized Host IPC attachment requests so observe/action/preview cannot race one attachment slot.
- Preview lifecycle no longer reports false controller transitions that caused daemon rejection and engine teardown.
- Frame pump now terminates on real engine errors and starts only after WebRTC reaches `connected`.
- Correct keyframe detection uses `kCMSampleAttachmentKey_NotSync`; keyframes include SPS/PPS.
- Pion advertises only the VideoToolbox H.264 Main profile actually sent (`profile-level-id=4d001f`, packetization mode 1, PT 117).
- Preview dimensions stay inside H.264 Main Level 3.1 macroblock limits.
- Persistent App diagnostics cover capture, encoder, sample consumption and non-self input preemption source metadata.
- TURN server capacity increased to prevent allocation 486 under simultaneous peers.

## TURN deployment

- Host: `45.202.240.63`, coturn 4.18.0 at `/opt/codebridge-turn/4.18.0`.
- Service: `codebridge-turn`; TCP/UDP 3478; UDP relay range 61000–61063.
- Limits: `user-quota=16`, `total-quota=48`, `max-bps=4194304`, `bps-capacity=67108864`.
- Forced relay proof: both peers exposed relay candidates, ICE/peer state connected, H.264 codec bound, browser decoded a real 1184×768 frame stream. A 500 kbps static profile decoded but degraded under the observed high-loss trans-Pacific path; production selects direct/STUN first and retains TURN fallback.

## Commands exercised

```bash
go test ./... -count=1
swift test --package-path desktop/macos
make build-daemon VERSION=<full-commit-sha>
desktop/macos/Building/build-app.sh --sign-identity 'Apple Development: …' --team-id HXAV5ALQQG --daemon "$PWD/bin/codebridged" --build-number <full-commit-sha>
codesign --verify --deep --strict /tmp/cb-v2-7215c01/CodeBridge.app
```

## Remaining external condition

OMP browser relay returned: extension never connected; install/reload the relay extension and ensure its toolbar badge is on before a native ChatGPT-host rendering replay. This does not affect the production tunnel, native MCP catalog, signed desktop host, Computer Use, or independently rendered real Widget stream.

Operational security: rotate the VPS password and Jenkins token that appeared in earlier execution transcripts.
