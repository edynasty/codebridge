---
name: codebridge-write
description: Modify native UTF-8 files through CodeBridge V2 absolute-path read/write/edit with locally granted authority and atomic conflict detection. Keep Project-authorized patch/rollback operations separate; never invent native preview, confirm or checkpoints.
---

# Native file mutations

Discover the connected tool schemas first. Native `read/write/edit/grep/find/ls`
do not require a Project, Session, Run or workspace. They require a durable local
principal/path/action grant; remote tools cannot create that grant. Do not bypass
a refusal through Bash, an agent, Browser or Computer capability.

## Create, replace or edit

1. Use the user's intended absolute `path`; never silently choose another file.
2. `write {path, content}` creates or atomically replaces one UTF-8 text file.
   The parent directory must already exist.
3. `edit {path, edits:[{oldText,newText}]}` matches every oldText against the
   original file. Each match must be unique and replacement ranges must not
   overlap. Empty newText removes that exact block.
4. A conflict requires a fresh read and an intentional revised change. Never
   broaden a match merely to force a write.
5. After mutation, read back the relevant content and verify the user's goal.

Native operations have no `preview`, `confirm`, `checkpoint_id`, parent-directory
creation, multi-file transaction or file-delete tool. Explain the proposed change
before a consequential mutation when needed; do not send invented schema fields.
A compensating edit is another atomic mutation, not automatic rollback.

## Uncertain commits and filesystem boundaries

- `mutation.committed=true` with `commit_uncertain` means the file may already
  have changed. Read and reconcile before retrying; do not claim unchanged data.
- UTF-8 text only, no NUL; single file maximum 512 KiB, read page maximum 64 KiB.
- OS/TCC/ACL/permissions and regular-file checks remain authoritative. Native
  replacement can reject ACL-bearing files; do not remove ACLs to make it pass.
- Atomic replacement does not promise preservation of all xattrs/resource forks
  or hardlink topology. Do not use it for metadata-sensitive files without the
  user's explicit intent and a suitable independent backup.
- The full-access grant is not a filesystem sandbox or per-conversation grant.
  Scope edits to the request and preserve unrelated existing changes.
- A Trusted Unattended policy instead grants exact Project roots with
  `read/list` or `write/edit`. A path outside those roots is denied even when a
  broader legacy grant exists; do not treat one Project's roots as another's.

## Separate Project operations

If discovered, `project_read/project_write/apply_patch/rollback_patch/checkpoint`
use their own Project + Session + Run authorization and exact current schemas.
A native-file grant does not authorize them. Do not mix their artifacts/rollback
contracts with Native Files or substitute one path to evade another's denial.
