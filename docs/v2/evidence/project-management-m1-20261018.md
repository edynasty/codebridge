# M1 Project Management candidate — 2026-10-18

Status: **source, schema migration, signed isolated App/Daemon, native UI, and rollback PASS at `53c4e89`; not deployed.** Production remains `f5a618c`, schema 8, Runtime Only.

## Product and authority contract

The public MCP catalog now exposes `project_list`, `project_get`, `project_add`, `session_list`, and `session_open`. The redundant Project file/edit/checkpoint tools are no longer advertised; development continues through the native Pi `read/write/edit/bash/grep/find/ls` tools.

Project discovery and registration reuse the authenticated Native Files principal and its live roots/actions. Registration cannot widen file authority or mint a grant. Session ownership uses the daemon-selected caller class; a remote caller cannot reuse a local Session or choose its own caller class. Archived Projects and Sessions preserve history and disk files, reject new work, and cannot be archived while work is active.

Schema v9 adds only the Project lifecycle status and index. Existing v8 Projects migrate to `active`.

## Native App

Runtime Only and normal modes include **My Projects… / 我的项目…**. The signed App can add a folder, auto-fill or edit its display name, rename or remove a registration without deleting disk files, list Sessions, create a ChatGPT Session, and archive an idle Session. IDs remain diagnostic data rather than primary UI labels.

A read-only bilingual visual fixture rendered the real AppKit window from the signed candidate. English and Simplified Chinese labels, populated tables, selection state, buttons, and empty/error paths are also covered by native tests.

## Observed verification

- `go test ./...`: 22 packages PASS; 17 packages had no tests.
- `go test -race ./internal/runtime ./internal/daemon`: PASS (`94.822s`, `265.886s`).
- `swift test --package-path desktop/macos`: 67 tests, zero failures.
- `git diff --check`: PASS.
- Signed hardened-runtime candidate: Apple Development, Team `HXAV5ALQQG`; strict/deep verification PASS. App CDHash `6c751252a4f9f9bfaf6f9eef9cb0b858b66f2a05`; signed Daemon payload SHA-256 `6aa815acb0206350b89a8393dcb301c311f871f0ab3a529fd189a7210cc03330`.
- A physically external copy of that signed Daemon and the signed App completed real Host IPC `runtime-health`, Project register/list/rename/archive, and Session open/list/archive on macOS. Schema reported 9; the selected root was reported available.
- Restore rollback rehearsal: the production v8 binary created an isolated v8 store; the candidate migrated it to v9 with integrity `ok` and one automatic v8 backup; the old binary rejected v9; restoring that backup returned integrity `ok`, schema 8, and the old binary reopened it.
- Production runtime health was re-read after isolation: schema 8, Tunnel running, no active Runs or pending approvals, and Computer TCC guard `safe=true` with Screen/Accessibility/Input preflights false. No production file, App, Daemon, Tunnel, schema, grant, or permission was changed.

The isolated candidate Daemon reported the Computer TCC guard unsafe and therefore fail-closed; no Computer host or input/capture action was started during M1. This does not alter the separately observed production guard above.

## Remaining gate

This ChatGPT session has no CodeBridge MCP connector mounted, so a ChatGPT-origin call of the five new tools is not claimed. It remains an external acceptance step after a separately approved deployment and connector refresh. M1 engineering and signed local behavior do not depend on that gate.
