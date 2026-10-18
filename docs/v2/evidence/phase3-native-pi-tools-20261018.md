# Phase 3 Native Pi tools signed release candidate — 2026-10-18

Status: **signed isolated candidate PASS; not deployed. Production remains `80f01e8124d88e7f9383d5a49c5bae00403c6fde` on schema 6 with no Native Files or Native Shell authority created by this work.**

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
- `swift test --package-path desktop/macos`: PASS; CodeBridgeApp suite reported 57 tests with zero failures. Existing compiler warnings were unchanged and non-fatal.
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

## Remaining release gates

No production file, launch job, credential, Tunnel identity or TCC setting was changed while producing this candidate. Remaining gates are deliberately separate:

1. explicit authorization for a controlled production maintenance window and restore-based schema rollback contract;
2. backup and exclusive-writer preflight, signed App/daemon/probe atomic replacement, schema 6→8 migration and health checks;
3. one human Native Files grant for selected roots/actions and one separate Native Bash Trust grant for the real remote tunnel principal;
4. connector/plugin refresh so ChatGPT discovers the new schemas;
5. real ChatGPT calls for all seven tools, daemon restart persistence, then explicit revoke/denial verification.

Until those gates complete, source, signed isolated, production and real ChatGPT acceptance must not be conflated.
