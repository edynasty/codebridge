# Integrated Release candidate — 2026-10-18

Status: **integrated verification PASS; strict signed candidate built at `2f01c0a`; NOT deployed — production replacement awaits explicit operator approval.** Production remains `f5a618c`, schema 8, Runtime Only, tunnel running, guard safe.

## Integrated verification (all from HEAD `2f01c0a`)

- `go vet ./...`: clean. `go build ./...`: PASS.
- `go test ./...`: all packages with tests PASS (including new M2 computer-trust, M3 preview-broker and discovery-surface tests).
- `go test -race`: daemon `243.9s` PASS, runtime `84.7s` PASS, hostipc `1.4s` PASS.
- `swift test --package-path desktop/macos`: 73 tests, 0 failures (M1 project UI, M2 injector mapping + tap delivery, inspector/runtime suites).
- MCP discovery on an isolated candidate daemon: **37 tools — a strict superset of the production 33**: the Pi seven (`read, write, edit, bash, grep, find, ls`), M1 project/session management, computer tools and the four new preview tools; no removals, no `list` alias.
- Schema migration rehearsal (isolated store, production untouched): the production `f5a618c` binary created a schema-8 store (integrity ok); the candidate migrated it to schema 10 with integrity `ok` and one automatic `runtime.db.backup-v8-*`; the old binary refused the v10 store (exit 1); restoring the backup returned integrity `ok`/schema 8 and the old binary reopened it (health 200).
- Resource cleanup: M2/M3 live acceptances ended with isolated LaunchAgents unloaded and removed, scratch directories deleted, candidate App processes stopped, and the production App restored to `--runtime-only` (health: schema 8, sessions 6, runs 0, approvals 0, tunnel configured, guard safe).
- Existing authority preservation: production durable grants, TCC permissions, LaunchAgent plist, tunnel binding and per-launch bearer were never touched; no `tccutil`, no permission prompts, no tunnel interruption occurred at any point in M1–M3.

## Strict signed release candidate

- Source: exact worktree HEAD `2f01c0a` (branch `phase-3-trust-delegation`; local only, never pushed).
- App bundle `/tmp/cb-rel/rc/CodeBridge.app`: Apple Development `tangxingpeng@hotmail.com (QC2AU8UDY6)`, Team `HXAV5ALQQG`, identifiers `com.codebridge.app` / `com.codebridge.daemon` / `com.codebridge.probe`, hardened runtime, strict/deep verification PASS.
- App CDHash `9a60003bda68e2deb391bd0a6338408f00849f52ffec056c43bc2b7b1adaeb1b`; signed Daemon payload SHA-256 `d9addeb2dc56f842cc93e9f623310e622b3e1222690dba4427fd34789e2db00a`.
- Deployment shape: same-identity signed payload through the existing `DaemonInstaller` path with quiescence, verified `VACUUM INTO` backup and post-install acceptance; the rollout plan and its gates are those of the prior production releases.

## Deployment gate (requires explicit operator confirmation)

Replacing the production App/Daemon would: replace the running `codebridged` (LaunchAgent restart), migrate the live store schema 8 → 9 → 10 (with the automatic pre-migration backup as the rollback path), and refresh the App. No change to the Tunnel, accounts, credentials or TCC is required. Until approval, the candidate stays in `/tmp/cb-rel/rc/` and production is untouched.

ChatGPT-origin acceptance of the new surfaces remains the same external gate as M1–M3: it requires a connector-mounted session after a separately approved deployment.
