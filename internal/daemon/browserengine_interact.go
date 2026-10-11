package daemon

// Phase 1.6 Slice 3 — engine interaction surface (design §§4–6).
//
// This file implements the typed, identity-guarded engine port the broker's
// observe/act orchestration drives:
//
//   - generation bookkeeping (launch epoch, per-frame document epochs,
//     execution-context generations) and per-page transition counters
//     (navigation / dialog / popup) that give observation freshness and the
//     batch race boundary (§6: generation and identity checks, never age);
//   - DOM collection via DOM.getDocument(pierce) — exact backend-node
//     identity per candidate, never selector rematch — plus the single
//     guarded JS probe that (re)computes name/role/state for both collection
//     and per-action revalidation;
//   - typed actions (click, ordinary non-secret fill, select, restricted
//     press, dialog) that validate node identity immediately before dispatch,
//     use engine-derived coordinates only, and report observed effects.
//
// No caller string ever becomes code: every JS function below is a fixed
// broker constant and all caller data (fill text, option labels, prompt text)
// travels as a JSON data argument. Input values, password values and raw
// HTML are never read or returned.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// transitionCause classifies a page transition for effect reporting (§5).
type transitionCause int

const (
	transitionNavigation transitionCause = iota
	transitionDialog
	transitionPopup
)

// engineGenerations is the freshness evidence for one page (§6).
type engineGenerations struct {
	Launch      int64
	Document    int64 // page frame document epoch
	Context     int64 // page frame execution-context generation
	Transitions int64 // navigation+dialog+popup transitions
	Nav         int64
	Dialog      int64
	Popup       int64
}

// engineFrame is one attached frame surface of a page.
type engineFrame struct {
	TargetID  string
	SessionID string
	URL       string // committed URL as reported by the target info
	Kind      string // "page" | "iframe"
}

// engineDialogState is the recorded modal dialog of a page.
type engineDialogState struct {
	Open    bool
	Kind    string // alert | confirm | prompt | beforeunload
	Message string
}

// engineNodeRef is the engine-internal exact node identity: the CDP
// backendNodeId (stable per node instance; a replaced node gets a new one)
// plus the identity fingerprint (tag/role/type/name) recalculated at every
// use. It is never a caller-facing value: the broker mints opaque refs over
// it and never discloses it.
type engineNodeRef struct {
	BackendNodeID int64  `json:"backend_node_id"`
	Tag           string `json:"tag"`
	Role          string `json:"role"`
	Type          string `json:"type"`
	Name          string `json:"name"`
}

// engineNodeState is the guarded probe result for one node.
type engineNodeState struct {
	Found            bool    `json:"found"`
	Cause            string  `json:"cause,omitempty"`
	Role             string  `json:"role"`
	Kind             string  `json:"kind"`
	Name             string  `json:"name"`
	Context          string  `json:"context"`
	Visible          bool    `json:"visible"`
	Enabled          bool    `json:"enabled"`
	Editable         bool    `json:"editable"`
	InputContent     bool    `json:"input_content"`
	Checked          bool    `json:"checked"`
	Selected         bool    `json:"selected"`
	RectX            float64 `json:"rect_x"`
	RectY            float64 `json:"rect_y"`
	RectW            float64 `json:"rect_w"`
	RectH            float64 `json:"rect_h"`
	PageX            float64 `json:"page_x"`
	PageY            float64 `json:"page_y"`
	CrossOriginFrame bool    `json:"cross_origin_frame"`
	HitOK            bool    `json:"hit_ok"`
}

// engineCandidate is one collected action-target candidate with exact node
// identity. State fields are recomputed live by the probe; candidates carry
// only identity and structure.
type engineCandidate struct {
	Ref      engineNodeRef
	Disabled bool // static attribute hint; the probe is authoritative
	Selected bool
	Options  []engineNodeRef // option children of a native select
}

// engineEffects is the observed effect set of one dispatched action (§5).
type engineEffects struct {
	ValueChanged bool
	Navigated    bool
	DialogOpened bool
	PopupOpened  bool
}

// Slice 3 engine sentinel failures. The broker maps them onto the stable
// error envelope; none of them carry page-derived text.
var (
	// errEngineStaleNode: the backend node no longer exists or its live
	// tag/role/type/name identity disagrees with the cited ref (§6: no stale
	// node rematching, ever).
	errEngineStaleNode = errors.New("browser: node identity mismatch or detached")
	// errEngineUnsupportedSurface: the surface cannot be validated exactly
	// (cross-origin coordinates, canvas/custom controls) and is refused, not
	// guessed (§4, §6).
	errEngineUnsupportedSurface = errors.New("browser: unsupported surface")
	// errEnginePasswordField: an ordinary fill cited a password field; the
	// guard refused BEFORE writing anything (§7 boundary, A06).
	errEnginePasswordField = errors.New("browser: password field refused before write")
	// errEngineIneligible: the node is present and fresh but not actionable
	// for the cited action (disabled/hidden/not editable).
	errEngineIneligible = errors.New("browser: target not actionable")
	// errEngineUnknownEffect: dispatch began but the outcome could not be
	// confirmed (lost acknowledgment, transport/deadline after send). Never
	// reported as "not executed" and never automatically replayed (§6).
	errEngineUnknownEffect = errors.New("browser: dispatch outcome unknown")
	// errEngineDialogClosed: the cited dialog is no longer open.
	errEngineDialogClosed = errors.New("browser: dialog no longer open")
	// errEngineNotAttached: the frame session is gone.
	errEngineNotAttached = errors.New("browser: frame session is not attached")
	// errEngineOriginMismatch: the top document, an ancestor frame or the
	// target frame does not equal the credential's exact origin (design §7:
	// a cross-origin ancestor refuses with dispatch none). Confirmed
	// pre-effect refusal.
	errEngineOriginMismatch = errors.New("browser: frame origin does not equal the credential origin")
	// errEngineFormMismatch: the cited username/password are not real native
	// fields sharing one form owner (design §7). Confirmed pre-effect refusal.
	errEngineFormMismatch = errors.New("browser: username and password are not native fields of one form")
)

// engineBeforeEffect is the broker's dispatch-boundary hook (design §10).
// The engine calls it exactly once, synchronously, after every pre-effect
// guard passed and immediately before the first operation that can produce
// a modeled effect (value change, navigation, dialog, popup, trusted input
// send). A hook error MUST abort the dispatch before any effect and be
// returned verbatim: an unjournaled action must never run (fail-closed).
// A nil hook is legal for direct engine use without journaling.
//
// Dispatch-state contract: a refusal returned BEFORE the hook fired is a
// confirmed pre-effect refusal (dispatch none — never journaled). After
// the hook fired, the method returns only nil (effects resolved), one of
// the confirmed no-effect guard sentinels parsed from a dispatched guard's
// structured result (fill/select), or errEngineUnknownEffect; every other
// post-hook failure is wrapped as errEngineUnknownEffect, never a bare
// refusal, so the broker can always close a persisted started phase with a
// sound terminal phase.
type engineBeforeEffect func() error

// fireBeforeEffect invokes the dispatch-boundary hook when present.
func fireBeforeEffect(f engineBeforeEffect) error {
	if f == nil {
		return nil
	}
	return f()
}

const (
	// browserDialogMessageLimit bounds the recorded page-supplied dialog
	// message (engine-internal; only a granted observation exposes a further
	// truncated slice of it).
	browserDialogMessageLimit = 512
	// engineEffectSettle bounds how long an action waits for transition
	// events (navigation/dialog/popup) attributable to its dispatch before
	// reporting no_observable_change.
	engineEffectSettle = 300 * time.Millisecond
	// engineMaxWalkCandidates is the hard ceiling of candidates the DOM walk
	// will ever consider in one frame.
	engineMaxWalkCandidates = 320
	// engineMaxSelectOptions bounds option children collected per select.
	engineMaxSelectOptions = 64
)

// bumpTransition records one transition cause on the root page session and
// wakes effect waiters. Called from the control loop only.
func (b *cdpBrowser) bumpTransition(pageSession string, cause transitionCause) {
	b.mu.Lock()
	b.transitions[pageSession]++
	switch cause {
	case transitionNavigation:
		b.navCount[pageSession]++
	case transitionDialog:
		b.dialogCount[pageSession]++
	case transitionPopup:
		b.popupCount[pageSession]++
	}
	if b.cond != nil {
		b.cond.Broadcast()
	}
	b.mu.Unlock()
}

// Generations returns the freshness evidence for the page session.
func (b *cdpBrowser) Generations(pageSession string) engineGenerations {
	b.mu.Lock()
	defer b.mu.Unlock()
	return engineGenerations{
		Launch:      b.launchEpoch,
		Document:    b.docEpoch[pageSession],
		Context:     b.ctxGen[pageSession],
		Transitions: b.transitions[pageSession],
		Nav:         b.navCount[pageSession],
		Dialog:      b.dialogCount[pageSession],
		Popup:       b.popupCount[pageSession],
	}
}

// FrameGenerations returns the document/context generations of one frame
// session (same as the page's for the main frame).
func (b *cdpBrowser) FrameGenerations(frameSession string) (doc, ctx int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.docEpoch[frameSession], b.ctxGen[frameSession]
}

// Frames lists the attached frame surfaces rooted at the page session.
// Workers, quarantined targets and detached sessions are never frames.
func (b *cdpBrowser) Frames(pageSession string) []engineFrame {
	// Snapshot the table first: rootPageSession takes the same mutex, so it
	// must run OUTSIDE the locked section (the table mutex is not
	// reentrant).
	type frameSnapshot struct {
		targetID  string
		sessionID string
		url       string
		kind      string
	}
	var snap []frameSnapshot
	b.targets.mu.Lock()
	for _, st := range b.targets.byID {
		if st.sessionID == "" || st.quarantine || !st.resumed {
			continue
		}
		if st.kind != cdpTargetPage && st.kind != cdpTargetIFrame {
			continue
		}
		kind := "iframe"
		if st.kind == cdpTargetPage {
			kind = "page"
		}
		snap = append(snap, frameSnapshot{targetID: st.targetID, sessionID: st.sessionID, url: st.url, kind: kind})
	}
	b.targets.mu.Unlock()
	var frames []engineFrame
	for _, s := range snap {
		if b.targets.rootPageSession(s.sessionID) != pageSession && s.sessionID != pageSession {
			continue
		}
		frames = append(frames, engineFrame{
			TargetID:  s.targetID,
			SessionID: s.sessionID,
			URL:       s.url,
			Kind:      s.kind,
		})
	}
	return frames
}

// engineFrameTreeEntry is one frame of the page's frame tree.
type engineFrameTreeEntry struct {
	FrameID  string
	ParentID string
	URL      string
}

// cdpFrameTreeNode is the parsed Page.getFrameTree node shape.
type cdpFrameTreeNode struct {
	Frame struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"frame"`
	ChildFrames []*cdpFrameTreeNode `json:"childFrames"`
}

// FrameTree reads the page's frame tree via Page.getFrameTree: every
// subframe participates, including same-process and denied ones that never
// become separate targets (design §4: ungranted frames expose no
// descendants, and their scopes must still be visible as blocked).
func (b *cdpBrowser) FrameTree(ctx context.Context, pageSession string) ([]engineFrameTreeEntry, error) {
	if err := b.checkFailed(); err != nil {
		return nil, err
	}
	raw, err := b.sendSession(ctx, pageSession, "Page.getFrameTree", nil)
	if err != nil {
		return nil, fmt.Errorf("browser: Page.getFrameTree: %w", err)
	}
	var tree struct {
		FrameTree *cdpFrameTreeNode `json:"frameTree"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil || tree.FrameTree == nil {
		return nil, fmt.Errorf("browser: Page.getFrameTree: bad response")
	}
	var out []engineFrameTreeEntry
	var walk func(n *cdpFrameTreeNode, parent string)
	walk = func(n *cdpFrameTreeNode, parent string) {
		if n == nil {
			return
		}
		out = append(out, engineFrameTreeEntry{FrameID: n.Frame.ID, ParentID: parent, URL: n.Frame.URL})
		for _, child := range n.ChildFrames {
			walk(child, n.Frame.ID)
		}
	}
	walk(tree.FrameTree, "")
	return out, nil
}

// DialogState reports the open modal dialog of the page, if any.
func (b *cdpBrowser) DialogState(pageSession string) (kind, message string, open bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.dialogs[pageSession]
	return st.Kind, st.Message, st.Open
}

// HTTPAuthSeen reports whether an HTTP auth challenge was cancelled on the
// page (an auth_required reason, design §9).
func (b *cdpBrowser) HTTPAuthSeen(pageSession string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.httpAuth[pageSession]
}

// DeniedSites returns the canonical sites whose Document requests were
// failed by the site gate on this page (exact evidence for blocked-frame
// scopes: a denied iframe commits chrome-error:// and carries no URL of its
// own in the frame tree).
func (b *cdpBrowser) DeniedSites(pageSession string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	sites := make([]string, 0, len(b.deniedSites[pageSession]))
	for site := range b.deniedSites[pageSession] {
		sites = append(sites, site)
	}
	return sites
}

// --- DOM collection ---

// cdpDOMNode is the parsed DOM.Node shape the walk needs (a subset).
type cdpDOMNode struct {
	NodeID          int64         `json:"nodeId"`
	BackendNodeID   int64         `json:"backendNodeId"`
	FrameID         string        `json:"frameId"`
	NodeType        int           `json:"nodeType"`
	NodeName        string        `json:"nodeName"`
	NodeValue       string        `json:"nodeValue"`
	Attributes      []string      `json:"attributes"`
	Children        []*cdpDOMNode `json:"children"`
	ContentDocument *cdpDOMNode   `json:"contentDocument"`
	ShadowRoots     []*cdpDOMNode `json:"shadowRoots"`
	PseudoElements  []*cdpDOMNode `json:"pseudoElements"`
}

// attrMap flattens the [name, value, ...] attribute array.
func (n *cdpDOMNode) attrMap() map[string]string {
	out := make(map[string]string, len(n.Attributes)/2+1)
	for i := 0; i+1 < len(n.Attributes); i += 2 {
		out[strings.ToLower(n.Attributes[i])] = n.Attributes[i+1]
	}
	return out
}

// candidateTagSet is the closed element set eligible as an action target,
// plus known ARIA roles and explicit editing hosts (checked by the probe).
var candidateTagSet = map[string]bool{
	"a": true, "button": true, "input": true, "select": true,
	"textarea": true, "option": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

// knownARIARoles is the closed role set an element may be addressed by.
var knownARIARoles = map[string]bool{
	"button": true, "link": true, "textbox": true, "checkbox": true,
	"radio": true, "select": true, "option": true, "switch": true,
	"tab": true, "heading": true, "listbox": true, "combobox": true,
	"searchbox": true,
}

// candidateTypeAttr mirrors the probe's type derivation so the identity
// fingerprint recorded at collection matches the one recalculated at use.
func candidateTypeAttr(tag string, attrs map[string]string) string {
	raw := attrs["type"]
	switch tag {
	case "input":
		t := strings.ToLower(raw)
		if t == "" {
			return "text"
		}
		return t
	case "button":
		return strings.ToLower(raw)
	default:
		return raw
	}
}

// CollectFrame walks the frame's live DOM and returns candidate action
// targets with exact backend-node identity (open shadow roots and
// same-process iframe documents included via pierce). Input values are never
// read. The walk stops at maxCandidates; the broker reports the omission.
func (b *cdpBrowser) CollectFrame(ctx context.Context, frameSession string, maxCandidates int) ([]engineCandidate, error) {
	if err := b.checkFailed(); err != nil {
		return nil, err
	}
	if maxCandidates <= 0 || maxCandidates > engineMaxWalkCandidates {
		maxCandidates = engineMaxWalkCandidates
	}
	if !b.frameAttached(frameSession) {
		return nil, errEngineNotAttached
	}
	raw, err := b.sendSession(ctx, frameSession, "DOM.getDocument", map[string]any{
		"depth":  -1,
		"pierce": true,
	})
	if err != nil {
		return nil, fmt.Errorf("browser: DOM.getDocument: %w", err)
	}
	var doc struct {
		Root *cdpDOMNode `json:"root"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Root == nil {
		return nil, fmt.Errorf("browser: DOM.getDocument: bad response")
	}
	out := make([]engineCandidate, 0, 32)
	b.walkNode(doc.Root, maxCandidates, &out, false)
	return out, nil
}

// frameAttached reports whether the session is still a live frame target.
func (b *cdpBrowser) frameAttached(sessionID string) bool {
	b.targets.mu.Lock()
	defer b.targets.mu.Unlock()
	st, ok := b.targets.bySess[sessionID]
	return ok && !st.quarantine && (st.kind == cdpTargetPage || st.kind == cdpTargetIFrame)
}

// walkNode traverses the DOM in document order. Track HTML editability only
// to collect explicit editing hosts, not every inherited editable descendant;
// the live browser probe remains authoritative for actual isContentEditable.
func (b *cdpBrowser) walkNode(n *cdpDOMNode, maxCandidates int, out *[]engineCandidate, inheritedEditable bool) {
	if n == nil || len(*out) >= maxCandidates {
		return
	}
	editable := inheritedEditable
	if n.NodeType == 1 { // element
		tag := strings.ToLower(n.NodeName)
		attrs := n.attrMap()
		roleAttr := attrs["role"]
		explicitEditable := false
		if raw, present := attrs["contenteditable"]; present {
			switch strings.ToLower(raw) {
			case "", "true", "plaintext-only":
				editable, explicitEditable = true, true
			case "false":
				editable = false
			}
		}
		editingHost := explicitEditable && !inheritedEditable
		eligible := candidateTagSet[tag] || (roleAttr != "" && knownARIARoles[roleAttr]) || editingHost
		if eligible {
			cand := engineCandidate{
				Ref: engineNodeRef{
					BackendNodeID: n.BackendNodeID,
					Tag:           tag,
					Role:          roleAttr,
					Type:          candidateTypeAttr(tag, attrs),
					Name:          "", // recomputed by the probe
				},
				Disabled: attrs["disabled"] != "",
				Selected: attrs["selected"] != "",
			}
			if tag == "select" {
				cand.Options = collectOptions(n, engineMaxSelectOptions)
			}
			*out = append(*out, cand)
		}
	}
	for _, child := range n.Children {
		b.walkNode(child, maxCandidates, out, editable)
	}
	// Same-process iframe content and open shadow roots participate (§4).
	b.walkNode(n.ContentDocument, maxCandidates, out, false)
	for _, sr := range n.ShadowRoots {
		b.walkNode(sr, maxCandidates, out, false)
	}
	for _, pe := range n.PseudoElements {
		_ = pe // pseudo-element subtrees are not action targets
	}
}

// collectOptions gathers the option children of a native select in tree
// order. The option label (normalized text) becomes part of its identity.
func collectOptions(sel *cdpDOMNode, limit int) []engineNodeRef {
	var refs []engineNodeRef
	var visit func(n *cdpDOMNode)
	visit = func(n *cdpDOMNode) {
		if n == nil || len(refs) >= limit {
			return
		}
		if n.NodeType == 1 {
			attrs := n.attrMap()
			ce, present := attrs["contenteditable"]
			if present && (ce == "" || strings.EqualFold(ce, "true") || strings.EqualFold(ce, "plaintext-only")) || strings.EqualFold(attrs["role"], "textbox") {
				return
			}
		}
		if n.NodeType == 1 && strings.ToLower(n.NodeName) == "option" {
			attrs := n.attrMap()
			refs = append(refs, engineNodeRef{
				BackendNodeID: n.BackendNodeID,
				Tag:           "option",
				Role:          attrs["role"],
				Type:          "",
				Name:          normalizeDOMText(nodeText(n)),
			})
			return
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	visit(sel)
	return refs
}

// nodeText concatenates descendant text nodes.
func nodeText(n *cdpDOMNode) string {
	var sb strings.Builder
	var visit func(n *cdpDOMNode)
	visit = func(n *cdpDOMNode) {
		if n == nil {
			return
		}
		if n.NodeType == 1 {
			attrs := n.attrMap()
			ce, present := attrs["contenteditable"]
			tag := strings.ToLower(n.NodeName)
			if tag == "input" || tag == "textarea" || present && (ce == "" || strings.EqualFold(ce, "true") || strings.EqualFold(ce, "plaintext-only")) || strings.EqualFold(attrs["role"], "textbox") {
				return
			}
		}
		if n.NodeType == 3 {
			sb.WriteString(n.NodeValue)
			sb.WriteString(" ")
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	visit(n)
	return sb.String()
}

// normalizeDOMText collapses whitespace like the probe's normalization, so
// option labels recorded from the tree match the guarded recheck.
func normalizeDOMText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// --- guarded node probe and actions ---

// resolveNodeObject resolves a backend node to a live RemoteObject on the
// frame session. A missing node is a stale ref, never a rematch.
func (b *cdpBrowser) resolveNodeObject(ctx context.Context, frameSession string, backendNodeID int64) (string, error) {
	raw, err := b.sendSession(ctx, frameSession, "DOM.resolveNode", map[string]any{
		"backendNodeId": backendNodeID,
	})
	if err != nil {
		return "", errEngineStaleNode
	}
	var res struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Object.ObjectID == "" {
		return "", errEngineStaleNode
	}
	return res.Object.ObjectID, nil
}

// callNodeFunction runs one constant guarded function on a node with data
// arguments and returns its JSON result value.
func (b *cdpBrowser) callNodeFunction(ctx context.Context, frameSession, objectID, fn string, args ...any) (json.RawMessage, error) {
	argv := make([]map[string]any, len(args))
	for i, a := range args {
		argv[i] = map[string]any{"value": a}
	}
	raw, err := b.sendSession(ctx, frameSession, "Runtime.callFunctionOn", map[string]any{
		"objectId":            objectID,
		"functionDeclaration": fn,
		"arguments":           argv,
		"returnByValue":       true,
		"awaitPromise":        false,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("browser: callFunctionOn: bad response")
	}
	if res.ExceptionDetails != nil {
		// Page-controlled exception text is never surfaced; the guarded
		// functions return values instead of throwing.
		return nil, errEngineUnsupportedSurface
	}
	return res.Result.Value, nil
}

// callNodeFunctionArgv runs one constant guarded function with a pre-built
// arguments array (each entry a CDP CallArgument: {"value":…} for data or
// {"objectId":…} to pass another resolved node). This is the only path that
// can pass a second node reference into a guarded call — used by secure_fill
// to hand the password node to the username node's guard without ever
// re-resolving by selector. Data arguments are JSON values, never code.
func (b *cdpBrowser) callNodeFunctionArgv(ctx context.Context, frameSession, objectID, fn string, argv []map[string]any) (json.RawMessage, error) {
	raw, err := b.sendSession(ctx, frameSession, "Runtime.callFunctionOn", map[string]any{
		"objectId":            objectID,
		"functionDeclaration": fn,
		"arguments":           argv,
		"returnByValue":       true,
		"awaitPromise":        false,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("browser: callFunctionOn: bad response")
	}
	if res.ExceptionDetails != nil {
		return nil, errEngineUnsupportedSurface
	}
	return res.Result.Value, nil
}

// ProbeNode re-resolves the exact backend node and recomputes its
// name/role/state in one guarded invocation (§6). expected.Name is required:
// a node whose recomputed identity disagrees with the ref is stale.
func (b *cdpBrowser) ProbeNode(ctx context.Context, frameSession string, ref engineNodeRef) (engineNodeState, error) {
	if err := b.checkFailed(); err != nil {
		return engineNodeState{}, err
	}
	if !b.frameAttached(frameSession) {
		return engineNodeState{}, errEngineNotAttached
	}
	frameID, err := b.nodeFrameID(ctx, frameSession, ref.BackendNodeID)
	if err != nil {
		return engineNodeState{}, err
	}
	world, err := b.secureFillWorld(ctx, frameSession, frameID)
	if err != nil {
		return engineNodeState{}, err
	}
	objectID, err := b.resolveNodeInWorld(ctx, frameSession, ref.BackendNodeID, world)
	if err != nil {
		return engineNodeState{}, err
	}
	raw, err := b.callNodeFunction(ctx, frameSession, objectID, browserNodeProbeFn, map[string]any{
		"tag":  ref.Tag,
		"role": ref.Role,
		"type": ref.Type,
		"name": ref.Name,
	})
	if err != nil {
		return engineNodeState{}, err
	}
	var st engineNodeState
	if err := json.Unmarshal(raw, &st); err != nil {
		return engineNodeState{}, errEngineUnsupportedSurface
	}
	if !st.Found {
		return engineNodeState{}, errEngineStaleNode
	}
	return st, nil
}

// settleEffects waits (bounded) for transition events attributable to a
// dispatch and reports the observed effects against the baseline captured
// immediately before the dispatch (§6: a post-dispatch transition stops the
// suffix even when the effect was intended).
func (b *cdpBrowser) settleEffects(pageSession string, baseline engineGenerations) engineEffects {
	deadline := time.Now().Add(engineEffectSettle)
	for {
		b.mu.Lock()
		g := engineGenerations{
			Transitions: b.transitions[pageSession],
			Nav:         b.navCount[pageSession],
			Dialog:      b.dialogCount[pageSession],
			Popup:       b.popupCount[pageSession],
		}
		b.mu.Unlock()
		if g.Transitions != baseline.Transitions || time.Now().After(deadline) {
			return engineEffects{
				Navigated:    g.Nav != baseline.Nav,
				DialogOpened: g.Dialog != baseline.Dialog,
				PopupOpened:  g.Popup != baseline.Popup,
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ClickNode validates the exact node, scrolls it into view, revalidates,
// hit-tests engine-derived coordinates immediately before the CDP mouse
// dispatch (§6). Coordinates are never caller-supplied; a cross-origin frame
// whose page coordinates cannot be derived exactly is refused, not guessed.
// beforeEffect fires immediately before the first Input.dispatchMouseEvent
// send; every refusal above it is a confirmed pre-effect refusal.
func (b *cdpBrowser) ClickNode(ctx context.Context, frameSession, pageSession string, ref engineNodeRef, beforeEffect engineBeforeEffect) (engineEffects, error) {
	st, err := b.ProbeNode(ctx, frameSession, ref)
	if err != nil {
		return engineEffects{}, err
	}
	if !st.Enabled || !st.Visible {
		return engineEffects{}, errEngineIneligible
	}
	if st.CrossOriginFrame || st.PageX < 0 || st.PageY < 0 {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	objectID, err := b.resolveNodeObject(ctx, frameSession, ref.BackendNodeID)
	if err != nil {
		return engineEffects{}, err
	}
	// Scroll into view, then revalidate identity and geometry (§6).
	if _, err := b.callNodeFunction(ctx, frameSession, objectID, browserScrollIntoViewFn, map[string]any{
		"tag": ref.Tag, "role": ref.Role, "type": ref.Type, "name": ref.Name,
	}); err != nil {
		return engineEffects{}, err
	}
	st2, err := b.probeObject(ctx, frameSession, objectID, ref)
	if err != nil {
		return engineEffects{}, err
	}
	if !st2.Enabled || !st2.Visible || !st2.HitOK {
		return engineEffects{}, errEngineIneligible
	}
	if st2.CrossOriginFrame || st2.PageX < 0 || st2.PageY < 0 {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	// Dispatch boundary: every guard passed; the broker journals "started"
	// before the first trusted-input send. A hook failure aborts with no
	// effect (fail-closed, design §10).
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return engineEffects{}, err
	}
	baseline := b.Generations(pageSession)
	// Trusted input dispatch on the page session at engine-derived page
	// coordinates. Atomic click targeting is NOT claimed (§6): the hit test
	// happens immediately before dispatch and the page can still race it.
	for _, typ := range []string{"mousePressed", "mouseReleased"} {
		if _, err := b.sendSession(ctx, pageSession, "Input.dispatchMouseEvent", map[string]any{
			"type":       typ,
			"x":          st2.PageX,
			"y":          st2.PageY,
			"button":     "left",
			"clickCount": 1,
		}); err != nil {
			// The write may have reached the renderer: never report refused.
			return engineEffects{}, fmt.Errorf("%w: %v", errEngineUnknownEffect, err)
		}
	}
	return b.settleEffects(pageSession, baseline), nil
}

// probeObject probes a already-resolved node object (identity expected in ref).
func (b *cdpBrowser) probeObject(ctx context.Context, frameSession, objectID string, ref engineNodeRef) (engineNodeState, error) {
	raw, err := b.callNodeFunction(ctx, frameSession, objectID, browserNodeProbeFn, map[string]any{
		"tag": ref.Tag, "role": ref.Role, "type": ref.Type, "name": ref.Name,
	})
	if err != nil {
		return engineNodeState{}, err
	}
	var st engineNodeState
	if err := json.Unmarshal(raw, &st); err != nil {
		return engineNodeState{}, errEngineUnsupportedSurface
	}
	if !st.Found {
		return engineNodeState{}, errEngineStaleNode
	}
	return st, nil
}

// FillNode performs an ordinary non-secret fill in the existing isolated world
// convention. Read-only identity/state probing, scrolling and a final hit test
// all precede beforeEffect. The dispatched guard repeats those checks after
// focus and uses a native value setter or plain-text editing command. Parsed
// stale/password/ineligible results prove no text write; every unparsed call
// failure remains errEngineUnknownEffect and is never replayed.
func (b *cdpBrowser) FillNode(ctx context.Context, frameSession, pageSession string, ref engineNodeRef, text string, beforeEffect engineBeforeEffect) (engineEffects, error) {
	if err := b.checkFailed(); err != nil {
		return engineEffects{}, err
	}
	if !b.frameAttached(frameSession) {
		return engineEffects{}, errEngineNotAttached
	}
	frameID, err := b.nodeFrameID(ctx, frameSession, ref.BackendNodeID)
	if err != nil {
		return engineEffects{}, err
	}
	world, err := b.secureFillWorld(ctx, frameSession, frameID)
	if err != nil {
		return engineEffects{}, err
	}
	objectID, err := b.resolveNodeInWorld(ctx, frameSession, ref.BackendNodeID, world)
	if err != nil {
		return engineEffects{}, err
	}
	contextRaw, err := b.callNodeFunction(ctx, frameSession, objectID, browserFillContextFn)
	if err != nil {
		return engineEffects{}, err
	}
	var fillContext struct {
		OK     bool   `json:"ok"`
		Origin string `json:"origin"`
	}
	if err := json.Unmarshal(contextRaw, &fillContext); err != nil {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	if !fillContext.OK {
		return engineEffects{}, errEngineStaleNode
	}
	st, err := b.probeObject(ctx, frameSession, objectID, ref)
	if err != nil {
		return engineEffects{}, err
	}
	if st.Name != ref.Name {
		return engineEffects{}, errEngineStaleNode
	}
	if ref.Tag == "input" && st.Kind == "password" {
		return engineEffects{}, errEnginePasswordField
	}
	if !st.Visible || !st.Enabled || !st.Editable {
		return engineEffects{}, errEngineIneligible
	}
	expected := map[string]any{"tag": ref.Tag, "role": ref.Role, "type": ref.Type, "name": ref.Name, "origin": fillContext.Origin}
	if _, err := b.callNodeFunction(ctx, frameSession, objectID, browserScrollIntoViewFn, expected); err != nil {
		return engineEffects{}, err
	}
	st, err = b.probeObject(ctx, frameSession, objectID, ref)
	if err != nil {
		return engineEffects{}, err
	}
	if st.Name != ref.Name {
		return engineEffects{}, errEngineStaleNode
	}
	if !st.Visible || !st.Enabled || !st.Editable || !st.HitOK {
		return engineEffects{}, errEngineIneligible
	}
	contextRaw, err = b.callNodeFunction(ctx, frameSession, objectID, browserFillContextFn, fillContext.Origin)
	if err != nil {
		return engineEffects{}, err
	}
	var finalContext struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(contextRaw, &finalContext); err != nil {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	if !finalContext.OK {
		return engineEffects{}, errEngineStaleNode
	}
	// Dispatch boundary: preflight passed, and the isolated guard repeats all
	// checks before writing, including after synchronous page focus handlers.
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return engineEffects{}, err
	}
	baseline := b.Generations(pageSession)
	raw, err := b.callNodeFunction(ctx, frameSession, objectID, browserFillGuardFn,
		expected,
		text,
	)
	if err != nil {
		// The guarded call was dispatched to the page: only its parsed
		// result proves whether the write took effect. Any transport,
		// protocol, exception or parse failure leaves the write unresolved
		// (§6: never reported as "not executed", never auto-replayed).
		return engineEffects{}, fmt.Errorf("%w: %v", errEngineUnknownEffect, err)
	}
	var out struct {
		Stale      bool `json:"stale"`
		Password   bool `json:"password"`
		Ineligible bool `json:"ineligible"`
		Changed    bool `json:"changed"`
		Wrote      bool `json:"wrote"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		// The guarded call ran and its write may have taken effect.
		return engineEffects{}, errEngineUnknownEffect
	}
	switch {
	case out.Stale:
		return engineEffects{}, errEngineStaleNode
	case out.Password:
		return engineEffects{}, errEnginePasswordField
	case out.Ineligible:
		return engineEffects{}, errEngineIneligible
	}
	if !out.Wrote {
		return engineEffects{}, errEngineUnknownEffect
	}
	effects := b.settleEffects(pageSession, baseline)
	effects.ValueChanged = out.Changed
	return effects, nil
}

// SelectNode sets the selection of a native select to exactly the cited
// option identities: the guarded invocation validates the select identity,
// re-resolves each option by exact node identity and label, applies the
// selection and dispatches input/change in the same call (§5). Option
// identity resolution is pre-effect targeting; beforeEffect fires after it
// and immediately before the guarded selection call — the effect boundary.
func (b *cdpBrowser) SelectNode(ctx context.Context, frameSession, pageSession string, sel engineNodeRef, options []engineNodeRef, beforeEffect engineBeforeEffect) (engineEffects, error) {
	if err := b.checkFailed(); err != nil {
		return engineEffects{}, err
	}
	if !b.frameAttached(frameSession) {
		return engineEffects{}, errEngineNotAttached
	}
	if len(options) == 0 || len(options) > engineMaxSelectOptions {
		return engineEffects{}, errEngineIneligible
	}
	objectID, err := b.resolveNodeObject(ctx, frameSession, sel.BackendNodeID)
	if err != nil {
		return engineEffects{}, err
	}
	// Option refs are resolved live before the guard: each option's exact
	// backend node and label are revalidated, then the guard applies the
	// selection with the labels as data arguments.
	argObjects := make([]any, 0, len(options)+1)
	argObjects = append(argObjects, map[string]any{
		"tag": sel.Tag, "role": sel.Role, "type": sel.Type, "name": sel.Name,
	})
	labels := make([]any, 0, len(options))
	for _, opt := range options {
		optObjectID, oerr := b.resolveNodeObject(ctx, frameSession, opt.BackendNodeID)
		if oerr != nil {
			return engineEffects{}, errEngineStaleNode
		}
		raw, cerr := b.callNodeFunction(ctx, frameSession, optObjectID, browserOptionIdentityFn, map[string]any{
			"label": opt.Name,
		})
		if cerr != nil {
			return engineEffects{}, cerr
		}
		var identity struct {
			OK    bool   `json:"ok"`
			Label string `json:"label"`
		}
		if jerr := json.Unmarshal(raw, &identity); jerr != nil || !identity.OK || identity.Label != opt.Name {
			return engineEffects{}, errEngineStaleNode
		}
		labels = append(labels, opt.Name)
	}
	// Dispatch boundary: option identities resolved; the guarded call below
	// validates and applies the selection in one atomic in-page invocation.
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return engineEffects{}, err
	}
	baseline := b.Generations(pageSession)
	raw, err := b.callNodeFunctionVarArgs(ctx, frameSession, objectID, browserSelectGuardFn, argObjects[:1], labels)
	if err != nil {
		// The guarded call was dispatched to the page: only its parsed
		// result proves whether the selection took effect (§6).
		return engineEffects{}, fmt.Errorf("%w: %v", errEngineUnknownEffect, err)
	}
	var out struct {
		Stale      bool `json:"stale"`
		Ineligible bool `json:"ineligible"`
		Missing    bool `json:"missing"`
		Changed    bool `json:"changed"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return engineEffects{}, errEngineUnknownEffect
	}
	switch {
	case out.Stale:
		return engineEffects{}, errEngineStaleNode
	case out.Ineligible:
		return engineEffects{}, errEngineIneligible
	case out.Missing:
		return engineEffects{}, errEngineStaleNode
	}
	effects := b.settleEffects(pageSession, baseline)
	effects.ValueChanged = out.Changed
	return effects, nil
}

// callNodeFunctionVarArgs calls a constant function with a leading JSON
// argument plus a trailing array argument (labels are data, never code).
func (b *cdpBrowser) callNodeFunctionVarArgs(ctx context.Context, frameSession, objectID, fn string, lead []any, trailing []any) (json.RawMessage, error) {
	args := make([]map[string]any, 0, len(lead)+1)
	for _, a := range lead {
		args = append(args, map[string]any{"value": a})
	}
	args = append(args, map[string]any{"value": trailing})
	raw, err := b.sendSession(ctx, frameSession, "Runtime.callFunctionOn", map[string]any{
		"objectId":            objectID,
		"functionDeclaration": fn,
		"arguments":           args,
		"returnByValue":       true,
		"awaitPromise":        false,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("browser: callFunctionOn: bad response")
	}
	if res.ExceptionDetails != nil {
		return nil, errEngineUnsupportedSurface
	}
	return res.Result.Value, nil
}

// pressKeyCodes maps the restricted press key set (§5: Enter/Tab/Escape
// only — no chords) to CDP key descriptors.
var pressKeyCodes = map[string]struct {
	Code int
	Key  string
	Name string
}{
	"Enter":  {13, "Enter", "Enter"},
	"Tab":    {9, "Tab", "Tab"},
	"Escape": {27, "Escape", "Escape"},
}

// PressKeyNode focuses the exact node (guarded identity check) and dispatches
// one trusted key press on the page session. Focus is pre-effect targeting;
// beforeEffect fires immediately before the first Input.dispatchKeyEvent
// send.
func (b *cdpBrowser) PressKeyNode(ctx context.Context, frameSession, pageSession string, ref engineNodeRef, key string, beforeEffect engineBeforeEffect) (engineEffects, error) {
	desc, ok := pressKeyCodes[key]
	if !ok {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	st, err := b.ProbeNode(ctx, frameSession, ref)
	if err != nil {
		return engineEffects{}, err
	}
	if !st.Enabled || !st.Visible || st.Role == "" || ((st.Role == "textbox" || st.Role == "searchbox") && !st.Editable) {
		return engineEffects{}, errEngineIneligible
	}
	if st.CrossOriginFrame {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	objectID, err := b.resolveNodeObject(ctx, frameSession, ref.BackendNodeID)
	if err != nil {
		return engineEffects{}, err
	}
	raw, err := b.callNodeFunction(ctx, frameSession, objectID, browserFocusNodeFn, map[string]any{
		"tag": ref.Tag, "role": ref.Role, "type": ref.Type, "name": ref.Name,
	})
	if err != nil {
		return engineEffects{}, err
	}
	var focused struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &focused); err != nil {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	st, err = b.probeObject(ctx, frameSession, objectID, ref)
	if err != nil {
		return engineEffects{}, err
	}
	if !focused.OK || !st.Enabled || !st.Visible || st.Role == "" || ((st.Role == "textbox" || st.Role == "searchbox") && !st.Editable) {
		return engineEffects{}, errEngineIneligible
	}
	// Dispatch boundary: guards passed and the node focused; journal before
	// the first trusted key send (fail-closed on hook error).
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return engineEffects{}, err
	}
	baseline := b.Generations(pageSession)
	for _, typ := range []string{"keyDown", "keyUp"} {
		params := map[string]any{
			"type":                  typ,
			"key":                   desc.Key,
			"windowsVirtualKeyCode": desc.Code,
			"nativeVirtualKeyCode":  desc.Code,
			"code":                  desc.Name,
		}
		if _, err := b.sendSession(ctx, pageSession, "Input.dispatchKeyEvent", params); err != nil {
			return engineEffects{}, fmt.Errorf("%w: %v", errEngineUnknownEffect, err)
		}
	}
	return b.settleEffects(pageSession, baseline), nil
}

// HandleDialog accepts or dismisses the page's open dialog. Prompt text is a
// data argument. The dialog must be open (the broker cited it from an
// observation); a closed dialog is refused pre-effect. beforeEffect fires
// immediately before the Page.handleJavaScriptDialog send.
func (b *cdpBrowser) HandleDialog(ctx context.Context, pageSession string, accept bool, text string, beforeEffect engineBeforeEffect) error {
	if err := b.checkFailed(); err != nil {
		return err
	}
	if _, _, open := b.DialogState(pageSession); !open {
		return errEngineDialogClosed
	}
	params := map[string]any{"accept": accept}
	if text != "" {
		params["promptText"] = text
	}
	// Dispatch boundary: the dialog is open; journal before the send.
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return err
	}
	if _, err := b.sendSession(ctx, pageSession, "Page.handleJavaScriptDialog", params); err != nil {
		return fmt.Errorf("%w: %v", errEngineUnknownEffect, err)
	}
	return nil
}

// secureFillIdentity renders the exact identity data argument for a node ref.
func secureFillIdentity(ref engineNodeRef) map[string]any {
	return map[string]any{"tag": ref.Tag, "role": ref.Role, "type": ref.Type, "name": ref.Name}
}

// secureFillGuardResult is the parsed structured result of both secure-fill
// guard functions. Every field is a boolean the guard sets; no field carries a
// page-derived string or a field value.
type secureFillGuardResult struct {
	OK             bool `json:"ok"`
	StaleUser      bool `json:"stale_user"`
	StalePass      bool `json:"stale_pass"`
	FormMismatch   bool `json:"form_mismatch"`
	IneligibleUser bool `json:"ineligible_user"`
	IneligiblePass bool `json:"ineligible_pass"`
	OriginMismatch bool `json:"origin_mismatch"`
	WriteError     bool `json:"write_error"`
	Partial        bool `json:"partial"`
	WroteUser      bool `json:"wrote_user"`
	WrotePass      bool `json:"wrote_pass"`
	ChangedUser    bool `json:"changed_user"`
	ChangedPass    bool `json:"changed_pass"`
}

// secureFillRefusal maps a guard refusal struct onto the confirmed-no-effect
// sentinel set (all pre-write; the guard checks before it writes).
func secureFillRefusal(r secureFillGuardResult) error {
	switch {
	case r.StaleUser || r.StalePass:
		return errEngineStaleNode
	case r.FormMismatch:
		return errEngineFormMismatch
	case r.IneligibleUser || r.IneligiblePass:
		return errEngineIneligible
	case r.OriginMismatch:
		return errEngineOriginMismatch
	case r.WriteError:
		return errEngineIneligible
	}
	return nil
}

// secureFillWorldName is the broker-owned isolated world. It is created
// without grantUniveralAccess: the world shares its own frame's DOM and
// cannot reach another frame's DOM.
const secureFillWorldName = "codebridge.secure_fill"

// nodeFrameID returns the frame that owns an exact backend node.
func (b *cdpBrowser) nodeFrameID(ctx context.Context, frameSession string, backendNodeID int64) (string, error) {
	if _, err := b.sendSession(ctx, frameSession, "DOM.enable", nil); err != nil {
		return "", errEngineStaleNode
	}
	raw, err := b.sendSession(ctx, frameSession, "DOM.getDocument", map[string]any{"depth": -1, "pierce": true})
	if err != nil {
		return "", fmt.Errorf("%w: document: %v", errEngineStaleNode, err)
	}
	var doc struct {
		Root *cdpDOMNode `json:"root"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Root == nil {
		return "", errEngineStaleNode
	}
	frameID := frameIDForBackend(doc.Root, backendNodeID, doc.Root.FrameID)
	if frameID == "" {
		return "", errEngineStaleNode
	}
	return frameID, nil
}

func frameIDForBackend(n *cdpDOMNode, backendNodeID int64, docFrame string) string {
	if n == nil {
		return ""
	}
	if n.FrameID != "" {
		docFrame = n.FrameID
	}
	if n.BackendNodeID == backendNodeID {
		return docFrame
	}
	if id := frameIDForBackend(n.ContentDocument, backendNodeID, docFrame); id != "" {
		return id
	}
	for _, child := range n.Children {
		if id := frameIDForBackend(child, backendNodeID, docFrame); id != "" {
			return id
		}
	}
	for _, root := range n.ShadowRoots {
		if id := frameIDForBackend(root, backendNodeID, docFrame); id != "" {
			return id
		}
	}
	return ""
}

// secureFillWorld creates the broker-owned isolated world for one frame.
// grantUniveralAccess is omitted, so it stays false. The execution context
// id is the only handle the guard calls use.
func (b *cdpBrowser) secureFillWorld(ctx context.Context, frameSession, frameID string) (int64, error) {
	raw, err := b.sendSession(ctx, frameSession, "Page.createIsolatedWorld", map[string]any{
		"frameId":   frameID,
		"worldName": secureFillWorldName,
	})
	if err != nil {
		return 0, fmt.Errorf("%w: isolated world", errEngineUnsupportedSurface)
	}
	var res struct {
		ExecutionContextID int64 `json:"executionContextId"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.ExecutionContextID == 0 {
		return 0, errEngineUnsupportedSurface
	}
	b.mu.Lock()
	b.isolatedWorldCreates++
	b.mu.Unlock()
	return res.ExecutionContextID, nil
}

// resolveNodeInWorld resolves a backend node inside an isolated-world
// execution context. The returned object belongs to that world, so a later
// callFunctionOn runs there rather than in the page's main world.
func (b *cdpBrowser) resolveNodeInWorld(ctx context.Context, frameSession string, backendNodeID, executionContextID int64) (string, error) {
	raw, err := b.sendSession(ctx, frameSession, "DOM.resolveNode", map[string]any{
		"backendNodeId":      backendNodeID,
		"executionContextId": executionContextID,
	})
	if err != nil {
		return "", errEngineStaleNode
	}
	var res struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Object.ObjectID == "" {
		return "", errEngineStaleNode
	}
	return res.Object.ObjectID, nil
}

// FrameOriginChain walks the real frame tree from the node's owning frame to
// the top document and returns each committed URL, nearest first.
func (b *cdpBrowser) FrameOriginChain(ctx context.Context, frameSession, pageSession string, backendNodeID int64) ([]string, error) {
	if err := b.checkFailed(); err != nil {
		return nil, err
	}
	if !b.frameAttached(frameSession) {
		return nil, errEngineNotAttached
	}
	frameID, err := b.nodeFrameID(ctx, frameSession, backendNodeID)
	if err != nil {
		return nil, err
	}
	tree, err := b.FrameTree(ctx, pageSession)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]engineFrameTreeEntry, len(tree))
	for _, entry := range tree {
		byID[entry.FrameID] = entry
	}
	var chain []string
	seen := map[string]bool{}
	for frameID != "" {
		if seen[frameID] {
			return nil, errEngineOriginMismatch
		}
		seen[frameID] = true
		entry, ok := byID[frameID]
		if !ok {
			return nil, fmt.Errorf("%w: frame %s missing from tree", errEngineOriginMismatch, frameID)
		}
		chain = append(chain, entry.URL)
		frameID = entry.ParentID
	}
	if len(chain) == 0 {
		return nil, errEngineOriginMismatch
	}
	return chain, nil
}

// resolveSecureFillPair resolves both nodes inside a fresh isolated world of
// the username node's frame and returns the username object plus the guard argv.
func (b *cdpBrowser) resolveSecureFillPair(ctx context.Context, frameSession string, userRef, passRef engineNodeRef, origin string) (string, []map[string]any, error) {
	frameID, err := b.nodeFrameID(ctx, frameSession, userRef.BackendNodeID)
	if err != nil {
		return "", nil, err
	}
	world, err := b.secureFillWorld(ctx, frameSession, frameID)
	if err != nil {
		return "", nil, err
	}
	userObj, err := b.resolveNodeInWorld(ctx, frameSession, userRef.BackendNodeID, world)
	if err != nil {
		return "", nil, err
	}
	passObj, err := b.resolveNodeInWorld(ctx, frameSession, passRef.BackendNodeID, world)
	if err != nil {
		return "", nil, err
	}
	argv := []map[string]any{
		{"value": secureFillIdentity(userRef)},
		{"objectId": passObj},
		{"value": secureFillIdentity(passRef)},
		{"value": origin},
	}
	return userObj, argv, nil
}

// SecureFillProbe is the READ-ONLY pre-effect authorization probe (design §7:
// "check credential revision and targets without reading values"). It resolves
// both exact nodes and runs the full guard — connectivity, identity, native
// username/password types, one shared form owner, editability, and top +
// ancestor + target frame origin equality — WITHOUT writing anything and
// WITHOUT firing beforeEffect. A refusal is therefore a confirmed pre-effect
// dispatch-none outcome (A13). It never reads a field value and never raises
// an effect.
func (b *cdpBrowser) SecureFillProbe(ctx context.Context, frameSession, pageSession string, userRef, passRef engineNodeRef, origin string) error {
	if err := b.checkFailed(); err != nil {
		return err
	}
	if !b.frameAttached(frameSession) {
		return errEngineNotAttached
	}
	userObj, argv, err := b.resolveSecureFillPair(ctx, frameSession, userRef, passRef, origin)
	if err != nil {
		return err
	}
	raw, err := b.callNodeFunctionArgv(ctx, frameSession, userObj, browserSecureFillProbeFn, argv)
	if err != nil {
		// The probe is read-only; a transport failure is a pre-effect refusal
		// (no write was attempted), never an unknown effect.
		if errors.Is(err, errEngineUnsupportedSurface) {
			return err
		}
		return errEngineStaleNode
	}
	var r secureFillGuardResult
	if jerr := json.Unmarshal(raw, &r); jerr != nil {
		return errEngineUnsupportedSurface
	}
	if refusal := secureFillRefusal(r); refusal != nil {
		return refusal
	}
	if !r.OK {
		return errEngineUnsupportedSurface
	}
	return nil
}

// SecureFillWrite performs the single guarded write call (design §7): it
// re-checks the full guard in-page (race backstop) then writes username and
// password as DATA arguments via native value setters, writing BOTH fields
// before dispatching any input/change event, and NEVER submits the form.
// beforeEffect fires immediately before the guarded write call — the effect
// boundary — so a journal-started failure aborts with zero writes. After the
// boundary the outcome is: nil (both written), a confirmed-no-effect guard
// refusal (a race detected in-page), or errEngineUnknownEffect (partial write
// or lost acknowledgment — never replayed).
func (b *cdpBrowser) SecureFillWrite(ctx context.Context, frameSession, pageSession string, userRef, passRef engineNodeRef, origin string, secret SecretMaterial, beforeEffect engineBeforeEffect) (engineEffects, error) {
	if err := b.checkFailed(); err != nil {
		return engineEffects{}, err
	}
	if !b.frameAttached(frameSession) {
		return engineEffects{}, errEngineNotAttached
	}
	userObj, argv, err := b.resolveSecureFillPair(ctx, frameSession, userRef, passRef, origin)
	if err != nil {
		return engineEffects{}, err
	}
	// Dispatch boundary: journal started before the guarded write call.
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return engineEffects{}, err
	}
	baseline := b.Generations(pageSession)
	// The secret values are appended as DATA arguments (never code) and the
	// argv slice is zeroized after the call.
	writeArgv := append(argv,
		map[string]any{"value": string(secret.Username)},
		map[string]any{"value": string(secret.Password)},
	)
	raw, err := b.callNodeFunctionArgv(ctx, frameSession, userObj, browserSecureFillWriteFn, writeArgv)
	for _, a := range writeArgv[4:] {
		a["value"] = nil // best-effort: drop the secret from the argv maps
	}
	if err != nil {
		// The guarded call was dispatched; only its parsed result proves
		// whether a write took effect. Any transport/protocol/exception
		// failure is unresolved (§6/§7: never "not executed", never replayed).
		return engineEffects{}, fmt.Errorf("%w: %v", errEngineUnknownEffect, err)
	}
	var r secureFillGuardResult
	if jerr := json.Unmarshal(raw, &r); jerr != nil {
		return engineEffects{}, errEngineUnknownEffect
	}
	if r.Partial {
		// One field may hold a written value: honest partial/unknown, never
		// replayed (design §7).
		return engineEffects{}, errEngineUnknownEffect
	}
	if refusal := secureFillRefusal(r); refusal != nil {
		// The in-call re-check caught a race: confirmed zero writes.
		return engineEffects{}, refusal
	}
	if !r.WroteUser || !r.WrotePass {
		return engineEffects{}, errEngineUnknownEffect
	}
	effects := b.settleEffects(pageSession, baseline)
	effects.ValueChanged = r.ChangedUser || r.ChangedPass
	return effects, nil
}

// TextPresent reports whether the literal text occurs in the frame's visible
// text. The text is a data argument to a constant function (§5 wait kinds).
func (b *cdpBrowser) TextPresent(ctx context.Context, frameSession, text string) (bool, error) {
	if err := b.checkFailed(); err != nil {
		return false, err
	}
	b.mu.Lock()
	ctxID := b.defaultCtx[frameSession]
	b.mu.Unlock()
	if ctxID == 0 {
		return false, errEngineNotAttached
	}
	raw, err := b.sendSession(ctx, frameSession, "Runtime.callFunctionOn", map[string]any{
		"executionContextId":  ctxID,
		"functionDeclaration": browserTextPresentFn,
		"arguments":           []map[string]any{{"value": text}},
		"returnByValue":       true,
	})
	if err != nil {
		return false, err
	}
	var res struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return false, fmt.Errorf("browser: textPresent: bad response")
	}
	return res.Result.Value, nil
}

// truncateUTF8 cuts s to at most limit bytes without splitting a rune.
func truncateUTF8(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !strings.HasPrefix(s[cut:], "") {
		// walk back to a rune start
		if s[cut]&0xC0 != 0x80 {
			break
		}
		cut--
	}
	return s[:cut]
}
