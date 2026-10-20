# Trusted unattended execution — local verification evidence (2026-10-20)

Status: **local automated verification PASS; real remote end-to-end OPEN; not deployed.**
Branch `feat/trusted-unattended-20261020` on top of `d410624`.

## Commits

| Commit | Scope |
| --- | --- |
| `a0a7710` | runtime policy, schema 11, principal-bound Sessions, transactional authority |
| `1e67648` | daemon enforcement across Agent/Browser/Computer/Files/Shell, approval principal binding, Full Development Access removal |
| `c0e6694` | macOS Trusted Execution window, bilingual strings, dead UI removal |
| `916f49b` | architecture §13.3, operator runbook, plugin 2.2.0 and skills |

## Executed checks

| Check | Result |
| --- | --- |
| `go build ./...` / `go vet ./...` | PASS |
| `go test ./...` | PASS (all packages) |
| `go test ./internal/daemon -run TrustedExecution` | PASS |
| `swift build --package-path desktop/macos` | PASS |
| `swift test --package-path desktop/macos` | PASS (75 tests) |
| `node --test internal/daemon/approvalwidget.test.cjs` | PASS (13 tests) |
| `deploy/agent-plugin/scripts/verify-plugin.sh` | 14 manifest/skill checks PASS; live MCP check SKIPPED (no admin password) |

## What the tests prove

- Policy replacement/revocation is atomic, persists across store reopen, and a
  daemon restart preserves the policy, Files and Shell grants. A new Session
  after restart is admitted without a human decision; an unlisted Project is not.
- Agent admission enforces Project, provider, model, autonomy and timeout, and
  `authorizeAgent` returns no approval request for a matching policy. An explicit
  deny rule still wins.
- Browser admission accepts a listed canonical site for an ephemeral profile and
  refuses an unlisted site or a named profile when the policy allows only
  ephemeral. The start gate returns allow without creating an approval.
- Computer observation cannot be granted by policy alone: applying a policy with
  `computer_observe` and no Native Computer grant fails with
  `native_computer_grant_required`, and a policy without Computer bits reports
  configured-but-not-allowed.
- Project Shell runs the real `/bin/bash` under `sandbox-exec`: writing and
  reading inside the Project root succeeds; reading an outside file, a symlinked
  cwd outside the roots, and a network request all fail. The process group is
  reaped on timeout and revocation.
- Remote approval tokens are principal-bound; a cross-principal attempt returns
  `approval_principal_mismatch`, consumes the token, and leaves the approval
  pending. Replay, expiry and scope widening keep their existing coverage.
- Interactive save carries no Project, file, Shell, Agent, Browser or Computer
  scope; Trusted save requires a Project and file access; Restricted disables
  Shell and Computer input (AppKit window test).

## Not proven here

- Real ChatGPT/Tunnel discovery, host widget rendering and a remote human
  decision. These need the deployed daemon and a connector-mounted session.
- A real model-driven Agent run that edits code, builds, tests and returns a
  result. The automated provider is a test double; admission and cleanup are
  proven, model behavior is not.
- macOS TCC-gated Computer observation/input on a real display.
- Production migration of a live schema-10 store. The migration and restore
  rehearsal pattern is unchanged; this branch adds schema 11 only.

## Deployment impact and rollback

- A deployed daemon migrates `runtime.db` to schema 11. Migration is forward-only
  and creates no authority: pre-existing full-user grants keep their documented
  scope; pre-existing Sessions have no principal and no trusted authority.
- Rollback requires revoking in the App first, then restoring a store backup or
  forward-fixing; a downgraded binary cannot read schema 11.
- No deployment was performed. Release remains a separate approval.
