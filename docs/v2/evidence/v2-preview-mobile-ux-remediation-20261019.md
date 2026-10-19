# CodeBridge V2 Preview/Widget Remediation — 2026-10-19

## Scope

Branch: fix/v2-preview-mobile-plugin-20261019 (isolated worktree).
Production baseline: 60f4becaf096c25091bd413a4c0021bac1bd6c2e.
No production service restart, App replacement, remote push, credential change, or user input.

- Added fullscreen and exit through ChatGPT requestDisplayMode, declared inline/fullscreen modes, and mobile-responsive layout.
- Added view-only Stop using protected UI-only preview_stop even with a disconnected DataChannel. Closing preview does not close the underlying ComputerSession.
- Added explicit Watch on this device handoff for preview_nonce_mismatch and offer_replay. This revokes the old view-only peer, rechecks caller ownership and desktop grants, and issues a fresh nonce-bound capability. It is an intentional handoff rather than concurrent multi-viewer streaming. Input authority cannot be transferred.
- Improved control-button gating, error feedback and WebRTC stats timer cleanup.
- Suppressed empty CodeBridge activity card on normal successful calls; genuine approval, refusal and completion watch remain visible.

## Verified evidence

- Complete Go test suite: PASS after preview and handoff changes.
- New handoff test: PASS for ownership refusal, old capability revocation, nonce replay refusal, view-only stop and ComputerSession preservation.
- Approval Widget tests: Bun 13/13 PASS.
- Preview Widget JavaScript: Bun browser syntax compilation PASS.
- Swift tests: 74/75 PASS. TapMonitorDeliveryTests fails because the test runner has no Input Monitoring TCC permission; no bypass was used.
- Staging signed macOS App bundle and deep strict signature check: PASS. Output path /tmp/codebridge-v2-final-staging/CodeBridge.app.
- CodeBridge Plugin Skills 1.0.2: updated; six Skills present and desktop/agent instructions verified.

## OPEN release gates

1. Authorize production deployment with rollback and existing TCC identity preserved. Rebuild from final commit so bundle, daemon and health version hashes match.
2. Verify actual ChatGPT Chrome and iPhone Widget playback. On iPhone, select Watch on this device and verify decoded frames, revoked former viewer and fresh nonce. Confirm app-only preview_handoff is callable from Widget but hidden from model tools.
3. Verify real fullscreen, stop while DataChannel is closed, permissions gating and no leaked ComputerSession; test TURN fallback.
4. Rerun Input Monitoring-dependent Swift test in an authorized test process.
5. Complete real Agent and Browser MCP end-to-end acceptance with CodeBridge human grants. Earlier agent_start approval expired with no run; do not assert a live pass.
6. Change the app-backed plugin logo and listing from App configuration UI. Plugin Creator supports Skills update but rejected App presentation mutations.
7. Legacy CodeBridgeNativeFiles has historical runtime database and credential files, but no active legacy service was observed. Retain until explicit removal and validated V2 independence.
8. Rotate previously exposed VPS password and Jenkins token via their administration interfaces; never record the secret values here.
9. Current ChatGPT CodeBridge app permission is Allow all actions. Select a narrower mode only after user confirmation; daemon-side authorization remains independent.

## Rollback

Keep the deployed /Applications/CodeBridge.app and CodeBridge Daemon, LaunchAgent and runtime data intact pending acceptance. Use existing signed-release backup procedures if release verification fails; do not bypass TCC or overwrite protected worktrees.
