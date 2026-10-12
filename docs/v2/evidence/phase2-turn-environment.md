# Phase 2 real relay environment and deployment approval plan — 2026-10-12

**Preparation complete; deployment NOT AUTHORIZED / NOT PERFORMED. Phase 2 BLOCKED, Phase 1.6 FROZEN.** Branch `phase-2-widget-media-entry-gate`, starting HEAD `db3fa66e84f0a92102d2d25066b2cd645e8893ca`. Historical actual Web ↔ independent Mac acceptance is preserved, not rerun. No VPS/AIO packages, firewall, routes, proxy settings, services, keys or production CodeBridge daemon/Tunnel were changed. No push.

**Later authorized execution:** the operator approved one VPS-only bounded test based on `3c3e312`; [actual deployment and restoration result](phase2-turn-deployment-result.md) supersedes the preparation-only status for that finished window. VPS-local/TCP protocol successes, Mac UDP failures/path limits, the rollback-script defect and full service/firewall/private-resource removal are recorded there. The original plan below remains historical evidence, not an ongoing authorization. No TURN service remains; Phase 2 is still BLOCKED.

## 1. Verified access and topology

Read `/Users/tangxingpeng/IdeaProjects/me/aio/README.md`, `aio/AGENTS.md`, relevant network/VPS/SSH sections and the existing private ICE/sentinel harness. Documentation is historical context; the observations below came from current finite read-only commands. Inspection window includes `2026-10-12T08:42:03Z`.

| Endpoint | Actual observation | Diagnostic role / boundary |
|---|---|---|
| VPS `45.202.240.63` | Debian 12 bookworm, x86_64, kernel `6.1.0-13-cloud-amd64`; public IPv4 directly assigned to `eth0`, default gateway `45.202.240.1`, MTU 1500; global IPv6 also present; 977 MiB RAM, 691 MiB available at inspection, no swap | Preferred IPv4 coturn host. No `external-ip` mapping needed for the inspected directly assigned address. No Docker/Podman/compiler/build tools or coturn installed |
| PVE | `pve-manager/9.1.14`, kernel `7.0.2-4-pve`; `vmbr0` `192.168.0.110/24`, gateway `192.168.0.1`; VMs 100–104 running | Tailnet administration jump only; neither Tailscale reachability nor VM placement establishes independent NAT traversal |
| VM103 | Ubuntu `24.04.4 LTS`, kernel `6.8.0-142-generic`, `192.168.0.140/24` on `enp6s18`, default gateway `192.168.0.2`; Python/systemd-analyze/nft available; Go/Node/coturn/gcc/make/pkg-config absent | Reachable controlled Linux diagnostic endpoint through PVE. New executable/process deployment still needs approval. Ubuntu-built dynamic binary is not assumed compatible with Debian 12 |
| VM102 | SSH through PVE succeeded as `txp`; Windows 11 `10.0.26200`, `192.168.0.130/24`, default gateway `192.168.0.2`; Edge `155.0.4283.45`, Chrome `155.0.8059.39`; user HTTP proxy disabled, no proxy environment names | Available second browser host for controlled diagnostics. No browser was launched or user profile/account inspected; installed browser is not an authenticated ChatGPT Widget |
| VM101 | OpenWrt VM running, bridged to `vmbr0`; VM102/103 actually use its `.2` address as gateway | Nikki transparent routing remains an important confounder. PVE key-only SSH to OpenWrt was denied; a bounded controller query using protected repository authentication was unavailable/unauthorized. Actual current Nikki rules/UDP interception were not obtained |
| Mac | `en0` `192.168.1.193/24`, default gateway `192.168.1.1`; route to VPS and the measured public STUN address uses `en0`; Tailscale/admin routes and split `192.168.0.*` routes through `utun7` also present; HTTP/HTTPS/SOCKS system proxy enabled on loopback port 7897; proxy environment names present | Different observed LAN from AIO. Proxy-enabled HTTP and tunnel routing must not be mistaken for the UDP path. No route/proxy/Clash changes made |

Actual access used: Mac key SSH → PVE; `ssh -J root@100.127.78.119 root@192.168.0.140` → VM103; VM103's existing `/root/.ssh/id_vps_caddy` → VPS SSH 2222. Mac direct VPS key authentication is denied, but the VM103 key path works. The private key was not copied/read. No README plaintext credential was reproduced. VM102 uses `ssh -J root@100.127.78.119 txp@192.168.0.130` and finite read-only encoded PowerShell.

UDP egress comparison used fresh bounded RFC5389 Binding transactions, with addresses retained only in memory. Mac's public Cloudflare STUN response was confirmed in 211 ms. VM103's hostname-resolved first attempt was unconfirmed; its DNS result was global, not a `198.18.0.0/15` fake-IP. VM103 then queried the **same public STUN address** used by Mac: Binding confirmed in 614 ms, and mapped IPv4 differed from Mac. This establishes distinct effective UDP egress for those sockets, **not direct cross-NAT ICE, absence of Nikki interception, geography, or restrictive-network compatibility**. No mapped address was emitted or retained in evidence.

## 2. Actual VPS dependencies and conflicts

| Service / resource | Runtime result | Impact constraint |
|---|---|---|
| Caddy | active/running/enabled; TCP 80/443, UDP 443 listener; admin loopback TCP 2019 | Do not take 443, change Caddyfile, reload Caddy or reuse its certificate keys |
| frps | active/running/enabled; TCP 45783 control and 31933/32639/38081/38082; TLS forced; allowed forwarding ports exactly those four, maxPortsPerClient 4 | TURN ports do not overlap or require FRP forwarding/config changes |
| Mihomo | active/running/enabled; UDP 38621 Hysteria2; mixed TCP **and UDP** 38083; loopback TCP 9090 and TCP/UDP 1053; TUN false, no configured redir/tproxy listener | Preserve HY2/Bybit/proxy/DNS settings. Current VPS nft rules show no proxy interception/NAT hooks; output is accept |
| sing-box | inactive/dead/disabled | Do not activate it |
| coturn | package not installed, unit not found, no listener | Fresh isolated native service is required; no default package service may accidentally start |
| Ports | TCP/UDP 3478 unused; no observed socket in UDP 61000–61063 | Recheck immediately before deployment; no guarantee against later allocation by unrelated code |
| Ephemeral ports | `net.ipv4.ip_local_port_range=32768 60999`, reserved ports empty | Choose **61000–61063**, not initially considered 49160–49223. No global ephemeral/reservation sysctl change |
| nftables | active/exited/enabled; `inet filter` input/drop, forward/drop, output/accept at priority 0 | Preserve invalid drop, established/related, loopback and ICMP rules and all business allow rules |

Current input permits new TCP `{80,443,2222,31933,32639,38081,38082,38083,45783}`, UDP 38621, established/related, loopback, ICMP/ICMPv6. UDP 443 and 38083 listeners exist but are **not independently opened by that UDP allow rule**; do not silently repair these unrelated policy differences. `/etc/nftables.conf` contains `flush ruleset` and no include directives. Do not reload it to add TURN.

Provider firewall/security group is **unobserved**: no authorized provider-console/API session is available. Existing reachable SSH/web/HY2 proves only their paths, not new TURN ports. If the provider has an inbound allowlist, it must separately permit IPv4 TCP/UDP 3478 and UDP 61000–61063; outbound UDP to public peer endpoints and responses must be allowed. No IPv6 opening is proposed.

Read-only configuration fingerprints (not secret contents):

| Existing file | SHA-256 |
|---|---|
| `/etc/nftables.conf` | `5c298f4be36768adb3c4b09f6aaf19a8f82ea23d7b08b2dbcd3c2e7ae4f86898` |
| `/etc/caddy/Caddyfile` | `d43b974bb63b7d90f4470abdf4ff0c8aaa47202605291185a03ae585e1178888` |
| `/etc/frp/frps.toml` | `00fdbbd0cf62719eb87788555aa40e9305d91711e8074125db1cda4d88b4ccaa` |
| `/etc/mihomo/config.yaml` | `0f060c5fd3e4159d774ed55789ae0d8bfc3471f02a983554a9fe4e5ea872871d` |

## 3. Deployment decision: isolated pinned native coturn

**Reject the available Debian coturn 4.6.1-1 for a new public deployment.** `apt-cache policy coturn` reports that candidate; [Debian's security tracker](https://security-tracker.debian.org/tracker/source-package/coturn) lists it vulnerable to multiple open 2026 issues, with 4.18.0 fixed for the listed issues. The [upstream 4.18.0 release](https://github.com/coturn/coturn/releases/tag/4.18.0) is immutable and removes `no-dtls` and `no-cli`; the prepared config intentionally omits those obsolete flags. This is a current advisory check, not a claim that 4.18.0 has no undiscovered vulnerability.

Use upstream **4.18.0**, peeled commit `23c6c1d32a3d2b21a56cee65d3203bcc4ea82d2b` (annotated tag object `000296e7fdb41ed99ca325fcbd19d64404990980`). Commit-addressed source archive: `https://codeload.github.com/coturn/coturn/tar.gz/23c6c1d32a3d2b21a56cee65d3203bcc4ea82d2b`; observed SHA-256 `d7e2ee337b5298c30cc5cd365c3173d05b97c749d28e9416afa4ca907925ce15`. Verify that hash before executing build code. No mutable latest image/tag, Docker installation, new APT source, or deployment system.

After approval, install only native build requirements `gcc make pkg-config libc6-dev libevent-dev libssl-dev` using existing Debian repositories and `--no-install-recommends`. Current `apt-get --simulate` succeeded and planned **43 new packages**, no removals/upgrades in its `Inst`/`Remv` records. Repeat simulation before applying and stop if an existing package upgrade/removal or service restart appears; do not run a broad upgrade. No packages were installed in this preparation. Build as a non-login unprivileged user with `nice`, `make -j1`; install only the resulting server binary root-owned at `/opt/codebridge-turn/4.18.0/bin/turnserver`. Avoid `make install` spilling examples/default configuration into system locations.

The upstream custom configure does **not** use guessed `--disable-sqlite` style flags. Supported minimal build switches, confirmed by source and local compilation:

```sh
TURN_NO_SQLITE=1 TURN_NO_PQ=1 TURN_NO_MYSQL=1 TURN_NO_MONGO=1 \
TURN_NO_HIREDIS=1 TURN_NO_SYSTEMD=1 TURN_NO_PROMETHEUS=1 \
./configure --prefix=/opt/codebridge-turn/4.18.0
make -j1 bin/turnserver
```

This uses existing libevent/OpenSSL at runtime and no database/admin/metrics service. A native source build was exercised on Mac with existing dependencies, **without package installation or `make install`**; a Darwin binary is not deployable to Debian. The Linux build/unit must be verified during the approved deployment. Installing the distro coturn package was rejected, so its default systemd auto-start path is avoided entirely.

### Exact service and private configuration

Prepared assets in [`tools/widget-peer-spike/acceptance`](../../../tools/widget-peer-spike/acceptance):

- `coturn-public.conf`: nonsecret reviewed base; listening/relay IPv4 **45.202.240.63**, TCP/UDP **3478**, UDP relay **61000–61063**, realm `codebridge-phase2.edynasty.asia` (realm label only, no DNS/certificate change). `use-auth-secret`, fingerprint, rate-limited unauthenticated challenges; IPv4 only through unit address-family restriction. TLS and TCP relay allocation disabled; **TURN client TCP 3478 remains enabled** and carries UDP relay allocations. DTLS/CLI were removed upstream. Deny loopback/private/link-local/CGNAT/documentation/multicast peers, bound allocations/quota/bandwidth, no packet/session/auth logs. No permissive `server-relay` or loopback-peer override.
- `codebridge-turn.service`: dedicated unprivileged `codebridge-turn` UID/GID, no capabilities, strict filesystem/home/device protections, private temporary directory, state/runtime directories 0700, memory 128 MiB, no restart, manual start only, **RuntimeMaxSec=1800**, stop deadline 5 seconds. No `[Install]`, so no boot enablement. Service stdout/stderr and coturn logs are discarded to prevent address/username/session exposure; health uses protocol and systemd status, not log dumping.
- Root-owned `/etc/codebridge-turn` mode0750 root:`codebridge-turn`; full config `/etc/codebridge-turn/turnserver.conf` mode0640 root:`codebridge-turn`; REST key `/etc/codebridge-turn/rest.key` root-only0600. Runtime `/run/codebridge-turn`, state `/var/lib/codebridge-turn` owned by service0700. Root-only approval/rollback material `/root/codebridge-phase2-backup`0700. No recordings or public state/credential API.

Generate one strong REST key **after deployment approval**, privately on VPS. Do not reuse Tunnel, approval or proxy credentials. `turn_credentials.py generate-key` writes an exclusive private 64-hex-character key file; `render-config` appends it to the reviewed base into an exclusive0600 complete configuration. The controlled installation then applies group ownership/0640. Secrets never enter process arguments, logs or repository.

Mint per-case viewer credentials as `expiryUnix:randomSuffix` with Base64 HMAC-SHA1 over that username, using the literal REST key; default TTL300 seconds, maximum600. `prepare` creates private valid, expired-but-correct-HMAC, incorrect-HMAC and public-STUN ICE files exclusively0600 in an existing0700 directory. Mint on VPS as root and transfer only the selected short-lived ICE file to Mac through the existing encrypted SSH path, with no terminal output; do not copy the long-lived key into ChatGPT. Both native and Widget peers get the same selected configuration; the existing bootstrap sends credentials only in hidden `_meta`. Short-lived credentials are not a revocation mechanism for an already live allocation: explicit peer closure/deallocation and bounded service shutdown are still required.

Initial acceptance deliberately does not provide `turns:`/TLS5349 or TCP443 fallback. This avoids Caddy/certificate collisions. A network that permits only TLS443 will remain a separately demonstrated limitation, not be labeled universally supported.

### Exact firewall delta

Prepared `codebridge-turn.nft`, checked against the actual VPS with **`nft --check --file -`: exit0, no errors, no rule applied**:

```nft
add chain inet filter codebridge_turn
add rule inet filter codebridge_turn tcp dport 3478 ct state new accept comment "codebridge-phase2-turn-listener"
add rule inet filter codebridge_turn udp dport { 3478, 61000-61063 } accept comment "codebridge-phase2-turn-udp"
add rule inet filter input iifname "eth0" ip daddr 45.202.240.63 jump codebridge_turn comment "codebridge-phase2-turn-entry"
```

This is a **runtime-only additive transaction** into the inspected input chain, behind its existing safety/business rules. No separate accept base chain (which would not override another base-chain drop), no `flush ruleset`, no nftables service reload, no forward/output/IPv6/sysctl changes. Leave persistent `/etc/nftables.conf` byte-identical for this bounded acceptance deployment. A reboot loses these temporary rules and stops the non-enabled service; apply/start again only under approval. A later permanent production relay decision is out of scope.

## 4. Approved-deployment preflight, start and rollback

The following is a prepared procedure, **not executed**:

1. Recheck host identity, package simulation, security advisory/version pin, resource headroom, service states, listener/ephemeral-port ranges and absence of dedicated names. Record exact package/config/unit state; create root-only rollback backups of persistent nft file and runtime `nft list ruleset` before changing anything. Preserve every existing service fingerprint/state. Stop on concurrent drift rather than overwriting it.
2. After approved native build/package installation, install only the versioned binary, dedicated unit/private config and dedicated user/directories. Validate `systemd-analyze verify` against the installed exact binary/unit and `nft --check --file` against the additive transaction. No unrelated service restart. Check protocol listener/range declarations before opening provider/host ports.
3. If applicable, add only the approved provider ingress rules, saving their identifiers/prior state. Apply the host transaction once, record the exact jump rule handle. `systemctl daemon-reload` discovers the new unit; `systemctl start codebridge-turn` starts only it. Do not enable it. A successful systemd start alone is not health: require STUN Binding, authenticated Allocate/Refresh(0) and the invalid/expired negatives below from the intended diagnostic clients.
4. On error, operator cancellation, end of the acceptance window, or RuntimeMaxSec shutdown: `systemctl stop codebridge-turn`; verify process/socket absence. Remove the **recorded owned jump handle**, then flush/delete `inet filter codebridge_turn`. Restore/remove only owned provider rules. Do not reload a whole stale ruleset over concurrent business changes. If emergency full rollback is required, first establish no concurrent firewall changes, then atomically restore the saved complete runtime ruleset; persistent file has not changed.
5. Remove the owned unit, private config/key/credential files, versioned prefix and empty owned runtime/state/backup scaffolds; reload systemd. Remove the dedicated user/group only if created by this deployment and no longer referenced. Existing Caddy/frps/Mihomo/nftables state must match preflight. Newly installed compiler/runtime dependencies are tracked separately; do not run blind `autoremove` or remove packages now used elsewhere. Any package removal requires the approved rollback scope and a fresh simulation. Prior firewall/service exposure is restored even if safe build dependencies are deliberately retained and reported.

Caddy/frps/Mihomo carry business traffic throughout; they are not replaced/restarted/reconfigured. Residual impact is shared VPS CPU/RAM/bandwidth: single-thread nice build, relay limits, no recording/logging and 30-minute service cap bound it. Provider firewall behavior, Linux build/unit compatibility and actual cross-network ICE are not yet proven.

## 5. Executable checks and actual-host sequence

These commands consume private files, never secret argv. Paths below are operator-created0700 directories; tools refuse insecure input/overwrite. They are ready to run after the relevant deployment/host authorization:

```sh
python3 tools/widget-peer-spike/acceptance/turn_credentials.py generate-key --key-file "$PRIVATE/rest.key"
python3 tools/widget-peer-spike/acceptance/turn_credentials.py render-config \
  --key-file "$PRIVATE/rest.key" --base-config tools/widget-peer-spike/acceptance/coturn-public.conf \
  --output-file "$PRIVATE/turnserver.conf"
python3 tools/widget-peer-spike/acceptance/turn_credentials.py prepare \
  --key-file "$PRIVATE/rest.key" --output-dir "$PRIVATE/ice" \
  --host 45.202.240.63 --port 3478 --transport both --ttl 300
python3 tools/widget-peer-spike/acceptance/stun_turn_check.py --stun-url stun:stun.cloudflare.com:3478
python3 tools/widget-peer-spike/acceptance/stun_turn_check.py --stun-url stun:45.202.240.63:3478
python3 tools/widget-peer-spike/acceptance/stun_turn_check.py --ice-config-file "$PRIVATE/ice/turn-valid.json" --url-index 0 --expect allocated
python3 tools/widget-peer-spike/acceptance/stun_turn_check.py --ice-config-file "$PRIVATE/ice/turn-valid.json" --url-index 1 --expect allocated
python3 tools/widget-peer-spike/acceptance/stun_turn_check.py --ice-config-file "$PRIVATE/ice/turn-expired.json" --expect rejected
python3 tools/widget-peer-spike/acceptance/stun_turn_check.py --ice-config-file "$PRIVATE/ice/turn-incorrect-hmac.json" --expect rejected
```

Repeat credentials negatives for UDP and TCP (`--url-index 0/1`) with a valid control first. Diagnostic successful allocation must have integrity, XOR relay address and bounded lifetime, then authenticated Refresh(0) acknowledgment. Initial401, timeout, malformed/mismatched packet or unavailable server does **not** count as negative authorization PASS. Operation/cleanup deadlines are independent and finite. The requested lifetime is60 seconds; **coturn legitimately clamps it to600**. The diagnostic accepts up to the planned server600-second bound and immediately deallocates, rather than misclassifying that negotiation as a relay failure.

| Actual acceptance case | Executable/procedure and required result |
|---|---|
| STUN gathering in actual Widget | New authorized isolated peer launch with `-ice-config-file` selecting `stun-public.json`; actual Widget button drives complete gathering/UI-only signaling. Record fixed host/srflx counters, selected pairs and sentinels. Binding alone is not gathering/selected-path proof |
| Forced TURN | Choose a fresh private **relay** config with one transport URL per case (run UDP and TCP separately; multi-URL gathering is not transport attribution). Both peers must use `relay`; both selected pair local/remote types must be `relay`, plus ICE/DTLS/DataChannel and all sentinel/ACK booleans. Allocation-only diagnostic is not this gate |
| Real cross-network | Native Mac peer stays on the observed Mac uplink; actual Widget browser on VM102/home uplink is a candidate, subject to actual authenticated Widget availability and observed UDP route/proxy behavior. Record controlled topology and pair/sentinel evidence; use VM103 finite protocol diagnostic independently. Never count Tailscale administration as media traversal |
| Failure teardown | Expired/incorrect config requires no successful connection/relay/sentinel and bounded Widget/native closure. Separate protocol negatives prove TURN authentication behavior; do not infer complete WebRTC fail-closed behavior from them. Reap acceptance processes and remove private artifacts |
| Two-Widget negatives | `widget_negatives.js` runs through the **actual** `window.openai.callTool` in each real Widget. A controlled driver retains both first-exchange authority tuples privately in memory while both connections remain bound/unexpired/open; evaluate cross-capability/probe and other-instance status/close, then legitimate survival. Do not borrow tuples from the old completed/closed test, expose them in Console/chat, or override host metadata. Exceptions/transport failure are `unconfirmed`, not demonstrated rejection. If the host supplies no ID, document the existing nonce fallback and its limits rather than claim full host-ID isolation |
| Host policy chain | `host_policy_snapshot.js` is read-only in the selected actual document and emits feature names/booleans only. Separately follow [existing DevTools procedure](phase2-network-host-security.md#precise-operator-chrome-devtools-procedure-not-yet-executed) for each creator/ancestor/document response, CSP/Report-Only, sandbox, Permissions-Policy and sanitized existing violations. API absence/unknown or unavailable response is not unrestricted/absent policy |

The unchanged Widget closes automatically after its sentinel run. Two-Widget active-authority testing therefore needs a separately reviewed controlled host driver that holds the test connections open; the committed negative function alone does not provide that driver or claim actual-host execution. Accessible authenticated frame control remains an external prerequisite (current browser relay target attempt returned ToolError). No host bridge/metadata was mocked for acceptance. Existing server-side `go test -run '^TestMCP'` cases remain executable local negative evidence, not a substitute for that actual-host gate.

**Any temporary ChatGPT connector/Tunnel switch or native daemon restart needs separate new approval.** Before proposing it, inspect active Runs, browser/computer operations and pending approvals, prepare exact current LaunchAgent/binary/routing rollback and capture original tools. Prior temporary authorizations are finished. Restore and verify original production tools/local health and an actual operator ChatGPT remote-health call after any newly approved exposure. No such switch/restart occurred here.

## 6. Exercised local readiness, limitations and security remediation

- 22 deterministic Python credential/protocol tests PASS; new JavaScript snippets parse. Throwaway script execution confirms missing policy APIs remain unknown and tool exceptions remain unconfirmed. This is script logic only, **not actual host evidence**.
- Pinned coturn4.18.0 source built on Darwin with existing OpenSSL/libevent and supported minimal switches, without installing packages or installing a service. A private loopback-only listener (PID56527) ran a translated local config (listener/address/PID path adjusted); STUN Binding, valid REST Allocate plus authenticated Refresh(0) over UDP/TCP, and expired/correct-HMAC plus incorrect-HMAC rejection over UDP/TCP were actually exercised. Logs were discarded and no credentials/addresses emitted.
- First valid UDP/TCP smoke detected the diagnostic's incorrect60-second response bound: coturn returned an integrity-verified600-second allocation and cleanup was acknowledged. Source `stun_adjust_allocate_lifetime` confirmed the minimum clamp. Fixed the diagnostic, added a meaningful lifetime/teardown regression, reran valid UDP/TCP: PASS with deallocation acknowledgment. This was a **local diagnostic defect**, not VPS/Widget implementation FAIL. No selected WebRTC relay pair or relay sentinel is claimed.
- Stopped/reaped local coturn: exit0, signal null, PID absent; removed private key/config/credential directory and temporary source/binary after validation. No local installed package/service or remote artifact remains.
- Actual provider firewall, current OpenWrt transparent UDP policy, Linux native build/unit startup, real Widget STUN/relay/cross-network, actual two-Widget fencing, Desktop/Mobile and full host policies remain unexecuted or unavailable as described. Historical Web/Mac/local-STUN PASSes are not replaced by these diagnostics.
- AIO README/config history contains plaintext credentials. Remediation is separate: privately inventory still-active values, migrate documentation to credential references, rotate exposed live credentials with affected-client coordination, and decide on history cleanup. Do not reproduce values, silently rotate anything or rewrite the AIO repository from this Phase2 branch.

## 7. Exact approval request

Approve **VPS relay deployment only**: the specified native build prerequisites and pinned4.18.0 build/install; dedicated user/private key/config/unit/directories; temporary runtime input rules TCP/UDP3478 and UDP61000–61063; conditional matching provider firewall rules if the operator can identify/control them; manual bounded service start; finite protocol/negative diagnostics from approved Mac/AIO endpoints; the scoped stop/removal/rollback above. Re-simulate/re-preflight and abort on unexpected package/service/firewall drift. No AIO package/process deployment is bundled; running the prepared helper there requires its own approval if files/processes must be added.

This approval **does not** authorize Caddy/frps/Mihomo changes, proxy/VPN routing changes, IPv6/TLS443 exposure, production CodeBridge daemon/Tunnel changes, credential rotation/history rewrite, Phase3 edits or push. A separate actual-host/temporary-exposure authorization is required later. Until the operator explicitly approves the deployment, stop here with Phase2 BLOCKED and no TURN/cross-NAT/ChatGPT acceptance PASS.
