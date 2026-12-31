---
name: codebridge-code
description: Inspect, review, edit, build, and test code in an approved CodeBridge project on the connected Mac. Use for repository discovery, read-only Git, source inspection, exact changes, and verification with unified native tools. Prefer native tools over equivalent shell operations.
---

# Work on project code

## Select the tool by intent

Each remote call crosses a tunnel or HTTP MCP boundary. Every core code tool supports **both single-target mode and batch mode** on one flat object (mutually exclusive) — use single-target fields for one operation or the batch array when combining independent operations in one round trip.

| Intent | Tool |
|---|---|
| Repository discovery, directory listing (`type="ls"`), text/regex/glob/fuzzy search, or supported read-only Git (`type="git"` or `git_status` / `git_log` / `git_branch` / `git_diff` / `git_worktree`) | `search` — single query via top-level `type`/`pattern`/`path`, or up to 20 concurrent queries via `queries: [...]` |
| Read file content, exact line ranges, tails (`tail_lines` or negative `start_line`), or file outlines/skeletons (`mode="outline"` / `"skeleton"`) | `read` — single file via `path`, or up to 40 slices/files via `files: [...]` |
| Exact hunk edits, new file creations (auto-creates missing parent directories safely within authorized roots), whole-file replacements (`create` + `overwrite: true`), `dry_run`, `diff`, or bounded inline `verify` | `edit` — single file via `path` + `hunks`/`create`, or up to 30 files via `files: [...]` (all-files prevalidation by default) |
| Necessary shell commands, or independent short/noisy build, lint, and test checks | `bash` — single command via `command` (auto-backgrounds after 30s or with `async: true` into `bg_N`), or up to 12 concurrent checks via `commands: [...]` (compact pass summaries, target total call time below 45s); await/inspect/cancel background jobs with `shell_wait` |

Do not use shell commands or scripts to duplicate supported native reads, searches, read-only Git, or edits (including `mkdir -p` before `edit` creations). Use the actual exposed tool schemas; do not invent arguments or assume unavailable tools exist.

## Slow commands and managed background jobs

- Remote `bash` (single `command` mode) automatically promotes a command still running after 30s to a managed `bg_N` job and returns `status: "running"`, `job_id`, and an output preview. Default total timeout: 300s; maximum: 600s; at most 8 concurrent background jobs. Short commands and explicitly short timeouts (`timeout <= 31s`) remain synchronous by default.
- For a command known to exceed 30s (long builds, full test suites, or observation scripts), use `bash` with `command` and `async: true` to obtain the job ID immediately. Start 2-3 independent slow jobs when useful; avoid resource contention and conflicting changes. Use `bash` with `commands: [...]` for independent short checks, not as a background-job substitute.
- Call `shell_wait({})` by default: deliver an already-finished undelivered result immediately, or wait on completion events for up to 25s. Completion wakes the wait immediately. Use `job_id` for a specific job, `wait_all: true` for all running jobs, and `max_wait_seconds <= 25` to bound a wait.
- `action: "wait"` is the default. Use `"list"` to list jobs, `"status"` with `job_id` to inspect live/final output without consuming delivery, or `"cancel"` with `job_id` (or `"all"`) to terminate the selected process group(s). `max_output_bytes` overrides the default 32 KiB head+tail budget (maximum 1 MiB) when needed.
- On `status: "running"`, perform other non-conflicting reads/edits or wait again. On `status: "idle"` (no running or undelivered jobs), stop waiting. Inspect terminal results and actual exit status before claiming success. Interrupting a wait does not cancel the job; use explicit cancellation when needed.
- Never emulate background execution with `nohup`, shell `&`, or sleep/poll loops to evade the tunnel deadline. Use the managed job tools instead.

## Work and verify

1. For registered projects, call `project_list` to discover available projects and obtain `project_id`, then pass `project_id` to file and shell tools (`read`, `search`, `edit`, `bash`). Paths may be project-relative or absolute within the project. On multi-machine hubs, `project_id` (and returned `session_id` / `job_id`) automatically routes each call to the owning machine with no `host` parameter. Reuse known context and inspect relevant Git state with `search` before modifying a worktree.
2. Combine independent discovery queries in `search(queries=...)` when exploring broadly, or use flat `type`/`pattern`/`path` for one targeted query. Use `read(..., mode="outline"|"skeleton")` only when structure saves reading full bodies; read relevant line slices with `read`. Follow line ranges and truncation indicators. Do not treat capped results as exhaustive.
3. Inspect original content before editing. Prefer exact, unique hunks; use line bounds to disambiguate. Use `dry_run` when impact or matching is uncertain. Keep default prevalidation; it is not a transaction or rollback guarantee. Use `best_effort` only when partial changes are explicitly acceptable. Use `create` (with `overwrite: true` when replacing) for whole-file creation/replacement, not a small patch.
4. Re-read affected content and inspect the diff. Run targeted checks first, then complete required validation gates. Use `bash(commands=...)` for independent short commands, bounded inline `edit(verify=...)` with live Shell Access, and managed `bash` jobs (`command` + `async: true` / `shell_wait`) for slow gates. Keep dependent steps ordered; avoid unrelated shell chains. An applied edit, dry run, or running job is not a passing test.
5. Keep total synchronous call time below 45s, including all command waves. `bash(commands=...)` and inline `edit(verify=...)` do not bypass transport deadlines. Never skip, weaken, or falsely pass required validation. Await and inspect the terminal result of each required background check; report a gate as incomplete if its result cannot be verified.
6. On a timeout/disconnect with uncertain effects, inspect actual state and existing jobs (`shell_wait` list/status) before retrying; never blindly replay mutations or launch duplicate jobs. Report changed paths, actual checks and exit status, commit status, and unresolved gates.

## Authority

- Native file and Shell Access grants are separate. `bash`, `edit(verify=...)`, and `shell_wait` require live Shell Access. On `native_files_grant_required`, `native_shell_grant_required`, or other authorization denial, stop the affected operation and tell the user they can enable the grant (or 1-click **All Remote AI Endpoints (`remote:all`)**) in CodeBridge.app → Permissions & Security. Never route around a denial, expand scope, or expose secrets.
- Shell Access revocation or daemon shutdown immediately terminates all running background process groups.
- Local coding-agent delegation is disabled by default. Do not invoke `agent_*` tools or autonomously outsource your own code reading, editing, or development work to local coding agents (e.g. `omp`, `opencode`, `codex`), including through managed background jobs.
- **Subject-under-test exception:** When the user explicitly requests building, testing, acceptance testing, or starting an agent/runtime binary, launcher, or Docker container as the subject under test (including `omp`, `opencode`, or `codex` inside containers or test fixtures), perform the requested operation through `bash` and, when needed, `shell_wait`, subject to existing Shell Access and scope constraints. Do not refuse solely because the agent is the test subject. This exception does not enable `agent_*` tools or permit outsourcing your own work.
- Preserve unrelated work. Obtain explicit authorization before destructive cleanup, credential changes, deployment, publishing, or pushing.
