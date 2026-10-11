# Phase 0 — widget WebRTC feasibility evidence

## Assumption

RTCPeerConnection and UI-only MCP signaling work inside real ChatGPT widget sandboxes on Web, Desktop, Mobile; CSP and ICE support STUN/TURN as needed.

## Environment

2026-10-02; macOS 27.0 arm64; actual local widget HTML in managed Chromium. ChatGPT.app exists in /Applications. No authenticated developer-mode ChatGPT widget or mobile device/test session was available through the exercised tools.

## Commands / steps

Opened `file:///Users/tangxingpeng/IdeaProjects/me/codebridge/internal/approvalspike/widget.html`, observed actual controls, clicked Test widget WebRTC, waited for data-channel message, captured screenshot, closed tab.

## Observed result

Local two-peer RTCPeerConnection offer/answer and data-channel payload succeeded:

```json
{
  "rtc": "local data channel passed",
  "signaling": "unavailable: not a mounted approval widget",
  "host": "not ChatGPT widget",
  "stun": "not tested",
  "turn": "not tested",
  "csp": "actual host CSP must be checked on each ChatGPT surface"
}
```

The served resource declares `_meta.ui.csp.connectDomains=[]` and `resourceDomains=[]`; there are no external requests in the local experiment. `phase0_signal` requires the widget-only token and bounds SDP to 64 KiB. It is an SDP transport probe, not a media service or ComputerSession.

| Surface / check | Result |
| --- | --- |
| Local Chromium data channel | PASS (local only) |
| ChatGPT Web widget | NOT TESTED — authenticated developer-mode widget unavailable |
| ChatGPT Desktop widget | NOT TESTED — no configured tunnel/widget session |
| ChatGPT Mobile widget | NOT TESTED — no actual device/session |
| ChatGPT CSP / connectDomains enforcement | NOT TESTED |
| Real UI-only signaling | NOT TESTED |
| STUN | NOT TESTED |
| TURN | NOT TESTED |

## Conclusion

**DEFERRED for Phase 2 only**, as explicitly gated by the frozen roadmap. This is not a ChatGPT WebRTC PASS and does not waive Phase 1 approval-only acceptance. No complete Live Computer or media transport was implemented.

## Architecture impact

No evidence that widget WebRTC is impossible. Conditional frozen fallback remains **stateless rendezvous relay**, only if real widget/signaling infeasibility is demonstrated. No Manager is introduced.

## Follow-up

Run the actual widget on each supported ChatGPT surface; record host/app versions and enforced CSP. Test configured STUN and TURN on restrictive networks with real signaling. Inaccessible prerequisites leave the gate BLOCKED; the frozen stateless rendezvous fallback is eligible only after actual widget WebRTC or tool-based signaling infeasibility is demonstrated, not merely because testing is unavailable.

## Phase 2 entry-gate investigation — 2026-10-11

**ENTRY_GATE: BLOCKED. No Phase 2 feature implementation.** Investigation baseline: local `main` at `5574b1cebafe59db589290cf1482a40a944be351`; evidence branch `phase-2-widget-media-entry-gate`. Phase 1.6 remains FROZEN; P26 remains PARTIAL, production Developer ID Application Keychain proof OPEN / RELEASE, P26 TCC / Local Network / prompt classification OPEN. No production installation, account/connector change, approval, TCC grant, credential rotation or fallback implementation occurred.

### What existing evidence actually establishes

- The 2026-10-02 experiment above proves two peers in one standalone Chromium HTML page can exchange offer/answer and a data-channel sentinel. It does not establish ChatGPT iframe sandbox/CSP, a Mac-to-Widget peer, NAT traversal, STUN or TURN.
- `internal/approvalspike/widget.html` uses `iceServers:[]`, two browser-local peers and optional `window.openai.callTool('phase0_signal', ...)` to echo only the offer. ICE candidates are exchanged locally; the answer is not transported through MCP. `probe.go` bounds SDP to 64 KiB and requires an unexpired `_meta` token/widget binding. This is acceptance instrumentation, not a media engine or a complete bidirectional native-peer signaling proof.
- [Phase 0 approval](phase0-widget-approval.md) and [Phase 0B tunnel](phase0b-tunnel-widget.md) recorded unavailable authenticated UI at those times. [Remote approval engineering](remote-approval-e2e-20261004.json) proves LIVE_LOCAL UDS/Policy/token/scope/replay boundaries, not actual Widget calls.
- [2026-10-05 real ChatGPT milestone](remote-e2e-live-20261005.json) proves real remote tool invocation and records a custom-MCP approval error-result path that did not render a Widget (`widget_attempt_live`). It does not prove RTCPeerConnection was denied. Its caller-class narrative is internally qualified by its authentication findings; it is not treated here as an unqualified ingress-authentication proof.
- Current source exposes the production approval-only resource/UI tools, not media signaling. `TunnelSupervisor` supervises the UDS MCP ingress using a per-launch bearer and protected control-plane key-file reference. Targeted source search found RTCPeerConnection only in the Phase 0 HTML probe, not a shipped preview/WebRTC peer. No production media subsystem is inferred from capture/Computer support.

### Fresh checks and outcomes

Native macOS 27.0 arm64 environment; no fake host bridge, local HTML substitute, UA emulation or injected Widget was used for host acceptance.

| Check | Executed result | What it does not prove |
|---|---|---|
| Existing user's Chrome relay, targeted `chatgpt.com`, no navigation | `browser.open` timed out after 30 s; no managed tab adopted | Does not establish whether the user's real Chrome is logged in |
| Managed Chromium `https://chatgpt.com/`, then `/plugins` | Real Log in / Sign up UI; plugin page visually verified; frame enumeration showed only its top-level document | No authenticated developer/custom-plugin Widget; top-level JS/CSP is not Widget JS/CSP |
| Actual Platform tunnel settings | Redirected to `/login?next=%2Fsettings%2Forganization%2Ftunnels`; observed email/Continue form | No authenticated workspace/tunnel selection through this browser |
| Local LaunchAgent, presence-only configuration | `launchctl print` succeeded; daemon PID 6153 running. Plist environment references tunnel binary, ID, API-key file and per-launch token. Protected key file exists, nonempty, mode 0600 | Credential presence is not current control-plane authentication or correct workspace association |
| Existing tunnel health | `curl --max-time 5 --unix-socket '<CodeBridge>/run/tunnel-health.sock' http://localhost/healthz` returned `live`, exit 0 | Liveness is not a real ChatGPT invocation, Widget render or ICE proof |
| Actual installed daemon MCP inspection | Bearer-authenticated UDS `initialize`, `tools/list`, `resources/list` each HTTP 200. Server CodeBridge/dev; approval_decide/approvals_pending advertise `ui.visibility=[app]`; resource `ui://codebridge/approval.html`, MIME `text/html;profile=mcp-app`; no phase0_signal/media/preview tool advertised | Local tool metadata is not host enforcement or a UI-only call from ChatGPT; installed daemon is not claimed to be the current frozen build |
| Desktop availability | `/Applications/ChatGPT.app` plist: bundle `com.openai.codex`, version `26.1007.21159`, build `20052` | Installed bundle/version does not prove supported Widget rendering; no accessible authenticated native Widget/debug attachment was available |
| Mobile availability | `xcrun devicectl list devices`: paired available physical iPhone 15 Pro Max. `device info apps --device <paired-device>` exit 0, no ChatGPT/com.openai match reported | Device presence is not a ChatGPT session; no actual iOS Widget tested. Android unavailable to this investigation |
| Probe regression | `go test ./internal/approvalspike/ -count=1 -v`: PASS, token boundary, missing binding/expiry and concurrent consumption | These three tests are not real signaling/host/CSP/STUN/TURN tests |

The installed key/tunnel configuration is present: the earlier credential-absence result must not be copied as the current blocker. No key or bearer value was printed or committed. The current blocker is accessible authenticated Widget rendering and host invocation, followed by unexecuted real ICE connectivity. Investigation-owned Web tabs were closed; no existing user tab was navigated or closed.

### Host and connectivity gate matrix

| Required evidence | Web | Desktop | Mobile |
|---|---|---|---|
| Authenticated UI-capable plugin renders the actual probe | BLOCKED: accessible browser logged out; relay timed out | BLOCKED: no accessible authenticated native Widget | BLOCKED: paired iOS device, no ChatGPT app match/session; Android unavailable |
| Constructor/offer/answer/data channel inside enforced Widget sandbox/CSP | NOT RUN | NOT RUN | NOT RUN |
| UI-only tool call and `_meta` delivery through real connector | NOT RUN | NOT RUN | NOT RUN |
| Both directions of gathered-candidate signaling to a separate peer | NOT RUN | NOT RUN | NOT RUN |
| Direct/STUN and forced TURN relay on representative/restrictive networks | NOT RUN | NOT RUN | NOT RUN |

No supported surface is newly declared PASS or permanently UNSUPPORTED. The historical custom-MCP error-result rendering failure is a narrow observed path failure, not proof that all current UI-capable plugins fail. A Web-only result cannot waive native Desktop/Mobile acceptance.

### Primary-source cross-check, not execution proof

Retrieved 2026-10-11: [Connect/test](https://developers.openai.com/plugins/deploy/connect-chatgpt), [Add UI](https://developers.openai.com/plugins/build/chatgpt-ui), [reference](https://developers.openai.com/plugins/reference). The Apps SDK URLs redirect to these plugin docs. They document UI-capable MCP plugins, iframe rendering, `ui.resourceUri`, UI `tools/call`, optional `window.openai.callTool`, model-hidden result metadata and `ui.visibility`. `connectDomains` is documented for fetch/XHR, not as an empirical guarantee that ICE/STUN/TURN or RTCPeerConnection works in every host. Actual sandbox attributes, response CSP/Permissions-Policy and violation events must be recorded on the real frame. The attempted `/plugins/deploy/testing` documentation URL returned 404 and contributes no acceptance evidence.

These docs make current UI-capable registration/metadata refresh the next legitimate surface to test; they neither retroactively erase the historical rendering failure nor prove current WebRTC compatibility. No exact Web/Desktop/Mobile WebRTC support/version guarantee was established by this investigation.

### Decision and fallback boundary

**WebRTC approach: still a feasible candidate, unvalidated in the required host, not disproven.** Frozen architecture §12/F9 remains unchanged. **Stateless rendezvous fallback: NOT JUSTIFIED / NOT SELECTED.** Missing login/debug access, untested credentials, missing TURN provisioning or network-specific ICE failure are not demonstrated Widget WebRTC/tool-signaling infeasibility. First distinguish UI resource rendering/configuration, UI-only routing, SDP delivery and ICE transport failures. A mailbox cannot be assumed to repair an absent iframe or a disabled RTCPeerConnection API.

MCP remains the Policy authority for grants and session/controller changes. `ui.visibility` is not authentication: the server must validate short-lived view/control authority delivered only in `_meta`, bound to ComputerSession and Widget instance where supported. Media/data-channel connectivity grants no new Policy authority. Live video stays out of model context; model control does not depend on WebRTC; loss of remote human control becomes controller none, never automatic agent resume. TURN is transport, not a Manager or Policy service.

### Smallest next sequence

1. **Finish the entry proof before features:** obtain authorized authenticated Web/desktop/mobile UI-capable plugin sessions connected to the user's existing tunnel; verify workspace association and refresh/discover the existing resource. Do not expose the raw bearer in connector settings or weaken authentication to obtain a render. Use the existing no-grant probe in an isolated, explicitly enabled acceptance deployment; do not repurpose production approval tokens as media grants.
2. **Real Widget smoke:** per exact host/app version, record the actual iframe sandbox/response CSP/Permissions-Policy, feature-detect the real bridge and RTCPeerConnection, create offer/answer, and deliver a distinctive non-secret data-channel sentinel. Exercise a fresh Widget-only token, UI-only signaling and metadata hiding. Record missing/wrong/expired/replayed authority and host-supplied Widget identity availability. Do not fake `window.openai` or count a top-level/local-page success.
3. **Separate-peer connectivity proof:** use a harmless acceptance-only Mac peer, no capture/input. Carry offer and answer with gathered ICE candidates in both directions through the UI-only tool; retain bounded lengths/state/error codes rather than SDP/IPs/secrets. Verify selected candidate-pair type, connection state, bidirectional sentinel delivery and timeout/error. The current echo probe alone is insufficient.
4. **ICE matrix:** configured STUN, direct paths, a separate/restrictive NAT network, forced `iceTransportPolicy=relay` with operator-provisioned TURN and locally minted short-lived credentials, and network-denied/credential-expiry cases. Record actual relay selection; same-host/no-ICE-server success proves neither STUN nor TURN. No TURN server/credential configuration was established or exercised here. Bound CSP allowlists to observed requirements, do not add wildcard domains speculatively.
5. **Only after entry PASS:** implement one view-only slice: daemon-issued/revocable view grants, UI-only session-bound signaling, App-owned peer/media from the existing capture pipeline, Widget display and hidden/pause/backpressure behavior. Keep MCP model operation independent of preview loss; test stop/revoke/restart and credential expiry. This sequence is a handoff, not implementation authorization from this BLOCKED run.
6. **Then separate takeover slice:** control grants and remote-human data channel into the existing arbiter, Pause/Take over/explicit Resume/Stop, link-loss controller none, epoch/geometry invalidation, physical preemption and no simultaneous agent/human dispatch. Never widen remote_human approval scopes. No Phase 3/RunManager/browser_executor dependency.

Close the entry gate only with actual supported-host and representative connectivity evidence. If a genuine host/tool infeasibility is demonstrated after correct setup, record that exact failure before separately evaluating the frozen stateless fallback; do not deploy it in this pass. Phase 1.6 release gates remain separate and OPEN.

### Validation and repository scope

After the evidence/roadmap edits, `go test ./internal/approvalspike/ -count=1 -v` and `go test ./internal/daemon/ -run '^(TestApproval.*|TestProbeMCPPassesArgsAndReturnsMeta|TestTunnel.*|TestControlPlane.*)$' -count=1 -v` passed; `git diff --check` and `git diff --cached --check` passed. These are local regressions, not host media acceptance. Changes are limited to this evidence and English/Chinese entry-gate wording; no Go/Swift/Widget/Tunnel/media implementation changed. Full/native Phase 1.6 regression results remain the previously accepted integration evidence, not a newly claimed run in this investigation. Protected build-app.sh/AppIcon.icns retain their pre-investigation checksums and remain uncommitted. No push, amend, fallback implementation or Phase 3 work.
