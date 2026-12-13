---
name: codebridge-code
description: Inspect, edit, build, and test code in a registered CodeBridge project on the connected Mac using fast batched file, search, outline, edit, and verification tools.
---

# Code changes on the Mac

## Fast batch tool routing (minimize round trips)

Every remote MCP tool call crosses the tunnel. Pack independent operations into one batched call whenever possible:

| Task | Preferred Tool |
| :--- | :--- |
| Explore repo: 2+ directory listings (`ls`), text/regex/glob/fuzzy searches, or read-only git (`status`, `diff`, `log`, `branch`, `show`) | **`batch_search`** (`queries: [...]`, up to 20 parallel queries; skips `.git`, `node_modules`, lockfiles, `*.min.*`, `*.map`) |
| Inspect large (>400-line) or 3+ unknown files before reading bodies | **`quick_outline`** (`paths: [...]`, `mode: "outline"` for line map or `"skeleton"` for signatures without bodies, up to 40 files) |
| Read 2+ files or specific line slices | **`read_batch`** (`cwd`, `items: [{path, start_line?, end_line?}]`, up to 40 slices in one call; use `read` only for 1 tiny file) |
| Edit 2+ files, apply multiple hunks, or edit + immediately verify | **`apply_edits`** (`cwd`, `edits: [{path, hunks|create}]`, atomic by default; supports `dry_run`, `diff`, `best_effort`, and inline `verify`) |
| Run 2+ independent build/lint/test commands (or noisy checks) | **`run_checks`** (`cwd`, `commands: [{name?, command}]`, concurrent with `CI=1` and compact pass folding; use `bash` for 1 short command) |
| Run a single slow command (>30s, e.g. long build/test or container run) | **`bash`** (auto-backgrounds after 30s or pass `async: true` as `bg_N`) + **`shell_wait`** (event-driven wait <=25s, `list`/`status`/`cancel`) |

## Workflow & safety rules

1. Resolve the intended project and approved root using `project_list` / `project_get` or an exact user-provided path. Confirm the actual working tree before edits.
2. Start exploration with a single `batch_search` call combining `git` (`status --short`, `branch --show-current`) with your initial `text`/`regex`/`glob`/`fuzzy` queries, then `quick_outline` and `read_batch` to read exact line ranges.
3. Prefer `apply_edits` with exact, unique `target`/`replacement` hunks (pass `start_line`/`end_line` only when disambiguating duplicate lines) and inline `verify` when Shell Access is granted. Use `write` only when replacing an entire single file.
4. Remote `bash`, `shell_wait`, `run_checks`, and `apply_edits.verify` require a live Shell Access grant created by the owner in the signed Mac App's main menu; without it the call returns `native_shell_grant_required`. Report that as a local owner decision and never retry or request broader access.
5. **Do NOT call `agent_*` tools or autonomously delegate your own coding work to local coding agents (`omp`, `opencode`, `codex`)** — local agent delegation is disabled to keep long-lived ChatGPT connections stable. Perform code inspection, edits, and verification directly with the fast batch tools above. **Exception:** when the user explicitly asks to build, test, qualify, or run an agent/runtime binary, launcher, or Docker container (including `omp` / `opencode` / `codex` as the subject under test), executing that user-requested command via `bash` / `shell_wait` is allowed.
6. Run the smallest relevant tests first, then expand validation via `run_checks`. Report changed paths, checks executed, commits (if any), and remaining blockers. Require explicit user authorization before destructive cleanup, deployment, credential changes, publishing, or pushing. Never print secrets or expose tokens.
