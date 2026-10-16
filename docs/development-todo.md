# Development Todo

This file tracks engineering execution and quality work. Product capability milestones remain in [../TODO.md](../TODO.md).

Todo IDs are stable references for implementation, commits, reviews, and test evidence.

## P0 — release and security gates

### INT-001 Real ChatGPT OAuth linking

- [ ] Choose a currently RFC 8707-compatible external authorization server for the production smoke.
- [ ] Run `codebridge-doctor --url ...` and pass authorization-server metadata checks.
- [ ] Obtain a real user access token for the exact CodeBridge resource.
- [ ] Pass authenticated Doctor `list_devices`.
- [ ] Pass authenticated Doctor `mcp_workspace` (`list` round trip) through a live Agent.
- [ ] Link the same MCP endpoint in ChatGPT.
- [ ] Verify first authenticated `list_devices` Tool call from ChatGPT.
- [ ] Verify one safe source-reading flow from ChatGPT.
- [ ] Verify reconnect/reauthorization or refresh behavior.
- [ ] Confirm audit records contain subject/tool/device/workspace metadata but no source body/token/path leakage.
- [ ] Record provider/version/date and exact verified configuration in the OAuth provider guide.

**Done when:** real ChatGPT UI → OAuth provider → CodeBridge `/mcp` → Manager → live Client succeeds and the evidence/configuration is documented.

### MGR-001 Tenant/account scoping

- [x] Define `account_id`/tenant ownership model.
- [x] Bind OAuth subject/account to device visibility.
- [x] Add tenant/account key to persistent device records.
- [x] Scope Registry lookups by account.
- [x] Scope MCP `list_devices`, `list_workspaces`, and every device Tool call by account.
- [x] Scope Admin operations appropriately.
- [x] Add cross-tenant negative tests for every lookup path.
- [x] Migrate existing single-user state safely.
- [x] Update architecture, OAuth, admin, and deployment docs.

**Done when:** an authenticated subject cannot discover or call another account's device even when it knows the device ID. *(Verified by `TestOAuthAccountScopingCrossTenant` in `cmd/client/mcp_account_scoping_test.go`.)*

### MGR-002 Agent websocket write serialization

- [x] Serialize the `registered` acknowledgment with the same mutex `Registry.Call` uses for `WriteJSON`.
- [x] Add a race-detector regression run covering register-ack overlapping an immediate tool call.

**Done when:** `go test -race` on the Manager↔Client WebSocket integration test no longer reports concurrent `WriteJSON` on the agent connection.

### SEC-001 Filesystem security regression matrix

- [ ] Add table-driven cases for absolute path, `..`, symlink escape, sensitive symlink alias, broken symlink, and sensitive workspace root.
- [ ] Add filename edge cases for spaces and Unicode names (the quoted-Git-path and rename-output cases went away with the removed git tools; `git` now runs through `bash`, which returns raw output).
- [ ] Add nested sensitive directory cases.
- [ ] Add tests for path replacement/race resistance around direct reads.
- [ ] Add Windows-specific path cases where behavior differs.
- [ ] Verify every file-returning Tool uses the same policy boundary.

**Done when:** all current file surfaces (`list`, `read`, `edit`, `write`, `apply_patch`, `rollback_patch`) share a tested containment + sensitivity policy.

### SEC-002 Secret leakage regression suite

- [ ] Seed test workspaces with recognizable fake secrets.
- [ ] Assert fake secrets never appear in default `list` or `read` output (`bash` output is deliberately unfiltered — the permission gate, not output filtering, is the control).
- [ ] Assert physical workspace roots never appear in success or error responses.
- [ ] Assert audit JSONL never contains fake source content, tokens, enrollment codes, credentials, search queries, or physical paths.
- [ ] Assert local sensitive-file opt-in restores only the intentionally documented behavior.

**Done when:** one integration suite proves the default remote surface cannot expose seeded secret material.

### CI-001 Race detector gate

- [x] Add `make test-race` (native cgo toolchain; real capability fixtures disabled).
- [x] Add Linux CI `race` job using `go test -race ./... -count=1` through the Make target.
- [x] Verify all Go packages locally under race detection: Darwin arm64 PASS, no package exclusion. Linux job execution remains unobserved until a future authorized push/CI run.
- [x] Include Registry pending-call/disconnect/replacement tests in the all-package race gate.

**Implementation acceptance:** local full non-cached race PASS ([evidence](v2/evidence/phase3-runtime-inspector-20261016.md)). **Remote gate still OPEN:** Linux CI green and required-check/branch-protection enforcement are not claimed; no push or remote settings change was authorized.

### CI-002 Static/security analysis

- [x] Add pinned `govulncheck` v1.9.0 via `make vulncheck` and Linux CI.
- [x] Add pinned `staticcheck` v0.8.2 via `make staticcheck` and Linux CI.
- [x] Add Gitleaks 8.30.1 full-history gate with checksum-verified CI binary and exact independently reviewed nonsecret exceptions; credential-shaped same-line canaries remain detected.
- [x] Pin all three analyzer versions.
- [x] Document local commands and platform limits.

**Implementation acceptance:** vulnerability scan 19→0 reachable advisories, Linux-target static analysis PASS, Secret scan/negative canaries PASS. **Overall OPEN:** native Darwin retains one ACL syscall SA1019 without a semantically equivalent no-cgo wrapper; remote Linux CI green / required checks remain unobserved ([evidence](v2/evidence/phase3-security-gates-20261016.md)). No warning suppression or security-policy relaxation.

### CI-003 Unified local CI command

- [x] Add `make ci`.
- [x] Include fmt check, non-cached tests, vet, build/package, and isolated plugin archive smoke.
- [x] Keep main CI workflow aligned with `make ci`; cross-build and race jobs remain separate.
- [x] Document the command in README and development standards.

**Done:** local `make ci` PASS, including a countertest with real-fixture opt-in flags inherited but explicitly unset by the target ([evidence](v2/evidence/phase3-runtime-inspector-20261016.md)). No remote GitHub run is claimed.

### OPS-001 Production deployment smoke

- [ ] Add a non-secret deployment smoke script around `codebridge-doctor`.
- [ ] Check HTTPS health.
- [ ] Check RFC 9728 metadata.
- [ ] Check authorization-server metadata.
- [ ] Check public Admin blocking.
- [ ] Optionally accept an environment-provided real access token.
- [ ] Optionally verify one device/workspace via a metadata-only `list` round trip.
- [ ] Return machine-readable non-zero status on failure.

**Done when:** a deployment can be acceptance-tested without manually assembling curl commands.

### OPS-002 Release artifact smoke

- [ ] Verify release checksums in CI.
- [ ] Start each native Linux release binary in a smoke job where practical.
- [ ] Verify `--version` output on packaged Manager/Client/Doctor.
- [ ] Verify release archive contents do not contain credentials, local state, or source-test fixtures with fake secrets.
- [ ] Document rollback to the previous release.

**Done when:** a tag proves the published artifacts, not only source builds, are usable.

## P1 — coding intelligence

The symbol and dependency-graph helpers below are legacy Client aliases, not advertised MCP tools: the Manager registers no symbol or graph tool, and `customToolsForAccount` drops any custom-tool preset whose target is not a builtin, so none of them are reachable over MCP. The Client still routes them for older custom-tool wrappers, so the remaining items here are legacy-only maintenance.

### MCP-101 `find_symbol` (legacy client alias; not advertised over MCP)

- [x] Define language-neutral input/output schema.
- [x] Return logical paths only.
- [x] Bound result count and runtime.
- [x] Apply sensitive-file policy.
- [ ] Add Java/TypeScript/Go fixtures.
- [ ] Add client-dispatcher integration test (the alias is not advertised by the Manager, so it cannot be exercised over MCP).

### MCP-102 `find_references` (legacy client alias; not advertised over MCP)

- [x] Define stable symbol identity/input.
- [x] Prefer LSP when available.
- [x] Add bounded fallback strategy.
- [x] Apply sensitive-file policy.
- [ ] Add false-positive/false-negative fixtures.

### MCP-103 `read_symbol` (legacy client alias; not advertised over MCP)

- [x] Return the smallest useful symbol range.
- [x] Bound bytes/lines.
- [x] Preserve logical path only.
- [x] Apply sensitive-file policy.
- [ ] Add truncation behavior/tests.

### AGT-101 LSP adapter foundation

- [x] Define local adapter interface.
- [x] Implement process lifecycle/cancellation.
- [x] Never expose arbitrary LSP process control remotely.
- [x] Add Java adapter.
- [x] Add TypeScript adapter.
- [x] Add Go adapter.
- [x] Add startup timeout and crash recovery (fall back to portable parser).
- [x] Keep all indexes/processes on the Client machine.

### AGT-102 tree-sitter fallback

- [x] Define supported languages (Go, Java, TS/JS via portable parser; tree-sitter rejected to stay CGO-free).
- [x] Keep parsing/indexing local.
- [x] Bound repository scan size/time.
- [x] Apply sensitive-file exclusions before parsing.
- [ ] Add equivalence tests against LSP for representative fixtures.

### AGT-103 local code index

- [x] Define cache directory and lifecycle.
- [x] Never upload index to Manager.
- [x] Add size limit/eviction.
- [x] Exclude sensitive paths.
- [x] Invalidate safely on repository changes (mtime+size keys).
- [x] Document how to delete/rebuild the index (delete files under the index dir; rebuilt on next scan).

### MCP-104 repository dependency graph (legacy client alias; not advertised over MCP)

- [x] Define graph schema.
- [x] Support Maven first (multi-module).
- [x] Add npm/Go support later.
- [x] Bound graph size.
- [x] Keep physical paths out of graph output.
- [ ] Add representative multi-module fixtures.

## P2 — controlled write mode

Account scoping (MGR-001) is complete. P2 write mode is implemented with local opt-in and smoke verification; the remaining P0 test/regression gates below should land before enabling write mode in shared/production deployments.

### SEC-201 Per-workspace write opt-in

- [x] Add explicit local configuration (CODEBRIDGE_WRITABLE_WORKSPACES / writable_workspaces JSON / --writable-workspaces).
- [x] Default disabled.
- [x] Remote MCP caller cannot enable it (agent enforces its own local set; writable flag only travels agent→manager).
- [x] Advertise write capability only for opted-in workspaces (list_workspaces flags writable).
- [x] Audit every write attempt (mcp.tool audit events for apply_patch/rollback_patch).

### MCP-201 `apply_patch` only

- [x] Define patch schema (structured edits: create/replace/delete with exact old_text matching).
- [x] Reject arbitrary shell/command execution.
- [x] Restrict writes to opted-in workspace.
- [x] Apply the same containment/symlink/sensitive policy (sensitive paths never writable).
- [x] Bound patch size/files changed (20 files, 512 KiB/file, 2 MiB total).
- [x] Reject binary writes initially.

### AGT-201 Local checkpoint

- [x] Verify the workspace root is writable by policy before write (no git repository required).
- [x] Create recoverable local checkpoint (content-addressed blob snapshots in the client state dir + local metadata store, 20 retained, unreferenced blobs pruned).
- [x] Refuse unsafe/ambiguous dirty-state cases unless policy explicitly permits them (per-file snapshots make dirty worktrees safe; partial-write failure auto-rolls back).
- [x] Never push automatically.

### MCP-202 Diff preview and confirmation

- [x] Generate proposed diff before mutation when possible (unified diff from known edit spans).
- [x] Require explicit confirmation metadata for modifying Tool call (confirm=true).
- [x] Revalidate file state between preview and apply (all preconditions re-checked at apply).
- [x] Return final logical-path diff summary.

### AGT-202 Rollback

- [x] Define rollback identifier (checkpoint_id).
- [x] Keep rollback local.
- [ ] Test rollback after partial failure.
- [x] Bound retained checkpoints (20).

## Engineering maintenance

### DX-001 Pull request template

- [ ] Add Todo ID field.
- [ ] Add security-boundary impact field.
- [ ] Add tests run field.
- [ ] Add documentation/config sync field.
- [ ] Add Definition-of-Done checklist.

### DX-002 Issue templates

- [ ] Security regression template.
- [ ] Feature template with acceptance criteria.
- [ ] External integration/compatibility template including provider/version/date.

### DX-003 Branch protection baseline

- [ ] Require CI before merge.
- [ ] Prevent force-push to shared protected `main`.
- [ ] Require up-to-date branch for merge when multiple contributors are active.
- [ ] Document maintainer emergency procedure.

### DX-004 Dependency update policy

- [ ] Define update cadence.
- [ ] Require release-note/security review for MCP SDK, OAuth/JWT, gRPC/HTTP2, and crypto-related dependencies.
- [ ] Run full integration suite after critical dependency upgrades.
- [ ] Record externally visible compatibility changes in docs.

### DX-005 Architecture decision records

- [ ] Add lightweight `docs/adr/` format.
- [ ] Record decisions that change trust boundaries, persistence, authentication, Tool mutability, or multi-tenancy.
- [ ] Link superseding ADRs rather than silently rewriting historical rationale.

## Per-task execution checklist

Copy this into the working Todo for every non-trivial change:

```text
<ID> <task name>
- [ ] acceptance criteria written
- [ ] architecture/security impact reviewed
- [ ] implementation complete
- [ ] unit/regression tests complete
- [ ] relevant integration test complete
- [ ] limits/cancellation reviewed
- [ ] make fmt-check
- [ ] go test ./...
- [ ] go vet ./...
- [ ] make build
- [ ] race test when concurrency/security relevant
- [ ] docs/config examples synchronized
- [ ] final CI green
- [ ] Todo state synchronized
- [ ] fixup commits squashed
```
