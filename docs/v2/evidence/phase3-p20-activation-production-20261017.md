# P20 lifecycle release production integration and activation gate (2026-10-17)

## Verdict

- **Production code update: PASS.** Exact source `b6a78d5fc919ba4dcfb50778da5a354a6bdb8d10`, candidate `desktop/macos/build/production-release-activation-b6a78d5-20261017/`, manifest SHA-256 `6add45a55b2a0319846ebe70ddd150dd02b97b3b6408adf0decd823bcd8f5ffb` are installed.
- **P20 restricted activation engineering: READY_FOR_SEPARATE_ACTIVATION_APPROVAL.** Exact operator/model/thinking limits and signed IPC projection pass a zero-inference isolated launch. Production role remains disabled and zero-authority.
- **P27 external memory/LaunchAgent harness: PASS (reused). P27 real Keychain: OPEN / BLOCKED_EXTERNAL.** No official substitute closes the specified Developer ID release-identity gate; this host has one Apple Development identity and no owner/foreign Developer ID Application private keys.
- **Rollback: not triggered.** Recovery material is retained. No production Browser, Provider, Grant, approval, Files authorization, Keychain item, Docker, D-R or C-widget operation occurred.

## Production transaction

Preflight revalidated the exact manifest, source identity, strict signatures, secure timestamps, installed baseline, original B plist, override state, schema6 database and zero active authority. Active Runs, total Runs, ProviderSessions, BrowserSessions, ComputerSessions, Pending approvals, active Grants and Policy rules were all zero. Files remained `remote_ai=false`, `local_mcp=false`.

The existing Runtime Only App exited normally, and the original Daemon/Tunnel were booted out. A consistent SQLite backup and exact old App/Probe/Daemon/B artifacts were recorded before replacement. A known Docker Desktop Virtualization.framework reader held DB/WAL/SHM read-only descriptors; no non-CodeBridge writer existed. This accepted read-only state did not substitute for the writer-free SQLite backup.

App replacement used a same-volume atomic swap; the external Daemon used same-volume atomic replacement. The existing B plist was bootstrapped unchanged. Installer was not used. New processes:

| Component | PID | Actual state |
|---|---:|---|
| unified Daemon | 37936 | health `ok`, exact `b6a78d5fc919ba4dcfb50778da5a354a6bdb8d10` |
| original Tunnel child | 37950 | running, restarts 0, original control-plane identity/configuration |
| signed App | 37974 | `--runtime-only` |

Installed artifact identity:

| Artifact | SHA-256 | Identifier / Team | CDHash |
|---|---|---|---|
| App executable | `3a8095a109f490cfa0c526c471a3cd2b3c54fad3afbca3a8148da8a8e908e9a5` | `com.codebridge.app` / `HXAV5ALQQG` | `f8fc9e980d8ee32d5f066d492dd31607bf682bea` |
| Probe | `d34d4b60902c81bf5c8270956b337ff63769303b68cc7745f915dba1b0b01554` | `com.codebridge.probe` / `HXAV5ALQQG` | `5d9b9db5d2b178f358e720447184431c81d10e91` |
| Daemon / payload | `d3eb68df95d5c855df367a359d0688c3b72c558f909b31061f5806fcc6a15e8d` | `com.codebridge.daemon` / `HXAV5ALQQG` | `b50ee1bf27300c2e2f34146e4d8c712deb96f376` |

All three passed the candidate's Apple-anchor, exact Team/Identifier, strict/deep where applicable, hardened-runtime and secure-timestamp checks. Payload and external Daemon are byte-identical.

## Actual production acceptance

- Store: schema 6, SQLite integrity `ok`, foreign-key violations 0. Sessions 6 and Projects 2 remained. The complete pre-release 275-event Journal prefix remained byte-for-field identical; one expected `computer.state.recovered` event was appended at position 276.
- MCP: real Unix Streamable HTTP `initialize` and `tools/list` returned remote 32 / local 29. App-only tools stayed absent from the local model surface. Widget v2, v3 and v4 resources all read with MIME `text/html;profile=mcp-app`, 9910 bytes and SHA-256 `92151c99f60109f94ab5b42140fb3366264f19e2954636912b3376d7504edb82`.
- Runtime Only: the actual menu reported `CodeBridge — Runtime Only (no Computer host)`. Runtime Inspector returned `0 Runs loaded`; Browse Grant management was present; Completion inbox returned zero retained items. Runtime status reported schema6, six open Sessions, no active Browser/Computer/Run, host reporting false, tunnel running and zero pending approvals.
- Signed Host IPC: a real signed app-role fixture read `model_policy_status` as disabled with empty provider/model/thinking, limits 4096/120 and qualification `unknown`; Run count was zero.
- Security: daemon TCC guard `safe=true`; Screen Recording, Accessibility and Input Monitoring preflights were false. No ComputerEngine, input monitor or HostStateReporter was created by Runtime Only.
- Configuration: original B SHA-256 remained `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`; launchd override remained enabled. Files stayed false/false. Shared credential and YAML references were retained. A process match under the historical Native Files path is the current Tunnel's intentional shared credential-path reference, not resurrection of the retired Daemon/Tunnel.
- Final smoke after all local work: Daemon 37936 remained exact b6a78d5, health `ok`, Tunnel 37950 running/restarts0, schema6, active/total Runs 0, pending approvals 0, Computer sessions 0, Journal 276; Runtime Only PID 37974 remained running.

## P20 zero-inference activation qualification

Q0/Q1 used only private `/private/tmp` data/run/socket paths and two run-owned launchd jobs. They did not touch production data or the production job.

1. The retained OMP CLI/SDK is exactly 18.10.0; CLI SHA-256 is `6eef202ac779f0c0c79c2ff30ad0e3b5942fd1af1f1de83c4cbef8142883a591`. The four SDK security-source pins match the frozen contract. Ambient OMP is 18.11.3 and is therefore not an eligible fallback.
2. The operator-owned `~/.omp/agent/models.yml` was loaded without printing or copying credential material. Native `createAgentSession` bound `local/deepseek-v4.1-flash`, API `openai-completions`, requested/effective thinking `medium`, fallback disabled, exactly six Browser tools, no MCP manager and no mounted tools. Inference requests and credential requests were zero.
3. The exact installed Daemon started in isolation with the future full flag set: physical external Daemon shim, retained OMP 18.10.0, retained qualified Chromium, explicit provider/model/thinking, 4096-byte task and 120-second admission deadline, `login_keychain`, and Tunnel disabled. A launchd-isolated signed app-role fixture read:
   - `enabled=true`
   - `provider=omp`
   - `model=local/deepseek-v4.1-flash`
   - `thinking=medium`
   - `max_task_bytes=4096`
   - `max_wall_seconds=120`
   - Run count 0.
4. Provider calls, Browser launches and authority creation were all zero. Both jobs booted out with exit 0; their private root was removed and both labels were absent afterward.

Targeted non-cached race regressions then passed:

- runtime exact browse management, Session archive cleanup-unknown, all delegated authority/revoke/regrant/concurrency/replay tests: PASS, 17.712 s;
- daemon replay/deadline, archive drainage, concurrent replay, deny preservation, signed-control authorization, exact retirement while disabled, complete binding and MCP cancel-policy tests: PASS, 10.723 s;
- provider cancellation, descendant reap, deadline/error and native-history tests: PASS, 3.358 s;
- ordinary Agent MCP authority/replay, MCP bearer and Host IPC role separation: PASS, 2.620 s;
- Inspector private/bounded projection, cross-scope isolation and role-deny invalidation: PASS, 4.257 s.

No defect was found after the deployed b6a78d5 correction, so no second rebuild, signature or candidate was created.

## Restricted activation contract

A future activation is a separate production change, not part of this release. It must use one existing open Session/Project, one new ephemeral profile, one canonical BrowserSite, one exact session-scope non-Once `browser.browse` Grant, one approval-bound Once role-v2 `agent.start` Grant, one bounded Run and a new idempotency key. No named profile, Open Login, vault, secure_fill or credentials are included.

The exact B diff must add the frozen shim/provider/model/thinking/limits/OMP/Chromium flags. It must not use ambient OMP, automatic fallback or `mock_keychain`. P26/login-keychain system prompt behavior remains a STOP condition: do not click a prompt, change TCC/ACL or switch crypto mode to force progress.

Prepared but not installed: `deploy/launchd/production-review-20261017/P20-activation.plist` (SHA-256 `9b53a49533f2711d0a47e387b1486cb165b78290d5569b7a93d1f81bad9a838c`), `activation-assets.json`, and `offline-validation.json`. Existing B argv is preserved as an exact prefix; all existing environment/non-argv values are unchanged. The only environment addition is `PATH=/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin`, required because the native OMP path resolves Bun through daemon PATH. Before bootstrap, OMP 18.10.0 and qualified Chromium must be atomically staged and verified at their stable CodeBridge vendor/browser destinations; retained snapshot paths are source/recovery material only.

Independent P20 review found no lifecycle, authorization, rollback or code-versus-activation contradiction. It specifically confirmed atomic grant tombstone/audit/cancel, post-commit Session drainage with explicit cleanup-unknown, original GrantID/deadline monotonicity and the required freeze→cancel/drain→retire→close→role-off order.

Retirement order is: freeze admission; signed `run_cancel`; verify Provider/callback/browser lease drainage; signed exact `browser_delegate_revoke` or unpinned `browser_grant_revoke`; revoke unused approval-bound Once; close/archive the Session; stop the ephemeral Browser through its owner; verify zero live authority and cleanup; then restore role-off B. Role-off alone is not revocation. Binary rollback to `09c39ea2` is eligible only after role-off, zero authority and complete cleanup are independently re-established on the current schema6 DB.

## P27 disposition

Apple's current documentation distinguishes two facts:

- Keychain ACL tracking is based on a code's designated requirement; it is not inherently limited to Developer ID.
- Apple requires Developer ID Application signing (not Apple Development) for a distributable notarized macOS product outside the Mac App Store.

Therefore Apple Development can exercise local Security.framework mechanics, but it is not an equivalent proof of the Roadmap's exact release identity, notarization posture or update continuity. Reclassifying it as equivalent would lower the accepted gate. The hardened P27 harness has completed every no-certificate part: private external Daemon, real signed IPC, LaunchAgent restart, namespace/revision/origin lifecycle, bounded result Oracle, identity sealing and cleanup recovery. Real Keychain remains blocked before item creation because the host has only one Apple Development identity and lacks:

1. an owner Developer ID Application certificate with private key;
2. a different-Team Developer ID Application certificate with private key;
3. explicit isolated login-Keychain Q0-Q7 authorization and the byte-exact production-Daemon read Oracle.

No production or personal Keychain item was accessed.

Independent P27 security review confirmed the harness fails closed before DB/backend startup, seals Team/identifier/SHA/CDHash/designated requirement, keeps secret material off argv/output, and retains owned recovery ledgers. It also confirmed two release blockers remain independent and must not be relabeled: real different-Team Developer ID/login-Keychain Q0–Q7 has not run, and the read-equality Oracle is an acceptance-only `p27qualification` artifact with timestamp disabled rather than byte-exact distributable product code.

Primary Apple references:

- [Developer ID certificates](https://developer.apple.com/help/account/certificates/create-developer-id-certificates/)
- [Notarizing macOS software before distribution](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution)
- [TN2206: macOS Code Signing In Depth](https://developer.apple.com/library/archive/technotes/tn2206/_index.html)

## Independent risks and evidence

C-widget remains BLOCKED on genuine ChatGPT host delivery. The Jenkins token event remains OPEN for account-owner rotation; no secret-bearing environment or raw launchd output was read. D-b strict WITH/WITHOUT comparison remains optional and nonblocking. These do not weaken or expand P20 authority.

Restricted evidence root (0700):

`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-activation-production-20261017T153643/`

Key receipts: `preflight.json`, `recovery-material.json`, `transaction.json`, `post-deployment-acceptance.json`, `mcp-registry-production.json`, `signed-production-runtime-read.json`, `omp-runtime-activation-contract.json`, `model-binding-redacted.json`, `session-contract-current.json`, `isolated-role-readiness.json`. Credential values are absent.

## Cancelled activation cleanup closure

The later single-activation attempt did not receive a timely human decision and was cancelled without reusing the expired approval. Cleanup archived test Session `ses_e1eb0a4edc5388c97caad844f01d7538`, deleted both owned ephemeral profiles, and left zero active Runs and zero BrowserSessions. The signed Host IPC oracle then read ModelPolicy/operator as disabled with no provider, model, or thinking binding and zero Runs. Approval state contained zero pending requests and zero approval-bound Once Grants. The preserved role-off B plist remains the recovery configuration.

Restricted receipts: `activation-cancel-cleanup.json`, `approval-status-cleanup.json`, `role-off-after-cancel.json`, and `recovery-B.plist` under the evidence root above. No expired approval, Grant, Session authority, or Browser resource was reused.
