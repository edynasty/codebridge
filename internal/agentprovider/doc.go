package agentprovider

// Integration notes:
//
// OMP uses the v18.10.0 JSONL RPC protocol (get_state, prompt, prompt_result,
// session_settled), not print-mode timestamp discovery. get_state returns the
// native sessionId and optional sessionFile before the task is submitted.
// Successful prompt completion waits for native asynchronous work to settle.
// Resume passes --resume with the exact local locator or native ID, and every
// adapter rejects a live native binding different from the requested session.
// OMP --auto-approve and ordinary OpenCode run --auto are host-full execution.
// Neither is represented as a read-only/workspace-write or OS browser sandbox.
// OpenCode run --format json --session resumes without --fork or --continue.
// Codex uses exec (or exec resume ID) --json with explicit -c sandbox_mode and
// -c approval_policy="never" in that subcommand's own scope. Fresh exec also
// passes --sandbox. Constructors do not assert CLI/model availability; Health
// and the composition root's real execution evidence establish availability.
//
// StateDir is a native state/config root, not a CodeBridge lifecycle database.
// Leave it empty to retain the installed CLI's default credentials/configuration.
// In particular, a fresh PI_CODING_AGENT_DIR or CODEX_HOME does not implicitly
// inherit credentials from the user's original native home. Environment is
// operator/runtime supplied; DeniedEnvironment strips custom daemon credentials
// after all overrides, and CODEBRIDGE_TUNNEL_TOKEN is always excluded.
//
// OpenCode browser-only is a separate, fail-closed browser_executor mode. The
// runtime must supply an empty delegate root and exactly BrowserTools(), with a
// single inline codebridge MCP server whose fixed local command is the isolated
// daemon binary plus agent-mcp-shim. Its only environment is the run callback's
// CODEBRIDGE_AGENT_MCP_SOCKET and CODEBRIDGE_AGENT_MCP_TOKEN. It never inherits
// project file authority, browser_start, or credential enumeration tools.
// The adapter retains only the approved native provider definition, isolates
// config/home discovery (not native auth data), disables external/default
// plugins and skills, rejects managed/MDM config, and reconstructs global and
// per-agent deny-all/exact callback permission. Bounded native debug config
// introspection must agree with this policy and server before launch. A bounded
// models probe must list the exact selected Ark model. Thinking off supplies
// thinking.type=disabled in that model's options (including native title calls)
// and its explicit none variant, then verifies both in effective native config.
// --variant none alone is not sufficient in installed OpenCode 1.18.32. This
// establishes outbound request intent, not upstream acceptance or zero reasoning
// tokens; those require a successful real response from the selected model.
// This is provider-side tool restriction, NOT an OS sandbox. Run-scoped daemon
// callback attenuation remains required; it is not implemented in this package.
// Changes to same-uid native configuration are not a hostile-user boundary.
//
// OMP browser-only uses the inspected installed 18.10.0 native SDK, not the CLI
// --no-tools flag. ModelPolicy's exact local model and thinking level are
// resolved from native configuration without fuzzy selection or fallback.
// Isolated settings, HOME, agentDir and empty root
// suppress discovery, memory, rules, plugins, extensions, advisors and titles.
// Native restrictToolNames plus allowRestrictedCustomTools admits only the six
// explicit Run callback proxies; ambient MCP is disabled. Both callback discovery
// and effective registered/enabled/active tools must be exactly BrowserTools()
// before RPC get_state can bind or a prompt can dispatch. Unsupported SDK/source
// layouts fail closed. Ordinary OMP history/resume is unchanged; browser resume
// is rejected rather than restoring ordinary project/Main-Agent history. All
// restricted native session artifacts are private and removed at Run teardown.
// Final wire model and six tool definitions are checked per request; missing
// or wrong returned model identity aborts and fences callback effects. Native
// model/thinking policy is rechecked before dispatch and callback admission.
// Normal reasoning is allowed, not a security violation. Callback decisions
// are released only after complete response verification. Native tool proof
// does not establish real Chromium acceptance or end-to-end speed improvement.
// The embedded runner's selfTest configuration injects simulated model calls
// into the installed native agent loop to exercise denied-tool dispatch; it is
// not selected-model or upstream-response evidence.
// Explicit acceptance may opt into BrowserEvidenceDir: a private owned
// per-Run file counts verified native decisions, attempted/returned/refused
// callbacks and exact repeated arguments. No argument, fingerprint, content
// or credential is retained. Fresh refs stay distinct; repeats are not errors.
// Missing evidence is unavailable, never fabricated zero. Normal operation
// leaves this unset and does not perform fingerprinting or evidence I/O.
//
// Live records are capped at 1 MiB, final output at 256 KiB and delivery at 256
// events. Ordinary events may be dropped under backpressure; a slot is reserved
// for the first native session binding. Output parsing continues while delivery
// is saturated. Oversize native records fail the run rather than pretending a
// discarded answer was a successful result. Raw payloads are JSON-excluded;
// only allowed presentation kinds survive the V1 adapter projection, and
// thinking/reasoning entries are omitted in both live events and history.
//
// All providers use isolated process groups and kernel process start identity
// on Darwin/Linux. Live signals verify exact identity before reaping; leader
// exit is observed independently of inherited pipes and group signalling is
// single-shot. Groups are cleanup conventions, not OS isolation. Recovery is
// D10 with no native approval routing or reattachment: verified disposal precedes
// explicit new-Run resume; missing identity or unattributable surviving groups
// retain ownership and require reconciliation. Restart inspect/signal is not an
// atomic kernel operation, and descendants can escape their group.
// Providers own no CodeBridge Session/Run persistence or V1 permission state.
