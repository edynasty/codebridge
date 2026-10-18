# Phase 3 Native Files durable trust delegation candidate — 2026-10-18

Status: **source candidate; not deployed; production Native Files policy and macOS privacy permissions unchanged.**

## Root cause

The previous Native Files gate stored `caller_class -> bool` only in `nativeFileGate`. `newNativeFileGate` constructed a fresh false map on every daemon start. The only grant operation was the same-UID `files-control.sock` command with a full-access confirmation flag. Consequences:

- every restart intentionally discarded the grant;
- `remote_ai` described a routing class, not an authenticated principal;
- the grant could not represent selected paths or actions;
- a local terminal command, not the signed App, was the owner ceremony;
- the durable journal could audit file calls but did not own the grant lifecycle.

Repeated terminal grants were therefore implementation behavior, not a macOS TCC requirement.

## Minimum trust contract

A Native Files grant is durable CodeBridge policy with all of these fields:

- exact caller class: `remote_ai` or `local_mcp`;
- authenticated principal ID selected by the daemon, never supplied by MCP;
- canonical existing directory roots;
- an explicit subset of `read`, `list`, `write`, `edit`;
- creation, revocation and reason timestamps in store schema v7;
- matching durable `native_file.grant.created` and `native_file.grant.revoked` journal facts.

There is at most one live grant per `(caller_class, principal_id)`. Calls fail closed when the principal is unavailable, no live grant exists, the action is outside the grant, the canonical path escapes the roots, or request audit cannot be committed. Symlinks are resolved before authorization. Revocation is serialized with Native Files effects: acknowledgement waits for an already admitted effect, then blocks later admissions. It cannot undo a completed write.

### Principal binding and its limit

For remote ingress the current authenticated endpoint principal is `tunnel:<control-plane-tunnel-id>`. The tunnel ID comes from daemon configuration and is not accepted from tool input. The existing ingress bearer still authenticates delivery. A changed tunnel ID cannot inherit a grant.

This identity granularity is the configured CodeBridge tunnel endpoint, **not** a ChatGPT account, person, conversation or individual OMP run. Every authenticated caller delivered through that endpoint shares the endpoint grant. A future per-user assertion would require a separately verified control-plane identity contract; this change does not invent one.

For local MCP, the visible principal is the same macOS UID plus `local_mcp`. It intentionally means all same-UID local MCP clients, not a unique process. The App labels that blast radius. `caller_class` alone is never the durable key.

## Grant authority and UX

Grant creation exists only behind `runtime.command` on Host IPC. The connection must be the same-user App role, negotiate the Runtime capability, pass the configured code-signing requirement during handshake, and pass a live signature recheck for every command. MCP has no grant tool or remote grant endpoint. `files-control.sock` remains same-UID status/emergency-revoke only; its old grant request is denied and audited.

The production-facing owner path is **CodeBridge.app → Native Files Trust…** in Normal and Runtime Only modes:

1. show the exact authenticated principal and existing live grant;
2. choose one or more folders with the native folder picker;
3. choose read/list or read/list/write/edit;
4. explicitly confirm the scope until revoked;
5. show the live grant and offer exact revocation later.

Selecting `/` is broad trust over every path reachable by the daemon's OS identity. The warning states that blast radius and requires a separate broad flag. Folder-scoped trust is the default path.

One genuine owner App gesture is required after this candidate is installed. Legacy grants are not imported: the old in-memory boolean had no durable authenticated principal, path scope or action scope that can be verified. A stable existing tunnel ID may be the new grant's principal, but its existence is not evidence that the owner previously granted broad filesystem authority.

## macOS consent boundary

This policy does not request, create, copy or bypass Full Disk Access, Files & Folders, Screen Recording, Accessibility or Input Monitoring. CodeBridge policy may authorize a call that macOS still denies. The App text keeps OS consent and CodeBridge delegation separate. This source task does not alter current production TCC state.

## Persistence, crash safety and rollback

Schema v7 adds only `native_file_grants` and indexes. Opening a v1-v6 store uses the existing pre-migration SQLite backup and one migration transaction. A failed v7 transaction leaves the prior ledger/version and no partial authority table. Grant row plus creation audit, and revocation state plus revocation audit, commit atomically.

Schema rollback is restore-based, not a down migration:

1. stop the v7 writer;
2. retain the v7 database for audit/recovery;
3. restore the automatically created v6 backup as a complete SQLite database;
4. start the old v6 binary only on that restored v6 store.

An old binary must not open a v7 database. Restoring v6 intentionally removes v7 grants; authority fails closed and requires a new owner gesture after returning to v7.

## V1, V2 and OMP interoperability

- V1 run history remains an explicit read-only import into a V2 Project/Session. This change does not reinterpret a V1 run ID as a V2 provider continuation.
- The original Linux OMP session was transferred with OMP's native `session pack` / `session unpack --cwd`, resumed once on macOS under the same Session ID to finish this candidate, and then exited. It is not a V2/OpenAI provider continuation and is not used for subsequent work.
- Native Files trust authorizes only the selected file operations for the bound ingress principal. It does not authorize agent launch, shell, Browser, Computer, project registration or approval decisions.
- OMP session reuse remains the Runtime contract: an already registered owner Project/Session may supply a legitimate provider `continues_run_id` where the OpenAI Native Files provider supports it. A V1 OMP run ID is not assumed compatible.

## Release gate

Before production activation, all of these remain required:

1. full Go and Swift suites on the candidate source;
2. isolated v6→v7 migration, interrupted migration, reopen and restored-v6 checks;
3. a signed candidate App/daemon built with the production designated requirement;
4. isolated real Host IPC status/grant/restart/use/revoke with the signed App and a temporary folder;
5. verification that diagnostics, unsigned/changed peers, MCP and the control socket cannot grant;
6. explicit owner review of principal/actions/paths in the native App;
7. production backup and separately approved maintenance window.

No source test substitutes for Developer ID signing, notarization, the real production tunnel binding, a real ChatGPT tool call, or macOS TCC observation.

## Observed candidate verification

- `go test ./...`: 22 packages passed; 15 packages had no tests.
- Focused Native Files/schema v7 tests passed across `internal/daemon`, `internal/runtime` and `internal/projectops`; the same three packages passed under Go's race detector.
- `swift test`: CodeBridgeIPC 97, CodeBridgeComputer 66 and CodeBridgeApp 55 tests passed. This also repaired a pre-existing App decoder mismatch that rejected the server's already-supported unbounded Project/Always grants and hid exact revocation.
- The isolated signed build completed with the available Apple Development identity. The App, probe and embedded daemon satisfied strict/deep signature verification and their designated requirements. This proves local development-signing feasibility, not Developer ID distribution, notarization or production activation.
- Disposable launchd `unified-smoke` reported 17 PASS checks and cleaned its private resources. It proved default denial for both caller classes, control-socket self-grant denial, audit metadata, restart denial/bearer rotation, files-only schema compatibility and diagnostics Runtime refusal. Its signed daemon observed Screen Recording preflight true, therefore `safe=false`; Computer start failed closed with `daemon_tcc_unsafe`. No capture or input occurred and no TCC setting was changed. Signed-App positive, qualified Browser and live ChatGPT remained explicitly BLOCKED by that offline smoke.
- The signed-owner lifecycle itself was exercised over a real temporary Host IPC Unix socket with the production role/capability checks and live-signature recheck, using the test verifier seam rather than a production identity. Grant/status/store/audit/revoke passed. A real owner click in a signed App remains a release gate.

## Phase 2 handoff

After durable Native Files trust is accepted, Phase 2 remains the next target: the live remote desktop window. Reuse the same signed App owner surface, authenticated endpoint identity, journal and visible revocation pattern. Screen capture and control still require genuine macOS Screen Recording/Accessibility/Input Monitoring decisions as applicable, plus the existing Computer session/controller/human-hold policy. Native Files trust must not be widened or treated as Computer consent.
