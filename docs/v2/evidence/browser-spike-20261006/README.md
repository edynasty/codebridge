# Browser Production Strategy Spike — 2026-10-06 / 浏览器生产策略实证 Spike

Status: **EMPIRICAL SPIKE, NOT PRODUCTION ACCEPTANCE.** Baseline `dbb22b7`. Closes the two open Phase 1.6 blockers (design §13.1/§13.2): headed managed-browser TCC/Keychain/Local Network behavior, and the production managed-browser build strategy. [中文](#中文) below. Evidence: [summary.json](summary.json), [log extract](log-extract-tcc-keychain.jsonl), [run records](.) (raw harness output per candidate).

## Topology / 拓扑

Real production topology: the launchd-owned external daemon (`~/Library/Application Support/CodeBridge/bin/codebridged`, PPID 1, Team `HXAV5ALQQG`) spawned the spike harness through its fixed Phase0 probe path, so every browser engine was a true child of the production daemon, in both headless and headed modes. macOS 27.0 (26A428). Disposable profiles only; the user's daily Chrome profile was never touched; no `tccutil reset`; no Keychain secret was ever read by the spike itself (attribute queries only).

## Candidates / 候选

| | A — user-installed Chrome | B1 — Chrome for Testing (as shipped) | B2 — CfT re-signed with the production identity |
| --- | --- | --- | --- |
| Version | 154.0.8037.98 | 154.0.8037.92 (pinned) | 154.0.8037.92 (pinned) |
| Signing | Google LLC `EQHXZ8M8AV`, strict verify PASS | ad-hoc linker-signed only (CDHash `786f68a4…`), outer bundle fails strict verify | `com.google.chrome.for.testing` / Team `HXAV5ALQQG`, strict deep verify PASS (after nested libs re-sign) |
| Auto-update | **live GoogleUpdater + Keystone agents** | none | none |
| OSCrypt item | `Chrome Safe Storage` (shared with daily Chrome) | `Chromium Safe Storage` | `Chromium Safe Storage` |

## Observed / 实测

1. **Cookie/profile continuity (A16 core):** headless → headed → close → headless on the SAME managed profile preserves cookies and localStorage for every working candidate (A, B1, B2). All cookies v10-encrypted, persistent, **not** mock-key decryptable → real login-keychain OSCrypt key in all modes.
2. **Singleton forwarding:** a managed launch with dedicated `--user-data-dir` never forwarded into the running user Chrome; a second launch onto a live engine's profile exits in 0.3–3.5 s (exit 21) while the first engine stays healthy; clean close leaves no `Singleton*` files, crashes leave them (stale-lock probing is meaningful).
3. **Permission prompts:** camera/microphone/geolocation/notifications denied with no visible prompt in both modes; `Browser.setPermission(denied)` accepted for `camera`,`microphone`,`geolocation`,`notifications`,`display-capture`; `--deny-permission-prompts` also works. **Defect found:** `getDisplayMedia` hangs (pending > 6 s) even after `display-capture` denial while Chrome polls `kTCCServiceScreenCapture` at ~1 Hz — screen capture must be refused at the engine surface, not via CDP permission denial.
4. **TCC attribution:** every daemon-child Chrome TCC request carries requesting=<browser>, responsible/subject=codebridged path. Camera preflight Unknown, Microphone preflight Allowed for **both** A and B — no candidate-specific TCC inheritance; prompts would be attributed to the daemon.
5. **Keychain / OSCrypt (decisive experiment, B2):**
   - A and B1: **no prompt ever** (A shares the daily Chrome DR/`Chrome Safe Storage`; B1's item ACL is cdhash+path bound to the unmodified bundle).
   - B2: plain **Allow is per-process only** — every new launch re-prompts. Two distinct prompts exist: the item-secret read (action 24) and XARA team-id validation (action 65538). **One `Always Allow` each** → the app DR is written into the item ACL; afterwards same-build relaunches and a **daemon restart** are prompt-free with zero securityd activity (7.6 s silent run). An **in-place re-sign (browser-update simulation, changed signature) makes the prompt return** and needs one new local `Always Allow`.
6. **Local Network:** LAN fixture on the host's own LAN address loads in both modes (proxy exceptions route `192.168.0.0/16` direct); the router target returns `ERR_EMPTY_RESPONSE` (router-side, not a Chrome block); no Local Network prompt or denial events in any window. LAN BrowserSites work; the fresh-subject LN prompt path was not exercisable.
7. **Version determinism:** `Browser.getVersion` answers over the pipe for every candidate; A's live updaters make the installed version mutable without CodeBridge action; B is operator-pinned.

## Contamination incident / 污染事件

Between 22:25:50 and the 22:42 daemon restart the daemon path's `kTCCServiceScreenCapture` state flipped from not-granted to Allowed. The restarted daemon's own `CGPreflightScreenCaptureAccess()` returned true, so **`DAEMON_COMPUTER_TCC_MUST_BE_NONE` failed closed** (probe refused, health degraded) — the invariant enforcement works. Only two `TCCAccessSetInternal` writes appear in the whole capture, both during the user_chrome permission-probe window (21:48:42 `universalAccessAuthWarn`; 21:49:51), and no write is visible in the flip window, so attribution is inconclusive; the flip coincided with the user handling interactive OS security dialogs while GUI browser windows existed. This is exactly the F2 contamination class the design prohibits. The user must remove the daemon's Screen Recording grant in System Settings (no reset was run by the spike).

## Decision / 决策

**Production contract: dedicated CodeBridge-controlled Chromium bundle signed with the production identity (B2 pattern).** Not the user's Chrome: it shares the Safe Storage key and LaunchServices/TCC identity with daily browsing and auto-updates on Google's schedule, defeating qualified-build determinism. Requirements: all nested code signed coherently (a partial re-sign crashes at first use — observed, fixed, re-verified); per-launch DR + version verification against the profile's qualified build range (§3.1 unchanged); **one-time local human Keychain provisioning per qualified build identity** (two `Always Allow`s the first time; one after each signed update) — after provisioning, background/headless/headed launches are prompt-free across daemon restarts; mock-keychain stays a documented non-production fallback; screen capture refused at the engine surface.

Not proven: real-account login/OAuth, CfT fresh-subject Local Network prompt, locked keychain, live auto-update mid-profile.

## 中文

**结论：生产采用 CodeBridge 自有的、用生产签名身份重签名的专用 Chromium 构建（B2 模式）。** 实测要点：同一受管 profile 上 headless↔headed 的 cookie/localStorage 双向连续性全部通过（v10、真实钥匙串密钥）；专用构建的 `Chromium Safe Storage` 读取需要一次性本地人工授权（首次两问：XARA 团队 ID + 条目密钥），此后同一构建身份的全部后台/无头/有头启动跨 daemon 重启均无提示；浏览器更新（签名变化）会再次出现一次提示，需一次新的本地授权——这应成为 §9 的显式本地步骤而非"后台提示"。用户 Chrome 因共享 Safe Storage 密钥与 LaunchServices 身份、且自动更新破坏限定构建确定性而被否决。缺陷与修正：`display-capture` 的 CDP 拒绝不能阻止 `getDisplayMedia` 挂起，屏幕采集必须在引擎层面拒绝；嵌套代码必须整体重签（部分重签会在首次使用时崩溃）。另观察到守护进程 ScreenCapture 授权被意外写入后 `DAEMON_COMPUTER_TCC_MUST_BE_NONE` 按设计熔断；用户需在系统设置中移除该授权（本 spike 未运行 tccutil reset）。
