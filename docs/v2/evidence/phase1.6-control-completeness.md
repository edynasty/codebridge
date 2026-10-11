# Phase 1.6 — ordinary-control completeness repair

Date: 2026-10-11. Starting HEAD: `533249e10d28e27f24351a582c64400f0395d4ed`. Branch: `phase-1.6-p21-p22-control-completeness`.

This is a capability/correctness checkpoint, **not a rerun of the preregistered A20 benchmark**. The historical A20 FAIL, its 2/7 completion result and corrected B15.5 attribution remain unchanged. Phase 1.6 remains NOT_FROZEN. Next: rerun the preregistered matched workload unchanged against the repair commit.

## Root cause and contract correction

- `browserNodeProbeFn` recognized editable native input/textarea types only. A real `role=textbox contenteditable=true` therefore had `editable=false` and no fill action. `walkNode` also omitted editing hosts lacking a known role/native tag. Collection now includes explicit HTML editing-host transitions without flooding candidates with inherited spans; the live probe uses actual `isContentEditable`, not ARIA role. Empty/true/plaintext-only attributes and inherited accessible textbox nodes are supported.
- `allowedActionsFor` excluded ARIA combobox and custom option roles from clickable roles. Visible enabled same-origin triggers and custom options now admit existing typed exact-ref click. Native `<option>` retains native-select ownership and `option_refs`; arbitrary listbox containers and role-only textboxes do not gain click/fill.
- Ordinary `fill` now resolves the exact node in the existing broker-owned isolated-world convention. Native/password distinction, connectivity, tag/role/type/name, active document/current origin, enabled/read-only/inert state, visibility and hit test are checked before the effect hook and again in the synchronous guard after focus. Contenteditable uses the browser's plain-text editing command (`insertText`, or selected-content deletion for clearing), never HTML assignment/framework handlers. Caller text is JSON data. Input notification plus change notification drive application state. Unsupported/exception/unparsed post-dispatch outcomes remain unknown; no direct-DOM fallback.
- The capability replay exposed an integration regression: first fill created an auxiliary isolated context, and `handleContextCreated` advanced the document context generation for every world. The second valid field ref in the same batch was safely stopped as stale. Auxiliary-world creation now leaves the default document generation intact; default-context replacement and context clearing still invalidate refs. Deterministic epoch coverage and a real first-fill/two-target batch regression protect this boundary.
- Existing `press` keys are unchanged. Lost editability, failed exact-node focus or changed live state is refused before trusted key dispatch. Nonfocusable inherited descendants are not guessed/rematched to an ancestor for press.

Public wire schema/action union: unchanged. The `188491e` secure-fill union correction and P27 native credential guards remain preserved. New actions, selectors, caller JavaScript, coordinates, arbitrary key sequences and rich-text manipulation: none.

## Native acceptance environment

Darwin 27.0.0 arm64; Go 1.26.5 darwin/arm64; Apple clang 21.0.0. Qualified Chrome for Testing 154.0.8037.92:

`/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`

No Accessibility, Screen Recording or Input Monitoring grant was requested or changed. Existing test-daemon trust/permission seams remain acceptance-only; the inherited host-process Computer-permission warning still appears in fixture logs. This is not production daemon TCC qualification or a production Keychain proof. Production permission checks are unchanged.

## Focused behavioral proof

Real Chromium fixtures passed:

- Plain-text fill: explicit true/empty attribute/plaintext-only, empty editor, nested text, inherited textbox and native input; replacement and clearing; literal markup/quotes remain text; event-driven model equals entered text; native editing input is trusted; sibling/sentinel state is isolated; action journal closes.
- Contenteditable refusals at observation, after effect hook and during synchronous focus handlers: false editability, identical clone, detachment, hidden target/ancestor, overlay, inert, ARIA disabled/read-only, native disabled/read-only, role/name change and redirected focus. No editor/replacement/sentinel write; broker pre-effect failures report dispatch none and add no started row.
- Role-only textbox cannot fill; password and password+contenteditable still route ordinary fill to auth_required. Meaningful inherited target survives more than the candidate ceiling of preceding unnamed spans.
- Custom button combobox, popup button and editable input combobox: activate, fresh popup observation, exact custom option click, dependent save and independent business-state verification.
- Combo refusals: replaced trigger, hidden/inert/ARIA/native-disabled trigger, replaced same-label option, changed list, closed popup, removed option, disabled option and inert popup. Zero chosen/saved/decoy effects; dispatch none. Fresh ineligible observations do not advertise click.
- Two-target first-fill batch completes both cited fields without auxiliary-world stale churn; actual editor and sibling business values verify both writes.

Native editing uses Chromium's deprecated `execCommand` API because it supplies the qualified browser's ordinary plain-text/event behavior. Other browser builds are not proven by this checkpoint. Rich-text formatting, mentions, ranges and editor-specific transformations remain outside the contract.

## Previously blocked matched objectives — capability checks only

The existing `browsera20_matched_test.go` site, dependent transitions, two-save recovery and success conditions were not edited. The new acceptance-only Python replay consumes shipped MCP observations and exact refs, with no model/selector/JavaScript capability. Opening each dynamic popup is followed by a fresh observation. Login setup uses the existing trusted app-role Open Login and synthetic-cookie human-completion representation; it does not prove real authentication.

| Objective | Unchanged business success condition | Result |
|---|---|---|
| O5 tunnel/workspace | Dynamic search/exact workspace, dismiss notice, create tunnel | PASS |
| O7 association recovery | First save does not persist; edit/reselect/second save persists exact workspace | PASS |
| O8 runtime key dialog | Project and expiration popups, dependent runtime permission, result acknowledgement | PASS |
| O11b contenteditable composer | Original bounded prompt accepted; fixture tools-discovered/health result rendered | PASS |
| O11c installation | Connection → dependent tunnel → authentication selections, explicit trust, installed/connected | PASS |

Independent final oracle: `tunnel_created`, `workspace_saved`, `runtime_key_created`, `message_sent`, `mcp_installed` all true; `wrong_target_dispatches=0`. The conversation result is local fixture business state, not proof of remote MCP execution. The final oracle is read on the installed page, so `composer_present=false` is expected; composer success is proved by its preserved `message_sent` checkpoint and focused editor/state fixtures.

Raw sanitized capability trace: [phase1.6-control-completeness-capability.json](phase1.6-control-completeness-capability.json). It contains tool kinds/statuses, sizes/timing and boolean business checkpoints, not page bodies, prompt text or credentials. Final replay has 69 MCP calls, 42 typed actions (8 fill/34 click), no recorded stop/error and 5/5 required business checkpoints. These are script audit counts, **not Main-Agent semantic turns or a benchmark speedup**.

### Acceptance-harness failures retained in the diagnosis

Initial setup had an HTTP 500 before any objective. A diagnostic replay reached O5 and exposed the auxiliary-world stale stop described above. A subsequent run exposed empty headed-page-session selection: `Network.setCookie` was incorrectly sent at browser scope (`-32601`), and failure reporting masked it when the oracle also failed. The existing acceptance bridge now waits for the existing guarded auto-attach event, without creating a target/second session or changing the matched site. The replay preserves primary HTTP error details even if the oracle is unavailable. Final capability replay then passed all five objectives.

## Validation and status

Focused deterministic command passed:

```sh
go test ./internal/daemon/ -run '^(TestBrowserContextGenerationTracksDocumentReplacement|TestCustomComboBrokerEligibility|TestSecureFill.*|TestSlice3.*)$' -count=1 -v
```

Final commands ran after the last source/test edit (including the acceptance attachment wait):

```sh
CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^TestFixture(Contenteditable|CustomCombo|SecureFillRealLogin)' -count=1 -v
CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^TestFixtureSlice5LoginHandoff$' -count=1 -v
go test ./... -count=1
go test -race ./internal/daemon/ ./internal/runtime/ -count=1
go vet ./...
go build ./...
```

All passed. Native controls/P27: 33.192 s package result; native Slice 5: 34.623 s; full suite: 18 packages passed, 11 without tests; race: daemon 63.568 s, runtime 11.937 s. Swift/App source was not changed; Swift tests were not run.

Final Slice 5 CoreGraphics log: background PID 90871 has zero on-screen normal-layer windows at blank/navigate/observe/act; explicit Open Login PID 90901 has one; headed closed PID 90901 has zero; resumed PID 90941 has zero at blank and after navigate/observe. The fixture also verifies process/profile continuity, old-ref/new-epoch behavior and caller closure. This is the managed-window boundary, not a universal focus guarantee.

Capability commands (final bridge endpoint is ephemeral):

```sh
CODEBRIDGE_A20_MATCHED=1 CODEBRIDGE_A20_BRIDGE=1 CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^TestFixtureA20CallerBridge$' -count=1 -v -timeout 35m
python3 internal/daemon/testdata/control_completeness_capability.py --bridge http://127.0.0.1:59978 --output /tmp/codebridge-control-completeness-capability-event-ready.json
```

Both passed; replay success is independently constrained by all five business checkpoints and zero wrong-target effects, not merely bridge test completion.

P24 CLOSED; P25 CLOSED; P26 PARTIAL. `PRODUCTION_KEYCHAIN_GATE=OPEN/RELEASE`; `P26_TCC_LOCAL_NETWORK_PROMPT_CLASSIFICATION=OPEN`. No Phase 2/3 work, browser_executor, freeze or A20 PASS claim.
