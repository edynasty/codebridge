# Phase 2 authorized VPS-only coturn deployment result — 2026-10-12

**Bounded deployment completed and fully stopped/removed. Phase 2 remains BLOCKED; Phase 1.6 FROZEN. No ChatGPT Widget, selected WebRTC relay pair, cross-NAT sentinel, media or takeover acceptance is claimed.** Execution baseline `3c3e312fa9d6138a3f247bd5721047cc557529d0` and [deployment plan](phase2-turn-environment.md). The operator explicitly authorized VPS-only dependencies/build/user/private configuration/runtime nft/manual service/protocol tests/cleanup, **not** provider-console firewall changes, ChatGPT MCP switching, temporary Widget exposure, native daemon restart or AIO changes.

**Subsequent preparation, no redeployment:** [rollback repair, Mac path findings and second-window procedure](phase2-turn-second-window.md) addresses the defects below without reusing this deployment authorization. Historical results remain unchanged.

## Preflight and scope

Current finite SSH preflight at **13:09:00 UTC** verified Debian12, directly assigned public IPv4, no coturn/dedicated paths/user or proposed port collision, ephemeral range32768–60999, available memory671080KiB, root filesystem2615572KiB available (47% used). Existing service state/PID/start identity and four configuration hashes matched the prepared baseline. APT installed-state comparisons verified **43 new packages, zero existing upgrades/removals**. An initial diagnostic misclassified APT's architecture brackets as old-version brackets; querying actual dpkg installed status corrected this before installation. No incompatible drift was found.

Actual administration was Mac → PVE → VM103's existing private VPS SSH key → VPS2222. This is administration only: no AIO files/packages/services/routing/proxy/VM configuration were changed. The key was neither read nor copied. No Phase3 or production CodeBridge files/processes were changed. Protected Mac build/icon files were not edited/staged/committed.

Current [Debian security tracker](https://security-tracker.debian.org/tracker/source-package/coturn) continued to list vulnerable4.6.1-1 versus fixed4.18.0 for the listed issues; selected pinned upstream4.18.0 remained appropriate. No version fallback or distribution coturn installation.

## Actual installation, build and startup

- Installed reviewed native dependencies with `--no-install-recommends --no-upgrade`, noninteractive and list-only needrestart mode. A temporary `policy-rc.d` refusal prevented package service-start/restart hooks; absent before, removed immediately afterwards. No existing packages upgraded/removed and business service identities remained unchanged. The SSH transport ended with a broken pipe **after** the remote script emitted install exit0; subsequent dpkg/service inspection confirmed completion. The package transaction was not repeated.
- Downloaded the commit-addressed source and verified SHA256 `d7e2ee337b5298c30cc5cd365c3173d05b97c749d28e9416afa4ca907925ce15`. First conservative archive check rejected example certificate symlinks; no extraction/build had occurred. Excluded link entries from the native build extraction. Debian's Python lacked `extractall(filter=...)`; validated regular-file/directory types and safe paths explicitly before extraction instead. No example certificate/key was installed.
- Created non-login `codebridge-turn` UID995 and compiled with its unprivileged identity, nice10, `make -j1`, reviewed minimal feature environment. Installed **only** `/opt/codebridge-turn/4.18.0/bin/turnserver`; version4.18.0 verified. Binary SHA256 `a1f314c585ce58a843315a7f9920a114a0885b4ad7a676c39db435265b7751c7`. Post-build memory700636KiB available.
- Private service configuration root:service0640; REST key0600 in a root-only0700 subdirectory `/etc/codebridge-turn/private`. This subdirectory preserves the credential helper's private-parent invariant while the service reads its group-readable complete config. Only short-lived credential files traveled to Mac through SSH; long-lived key never left VPS.
- Installed the reviewed manual-only/static systemd unit; actual Linux `systemd-analyze verify` exit0, no diagnostics. `RuntimeMaxSec=1800`, no restart, memory128MiB, exact listener/range/quota/private-peer restrictions unchanged.
- Rechecked all business service identities/config hashes/runtime firewall immediately before exposure. Actual `nft --check` passed, then applied only the reviewed `inet filter codebridge_turn` chain and owned input jump (handle26), TCP/UDP3478 and UDP61000–61063. Persistent nft file, forward/output/IPv6 policy and existing business rules were untouched.
- Manual start **13:21:11 UTC**, PID1622803, active/running/static. Mid-test memory7131136 bytes and5 tasks. Explicit stop completed **13:36:31 UTC**: **15 minutes20 seconds**, below30-minute maximum. No boot enablement/permanent TURN deployment.

## Protocol evidence: real VPS and approved Mac

Tests use committed `stun_turn_check.py`, private time-limited credentials and bounded protocol/cleanup deadlines. No raw addresses, username, credential, nonce, packet payload or key is reported. VPS-local tests addressed the configured public IP from VPS; they are local protocol evidence, not external traversal.

| Case | VPS local | Mac to advertised public endpoint |
|---|---|---|
| UDP STUN Binding | PASS | PASS |
| UDP valid Allocate + authenticated Refresh(0) | PASS | **FAIL / inconsistent path**: initial Allocate timeout; later allocation succeeded but Refresh(0) failed |
| TCP valid Allocate + authenticated Refresh(0) | PASS | PASS |
| UDP expired correct-HMAC credential | PASS | Observed rejection once, **not qualified PASS** without reliable valid UDP/deallocation control |
| TCP expired correct-HMAC credential | PASS | PASS after valid control |
| UDP incorrect-HMAC credential | PASS | Timeout/unconfirmed; **not PASS** |
| TCP incorrect-HMAC credential | PASS | PASS after valid control |

All seven VPS-local cases passed. Mac TCP valid control and both credential negatives passed. Allocate success checked integrity, relay attribute and bounded lifetime; acknowledged Refresh(0) is required. Initial challenge/timeout is not negative-authorization evidence. No permission/channel-binding/media data was sent through allocated relay ports; range61000–61063 data reachability is **unproven** even though allocations were created there.

### UDP/path limitations and failed diagnostics

Mac UDP initial valid Allocate timed out after approximately8seconds. Subsequent bounded inspection showed an initial401 challenge plus post-auth error after the original300-second test credentials had expired; that expired control was not credited as valid. Fresh300-second credentials reproduced Allocate timeout. A final fresh attempt produced a relay allocation but failed Refresh(0); service shutdown destroyed any outstanding allocation. This is an actual protocol/teardown acceptance failure on the observed Mac path, **not proof of a coturn authentication implementation defect or a cloud-provider firewall block**.

Finite tcpdump capture emitted only counts/type/interface metadata and kept raw packets in memory, never saved. `eth0` captures reported zero3478 packets **even during successful Mac STUN/TCP controls**. This prevents attributing those controls to direct external-interface ingress. **[INFERENCE]** The existing proxy/tunnel path may deliver traffic elsewhere, or the observation window/path was insufficient; no direct/public-ingress or independent-NAT claim follows. A final `any`-interface capture lost its SSH output (exit255), so its attribution is unconfirmed. Earlier SSH banner timeout and transport interruptions were retained, not counted as network PASS. All finite captures ended; final inspection found no tcpdump process.

The Mac's existing proxy/tunnel influence was not changed. No proxy disabling, route change, AIO/OpenWrt change, external new endpoint or repeated old Widget acceptance was used to manufacture a PASS. Provider firewall/security-group state is still **unobserved**. No provider rule was changed. If future direct-path inspection establishes a provider allowlist, request separate authorization for IPv4 TCP/UDP3478 and UDP61000–61063, with necessary outbound UDP/response allowance. Current failures alone do not justify opening more ports or taking443.

## Rollback defect and actual restoration

An auxiliary30-minute systemd timer was armed to invoke an owned rollback helper. Its generated Python contained an incorrectly escaped newline string and was **not syntax-validated before arming**. Explicit invocation failed with `SyntaxError` before stopping anything. This is a deployment-procedure defect, not a TURN test result; the helper's timeout cleanup cannot be credited as proven. The independently reviewed service's `RuntimeMaxSec=1800` remained effective as configured; automatic deadline firing was not exercised.

After identifying the failure, executed explicit scoped stop/removal successfully: stop only `codebridge-turn`, stop its timer, delete only the owned commented input jump and owned chain, delete all private key/config/credential files. No stale whole-ruleset restore, business restart or persistent firewall reload. Future timed cleanup must be a separately syntax-checked file with exercised idempotent rollback before exposure, not nested unvalidated source generation. No further service run occurred.

Final restoration inspection **13:38:19 UTC**, followed by unit/process identity checks:

| Existing resource | Restoration result |
|---|---|
| Caddy PID1263716 | active/running/enabled; PID/start timestamp unchanged |
| frps PID116148 | active/running/enabled; PID/start timestamp unchanged |
| Mihomo PID1592230 | active/running/enabled; PID/start timestamp unchanged |
| nftables | active/exited/enabled, unchanged |
| Caddy/frps/Mihomo/persistent nft files | All four SHA256 hashes unchanged |
| Runtime `nft -j list ruleset` | Exact preflight hash restored |
| TCP/UDP listening set | Exact preflight set restored; no TURN listener/range socket |
| Existing TCP80/443/2222/31933/32639/38081/38082/38083/45783 | Fresh local TCP connect smoke PASS |
| TURN process and capture processes | Absent |
| TURN unit and auxiliary timer/service | not-found/inactive/dead |
| Dedicated user/group | Absent |
| Source/binary/config/key/state/runtime/backup paths | Removed |
| Temporary package policy hook | Removed |
| Mac credential directories/generated Python cache | Removed |

This proves service/process/config/firewall/listener continuity and local TCP availability, **not an unexecuted end-user business transaction or actual ChatGPT remote health**. Those historical acceptance results are preserved, not rerun. No other daemon/Tunnel/App changes.

### Residual packages

The **43 approved newly installed build dependencies remain**. No runtime TURN, private keys, public rule, service/unit/user or temporary source/binary remains. Retention follows the approved plan's safe rollback: do not blind-autoremove newly shared dependencies or remove packages without a fresh removal simulation/authorization. Existing package versions remain unchanged, existing removals zero.

Installed retained package names:

```
binutils binutils-common:amd64 binutils-x86-64-linux-gnu cpp cpp-12 gcc gcc-12
libasan8:amd64 libatomic1:amd64 libbinutils:amd64 libc-dev-bin libc6-dev:amd64
libcc1-0:amd64 libcrypt-dev:amd64 libctf-nobfd0:amd64 libctf0:amd64
libevent-2.1-7:amd64 libevent-core-2.1-7:amd64 libevent-dev
libevent-extra-2.1-7:amd64 libevent-openssl-2.1-7:amd64 libevent-pthreads-2.1-7:amd64
libgcc-12-dev:amd64 libgomp1:amd64 libgprofng0:amd64 libisl23:amd64
libitm1:amd64 liblsan0:amd64 libmpc3:amd64 libmpfr6:amd64 libnsl-dev:amd64
libpkgconf3:amd64 libquadmath0:amd64 libssl-dev:amd64 libtirpc-dev:amd64
libtsan2:amd64 libubsan1:amd64 linux-libc-dev:amd64 make pkg-config:amd64
pkgconf-bin pkgconf:amd64 rpcsvc-proto
```

## Next actual Widget prerequisites

1. This bounded service is gone. A new relay window needs **fresh deployment authorization**, including a validated rollback artifact and current business/port/firewall checks. Do not reuse this finished authorization for a permanent service.
2. Establish/attribute the actual Mac public UDP path and repeat the failed protocol/teardown cases after a justified path correction. Proxy/VPN changes require separate explicit authorization. An independent authenticated Widget endpoint's own ICE path must be observed, not inferred from administration/Tailscale or installed Windows browser.
3. Ask separately for any ChatGPT MCP/Tunnel switching, temporary Widget exposure or native daemon restart. Before exposure inspect active work/approvals and prepare exact current plist/binary/routing rollback; retain original tool restoration/actual remote-health acceptance requirements.
4. In the real Widget/native pair: configured STUN candidate gathering; both peers `relay` for forced TURN; selected relay/relay pairs and bidirectional sentinel/ACK; bounded credential-negative/disconnect teardown. Allocation alone does not close any of these gates. Then actual cross-network, two-Widget isolation, document/ancestor CSP/Report-Only/violations and Desktop/Mobile evidence remain necessary.

No fallback architecture, second public stateful service, production media streaming or remote takeover was implemented. No push.
