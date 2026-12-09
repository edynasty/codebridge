# Application Bundle Lifecycle

This document defines where CodeBridge application bundles are built, installed, backed up and cleaned up. It exists because ad-hoc test builds were copied directly into `/Applications`, leaving hidden `.CodeBridge-*` bundles and multiple historical snapshots.

## 1. Directory responsibilities

| Path | Responsibility | Retention |
|---|---|---|
| `desktop/macos/build/` | Default build output (`build-app.sh`) | Rebuildable; never an installation source of truth |
| `/Applications/CodeBridge.app` | Formal application | Protected; never a cleanup candidate |
| `/Applications/.CodeBridge.app.previous` | One verified rollback bundle | Keep until a newer release passes acceptance |
| `~/Library/Application Support/CodeBridge/` | Formal configuration, credentials, database, runtime state and recovery snapshots | Protected; not touched by app cleanup |
| `~/Library/Caches/com.codebridge.app/app-cleanup/` | Temporary quarantine batches | Emptied after verification and purge |

`build-app.sh` refuses any `--output-dir` under `/Applications`. Build products belong in the repository; only a reviewed installation step may place a bundle in `/Applications`.

## 2. Naming rules

Temporary or historical bundles use a hidden, explicitly named form:

- `.CodeBridge-<purpose>-<short-commit>.app`
- `.CodeBridge.app.previous`

No other name is eligible for cleanup. The formal `CodeBridge.app` is rejected even when passed explicitly. `.CodeBridge.app.previous` is protected by default and requires `--allow-rollback` after the current application has passed acceptance. The cleanup tool also rejects paths outside `/Applications`, nested paths, symlinks, unrelated bundle names, running bundles and bundles referenced from configured operational roots.

## 3. Cleanup tool

`tools/appcleanup` performs the filesystem transaction; `desktop/macos/Building/cleanup-stale-apps.sh` adds the CodeBridge-specific preflight and post-check.

Read-only inspection:

```bash
make apps-status
```

Quarantine, verify and purge the reviewed list:

```bash
make apps-cleanup APPLY=1
```

Direct tool use requires explicit candidates:

```bash
go run ./tools/appcleanup inspect \
  --candidate .CodeBridge-review-44a4fd5.app

go run ./tools/appcleanup quarantine \
  --candidate .CodeBridge-review-44a4fd5.app \
  --reference-root "$HOME/Library/LaunchAgents"
```

The rollback bundle requires an explicit opt-in and is not part of the reviewed stale list:

```bash
go run ./tools/appcleanup inspect \
  --candidate .CodeBridge.app.previous \
  --allow-rollback
```

Restore a batch after a failed post-check:

```bash
go run ./tools/appcleanup restore --batch <batch-path>
```

A purge accepts only a batch under the quarantine root that contains `.codebridge-app-cleanup.json`. It never accepts a broad path or a wildcard.

## 4. Required safety sequence

1. Verify `/Applications/CodeBridge.app` signature and that the daemon reports `status=ok` with the tunnel `running`.
2. Inspect candidates for running processes and operational references.
3. Refuse the entire batch if any candidate is running or referenced.
4. Move candidates into one timestamped quarantine batch.
5. Re-verify the formal app signature and daemon health.
6. On failure, restore the batch and stop.
7. On success, purge only that batch and verify again.

The wrapper implements this sequence. It never stops, restarts or modifies the running daemon, tunnel or formal app.

## 5. Rollback strategy

- The daemon installer keeps its own `codebridged.previous` rollback under the CodeBridge application-support directory; app cleanup does not touch it.
- `/Applications/.CodeBridge.app.previous` is the single application rollback bundle. Keep it while the current application is the only accepted version. Replace it only after a newer signed build passes installation and health acceptance.
- Recovery snapshots under `~/Library/Application Support/CodeBridge/recovery-*` are runtime recovery material, not `/Applications` clutter. They are retained and require a separate, explicit retention decision.
- A cleanup batch is recoverable until purge. After purge, the removed bundles are not recoverable; the formal app and rollback bundle are unaffected.

## 6. Verification and acceptance

- `go test ./tools/appcleanup` covers protected-app refusal, path and symlink validation, running-process protection, reference checks, repeat execution, purge scoping, quarantine rollback and restore.
- `make apps-status` lists only explicit candidates and their metadata.
- `make apps-cleanup APPLY=1` reports the batch, moved count, pre/post health and final purge.
- Acceptance requires the formal app signature to remain valid, the daemon `status=ok`, the tunnel `running`, and the same daemon/tunnel PIDs before and after cleanup.
- Manifest or ZIP checks are not application lifecycle acceptance. Report actual command output.

## 7. Failure diagnosis

| Symptom | Check |
|---|---|
| Candidate refused as referenced | Inspect the reported file; remove the stale reference only if it is genuinely obsolete, never by disabling the check |
| Candidate refused as running | Quit the process using that bundle; do not kill the formal app, daemon or tunnel |
| Formal app missing | Stop; the tool refuses to quarantine without a verified formal app |
| Post-check failed | Run `--restore <batch>` and investigate signature/health before retrying |
| Batch purge refused | The batch lacks the cleanup manifest or is outside the quarantine root; do not force-remove it |
| Build writes to `/Applications` | `build-app.sh` rejects it by design; build under `desktop/macos/build` and install deliberately |
