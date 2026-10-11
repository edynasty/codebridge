# Independent macOS peer feasibility — acceptance-only checkpoint

Baseline: `4c344c037bea3a36dfef85ce647778a6d2444391`, branch `phase-2-widget-media-entry-gate`. Phase 1.6 remains FROZEN. This checkpoint preserves the real Web Widget rendering/local DataChannel/UI-only echo/token-check PASS in [Phase 0 evidence](phase0-webrtc.md). It does not repeat or replace that host evidence.

## Implementation and boundaries

`tools/widget-peer-spike` is a **standalone nested Go module**, not linked into codebridged or the App. Pinned MCP SDK v1.8.0 and Pion WebRTC v4.2.3-securityfix; the root module/dependencies and frozen contracts are unchanged. It runs as an independent macOS process, serves authenticated MCP on an explicitly provided mode-0600 Unix socket, and has no store, grants, ComputerSession, capture, input or media streaming API. No public signaling endpoint or service is created. OS UDP ICE sockets are WebRTC transport, not a public MCP listener.

Tools:

- `phase2_peer_probe`: model-callable UI bootstrap; creates at most four five-minute in-memory capabilities, with entropy independent of approval tokens. Capability exists only in tool-result `_meta`, not model content.
- `phase2_peer_exchange`: app-only; validates capability/session/expiry, optional host-provided Widget ID and a Widget-generated nonce bound on first exchange; admits only one offer. SDP is bounded to 64 KiB. Returns the answer **only in `_meta`**.
- `phase2_peer_status`: app-only; revalidates capability/binding and returns sanitized ICE/DTLS/connection states, sentinel booleans and selected local/remote candidate types/protocol. No IP addresses, candidate URLs, SDP, ICE passwords or DTLS fingerprints are returned.
- `phase2_peer_close`: app-only; validates, removes the capability and synchronously closes the Mac PeerConnection. Expiry and process shutdown also close peers. A closed capability is rejected.

The existing authenticated ingress bearer is transport authentication only, **not media authority**. The new per-probe capability is independent. App-only metadata is not treated as sufficient authentication. Host Widget ID checking is conditional on the host providing it; the first-use nonce binding adds a session-local boundary but is not claimed as platform-attested Widget identity. No production approval capability or Runtime grant is reused.

Read-only bounds: maximum four sessions, five-minute expiry, one offer per capability, 64-KiB SDP, 96-KiB HTTP request body, 15-second ICE gather and 30-second client sentinel deadline. Full gathering/non-trickle ICE is intentional for this narrow probe: the Widget's offer contains its candidates, the Mac answer contains its candidates. Thus SDP/ICE travels in both directions in **one offer/answer exchange**, without introducing polling queues or a signaling service. This is not a measurement of trickle ICE latency.

The Widget sends a fixed widget sentinel, receives a fixed Mac sentinel, and sends a fixed acknowledgment; it requires the Mac status to confirm receipt. It reports both sides' states and candidate types only. Failure messages intentionally omit raw errors that could contain SDP or credentials. Tokens are never persisted to browser state. The supplied resource CSP domains are empty; this is not proof of enforced host CSP.

## Executed local evidence

1. Native two-process regression on Darwin: parent PID **4362**, independent Mac peer PID **4366**. Actual UDP ICE, DTLS and SCTP: ICE connected, DTLS connected, PeerConnection connected, selected Mac pair **host / prflx / udp**, bidirectional fixed sentinels and acknowledgment PASS. Offer replay and closed-session reuse rejected; child exited/reaped and its socket removed. A separate race run passed.
2. **Actual compiled standalone executable** `/tmp/codebridge-widget-peer-spike`, PID **4926**, connected to a separate real headless Chromium browser using the committed Widget HTML and a throwaway loopback MCP bridge shim. This is LIVE_LOCAL, **not ChatGPT host acceptance**. Widget offer **2 candidates**, Mac answer **14 candidates**. Widget ICE connected, connection connected, channel open; Mac ICE/DTLS/connection connected, channel open. Widget pair **prflx / host / udp**; Mac pair **host / prflx / udp**. Widget sentinel received by Mac, Mac sentinel received by Widget, Widget acknowledgment received by Mac: all PASS. UI reported Mac close acknowledged and Widget closed.
3. Local smoke teardown: Chromium tab closed, temporary loopback bridge stopped, standalone Mac PID 4926 SIGTERM exit **0**, Unix socket absent, temporary private token/directory deleted. This process cleanup is independent of the existing native daemon, which was not changed.
4. Invalid token, token for another session, mismatched bootstrap host Widget ID, changed bound nonce and expired capability: rejected in deterministic tests. Positive authorization is not interpreted as untested platform binding assurance.

No raw SDP, approval/probe IDs, tokens, candidate addresses or credentials are retained in this evidence. Candidate counts and safe state summaries are sufficient for this checkpoint.

## Real host acceptance: not yet executed for the independent peer

The local shim is not an actual ChatGPT bridge. The completed historical host tests are reused, not relabeled as proof for this new peer. Real Web independent peer, effective sandbox/CSP/Permissions-Policy and Desktop/Mobile remain OPEN. Overall Phase 2 entry remains **BLOCKED**, not FAIL. WebRTC infeasibility NOT PROVEN; stateless rendezvous fallback NOT JUSTIFIED / NOT SELECTED.

## Exact proposed controlled deployment (not authorized or performed by this checkpoint)

The installed schema-3 daemon cannot register these new tools without replacement. Replacing it with the frozen schema-5 build would migrate the store and is explicitly excluded. Also, `--mcp.server-url` is a **repeatable stringArray**, so appending a duplicate override is not a safe single-target switch.

Smallest isolated route using the existing authenticated custom-MCP Tunnel binding:

1. Obtain explicit operator authorization for temporary acceptance exposure and the short loss of ordinary remote tools. Recheck no active browser/Computer/run operation or pending approval; abort if any exists. Save a private exact original LaunchAgent plist/hash and rollback instructions. Verify the installed binary/signature and credentials references unchanged.
2. Add only `-tunnel=false` to the existing LaunchAgent, lint and controlled restart the **same installed binary**. Native daemon/store/Policy remain unchanged; its remote tunnel supervisor is temporarily disabled. No `-widget-spike` or schema-5 deployment.
3. Start the standalone peer at a new private acceptance socket. Authenticate against the protected native per-launch token file. Start **one acceptance-owned instance of the same installed tunnel-client** with the original tunnel ID, original protected control-plane key-file reference and existing control-plane proxy; explicit `--mcp.server-url url=http://localhost/mcp,unix-socket=<acceptance socket>`, a separate private health socket, and scoped MCP/discovery `Authorization` from an environment reference. Read the bearer only into memory, never argv/log/output. Do not run two clients on the same tunnel simultaneously.
4. The real existing ChatGPT connection temporarily reaches **the standalone acceptance MCP peer**, not production daemon tools. This distinction must be explicit; do not claim a peer result as native daemon health. Refresh the confirmed Direct custom MCP connection; new conversation → `phase2_peer_probe` → click Connect separate Mac peer. Capture sanitized state/pair/sentinel/teardown JSON plus actual host sandbox/CSP/Permissions-Policy. No human account or tunnel association change.
5. After host results/cancellation: stop/reap acceptance tunnel and peer, delete only acceptance-owned socket/token artifacts, restore exact original plist, controlled restart native daemon, verify native health/schema/original tools and then actual ChatGPT remote health. Refresh to remove cached acceptance tools. No test-only exposure remains.

This route changes transport target temporarily and requires explicit authorization; no live change is performed before consent. It avoids a production code patch, live schema migration, mixed-version backport, guessed flag override, extra account or public relay. If the operator prefers preserving the production connection without any interruption, a separately provisioned development tunnel is the alternative external prerequisite, not something fabricated by this task.

## Smallest subsequent network matrix

| Stage | Required evidence | Current status |
|---|---|---|
| Real Web + independent Mac, controlled network, host ICE | Offer/answer candidate counts; ICE/DTLS connected; selected pair types/protocol; both sentinels and ack; teardown | Await explicit deployment authorization and real host execution |
| STUN, controlled distinct network | Authorized STUN endpoint, srflx candidates where applicable; actual selected pair and bidirectional delivery; distinguish merely gathered srflx from selected srflx | NOT EXECUTED; initial peer deliberately has no ICE servers |
| Forced TURN | Legitimate time-limited TURN credentials provided privately; relay-only policy both sides; selected relay pair and actual bidirectional delivery | BLOCKED pending credentials/network setup; no production TURN service created |
| Effective Widget sandbox/CSP/Permissions-Policy | Actual iframe attributes/response headers/platform diagnostics, not declared resource metadata | OPEN |
| Desktop/Mobile | Real supported authenticated hosts, same safe acceptance | OPEN; no unsupported classification |

STUN/TURN configuration will be considered only after the actual controlled-network independent-peer result. No current result claims NAT traversal or restrictive-network compatibility.

## Verification commands

Within `tools/widget-peer-spike`:

```bash
go mod tidy
gofmt -w main.go main_test.go
go test ./... -count=1 -v
go test -race ./... -count=1
go vet ./...
go build -o /tmp/codebridge-widget-peer-spike .
```

All passed; real local Chromium-to-compiled-peer smoke also passed as recorded above. This nested module is not included automatically by root `go test ./...`, so its explicit checks are required.

Root repository verification also completed successfully after the final peer source edit: `go test ./... -count=1`, `go test -race ./internal/daemon/ ./internal/runtime/ -count=1`, `go vet ./...`, `go build ./...`, `git diff --check`. No frozen browser source or Swift/App code changed; previously completed real host/browser tests were not repeated without a regression reason. Live preflight remains original plist hash `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`, no spike/tunnel-disable flag, proxy preserved, no active operations or pending approvals; no live deployment has occurred.

Phase 1.6 is FROZEN; P26 PARTIAL; production Developer ID Application Keychain OPEN / RELEASE; P26 TCC/Local Network/prompt classification OPEN. Independent OAuth discovery GET-405/readiness-503 remains outstanding; it did not block the previous actual Web Widget acceptance, and no correction is justified without evidence that it blocks this targeted route.

## Authorized live deployment follow-up (host result pending)

After the committed local checkpoint `f2ece7f`, the operator explicitly selected **authorize the same-tunnel temporary acceptance and rollback**. The following supersedes the earlier not-deployed state; it is not a host PASS. Activity was rechecked immediately before the change: no active run/Computer/browser operation or pending approval. Exact original plist was privately backed up at `~/Library/LaunchAgents/com.codebridge.daemon.plist.independent-peer.rollback`, mode 0600, hash matching `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`.

Only `-tunnel=false` was added. `plutil -lint`, bootout and bootstrap succeeded. Same installed native daemon now PID **10220**, local health **ok**, schema **3**, runs/pending approvals **0**, native tunnel supervisor **disabled**. No binary replacement, live migration or signing/account/permission change occurred.

Standalone acceptance peer PID **10337**, acceptance-owned installed tunnel-client PID **10338**, same original tunnel/key-file/proxy references. Metadata fetch completed successfully. Acceptance socket and health socket live in an operator-authorized private mode-0700 temporary directory; the socket is mode 0600. Ingress bearer is read only in memory from the native per-launch protected file into the tunnel's scoped header environment; never printed or stored here. Direct authenticated `initialize`/`tools/list`/`resources/read` verified all four acceptance tools, exchange/status/close app-only, resource **4318 bytes** equal to the committed Widget. Unauthenticated request **401**. These are local deployment checks, not remote Widget/peer proof.

**Temporary route is now ACTIVE, pending actual ChatGPT operator execution.** ChatGPT currently reaches the standalone acceptance MCP endpoint, not native production tools. Refresh the existing Direct custom MCP connection, use a new conversation, invoke `phase2_peer_probe` with no arguments, then click **Connect separate Mac peer**. Return only the sanitized result/state/pair/sentinel/teardown JSON; do not provide capability, ID, SDP, metadata objects or credentials. Actual host sandbox/CSP/Permissions-Policy inspection is still separate. No STUN/TURN or Desktop/Mobile proof is inferred.

Rollback has not yet occurred: after host result or cancellation, stop/reap acceptance tunnel and peer before restoring the exact original plist and restarting the native daemon; verify original tools/local health and real ChatGPT remote health. No permanent test exposure is authorized. Gate remains BLOCKED; the prior authenticated Web acceptance is preserved, not repeated or invalidated.

## Real ChatGPT Web to independent Mac peer PASS and restoration

The operator reported actual authenticated ChatGPT Web Widget execution with screenshot obtained. No screenshot file was supplied to this session/repository. The following is real host evidence, accepted without repeating the completed test through a local substitute:

| Check | Observed result |
|---|---|
| Result | `bidirectional sentinel passed` |
| Independent Mac peer PID | **10337** |
| Widget connection / ICE / DataChannel | **connected / connected / open** |
| Mac connection / ICE / DTLS | **connected / connected / connected** |
| Offer / answer candidates | **2 / 14**, complete gathering then exchanged in SDP |
| Widget selected pair | **host / host / UDP** |
| Mac selected pair | **host / prflx / UDP** |
| Widget to Mac sentinel | **PASS** |
| Mac to Widget sentinel | **PASS** |
| Widget acknowledgment to Mac | **PASS** |
| UI teardown | **Mac close acknowledged; Widget closed** |

**Real Web-to-independent-Mac offer/answer and bidirectional ICE exchange, ICE/DTLS connection, DataChannel, sentinel/ACK and Widget closure acknowledgment PASS.** The candidate-pair types are recorded independently exactly as reported by each endpoint; no inferred address correlation or normalization. Complete non-trickle ICE gathering is proven; Trickle ICE is **NOT TESTED**. Effective CSP/sandbox/Permissions-Policy is not inferred from successful connectivity or declared resource metadata.

Boolean-only hydration reported bridgePresent/toolOutputPresent/probeIdPresent/metadataPresent/capabilityAvailable/callToolAvailable **true**, buttonDisabled **true**, running **false**, spent **true**. The disabled button is the intended one-shot-completed state. No hydration/code fix is warranted, and no identifiers or metadata payloads are recorded. Actual cross-Widget capability negative cases remain OPEN; local negative tests are not relabeled as real-host acceptance.

### Actual process teardown (separate from Widget acknowledgment)

Under the existing explicit rollback authorization, sent SIGTERM to acceptance tunnel **10338** then independent peer **10337**, awaited their exit events: both **exit 0, no terminating signal**. Independent PID existence checks returned ESRCH for both; neither remained running. Peer Unix socket was absent after shutdown. Removed the acceptance-owned private directory (including its health socket); no separate acceptance credential file had been created: ingress read only the native protected token file. The old native per-launch token is handled by the daemon's ordinary restart lifecycle, not manually deleted. Removed the temporary compiled `/tmp/codebridge-widget-peer-spike` binary. No claim that the Widget acknowledgment alone proved process exit.

### Native restoration and real remote confirmation PASS

Read-only pre-restart activity inspection again found no active runs/Computer/browser operations or pending approvals. Verified private rollback SHA-256 and that parsed live config differed only by `-tunnel=false`. Restored exact original plist bytes/mode 0644. `plutil -lint`, bootout and bootstrap all succeeded. Native MCP health **ok**, daemon PID **24249**, tunnel PID **24250**, **running/restarts=0**, caller_class **remote_ai**, store schema **3**, runs_active **0**, pending_approvals **0**. Actual `tools/list` exactly matches original 13 tools; no acceptance tools are present. Plist SHA-256 matches original `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`. Private rollback file removed after validation. Preserved proxy route and successful tunnel metadata fetch at **10:07:56Z** (18:07:56 local). No binary/signing identity/store migration/Policy/TCC/account change.

`/readyz` still **503** with the recorded OAuth discovery parse error. It did not prevent this real host peer sequence; remains a separate outstanding defect, not bypassed or fixed. **Post-restoration actual ChatGPT remote health PASS**: the operator independently invoked native CodeBridge V2 `health` in the current authenticated ChatGPT conversation and reported status **ok**, daemon PID **24249**, caller_class **remote_ai**, tunnel.state **running**, store.schema_version **3**. This is real platform evidence, not a local substitute. No redundant health or completed peer test was rerun. **Independent Mac Peer Acceptance + Cleanup: PASS / complete**, with process recovery and remote availability verified. This closes this narrow acceptance round, not the overall Phase 2 entry gate.

Phase 2 overall entry stays **BLOCKED**: STUN, forced TURN, actual CSP/sandbox/Permissions-Policy, Desktop/Mobile and real cross-Widget capability negative checks remain independently unexecuted. No unavailable surface is declared unsupported. WebRTC feasibility is now positively established for this real Web/controlled-network independent-peer scenario; it is not universal network or host coverage. Fallback NOT JUSTIFIED / NOT SELECTED. Phase 1.6 FROZEN and production Keychain / P26 external gates OPEN.

This follow-up changed only evidence/roadmap documentation. Actual verification: process exit/reap and PID absence, artifact removal, rollback hash/config equality, `plutil -lint`, controlled restart, native MCP health/tools, safe tunnel metadata-fetch logs and diff checks. No redundant host tests or new full/browser/Swift regression claim.

## Subsequent network and host security checkpoint

The accepted real Web peer and cleanup result above is unchanged and was not repeated. See [network/host security acceptance](phase2-network-host-security.md) for public STUN Binding, configured-STUN local diagnostic with independently reported selected pairs, isolated harness configuration, actual-host access limitations, and missing legitimate TURN/separate-network prerequisites. The overall entry gate remains BLOCKED; local diagnostics are not real ChatGPT host-policy or universal NAT proof. Complete-gathering remains accepted; untested Trickle ICE is not required absent new evidence.
