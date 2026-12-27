package daemon

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP browser tools: the first real BACKGROUND capability family
// (architecture §5.8, F19). Registration follows the computer pattern: the
// tools exist only when the durable browser store is wired, and the result
// carries either the success shape or an {error:{category, reason}} object
// with IsError=true so the model sees the refusal and can self-correct.
//
// The background browser runs headless in the daemon's own process domain:
// no Computer TCC, no arbiter, no visible desktop occupation. Its profile is
// a distinct trust domain and file: URLs are refused.
//
// Slice 2: browser_start takes an optional profile_id (a named durable
// identity, or an ephemeral id minted by an approval so a retry names a
// stable resource); navigate/status/stop bind the caller's session_id and
// answer session_not_owned for any other session — a browser session id is
// never authority by itself (design §2, §5).

type browserStartInput struct {
	SessionID string `json:"session_id" jsonschema:"Open parent session_id (ses_...) owned by this caller from session_list or session_open."`
	ProfileID string `json:"profile_id,omitempty" jsonschema:"Optional existing browser profile_id (bpr_...) to reuse; omit to mint a fresh ephemeral profile."`
}

type browserSessionOutput struct {
	BrowserSessionID string `json:"browser_session_id"`
	ProfileID        string `json:"profile_id"`
	State            string `json:"state"`
	EngineLive       bool   `json:"engine_live"`
	PID              int    `json:"pid,omitempty"`
	// PageIDs lists the authorized page ids of the session (one page in
	// v1); unknown/ungranted targets are never listed (design §5).
	PageIDs       []string             `json:"page_ids,omitempty"`
	JournalCursor int64                `json:"journal_cursor,omitempty"`
	Error         *computerErrorOutput `json:"error,omitempty"`
	// Approval is set only on an approval_required refusal; it names the
	// pending approval and never carries the token.
	Approval *approvalHintOutput `json:"approval,omitempty"`
}

type browserNavigateInput struct {
	BrowserSessionID string `json:"browser_session_id"`
	SessionID        string `json:"session_id"`
	URL              string `json:"url"`
}

// browserObserveInput is the browser_observe request (design §4).
type browserObserveInput struct {
	BrowserSessionID string `json:"browser_session_id"`
	SessionID        string `json:"session_id"`
	PageID           string `json:"page_id"`
	Scope            *struct {
		Kind string `json:"kind"`
		Ref  string `json:"ref,omitempty"`
		Role string `json:"role,omitempty"`
		Text string `json:"text,omitempty"`
	} `json:"scope,omitempty"`
	MaxTargets int `json:"max_targets,omitempty"`
	MaxBytes   int `json:"max_bytes,omitempty"`
}

// browserAuthRequiredInput is the browser_auth_required declaration.
type browserAuthRequiredInput struct {
	BrowserSessionID string `json:"browser_session_id"`
	SessionID        string `json:"session_id"`
	PageID           string `json:"page_id"`
	Reason           string `json:"reason"`
}

type browserStatusInput struct {
	BrowserSessionID string `json:"browser_session_id"`
	SessionID        string `json:"session_id"`
}

type browserStopInput struct {
	BrowserSessionID string `json:"browser_session_id"`
	SessionID        string `json:"session_id"`
}

// registerBrowserTools installs the background browser MCP tools.
func (d *Daemon) registerBrowserTools(s *mcp.Server, class CallerClass) {
	if browserBrokerStore(d.cfg.Store) == nil {
		return
	}
	d.registerBrowserStart(s, class)
	d.registerBrowserNavigate(s, class)
	d.registerBrowserObserve(s, class)
	d.registerBrowserAct(s, class)
	d.registerBrowserCredentials(s, class)
	d.registerBrowserAuthRequired(s, class)
	d.registerBrowserStatus(s, class)
	d.registerBrowserStop(s, class)
}

func browserRecordOutput(r BrowserSessionRecord, live bool) browserSessionOutput {
	return browserSessionOutput{
		BrowserSessionID: r.ID,
		ProfileID:        r.ProfileID,
		State:            r.State,
		EngineLive:       live,
		PID:              r.PID,
	}
}

// browserRecordOutputWithPages renders the record plus the live page ids of
// an open session (authorized pages only).
func browserRecordOutputWithPages(r BrowserSessionRecord, open *browserSessionOpen, live bool) browserSessionOutput {
	out := browserRecordOutput(r, live)
	if open != nil && open.pageID != "" {
		out.PageIDs = []string{open.pageID}
	}
	return out
}

// browserStartGate runs the Policy v2 start admission for the minted or
// referenced profile: under the ask policy with no live grant it durably
// creates the approval request naming the stable profile id and returns the
// gateOutcome carrying the required approval (the tool renders the
// approval_required result with its token in _meta) without starting anything.
func (d *Daemon) browserStartGate(sessionID, callerClass, profileID string, ephemeral bool) (gateOutcome, *browserError) {
	if d.trustedBrowserAllows(sessionID, profileID, "", ephemeral) {
		return gateOutcome{allow: true}, nil
	}
	if d.cfg.BrowserPolicy == BrowserPolicyAllow && ephemeral {
		return gateOutcome{allow: true}, nil // dev wildcard, explicitly ephemeral profiles only
	}
	selector, err := encodeBrowserSelector(profileID, "")
	if err != nil {
		return gateOutcome{}, browserErr("invalid_state", "invalid_params", err.Error())
	}
	if d.approvals != nil && d.approvals.grantAvailable(verbBrowserBrowse, selector, sessionID) {
		return gateOutcome{allow: true}, nil
	}
	gate := d.approvalGate(d.cfg.BrowserPolicy != BrowserPolicyAllow, verbBrowserBrowse, selector, sessionID, callerClass,
		browserSelectorLabel(profileID, ""))
	if gate.err != nil {
		return gateOutcome{}, gate.err
	}
	return gate, nil
}

func browserApprovalWaitError(err error) *browserError {
	var aerr *approvalError
	if errors.As(err, &aerr) {
		return browserErr(aerr.category, aerr.reason, aerr.detail)
	}
	return browserErr("unavailable", "approval_wait_failed", "the approval outcome could not be established")
}

func (d *Daemon) waitForLocalBrowserApproval(ctx context.Context, class CallerClass, req ApprovalRequest) *browserError {
	if class != CallerLocalMCP {
		return browserErr("invalid_state", "approval_wait_unsupported", "only a local MCP caller may wait for the signed App decision")
	}
	if _, err := d.approvals.waitForDecision(ctx, req); err != nil {
		return browserApprovalWaitError(err)
	}
	return nil
}

// browserSiteGate names the exact profile+canonical-site authority that a
// refused navigation needs. It is called only after navigateBrowser proved
// that no effect was dispatched because authority was absent.
func (d *Daemon) browserApprovalSiteGate(browserSessionID, sessionID string, class CallerClass, rawURL string) (gateOutcome, *browserError) {
	site, err := admittedBrowserSite(strings.TrimSpace(rawURL))
	if err != nil {
		return gateOutcome{}, browserErr("invalid_state", "invalid_params", err.Error())
	}
	if site == "" {
		return gateOutcome{allow: true}, nil
	}
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live || sessionID == "" || open.sessionID != sessionID {
		return gateOutcome{}, browserErr("permission_denied", "session_not_owned", "browser operation requires a live session owned by this caller")
	}
	selector, err := encodeBrowserSelector(open.profileID, site)
	if err != nil {
		return gateOutcome{}, browserErr("invalid_state", "invalid_params", err.Error())
	}
	gate := d.approvalGate(true, verbBrowserBrowse, selector, sessionID, string(class), browserSelectorLabel(open.profileID, site))
	if gate.err != nil {
		return gateOutcome{}, gate.err
	}
	return gate, nil
}

// browserMCPSessionOwned binds ingress authority to an existing parent Session.
// A delegate uses only the live lease injected by its authenticated callback
// middleware; the agent_internal class alone never authorizes parent access.
func (d *Daemon) browserMCPSessionOwned(ctx context.Context, class CallerClass, sessionID string) *browserError {
	sessionID = strings.TrimSpace(sessionID)
	if class == CallerAgentInternal {
		lease, _ := ctx.Value(browserDelegateContextKey{}).(*browserDelegateLease)
		if lease != nil && sessionID == lease.run.SessionID && d.browserDelegateLive(lease) {
			return nil
		}
	} else if nativeFileClass(class) {
		if _, err := d.ownedPrincipalSessionCtx(ctx, class, sessionID, true); err == nil {
			return nil
		}
	} else if err := browserBrokerStore(d.cfg.Store).OwnedSession(sessionID, string(class)); err == nil {
		return nil
	}
	return browserErr("permission_denied", "session_not_owned", "browser operation requires an open ses_... session owned by this caller; obtain one from session_list or create one with session_open")
}

func (d *Daemon) registerBrowserStart(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "browser_start",
		Meta: d.approvalEntryMeta(class),
		Description: "Start a managed headless background browser with its own dedicated profile " +
			"(a trust domain separate from the user's daily browser; the user's sessions are never read, imported or attached). " +
			"Pass profile_id to reuse a named durable identity or the ephemeral id from a previous approval; omit it to mint a fresh ephemeral profile. " +
			"An active Trusted Unattended policy that lists this Project and site admits the start without a new local click; " +
			"otherwise the call returns approval_required for the local human. " +
			"Returns a browser_session_id for browser_navigate. Executes on the background channel: it never touches the visible desktop.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserStartInput) (*mcp.CallToolResult, browserSessionOutput, error) {
		sessionID := strings.TrimSpace(in.SessionID)
		if sessionID == "" {
			return toolErrorResult[browserSessionOutput](browserErr("invalid_state", "invalid_params", "session_id is required"))
		}
		if cerr := d.browserReady(); cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		if d.guardAllowForTests {
			_ = browserBrokerStore(d.cfg.Store).ResolveSession(sessionID, string(class))
		}
		if cerr := d.browserMCPSessionOwned(ctx, class, sessionID); cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		profileID := strings.TrimSpace(in.ProfileID)
		// The daemon mints AND durably stages an ephemeral id here, before
		// the gate, so the approval names a stable resource and a retry with
		// the same id matches (design §2). The staged id is returned with the
		// approval_required result.
		if profileID == "" {
			staged, serr := d.stageEphemeralBrowserProfile()
			if serr != nil {
				return toolErrorResult[browserSessionOutput](serr)
			}
			profileID = staged
		} else if !validBrowserProfileID(profileID) {
			return toolErrorResult[browserSessionOutput](browserErr("invalid_state", "invalid_params", "profile_id must be a bpr_ id"))
		} else if _, perr := browserBrokerStore(d.cfg.Store).GetBrowserProfile(profileID); perr != nil {
			// A supplied id must reference an existing profile (a
			// daemon-staged ephemeral id from an earlier approval_required
			// result, or a named profile). A nonexistent id is refused
			// before any gate: an arbitrary caller-supplied id is never
			// accepted as a fresh ephemeral profile.
			return toolErrorResult[browserSessionOutput](browserErr("invalid_state", "unknown_profile",
				"profile_id does not reference a staged ephemeral profile or a named profile; call browser_start without profile_id to mint one"))
		}
		// Ephemeral-ness comes from the durable record; a named profile is a
		// durable user-level identity and never takes the dev wildcard
		// bypass.
		ephemeral, cerr := d.browserProfileEphemeral(profileID)
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		gate, gerr := d.browserStartGate(sessionID, string(class), profileID, ephemeral)
		if gerr != nil {
			return toolErrorResult[browserSessionOutput](gerr)
		}
		if gate.required != nil {
			if class == CallerLocalMCP {
				if werr := d.waitForLocalBrowserApproval(ctx, class, *gate.required); werr != nil {
					return toolErrorResult[browserSessionOutput](werr)
				}
			} else if class != CallerAgentInternal {
				out := browserSessionOutput{
					// The minted/staged profile id travels with the refusal so
					// the caller retries browser_start with exactly this id and
					// consumes the approved selector.
					ProfileID: profileID,
					Error:     approvalRequiredErrorOutput(),
					Approval:  approvalHintForContext(ctx, *gate.required),
				}
				return approvalRequiredResultForContext(ctx, out, *gate.required)
			} else {
				return toolErrorResult[browserSessionOutput](browserErr("permission_denied", "approval_channel_unavailable", "an internal delegate cannot request new authority"))
			}
		}
		result, cerr := d.startBrowserSession(ctx, sessionID, string(class), profileID)
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		d.browser.mu.Lock()
		openEntry, openLive := d.browser.engines[result.ID]
		d.browser.mu.Unlock()
		if openLive {
			return nil, browserRecordOutputWithPages(result, openEntry, true), nil
		}
		return nil, browserRecordOutput(result, true), nil
	})
}

func (d *Daemon) registerBrowserNavigate(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "browser_navigate",
		Meta: d.approvalEntryMeta(class),
		Description: "Navigate the managed background browser to an http(s) URL or internal about:blank (file/data/external schemes are refused; caller data: navigation is rejected) " +
			"and return the Result envelope with a fresh gated observation of the committed page. Each navigation consumes its own browse grant (a once grant covers exactly this call); " +
			"redirects, popups and any other document transition are denied at the CDP pipe before the request continues; on an unsafe transition all page content is withheld and the session fails closed. " +
			"Navigating invalidates every live observation and ref of the page. Page content is reachable ONLY through observations — no raw text or title echo. " +
			"Cookies persist inside this managed profile only.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserNavigateInput) (*mcp.CallToolResult, browserResultOutput, error) {
		id := strings.TrimSpace(in.BrowserSessionID)
		sessionID := strings.TrimSpace(in.SessionID)
		if id == "" {
			return toolErrorResult[browserResultOutput](browserErr("invalid_state", "invalid_params", "browser_session_id is required"))
		}
		if cerr := d.browserMCPSessionOwned(ctx, class, sessionID); cerr != nil {
			return toolErrorResult[browserResultOutput](cerr)
		}
		result, cerr := d.navigateBrowser(ctx, id, sessionID, in.URL)
		if cerr == nil {
			return nil, result, nil
		}
		if cerr.Reason != "site_not_granted" || class == CallerAgentInternal {
			return toolErrorResult[browserResultOutput](cerr)
		}
		gate, gerr := d.browserApprovalSiteGate(id, sessionID, class, in.URL)
		if gerr != nil {
			return toolErrorResult[browserResultOutput](gerr)
		}
		if gate.required != nil {
			if class == CallerLocalMCP {
				if werr := d.waitForLocalBrowserApproval(ctx, class, *gate.required); werr != nil {
					return toolErrorResult[browserResultOutput](werr)
				}
			} else if class != CallerAgentInternal {
				out := browserResultOutput{V: 1, BrowserSessionID: id, State: "waiting_for_approval", Actions: []browserActionResult{},
					Error:    &browserOperationError{Category: "approval_required", Reason: "policy_ask", Dispatch: "none", Retry: "approval_then_replan"},
					Approval: approvalHintForContext(ctx, *gate.required)}
				return approvalRequiredResultForContext(ctx, out, *gate.required)
			} else {
				return toolErrorResult[browserResultOutput](browserErr("permission_denied", "approval_channel_unavailable", "an internal delegate cannot request new authority"))
			}
		}
		result, cerr = d.navigateBrowser(ctx, id, sessionID, in.URL)
		if cerr != nil {
			return toolErrorResult[browserResultOutput](cerr)
		}
		return nil, result, nil
	})
}

func (d *Daemon) registerBrowserObserve(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "browser_observe",
		Description: "Collect one bounded typed observation of a page: opaque observation-bound target refs with roles/names/state, frame scopes (ungranted frames are opaque with no descendants), " +
			"a bounded visible-text excerpt and the open dialog. One live observation per page: a new observe replaces it, and admitting a browser_act consumes the cited one. " +
			"Refs bind the exact node identity and page generations — never rematched by selector or text. No raw HTML, input values, password values, cookies or storage are returned. " +
			"Scope: page (default), container {ref} (a frame ref of the live observation) or query {role?, text?} (literal substring).",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserObserveInput) (*mcp.CallToolResult, observationOutput, error) {
		id := strings.TrimSpace(in.BrowserSessionID)
		if id == "" {
			return toolErrorResult[observationOutput](browserErr("invalid_state", "invalid_params", "browser_session_id is required"))
		}
		if cerr := d.browserMCPSessionOwned(ctx, class, in.SessionID); cerr != nil {
			return toolErrorResult[observationOutput](cerr)
		}
		scope := observationScope{Kind: "page"}
		if in.Scope != nil {
			scope = observationScope{Kind: strings.TrimSpace(in.Scope.Kind), Ref: strings.TrimSpace(in.Scope.Ref), Role: strings.TrimSpace(in.Scope.Role), Text: in.Scope.Text}
		}
		obs, cerr := d.observeBrowser(ctx, id, strings.TrimSpace(in.SessionID), strings.TrimSpace(in.PageID), scope, in.MaxTargets, in.MaxBytes)
		if cerr != nil {
			return toolErrorResult[observationOutput](cerr)
		}
		return nil, *obs, nil
	})
}

func (d *Daemon) registerBrowserAct(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "browser_act",
		Description: "Execute a typed batch (1–16 actions: click, ordinary non-secret fill, select, restricted press Enter/Tab/Escape, dialog accept/dismiss, secure_fill) against the cited observation. " +
			"The whole batch is preflighted before any effect; execution is sequential with per-action identity/generation/grant revalidation and stops on navigation, dialog, popup, origin/document transition, " +
			"auth boundary or deadline. Completed prefixes stay completed; the suffix is skipped; unknown effects are reported and never automatically replayed. " +
			"Admission consumes the cited observation; an ordinary fill never writes password fields (the session routes to auth_required instead). " +
			"secure_fill {credential_id, username_ref, password_ref} writes one locally stored credential into the two cited native fields of the SAME form on the credential's exact https origin: " +
			"it requires both browse authority and a live secret.read grant (local-UI-approved only), never submits the form, at most one per batch, and never exposes the secret in any result. " +
			"No CSS/XPath/coordinates/arbitrary JS.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserActInput) (*mcp.CallToolResult, browserResultOutput, error) {
		in.BrowserSessionID = strings.TrimSpace(in.BrowserSessionID)
		if in.BrowserSessionID == "" {
			return toolErrorResult[browserResultOutput](browserErr("invalid_state", "invalid_params", "browser_session_id is required"))
		}
		if cerr := d.browserMCPSessionOwned(ctx, class, in.SessionID); cerr != nil {
			return toolErrorResult[browserResultOutput](cerr)
		}
		result, cerr := d.actBrowser(ctx, in)
		if cerr != nil {
			return toolErrorResult[browserResultOutput](cerr)
		}
		return nil, result, nil
	})
}

// browserCredentialsInput is the browser_credentials request.
type browserCredentialsInput struct {
	SessionID string `json:"session_id"`
}

// browserCredentialsOutput is the metadata-only credential list: a model may
// see credential id/label/exact origin/revision ONLY — never secret material
// (design §7: metadata operations never return secrets; local entry only).
type browserCredentialsOutput struct {
	V           int                  `json:"v"`
	Credentials []credentialMetadata `json:"credentials"`
}

// registerBrowserCredentials installs the read-only credential metadata tool.
// Credentials themselves are created/updated/deleted ONLY through the
// signature-verified local_ui Host IPC surface (credential.create/update/
// delete) with an explicit human gesture — never through MCP.
func (d *Daemon) registerBrowserCredentials(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "browser_credentials",
		Description: "List the locally stored website credentials as METADATA ONLY: credential_id, label, exact https origin, revision and lifecycle. " +
			"Secret values never appear here or anywhere else in the API. Credentials are entered/updated/deleted exclusively through the local CodeBridge UI; " +
			"a secure_fill additionally requires a live secret.read grant for the credential, which only a local human approval can create.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserCredentialsInput) (*mcp.CallToolResult, browserCredentialsOutput, error) {
		out, cerr := d.browserCredentialsForCallerCtx(ctx, class, in.SessionID)
		if cerr != nil {
			return toolErrorResult[browserCredentialsOutput](cerr)
		}
		return nil, out, nil
	})
}

// browserCredentialsForCaller lists credential metadata for a caller that
// already owns an open Session of its own class. It never creates a Session
// and never accepts another caller's open Session id.
func (d *Daemon) browserCredentialsForCaller(class CallerClass, sessionID string) (browserCredentialsOutput, *browserError) {
	return d.browserCredentialsForCallerCtx(context.Background(), class, sessionID)
}

func (d *Daemon) browserCredentialsForCallerCtx(ctx context.Context, class CallerClass, sessionID string) (browserCredentialsOutput, *browserError) {
	if d.cfg.Store == nil || credentialStore(d.cfg.Store) == nil || browserBrokerStore(d.cfg.Store) == nil {
		return browserCredentialsOutput{}, browserErr("unavailable", "credential_store_unwired", "the durable credential store is not wired")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return browserCredentialsOutput{}, browserErr("invalid_state", "invalid_params", "session_id is required")
	}
	if _, err := d.ownedPrincipalSessionCtx(ctx, class, sessionID, true); err != nil {
		return browserCredentialsOutput{}, browserErr("permission_denied", "session_not_owned", "browser_credentials requires an existing session owned by this caller")
	}
	list, cerr := d.credentialList(true)
	if cerr != nil {
		return browserCredentialsOutput{}, cerr
	}
	return browserCredentialsOutput{V: 1, Credentials: list}, nil
}

func (d *Daemon) registerBrowserAuthRequired(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name:        "browser_auth_required",
		Description: "Declare that the page needs local human login (reason must be caller_declared). The browser session moves to auth_required: observe/act/navigate are refused until local login resolves it, while browser_status and browser_stop stay available. Returns safe status with a journal cursor, never page content.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserAuthRequiredInput) (*mcp.CallToolResult, browserSessionOutput, error) {
		if strings.TrimSpace(in.Reason) != "caller_declared" {
			return toolErrorResult[browserSessionOutput](browserErr("invalid_state", "invalid_params", "reason must be caller_declared"))
		}
		if cerr := d.browserMCPSessionOwned(ctx, class, in.SessionID); cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		out, cerr := d.browserAuthRequiredCaller(ctx, strings.TrimSpace(in.BrowserSessionID), strings.TrimSpace(in.SessionID), strings.TrimSpace(in.PageID))
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		return nil, out, nil
	})
}

func (d *Daemon) registerBrowserStatus(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name:        "browser_status",
		Description: "Read the durable background browser session record and whether its engine is live. The caller's session must own the browser session.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserStatusInput) (*mcp.CallToolResult, browserSessionOutput, error) {
		if cerr := d.browserMCPSessionOwned(ctx, class, in.SessionID); cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		record, live, cerr := d.statusBrowser(strings.TrimSpace(in.BrowserSessionID), strings.TrimSpace(in.SessionID))
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		d.browser.mu.Lock()
		openEntry, openLive := d.browser.engines[strings.TrimSpace(in.BrowserSessionID)]
		d.browser.mu.Unlock()
		if openLive {
			return nil, browserRecordOutputWithPages(record, openEntry, live), nil
		}
		return nil, browserRecordOutput(record, live), nil
	})
}

func (d *Daemon) registerBrowserStop(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name:        "browser_stop",
		Description: "Stop the managed background browser engine and close the durable session (terminal; sessions are never resurrected). The caller's session must own the browser session; an ephemeral profile is deleted, a named profile stays.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserStopInput) (*mcp.CallToolResult, browserSessionOutput, error) {
		if cerr := d.browserMCPSessionOwned(ctx, class, in.SessionID); cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		record, cerr := d.stopBrowser(ctx, strings.TrimSpace(in.BrowserSessionID), strings.TrimSpace(in.SessionID))
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		return nil, browserRecordOutput(record, false), nil
	})
}
