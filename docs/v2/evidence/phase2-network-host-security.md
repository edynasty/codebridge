# Phase 2 network and Widget host security acceptance — 2026-10-11

## Decision and scope

**Overall entry gate: BLOCKED.** The already accepted real ChatGPT Web Widget ↔ independent Mac peer and cleanup remain PASS. This follow-up proves public STUN reachability and exercises configurable ICE in a local diagnostic; it does not close real-host STUN, separate-network, forced TURN, effective host security, Desktop/Mobile or real cross-Widget negative acceptance.

Starting branch: `phase-2-widget-media-entry-gate`; starting commit: `e3905b0700259a224774af566a653a95d604f1cc`. Phase 1.6 remains FROZEN. No production service restart, Tunnel switch, metadata refresh, database migration, network configuration change, credential rotation or TCC grant occurred. No feature implementation or fallback selection.

Reuse [accepted real independent-peer evidence](phase2-independent-mac-peer.md#real-chatgpt-web-to-independent-mac-peer-pass-and-restoration), including the operator's actual post-cleanup remote health PASS at daemon PID 24249/schema 3. No repeated remote health or completed real Widget acceptance was necessary. The local regression was rerun because the standalone peer's ICE constructor and Widget configuration path changed.

## Available prerequisites and environment

Native Darwin 27.0.0 arm64, Go `go1.26.5 darwin/arm64`; evidence recorded at `2026-10-11T12:54:46Z`.

Read-only inventory found no TURN/STUN/ICE credential environment entries in this process or the LaunchAgent, no corresponding credential file names in the installed support secrets directory, no local coturn/turnserver/eturnal process or TURN client/server executable, and no configured SSH tool hosts. These bounded searches establish **no available configured TURN service/credentials**, not that no external service exists. No account/private credential files were dumped.

The host has one default uplink (`en0`), multiple virtual tunnel interfaces and configured HTTP/HTTPS/SOCKS proxies. Those facts do not establish a controlled separate or restrictive network. No second endpoint/uplink with controllable acceptance execution is available in this session. No network/proxy/firewall changes were made.

[Cloudflare's public STUN documentation](https://developers.cloudflare.com/realtime/turn/) advertises `stun.cloudflare.com:3478/udp`. Public STUN is separate from authenticated TURN. It supplies no TURN authorization; no TURN credentials were inferred from public STUN availability.

### Browser qualification limitation

The previous qualified CfT executable at `/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing` no longer exists. The same `154.0.8037.92` mac-arm64 build was resolved using the official [Chrome for Testing version index](https://googlechromelabs.github.io/chrome-for-testing/known-good-versions-with-downloads.json) and downloaded from its published Google Storage URL. After extraction, `codesign --verify --deep --strict` exited **1**, reporting `code has no resources but signature indicates they must be present`; completing extraction again did not change that result. No browser was re-signed and no qualification check was weakened.

The runtime smoke below therefore uses the tool's managed **Chrome/150.0.7871.24**, headless, with a dedicated local page. It is a **local diagnostic**, not a qualified-browser regression or actual ChatGPT host proof. The previous qualified/real-host evidence is unchanged.

## Workstream A — actual host security

| Surface | Available evidence | Current access/result | Remaining acceptance |
|---|---|---|---|
| ChatGPT Web | Accepted actual rendering, bridge, UI-only signaling and independent-peer sentinels | `browser.targets({app:{relay:true},timeout:10})` timed out after 10000 ms; no actual authenticated Widget frame accessible to this session | Actual ancestor iframe sandbox/allow, effective enforced CSP, Permissions-Policy, safe console violations, resource restrictions and real cross-Widget negatives |
| Desktop | Installed app bundle `com.openai.codex`, version `26.1007.21159`, build `20052` | Installation is not a usable authenticated/debuggable Widget surface | Real Desktop Widget execution and host security/network observations |
| Mobile | `xcrun devicectl list devices` found iPhone 15 Pro Max unavailable | No usable physical authenticated Widget host | Real Mobile Widget execution and host security/network observations |

A relay timeout does not contradict the user's already proven authenticated ChatGPT connection. No logged-out profile, standalone page or installed app metadata is substituted for actual host security evidence. Unavailable surfaces are **OPEN**, not unsupported. No actual CSP/sandbox/Permissions-Policy values or new actual-host console violations were obtained.

Smallest read-only host evidence handoff, without exposing another acceptance service:

1. In the actual authenticated Widget document and ancestor frame chain, collect only iframe `sandbox` and `allow` attributes. Do not collect `src`, session URLs, query strings or page globals.
2. Collect only document response `Content-Security-Policy`, `Content-Security-Policy-Report-Only` and `Permissions-Policy`, plus relevant inherited/enforced restrictions. Redact nonce/hash/session-derived values. A declared resource CSP or meta element alone is not the effective host CSP.
3. Record booleans for `typeof RTCPeerConnection === 'function'`, bridge presence and `typeof window.openai?.callTool === 'function'`. For Permissions-Policy, record supported feature names and relevant allowed/denied booleans only; lack of a policy API is not proof of unrestricted access.
4. Record relevant console violation directive/disposition, stripping blocked URLs, address-bearing messages and session payloads. Do not export HAR, request authorization headers, cookies, SDP, complete `_meta` or window globals.
5. Correlate with an actual UI-only authorized acceptance when accessible. Capability rejection across two actual Widget instances remains a separate negative test, not covered by local nonce/host unit tests.

## Workstream B — measured network results

### Public UDP STUN binding

Two fresh UDP sockets sent bounded RFC 5389 Binding requests to the documented public endpoint, each with a fresh transaction ID and a four-second response deadline. The parser checked magic cookie, transaction match, success message type and mapped-address attribute presence; no mapped address was printed or retained in this artifact.

| Attempt | Transaction matched | Binding success | Mapped-address attribute present | Response latency (ms) |
|---|---|---|---|---:|
| 1 | true | true | true | 200.5 |
| 2 | true | true | true | 187.1 |

**Public STUN UDP reachability PASS**, not by itself ICE connectivity or a selected STUN path PASS.

### Configured STUN local diagnostic: real independent process

Compiled standalone peer PID **34874**, private Unix MCP socket/token, and the committed Widget HTML executed in managed headless Chromium. A throwaway loopback HTTP bridge shim delivered the real standalone MCP bootstrap/exchange/status/close results; it was not ChatGPT and was not routed through the production Tunnel. Both peers received `stun:stun.cloudflare.com:3478`, policy `all`. Offer/answer exchange used complete gathering, not Trickle ICE.

| Measurement | Browser endpoint | Native Mac endpoint |
|---|---|---|
| Gathered offer candidate types | host 2, srflx 2, prflx 0, relay 0 | Same offer counters received |
| Gathered answer candidate types | host 14, srflx 4, prflx 0, relay 0 | Same answer counters generated |
| Selected pair: local / remote / protocol | host / host / udp | host / srflx / udp |
| ICE / connection | connected / connected | connected / connected |
| DTLS | Browser PeerConnection connected; no separate browser DTLS claim | connected |
| DataChannel | open | open |
| Complete-gather timing | 462 ms | 204 ms |
| Sentinel/ACK completion timing | 707 ms from browser start | Included in browser completion |
| Browser → Mac sentinel | Sent | Received |
| Mac → browser sentinel | Received | Sent |
| Browser ACK → Mac | Sent | Received |

The selected pairs are recorded independently exactly as reported, not normalized or address-correlated. A native remote **srflx** candidate was selected, while Chromium reported host/host. This is actual configured-STUN gathering/selection and bidirectional data in a **same-host local diagnostic**. It is not proof of an srflx-only path, separate-network NAT traversal, forced relay, or actual ChatGPT STUN behavior. No relay candidate was gathered or selected.

The Widget reported `bidirectional sentinel passed` and `Mac close acknowledged; Widget closed`. Separately, the test closed the browser tab/loopback listener, sent SIGTERM to peer 34874 and awaited **exit 0, signal null**. PID existence returned absent; Unix socket, private token/config/directory and temporary binary were removed.

An earlier browser-download/extraction cell timed out and reset its scripting worker. Its acceptance peer **33408** became parentless; it was explicitly SIGTERM-stopped and later independently verified absent, with socket absent. Its exit status was not observed and is not claimed as reaped-by-parent exit 0. No peer exchange was credited to that interrupted attempt. Both acceptance PIDs are absent after cleanup.

### Network matrix and blockers

| Case | Status | Evidence / exact prerequisite |
|---|---|---|
| Baseline actual Web ↔ independent Mac direct | PASS, reused | Accepted prior real host evidence; not rerun |
| Public STUN UDP service | PASS, reachability only | Two bounded Binding replies above |
| Configured STUN gathering + independent-peer sentinel | PASS, local diagnostic only | Counters, independently selected pair reports and real sentinels above |
| Actual ChatGPT configured-STUN path | BLOCKED | Accessible authenticated Widget plus separately authorized temporary exposure |
| Separate/restrictive-network connectivity | BLOCKED | Independently controllable endpoint on a second uplink/NAT, with safe test coordination; proxies/virtual interfaces alone insufficient |
| Forced TURN relay | BLOCKED | Legitimate authorized endpoint and short-lived credential file with explicit expiry/transport; then both peers policy `relay`, selected relay types and real bidirectional sentinel/ACK |
| Failed/expired TURN credentials, denied relay and failure teardown | BLOCKED | Same legitimate TURN service and controlled negative credentials/denial; configuration rejection tests are not TURN authentication tests |
| Real cross-Widget capability negatives | OPEN | Two actual Widget instances on an accessible authenticated host; local rejection tests preserved but not substituted |

Complete non-trickle gathering remains the accepted design. **Trickle ICE is NOT TESTED and is not a new entry blocker** absent evidence requiring it. No WebRTC or UI-only signaling infeasibility has been demonstrated; stateless rendezvous fallback remains **NOT JUSTIFIED / NOT SELECTED**.

## Isolated harness changes

Only `tools/widget-peer-spike` is extended; it is a separate acceptance module, not linked into `codebridged`:

- `ice.go`: private operator configuration file via `-ice-config-file`; bounded size, non-symlink regular file and restricted permissions, strict JSON/config validation; `all` or `relay`; relay requires TURN configuration and password credentials. No credential generation, account changes or production lifecycle.
- `main.go`: applies configured ICE to the native peer; sends Widget configuration/credentials only through bootstrap `_meta`; adds fixed candidate-type counts and gather timing to sanitized reports. Existing auth, session/nonce/host binding, replay rejection and TTL/close behavior preserved.
- `widget.html`: applies the hidden configuration to its PeerConnection and records fixed type counters/timing. No addresses/SDP/config/credentials copied to model-visible output. Same one-shot harmless sentinel protocol and bounded gathering/exchange teardown.
- `ice_test.go`: restricted-file/config rejection, candidate type/address exclusion, and actual MCP model-visible output confidentiality using **synthetic** TURN values. No test is credited as external TURN authentication or relay acceptance.

Configuration JSON follows browser `RTCConfiguration`: `iceServers` and `iceTransportPolicy`. The native file must be private (e.g. mode 0600 in a mode 0700 directory). A public-STUN-only file can be `{"iceServers":[{"urls":["stun:stun.cloudflare.com:3478"]}],"iceTransportPolicy":"all"}`. Real TURN credentials belong only in an operator-controlled private file; never put them in model arguments, logs, evidence, commits or screenshots. No such credentials were available or used this round.

## Validation

After the final test edit, in `tools/widget-peer-spike`:

```sh
gofmt -w ice_test.go
go test ./... -count=1 -v
go test -race ./... -count=1
go vet ./...
go build ./...
```

All PASS. Focused tests include `TestPrivateICEConfigAndRelayPolicy`, `TestCandidateTypeSummaryExcludesAddresses`, `TestICECredentialsRemainPrivateAcrossMCP`, existing invalid/expired/cross-session capability tests, and `TestSentinelAcrossIndependentProcess`. Final normal regression: parent PID **35319**, Mac peer PID **35320**, ICE/DTLS/connection connected, host/prflx/udp, bidirectional sentinel PASS; race run also PASS. No network failure/credential-accuracy claims are inferred from these local tests.

Earlier final-runtime-source build: `go build -o /tmp/codebridge-network-peer-acceptance .`; the compiled executable was exercised by the configured-STUN browser smoke above. Throwaway scripts/shim and binaries were removed. Root browser/daemon and Swift sources were unchanged; no redundant broad or Swift regression claim. Root `git diff --check` and staged `git diff --cached --check` are required before the scoped commit.

## Safety and next step

LaunchAgent remains byte-exact original SHA-256 `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`. Protected files remain unchanged: build script SHA-256 `c59c82edda1f604cd63c210dad9a3cf8c633194cb5f6c683695e42377733e08d`; icon `c75a00db8451df08ddf7798d23e7ac8f71b9628cc89a17393716c01e2283be5b`. No live configuration, tools, schema or TCC changes.

Smallest next step: obtain the read-only actual Widget security metadata above and a legitimate short-lived TURN credential file/expiry plus a controllable separate uplink. Before any live acceptance exposure, prepare fresh activity checks, exact temporary same-Tunnel routing/LaunchAgent changes and byte-exact rollback, then request explicit operator authorization. Prior-round authorization is not reused. With prerequisites and authorization, execute public-STUN and then relay-only sentinel cases, safe credential/denial failures and cleanup/actual remote health confirmation. Keep other hosts and actual cross-Widget negatives open until exercised.

Phase 1.6 production Keychain Developer ID proof remains **OPEN / RELEASE**; P26 TCC / Local Network / prompt classification remains **OPEN**, P26 PARTIAL. No freeze/release gate reclassification and no push.

## Read-only real Widget host security follow-up

Starting HEAD `9d361dbf297cf9356a95e30d0f5c2e23968d9e8c`, same branch. A fresh `browser.targets({app:{relay:true},timeout:10})` attempt failed to obtain target access; only a sanitized access-unavailable summary was returned. No page was attached, navigated, refreshed or reauthenticated. No unrelated session/profile was examined. The exact relay failure cause is not established; this is an inspection-access blocker, not an absent ChatGPT connection or a host policy denial. No service/configuration/probe changes or completed acceptance reruns occurred.

| Requested control | Current classification | Evidence boundary |
|---|---|---|
| Actual Web host / browser version | Host historically ChatGPT Web; current version unavailable | No current document or browser identity obtained; local Chrome and Desktop bundle versions are not substitutes |
| Widget and ancestor `sandbox` | Unavailable | No actual frame element inspected |
| Widget and ancestor `allow` | Unavailable | No actual frame element inspected |
| Enforced CSP / Report-Only response headers | Unavailable | Resource declarations and connectivity do not establish these headers |
| Permissions-Policy response/inherited constraints | Unavailable | No headers or policy API examined; API absence must not imply a restriction |
| Relevant console policy violations | Unavailable | No actual-host console observed; not a claim of zero violations |
| RTCPeerConnection | Prior real-host behavior PASS; current direct inspection unavailable | Successful actual Widget peer operation establishes historical feasibility, not every current restriction |
| Widget bridge / callTool | Prior real-host acceptance PASS; current direct inspection unavailable | Reuse accepted boolean diagnostics and UI-only signaling; no new invocation |

No new direct host-security result or restriction inference is claimed. Real independent-peer/cleanup/remote-health PASS and public/local-STUN PASS remain preserved. Forced TURN remains BLOCKED with no confirmed legitimate endpoint/short-lived credentials. Desktop/Mobile and real cross-Widget negatives remain OPEN. Phase 2 BLOCKED, Phase 1.6 FROZEN, fallback unselected.

### Precise operator Chrome DevTools procedure (not yet executed)

Use only the already authenticated ChatGPT page containing the previously rendered Widget. Do not invoke the probe again, click its action buttons, enable a test service or change security flags. If the old Widget is no longer mounted, report that prerequisite instead of deploying another probe. Do not bypass Chrome's paste/security warnings; inspect manually or type the reviewed read-only expression.

1. Record Chrome's version from **Chrome → About Google Chrome**, only the version, and surface `ChatGPT Web`. Do not export `chrome://version` wholesale (it includes profile paths and command lines), conversation URLs or screenshots containing unrelated chat.
2. Open DevTools with **Option-Command-I**. In **Elements**, use the element picker on the Widget. Locate its owning iframe and each outer ancestor iframe. DevTools may inspect cross-origin frames legitimately; do not disable same-origin security or attempt cross-origin page JavaScript traversal.
3. Select each actual iframe element in Elements. In its owning document's Console context, type this expression; return only its reviewed sanitized result, numbered innermost to outermost:

   ```js
   (() => {
     const e = $0;
     if (!e || e.tagName !== 'IFRAME') return { selectedIframe: false };
     return {
       selectedIframe: true,
       sandboxPresent: e.hasAttribute('sandbox'),
       sandboxTokens: [...e.sandbox],
       allowPresent: e.hasAttribute('allow'),
       allow: e.getAttribute('allow')
     };
   })()
   ```

   An absent sandbox attribute differs from a present empty sandbox (all sandbox restrictions). Preserve that distinction. Review `allow` before sharing: replace private/session-derived origins with `[private-origin]`, preserving feature names and `self`, `src`, `none`, `*`. Do not copy outerHTML, `src`, frame URLs or DOM identifiers. An iframe attribute alone does not establish the complete inherited policy.
4. Switch the Console execution-context dropdown to the **actual inner Widget document**, not top-level ChatGPT or an intermediate wrapper. Return only these booleans:

   ```js
   (() => ({
     secureContext: window.isSecureContext,
     rtcAvailable: typeof window.RTCPeerConnection === 'function',
     bridgePresent: !!window.openai,
     callToolAvailable: typeof window.openai?.callTool === 'function',
     permissionsPolicyAPI: !!(document.permissionsPolicy || document.featurePolicy)
   }))()
   ```

   Do not print `window.openai`, `toolOutput`, `_meta` or call a tool. API presence does not prove a call succeeds. If the permissions API exists, its recognized feature names and `allowsFeature` booleans can supplement headers; record unsupported/unrecognized features as unknown, not denied. Do not treat WebRTC as a universal Permissions-Policy feature or infer restrictions from an absent API.
5. Open **Application → Frames** to correlate the actual Widget and ancestor documents. In **Network**, inspect only the relevant existing **Document** entries and **Headers → Response Headers**. Copy separately for top-level, outer wrappers and inner Widget:
   - `Content-Security-Policy`;
   - `Content-Security-Policy-Report-Only`;
   - `Permissions-Policy`.

   Keep multiple CSP headers/policies separate: enforced policies apply together; Report-Only is diagnostic, not enforcement. Include CSP `sandbox` if present. Preserve directives, public origins and keywords; replace nonce/hash values and private/session-bearing source values with redacted markers. Never copy request headers, full header blocks, URLs, cookies, Authorization, response bodies, HAR or "Copy as cURL".
6. If document responses are not retained, record **headers unavailable**, not absent. Do not reload the Widget/conversation just to populate Network: re-execution might create another capability or repeat acceptance. Only report a header absent when its actual relevant response was inspected. Application/resource-declared CSP and HTML meta CSP must be labeled separately; neither substitutes for host response headers. If the document is `srcdoc`/blob or has no independent HTTP response, report that safe classification without its URL and inspect creator/ancestor policies; do not invent an empty response CSP.
7. In the real frame's Console/Issues, review only already recorded relevant policy violations. Return directive/feature, enforce versus report-only disposition, frame level and count. Strip source links, blocked URLs, addresses and payloads. Do not provoke violations or share the entire console. An empty current console is only "none observed in this inspection window", not proof that none occurred.
8. Return a sanitized report per frame: `frame level`, `sandbox present/tokens`, `allow present/value`, each response policy `observed/absent-on-inspected-response/unavailable`, capability booleans, and safe violation summary. Add observation time and browser version. Missing inherited/creator information stays unavailable; never claim complete effective policy solely from one frame.

These instructions are a manual handoff, not executed acceptance evidence. Remaining network acceptance still requires actual ChatGPT configured-STUN execution on an authorized controlled network, legitimate short-lived TURN credentials and selected relay-pair sentinel delivery, plus negative cases and cleanup. No production permission, approval authority or Phase 1.6 release gate changes are authorized by this follow-up.

## Authorized temporary render-only entry (operator evidence pending)

The operator confirmed the four persistent open Sessions have no in-flight operations and explicitly authorized the temporary same-Tunnel switch, controlled native restart, normal protected-file in-memory MCP authentication, and cleanup/exact restoration after inspection or cancellation. This supersedes the preceding no-exposure state only; no new real Widget/security PASS is claimed.

Preflight: native daemon PID **4346**, native Tunnel PID **4441**, schema **3**; read-only store counts open Sessions **4**, queued/running runs **0**, pending approvals **0**, live ComputerSessions **0**. Original local MCP tool list is exactly the original **13** tools. Installed signing remains Apple Development, identifier `com.codebridge.daemon`, Team `HXAV5ALQQG`. Exact original LaunchAgent rollback is retained privately at `~/Library/LaunchAgents/com.codebridge.daemon.plist.widget-host-security.rollback`, mode **0600**, matching original SHA-256 `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`.

Minimal isolated module change: opt-in `-host-security-only` reuses the existing embedded Widget HTML/resource and registers only `phase2_peer_probe`. Bootstrap returns empty business output, creates no session/capability/Probe ID, and omits private ICE/answer metadata. Exchange/status/close are unregistered and rejected. Standard SDK server-info metadata is not a media capability. The unchanged Widget cannot enable its connection button without capability and ID; its waiting text is expected. No UI redesign, peer connection, sentinel or network acceptance is part of this mode.

After a fresh activity check and local executable smoke, only `-tunnel=false` was inserted into the original LaunchAgent. Canonical configuration comparison verified that single delta, and plist lint/bootout/bootstrap exited **0**. Same installed native binary now PID **43384**, authenticated local health **ok**, schema **3**, native Tunnel **disabled**. Original Tunnel PID 4441 was verified absent before starting the acceptance-owned Tunnel.

Active temporary endpoint: render-only process **43201**, acceptance Tunnel **43507**, same original binding, protected key-file references and proxy. Credential values are used only in process-memory authentication and are not emitted or stored in evidence. Temporary health reports **live=true / ready=true**, control-plane **polling**. This does not prove ChatGPT refreshed its metadata or rendered the new entry. The temporary endpoint's OAuth component is `not_advertised`; this is not a repair or closure of the separately tracked original daemon discovery GET-405/readiness-503 issue.

Actual compiled-process MCP initialize/tools/list/bootstrap/resource smoke PASS: only `phase2_peer_probe`, empty bootstrap field set, no peer capability, resource byte-identical to current Widget source (SHA-256 `b762a634fae99f8989b5da9a0772b52c300cd0d44a13e6fd2cd364a742df6f1c`); unauthenticated request **401**. No raw IDs, credentials, hidden metadata, SDP or peer/network operation was inspected or output. Real ChatGPT rendering and host security remain **PENDING OPERATOR**.

Validation in `tools/widget-peer-spike` after final edits:

```sh
go test ./... -run '^Test(HostSecurityOnlyHasNoPeerAuthority|PrivateICEConfigAndRelayPolicy|CandidateTypeSummaryExcludesAddresses|ICECredentialsRemainPrivateAcrossMCP|CapabilityRejectsInvalidExpiredAndCrossSession)$' -count=1 -v
go test -race ./... -run '^Test(HostSecurityOnlyHasNoPeerAuthority|PrivateICEConfigAndRelayPolicy|CandidateTypeSummaryExcludesAddresses|ICECredentialsRemainPrivateAcrossMCP|CapabilityRejectsInvalidExpiredAndCrossSession)$' -count=1
go vet ./...
go build -o /tmp/codebridge-widget-host-security .
```

All PASS. The new real-MCP authority test proves repeated render invocations create no session/private peer state and cannot access unregistered peer operations. Existing private-ICE/capability checks are preserved. Independent-peer/sentinel tests were deliberately not invoked this round. No production browser, root daemon or Swift source changed.

Operator handoff: Refresh the existing direct custom MCP app, open a new authenticated conversation and call `phase2_peer_probe` with no arguments. Do not click the disabled connection button. For this newly authorized render invocation, open DevTools Network **before** invocation so new document response headers can be captured without reloading the Widget. Follow the safe frame/response/boolean procedure above; return no identifiers or metadata payloads. During this temporary route, native `health`/`ping` and the other production tools are not exposed to ChatGPT; do not misclassify their temporary absence as native daemon failure.

**Rollback remains mandatory and not yet executed:** on inspection result or cancellation, stop/reap acceptance Tunnel then render process, verify PID/socket absence and remove their private directory; recheck activities; verify rollback hash and the sole authorized plist delta; restore exact original bytes/mode 0644 and lint/restart the same binary. Verify original 13 tools/no acceptance tools, native health/schema 3/Tunnel running, delete temporary binary, and retain rollback until restoration is verified. Then request an actual ChatGPT remote-health confirmation before closing this exposure. Phase 2 stays BLOCKED, Phase 1.6 FROZEN; no push, schema migration, TCC or credential rotation.

## Real Web host-security observations and render-only restoration

The operator completed Chrome DevTools inspection in the actual authenticated ChatGPT Web MCP App Skybridge and inner CodeBridge Widget. The following are **operator-reported direct browser observations**, not configuration inference or local substitutes. Full response policies, raw metadata, URLs, identifiers and screenshots were not supplied or retained; Chrome version is **not recorded**. This result supersedes the earlier unavailable/pending state for these specific subchecks only.

| Subcheck | Actual observation | Classification |
|---|---|---|
| Actual MCP App Skybridge Document | Confirmed in DevTools | VERIFIED, direct operator observation |
| Skybridge enforced HTTP CSP header | Present; contains `frame-ancestors`, `frame-src`, `sandbox` directives | VERIFIED for header/directive presence only; complete values/effective chain OPEN |
| Skybridge child Widget iframe | Present | VERIFIED, direct operator observation |
| Child iframe sandbox | Present: `allow-scripts allow-same-origin allow-popups allow-popups-to-escape-sandbox allow-forms` | VERIFIED attribute, not complete inherited sandbox |
| Child iframe allow | `encrypted-media *; fullscreen *` | VERIFIED attribute, not complete inherited policy |
| Actual inner Widget context | `isCodeBridgeWidget=true`, `secureContext=true`, `childIframeCount=0` | VERIFIED for inspected document |
| RTC and bridge APIs | `rtcAvailable=true`, `bridgePresent=true`, `callToolAvailable=true` | VERIFIED availability; no new peer/tool operation executed |
| Permissions-Policy API | `permissionsPolicyAPI=true` | VERIFIED availability |
| Inner context feature results | `camera=false`, `microphone=false`, `display-capture=false`, `fullscreen=true`, `encrypted-media=true` | VERIFIED actual API output in this context, not an inferred response header |

The host-security attribute/API/header-presence subchecks above are **PASS**. They do not close the entire host-security gate. All independent inner-document response policies and creator/ancestor inheritance remain **OPEN**; CSP-Report-Only and relevant violation logs have no complete conclusion. Header absence, zero violations or universal cross-surface equivalence is not claimed. Permissions-Policy API booleans are not substituted for header values or frame-chain analysis.

Architectural interpretation, not another runtime proof: denying Widget `display-capture` does not directly prevent Mac-native capture with Widget WebRTC reception; the Widget is not intended to capture the user's desktop. It does not prove streaming readiness or override other host restrictions. No native capture, sentinel, STUN/TURN or media feature was run during this read-only inspection.

### Actual authorized cleanup and native restoration

After the operator explicitly ended this round and requested the already authorized restoration, sent SIGTERM to acceptance Tunnel **43507**, then render-only process **43201**. Awaited both exit events: **exit 0, signal null**; separate PID checks returned absent. Render MCP socket was absent after shutdown, and the private directory (including temporary health socket) was removed. No separate credential/token file had been copied or created this round; the native per-launch token remained under the daemon's own lifecycle and was not manually removed.

Fresh read-only activity counts: schema **3**, four persistent open Sessions already confirmed idle by the operator, queued/running runs **0**, pending approvals **0**, live ComputerSessions **0**. Verified private rollback SHA-256 and that the sole live configuration delta was `-tunnel=false`; restored exact original bytes and mode **0644**. Plist lint, launchctl bootout and bootstrap all exited **0**. Restored plist SHA-256 is `cc85633dbfc61f4c4be9260cc14b2ae5c18cef3e2e461c16050db9dc3f52fbb2`.

Restored original native daemon **PID 46695**, original native Tunnel **PID 46701**. Authenticated local MCP health **ok**, caller_class **remote_ai**, tunnel.state **running**, store schema **3**. Actual tools/list matches the captured original **13 tools exactly**, with no `phase2_peer_*` tools. Temporary compiled binary and private rollback sidecar were deleted after this local restoration verification. Acceptance processes, socket/directory, binary and rollback cleanup are **PASS**. This local bearer-path health is **not** an actual ChatGPT remote call.

**Post-cleanup Remote Health: PASS.** The operator independently invoked native `health` from the real authenticated ChatGPT conversation and reported `status=ok`, `daemon_pid=46695`, `caller_class=remote_ai`, `tunnel.state=running`, `store.schema_version=3`, matching the restored native daemon. This is actual ChatGPT platform evidence, not the local bearer-path check. The earlier pending handoff is resolved; no health or Widget acceptance was repeated. **Temporary render-only Widget Host Security acceptance + cleanup: COMPLETE**, for the observed subchecks and verified restoration only; complete host-policy and Phase 2 entry acceptance remain open as classified below.

Overall Phase 2 entry remains **BLOCKED**: complete actual host-policy coverage, CSP-Report-Only/violation conclusions, Desktop/Mobile, actual ChatGPT STUN/separate-network, forced TURN and real cross-Widget capability negatives remain **OPEN/BLOCKED** as applicable. No legitimate TURN credentials are inferred or provisioned. Complete-gathering design stays accepted; no Trickle ICE requirement added, fallback NOT SELECTED. Phase 1.6 FROZEN and its production Keychain/P26 external gates unchanged.

This closeout changes only evidence and bilingual roadmap wording. Executed proof: real operator DevTools observations, process exit/reap/PID absence, artifact cleanup, read-only store counts, rollback hash/config comparison, plist lint/controlled restart and actual local MCP initialize/health/tools. No code changed and no completed peer or network regression was repeated.

## Principal-engineer entry review — 2026-10-12

Baseline `b027515d3700d9d55af4f8495423e6f85a65da86`, existing `phase-2-widget-media-entry-gate` branch/worktree. **Phase 2 remains BLOCKED; Phase 1.6 FROZEN; fallback NOT JUSTIFIED / NOT SELECTED.** Previously accepted real Web rendering/bridge, independent-Mac SDP/ICE/DTLS/DataChannel/sentinel/ACK, local configured-STUN diagnostic, inspected host-policy subchecks and restoration/actual remote health are preserved without rerunning those host acceptances. No production daemon/Tunnel change, store access/migration, TCC request, Phase 3 implementation change or push occurred.

### Dependency map and current prerequisites

Read-only observation window includes `2026-10-12T02:17:56Z`. Both browser relay target enumeration and default target enumeration returned `ToolError`; no authenticated document was obtained. Managed tab inventory was initially empty. The running daily Chrome has neither a remote-debugging port nor pipe; its process version path is `154.0.8037.98`, not a verified current Widget browser identity. No user tab was attached, navigated or refreshed, and no browser security flag was changed.

| Remaining gate | Decision | Minimum dependency / next evidence |
|---|---|---|
| Effective Web host-security chain | BLOCKED on inspection access; accepted attribute/API/header-presence subchecks remain PASS | Read-only access to the actual mounted Widget and creator/ancestor documents. Use the existing DevTools procedure above for separate enforced/Report-Only policies, document kinds, inherited sandbox/Permissions-Policy and sanitized violations. Unavailable historical response headers remain unavailable, not absent. |
| Actual Widget configured STUN | BLOCKED on host access and new exposure authorization | Accessible authenticated host plus fresh explicit authorization for an isolated sentinel endpoint through the connector; record actual gathering counters and selected-pair delivery. Do not repeat the already accepted no-server Web test. |
| Independent-network connectivity | BLOCKED on controlled second endpoint/uplink | Place the real Widget on a separately controlled uplink/NAT from the Mac and identify the controlled topology without private addresses. Current default uplink is `en0`; no configured SSH tool host or second controllable execution endpoint was obtained. Proxies/virtual interfaces do not establish this gate. |
| Forced TURN and authentication/denial negatives | BLOCKED on authorized relay credentials | Operator-authorized relay with transport details and privately provisioned short-lived credentials; separately record nonsecret expiry time. Both peers use `relay`; require each endpoint's selected relay pair plus actual sentinel/ACK. Then exercise expired/invalid credentials or controlled denial and bounded teardown. Configuration rejection is not TURN authentication evidence. |
| Desktop | OPEN, runtime acceptance BLOCKED on usable host | `/Applications/ChatGPT.app` reports `com.openai.codex`, version `26.1007.21159`, build `20052`; no running ChatGPT app or accessible authenticated Widget surface was obtained. Installed bundle identity is not host acceptance or an unsupported classification. |
| Mobile | OPEN, runtime acceptance BLOCKED on usable host | Physical paired iPhone 15 Pro Max is now **available** (supersedes the earlier unavailable inventory). Successful `devicectl device info apps` returned no ChatGPT/com.openai match. Install/sign in and render a real Widget on the physical host; Android remains untested. No app installation or account change was performed. |
| Real cross-Widget isolation | OPEN, actual-host acceptance BLOCKED | Two real mounted Widget instances, privately retained capabilities and actual bridge calls. Reject wrong probe/capability/nonce, changed/missing bound host metadata, expiry, replay and post-close reuse while preserving the legitimate instance. Local MCP checks below are not host `_meta` isolation proof. |

Bounded TURN inventory: no TURN/STUN/ICE configuration names in process or LaunchAgent environment/ICE argument flags; the installed CodeBridge secrets directory contains only the existing Tunnel key; no corresponding TURN/STUN/ICE configuration filename under CodeBridge or the spike; no coturn/turnserver/eturnal process; no configured SSH tool hosts. This means **no available configured authorized relay was found**, not that no external relay exists. No credential values, account stores or private browser profiles were read. TURN configuration remains the existing `iceServers` / `iceTransportPolicy` JSON shape in an operator-controlled mode-0600 file inside a mode-0700 directory; credentials must not be pasted into chat/model arguments. Expiry is not inferred from arbitrary credential strings or enforced by this acceptance loader.

Shortest defensible path: complete the missing read-only Web policy chain without exposure if the old Widget is still mounted; independently provision the legitimate relay/private ICE file and a second uplink; obtain **new** authorization for a bounded isolated acceptance round; execute real-host STUN, relay-only and failure/teardown cases plus two-Widget negatives; execute native Desktop/Mobile cases. Only after all required gates pass may the frozen ComputerProvider preview/control implementation begin. Prior temporary-exposure authorization is finished. If another render is necessary to capture missing responses, it also requires a newly authorized exposure; no refresh/restart is implicit.

### Concrete isolated security defects and fixes

Only the standalone `tools/widget-peer-spike` module changed; it remains unlinked from the daemon/App and sentinel-only, without ComputerSession, approval grants, capture, input or a public signaling service.

1. **First-use host fence:** bootstrap may precede `openai/widgetSessionId`. Previously the first exchange recorded only its nonce, so status/close with the same private authority and a changed or missing host ID still succeeded. `main.go` now captures a nonempty host ID with the first admitted exchange under the existing session lock. Bootstrap-bound IDs cannot be overwritten. If both bootstrap and first exchange lack an ID, the existing capability+nonce fallback remains; later status/replay cannot upgrade its binding. This is server-side request fencing, **not cryptographic host attestation** or proof of actual ChatGPT metadata consistency.
2. **Nested strict JSON:** Pion's custom `ICEServer.UnmarshalJSON` bypassed the outer `DisallowUnknownFields`. `ice.go` now validates exact nested server keys before invoking Pion, rejecting unknown/case-variant keys rather than silently ignoring a credential/configuration typo.
3. **Private file identity and size:** old `Lstat` checks were not bound to the subsequent `Open`; a replacement inode/symlink or permission change could be consumed after validation. Reads now use no-follow/nonblocking/close-on-exec opening, descriptor identity/type/private-mode/size checks, and an actual bounded read with explicit overflow rejection. The old reader was already byte-bounded; its distinct size defect was accepting valid JSON followed by truncated over-limit whitespace after growth, not unbounded allocation. Same-uid in-place modification remains outside what descriptor pinning proves.

Untouched-baseline repro: copied the isolated module from `b027515` to a temporary directory and ran `go test . -run '^TestBaseline' -count=1 -v`. `TestBaselineFirstUseHostFencing` failed with `different host accepted after first-use binding`; `TestBaselineNestedUnknownICEField` failed with `nested unknown ICE server field accepted`. Copied only patched runtime sources into that directory and reran the **same** repro: both PASS. Temporary module/repro removed afterwards.

Permanent `isolation_test.go` exercises actual isolated MCP clients/tools: changed/missing host status/close rejection, incorrect/cross-probe authority, nonce bounds, unbound status/close refusal, non-poisoning rejections, replay, bootstrap-bound and absent-host cases, deterministic expiry, closed authority, concurrent one-offer admission and teardown. `ice_test.go` adds nested-field rejection, size boundaries and deterministic inode/symlink/permission/growth mutations between inspection and opening. Synthetic secrets only; errors reveal no private values. No claim of real-host or TURN-negative acceptance.

### Executed verification and compiled-process smoke

After integrating both security slices, in `tools/widget-peer-spike`:

```sh
gofmt -w main.go ice.go ice_test.go isolation_test.go
go test ./... -count=1 -v
go test -race ./... -count=1
go vet ./...
go build -o /tmp/codebridge-phase2-security-smoke .
```

All PASS. Changed-path local regressions are justified by the authorization and ICE-loader changes, not freshness. The existing independent-process regression reported parent PID **4579**, Mac peer PID **4585**, connected ICE/DTLS/connection and bidirectional sentinel PASS; its own shutdown/socket checks passed. No root daemon, Phase 3 or Swift regression is claimed.

Executed the **compiled binary**, not only tests: nested-unknown ICE configuration exited **2** with fixed `private ICE configuration rejected` and no socket. A valid private empty-server config started peer **PID 5376**; unauthenticated MCP returned **401**. The unchanged Widget HTML ran visibly inspected in managed headless **Chrome/150.0.7871.24** through a throwaway loopback bridge to that independent process. This is **LIVE_LOCAL diagnostic, NOT ChatGPT**; the qualified/actual-host baseline is unchanged.

The local bridge bootstrapped without host metadata, admitted the legitimate exchange as synthetic host A, and observed all seven conditions: invalid capability rejected; changed-host status and close rejected; missing-host status and close rejected; legitimate status survived those attempts; post-close authority rejected. The Widget still completed bidirectional sentinel/ACK and `Mac close acknowledged; Widget closed`. Browser ICE/connection/channel were connected/connected/open; Mac ICE/DTLS/connection connected. Offer/answer candidate counts **2/20**, all gathered candidates `host`; Widget selected **prflx/host/udp**, Mac selected **host/prflx/udp**, recorded independently. Browser gather **627 ms**, sentinel completion **754 ms**. No STUN/TURN was configured and no network/real cross-Widget PASS is inferred.

Closed the managed tab and loopback listener, SIGTERM-stopped and awaited peer 5376: **exit 0, signal null**; independently verified PID absent and Unix socket absent. Removed private token/config/directory, temporary binary and before/after repro module. No acceptance process/service or private scaffold remains. UI screenshot inspection contained only sanitized counters/state, not capability/SDP/credentials.

### Authority invariants and residual decision

Native `ComputerEngine` owns the serial injector, controller/epoch and local preemption; daemon `computerbroker.go` owns durable sessions/policy and never turns its model acquisition into human Resume. Existing production approval tokens travel only in `_meta`, with stored verb/selector and once/session restrictions; they are **not media authority**. Current native `takeover` is a suspension path, not implemented `human(remote)` control. No preview methods, view/control grants, adaptive video, visibility behavior or remote input were added before the gate.

Retain the frozen delivery constraints: daemon-minted ComputerSession+Widget-scoped view/control authority; UI-only MCP signaling; Mac-native capture; remote input only under `human(remote)` on the native arbiter; no human-link-loss return to agent; explicit human Resume and fresh epochs/frames; protected-surface/app-scope checks unchanged. Host-supplied ID consistency and actual `_meta` isolation remain unproven; UI visibility metadata alone is not authentication. Private-file checks do not defeat a malicious same-uid writer, and generic loader validation proves neither relay authorization nor credential expiry. No missing prerequisite is classified as a demonstrated WebRTC/security-policy/TURN implementation FAIL.

Shared architecture/provider contracts and Phase 3 sources are intentionally unchanged. Production LaunchAgent and the two protected build/icon files retain their recorded baseline hashes; only isolated security code/tests and Phase 2 evidence/bilingual roadmap updates belong to this checkpoint. No production health/accepted remote test was rerun.

## Real infrastructure preparation — 2026-10-12

[VPS/AIO topology, isolated coturn deployment and executable acceptance readiness](phase2-turn-environment.md) records read-only SSH observations, the current Debian coturn security constraint, exact proposed ports/firewall/service/rollback, and local protocol smoke against pinned upstream coturn 4.18.0. Deployment is **not authorized or performed**. Local STUN/Allocate/credential-negative/deallocation proof does not close actual ChatGPT TURN, cross-network, host-policy or two-Widget isolation gates; Phase 2 remains **BLOCKED** and Phase 1.6 remains **FROZEN**.
