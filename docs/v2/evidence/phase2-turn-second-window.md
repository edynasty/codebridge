# Phase 2 second TURN window preparation — 2026-10-12

**Phase 2 BLOCKED; Phase 1.6 FROZEN. No second deployment authorized or performed.** Continue from `12b4477719639238c396b0db30305ee05b1687bb` on `phase-2-widget-media-entry-gate`. Preserve [first-window results](phase2-turn-deployment-result.md) and [reviewed environment/configuration](phase2-turn-environment.md). No production daemon/Tunnel, Phase 3, AIO routing, proxy, firewall or service changes; no push. The first deployment's authorization has ended.

## Confirmed defect and correction

The old rollback passed Python source through a JavaScript template and a Python triple-quoted string. JavaScript `\\n` became Python source `\n`; the outer Python string consumed that escape again. The generated `write_text('bounded rollback completed…')` consequently contained a literal newline inside a single-quoted Python string. The actual first-window error was `SyntaxError: unterminated string literal` before cleanup started. A local compile-only reproduction of that nesting produces the same error; no failed VPS deployment was repeated.

Use the unchanged, version-controlled `tools/widget-peer-spike/acceptance/turn_rollback.py`, not dynamically generated source. A private ownership manifest and a tokenized atomic nft transaction replace inference from generic names or stale whole-ruleset restoration. Static `codebridge-turn-cleanup.service` and `.timer` execute the fixed artifact. The timer starts **before** firewall exposure; `OnActiveSec=20min`, one-second accuracy, no random delay, no boot enablement. Existing coturn `RuntimeMaxSec=1800` is an independent process bound, **not** firewall/private-material cleanup. Neither deadline replaces end-of-test immediate rollback or an independently available operator fallback. Real timer firing remains unexecuted until a newly authorized window.

The root-only receipt captures file identity/hash/mode/UID/GID, dedicated account identity, exact nft expressions and a unique noncredential32-hex ownership token. It is published before exposure; the transaction marks the chain and all three rules with that token. Null handles are resolved only from exact unique live matches, covering a crash after apply before handle persistence. Foreign references/rules, duplicate matches, identity reuse and unit overrides fail closed; no flush or whole-ruleset restoration. Verify owned unit identity, stop/reap, verify MainPID/cgroup/UID absence, then remove proven exposure atomically before private cleanup. Private drift may retain files/account but does not keep an unchanged owned relay running. Unit drift prevents invoking potentially foreign ExecStop and needs independent intervention.

Retain helper/receipt/exposure JSON root-only until independent verification and repeated cleanup; remove this audit scaffold last. It has no plaintext TURN credential, but config hashes remain private. An abort before receipt publication has no exposure/start; manually remove only newly created resources from the install record. Never arm against an incomplete receipt.

## Current read-only observations

At `2026-10-12T14:06:55Z`, VPS Caddy/frps/Mihomo remained active with prior PIDs `1263716` / `116148` / `1592230` and unchanged inspected configuration hashes. nftables remained active/exited; its persistent SHA-256 is `5c298f4be36768adb3c4b09f6aaf19a8f82ea23d7b08b2dbcd3c2e7ae4f86898`. About 695 MiB memory available, 2,335,272 KiB filesystem space available, load `0.06 / 0.02 / 0.00`. No listening-port conflict on 3478 or UDP61000–61063; dedicated binary/config/rollback/unit paths and owned chain absent. VPS interfaces are `lo` and `eth0`; tcpdump4.99.3/libpcap1.10.3 is already available. These observations expire; repeat preflight before any approved deployment. The 43 build dependencies retained by the first window remain historical residual resources, not a running TURN service.

| Mac check | Confirmed observation | Limit |
|---|---|---|
| IPv4 route to VPS | `route -n get` selects active physical `en0`; PVE administration selects `utun6` | Route table is not observed packet egress |
| Actual Python UDP socket | Python3.11.9 `AF_INET/SOCK_DGRAM.connect` selects a local address matching only `en0`; this check sent no datagram | No packet or public mapping proof |
| Client implementation | Existing checker uses native socket/getaddrinfo/connect/sendall/recv; no HTTP/SOCKS client or forwarding shim; no observed preload environment | Transparent network-extension/TUN interception remains possible |
| System proxy | HTTP/HTTPS/SOCKS enabled on loopback7897; proxy environment names present | Native Python socket does not consume these proxy settings; browsers/HTTP clients may |
| Mihomo | Privileged `verge-mihomo-alpha` process active; user-generated config says TUN disabled, rule mode, UDP-capable proxy | Effective root runtime config is a different unreadable file; user controller socket absent, noninteractive sudo unavailable. Cannot infer effective TUN/rules/connections from user config |
| Tailscale | App and system extension present; administration path uses utun | Does not prove media independence or interception |

No route/proxy/VPN/TCC/Keychain change was made. Obtaining the privileged effective Mihomo configuration requires an operator-produced **redacted** runtime summary or legitimate privileged read access; do not dump the config. Physical packet capture also requires appropriate Mac capture privilege. No passwords or broad permission changes are requested.

### Why the old empty capture is inconclusive

Historical `eth0` captures used **`udp port 3478`**, so passing TCP controls were outside their filter. The broader `any` attempt returned SSH255 and is incomplete. No observer READY/positive-control handshake preceded the client; multi-hop SSH startup and client timing were not correlated. The SSH helper has asynchronous work before process spawn. This exposes a possible startup race, **not a proven timing root cause**; blocking a local JavaScript call alone does not prove the remote SSH process could not run.

Thus zero captured packets do not prove proxy forwarding, wrong interface, or absence of VPS reception. UDP allocation/Refresh(0) root cause remains **unconfirmed**. The old checker accepts the first UDP datagram then validates its transaction; stale responses can therefore fail a later exchange, but that scenario was not observed in the original run. The new direct diagnostic ignores bounded unrelated transactions while retaining a fixed deadline; it does not turn timeouts into rejection or hide malformed matching responses.

## Correlated diagnostic contract

New artifacts under `tools/widget-peer-spike/acceptance`:

- `correlated_turn_probe.py`: private configuration, numeric AF_INET socket, read-only Mac route/socket-interface checks, fresh transaction hashes, signed Allocate/CreatePermission, unique Send/Data echo and independently bounded authenticated Refresh(0).
- `turn_capture_observer.py`: finite tcpdump on a specific interface; narrow UDP filter for TURN endpoint plus an independent approved public STUN control. Raw PCAP exists only in bounded process memory. It emits READY only after listening/header validation and the **same fresh control request and response** are captured on that interface. At stop, invalid/truncated/unsupported/overflowed capture, missing drop statistics, nonzero drops or unsuccessful process exit invalidate attribution.
- `turn_public_echo.py`: finite, private-token echo; bind only VPS public IPv4, accept only that IPv4 and relay61000–61063 source ports, bounded message budget, STOP/deadline/reap. This is a future approved diagnostic process, not a deployed service.

For UDP, the controller starts both observers before waiting for either READY, then starts the client; never substitute a sleep. Output contains transaction hashes/method kinds/booleans, not credentials/usernames/addresses/SDP/payloads. Missing packets require validated capture; overall remains unconfirmed without the full chain. TCP runs protocol/data/teardown **without UDP observers or public-control prerequisites** (`observer_commands` may be omitted). It can report `protocol_status=confirmed`, but capture/correlation remains `unsupported-tcp`, overall `unconfirmed` and exit1. This distinction preserves a useful TCP control on a UDP-blocked network without claiming full attribution or WebRTC acceptance.

A public-IP echo on the **same VPS** exercises client→TURN→UDP peer→TURN→client data and authenticated teardown without relaxing private-peer denials. It does not prove a different-host peer's relay-range ingress, cross-NAT WebRTC, ICE/DTLS/DataChannel, or a selected browser relay pair. Those remain separate gates. Self-address routing must be checked: use an already permitted loopback path only if observed, otherwise request a precise additional echo rule separately; do not silently expose an extra public port.

### Private executable configuration and future sequence

Create0700 private directories and0600 JSON files; do not put secrets in arguments or print file contents. Echo config fields: `bind_ipv4`, `source_ipv4` (both VPS public IPv4), unused `port` outside relay range, `relay_min`, `relay_max`, random32-byte `token_hex`, bounded `duration` (60–90s). Capture config fields: specific `interface` (`en0`/`eth0` after recheck), `server_ipv4`, `server_port`, separate public `control_ipv4`/`control_port`, `role`, `duration`. Probe config fields: `ice_config_file`, `url_index`, `server_ipv4`, `echo_ipv4`, `echo_port`, `echo_token_hex`, `relay_min`, `relay_max`, `mac_interface`, `observer_commands` with `mac` and `vps` argv arrays. Use existing authenticated SSH jumps with stdin/stdout forwarded; never include a password/token in argv. Prepare/deploy only after approval.

```sh
# Future approved window only; paths are private operator-created files.
python3 turn_public_echo.py --config-file "$PRIVATE/echo.json"
# Retain stdin; wait for its READY, then launch the controller.
python3 correlated_turn_probe.py --config-file "$PRIVATE/probe.json"
# Controller sends observer STOP and reaps. Send echo STOP, reap, remove private files.
```

Allocate/Refresh and expired/incorrect-HMAC checks remain available through unchanged `stun_turn_check.py`. Run both URL indexes, with a valid control immediately before each negative and newly minted credentials. A valid control must still be unexpired when tested; timed-out negatives are **unconfirmed**, never successful rejection. TTL300s/max600s, separate operation/cleanup deadlines; no retries that outlive expiry or allocation limits.

## Second-window deployment boundary

Reapproval must name: repeat preflight; pinned coturn4.18.0 build/install using retained dependencies only after a no-upgrade/removal simulation; dedicated token-marked user/private config/unit; static root-owned rollback artifacts/manifest/timer; temporary TCP/UDP3478 and UDP61000–61063; finite VPS echo/observer processes plus Mac observer/protocol clients; immediate scoped cleanup and a20-minute automatic cleanup deadline. No AIO deployment, provider rules, production daemon/Tunnel/Widget exposure, proxy/routing/TCC changes, Phase3 changes or push are included.

Provider firewall remains unobserved. If it blocks these ports, request IPv4 inbound TCP/UDP3478 and UDP61000–61063 plus required outbound public-peer UDP separately. Do not change the console/security group under host-only approval.

TCP-first establishes a currently working control before reproducing UDP. TURN-over-TCP3478 can legitimately transport **UDP relay allocations and data** and may help a UDP-blocked client network. It is not TLS443 fallback, universal connectivity, or WebRTC acceptance. Do not select a production fallback until the actual Widget/independent peer uses relay-only ICE with verified selected relay pairs and bidirectional sentinel/ACK.

### Exact sequence after fresh approval

1. Repeat Debian identity, source pin/hash/advisory, service PID/start/config hashes, private baseline ruleset, persistent nft hash, headroom, ports/range/sysctl checks. Stop on incompatible drift/insufficient resources. Simulate dependencies and reject upgrades/removals; use retained reviewed packages if sufficient. No blind autoremove.
2. Confirm absence of dedicated accounts/roots/units/timer/chain/references. Generate32-hex `WINDOW_TOKEN` (ownership marker, not REST key). Create account with `--system --user-group --home-dir /nonexistent --shell /usr/sbin/nologin --comment "codebridge-phase2-$WINDOW_TOKEN"`. Build/install pinned4.18.0 as reviewed, with safe regular-file/directory extraction. Keep service-UID source/build artifacts inside the inventoried prefix, not elsewhere where they block account removal.
3. Install private key/full config (root-only0700 key parent; key0600; full config root:service0640), unchanged relay unit and static cleanup service/timer. **Precreate** service-owned0700 `/var/lib/codebridge-turn` and `/run/codebridge-turn` before inventory, so systemd-created StateDirectory is not an unrecorded leftover. Service stop removes runtime PID files. Enable no unit.
4. Create `/var/lib/codebridge-turn-rollback` root:root0700; copy helper unchanged root:root0600. Run `python3 /var/lib/codebridge-turn-rollback/turn_rollback.py --manifest /var/lib/codebridge-turn-rollback/manifest.json --prepare --token "$WINDOW_TOKEN"`. It creates0600 receipt/exposure JSON and checks, but does not apply/start. **Do not apply the historical `codebridge-turn.nft` unchanged**: it lacks the token. Preparation error means stop, not bypass checks.
5. Validate copied source/hash, binary version and exact units with `systemd-analyze verify`; reload systemd. Start cleanup timer and verify active state/actual monotonic trigger, recording deadline privately. Only then `nft --json --file /var/lib/codebridge-turn-rollback/exposure.nft.json` atomically and manually start the relay. Timer not positively armed means no exposure/start. Cleanup at20minutes; RuntimeMax1800 is independent. No deadline extension.
6. Recheck business identity/resources. Mint/transfer fresh private credentials through existing helpers/SSH. Start with **Mac TCP** Allocate/Refresh(0), then TCP negatives with fresh valid controls. Do not rerun unrelated completed Widget acceptance. Check unused echo port/self-route; start finite same-VPS echo and await READY. Keep its config/token in a separate root-only diagnostic directory and remove explicitly.
7. Configure90-second `en0`/`eth0` observers with independent approved public STUN controls; use legitimate Mac capture privilege and existing authenticated SSH with stdin/stdout forwarding. Run UDP controller only after both capture controls validate. Require Binding, signed Allocate/permission, unique data echo, signed Refresh(0), both-interface correlation and zero drops. Failed controls invalidate missing-packet conclusions. Record failures without proxy/route/firewall changes.
8. Exercise TCP URL with the same relay-data helper, keeping confirmed protocol data separate from `unsupported-tcp` attribution. Check UDP expired/incorrect-HMAC negatives with immediately fresh valid controls: timeout is unconfirmed. Stop on resource/firewall/business anomalies; do not relax peer denials.
9. On completion/error STOP/reap echo/observers and remove owned diagnostic files; invoke fixed rollback immediately, not at the deadline. It stops owned relay/timer, verifies termination, atomically removes exact owned nft handles/empty chain, deletes unchanged inventoried private files/units/prefix/state, safely removes unused account/group. Repeat before removing audit artifacts.
10. Independently verify no dedicated process/listener/owned chain/rule/private file/unit/account remains and business PID/start/config/persistent nft hash match preflight. Compare unrelated runtime rules, not stale whole-ruleset restore. Disclose packages or drifted resources retained. Remove audit artifacts last; do not erase unexplained drift evidence.

### Independent manual fallback

Keep a second authenticated operator SSH path available; it does not depend on the helper. For independently verified unchanged owned units, `systemctl stop codebridge-turn.service codebridge-turn-cleanup.timer`; verify MainPID0, empty cgroup, no dedicated UID process/listener. If unit contents/overrides changed, do not execute foreign ExecStop: terminate only the proven owned relay PID/cgroup under deployment approval and stop/report ambiguity.

Read `nft -j -a list ruleset` privately. Match token-marked input jump/chain and exact three expressions to receipt. Delete only **current verified owned handles**, then empty token-owned chain, in one transaction. Never flush, reload nftables, delete a reused handle or restore a stale ruleset. Foreign references/rules need operator review, not deletion. After process/exposure restoration, unlink only unchanged owned files; `rmdir` empty directories and preserve unknown children. Remove account/group only after identity/membership/process/owned-file checks. Reload systemd after deleting owned units and independently verify business state. No Caddy/frps/Mihomo restart is a fallback step.

### Exercised local checks

- 62 isolated Python regressions PASS: credential/protocol behavior; real synthetic UDP/TCP peers; permission/data/integrity negatives; stale transactions; bounded teardown; capture corruption/drop/control; concurrent observer barrier; private echo and rollback ownership/partial/idempotency; TCP protocol independence from UDP controls.
- Actual nft1.0.9 in disposable Linux namespace: generated JSON check/apply, canonical match against real listing, rollback/repeat PASS; unrelated fixture rule byte-identical. Filesystem/account/systemd state used fixtures. No host/VPS firewall action.
- Actual restored VPS nft1.0.6: generated token-marked public-port transaction passed `nft --check --json --file -`, exit0/no errors. Input supplied privately through existing SSH; no remote file was created and no rule applied. This checks its older parser/chain-comment support without redeployment.
- Source compilation PASS; Linux `systemd-analyze verify` exit0 for all three units with fixture executable at relay path. Syntax/dependency resolution only, not real timer firing/startup.
- Actual disposable tcpdump captured a fresh synthetic loopback STUN control both directions: READY, STOP, `capture-valid`/exit0. Only the fixture permits loopback config; production restrictions unchanged. Unanswered fixture control returned `unconfirmed`/exit1 with controller stdin still open. No Mac/VPS attribution claimed.
- Smoke found buffered daemon stdin could abort CPython (`-6`) after failed control. Fixed shared bounded raw-fd STOP/EOF reader; regressions cover fragmented STOP, EOF and deadline exit with writer open. Fixed actual observer failure exits1 without abort. Disposable public-control DNS/UDP prerequisites were unavailable, never PASS.
- Pinned coturn4.18.0 archive/hash verified and compiled using existing Mac dependencies, without package/service installation. **New relay-data path** exercised against an actual native coturn process over TCP first, then UDP: authenticated allocation/CreatePermission, exact Send/Data echo and signed Refresh(0) acknowledged in both. This translated loopback-only fixture changes listener/relay/ports/PID path and permits loopback peers **only in its disposable private config**; it does not qualify the unchanged production private-peer-denial policy or public network. No completed Widget gate was repeated.
- Native fixture process reaped; private key/config/PID/source/binary removed. Disposable Linux container stopped/removed with all fixture packages/firewall state. No host packages/service, VPS resources, or permanent diagnostic state added.
- Separate actual diagnostic CLI process against a synthetic fragmented-TCP peer, with no observer configuration: protocol confirmed, Refresh(0) acknowledged, empty captures, `unsupported-tcp`, overall unconfirmed/exit1. It does not fabricate a full capture PASS when UDP controls are unavailable.


## Remaining gates

Rollback/client/capture local readiness is distinct from live VPS timer/relay/path evidence. Mac↔VPS UDP attribution and consistent authenticated teardown, **public VPS relay-data** roundtrip, effective privileged proxy path, and any provider firewall requirement remain OPEN/unconfirmed. Actual Widget configured STUN, forced relay-only pairs, cross-network connection, active two-Widget isolation, full document/ancestor CSP/Report-Only/violation evidence, Desktop/Mobile remain BLOCKED on their actual-host prerequisites. Existing actual Web rendering/bridge and independent Mac SDP/ICE/DTLS/DataChannel/sentinel PASSes are preserved and were not rerun.

### Sensitive-output incident

One local inspection cell intended to emit a whitelisted proxy summary ended in a private-object assignment; Eval also automatically rendered that value, including sensitive configuration fields in tool output. No values were copied into repository evidence, commits or final reports; the tool behavior was reported. Future cells terminate with a non-value expression. Treat the rendered live credentials as exposed to the tool transcript: inventory/rotation with affected-client coordination requires separate authorization; do not silently rotate or reproduce them.
