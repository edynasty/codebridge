# Phase 3 Native Pi tools signed release candidate — 2026-10-18

Status: **native Pi seven-tool core and unified bilingual authorization UX are deployed in production at `f5a618c62e0bef9fba6a09f253ac80aaefc7ec60`, schema 8. Signed isolated grant/restart/revoke PASS; automatic Simplified Chinese selection and settled progress-indicator behavior are verified from the installed signed App. Production is healthy with matching Files+Shell Full Development Access grants. Real ChatGPT seven-tool acceptance still requires connector refresh into a session with the production MCP mounted.**

## Product contract

Commit `8c4d965ad11a3789caac617328282e72fbf1bc1a` exposes Pi's seven native coding tools through the unified CodeBridge V2 MCP:

- default: `read`, `write`, `edit`, `bash`;
- optional: `grep`, `find`, `ls`.

There is no eighth shell helper and no legacy Native Files `list` alias. Existing Agent, Computer, Browser, project and approval tools remain separate.

`read`, `write`, `edit`, `grep`, `find` and `ls` share the existing canonical-path Native Files engine and durable schema-v7 principal/root/action grants. `grep` needs read authority; `find` and `ls` need list authority. Directory symlinks are not traversed. `.git` and `node_modules` are skipped by recursive search. `write` atomically creates or replaces a file whose parent already exists. `edit` applies one or more exact, unique, non-overlapping replacements against one source snapshot and publishes with digest compare-and-swap.

`bash` executes a non-interactive command on the real macOS host as the daemon user. It does not invoke OMP, V1 or Docker. Input is `command`, absolute existing `cwd`, and optional timeout seconds. The command is sent on stdin to the user's login shell. stdout/stderr are combined and bounded to a 1 MiB tail; result includes exit code, timeout, cancellation, truncation and wall time. Cancellation, MCP disconnect, timeout, revocation and daemon shutdown terminate and reap the whole process group. A normally exiting shell is also followed by process-group cleanup, so detached descendants do not become unmanaged orphans.

The shell environment is deliberately minimal and does not inherit CodeBridge/tunnel secrets. The login shell can establish the user's normal development PATH; real tests exercised `/bin/zsh`, `uname -s`, `pwd` and file reads on Darwin. Production Git/Maven/Node calls remain part of the live ChatGPT gate, not this isolated claim.

## Authority and audit boundary

Schema v8 adds `native_shell_grants`. A shell grant is separate from Native Files because `cwd` is not a sandbox: a command can access everything available to the daemon's macOS user and existing TCC state. Scope is therefore displayed truthfully as `macos_user_identity`, never as a directory boundary.

Authority is bound to the daemon-selected authenticated principal:

- remote: configured tunnel identity;
- local MCP: same macOS UID.

MCP cannot create or widen authority. Grant/status/revoke exist only on signed same-user App-role Host IPC with Runtime capability and a live signature recheck. Grant creation additionally requires `confirm_full_user_shell=true`. The App menu names the blast radius and supports exact revocation. Revocation closes admission, cancels and reaps every active command, waits for audit completion, then durably revokes before reopening admission.

Audit stores caller class, principal, grant, canonical cwd, result flags and SHA-256 of the command. It never stores command text or output. Migration creates no implicit grant. Grant creation/revocation and matching journal facts commit atomically.

This does not request or bypass Full Disk Access, Files & Folders, Screen Recording, Accessibility or Input Monitoring. CodeBridge policy and macOS TCC remain independent gates.

## Source verification

Observed on the candidate source:

- `go test ./...`: 22 packages passed, 16 packages had no tests.
- `go vet ./...` and `go build ./...`: PASS.
- `go test -race ./internal/runtime ./internal/projectops ./internal/daemon`: PASS; daemon package completed in 259.416 seconds.
- `swift test --package-path desktop/macos`: PASS; CodeBridgeApp suite reported 63 tests with zero failures. Existing compiler warnings were unchanged and non-fatal.
- plugin package verification: 14 local checks passed; live MCP was correctly skipped without production credentials.
- real Unix MCP regression calls all seven tools, validates Darwin/pwd and the write-read-edit-read-search-Bash lifecycle, persists authority across daemon restart, then proves revoke denial.
- timeout, request cancellation, revocation, daemon shutdown, background-descendant cleanup, output bounds, secret redaction, pre-authority cwd non-disclosure, audit and migration failure paths are covered by behavioral tests.

The updated launchd `unified-smoke` ran against both a source binary and the signed payload. The signed run recorded 17 PASS checks, including exact Pi seven discovery, absence of `list`, default denial for both caller classes, Native Files and Shell audits, bearer rotation, files-only schema equality and private resource cleanup. Its four unrelated positive gates remained explicitly BLOCKED because offline acceptance does not claim Computer/App/Browser/ChatGPT production behavior.

## Signed artifact

Candidate directory (ignored build output):

`desktop/macos/build/production-release-native-pi-8c4d965-20261018`

Apple Development identity, Team `HXAV5ALQQG`, hardened runtime and secure timestamp were observed. Strict/deep verification and exact designated requirements passed for App, probe and daemon. `CFBundleVersion` is the full source commit.

| Artifact | SHA-256 |
| --- | --- |
| App executable | `58e4a7791c44665051710db71765c15e7b00964e6fce2da336505207e3d8f1d2` |
| Probe | `e5f321404f3343dee7ee36be5871d72048fe11d1b9ffbf2abf302e01cfa3a302` |
| Signed daemon payload | `1c9c8ab2116ce62f509c1b7f825f953832bb6d8df78473ee1fea884b37e6aaee` |
| Info.plist | `02dd2b53a9aabcf808c36b448eb6737bda4818b95be80e81fa95e4e4d5181f8c` |

A disposable external copy of the signed daemon was launched by launchd. The real signed App executable established mutually verified Host IPC, created one `local_mcp` shell grant, and an actual MCP `bash` call returned `Darwin` and canonical `/private/tmp/...` cwd. After daemon restart the same grant remained usable. Signed-App revoke then made the same call fail with `native_shell_grant_required`. All temporary launchd, DB, socket, grant and helper resources were removed.

## Migration and rollback

A disposable real-binary sequence used installed production daemon `80f01e8` and candidate `8c4d965`:

1. old daemon created/opened schema 6: integrity `ok`;
2. a consistent pre-v8 SQLite snapshot was made: schema 6, integrity `ok`;
3. signed candidate opened the same store: schema 8, integrity `ok`, zero `native_shell_grants`;
4. the automatic pre-migration backup reopened as schema 6, integrity `ok`;
5. the pre-v8 snapshot was restored and old daemon reopened it as schema 6, integrity `ok`.

Rollback is therefore restore-based, not a down migration. The production maintenance window must remain quiescent until acceptance: returning to `80f01e8` requires stopping every v8 writer and restoring the verified pre-v8 consistent database, which intentionally discards v7/v8 grants and any post-snapshot journal. Binary-only rollback is not eligible because the old daemon supports schema 6, not schema 8.

## Unified native authorization UX and production deployment

Commits `1948b7272756467a77dc1e72b5d3e0969d84ccd9` and `e4e1026998f682b23e50c84c7efe02509e7713b2` replace the ordinary two-step Files/Shell ceremony with one signed-owner **Full Development Access** decision:

- one compact task-oriented menu shows connection, full-access state, pending approvals, completed tasks, Run history, and a Settings & Diagnostics submenu;
- one native window explains Files, full-user Shell, duration, authenticated endpoint, macOS TCC boundaries and the non-sandbox Shell risk;
- the primary action requires a risk acknowledgement and performs one app-only Host IPC command; advanced file-only, shell-only and folder-scoped controls remain under Advanced Permissions;
- both grants are replaced or revoked in one SQLite transaction. An injected second-half insert failure leaves no partial new grant; a failed replacement preserves the original pair; revoke repairs pre-existing partial state;
- grant and revoke serialize Native Files effects, close Shell admission, stop active Shell process groups and then advance both authorization generations;
- English and Simplified Chinese resources cover the menu, unified window, approvals, notifications, Completion Inbox, Runtime Inspector, credentials, advanced permissions, errors, empty/stale states and locale-aware dates. Raw IDs and wire timestamps remain only in selectable diagnostic details;
- zero pending approvals has no empty submenu. Loading, disconnected, stale, partial and failed states remain distinct and fail closed.

The product binary includes a read-only native visual acceptance mode:

```text
CodeBridge --development-access-demo --demo-language en|zh-Hans --demo-state disabled|partial|enabled|error [--demo-screenshot <png-or-pdf>]
```

It constructs the real AppKit permission window from synthetic display-only state, never opens Host IPC and cannot grant or revoke authority. English, Simplified Chinese partial, and error-state windows were rendered from both the debug binary and the genuinely signed candidate. The signed candidate initially exposed a packaging defect because SwiftPM's resource bundle was absent; the build was corrected to seal `CodeBridgeMac_CodeBridgeApp.bundle`, rebuilt, and the signed binary then rendered both languages successfully.

Final signed candidate:

`desktop/macos/build/production-release-development-ux-e4e1026-20261018`

| Artifact | SHA-256 |
| --- | --- |
| App executable | `56ce357e75bd0786fbc78c1aa510fac4089d0c591df6d1b16a5d2410a06877fd` |
| Probe | `dd4fbc081e56bdbbe4a53d52fa552d460bdef0fcca456148fcd22a3a726abc37` |
| Signed daemon payload | `9f1cece6413236876790b6d2b4433d961a5d804f3aa4f4904c195f669527e33e` |
| Info.plist | `118f2220cac6ade0418b1a982a539a6507274017781f04457eb7bdbfe66778cd` |

`CFBundleVersion` and `codebridged version` both equal the full `e4e1026…` commit. Apple Development Team `HXAV5ALQQG`, hardened runtime, secure timestamp and strict/deep signature verification passed.

A disposable external copy of this exact signed daemon plus this exact signed App proved:

1. initial unified status `disabled` for the bound test tunnel principal;
2. one confirmed command created matching broad Files and full-user Shell grants at the same timestamp;
3. real MCP `bash` returned `Darwin` and the exact repository `pwd`;
4. daemon restart preserved the pair and Bash returned `restart-persisted`;
5. one unified revoke returned `disabled`;
6. subsequent Bash and read calls failed with `native_shell_grant_required` and `native_files_grant_required`;
7. all private sockets, DB, token and binaries were removed.

Production was then updated with the established quiescent, same-volume replacement flow. Runtime Only App exited, launchd daemon/tunnel stopped, the signed App/daemon/probe were replaced, the unchanged reviewed plist was bootstrapped, and Runtime Only App restarted. No installer, schema migration, credential, tunnel identity, Docker, macOS TCC or production grant mutation was performed. Recovery snapshot:

`~/Library/Application Support/CodeBridge/recovery-development-ux-e4e1026-20261018T091840Z`

Post-deployment observations:

- daemon/tunnel/App PIDs `8312` / `8329` / `8349`; Tunnel `/readyz` returned `ready`;
- runtime health version was exercised through the exact App/daemon pair: schema 8, remote true, zero active Runs, zero pending approvals, TCC guard safe with all three Computer preflights false;
- database integrity `ok`, schema max 8, zero live Native Files grants and one live Shell grant;
- unified status `partial`, accurately projecting that pre-existing Shell-only authority for the production tunnel principal; deployment neither widened nor revoked it;
- deployed hashes exactly match the candidate; plist SHA remains `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`;
- installed signed App rendered English disabled and Simplified Chinese partial windows via the read-only native demo.

## Automatic Simplified Chinese correction

The first production UX build still displayed English under the host preference list `[zh-Hans-CN, ko]`. This was reproduced directly: the packaged resource bundle contained `zh-Hans` and `en`, but Foundation selected `en` because the main App bundle declared only its English development region and production lookup delegated entirely to `Bundle.module`.

Commit `6fb9aa6676d4df0f0c4b9ca25230add98b658798` fixes the actual selection and packaging boundary:

- production lookup now resolves region-specific preferred languages against available localizations, including `zh-Hans-CN` and `zh_CN` to `zh-Hans`;
- the main App declares `en` and `zh-Hans` and carries both `.lproj` directories, so AppKit and `InfoPlist.strings` share the same language contract as the SwiftPM resource bundle;
- a regression exercises the host's exact `[zh-Hans-CN, ko]` preference and the region-specific localized string path.

Corrected signed candidate:

`desktop/macos/build/production-release-development-ux-6fb9aa6-20261018`

| Artifact | SHA-256 |
| --- | --- |
| App executable | `b1579108f4e0a674f590d734c8639866bda5e8dfe27e3c3e3381b8a32044a21a` |
| Probe | `dece67d939047ef6e471c029f3553b37559fc2b565f11c780c4686e365326ae6` |
| Signed daemon payload | `40d4fff7746610bf445e7c139ab90ef381332f5f2bb2767eec35ffa9f5223f84` |
| Info.plist | `da6e36fe319c3c8a8f3ec2cfb57a0cdb38838f14e3063e93cc52670b4ad1120a` |

`CFBundleVersion` and `codebridged version` equal the full `6fb9aa6…` commit. Strict/deep verification passed. The signed candidate, and then the installed production App, rendered the partial Full Development Access window in Simplified Chinese **without** a demo language override.

The same quiescent deployment procedure replaced App, daemon and probe while preserving the reviewed launch plist. Recovery snapshot:

`~/Library/Application Support/CodeBridge/recovery-locale-6fb9aa6-20261018T173154`

Post-correction production observations: daemon/tunnel/App PIDs `18544` / `18549` / `18554`; Tunnel `/readyz` returned `ready`; database integrity `ok`, schema 8, zero active Runs, zero pending approvals, zero live Native Files grants and the same one live Shell grant. Installed hashes match the corrected candidate and plist SHA remains `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`.

## Settled progress-indicator correction

The enabled window screenshot exposed a static progress glyph next to **Revoke Full Development Access**. It was not an active request: `stopAnimation` had run, but AppKit's `NSProgressIndicator.isDisplayedWhenStopped` default left the stopped indicator visible. Commit `f5a618c62e0bef9fba6a09f253ac80aaefc7ec60` disables stopped display while retaining the indicator during real status reads and grant/revoke mutations.

`swift test --package-path desktop/macos` remained PASS at 63 tests, and debug, signed-candidate and installed-production enabled-state renders no longer contain the settled indicator. Corrected signed candidate:

`desktop/macos/build/production-release-development-ux-f5a618c-20261018`

| Artifact | SHA-256 |
| --- | --- |
| App executable | `c4e1a8726d56980642d7f5d4723676e67dd2b3ad4a13b234deed7353d4eaa0f4` |
| Probe | `b7298fa2c1cae75162d9975215a21f2cb9ad8bfd1fc696726a8b2358d2d540d8` |
| Signed daemon payload | `c224ff8a3b3deef4e649f0355bd3a097fc1d7c035a891e16f31fce18167e94eb` |
| Info.plist | `ba8e6dbbfb3ffe1738f3d1e013f57d3aece60d4f0709375e08d89d30371d4cb0` |

Strict/deep verification passed and both App/daemon versions equal the full commit. The same quiescent replacement procedure used recovery snapshot `~/Library/Application Support/CodeBridge/recovery-spinner-f5a618c-20261018T174032`. Post-deployment daemon/tunnel/App PIDs were `25372` / `25390` / `25987`; Tunnel `/readyz` returned `ready`; database integrity remained `ok`, schema 8, zero active Runs and pending approvals. The matching Files and Shell grant IDs, principal and creation timestamp were unchanged across deployment, proving the user's completed unified authorization was preserved. The reviewed launch plist SHA remains `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`.

## Remaining acceptance gate

The user completed the signed native Full Development Access ceremony; production now has one matching Files+Shell pair for the authenticated tunnel principal. The remaining platform gate is to refresh the ChatGPT CodeBridge connector into a session that mounts the seven native schemas, then execute `uname -s`, repository `pwd`/`git status`, write/read/edit/read, grep/find/ls and the Bash cross-check. The current engineering session cannot dynamically add the production connector and cannot truthfully substitute local ingress smoke for a ChatGPT-origin call. No OMP session, V1 or Docker path is involved.
