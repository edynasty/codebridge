---
name: codebridge-code
description: Inspect, review, edit, build, and test code in an approved CodeBridge project on the connected Mac. Use for repository discovery, read-only Git, source inspection, exact changes, and verification with native or batched tools. Prefer native tools over equivalent shell operations.
---

# Work on project code

## Select the tool by intent

Each remote call crosses a tunnel or HTTP MCP boundary. Batch independent work; do not force a batch for one simple operation.

| Intent | Tool |
|---|---|
| Repository discovery, multiple searches, supported read-only Git, or 2+ directory listings | `batch_search` (up to 20 queries; supports directory listings via `{"type": "ls", "path": "..."}`; read-only Git via `{"type": "git", "pattern": "status" | "log -n 20 --oneline" | "diff --stat" | "branch -a" | "worktree list" | ...}` or shorthand `git_status` / `git_log` / `git_branch` / `git_diff` / `git_worktree`; includes supported read-only `git config --local` and `git remote` within the repository) |
| Structure of large or unfamiliar files, when useful | `quick_outline`, then targeted `read_batch` |
| Multiple files or exact line ranges | `read_batch` (up to 40 slices; `tail_lines` or negative `start_line` for file tails) |
| Multiple files/hunks, creations, or bounded inline verification | `apply_edits` (all-files prevalidation by default; creates missing parent directories safely within authorized roots) |
| Independent short or noisy build, lint, test commands | `run_checks` (up to 12; compact output; total call time target below 45s) |
| One simple directory, search, read, or edit | `ls`, `find`, `grep`, `read`, `edit`, or `write` |
| Necessary command not covered by native tools | `bash`; for slow commands use managed background jobs and `shell_wait` |

Do not use shell commands or scripts to duplicate supported native reads, searches, read-only Git, or edits (including `mkdir -p` before `apply_edits` creations). Use the actual exposed tool schemas; do not invent arguments or assume unavailable tools exist.

## Slow commands and managed background jobs

- Remote `bash` automatically promotes a command still running after 30s to a managed `bg_N` job and returns `status: "running"`, `job_id`, and an output preview. Default total timeout: 300s; maximum: 600s; at most 8 concurrent background jobs. Short commands and explicitly short timeouts (`timeout <= 31s`) remain synchronous by default.
- For a command known to exceed 30s (long builds, full test suites, or observation scripts), use `bash` with `async: true` to obtain the job ID immediately. Start 2-3 independent slow jobs when useful; avoid resource contention and conflicting changes. Use `run_checks` for independent short checks, not as a background-job substitute.
- Call `shell_wait({})` by default: deliver an already-finished undelivered result immediately, or wait on completion events for up to 25s. Completion wakes the wait immediately. Use `job_id` for a specific job, `wait_all: true` for all running jobs, and `max_wait_seconds <= 25` to bound a wait.
- `action: "wait"` is the default. Use `"list"` to list jobs, `"status"` with `job_id` to inspect live/final output without consuming delivery, or `"cancel"` with `job_id` (or `"all"`) to terminate the selected process group(s). `max_output_bytes` overrides the default 32 KiB head+tail budget (maximum 1 MiB) when needed.
- On `status: "running"`, perform other non-conflicting reads/edits or wait again. On `status: "idle"` (no running or undelivered jobs), stop waiting. Inspect terminal results and actual exit status before claiming success. Interrupting a wait does not cancel the job; use explicit cancellation when needed.
- Never emulate background execution with `nohup`, shell `&`, or sleep/poll loops to evade the tunnel deadline. Use the managed job tools instead.

## Work and verify

1. For registered projects, call `project_list` to discover available projects and obtain `project_id`, then pass `project_id` to file and shell tools (`batch_search`, `quick_outline`, `read_batch`, `apply_edits`, `run_checks`, `read`, `write`, `edit`, `ls`, `find`, `grep`, `bash`). Paths may be project-relative or absolute within the project. On multi-machine hubs, `project_id` (and returned `session_id` / `job_id`) automatically routes each call to the owning machine with no `host` parameter. Reuse known context and inspect relevant Git state with `batch_search` before modifying a worktree.
2. Combine independent discovery queries. Use `quick_outline` only when it saves reading bodies; read relevant slices with `read_batch`. Follow offsets, line ranges, and truncation indicators. Do not treat capped results as exhaustive.
3. Inspect original content before editing. Prefer exact, unique hunks; use line bounds to disambiguate. Use `dry_run` when impact or matching is uncertain. Keep default prevalidation; it is not a transaction or rollback guarantee. Use `best_effort` only when partial changes are explicitly acceptable. Use `write` for whole-file creation/replacement, not a small patch.
4. Re-read affected content and inspect the diff. Run targeted checks first, then complete required validation gates. Use `run_checks` for independent short commands, bounded inline `verify` with live Shell Access, and managed `bash` jobs for slow gates. Keep dependent steps ordered; avoid unrelated shell chains. An applied edit, dry run, or running job is not a passing test.
5. Keep total synchronous call time below 45s, including all command waves. `run_checks` and inline `verify` do not bypass transport deadlines. Never skip, weaken, or falsely pass required validation. Await and inspect the terminal result of each required background check; report a gate as incomplete if its result cannot be verified.
6. On a timeout/disconnect with uncertain effects, inspect actual state and existing jobs (`shell_wait` list/status) before retrying; never blindly replay mutations or launch duplicate jobs. Report changed paths, actual checks and exit status, commit status, and unresolved gates.

## Authority

- Native file and Shell Access grants are separate. `bash`, `run_checks`, `apply_edits.verify`, and `shell_wait` require live Shell Access. On `native_files_grant_required`, `native_shell_grant_required`, or other authorization denial, stop the affected operation and tell the user they can enable the grant (or 1-click **All Remote AI Endpoints (`remote:all`)**) in CodeBridge.app → Permissions & Security. Never route around a denial, expand scope, or expose secrets.
- Shell Access revocation or daemon shutdown immediately terminates all running background process groups.
- Local coding-agent delegation is disabled by default. Do not invoke `agent_*` tools or autonomously outsource your own code reading, editing, or development work to local coding agents (e.g. `omp`, `opencode`, `codex`), including through managed background jobs.
- **Subject-under-test exception:** When the user explicitly requests building, testing, acceptance testing, or starting an agent/runtime binary, launcher, or Docker container as the subject under test (including `omp`, `opencode`, or `codex` inside containers or test fixtures), perform the requested operation through `bash` and, when needed, `shell_wait`, subject to existing Shell Access and scope constraints. Do not refuse solely because the agent is the test subject. This exception does not enable `agent_*` tools or permit outsourcing your own work.
- Preserve unrelated work. Obtain explicit authorization before destructive cleanup, credential changes, deployment, publishing, or pushing.
