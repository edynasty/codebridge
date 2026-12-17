---
name: codebridge-desktop
description: Observe the connected Mac display, use authorized Computer controls, or open a live preview. Use when the current AI client surface supports the requested view or interaction.
---

# Computer Use and live desktop

The connected Mac remains the execution host. Live preview and Computer UI availability can vary by client (ChatGPT, Gemini, Muse, etc.); report a surface limitation precisely rather than treating the entire plugin as desktop-only.

1. Run `health` and `computer_displays` to check the signed desktop host, permissions, and actual display IDs. Do not claim the screen is visible until a real observation or decoded preview is confirmed.
2. Find a suitable owned project Session with `session_list` and reuse it when possible. If none exists, use `session_open` with the exact registered `project_id`; do not invent a project or session. Call `computer_start` with the exact `target_display_id`, explicit `input: false` for observation-only work, and a stable `idempotency_key`. Desktop Access is a separate persistent authorization; Shell and Files grants never authorize Computer.
3. Call `computer_observe` with the returned `computer_session_id`. Its metadata and native image are separate content blocks; use the image to inspect the screen. Input requires an input-authorized session and a fresh `frame_id`. If an action reports a stale frame or controller change, observe again before acting. Never bypass human preemption or local safety guards.
4. For a real-time view call `preview_view` with `computer_session_id` and `control: false` unless the user explicitly requests and authorizes remote control. A successful MCP result proves only widget bootstrap; distinguish it from WebRTC ICE connection and decoded frames.
5. The live preview capability is single-use and nonce-bound. If another desktop or mobile widget encounters `preview_nonce_mismatch`, never replay the same offer or disable nonce protection. The app-only `preview_handoff` callback may let the user select **Watch on this device**, revoking the earlier view-only peer and minting a fresh capability after renewed ownership checks. It does not transfer input authority or enable simultaneous viewers. If the callback is unavailable on that client, request a new authorized preview.
6. Pause, Take over, and Resume require an input-authorized control preview. In view-only mode, **Stop** closes only the protected video stream; close the owning ComputerSession separately with `computer_stop`, supplying its `computer_session_id` and a stable `idempotency_key`, when requested. Never claim a widget callback worked without host evidence.
7. Verify `computer_status` after actions and `computer_stop` after cleanup. Distinguish a closed ComputerSession from a closed preview stream, report any live session, and avoid reproducing sensitive desktop content.

Remote Pause or lost Widget control can be recovered by an authenticated input-enabled Widget using **Take over** or **Resume agent**, with a fresh preview/observation. A physical local takeover or Emergency Stop requires release from the Mac; the Agent cannot clear it. After App/daemon restart, create a new owned ComputerSession; old sessions carry no restored input authority. `computer_status` diagnoses the state and `computer_stop` remains available to the owner after authorization revocation.
