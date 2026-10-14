---
name: codebridge-write
description: Modify native UTF-8 files through CodeBridge V2 absolute-path read/write/edit with locally granted authority and source digests. Keep Project-authorized patch/rollback operations separate; never invent native preview, confirm or checkpoints.
---

# Native file mutations

Discover the connected tool schemas first. Native `read/write/edit/list` do not
require a Project, Session, Run or workspace. They require a locally granted
full-access opt-in for the caller class; remote tools cannot create that grant.
Do not bypass a refusal through an agent, Browser or Computer capability.

## Create, replace or edit

1. Use the user's intended absolute `path`; never silently choose another file.
2. For an existing file, `read` current content and retain its source `digest`.
   Pagination uses source-byte offsets; do not compute a replacement digest from
   masked output or assume a page is the complete file.
3. `write {path, content}` without `expected_digest` creates only. Existing-file
   replacement requires `expected_digest` equal to the current read digest.
4. `edit {path, old_text, new_text, expected_digest}` requires nonempty old_text
   occurring exactly once. Empty new_text removes that match, not the file.
5. A conflict requires a fresh read and an intentional revised change. Never
   broaden the match or retry with an empty digest to force an overwrite.
6. After mutation, read back the relevant content and verify the user's goal.

Native operations have no `preview`, `confirm`, `checkpoint_id`, parent-directory
creation, multi-file transaction or file-delete tool. Explain the proposed change
before a consequential mutation when needed; do not send invented schema fields.
A compensating edit is another digest-checked mutation, not automatic rollback.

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

## Separate Project operations

If discovered, `project_read/project_write/apply_patch/rollback_patch/checkpoint`
use their own Project + Session + Run authorization and exact current schemas.
A native-file grant does not authorize them. Do not mix their artifacts/rollback
contracts with Native Files or substitute one path to evade another's denial.
