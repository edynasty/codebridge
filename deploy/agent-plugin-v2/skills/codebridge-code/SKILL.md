---
name: codebridge-code
description: Inspect, edit, build, and test code in a registered CodeBridge project on the connected Mac. Use when the user asks for repository work.
---

# Code changes on the Mac

1. Resolve the intended project and approved root using `project_list` / `project_get` or an exact user-provided path. Confirm the actual working tree before edits.
2. Prefer `ls` (`path`), `find` (`pattern`, `path`), `grep` (`pattern`, `path`), and `read` (`path`) for targeted inspection. Use `bash` with an exact `command` and `cwd` for Git, builds, tests, or non-trivial shell operations. Limit search and output to relevant scope. Remote `bash` needs a live Shell Access grant that only the owner can create in the signed Mac App's main menu; without it the call returns `native_shell_grant_required`. Report that as a local owner decision and never retry or request broader access. That grant runs as the daemon's macOS user with no sandbox, so keep commands scoped and never print secrets.
3. Inspect Git status, branch, and locally modified files before changes. Protect existing uncommitted changes, generated files, and other agents' worktrees.
4. Use `edit` with `path` plus exact `oldText`/`newText` edits for narrow replacements; use `write` with complete `path` and `content` only when a full intended file is required. Re-read changed behavior and verify tests after edits.
5. Run the smallest relevant tests, then expand validation as needed. A command exit alone is not user-facing proof: exercise the changed path. Report paths changed, checks performed, commits (if any), and remaining blockers.
6. Require explicit authorization before destructive cleanup, deployment, credential changes, publishing, or pushing. Never print secrets or expose tokens. Respect CodeBridge native approvals and their exact scope.
