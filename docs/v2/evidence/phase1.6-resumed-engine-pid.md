# Phase 1.6 resumed browser engine PID correction

Discovered during the P21 output-boundary rerun against `0466555`, after the unchanged seven matched objectives completed without editable-content exposure. Preserved ledger: [first repaired-output rerun](phase1.6-p21-boundary-rerun-first.json).

## Concrete runtime evidence

The bridge's real engine reported platform headed/resumed PIDs 28091/28317 and chat headed/resumed PIDs 32618/32676. The final real MCP `browser_status` returned state `active`, the new resumed page ID, and `engine_live=true`, but PID **27453**: the retired initial headless engine. This is durable engine metadata, not a window-boundary or profile-continuity failure. Native window, cookie, epoch and caller-closure proofs remain valid.

`watchHeadedLogin` published the resumed engine, then used `UpdateBrowserSessionState(..., active, headless_resumed)`. That transaction advanced the epoch/reason but never replaced the PID. `browserRecordOutput` correctly rendered that stale durable record, making the caller-visible status false.

## Narrow correction

Reuse the existing `UpdateBrowserSessionEngine` attachment transaction when publishing the resumed headless engine. When the durable prior state is the existing `starting / human_window_closed` transition, that same transaction retains the accepted epoch increment and `headless_resumed` reason while replacing the PID. Active state, identity and journal remain atomic; failed attachment still hard-closes with `resume_journal_failed`. Initial attachment semantics and all public APIs/schemas stay unchanged. No profile/login redesign, new action or benchmark bypass.

`TestFixtureSlice5LoginHandoff` now also verifies that the durable/status PID equals the independently inspected real resumed process PID. Existing epoch, journal-content, same-profile cookie, old-ref, caller-closure and 0→1→0 native-window assertions are unchanged.

The first repaired-output rerun is preserved, not silently discarded. Its two invalid auth reason attempts and one cross-site link denied by the retained engine site gate are recorded as caller errors/expected boundaries, not successful auth transitions. The subsequent final matched rerun must use the shipped `caller_declared` reason, retain all actual calls, and independently check the corrected status identity. Phase 1.6 is not frozen by this metadata repair alone.

## Validation on corrected tree

Native control/output/secure-fill/handoff fixtures passed after the last source edit (`CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^(TestFixtureP21EditableOutputBoundary|TestFixtureContenteditable.*|TestFixtureCustomCombo.*|TestFixtureSecureFillReal.*|TestFixtureSlice5LoginHandoff)$' -count=1 -v`, 58.885 s). Real resumed PID **36914** matched durable/status metadata; background 36857 had 0 native windows, headed 36891 had 1, closed/resumed 0. Cookie continuity, new epoch, old-ref refusal and existing handoff journal assertions passed.

The first full check encountered an unrelated, untouched Host IPC rejection test failure: `TestUnknownRoleRejected` saw `connection closed` instead of `-32602`. [INFERENCE] The client's competing closed-connection/queued-response select explains a response-vs-close timing race; this is not evidence of accepting an unauthorized role. No IPC implementation/test was changed. Focused `go test ./internal/hostipc/ -run '^TestUnknownRoleRejected$' -count=1 -v` and the subsequent uncached `go test ./... -count=1` passed. `go test -race ./internal/daemon/ ./internal/runtime/ -count=1` passed (61.824/11.398 s), followed by successful `go vet ./...`, `go build ./...`, `git diff --check`, and `git diff --cached --check`.
