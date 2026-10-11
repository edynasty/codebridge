# Phase 1.6 P21 editable-content output-boundary repair

Starting commit: `2eea55deff658b45d47bcabf7b12bad3215b8c41`. Branch: `phase-1.6-p21-output-boundary`. This is a production correctness repair, separate from the subsequent A20 decision. Previous benchmark records and preregistration remain unchanged.

## Root cause and return paths

`browserobserve.go:captureTextExcerpt` evaluated bounded `document.body.innerText`. Bounding the flattened result did not exclude contenteditable source nodes. `collectObservation` placed that result in `observationOutput.TextExcerpt`; `captureObservation` performed generation consistency and existing credential redaction, then the same observation reached explicit `browser_observe` and `browser_act`/`browser_navigate` Result envelopes through the MCP tools.

Equivalent source reads also existed in `browserComputeNameSrc` (fallback text, wrapping labels and aria-labelledby references), parent `context`, and native option labels. A contenteditable editor inside those sources could expose its entered text even after fixing the excerpt alone. The real MCP fixture now checks complete MCP results, including structured and text representations, for distinctive prohibited source strings.

## Correction

- New private `browserengine_observationtext.go` contains a read-only, bounded source-pruned DOM text collector and the engine's private `ObservationText` port. No public MCP/Host IPC schema or browser action changed.
- Native input/textarea subtrees, contenteditable/editing-host ancestry (including empty/true/plaintext-only and inherited descendants) and textbox-content subtrees are excluded before text collection. A `contenteditable=false` fragment inside an editing host is still excluded. Native select labels inside input-content ancestry and editable descendants are excluded too.
- Shared name/context helpers use source-pruned text, keeping observation and action name-identity computation consistent. Static accessible labels remain target metadata; an unlabeled editing host is not named from its entered text.
- Observation probes and main-frame excerpt capture resolve/read in an existing broker-owned isolated world. Page-realm getter replacement cannot falsify the collector. No live DOM mutation, input-value reads, selector surface, substring redaction, HTML dump or denied-frame traversal.
- Collector traversal is bounded to 10,000 visited/pending nodes and 256 ancestor levels; excerpt remains bounded to 4096 UTF-8 bytes. Unknown/deep ancestry fails closed. Open shadow roots and assigned slots participate; closed-root excerpt contents are omitted. Existing before/after document/context/transition generation checks, Policy output gates and credential redactor remain intact.
- Independent non-editable headings, field labels, shadow business text and confirmation remain readable, including text that also happens to occur in an input. Ordinary plain-text fill and custom combobox actions are unchanged.

## Real-browser acceptance

Native qualified Chrome for Testing 154.0.8037.92 at `/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`.

`TestFixtureP21EditableOutputBoundary` exercises real MCP observe/navigate/act over the real broker/qualified Chromium. Distinct synthetic input content is absent in the full MCP response for populated/nested/inherited/empty-attribute/plaintext-only editors; native input, textarea, readonly textarea and password; ARIA textbox contents; open-shadow and shadow-host inherited editing; an editing-host native select; aria-labelledby referencing the editor; wrapping-label and parent-context paths. A typed fill independently verifies actual text and input-event state; typed Send verifies the non-editable `Message sent` business confirmation. Immediate fill, click and navigation Result observations obey the exclusion. Replacement editors and poisoned page getters remain excluded. Target/excerpt bounds remain enforced. Separate real denied-frame regression preserves the Policy boundary.

The existing contenteditable/custom-combo adversarial fixtures cover changed editability, replacement, detach, hidden overlays, inert/readonly/disabled state, role/name changes, changed/closed/disappeared popup options and refusal before unintended effects. Secure-fill real fixtures preserve exact-origin/ancestor/scheme/TLS and no-submit behavior. No real production credential or Developer ID Keychain proof occurred.

Final native Slice 5 handoff after the last source/test edit: background PID 25833: 0 windows (blank/navigate/observe/act); headed PID 25865: 1; headed closed: 0; resumed PID 25889: 0 (blank and resumed navigate/observe). CoreGraphics remains acceptance-only; no new AX/TCC grant. Existing inherited host permission-conflict warnings remain visible and do not constitute production F2 acceptance.

## Decision boundary

This repair does not retrospectively turn the previous A20 FAIL into PASS. A20 remains NOT_READY_TO_FREEZE until a fresh unchanged preregistered matched run validates both business completion and corrected output capture on the repair commit. P24/P25 correctness stays CLOSED, P26 PARTIAL. Production Keychain remains OPEN / RELEASE; P26 TCC/Local Network/prompt classification remains OPEN.

## Executed validation

All commands below passed on the repair tree after the final source/test edit. Native fixtures executed, not skipped (daemon 87.929 s); full daemon 13.748 s; race daemon/runtime 63.386/11.681 s.

```sh
CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 go test ./internal/daemon/ -run '^(TestFixtureP21EditableOutputBoundary|TestFixtureSlice3Broker.*|TestFixtureContenteditable.*|TestFixtureCustomCombo.*|TestFixtureSecureFillReal.*|TestFixtureSlice5LoginHandoff)$' -count=1 -v
go test ./... -count=1
go test -race ./internal/daemon/ ./internal/runtime/ -count=1
go vet ./...
go build ./...
git diff --check
git diff --cached --check
```

The secure-fill MCP wire-union regression is included in the uncached full/race daemon runs. No Swift/App code changed. Earlier acceptance attempts exposed test harness issues (MCP client options, navigation's actual wire fields, fixture mutation return serialization and assuming byte-budget truncation metadata); those were corrected without changing production eligibility, Policy or observation bounds.
