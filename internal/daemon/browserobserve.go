package daemon

// Phase 1.6 Slice 3 — broker observation contract (design §4).
//
// browser_observe collects a bounded, typed view of the page: opaque
// observation-bound refs, frame scopes (ungranted/opaque frames expose no
// descendants), a bounded visible-text excerpt and the open dialog state.
// No raw DOM/HTML, input values, password values, cookies/storage or CDP ids
// ever reach a caller.
//
// Refs are minted by the broker and bind: principal (owning caller session),
// browser session, page, engine/document/context generations and the exact
// node identity (engineNodeRef). A ref is only ever resolved against the one
// live observation that minted it — never rematched by selector or text
// similarity. One live observation per page; a new observation replaces the
// previous; admission of browser_act consumes the cited observation; an
// admitted act or navigate invalidates every live observation of the page.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Slice 3 tunable defaults (design §4, §12): callers may lower max_targets
// (≥1) and max_bytes (≥1024) but never exceed these daemon maxima.
const (
	browserObservationMaxTargets = 80
	browserObservationMaxBytes   = 16 * 1024
	browserObservationMinBytes   = 1024
	browserExcerptLimit          = 4096
	browserNameLimit             = 160
	browserContextLimit          = 256
	browserQueryLimit            = 256
	browserTitleLimit            = 256
	browserDialogRefLimit        = 256
	browserObservationIdleTTL    = 120 * time.Second
)

// observationScope is the observe scope union (closed).
type observationScope struct {
	Kind string // page | container | query
	Ref  string // container: frame ref from the live observation
	Role string // query: exact role
	Text string // query: literal substring (no regex)
}

// obsFrameBinding binds a minted frame ref to its live engine surface.
type obsFrameBinding struct {
	frameSession string
	targetID     string
	docEpoch     int64
	ctxGen       int64
}

// obsNodeBinding binds a minted target ref to its exact engine node identity.
type obsNodeBinding struct {
	engineRef    engineNodeRef
	frameSession string
	frameRef     string
	frameDoc     int64
	frameCtx     int64
	allowed      map[string]bool
	options      map[string]engineNodeRef // option ref -> exact option identity
}

// obsDialogBinding binds the minted dialog ref.
type obsDialogBinding struct {
	kind string
}

// liveBrowserObservation is the one live observation of a page.
type liveBrowserObservation struct {
	id               string
	browserSessionID string
	pageID           string
	sessionID        string // owning caller session: the principal binding
	engineEpoch      int64
	documentEpoch    int64
	contextGen       int64
	transitions      int64
	capturedAt       time.Time
	consumed         bool
	data             *observationOutput
	nodes            map[string]obsNodeBinding
	frames           map[string]obsFrameBinding
	dialog           *obsDialogBinding
	bytes            int
}

// observationOutput is the caller-facing Observation (design §4).
type observationOutput struct {
	V                int               `json:"v"`
	ObservationID    string            `json:"observation_id"`
	BrowserSessionID string            `json:"browser_session_id"`
	PageID           string            `json:"page_id"`
	EngineEpoch      int64             `json:"engine_epoch"`
	DocumentEpoch    int64             `json:"document_epoch"`
	CapturedAtMS     int64             `json:"captured_at_ms"`
	Origin           string            `json:"origin"`
	Site             string            `json:"site"`
	URLDisplay       string            `json:"url_display"`
	Title            string            `json:"title"`
	Scopes           []obsScopeOutput  `json:"scopes"`
	Targets          []obsTargetOutput `json:"targets"`
	TextExcerpt      string            `json:"text_excerpt"`
	Dialog           *obsDialogOutput  `json:"dialog,omitempty"`
	Truncated        bool              `json:"truncated"`
	Omissions        []string          `json:"omissions"`
}

type obsScopeOutput struct {
	FrameRef    string `json:"frame_ref"`
	Origin      string `json:"origin,omitempty"`
	BlockedSite string `json:"blocked_site,omitempty"`
}

type obsTargetOutput struct {
	Ref            string            `json:"ref"`
	FrameRef       string            `json:"frame_ref"`
	Role           string            `json:"role"`
	Name           string            `json:"name"`
	Context        string            `json:"context"`
	Enabled        bool              `json:"enabled"`
	Visible        bool              `json:"visible"`
	Editable       bool              `json:"editable"`
	Checked        *bool             `json:"checked,omitempty"`
	Selected       *bool             `json:"selected,omitempty"`
	InputKind      string            `json:"input_kind,omitempty"`
	AllowedActions []string          `json:"allowed_actions"`
	Options        []obsOptionOutput `json:"options,omitempty"`
}

type obsOptionOutput struct {
	Ref   string `json:"ref"`
	Label string `json:"label"`
}

type obsDialogOutput struct {
	Ref     string `json:"ref"`
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// newBrowserOpaqueID mints an opaque public id with the given prefix and 128
// random bits (design §8: random 128-bit handles; the id is never authority
// by itself, only a lookup key into daemon-owned bindings).
func newBrowserOpaqueID(prefix string) (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf[:]), nil
}

// allowedActionsFor derives the closed action set of a target from its
// probed state (§5: typed actions only). Cross-origin frame nodes cannot be
// click/press targets: their page coordinates cannot be derived exactly.
func allowedActionsFor(st engineNodeState, ref engineNodeRef) map[string]bool {
	allowed := map[string]bool{}
	clickableRoles := map[string]bool{
		"button": true, "link": true, "checkbox": true, "radio": true,
		"switch": true, "tab": true,
	}
	// Popup triggers and their observed custom options reuse exact-node click.
	// Native options remain addressable only through select + option_refs.
	clickable := ref.Tag != "option" && (clickableRoles[st.Role] || st.Role == "combobox" || st.Role == "option")
	if st.Enabled && st.Visible && clickable && !st.CrossOriginFrame {
		allowed["click"] = true
	}
	if st.Editable && st.Enabled && st.Visible {
		allowed["fill"] = true
	}
	if st.Role == "select" && st.Enabled && st.Visible {
		allowed["select"] = true
	}
	if (st.Editable || st.Role == "select" || clickableRoles[st.Role]) && st.Enabled && st.Visible && !st.CrossOriginFrame {
		allowed["press"] = true
	}
	return allowed
}

// observeBrowser is browser_observe: ownership + state + gate admission ->
// grant admission for the page's site -> generation-checked capture ->
// bounded observation replacing the live one.
func (d *Daemon) observeBrowser(ctx context.Context, browserSessionID, sessionID, pageID string, scope observationScope, maxTargets, maxBytes int) (*observationOutput, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return nil, cerr
	}
	if maxTargets <= 0 || maxTargets > browserObservationMaxTargets {
		maxTargets = browserObservationMaxTargets
	}
	// A caller may LOWER the byte budget (never below the minimum); an
	// absent or oversized value takes the daemon default. Zero is absent,
	// not a request for the minimum.
	if maxBytes <= 0 || maxBytes > browserObservationMaxBytes {
		maxBytes = browserObservationMaxBytes
	}
	if cerr := validateObservationScope(scope); cerr != nil {
		return nil, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live {
		return nil, browserErr("invalid_state", "unknown_session", "browser session is not active; start it with browser_start")
	}
	if sessionID == "" || open.sessionID != sessionID {
		return nil, browserErr("permission_denied", "session_not_owned", "browser session is owned by another session")
	}
	if open.pageID != pageID {
		return nil, browserErr("invalid_state", "unknown_page", "page is not part of this browser session")
	}
	// Operation lane (design §6): no two interaction operations admit or
	// mutate this page concurrently.
	if cerr := d.browserLane(browserSessionID, open); cerr != nil {
		return nil, cerr
	}
	defer open.opMu.Unlock()
	if record, gerr := store.GetBrowserSession(browserSessionID); gerr == nil && (record.State == "auth_required" || record.State == "login" || record.State == "starting") {
		return nil, browserErr("invalid_state", record.State, "browser session is not available to callers; browser_status and browser_stop remain available")
	}
	if !open.gate.allowOutput() {
		return nil, browserErr("permission_denied", open.gate.withheldReason(), "page content is withheld by the output gate")
	}
	// A container scope cites a frame ref of the CURRENT live observation;
	// a missing/stale scope ref is stale_ref, never whole-page fallback (§4).
	collectFrames, cerr := d.resolveObservationScope(open, scope)
	if cerr != nil {
		return nil, cerr
	}
	// Browse authority: observe is an admitted API call (design §2). A once
	// grant is consumed atomically; a reservation extends it over this
	// capture only.
	if open.admittedSite != "" {
		admission := d.admitBrowserGrant(open.sessionID, open.profileID, open.admittedSite, open.ephemeral, true)
		if admission.err != nil {
			return nil, admission.err
		}
		if !admission.granted {
			return nil, browserErr("approval_required", "site_not_granted",
				fmt.Sprintf("no live browser.browse grant covers %s on this profile; request the approval for that site and retry", open.admittedSite))
		}
		if admission.consumed != nil && admission.consumed.Scope == "once" {
			d.setBrowserReservation(browserSessionID, admission.consumed.ID, open.admittedSite,
				time.Now().Add(browserCaptureTimeout))
			defer d.clearBrowserReservation(browserSessionID)
		}
	}
	obs, cerr := d.captureObservation(ctx, open, browserSessionID, scope, collectFrames, maxTargets, maxBytes)
	if cerr != nil {
		return nil, cerr
	}
	// One live observation per page: the new capture replaces the old.
	d.browser.mu.Lock()
	open.observation = obs
	d.browser.mu.Unlock()
	return obs.data, nil
}

// validateObservationScope checks the closed scope union.
func validateObservationScope(scope observationScope) *browserError {
	switch scope.Kind {
	case "page":
		return nil
	case "container":
		if strings.TrimSpace(scope.Ref) == "" {
			return browserErr("invalid_state", "invalid_params", "container scope requires a frame ref")
		}
		return nil
	case "query":
		if len(scope.Text) > browserQueryLimit {
			return browserErr("invalid_state", "invalid_params", "query text exceeds the 256-byte limit")
		}
		if strings.TrimSpace(scope.Role) == "" && strings.TrimSpace(scope.Text) == "" {
			return browserErr("invalid_state", "invalid_params", "query scope requires role or text")
		}
		return nil
	default:
		return browserErr("invalid_state", "invalid_params", "scope kind must be page, container or query")
	}
}

// resolveObservationScope decides which frames the capture visits. A
// container scope must cite a frame of the live observation whose frame is
func (d *Daemon) resolveObservationScope(open *browserSessionOpen, scope observationScope) ([]engineFrame, *browserError) {
	frames := open.engine.Frames(open.session)
	switch scope.Kind {
	case "container":
		d.browser.mu.Lock()
		prev := open.observation
		d.browser.mu.Unlock()
		if prev == nil || prev.consumed {
			return nil, browserErr("invalid_state", "stale_ref", "no live observation backs this container ref; observe the page first")
		}
		bind, ok := prev.frames[scope.Ref]
		if !ok {
			return nil, browserErr("invalid_state", "stale_ref", "container ref is not part of the live observation")
		}
		for _, f := range frames {
			if f.SessionID == bind.frameSession {
				return []engineFrame{f}, nil
			}
		}
		return nil, browserErr("invalid_state", "stale_ref", "container frame is no longer attached")
	default:
		return frames, nil
	}
}

// browserCaptureTimeout bounds one observation capture (design §12: capture
// separately capped at 5 s).
const browserCaptureTimeout = 5 * time.Second

// captureObservation performs the generation-checked capture: generations
// are read before and after, and a mixed snapshot is retried once then
// refused (§6).
func (d *Daemon) captureObservation(ctx context.Context, open *browserSessionOpen, browserSessionID string, scope observationScope, frames []engineFrame, maxTargets, maxBytes int) (*liveBrowserObservation, *browserError) {
	captureCtx, cancel := context.WithTimeout(ctx, browserCaptureTimeout)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		before := open.engine.Generations(open.session)
		obs, cerr := d.collectObservation(captureCtx, open, browserSessionID, scope, frames, maxTargets, maxBytes)
		if cerr != nil {
			return nil, cerr
		}
		after := open.engine.Generations(open.session)
		if before.Launch == after.Launch && before.Document == after.Document &&
			before.Context == after.Context && before.Transitions == after.Transitions {
			obs.engineEpoch, obs.documentEpoch, obs.contextGen, obs.transitions = after.Launch, after.Document, after.Context, after.Transitions
			// Known-secret exact-string filtering (design §7): every
			// page-derived string of a captured observation is redacted
			// before it may reach a caller. This is the single chokepoint
			// every observation (browser_observe AND an act Result's fresh
			// capture) passes through, so a value a secure_fill just wrote
			// can never be reflected back through title/text/name/excerpt.
			d.redactObservation(obs.data)
			return obs, nil
		}
		// Mixed snapshot: the page changed under the capture. One retry,
		// then fail closed with capture_failed.
	}
	return nil, browserErr("unavailable", "capture_failed", "the page changed during capture; observe again")
}

// collectObservation gathers the frame scopes, probed targets, excerpt,
// title and dialog state into a fresh live observation.
func (d *Daemon) collectObservation(ctx context.Context, open *browserSessionOpen, browserSessionID string, scope observationScope, frames []engineFrame, maxTargets, maxBytes int) (*liveBrowserObservation, *browserError) {
	obs := &liveBrowserObservation{
		id:               "",
		browserSessionID: browserSessionID,
		pageID:           open.pageID,
		sessionID:        open.sessionID,
		capturedAt:       time.Now(),
		nodes:            map[string]obsNodeBinding{},
		frames:           map[string]obsFrameBinding{},
	}
	gens := open.engine.Generations(open.session)
	out := &observationOutput{
		V:                1,
		BrowserSessionID: browserSessionID,
		PageID:           open.pageID,
		EngineEpoch:      gens.Launch,
		DocumentEpoch:    gens.Document,
		Origin:           open.admittedSite,
		Site:             open.admittedSite,
		URLDisplay:       open.admittedSite,
		Truncated:        false,
		Omissions:        []string{},
	}
	obs.data = out

	// Frame scopes: the page frame plus granted iframe targets. Ungranted or
	// opaque frames expose blocked_site and NO descendants (§4).
	budget := &observationBudget{maxTargets: maxTargets, maxBytes: maxBytes}
	for _, frame := range frames {
		frameSite, siteErr := canonicalBrowserSite(frame.URL)
		if siteErr != nil {
			frameSite = ""
		}
		frameRef := ""
		if frame.Kind == "page" {
			frameSite = open.admittedSite
		}
		granted := frame.Kind == "page" || (frameSite != "" && d.browserGrantLive(open.sessionID, open.profileID, frameSite, open.ephemeral))
		if !granted {
			blocked := frameSite
			if blocked == "" {
				blocked = "opaque"
			}
			out.Scopes = append(out.Scopes, obsScopeOutput{BlockedSite: blocked})
			continue
		}
		frameRef, rerr := newBrowserOpaqueID("bwf_")
		if rerr != nil {
			return nil, browserErr("unavailable", "internal", rerr.Error())
		}
		docEpoch, ctxGen := open.engine.FrameGenerations(frame.SessionID)
		obs.frames[frameRef] = obsFrameBinding{
			frameSession: frame.SessionID,
			targetID:     frame.TargetID,
			docEpoch:     docEpoch,
			ctxGen:       ctxGen,
		}
		out.Scopes = append(out.Scopes, obsScopeOutput{FrameRef: frameRef, Origin: frameSite})
		d.collectFrameTargets(ctx, open, obs, out, frame, frameRef, budget, scope)
		if budget.targetsFull() {
			out.Omissions = appendUnique(out.Omissions, "target_limit")
			out.Truncated = true
			break
		}
	}
	// Denied-Document merge: a denied subframe commits chrome-error:// and
	// never becomes a separate target; the engine's site-gate denials are
	// the exact blocked-scope evidence (§4: no descendants, ever).
	for _, site := range open.engine.DeniedSites(open.session) {
		if site == open.admittedSite {
			continue
		}
		out.Scopes = append(out.Scopes, obsScopeOutput{BlockedSite: site})
	}
	// Frame-tree merge: subframes that never became separate targets but
	// whose committed URL is readable. Granted cross-origin same-process
	// frames cannot be isolated from the main frame's DOM: omitted, never
	// guessed (§4).
	treeCtx, treeCancel := context.WithTimeout(ctx, time.Second)
	entries, terr := open.engine.FrameTree(treeCtx, open.session)
	treeCancel()
	if terr == nil {
		for _, entry := range entries {
			if entry.ParentID == "" {
				continue // the main frame
			}
			subSite, serr := canonicalBrowserSite(entry.URL)
			if serr != nil || subSite == "" || subSite == open.admittedSite {
				continue // same-origin subframe: covered by the main scope
			}
			if d.browserGrantLive(open.sessionID, open.profileID, subSite, open.ephemeral) {
				out.Scopes = append(out.Scopes, obsScopeOutput{Origin: subSite})
				out.Omissions = appendUnique(out.Omissions, "unsupported_frame")
			}
		}
	}
	// Excerpt (main frame only), title and dialog state.
	out.TextExcerpt = d.captureTextExcerpt(ctx, open)
	out.Title = d.captureTitle(ctx, open)
	out.CapturedAtMS = obs.capturedAt.UnixMilli()
	if kind, message, open_ := open.engine.DialogState(open.session); open_ {
		dialogRef, rerr := newBrowserOpaqueID("bwd_")
		if rerr != nil {
			return nil, browserErr("unavailable", "internal", rerr.Error())
		}
		obs.dialog = &obsDialogBinding{kind: kind}
		out.Dialog = &obsDialogOutput{
			Ref:     dialogRef,
			Kind:    kind,
			Message: truncateUTF8(message, browserDialogRefLimit),
		}
	}
	obsID, rerr := newBrowserOpaqueID("bwo_")
	if rerr != nil {
		return nil, browserErr("unavailable", "internal", rerr.Error())
	}
	obs.id = obsID
	out.ObservationID = obsID
	if budget.bytesOver() {
		out.Omissions = appendUnique(out.Omissions, "size_limit")
		out.Truncated = true
	}
	obs.bytes = budget.used
	return obs, nil
}

// collectFrameTargets probes the frame's candidates and appends bounded
// target entries with minted refs.
func (d *Daemon) collectFrameTargets(ctx context.Context, open *browserSessionOpen, obs *liveBrowserObservation, out *observationOutput, frame engineFrame, frameRef string, budget *observationBudget, scope observationScope) {
	candidates, err := open.engine.CollectFrame(ctx, frame.SessionID, engineMaxWalkCandidates)
	if err != nil {
		// An unreadable granted frame is an omission, never silent.
		out.Omissions = appendUnique(out.Omissions, "frame_unreadable")
		return
	}
	docEpoch, ctxGen := open.engine.FrameGenerations(frame.SessionID)
	for _, cand := range candidates {
		if budget.targetsFull() {
			return
		}
		// First probe binds the identity (name is discovered here); a second
		// mismatched state is simply recorded.
		ref := cand.Ref
		ref.Name = "" // collection mode: the probe computes the name
		st, perr := open.engine.ProbeNode(ctx, frame.SessionID, ref)
		if perr != nil {
			continue // node vanished mid-capture; generation check rejects mixed snapshots
		}
		name := truncateUTF8(st.Name, browserNameLimit)
		if name == "" {
			continue // nameless elements are not addressable
		}
		fullRef := ref
		fullRef.Name = st.Name // untruncated identity for exact revalidation
		if !scopeMatches(scope, st.Role, name, st.Context) {
			continue
		}
		targetRef, rerr := newBrowserOpaqueID("bwt_")
		if rerr != nil {
			return
		}
		allowed := allowedActionsFor(st, cand.Ref)
		entry := obsTargetOutput{
			Ref:            targetRef,
			FrameRef:       frameRef,
			Role:           st.Role,
			Name:           name,
			Context:        truncateUTF8(st.Context, browserContextLimit),
			Enabled:        st.Enabled,
			Visible:        st.Visible,
			Editable:       st.Editable,
			InputKind:      st.Kind,
			AllowedActions: sortedActionKinds(allowed),
		}
		if st.Role == "checkbox" || st.Role == "radio" || st.Role == "switch" {
			checked := st.Checked
			entry.Checked = &checked
		}
		if st.Role == "option" {
			selected := st.Selected
			entry.Selected = &selected
		}
		binding := obsNodeBinding{
			engineRef:    fullRef,
			frameSession: frame.SessionID,
			frameRef:     frameRef,
			frameDoc:     docEpoch,
			frameCtx:     ctxGen,
			allowed:      allowed,
			options:      map[string]engineNodeRef{},
		}
		// Options of a native select are addressable only through their
		// select's ref set (§4: options belong to an observed native select).
		if st.Role == "select" && len(cand.Options) > 0 {
			for _, opt := range cand.Options {
				if len(entry.Options) >= engineMaxSelectOptions {
					break
				}
				optRef, oerr := newBrowserOpaqueID("bwt_")
				if oerr != nil {
					break
				}
				label := truncateUTF8(opt.Name, browserNameLimit)
				entry.Options = append(entry.Options, obsOptionOutput{Ref: optRef, Label: label})
				binding.options[optRef] = engineNodeRef{BackendNodeID: opt.BackendNodeID, Tag: "option", Role: opt.Role, Type: opt.Type, Name: opt.Name}
			}
		}
		if !budget.add(entry) {
			return
		}
		obs.nodes[targetRef] = binding
		out.Targets = append(out.Targets, entry)
	}
}

// scopeMatches applies the query filter: exact role, literal substring on
// name+context (no regex).
func scopeMatches(scope observationScope, role, name, context string) bool {
	if scope.Kind != "query" {
		return true
	}
	if scope.Role != "" && scope.Role != role {
		return false
	}
	if scope.Text != "" && !strings.Contains(name+" "+context, scope.Text) {
		return false
	}
	return true
}

// captureTextExcerpt reads the bounded visible text of the main frame via
// the fixed broker constant (design §4: bounded visible-text excerpt).
func (d *Daemon) captureTextExcerpt(ctx context.Context, open *browserSessionOpen) string {
	text, err := open.engine.Evaluate(ctx, open.session,
		fmt.Sprintf("document.body ? document.body.innerText.slice(0, %d) : ''", browserExcerptLimit))
	if err != nil {
		return ""
	}
	return truncateUTF8(strings.Trim(text, `"`), browserExcerptLimit)
}

// captureTitle reads the page title (output gate already admitted it).
func (d *Daemon) captureTitle(ctx context.Context, open *browserSessionOpen) string {
	title, err := open.engine.Title(ctx, open.session)
	if err != nil {
		return ""
	}
	return truncateUTF8(strings.Trim(title, `"`), browserTitleLimit)
}

// observationBudget enforces the target count and serialized size bounds;
// whole trailing entries are dropped to honor the byte total (§4).
type observationBudget struct {
	maxTargets int
	maxBytes   int
	targets    int
	used       int
}

func (b *observationBudget) targetsFull() bool { return b.targets >= b.maxTargets }

func (b *observationBudget) bytesOver() bool { return b.used > b.maxBytes }

// add accounts one target entry (approximate serialized size: fixed header
// plus the bounded strings and option labels). It refuses the entry when
// either bound would be exceeded.
func (b *observationBudget) add(entry obsTargetOutput) bool {
	if b.targets >= b.maxTargets {
		return false
	}
	size := 128 + len(entry.Name) + len(entry.Context) + 24*len(entry.Options)
	for _, opt := range entry.Options {
		size += len(opt.Label)
	}
	if b.used+size > b.maxBytes {
		return false
	}
	b.targets++
	b.used += size
	return true
}

// appendUnique appends s when absent.
func appendUnique(list []string, s string) []string {
	for _, existing := range list {
		if existing == s {
			return list
		}
	}
	return append(list, s)
}

// sortedActionKinds renders the closed allowed-action set in a stable order.
func sortedActionKinds(allowed map[string]bool) []string {
	order := []string{"click", "fill", "select", "press"}
	out := make([]string, 0, len(allowed))
	for _, k := range order {
		if allowed[k] {
			out = append(out, k)
		}
	}
	return out
}
