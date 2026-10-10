package daemon

import (
	"sync"
	"time"
)

// Phase 1.6 Slice 1 — ordered CDP event routing (design §3.1).
//
// All NUL-delimited pipe writes serialize through one writer; responses route
// by command id; events route by flattened CDP session id to an ordered
// control queue. The reader never waits for a command it must itself deliver;
// interception is never queued behind a caller's readiness wait.
//
// Bounded queue overflow, malformed policy-critical events, detach, pipe loss
// or an unresolved control pause beyond the control-pause limit (initial 2 s)
// closes the affected engine. Unknown targets are quarantined, not admitted
// optimistically.

// browserControlPauseLimit bounds how long a paused Document request may wait
// for the engine's own control loop to resolve it (design §12). It bounds
// engine-internal handling only: a paused request is never held for human
// approval — missing authority fails it immediately with Fetch.failRequest.
const browserControlPauseLimit = 2 * time.Second

// controlEventQueueCap bounds the per-session ordered event backlog. Overflow
// fails the engine closed (design §3.1): a lost policy-critical event is safer
// to lose than to admit on stale state.
const controlEventQueueCap = 256

// cdpTargetKind classifies a CDP target for routing/quarantine decisions.
type cdpTargetKind int

const (
	cdpTargetUnknown cdpTargetKind = iota
	cdpTargetPage
	cdpTargetIFrame
	cdpTargetWorker
	cdpTargetOther
)

// cdpTargetState is the broker's per-target bookkeeping.
type cdpTargetState struct {
	// targetID is the CDP Target.targetId.
	targetID string
	// sessionID is the flattened CDP sessionId once attached.
	sessionID string
	// kind classifies the target for Fetch/worker/resume policy.
	kind cdpTargetKind
	// attached is true once Target.attachedToTarget has been observed for it.
	attached bool
	// resumed is true once the target has been released from
	// waitForDebuggerOnStart. Pages/frames resume only after the full guard
	// set (Page/Network/Fetch) is installed; workers resume immediately after
	// attach with no Fetch rule (design §3.1).
	resumed bool
	// quarantine is true for targets that must never become caller surfaces:
	// unknown target types, or targets whose guard installation failed.
	// Quarantined page/iframe targets stay paused and are closed.
	quarantine bool
	// parentSession is the CDP session the Target.attachedToTarget event
	// arrived on: the parent page/frame session for OOPIF children. It roots
	// every descendant session at its page target so frame-level events can
	// be attributed to the page whose batch they must stop (Slice 3 §6).
	parentSession string
	// url is the last TargetInfo.url reported for the target (committed
	// document URL; engine-internal, used to derive frame origins).
	url string
	// firstPausedAt records when the first Fetch.requestPaused arrived, for the
	// control-pause limit. Zero while none is outstanding.
	firstPausedAt time.Time
}

// cdpTargetTable tracks every known target on one engine.
type cdpTargetTable struct {
	mu     sync.Mutex
	byID   map[string]*cdpTargetState
	bySess map[string]*cdpTargetState
}

func newCDPTargetTable() *cdpTargetTable {
	return &cdpTargetTable{
		byID:   map[string]*cdpTargetState{},
		bySess: map[string]*cdpTargetState{},
	}
}

func (t *cdpTargetTable) get(id string) *cdpTargetState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.byID[id]
}

func (t *cdpTargetTable) getBySession(sess string) *cdpTargetState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bySess[sess]
}

// upsert inserts or returns the target state for id.
func (t *cdpTargetTable) upsert(id string, kind cdpTargetKind) *cdpTargetState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.byID[id]
	if !ok {
		st = &cdpTargetState{targetID: id, kind: kind}
		t.byID[id] = st
	}
	return st
}

// bindSession records the flattened session id for an attached target.
func (t *cdpTargetTable) bindSession(id, sess string) *cdpTargetState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.byID[id]
	if !ok {
		st = &cdpTargetState{targetID: id}
		t.byID[id] = st
	}
	st.sessionID = sess
	st.attached = true
	t.bySess[sess] = st
	return st
}

func (t *cdpTargetTable) attachedSession(id string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.byID[id]
	if st == nil || !st.attached || st.quarantine || st.sessionID == "" {
		return "", false
	}
	return st.sessionID, true
}

func (t *cdpTargetTable) setQuarantine(id string) *cdpTargetState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.byID[id]
	if !ok {
		st = &cdpTargetState{targetID: id}
		t.byID[id] = st
	}
	st.quarantine = true
	return st
}

func (t *cdpTargetTable) setResumed(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if st, ok := t.byID[id]; ok {
		st.resumed = true
	}
}

// setParentSession records the parent page/frame session for an attached
// target (the session the attach event arrived on). Root page targets have
// no parent.
func (t *cdpTargetTable) setParentSession(id, parent string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if st, ok := t.byID[id]; ok {
		st.parentSession = parent
	}
}

// rootPageSession resolves the root PAGE session for sessionID by walking
// parent links. "" when the chain leaves the table or is not rooted at a
// page target (worker/quarantined/unknown): those events belong to no
// caller batch.
func (t *cdpTargetTable) rootPageSession(sessionID string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	sess := sessionID
	for i := 0; i < 32; i++ {
		st, ok := t.bySess[sess]
		if !ok {
			return ""
		}
		if st.kind == cdpTargetPage {
			return st.sessionID
		}
		if st.parentSession == "" {
			return ""
		}
		sess = st.parentSession
	}
	return ""
}

// setURL records the last TargetInfo.url for a target.
func (t *cdpTargetTable) setURL(id, url string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if st, ok := t.byID[id]; ok {
		st.url = url
	}
}

// setURLForSession records the committed URL of a session's MAIN frame (the
// target's own document). Same-process subframe commits arrive on the page
// session with a parentId and must not overwrite it.
func (t *cdpTargetTable) setURLForSession(sess, url string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if st, ok := t.bySess[sess]; ok {
		st.url = url
	}
}

// classifyCDPTargetType maps the CDP Target.targetInfo.type string to a kind.
// Unknown non-page/iframe target types are never caller surfaces (design §3.1)
// and route to cdpTargetOther for quarantine.
func classifyCDPTargetType(typ string) cdpTargetKind {
	switch typ {
	case "page":
		return cdpTargetPage
	case "iframe":
		return cdpTargetIFrame
	case "shared_worker", "service_worker", "worker":
		return cdpTargetWorker
	default:
		return cdpTargetOther
	}
}

// isWorkerTarget reports whether the target is a worker (dedicated/shared/
// service). Workers are resumed immediately after attach with no Fetch rule
// (design §3.1): their traffic is outside this slice's Document authority
// guarantee, and they must not be left paused.
func (k cdpTargetKind) isWorker() bool { return k == cdpTargetWorker }
