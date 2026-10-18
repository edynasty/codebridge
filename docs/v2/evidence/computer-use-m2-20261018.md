# M2 Computer Use candidate — 2026-10-18

Status: **trust-gated real-Mac Observe→Action→Observe with physical-takeover preemption PASS (live evidence below); not deployed.** Production remains `f5a618c`, schema 8, Runtime Only.

## Product and authority contract

Desktop access now requires one durable, principal-bound native Computer grant (`native_computer_trust_grant`) created only by the signed same-user owner App over Host IPC. macOS TCC stays an independent App-owned prerequisite. Without a live grant every computer verb fails closed with `approval_required`; a grant whose scope does not cover the request (observe-only, wrong display) is a hard `permission_denied/native_computer_scope_denied`, never a silent approval fallback. Trust status is principal-scoped: an owner sees only the grants of the caller class they asked about.

Schema v10 adds the `native_computer_grants` table (create/list/live/revoke, journal event `native_computer.grant.*`). The App gains a bilingual Desktop Access window (grant observe / grant control with explicit confirm dialogs, revoke, permission summary, live session table with human-hold state, resume-after-fresh-view and emergency stop).

## Defect found and fixed by this acceptance

**M2D-1 — the production preemption tap never delivered events.** `TapMonitor` attached its CFMachPort source to a dispatch-queue thread's run loop via `queue.async` and never ran that run loop, so listen-only tap callbacks never fired: real external input moved the cursor but never preempted agent control (live-observed: session stayed `active/controller=agent` after a foreign-process event). Fixed by servicing the tap on a dedicated thread that enters `CFRunLoopRun()` for the monitor's lifetime (stop disables the tap and stops the loop). A live regression test (`TapMonitorDeliveryTests`) installs a real tap, posts one unmarked event and asserts preemption — it times out on the old design and passes in 0.05s on the new one. The standalone probe never had this defect because it runs its run loop explicitly.

Also corrected native-input semantics found in review: letter keycodes now follow the physical ANSI layout (the old a=0..z=25 map typed wrong letters after `e`), `type` posts real Unicode text events (grapheme-cluster-safe, ≤20 UTF-16 units per chunk) instead of pretending ANSI keycodes are Unicode, `keypress` composes real modifier flags, double-clicks carry click-state 1→2 with correct right/middle event types, and injection results report the true posted-event count (0 ⇒ not accepted) instead of a hard-coded 1.

## Observed verification (isolated, production untouched)

Topology: launchd LaunchAgent `com.codebridge.m2e2e` at `/tmp/cb-m2/e2e` (schema 10, tunnel disabled, `-app-team-id HXAV5ALQQG -app-bundle-id com.codebridge.app`), daemon binary installed as a physically external standalone binary (the bundled topology is refused), signed App (Apple Development `tangxingpeng@hotmail.com (QC2AU8UDY6)`, Team `HXAV5ALQQG`, `com.codebridge.app`) launched via Launch Services in `--desktop-host` mode with `CODEBRIDGE_HOSTIPC_SOCKET` override, MCP client over the daemon's Unix-socket Streamable HTTP ingress (local_mcp class, no bearer).

- Pre-verification: App reports `environment=available`, screen/accessibility/input-monitoring all granted; daemon TCC guard `safe=true`; store schema 10.
- No grant → `computer_start` fails closed `approval_required` (pending approval `apr_492db325aed3`).
- Owner grant via the signed App CLI (`native_computer_trust_grant`, local_mcp, can_input, `*` displays): grant `ncg_a1561f0aa344152a…` created; principal `uid:501:local_mcp`.
- Under the grant: `computer_start` → `cmp_…` starting/controller none; observe → real SCK frame (`image/png`, 1.9 MB, 1800×1169) with cursor; act attempt 1 refused `controller_changed` (acquire advanced the epoch — correct fail-closed); fresh frame at epoch 1; **the move (900,500): `accepted=true, events_posted=1`; re-observe cursor exactly (900, 500)** — pointer displacement is observable proof the injection landed.
- **Physical takeover (foreign-process unmarked input, the phase-0c external-synthetic equivalent): cursor moved 900→901 and the session suspended `controller=none, epoch 3`; subsequent `computer_action` refused `invalid_state/human_hold`, observe refused `not_active`** — resume is human-only by design.
- Owner stop while suspended → closed; journal per session: `computer.session.opened / .observed ×n / .state.updated / .action / .session.suspended (preemption) / .session.closed` on `computer:cmp_…` streams.
- Grant revoked via the signed owner CLI (`revoked_at` set, reason `signed_owner_app`); `computer_start` afterwards fails closed `approval_required` again.
- `go test ./...`: all packages with tests PASS. `go test -race` (daemon 242.9s, runtime 87.8s, hostipc 1.6s): PASS. `swift test --package-path desktop/macos`: 73 tests, 0 failures (includes new injector-mapping and tap-delivery regression tests).
- Signed candidate verified strict/deep; embedded daemon payload `com.codebridge.daemon/HXAV5ALQQG` signed as the App's expected peer.
- Production re-verified after cleanup: schema 8, tunnel configured, guard `safe=true`, sessions 6 / runs 0 / approvals 0 unchanged, production App back in `--runtime-only`. No production file, App, Daemon, Tunnel, schema, grant or permission was changed; no TCC reset or permission request occurred at any point.

## Remaining gates

- A live TCC-revocation run would change system permissions and is gated on explicit operator confirmation; the fail-closed `permissionRevoked` path (tap disabled → suspend-all) is covered by design and the tap-delivery test.
- This ChatGPT session has no CodeBridge MCP connector mounted, so ChatGPT-origin calls of the computer tools are not claimed (same external gate as M1).
- Click/type/scroll/drag remain live-unexercised (exposure discipline: one harmless move per acceptance run), covered by unit tests and per-event validation.
