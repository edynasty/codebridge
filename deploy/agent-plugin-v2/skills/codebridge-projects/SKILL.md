---
name: codebridge-projects
description: Manage registered CodeBridge projects and project-bound sessions on the connected Mac. Use for project discovery, registration, rename, removal, or session management.
---

# Project and session management

- For project discovery call `project_list`, then `project_get` with the returned `project_id` when the user needs root and availability details. Preserve exact returned IDs in later calls.
- To register a folder call `project_add` with the user-specified absolute `root`; supply `name` and `writable` only when explicitly intended. Registration does not grant Agent, Browser, Computer, or Shell rights. Shell execution needs the owner's separate Shell Access grant in the signed Mac App.
- For a chosen project call `session_list`; filter by `project_id` when appropriate. Reuse an owned open session when it matches the task or call `session_open` with the exact `project_id` for a new one. Do not invent session IDs.
- `project_rename` requires the exact `project_id` and intended `name`. `project_remove` unregisters the exact `project_id` and archives child sessions without deleting files. `session_archive` archives an idle `session_id`; verify the target and obtain explicit authorization before archive/remove.
- Do not delete files to remove a project. Never treat a registered project as unlimited native filesystem scope.
- Return the project name, confirmed root, availability, session status, and next action. Distinguish denied, archived, missing, and active states.

- Session reuse here means a CodeBridge owned `ses_...` Session. It does not select an OMP native session. For OMP CLI continuation follow `codebridge-agent` native OMP guidance; for CodeBridge Agent continuation retain the same `project_id` and `session_id` and pass the intended `continues_run_id`.
