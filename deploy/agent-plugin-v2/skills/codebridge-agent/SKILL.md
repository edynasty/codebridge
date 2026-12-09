---
name: codebridge-agent
description: Start, continue, and inspect coding-agent runs on the connected CodeBridge host from ChatGPT. Use when the user asks to run or resume local coding work.
---

# Project-bound AI Agent runs


## Explicit OMP invocation gate

Invoke OMP **only** if the user explicitly instructs you to call/start/resume OMP in the current ChatGPT conversation. Never proactively launch, continue, retry, or schedule OMP. This includes `agent_start` with an OMP provider or default OMP profile, any native `omp` command via `bash`, and detached/background jobs. Asking for an OMP prompt, a recommended model, a plan, a report review, or status information does **not** authorize starting or resuming OMP. Prior approvals and configured defaults are not permission. Use non-OMP tools to satisfy other requests; if execution truly requires OMP, ask for the user's explicit instruction first. Read-only inspection is not permission to advance an OMP session.


1. Call `project_list` and `session_list` to identify the exact `project_id` and owned `session_id`. Use `session_open` with the project ID if the user needs a new context.
2. For a new run call `agent_start` with exact `project_id`, `session_id`, `provider`, `task`, `autonomy`, `timeout_seconds`, and a stable `idempotency_key`. For a continuation, also use the explicitly intended `continues_run_id`; continuation creates a new Run in the same session. Supply `model`, `thinking`, `role`, `profile_id`, `browser_session_id`, `site`, or `credential_ids` only when known and authorized. Ask one focused question when a required provider or autonomy choice is unknown.
3. Use `agent_status` with `run_id` for an explicit status check and `agent_result` only for a known terminal run or explicit result request. Avoid busy polling. Use `runs_list` with exact `session_id` and `project_id` for run discovery; never infer completion from queued/running state.
4. Call `agent_cancel` with `run_id` when requested or when an explicitly authorized stop condition is met. After an ambiguous timeout, inspect existing state before starting anything again; never duplicate a Run blindly.
5. Reuse durable approvals and existing grants for the exact Project/provider/model/autonomy scope across new Sessions and reconnects; a matching grant executes without repeated local approval, and wider scope requires a new local decision. Shell Access (native `bash`) and Desktop Access are separate owner decisions and never authorize a Run; there is no Trusted Execution window to open or configure. `agent_cancel` only requires Run ownership and remains usable after a policy denial or revocation. Report verified changes, tests, status, and outstanding tasks; avoid concurrent edits to the same worktree. The explicit current-chat OMP invocation rule above remains mandatory.

## Native OMP CLI sessions are not CodeBridge Runs

This section applies only when using an explicitly authorized native `bash` command to run OMP directly. Do not pass an OMP session UUID to CodeBridge `continues_run_id`, and do not assume CodeBridge `ses_...` or `run_...` IDs can be passed to `omp --resume`.

1. Prefer CodeBridge `agent_start` + an exact `continues_run_id` when an owned Project/Session/Run exists. Inspect `runs_list` and the terminal state first; do not start overlapping Runs in one worktree.
2. For direct OMP CLI, inspect the existing native session metadata under `~/.omp/agent/sessions/` and verify its project/worktree and task identity. Reuse the exact known native session with `omp --resume <native-session-id> -p "<incremental task>"`, or `omp --restore <native-session-path>` only when specifically recovering an interrupted turn. `--continue` selects the most recent eligible session and is unsafe when multiple jobs share a project.
3. Plain `omp -p "<task>"` starts a NEW native conversation. Non-interactive `-p` does not itself provide continuation; always specify `--resume` explicitly when continuation is intended.
4. For detached execution, use a single-flight supervisor: unique job identity; a verified no-existing-job precondition; and for `launchd`, `RunAtLoad=true`, `KeepAlive=false`. Do not use `launchctl submit` as a durable one-shot runner without verifying its restart semantics. Save job state, log, and terminal status outside the worktree.
5. After timeout, disconnect, or ambiguous submission, inspect the existing process, native session log, worktree and result before deciding on a retry. A retry must be idempotent and must not spawn duplicate OMP turns or concurrent writers. Do not terminate another session just to clear a lock.
6. A daemon/App restart may interrupt the CodeBridge transport, not the independent native OMP job. Distinguish the detached job's process and durable evidence from the ChatGPT tool response. Never report a task completed solely because it was launched; report an actual terminal result with verified artifacts.
7. Release tasks require explicit authorization, versioned backups, verified rollback, no macOS authentication bypass, and a stop gate when TCC, signing, or permission state is unsafe.

## Native OMP runbook: exact selection, invocation, completion

When the user specifically asks to resume an existing local OMP conversation, or CodeBridge `agent_start` does not own that native conversation, use this workflow through a permitted `bash` invocation. Never silently substitute a new `agent_start` Run for that native session.

1. Establish the precise Mac repository path and `git status --short --branch`. Check other active OMP processes and whether a run already owns that worktree. Do not start another writer while one is active.
2. Inspect `~/.omp/agent/sessions/<project-directory>/*.jsonl`. Each native JSONL session has a `type: "session"` record containing `id` and `cwd`. Match `cwd` to the chosen canonical project path and use the **full** session UUID or session file path, never a guessed prefix. Do not dump conversation content or secret-bearing logs into chat.
3. Check the last run's recorded result, commits, working tree and any detached-job state before continuing. For an existing terminal native conversation, invoke from the exact project directory:
   ```bash
   cd "/absolute/path/to/project" || exit 1
   omp --resume "<verified-native-omp-session-UUID>" \
     --model "sub/gpt-5.6-sol" --thinking high \
     -p "Proceed with the next authorized task; verify the existing changes first."
   ```
   The model and effort are illustrative: use the user's intended model and effort, or omit them to retain OMP configuration. The command uses `--resume`, **not** `--continue`; the latter is sensitive to which session was most recently written.
4. When the task needs an external deadline, pass `--max-time <explicit-duration>`. Otherwise do not invent a wall-clock deadline. Never append `--auto-approve` merely to avoid a legitimate approval: only use it when the user specifically authorized that tool-approval mode in this task.
5. For detached execution, write an owner-private prompt/log/status outside the repository and start **one** dedicated `launchd` job via an explicit plist with `RunAtLoad: true` and `KeepAlive: false`. Verify that its label does not exist, record the exact native session, and mark RUNNING only after checking that the child actually started. A journaled, atomic per-session lock or equivalent single-flight mechanism is required. Report the job PID and status location, not success.
6. On status follow-up, read the job's terminal marker **and** OMP session/artifacts. If interrupted, first check the old PID and native session history; use `--restore <verified-path>` only if recovering that particular unfinished turn and the original owner is no longer active. Never rerun a deploy step without checking the existing release/rollback state. If the result is blocked by TCC, approval, or login state, report the blocker and do not try to bypass it.

The plugin cannot register native OMP UUIDs as CodeBridge-owned `run_...` records by changing this Skill alone; such integration would require a distinct, reviewed native tool/backend contract. Remote `bash` remains subject to CodeBridge's current authorization policy and macOS protection gates.
