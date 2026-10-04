# 2026-10-04 Production Foundation Rollout Transaction / 生产基础滚动事务

Status: **executed 2026-10-04; evidence in [production rollout evidence](../evidence/production-foundation-rollout-20261004.json).**

This document is the decision record for rolling the execution-model foundation build
(`9ca9881`) into the real production service. It states the transaction model, the
store-migration facts proven from code and rehearsal, the rollback boundary and the
self-attack outcomes. English is authoritative; a zh-CN mirror is not provided for this
operational record.

## 1. Pre-rollout production state (observed)

- Daemon: PID 75517, launchd `com.codebridge.daemon` (KeepAlive SuccessfulExit=false,
  RunAtLoad, ThrottleInterval 5), external path
  `~/Library/Application Support/CodeBridge/bin/codebridged`, running since 2026-10-03 20:52.
- Binary: signed `com.codebridge.daemon` / Team `HXAV5ALQQG`, strict verify PASS;
  pre-foundation build: Host IPC protocol **1.0**, store schema **v1**.
- Store: `~/Library/Application Support/CodeBridge/runtime.db`, ledger v1 (applied
  2026-10-02), `PRAGMA integrity_check` ok, journal **empty** (pos 0), zero runs,
  sessions, computer sessions; WAL 0 bytes (quiescent). No browser sessions can exist.
- No App connected to the production daemon (a 1.1-era App instance was refused
  `protocol_minor_unsupported`; the installed-era App process predates the reporter).
- Guard: `DAEMON_COMPUTER_TCC_MUST_BE_NONE` PASS (screen/ax/listen all false under the
  daemon's own path subject). TCP listeners 0. Tunnel not configured.
- Plist gap: the production plist has NO `CODEBRIDGE_APP_TEAM_ID`/`CODEBRIDGE_APP_BUNDLE_ID`;
  the foundation daemon refuses the app role without them (fail closed), so the plist
  must be updated for the interactive foundation to function at all.
- Quiescence: no active work exists to interrupt (empty journal, no sessions); rollout
  proceeds without a drain step.

## 2. Store migration facts (proven, not assumed)

From `internal/runtime/store.go` / `migrate.go` and a full-dress rehearsal on a copy of
the real production store:

1. **Open order**: `Open -> prepare -> readVersion`. A store newer than the binary is
   refused **before any read or write** (`ErrSchemaNewer`).
2. **Old binary vs v3 store**: rehearsed live — the production binary exits 1 with
   `runtime: store schema is newer than this binary: store is v3, this binary supports v1`.
   A binary-only rollback after migration is therefore a launchd crash-loop, not a
   rollback.
3. **Destructive transformations**: none. v2 adds `host_state`/`host_instances` +
   `computer_sessions.human_hold`; v3 adds `events.channel` (default `''`) +
   `browser_sessions` + one index. All additive.
4. **Transactionality**: all pending steps (v1→v2→v3) apply inside ONE SQLite
   transaction; the ledger rows are written in the same transaction. A failed or
   interrupted migration leaves the store exactly at v1 (SQLite journal rollback).
5. **Backup**: `VACUUM INTO` snapshot taken before migration — a standalone consistent
   database (includes committed WAL content), mode 0600, named
   `runtime.db.backup-v1-<timestamp>`. Rehearsal restored the backup and the OLD binary
   opened it as v1 (PASS).
6. **WAL/SHM on restore**: a restored snapshot must be placed with `-wal`/`-shm`
   removed; a stale WAL replayed onto a restored db is corruption. The rollback runbook
   below includes this step.
7. **Idempotency**: reopening a v3 store with the new binary is a no-op (rehearsed).
8. **Migration commit point**: the daemon opens the store during startup, BEFORE
   listening. Therefore "bootstrap succeeded" implies "migration committed or failed
   before any socket existed".

## 3. Rollout transaction

States: **PREPARED → ACTIVATING → COMMITTED**.

- **PREPARED**
  1. Rebuild the release binary at HEAD; build the signed App with embedded
     `DaemonPayload/codebridged` (both signed `Apple Development`, identifiers
     `com.codebridge.daemon` / `com.codebridge.app`, Team `HXAV5ALQQG`) and
     strict/test-requirement verify both.
  2. Rehearse the migration on a copy of the production store (done, PASS).
  3. Take an explicit pre-rollout snapshot of the production store
     (`VACUUM INTO` from a read-only connection while the old daemon is quiescent).
  4. Stage the old binary as `bin/codebridged.pre-foundation` (rollback artifact) and
     the new binary as `bin/codebridged.new` (staged copy, 0755, same filesystem).
  5. Stage the new plist (adds app-signing env, `-browser-policy allow` for the smoke
     window only; identical otherwise to the installer's generated shape).
- **ACTIVATING**
  1. `launchctl bootout` the production job (KeepAlive no longer applies once booted out).
  2. Atomic same-FS rename: staged new binary → `bin/codebridged`; atomic plist replace.
  3. `launchctl bootstrap` + verify the job has a live PID.
  4. The daemon opens the store: v1→v2→v3 in one transaction after its own backup.
     **The commit of that transaction is the point of no return.**
- **COMMITTED** (health gate; every check against the REAL production daemon)
  1. Strict signature + realpath + launchd ownership + `codesign --verify --strict`.
  2. `host.health` over Host IPC: status ok, protocol 1.1, store schema 3.
  3. Store: integrity ok, ledger [1,2,3], pre-existing tables intact, journal coherent.
  4. Guard: `computer_tcc.safe=true`; F2 unchanged (daemon denied, App-only grants).
  5. Background production smoke: browser start → navigate (data: page) → status → stop
     over the production MCP ingress; journal shows `channel=background`.
  6. Interactive production smoke: App connected (signature-verified) and reporting;
     computer policy gate fails closed (`approval_required`) — the safe production
     posture; observation-level proof remains the live-environment acceptance.
  7. Land the safe default: replace the plist with `-browser-policy` removed (ask),
     bootout/bootstrap again (plist-only activation; store already v3, open is a no-op).

## 4. Point of no return and rollback model

- **Before the migration transaction commits**: binary rollback is sufficient and safe
  (the store is untouched). Triggers: bootstrap failure, daemon refuses to start, store
  open fails before migration. Procedure: bootout, rename `codebridged.pre-foundation`
  back, restore old plist, bootstrap.
- **After the migration transaction commits**: binary-only rollback is FORBIDDEN
  (old binary refuses v3 → crash-loop). Recoverable paths, in preference order:
  1. **Forward-fix**: keep the new binary; fix the defect in the tree, rebuild, re-sign,
     atomic swap again (store untouched — schema already correct).
  2. **Coordinated restore**: bootout; restore `codebridged.pre-foundation`; restore
     the pre-rollout store snapshot over `runtime.db` with `-wal`/`-shm` removed;
     restore old plist; bootstrap. This reverts to the exact pre-rollout durable state
     and **loses journal events written after the migration commit** — acceptable today
     (no subscribers; the production journal was empty pre-rollout) and documented as
     the standing cost of the model.
- The App requires no coordinated rollback: it is version-skew compatible (the daemon
  negotiates minors N and N-1; the foundation daemon accepts 1.0 clients).

## 5. Self-attack and outcomes

| Attack | Outcome |
| --- | --- |
| Power loss / crash during binary replacement | Atomic rename: the binary path always holds a complete old or new file. Store untouched until the new daemon first opens it. |
| Crash during schema migration | Single-transaction DDL: SQLite rolls back; store stays v1; daemon exits; launchd retries. No half-migrated state. |
| Bootstrap failure after swap | Daemon never ran → migration never ran → plain binary+plist rollback (PRE-COMMIT). |
| New daemon starts but cannot open store | Exit before listening; PRE-COMMIT if pre-migration (store unchanged), else forward-fix/coordinated restore (POST-COMMIT). |
| Host IPC protocol mismatch | New daemon supports minors {1,0}; old 1.0 clients accepted; the App is signed with the expected identity and the new plist configures app-signing env, without which the daemon refuses the app role (fail closed). |
| Journal write failure during startup recovery | Browser recovery failure is logged and continues (visibility-only, no engine exists yet); Computer recovery failure is fault-latched and stops startup by design. |
| Health good before delayed failure | Health gate checks durable facts (schema, integrity, journal, guard), not liveness luck; post-commit failures fall into the forward-fix path. |
| Old daemon restarts while files replaced | bootout removes the job first; KeepAlive cannot race a booted-out job. |
| Staging path symlinked | Fresh 0700 staging dir recreated each attempt under CodeBridge-owned paths; staged bytes are signature-verified before rename and the destination is re-verified after. Same-user attacker remains the documented RR4-class residual. |
| Payload changed between verify and activation | The staged inode is what gets renamed; the destination is strict-verified again after the swap. |
| Backup valid but WAL not | `VACUUM INTO` snapshots include committed WAL content; the backup is standalone (rehearsed restore PASS). |
| Concurrent update attempts | Single operator, sequential shell; the staging dir is recreated per attempt. |
| Disk full | 23 GiB free; the migration's space need is one store copy (~160 KB + v3 additions). |
| User logout/restart mid-update | Equivalent to power loss; next login runs the booted-in job with whichever complete binary is installed. |

## 6. Execution path (installer vs scripted transaction)

The repository's `DaemonInstaller` (App-side, Swift) is sound for its scope — payload
SecStaticCode verification, fresh 0700 staging, atomic same-FS rename, binary+plist
rollback on pre-commit failure, strict launchctl argv — and its own comment states the
correct boundary: "Store migrations remain forward-only." It is GUI-driven (menu item)
and its update path does not implement the store-snapshot / health-gate / commit-state
semantics this production data migration requires. This rollout therefore executes a
scripted transaction that reuses the installer's exact verification and atomicity steps
(codesign strict + pinned identifier/team, staging, rename, bootout/bootstrap) plus the
missing store and health semantics, recorded step-by-step as evidence. No second
installer is added to the product; no production file is modified outside the
CodeBridge-owned daemon binary, plist, and store.

## 7. Honesty boundary

- RR10 (per-event injector scope revalidation) stays **PARTIAL**: the live acceptance
  exercised per-event scope checks through the production validator path, but a full
  live per-event injection campaign is not rerun here.
- RR12 (lock/saver/FUS discrimination from public notifications) stays **OPEN**.
- `PHASE_1_REMOTE_E2E` stays **BLOCKED** on real ChatGPT/tunnel credentials and the
  approval widget; no local substitute counts.
