# Integrated Release — 2026-10-18/19

Status: **DEPLOYED with operator approval. Integrated verification PASS at `2f01c0a`; controlled deployment executed 2026-10-19 with pre-deploy backup, automatic migration backup and verified rollback paths; production post-deploy health and end-to-end MCP acceptance PASS.** Deployed source: `2f01c0adc56f1a0d56f408483d072b141fcc7428` (local branch `phase-3-trust-delegation`, never pushed).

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

## Deployment execution (2026-10-19, operator-approved)

Pre-deploy state recorded: production daemon PID 25372 (`f5a618c`), schema 8, tunnel configured, guard safe, 6 open sessions, 0 runs, 0 pending approvals, 0 active computer/browser sessions (full quiescence); plist SHA-256 `f7bcd905…`, old daemon SHA-256 `c224ff8a…`.

1. Operator-side backup at `~/Library/Application Support/CodeBridge/backup-pre-deploy-20261019T082945/` (mode 0700): coherent `VACUUM INTO` store copy (SHA-256 `d193d194…`), exact plist, old `codebridged.f5a618c` binary and the old `CodeBridge.app.f5a618c` bundle.
2. Production App quit; LaunchAgent `bootout` (daemon and its tunnel-client child stopped cleanly).
3. `~/Library/Application Support/CodeBridge/bin/codebridged` replaced with the signed candidate payload (`com.codebridge.daemon`/`HXAV5ALQQG`); `/Applications/CodeBridge.app` replaced with the signed candidate bundle (strict/deep verified after copy).
4. `plutil -lint` PASS; `launchctl bootstrap` succeeded; new daemon PID **75602**, tunnel-client child PID 75615.
5. Store migrated **schema 8 → 10 automatically** on open: integrity `ok`, one automatic `runtime.db.backup-v8-20261019T003021Z` created in-place.
6. Production App relaunched `--runtime-only` (PID 75900).

### Post-deploy acceptance (observed)

- `runtime-health`: schema **10**, store wired, sessions 6, runs 0, approvals 0, tunnel **running**, guard `safe=true`.
- Bearer-authenticated remote_ai `tools/list` over the production ingress: **40 tools**, **Pi seven 7/7** (`read, write, edit, bash, grep, find, ls`), M1 project/session tools, computer tools, and the four new preview tools present.
- End-to-end `tools/call` through the production ingress: `health` ok (caller_class remote_ai), `ping` ok, `project_list` returned the existing registered project (authority preserved).
- Tunnel health socket: `live`.
- Installed identity: daemon Go 1.26.9, VCS revision `2f01c0a…`, SHA-256 `d9addeb2dc56f842cc93e9f623310e622b3e1222690dba4427fd34789e2db00a`; App build number `2f01c0adc56f1a0d56f408483d072b141fcc7428`, CDHash `0f2c1adbdf0c4c02585f63b4b180e808041f990eb56d3ce2b2d0f3baa839fce8`.

### Rollback paths (verified in rehearsal, available live)

- Store: restore `runtime.db.backup-v8-20261019T003021Z` (or the operator `backup-pre-deploy-20261019T082945/runtime.db`) after stopping the daemon; the old `f5a618c` binary refuses schema 10 (exit 1) and reopens schema 8 (health 200 — rehearsed).
- Binary/App: exact old copies are in the operator backup directory; plist was never modified (args unchanged, hash identical to pre-deploy).

ChatGPT-origin acceptance of the new surfaces remains the same external gate as M1–M3: it requires a connector-mounted session (refresh the CodeBridge connection and start a new conversation after this deployment).
