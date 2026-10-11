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

## Real ChatGPT entry follow-up — tunnel liveness versus connectivity

2026-10-11, starting `cb9e420c215e9ca4aadf378dbe8d30d2cfa537af`, branch `phase-2-widget-media-entry-gate`. **Entry gate remains BLOCKED; real Widget acceptance NOT EXECUTED.** User-reported authenticated CodeBridge V2 health result is ground truth: `NOT_FOUND: Tunnel-client has not been seen for 300 seconds.` It was not rerun as a confirmation, and a local success is not substituted for that conversation.

### Established local cause and correction

The existing client's `/healthz` was HTTP 200 `live`, but `/readyz` was HTTP 503. Detailed health showed control-plane degraded/timeouts; recent logs repeatedly reported poll transport failures (timeout/network_error), 30-second poll waits and 35-second deadlines. A running process/local health socket therefore did not establish recent platform polling. The fresh detailed snapshot also reported OAuth discovery failure, MCP not_observed and response-delivery not_observed.

`scutil --proxy` showed HTTP/HTTPS/SOCKS proxy `127.0.0.1:7897`. The LaunchAgent had no proxy setting. A no-credential direct `curl --noproxy '*' --connect-timeout 5 --max-time 10 ... https://api.openai.com/v1/models` failed before TCP/TLS with code 28 at 5.004 s. The same no-credential request through `--proxy http://127.0.0.1:7897` completed TLS and returned expected HTTP 401 in 0.437 s. This isolates the local outbound-route failure, not a rejected runtime API key. Client help confirms the existing `--control-plane.http-proxy` flag; the installed daemon supports `-tunnel-extra-arg`.

Small live configuration correction, outside the repository: `~/Library/LaunchAgents/com.codebridge.daemon.plist` ProgramArguments gained only `-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:7897`. This routes only control-plane HTTPS through the already configured local proxy; local MCP remains the authenticated Unix socket. No global proxy/launchctl environment, API key, tunnel ID, TLS trust, MCP headers, binary/signature, Policy or TCC changes. Before reload, a read-only store check found no nonterminal browser/computer sessions or runs, and only expired approvals.

`plutil -lint` passed. Bootout succeeded; the immediately following bootstrap returned error 5. After verifying the job was absent (launchctl query 113, valid mode-0644 plist), bootstrap succeeded; the transient failure is retained, not described as an uninterrupted restart. Recovery logs show `route_mode=proxy`, `uses_proxy=true`, successful tunnel metadata fetch and normal system TLS trust. At **2026-10-11T08:02:10Z**, control-plane health was **ok/polling**, last_success **08:01:59Z**, consecutive_failures **0**. This is empirical recovery of the configured tunnel's platform polling. It does not verify that the user's ChatGPT app binds that same tunnel or workspace.

An actual local bearer-authenticated MCP health call returned HTTP 200, status ok, caller_class remote_ai, daemon PID **62262**, protocol hostipc/1.1; tunnel state running. Bearer was read only into memory from the protected per-launch file and never printed. This proves the native ingress after reload, **not a call from ChatGPT**. Current configured tunnel ID is unchanged; its binding/workspace is not independently verified through the authenticated UI.

### Remaining readiness and host blockers

- `/readyz` still reports OAuth discovery failure: `oauth discovery invalid metadata from http://localhost: decode protected resource metadata: invalid character 'M' looking for beginning of value`. Detailed health remains live=true, ready=false despite successful control-plane polling. The error does not establish an expired API key or require adding a self-built OAuth ingress. No readiness bypass or OAuth architecture change was made; actual connector auth/discovery must be classified on the accessible real connection.
- Prioritized the existing authenticated ChatGPT browser only, with no URL/navigation and no fresh logged-out profile: `browser.open` with relay target `chatgpt.com` refused because the relay at `127.0.0.1:9224` is **out of date**, explicitly requiring restart under the current OMP version. The user's authentication is not disputed; this process cannot inspect/drive that conversation. No extension/profile/account reset, OS UI scripting or new permission was used.
- The mounted tool inventory contains no CodeBridge connector or interface into the user's authenticated ChatGPT conversation. Actual app binding, target tunnel/workspace, post-correction remote health and metadata refresh/render are therefore unavailable here. No other profile or logged-out browser was repeatedly attempted.
- The installed daemon still has the approval UI tools/resource but no no-grant phase0 signaling probe. No acceptance-only implementation was added merely to stage it behind an inaccessible UI, and approval tokens/grants were not reused as media authority.

### Acceptance status and exact next handoff

| Acceptance | Result this pass |
|---|---|
| User's authenticated ChatGPT tool invocation | Reported 300-second not-seen error preserved; no post-correction remote invocation accessible |
| Configured client platform polling | RECOVERED, successful metadata fetch and last_success after scoped proxy correction |
| Native MCP ingress/health | PASS locally, authenticated remote_ai class; not remote ChatGPT proof |
| Full tunnel readiness | NOT READY: OAuth-discovery metadata failure remains |
| Real Widget render / UI-only bridge | NOT EXECUTED: authenticated relay inaccessible |
| RTCPeerConnection / enforced Widget CSP / Permissions-Policy | NOT EXECUTED |
| Separate-peer bidirectional signaling / STUN / forced TURN | NOT EXECUTED |
| Web / Desktop / Mobile host media acceptance | No new host acceptance; none declared unsupported |

Next: restart the OMP relay under the current OMP version and attach it to the already authenticated conversation; alternatively provide its legitimate mounted connector interface. In that same connection inspect the CodeBridge V2 tunnel/workspace/auth binding, issue harmless health and retain native operation evidence, resolve/classify actual discovery readiness without bypassing normal authentication, refresh UI metadata and render the no-grant probe. Only then enable a narrowly scoped acceptance-only separate peer/signaling probe if the existing installed surface lacks it. Continue the existing ordered host/CSP/ICE proof above; no preview/capture/input or takeover implementation before entry acceptance. **WebRTC infeasibility remains NOT PROVEN; fallback NOT JUSTIFIED / NOT SELECTED.**

Validation: `go test ./internal/daemon/ -run '^(TestTunnel.*|TestControlPlane.*|TestApprovalRequiredResultCarriesTokenOnlyInMeta|TestApprovalToolsAreRemoteAIOnly)$' -count=1 -v` passed, as did plist lint and diff checks. No Go/Swift/source/test change; no newly claimed full or native Phase 1.6 regression run. Production Keychain and P26 TCC/Local Network/prompt gates remain OPEN; Phase 1.6 FROZEN. Protected build-app.sh/AppIcon.icns untouched; no push or amend.

## Working ChatGPT connection and installed-surface synchronization — 2026-10-11

This follow-up supersedes the preceding connection blocker, without deleting its historical observations. The user independently verified **health PASS and ping PASS from the authenticated ChatGPT conversation**, caller `remote_ai`, daemon PID **62262**, tunnel PID **62272**, tunnel running, Host IPC **1.1**, store schema **3**. The daemon PID matches the proxy-corrected native service. The previous 300-second not-seen failure is no longer reproduced; no remote health/ping was rerun merely to confirm the user's evidence. This proves the working platform entry, not Widget rendering or the plugin's complete cached metadata.

### Installed identity versus frozen source

- Installed executable: `~/Library/Application Support/CodeBridge/bin/codebridged`, Mach-O arm64; Go **1.26.5**, VCS **abbe3a41a4aa5023db3cc8faec82a3914fe44241**, `vcs.modified=true`. `dev` is not an adequate release identifier; the exact dirty source patch set cannot be reconstructed from that revision alone.
- `codesign -dvvv --requirements -` reports identifier `com.codebridge.daemon`, Team `HXAV5ALQQG`, **Apple Development**, signed 2026-10-05 02:08:34, CDHash `35f901e66df54aa9124b671b152d022111862a4a`. This is not Developer ID Application production Keychain proof.
- Read-only store inspection found migration ledger **1, 2, 3**. Frozen source at `5574b1c` declares schema **5**. Actual installed MCP tools are `approval_decide`, `approvals_pending`, `browser_navigate`, `browser_start`, `browser_status`, `browser_stop`, `computer_action`, `computer_observe`, `computer_start`, `computer_status`, `computer_stop`, `health`, `ping`. It lacks the frozen P21/P22 observation/action surface and currently advertises no Phase 0 signaling probe.
- The installed approval tools advertise app-only visibility and `ui://codebridge/approval.html`; resource MIME is `text/html;profile=mcp-app`, 2295 bytes, CSP connect/resource domains empty. These local descriptors are verified; ChatGPT's cached tool list, plugin release identity, resource fetch and actual host rendering are not remotely inspectable through this session's mounted tools.
- A full frozen-build deployment would automatically migrate the live store on open. v4 terminates legacy nonterminal browser sessions, retires recognized legacy profiles, quarantines unknown paths, revokes unsafe browser grants and expires pending browser approvals. v5 introduces vault metadata and a stable install ID. The store takes a private `VACUUM INTO` backup including committed WAL and runs SQL migration transactionally. Binary rollback alone is not a database downgrade or a rollback of profile/Keychain side effects. A controlled upgrade needs quiescence, verified backup and a coordinated restore plan, same-identity signed payload through `DaemonInstaller`, and post-install acceptance. **No live migration or binary replacement occurred.**

### OAuth discovery: exact reproduced HTTP boundary

Installed tunnel-client identifies itself as **0.0.15**, source **a390c168ff1b2d14e73a95991c186c6aba3ff5a0**, flavor `runtime-cloudflared`. Its `doctor` command is unavailable (unknown command); `/api/oauth` on its health socket returns HTTP 404. Do not prescribe those unavailable diagnostic interfaces for this installed flavor.

Using the existing protected bearer only in memory, diagnostic GETs with `Accept: application/json` over the native MCP Unix socket returned:

| Request path | Status | Content-Type | Allow | Safe response |
|---|---:|---|---|---|
| `/.well-known/oauth-protected-resource/mcp` | 405 | `text/plain; charset=utf-8` | POST | `Method Not Allowed\n` |
| `/.well-known/oauth-protected-resource` | 405 | `text/plain; charset=utf-8` | POST | `Method Not Allowed\n` |
| `/.well-known/oauth-authorization-server` | 405 | `text/plain; charset=utf-8` | POST | `Method Not Allowed\n` |
| `/mcp` | 405 | `text/plain; charset=utf-8` | POST | `Method Not Allowed\n` |

Source `internal/daemon/ingress.go` attaches the authenticated SDK Streamable HTTP handler as the entire HTTP server handler, not a path-specific router. Thus OAuth well-known GETs incorrectly reach MCP method handling. Matching upstream [resource_meta.go](https://github.com/openai/tunnel-client/blob/a390c168ff1b2d14e73a95991c186c6aba3ff5a0/pkg/oauth/resource_meta.go) derives path-specific then root protected-resource candidates from `http://localhost/mcp`; [discovery.go](https://github.com/openai/tunnel-client/blob/a390c168ff1b2d14e73a95991c186c6aba3ff5a0/pkg/oauth/discovery.go) attempts JSON validation on a nonempty 405 response rather than taking its 404/5xx fallback. This explains the exact `invalid character 'M'` decode error. [URL redaction](https://github.com/openai/tunnel-client/blob/a390c168ff1b2d14e73a95991c186c6aba3ff5a0/pkg/log/url.go) deliberately strips paths: the logged `http://localhost` is an origin, **not evidence of a request to `/`**. First path-specific selection is source-derived, not a captured historical request trace; both exact candidate paths were empirically replayed.

At 08:19Z detailed health remained live=true/ready=false; `/readyz` returned **503** with the same OAuth decode error. This is a discovery/routing contract mismatch, not proof of invalid platform credentials or failed live tool delivery. No ad hoc OAuth server, fake metadata, authentication bypass or readiness suppression was introduced. Any routing correction must preserve ingress authentication and advertise genuine absence where OAuth is not provided; a 404 alone is not claimed to make this client's readiness PASS. Validate the client's optional-discovery contract before a controlled deployment.

### Smallest legitimate Widget entry path

The installed binary already supports **`-widget-spike`** and contains the existing no-grant probe. An acceptance-only instance of that exact installed binary was run with `-no-store -tunnel=false -widget-spike`, private temporary Host/MCP sockets and a private per-launch token file. Its actual authenticated `tools/list` exposed:

- `phase0_approval`: model-callable bootstrap, `ui.resourceUri` and `openai/outputTemplate` bound to `ui://codebridge/phase0-approval.html`.
- `phase0_approval_decide` and `phase0_signal`: `ui.visibility=[app]`, `openai/widgetAccessible=true`.
- Actual resource: `text/html;profile=mcp-app`, **4139 bytes**, empty connect/resource domains. The instance opened no store, started no tunnel, was terminated, and its private files removed. This proves deployable metadata in the installed binary, **not a ChatGPT Widget render**.

Therefore schema-5 deployment is **not necessary merely to render the existing probe**. The smallest next step is an explicitly approved controlled opt-in restart of the existing signed schema-3 daemon with `-widget-spike`, preserving tunnel binding/proxy/auth configuration. No such live restart was performed in this pass. A restart generates the normal fresh per-launch ingress bearer; this must remain synchronized through the existing supervisor, not manual credential rotation. Disable the acceptance flag afterward.

For a directly connected custom MCP plugin, the [supported refresh procedure](https://developers.openai.com/plugins/deploy/connect-chatgpt) is: deploy/restart server → open the existing connection in ChatGPT Plugins → **Refresh** → verify changed tool/resource metadata → start a **new conversation** with the same plugin. Published plugins use continuous review instead; the actual installation type must be checked in the user's existing authenticated UI, not assumed. Invoke `phase0_approval` with no arguments and record the successful result plus actual Widget rendering. This creates no Runtime grant or ComputerSession; do not invoke a production approval tool to manufacture a media grant.

The historical probe's approval token/SDP echo is only bounded acceptance instrumentation and must **not** become media authority. Even if its local two-peer sentinel and UI-only echo pass in ChatGPT, it does not prove separate-Mac-peer bidirectional signaling. A subsequent isolated acceptance peer requires its own short-lived probe capability, both offer and answer transported through the real UI bridge, no Runtime grants, no production signaling relay. Record actual host sandbox/CSP/Permissions-Policy first, then RTC availability, separate-peer sentinel, STUN and forced TURN (with legitimate relay credentials). No source or media feature was added here.

### Results, external prerequisites and validation

**Live ChatGPT connection PASS; Widget media entry gate BLOCKED.** The remaining external action is controlled probe enablement and metadata refresh/invocation in the user's authenticated ChatGPT UI; this assistant has no mounted interface to execute that conversation's UI actions. No unrelated profile, logged-out tab or obsolete OMP relay was retried. Real Widget rendering, UI-only host calls, enforced CSP/RTC, separate-peer signaling and STUN/TURN remain **NOT EXECUTED**. Web/Desktop/Mobile are unvalidated, not declared unsupported. WebRTC infeasibility is **NOT PROVEN**; stateless fallback remains **NOT SELECTED**.

Executed validation:

- Installed-binary identity/help, read-only store ledger, actual MCP `initialize`/`tools/list`/`resources/read`, exact OAuth GET replays, `/readyz` and `/health` diagnostics, and isolated installed-binary probe metadata smoke as described above.
- `go test ./internal/approvalspike/ -count=1 -v`: PASS, all three token/binding/expiry/concurrent-consumption tests.
- `go test ./internal/approvalspike/ ./internal/daemon/ ./internal/runtime/ -run '^(TestToken.*|Test.*Binding.*|Test.*Concurrent.*|TestMCPIngressToolsAndBearerAuth|TestApprovalStateSurvivesAcrossHTTPRequests|TestTunnelArgsUseUnixSocketsAndEnvToken|TestMigrate.*)$' -count=1 -v`: PASS. This also selected existing concurrency tests. Test-process passive TCC preflights emitted `UNSAFE_DAEMON_COMPUTER_PERMISSION` and disabled Computer/spawn; this is not a signed production-process TCC reacceptance or a new grant, and does not close P26.
- `git diff --check` and `git diff --cached --check`: PASS. Protected-file SHA-256 values match the preceding investigation; neither protected file was staged.

Only evidence/roadmap documentation changed. No daemon/plist/account/credential/signing/store changes this pass; no new full Go/Swift or native Phase 1.6 acceptance claimed. Phase 1.6 **FROZEN**, P26 **PARTIAL**, production Developer ID Keychain **OPEN / RELEASE**, TCC/Local Network/prompt classification **OPEN**. Protected build files untouched; no push or amend.

## Real ChatGPT Web render and local RTC acceptance — 2026-10-11

Operator authorization was obtained explicitly before the live change, followed by a separate authorization to keep the acceptance exposure temporarily enabled during this UI interaction. The installation type was confirmed by the operator as **Direct custom MCP**. The only LaunchAgent change was adding `-widget-spike`; the original proxy argument, environment, binary, identity, store, tunnel binding and credentials were preserved. A private mode-0600 exact rollback copy is held at `~/Library/LaunchAgents/com.codebridge.daemon.plist.widget-acceptance.rollback`, original SHA-256 `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`. `plutil -lint`, bootout and bootstrap succeeded. Native health after restart reported daemon **82236**, tunnel **82248** running/restarts=0, schema **3**; all 13 original tools remained and the three opt-in tools/resource appeared. Restart logs recorded proxy routing and successful metadata fetch at 08:45:05Z. No active run/Computer/browser operation or pending approval was found immediately before restart; four logical sessions remained open. No schema migration, new permission or production grant occurred.

The operator then reported these **real authenticated ChatGPT Web** observations; they are accepted as empirical evidence, not rerun through a local substitute. The screenshot was obtained by the operator, but no screenshot file was supplied to this repository/session.

| Check | Actual reported result | Classification |
|---|---|---|
| Custom connection Refresh/new conversation | Successful; `phase0_approval` appears | PASS |
| Remote health | status ok; daemon PID **82236** | PASS, real ChatGPT to restarted native daemon |
| `phase0_approval`, no arguments | Successful | PASS, bootstrap invocation |
| Widget rendering | Visible **Approval transport probe** | PASS, real Web Widget |
| Bridge presence | present | PASS for presence only, not `callTool` success |
| Test widget WebRTC | **local data channel passed** | PASS for two peers inside this actual Web Widget |
| UI-only signaling | **unavailable: not a mounted approval widget** | NOT EXECUTED: client readiness branch skipped |
| Approve/Deny probe | disabled | Client hydration/readiness incomplete |
| Separate Mac peer / STUN / TURN | not tested | OPEN |

No real approval or Computer operation was performed. Web RTC succeeded under the actual host environment, but sandbox attributes, effective CSP/Permissions-Policy headers and private metadata delivery have not yet been captured. Desktop/Mobile remain untested, not unsupported. **Phase 2 entry remains BLOCKED**, WebRTC infeasibility NOT PROVEN, fallback NOT SELECTED. The former lack-of-render blocker has been cleared for Web only.

### Hydration investigation before any fix

Actual live `resources/read` returned 4139 bytes, identical to repository `internal/approvalspike/widget.html`, SHA-256 **50ff2cc8e5ac9e714cf0cd5fdcd42789fe189102d0af7dee92c2116899899507**. Actual `tools/list` still gives `phase0_signal` and `phase0_approval_decide` `ui.visibility=[app]` and `openai/widgetAccessible=true`. They are background UI-call tools; inability to render either independently is not a defect.

- `state()` (lines 9–15) reads `window.openai.toolResponseMetadata`; chooses `mcp_tool_result._meta`, then `call_tool_result._meta`, then outer `_meta`, then the envelope itself; reads the approval ID only from `window.openai.toolOutput.approval_id`.
- `render()` (line 16) caches `active=!!(token && id && host.callTool)`, controls the buttons, and runs initially plus on `openai:set_globals` (line 41). It does not inspect the update event's `detail.globals`. Whether the live host globals were already updated at each event is **not established**.
- The RTC handler re-reads state but gates `phase0_signal` on cached `active` (lines 35–36). The reported unavailable message is initialized locally and retained when that branch does not run. It is **not a server response**, does not mean the Widget is unmounted, and cannot diagnose which readiness field was absent.
- The [official bridge reference](https://developers.openai.com/plugins/reference) documents `toolOutput` as structuredContent, `toolResponseMetadata` as the canonical full result envelope including hidden `_meta`, and updates via `openai:set_globals` with `detail.globals`. No evidence yet supports replacing these with an invented hydration path.
- `probe.go` returns token only in result `_meta`, ID in structuredContent; stores a token hash with five-minute expiry. `authorize` requires matching ID/hash, unexpired token and matching widget ID **when bootstrap supplied one**. Binding is conditional, not proven mandatory on the actual host. Decide consumes the token and reports `grant_created=false`; signal validates but does not consume it, so repeated signaling is permitted until expiry/consumption. Neither path creates Runtime grants. Real-host binding/expiry/decision replay remain untested, not inferred from local tests.

Next requires boolean-only diagnostics from the actual Widget execution context: approval ID present, selected token available, metadata present, toolOutput present, `callTool` function available, computed readiness and cached active, with observer/update/microtask ordering. Never output tokens, IDs, full metadata/event objects, SDP or credentials. A listener attached after load cannot reconstruct initial hydration; record that limitation. No Widget/source fix, production deployment or authentication change is justified yet. Existing probe exposure is temporary under the explicit ongoing-acceptance authorization; restore the exact original configuration and verify remote availability when this interaction completes or is cancelled. Cleanup has **not yet occurred**.

Phase 1.6 remains **FROZEN**; P26 **PARTIAL**; production Developer ID Keychain **OPEN / RELEASE** and TCC/Local Network/prompt classification **OPEN**.

### Boolean-only host diagnostic handoff

Run the following only in the **actual rendered Widget iframe's DevTools execution context**, not the parent ChatGPT page or a standalone local page. Do not expand/dump `window.openai`, `toolOutput`, metadata or event objects. Invoke a fresh no-argument probe before examining current hydration; tokens expire after five minutes. The diagnostic reads state and subscribes to updates only: it does not invoke a tool, change globals, call render, force active, enable buttons or persist any token. Keep only the emitted JSON strings. `event_globals_partial` is a partial update; missing fields there alone are not proof of missing hydrated state. The observer cannot retrospectively report initialization events before attachment.

```javascript
const stopWidgetHydrationDiagnostic = (() => {
  let sequence = 0;
  const start = performance.now();
  function snapshot(phase, globals) {
    const h = globals ?? {};
    const envelope = h.toolResponseMetadata;
    const meta = envelope?.mcp_tool_result?._meta ?? envelope?.call_tool_result?._meta ?? envelope?._meta ?? envelope;
    const record = {
      sequence: ++sequence, phase, elapsedMs: Math.round(performance.now() - start),
      toolOutputPresent: Boolean(h.toolOutput),
      approvalIdPresent: Boolean(h.toolOutput?.approval_id),
      metadataPresent: Boolean(envelope),
      tokenAvailable: Boolean(meta?.approval_token),
      callToolAvailable: typeof h.callTool === 'function',
      cachedActiveObservable: typeof active === 'boolean',
      cachedActive: typeof active === 'boolean' && active,
      computedReady: Boolean(meta?.approval_token && h.toolOutput?.approval_id && typeof h.callTool === 'function')
    };
    console.log(JSON.stringify(record));
  }
  const updated = event => {
    snapshot('event_globals_partial', event.detail?.globals);
    snapshot('window_at_update', window.openai);
    queueMicrotask(() => snapshot('window_after_update_microtask', window.openai));
  };
  window.addEventListener('openai:set_globals', updated);
  snapshot('observer_attached_not_initial_load', window.openai);
  return () => window.removeEventListener('openai:set_globals', updated);
})();
// Detach this observer after collecting the diagnostic:
// stopWidgetHydrationDiagnostic();
```

Validation this follow-up: `go test ./internal/approvalspike/ -count=1 -v` PASS, all three existing token tests. A throwaway JavaScript VM smoke exercised the above diagnostic with initially missing fields and a partial update followed by hydrated globals; it emitted four ordered boolean-only records and no synthetic ID/token values. This proves diagnostic output minimization, **not actual ChatGPT hydration timing**. Live resource identity and app-only descriptors were re-read as above. No production source/test change and no full/native Phase 1.6 regression claimed.

## Real Web UI-only signaling PASS and temporary exposure cleanup — 2026-10-11

The operator reported a **fresh actual ChatGPT Web `phase0_approval`** request with `rtc: local data channel passed`, `signaling: passed`, `host: widget bridge present`, STUN/TURN not tested and actual host CSP still requiring inspection. This is accepted as real host evidence, not rerun through a local substitute. **Web Widget rendering, Widget-local two-peer DataChannel, UI-only `phase0_signal` SDP echo and the token authorization check for this successful invocation are PASS.** The current Widget code requires a non-error signal result with exact SDP equality before reporting passed; its server validates the supplied probe token/ID and expiry. No secret/ID/SDP payload is recorded here.

This clears the earlier client-not-ready symptom on this fresh request without any code correction. It does not establish the cause of the prior hydration failure or initial/update-event timing; no diagnostic records were supplied, and none are invented. Successful authorization does not independently prove expiry rejection, replay prevention or cross-Widget binding. `phase0_signal` remains app-only and non-grant-producing; repeated signaling is intentionally allowed until expiry or decision consumption. No approval or Computer operation was reported.

Remaining acceptance is explicit: independent Mac peer; both directions of SDP and ICE across the real bridge (the existing probe echoes the offer only and exchanges ICE locally); STUN connectivity; forced TURN relay with legitimate short-lived credentials; actual enforced iframe sandbox/CSP/Permissions-Policy; Desktop and Mobile. No unavailable host is declared unsupported. **Phase 2 overall entry remains BLOCKED**, not comprehensive PASS or WebRTC FAIL. Stateless fallback remains NOT JUSTIFIED / NOT SELECTED. Phase 1.6 FROZEN and its open release gates are unchanged.

Cleanup executed under the previously explicit rollback authorization. Read-only activity inspection again found no active runs/ComputerSessions/browser operations or pending approvals. The private rollback hash matched the preflight SHA-256, and parsed configuration differed only by `-widget-spike`. Restored original plist bytes/mode 0644; `plutil -lint`, bootout and bootstrap succeeded. Post-cleanup native MCP health: **ok**, daemon PID **96075**, tunnel PID **96079**, running/restarts=0, schema **3**, runs_active=0, pending_approvals=0. Original 13 tools exactly match; all three `phase0_*` tools are absent; reading the probe resource fails with MCP error -32602. Plist SHA-256 is again `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`. Private rollback sidecar removed after successful restoration. Logs show preserved proxy route and successful metadata fetch at **09:21:12Z** (17:21:12 local).

`/readyz` remains **503**, same OAuth metadata JSON parse error; successful real Widget signaling demonstrated that this defect did not prevent this Web acceptance sequence. It remains separately outstanding, not suppressed or repaired. No binary, signing identity, credential/account, Policy/TCC or frozen source changes. No test-only tool exposure remains. **Post-cleanup real ChatGPT remote health PASS**: the operator independently invoked CodeBridge V2 MCP from the current authenticated ChatGPT conversation and reported status **ok**, daemon PID **96075**, caller_class **remote_ai**, tunnel **running**, store schema **3**, daemon version **dev**. This is actual remote-platform evidence, not local ingress substitution; no redundant health call was issued to confirm it. Temporary Widget exposure and cleanup acceptance are now complete. Cached probe tools must not be invoked after cleanup; Refresh may remove their cached metadata.

Documentation-only follow-up; verification consists of actual configuration lint/restart, native MCP health/tools/resource smoke, configuration hash equality, safe recovery logs and diff checks. No new full Go/Swift/native browser regression is claimed. Protected build files remain unchanged; no push/amend. Phase 1.6 FROZEN; production Developer ID Keychain OPEN / RELEASE; P26 TCC/Local Network/prompt classification OPEN.

## Independent Mac peer local feasibility checkpoint

[Standalone independent-peer implementation, actual Chromium-to-native-process sentinel proof and explicit live deployment proposal](phase2-independent-mac-peer.md) now exist. This is acceptance-only code in an isolated nested module, not a Phase 2 media feature or a frozen daemon change. Local independent-process ICE/DTLS/DataChannel/bidirectional sentinels and teardown PASS; **actual ChatGPT-to-independent-Mac-peer acceptance has not run**. Existing real Widget/local-dual-peer/UI-only echo evidence above is preserved and not repurposed. Live service remains restored; a new explicit authorization is required before the proposed temporary tunnel target change. Phase 2 gate remains BLOCKED; STUN/TURN/CSP/Desktop/Mobile remain OPEN.

Subsequent follow-up: the operator explicitly authorized the documented temporary same-tunnel route. The independent acceptance peer/tools are now live, pending actual ChatGPT execution; native daemon remains schema 3 with its tunnel supervisor temporarily disabled. See the [authorized live deployment record](phase2-independent-mac-peer.md#authorized-live-deployment-follow-up-host-result-pending) for process identities and mandatory rollback. This is not a host acceptance PASS.

## Real Web independent Mac peer acceptance PASS

The subsequent [actual ChatGPT Web independent-peer result and restoration](phase2-independent-mac-peer.md#real-chatgpt-web-to-independent-mac-peer-pass-and-restoration) supersedes the preceding pending state: Mac PID 10337, complete-gathering offer/answer ICE candidates 2/14, Widget and Mac ICE/connection connected, Mac DTLS connected, DataChannel open, bidirectional sentinel and ACK PASS, Widget closure acknowledged. Widget pair host/host/UDP and Mac pair host/prflx/UDP recorded independently. No Trickle ICE proof. Hydration is ready; disabled button after spent=true/running=false is expected.

Actual cleanup independently confirmed acceptance tunnel PID 10338 and peer PID 10337 exit 0, reaped and absent. Private acceptance artifacts and rollback copy removed, exact original plist restored, native daemon PID 24249/tunnel PID 24250, local health ok/schema 3, original 13 tools restored, proxy metadata fetch successful. **Post-restoration real ChatGPT remote health PASS**, independently reported by the operator from the current authenticated conversation: status ok, daemon PID 24249, caller_class remote_ai, tunnel running, schema 3. **Independent Mac Peer Acceptance + Cleanup PASS / complete**. No test-only exposure remains; no redundant peer/health test or further production change occurred.

Phase 2 overall entry remains BLOCKED on STUN/forced TURN, actual sandbox/CSP/Permissions-Policy, Desktop/Mobile and real cross-Widget capability negatives. Existing real host evidence and historical records are preserved; no media subsystem or fallback implemented. Phase 1.6 FROZEN; production Keychain and P26 TCC/Local Network/prompt gates OPEN. OAuth readiness 503 remains separate.
