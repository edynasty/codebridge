package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

// This file is the only place the daemon core reaches the concrete runtime
// store. Everything else depends on the narrow Store port in store.go, so the
// daemon and the store stay independently replaceable.
//
// The adapter maps internal/runtime's types onto the daemon-local port:
// runtime.Event -> JournalEvent and runtime.StoreStats -> StoreStats.

// runtimeStoreAdapter adapts *runtime.Store to Store.
type runtimeStoreAdapter struct {
	store *runtime.Store
}

// OpenRuntimeStore opens (creating and migrating when needed) the durable
// runtime database at path and returns it as the daemon's store port.
func OpenRuntimeStore(path string) (Store, error) {
	s, err := runtime.Open(path)
	if err != nil {
		return nil, err
	}
	return &runtimeStoreAdapter{store: s}, nil
}

// DefaultRuntimeDBPath is the durable database location for a data directory.
// It equals runtime.DefaultPath() for the default data directory.
func DefaultRuntimeDBPath(dataDir string) string {
	return filepath.Join(dataDir, "runtime.db")
}

func (a *runtimeStoreAdapter) Close() error { return a.store.Close() }

func (a *runtimeStoreAdapter) Ping(ctx context.Context) error { return a.store.Ping(ctx) }

func (a *runtimeStoreAdapter) SchemaVersion() int { return runtime.SchemaVersion }

func (a *runtimeStoreAdapter) JournalHead() (int64, error) { return a.store.JournalHead() }

func nativeFileGrantFromRuntime(g runtime.NativeFileGrant) NativeFileGrant {
	return NativeFileGrant{ID: g.ID, CallerClass: CallerClass(g.CallerClass), PrincipalID: g.PrincipalID,
		PrincipalLabel: g.PrincipalLabel, Roots: append([]string(nil), g.Roots...), Actions: append([]string(nil), g.Actions...),
		Broad: g.Broad, CreatedAt: g.CreatedAt, RevokedAt: g.RevokedAt, RevokeReason: g.RevokeReason}
}

func (a *runtimeStoreAdapter) CreateNativeFileGrant(g NativeFileGrant) (NativeFileGrant, error) {
	out, err := a.store.CreateNativeFileGrant(runtime.NativeFileGrant{CallerClass: runtime.CallerClass(g.CallerClass),
		PrincipalID: g.PrincipalID, PrincipalLabel: g.PrincipalLabel, Roots: g.Roots, Actions: g.Actions})
	return nativeFileGrantFromRuntime(out), err
}

func (a *runtimeStoreAdapter) LiveNativeFileGrant(class CallerClass, principalID string) (*NativeFileGrant, error) {
	g, err := a.store.LiveNativeFileGrant(runtime.CallerClass(class), principalID)
	if g == nil || err != nil {
		return nil, err
	}
	out := nativeFileGrantFromRuntime(*g)
	return &out, nil
}

func (a *runtimeStoreAdapter) ListNativeFileGrants() ([]NativeFileGrant, error) {
	grants, err := a.store.ListNativeFileGrants()
	if err != nil {
		return nil, err
	}
	out := make([]NativeFileGrant, 0, len(grants))
	for _, g := range grants {
		out = append(out, nativeFileGrantFromRuntime(g))
	}
	return out, nil
}

func (a *runtimeStoreAdapter) RevokeNativeFileGrant(id, reason string) (NativeFileGrant, error) {
	g, err := a.store.RevokeNativeFileGrant(id, reason)
	return nativeFileGrantFromRuntime(g), err
}

func nativeShellGrantFromRuntime(g runtime.NativeShellGrant) NativeShellGrant {
	return NativeShellGrant{ID: g.ID, CallerClass: CallerClass(g.CallerClass), PrincipalID: g.PrincipalID,
		PrincipalLabel: g.PrincipalLabel, Scope: "macos_user_identity", CreatedAt: g.CreatedAt,
		RevokedAt: g.RevokedAt, RevokeReason: g.RevokeReason}
}

func (a *runtimeStoreAdapter) CreateNativeShellGrant(g NativeShellGrant) (NativeShellGrant, error) {
	out, err := a.store.CreateNativeShellGrant(runtime.NativeShellGrant{CallerClass: runtime.CallerClass(g.CallerClass),
		PrincipalID: g.PrincipalID, PrincipalLabel: g.PrincipalLabel})
	return nativeShellGrantFromRuntime(out), err
}

func (a *runtimeStoreAdapter) LiveNativeShellGrant(class CallerClass, principalID string) (*NativeShellGrant, error) {
	g, err := a.store.LiveNativeShellGrant(runtime.CallerClass(class), principalID)
	if g == nil || err != nil {
		return nil, err
	}
	out := nativeShellGrantFromRuntime(*g)
	return &out, nil
}

func (a *runtimeStoreAdapter) ListNativeShellGrants() ([]NativeShellGrant, error) {
	grants, err := a.store.ListNativeShellGrants()
	if err != nil {
		return nil, err
	}
	out := make([]NativeShellGrant, 0, len(grants))
	for _, g := range grants {
		out = append(out, nativeShellGrantFromRuntime(g))
	}
	return out, nil
}

func (a *runtimeStoreAdapter) RevokeNativeShellGrant(id, reason string) (NativeShellGrant, error) {
	g, err := a.store.RevokeNativeShellGrant(id, reason)
	return nativeShellGrantFromRuntime(g), err
}

func nativeComputerGrantFromRuntime(g runtime.NativeComputerGrant) NativeComputerGrant {
	return NativeComputerGrant{ID: g.ID, CallerClass: CallerClass(g.CallerClass), PrincipalID: g.PrincipalID,
		PrincipalLabel: g.PrincipalLabel, CanObserve: g.CanObserve, CanInput: g.CanInput,
		Displays: append([]string(nil), g.Displays...), AppSelectors: append([]string(nil), g.AppSelectors...),
		CreatedAt: g.CreatedAt, RevokedAt: g.RevokedAt, RevokeReason: g.RevokeReason}
}

func (a *runtimeStoreAdapter) CreateNativeComputerGrant(g NativeComputerGrant) (NativeComputerGrant, error) {
	out, err := a.store.CreateNativeComputerGrant(runtime.NativeComputerGrant{CallerClass: runtime.CallerClass(g.CallerClass),
		PrincipalID: g.PrincipalID, PrincipalLabel: g.PrincipalLabel, CanObserve: g.CanObserve, CanInput: g.CanInput,
		Displays: g.Displays, AppSelectors: g.AppSelectors})
	return nativeComputerGrantFromRuntime(out), err
}

func (a *runtimeStoreAdapter) LiveNativeComputerGrant(class CallerClass, principalID string) (*NativeComputerGrant, error) {
	g, err := a.store.LiveNativeComputerGrant(runtime.CallerClass(class), principalID)
	if g == nil || err != nil {
		return nil, err
	}
	out := nativeComputerGrantFromRuntime(*g)
	return &out, nil
}

func (a *runtimeStoreAdapter) ListNativeComputerGrants() ([]NativeComputerGrant, error) {
	grants, err := a.store.ListNativeComputerGrants()
	if err != nil {
		return nil, err
	}
	out := make([]NativeComputerGrant, 0, len(grants))
	for _, g := range grants {
		out = append(out, nativeComputerGrantFromRuntime(g))
	}
	return out, nil
}

func (a *runtimeStoreAdapter) RevokeNativeComputerGrant(id, reason string) (NativeComputerGrant, error) {
	g, err := a.store.RevokeNativeComputerGrant(id, reason)
	return nativeComputerGrantFromRuntime(g), err
}

func (a *runtimeStoreAdapter) ActiveComputerSessionIDs(class CallerClass) ([]string, error) {
	return a.store.ActiveComputerSessionIDs(runtime.CallerClass(class))
}

func (a *runtimeStoreAdapter) ReplaceNativeDevelopmentGrants(files NativeFileGrant, shell NativeShellGrant) (NativeDevelopmentGrants, error) {
	pair, err := a.store.ReplaceNativeDevelopmentGrants(
		runtime.NativeFileGrant{CallerClass: runtime.CallerClass(files.CallerClass), PrincipalID: files.PrincipalID,
			PrincipalLabel: files.PrincipalLabel, Roots: files.Roots, Actions: files.Actions},
		runtime.NativeShellGrant{CallerClass: runtime.CallerClass(shell.CallerClass), PrincipalID: shell.PrincipalID,
			PrincipalLabel: shell.PrincipalLabel},
	)
	return NativeDevelopmentGrants{Files: nativeFileGrantFromRuntime(pair.Files), Shell: nativeShellGrantFromRuntime(pair.Shell)}, err
}

func (a *runtimeStoreAdapter) RevokeNativeDevelopmentGrants(class CallerClass, principalID, reason string) (NativeDevelopmentGrants, error) {
	pair, err := a.store.RevokeNativeDevelopmentGrants(runtime.CallerClass(class), principalID, reason)
	return NativeDevelopmentGrants{Files: nativeFileGrantFromRuntime(pair.Files), Shell: nativeShellGrantFromRuntime(pair.Shell)}, err
}

func (a *runtimeStoreAdapter) EventsAfter(pos int64, limit int) ([]JournalEvent, error) {
	events, err := a.store.EventsAfter(pos, limit)
	if err != nil {
		return nil, err
	}
	return toJournalEvents(events), nil
}

func (a *runtimeStoreAdapter) EventsForStream(stream string, afterSeq int64, limit int) ([]JournalEvent, error) {
	events, err := a.store.EventsForStream(stream, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	return toJournalEvents(events), nil
}

func (a *runtimeStoreAdapter) Stats() (StoreStats, error) {
	stats, err := a.store.Stats()
	if err != nil {
		return StoreStats{}, err
	}
	return StoreStats{
		SchemaVersion:        runtime.SchemaVersion,
		RunsActive:           stats.RunsActive,
		RunsTotal:            stats.RunsTotal,
		SessionsOpen:         stats.SessionsOpen,
		ComputerSessionsOpen: stats.ComputerSessionsOpen,
		PendingApprovals:     stats.PendingApprovals,
		JournalPos:           stats.JournalPos,
	}, nil
}

// ApplyComputerState adapts the daemon port onto runtime.ApplyComputerState and
// translates a stable store rejection into the daemon-local rejection type.
func (a *runtimeStoreAdapter) ApplyComputerState(u ComputerStateUpdate) (ComputerStateReceipt, error) {
	sessions := make([]runtime.ComputerStateSession, 0, len(u.Sessions))
	for _, s := range u.Sessions {
		sessions = append(sessions, runtime.ComputerStateSession{
			ComputerSessionID:  s.ComputerSessionID,
			State:              runtime.ComputerSessionState(s.State),
			Controller:         runtime.ControllerKind(s.Controller),
			ControllerEpoch:    s.ControllerEpoch,
			GeometryGeneration: s.GeometryGeneration,
			HumanHold:          s.HumanHold,
		})
	}
	receipt, err := a.store.ApplyComputerState(runtime.ComputerStateUpdate{
		ArbiterInstance: u.ArbiterInstance,
		Sequence:        u.Sequence,
		Reason:          u.Reason,
		Environment:     u.Environment,
		Permissions: runtime.ComputerPermissions{
			ScreenRecording: runtime.ComputerPermissionPosture(u.Permissions.ScreenRecording),
			Accessibility:   runtime.ComputerPermissionPosture(u.Permissions.Accessibility),
			InputMonitoring: runtime.ComputerPermissionPosture(u.Permissions.InputMonitoring),
		},
		Sessions: sessions,
		At:       u.At,
	})
	if err != nil {
		return ComputerStateReceipt{}, translateComputerStateError(err)
	}
	return ComputerStateReceipt{
		ArbiterInstance: receipt.ArbiterInstance,
		Sequence:        receipt.Sequence,
		JournalPos:      receipt.JournalPos,
		Duplicate:       receipt.Duplicate,
	}, nil
}

// SuspendComputerStateOnLoss adapts the daemon port onto the runtime recovery.
func (a *runtimeStoreAdapter) SuspendComputerStateOnLoss(trigger string, at time.Time) (ComputerStateReceipt, error) {
	receipt, err := a.store.SuspendComputerStateOnLoss(trigger, at)
	if err != nil {
		return ComputerStateReceipt{}, translateComputerStateError(err)
	}
	return ComputerStateReceipt{
		ArbiterInstance: receipt.ArbiterInstance,
		Sequence:        receipt.Sequence,
		JournalPos:      receipt.JournalPos,
		Duplicate:       receipt.Duplicate,
	}, nil
}

// ComputerHostState adapts the durable host read-model onto the daemon port.
func (a *runtimeStoreAdapter) ComputerHostState() (ComputerHostState, error) {
	state, err := a.store.ComputerHostState()
	if err != nil {
		return ComputerHostState{}, err
	}
	return ComputerHostState{
		ArbiterInstance: state.ArbiterInstance,
		Sequence:        state.Sequence,
		Reason:          state.Reason,
		Environment:     state.Environment,
		Permissions: ComputerPermissions{
			ScreenRecording: ComputerPermission(state.Permissions.ScreenRecording),
			Accessibility:   ComputerPermission(state.Permissions.Accessibility),
			InputMonitoring: ComputerPermission(state.Permissions.InputMonitoring),
		},
		Reporting:  state.Reporting,
		JournalPos: state.JournalPos,
		UpdatedAt:  state.UpdatedAt,
	}, nil
}

// translateComputerStateError keeps the stable rejection reason across the port
// boundary without the daemon importing the store package.
func translateComputerStateError(err error) error {
	var rejection *runtime.ComputerStateError
	if errors.As(err, &rejection) {
		return &ComputerStateRejection{Reason: rejection.Reason, Detail: rejection.Detail}
	}
	return err
}

func toJournalEvents(events []runtime.Event) []JournalEvent {
	out := make([]JournalEvent, 0, len(events))
	for _, ev := range events {
		je := JournalEvent{
			Pos:           ev.Pos,
			Stream:        ev.Stream,
			Seq:           ev.Seq,
			Kind:          ev.Kind,
			Source:        string(ev.Source),
			Channel:       string(ev.Channel),
			At:            ev.At,
			SessionID:     ev.SessionID,
			ProjectID:     ev.ProjectID,
			CorrelationID: ev.CorrelationID,
			RawRef:        ev.RawRef,
		}
		if id, ok := strings.CutPrefix(ev.Stream, "run:"); ok {
			je.RunID = id
		}
		if ev.Payload != "" && json.Valid([]byte(ev.Payload)) {
			je.Payload = json.RawMessage(ev.Payload)
		}
		if je.At.IsZero() {
			je.At = time.Time{}
		}
		out = append(out, je)
	}
	return out
}

// --- Computer broker port ---

// ResolveSession adapts the session resolution onto runtime.
func (a *runtimeStoreAdapter) ResolveSession(id, callerClass string) error {
	_, err := a.store.ResolveSession(id, callerClass)
	return err
}

// OwnedSession looks up an existing open Session owned by callerClass and
// never creates one. A class mismatch is not ownership.
func (a *runtimeStoreAdapter) OwnedSession(id, callerClass string) error {
	if callerClass == "" {
		return runtime.ErrNotFound
	}
	ses, err := a.store.GetSession(id)
	if err != nil {
		return err
	}
	if ses == nil || ses.Status != runtime.SessionOpen || string(ses.CallerClass) != callerClass {
		return runtime.ErrNotFound
	}
	if ses.ProjectID != "" {
		project, err := a.store.GetProject(ses.ProjectID)
		if err != nil || project.Status != runtime.ProjectActive {
			return runtime.ErrNotFound
		}
	}
	return nil
}

// OwnedComputerSession preserves historical status and owner cleanup after
// parent archival; Browser OwnedSession deliberately still requires open.
func (a *runtimeStoreAdapter) OwnedComputerSession(id, callerClass string) (ComputerSessionRecord, error) {
	if callerClass == "" {
		return ComputerSessionRecord{}, runtime.ErrNotFound
	}
	computer, err := a.store.GetComputerSession(id)
	if err != nil {
		return ComputerSessionRecord{}, err
	}
	parent, err := a.store.GetSession(computer.SessionID)
	if err != nil {
		return ComputerSessionRecord{}, err
	}
	if parent == nil || string(parent.CallerClass) != callerClass {
		return ComputerSessionRecord{}, runtime.ErrNotFound
	}
	return toComputerSessionRecord(*computer), nil
}

// CreateComputerSession adapts the daemon port onto runtime.
func (a *runtimeStoreAdapter) CreateComputerSession(spec ComputerSessionSpec) (ComputerSessionRecord, error) {
	verbs := make([]runtime.Verb, 0, len(spec.GrantedVerbs))
	for _, v := range spec.GrantedVerbs {
		verbs = append(verbs, runtime.Verb(v))
	}
	created, err := a.store.CreateComputerSession(runtime.ComputerSessionSpec{
		ID:           spec.ID,
		SessionID:    spec.SessionID,
		RunID:        spec.RunID,
		Target:       spec.Target,
		CanObserve:   spec.CanObserve,
		CanInput:     spec.CanInput,
		GrantedVerbs: verbs,
		AppSelectors: spec.AppSelectors,
		LeaseHolder:  spec.LeaseHolder,
		LeaseExpires: spec.LeaseExpires,
	})
	if err != nil {
		return ComputerSessionRecord{}, err
	}
	return toComputerSessionRecord(created), nil
}

// GetComputerSession adapts the read path.
func (a *runtimeStoreAdapter) GetComputerSession(id string) (ComputerSessionRecord, error) {
	c, err := a.store.GetComputerSession(id)
	if err != nil {
		return ComputerSessionRecord{}, err
	}
	return toComputerSessionRecord(*c), nil
}

// RecordComputerSessionEvent adapts the journal append.
func (a *runtimeStoreAdapter) RecordComputerSessionEvent(id string, kind string, payload string) error {
	return a.store.RecordComputerSessionEvent(id, runtime.ComputerSessionEventKind(kind), payload)
}

// CloseComputerSession adapts the terminal close.
func (a *runtimeStoreAdapter) CloseComputerSession(id string) (ComputerSessionRecord, error) {
	c, err := a.store.CloseComputerSession(id)
	if err != nil {
		return ComputerSessionRecord{}, err
	}
	return toComputerSessionRecord(c), nil
}

// ListNonTerminalComputerSessions adapts the Client visibility listing.
func (a *runtimeStoreAdapter) ListNonTerminalComputerSessions() ([]ComputerSessionRecord, error) {
	sessions, err := a.store.ListNonTerminalComputerSessions()
	if err != nil {
		return nil, err
	}
	out := make([]ComputerSessionRecord, 0, len(sessions))
	for _, c := range sessions {
		out = append(out, toComputerSessionRecord(c))
	}
	return out, nil
}

func toComputerSessionRecord(c runtime.ComputerSession) ComputerSessionRecord {
	return ComputerSessionRecord{
		ID:                 c.ID,
		SessionID:          c.SessionID,
		RunID:              c.RunID,
		Target:             c.Target,
		State:              string(c.State),
		ControllerKind:     string(c.Controller.Kind),
		ControllerHolder:   c.Controller.Holder,
		ControllerChannel:  string(c.Controller.Channel),
		ControllerEpoch:    c.ControllerEpoch,
		ArbiterInstance:    c.ArbiterInstance,
		GeometryGeneration: c.GeometryGeneration,
		HumanHold:          c.HumanHold,
		CanObserve:         c.CanObserve,
		CanInput:           c.CanInput,
		LeaseHolder:        c.LeaseHolder,
		LeaseExpiresAt:     c.LeaseExpiresAt,
		GrantedVerbs:       verbsToStrings(c.GrantedVerbs),
		AppSelectors:       c.AppSelectors,
		LastFrameID:        c.LastFrameID,
	}
}

func verbsToStrings(verbs []runtime.Verb) []string {
	out := make([]string, 0, len(verbs))
	for _, v := range verbs {
		out = append(out, string(v))
	}
	return out
}

// --- Browser broker port ---

// SessionProject adapts the project read model.
func (a *runtimeStoreAdapter) SessionProject(sessionID string) (string, error) {
	return a.store.SessionProject(sessionID)
}

// CreateBrowserProfile adapts the daemon port onto runtime.
func (a *runtimeStoreAdapter) CreateBrowserProfile(spec BrowserProfileSpec) (BrowserProfileRecord, error) {
	created, err := a.store.CreateBrowserProfile(runtime.BrowserProfile{
		ID:              spec.ID,
		Kind:            runtime.BrowserProfileKind(spec.Kind),
		Label:           spec.Label,
		BrowserIdentity: spec.BrowserIdentity,
		OSCryptMode:     spec.OSCryptMode,
	})
	if err != nil {
		return BrowserProfileRecord{}, err
	}
	return toBrowserProfileRecord(created), nil
}

// GetBrowserProfile adapts the read path.
func (a *runtimeStoreAdapter) GetBrowserProfile(id string) (BrowserProfileRecord, error) {
	p, err := a.store.GetBrowserProfile(id)
	if err != nil {
		if errors.Is(err, runtime.ErrNotFound) {
			return BrowserProfileRecord{}, ErrBrowserProfileNotFound
		}
		return BrowserProfileRecord{}, err
	}
	return toBrowserProfileRecord(*p), nil
}

// ListBrowserProfiles adapts the listing.
func (a *runtimeStoreAdapter) ListBrowserProfiles(lifecycle string) ([]BrowserProfileRecord, error) {
	profiles, err := a.store.ListBrowserProfiles(runtime.BrowserProfileLifecycle(lifecycle))
	if err != nil {
		return nil, err
	}
	out := make([]BrowserProfileRecord, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, toBrowserProfileRecord(p))
	}
	return out, nil
}

// TransitionBrowserProfile adapts the lifecycle transition.
func (a *runtimeStoreAdapter) TransitionBrowserProfile(id, lifecycle, reason string) (BrowserProfileRecord, error) {
	p, err := a.store.TransitionBrowserProfile(id, runtime.BrowserProfileLifecycle(lifecycle), reason)
	if err != nil {
		return BrowserProfileRecord{}, err
	}
	return toBrowserProfileRecord(p), nil
}

// CreateBrowserSession adapts the daemon port onto runtime. The runtime
// store's ErrProfileBusy/ErrProfileNotReady surface unchanged so the broker
// can answer invalid_state/profile_busy without creating a second engine.
func (a *runtimeStoreAdapter) CreateBrowserSession(spec BrowserSessionSpec) (BrowserSessionRecord, error) {
	created, err := a.store.CreateBrowserSession(runtime.BrowserSession{
		ID:        spec.ID,
		SessionID: spec.SessionID,
		ProfileID: spec.ProfileID,
		Owner:     spec.Owner,
		RunID:     spec.RunID,
	})
	if err != nil {
		if errors.Is(err, runtime.ErrProfileBusy) {
			return BrowserSessionRecord{}, ErrBrowserProfileBusy
		}
		if errors.Is(err, runtime.ErrProfileNotReady) {
			return BrowserSessionRecord{}, ErrBrowserProfileNotReady
		}
		return BrowserSessionRecord{}, err
	}
	return toBrowserSessionRecord(created), nil
}

// GetBrowserSession adapts the read path.
func (a *runtimeStoreAdapter) GetBrowserSession(id string) (BrowserSessionRecord, error) {
	b, err := a.store.GetBrowserSession(id)
	if err != nil {
		return BrowserSessionRecord{}, err
	}
	return toBrowserSessionRecord(*b), nil
}

// UpdateBrowserSessionEngine adapts the engine attachment.
func (a *runtimeStoreAdapter) UpdateBrowserSessionEngine(id string, pid int) (BrowserSessionRecord, error) {
	b, err := a.store.UpdateBrowserSessionEngine(id, pid)
	if err != nil {
		return BrowserSessionRecord{}, err
	}
	return toBrowserSessionRecord(b), nil
}

// UpdateBrowserSessionState adapts the nonterminal §9 transition.
func (a *runtimeStoreAdapter) UpdateBrowserSessionState(id, state, reason string) (BrowserSessionRecord, error) {
	b, err := a.store.UpdateBrowserSessionState(id, runtime.BrowserSessionState(state), reason)
	if err != nil {
		return BrowserSessionRecord{}, err
	}
	return toBrowserSessionRecord(b), nil
}

// BrowserPageEvent adapts the navigation journal append (canonical site).
func (a *runtimeStoreAdapter) BrowserPageEvent(id, site string) error {
	return a.store.BrowserPageEvent(id, site)
}

// BrowserOperationEvent adapts the browser.action journal append (bounded
// metadata only).
func (a *runtimeStoreAdapter) BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase string, index int, effects []string) error {
	return a.store.BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase, index, effects)
}

// TransitionBrowserSession adapts the terminal transition.
func (a *runtimeStoreAdapter) TransitionBrowserSession(id string, state string, reason string) (BrowserSessionRecord, error) {
	b, err := a.store.TransitionBrowserSession(id, runtime.BrowserSessionState(state), reason)
	if err != nil {
		return BrowserSessionRecord{}, err
	}
	return toBrowserSessionRecord(b), nil
}

// RecoverBrowserSessionsOnStartup adapts startup recovery.
func (a *runtimeStoreAdapter) RecoverBrowserSessionsOnStartup() (int, error) {
	return a.store.RecoverBrowserSessionsOnStartup()
}

// ListBrowserSessions adapts the listing.
func (a *runtimeStoreAdapter) ListBrowserSessions(nonterminalOnly bool) ([]BrowserSessionRecord, error) {
	sessions, err := a.store.ListBrowserSessions(!nonterminalOnly)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserSessionRecord, 0, len(sessions))
	for _, b := range sessions {
		out = append(out, toBrowserSessionRecord(b))
	}
	return out, nil
}

// LiveBrowserGrants adapts the non-consuming browser grant revalidation.
func (a *runtimeStoreAdapter) LiveBrowserGrants(verb, sessionID, projectID string, selectors []string, at time.Time) ([]GrantRecord, error) {
	grants, err := a.store.LiveBrowserGrants(runtime.Verb(verb), sessionID, projectID, selectors, at)
	if err != nil {
		return nil, err
	}
	return toGrantRecords(grants), nil
}

// ConsumeBrowserGrant adapts the atomic browser grant admission.
func (a *runtimeStoreAdapter) ConsumeBrowserGrant(verb, sessionID, projectID string, selectors []string, at time.Time) (*GrantRecord, error) {
	grant, err := a.store.ConsumeBrowserGrant(runtime.Verb(verb), sessionID, projectID, selectors, at)
	if err != nil {
		return nil, err
	}
	if grant == nil {
		return nil, nil
	}
	rec := toGrantRecord(*grant)
	return &rec, nil
}

// BrowserProfileReferenced adapts the staged-metadata reference check.
func (a *runtimeStoreAdapter) BrowserProfileReferenced(profileID string) (bool, error) {
	return a.store.BrowserProfileReferenced(profileID)
}

func toBrowserSessionRecord(b runtime.BrowserSession) BrowserSessionRecord {
	return BrowserSessionRecord{
		ID:          b.ID,
		SessionID:   b.SessionID,
		ProfileID:   b.ProfileID,
		Owner:       b.Owner,
		RunID:       b.RunID,
		State:       string(b.State),
		Reason:      b.Reason,
		EngineEpoch: b.EngineEpoch,
		PID:         b.PID,
	}
}

func toBrowserProfileRecord(p runtime.BrowserProfile) BrowserProfileRecord {
	return BrowserProfileRecord{
		ID:              p.ID,
		Kind:            string(p.Kind),
		Label:           p.Label,
		Lifecycle:       string(p.Lifecycle),
		BrowserIdentity: p.BrowserIdentity,
		OSCryptMode:     p.OSCryptMode,
	}
}

// --- Approval port ---

// PutApproval creates a pending request and its journal facts. Decisions use
// DecideApproval so no caller can bypass its transactional authority checks.
func (a *runtimeStoreAdapter) PutApproval(rec ApprovalRecord, grant *GrantRecord, events []ApprovalEvent) error {
	if rec.Status != "pending" || grant != nil {
		return errors.New("approval_invalid_grant: use transactional decision")
	}
	return a.store.Update(func(t *runtime.Tx) error {
		if _, err := t.GetApproval(rec.ID); err == nil {
			return errors.New("approval_not_pending: request id already exists")
		} else if !errors.Is(err, runtime.ErrNotFound) {
			return err
		}
		if err := t.PutApproval(toRuntimeApproval(rec)); err != nil {
			return err
		}
		for _, ev := range events {
			stream := runtime.StreamSystem
			if ev.SessionID != "" {
				stream = runtime.StreamSession(ev.SessionID)
			}
			if _, err := t.AppendEvent(runtime.Event{
				Stream:    stream,
				SessionID: ev.SessionID,
				Source:    runtime.SourcePolicy,
				Kind:      ev.Kind,
				Payload:   ev.Payload,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *runtimeStoreAdapter) DecideApproval(rec ApprovalRecord, grant *GrantRecord, events []ApprovalEvent, clock func() time.Time, pendingTTL time.Duration) (ApprovalRecord, error) {
	request := toRuntimeApproval(rec)
	request.Channel = runtime.ApprovalChannel(rec.DecisionChannel)
	var g *runtime.Grant
	if grant != nil {
		converted := toRuntimeGrant(*grant)
		g = &converted
	}
	evs := make([]runtime.Event, 0, len(events))
	for _, ev := range events {
		evs = append(evs, runtime.Event{Kind: ev.Kind, Payload: ev.Payload})
	}
	result, err := a.store.DecideApproval(request, g, evs, clock, pendingTTL)
	return toApprovalRecord(result), err
}

func toApprovalGrantRecord(g runtime.ApprovalGrant) ApprovalGrantRecord {
	return ApprovalGrantRecord{GrantRecord: toGrantRecord(g.Grant), RequestChannel: g.RequestChannel, SessionCallerClass: g.SessionCallerClass, State: g.State, EndReason: g.EndReason, EndedAt: g.EndedAt}
}

func (a *runtimeStoreAdapter) ListApprovalGrants(at time.Time, recentLimit int) ([]ApprovalGrantRecord, error) {
	grants, err := a.store.ListApprovalGrants(at, recentLimit)
	if err != nil {
		return nil, err
	}
	out := make([]ApprovalGrantRecord, 0, len(grants))
	for _, g := range grants {
		out = append(out, toApprovalGrantRecord(g))
	}
	return out, nil
}

func (a *runtimeStoreAdapter) RevokeApprovalGrant(grantID, approvalID string, at time.Time) (ApprovalGrantRecord, error) {
	grant, err := a.store.RevokeApprovalGrant(grantID, approvalID, at)
	return toApprovalGrantRecord(grant), err
}

func (a *runtimeStoreAdapter) InitializeApprovalLifecycle(at time.Time) error {
	return a.store.InitializeApprovalLifecycle(at)
}

func (a *runtimeStoreAdapter) decorateApproval(rec runtime.Approval) (ApprovalRecord, error) {
	result := toApprovalRecord(rec)
	session, err := a.store.GetSession(rec.SessionID)
	if err != nil {
		return ApprovalRecord{}, err
	}
	result.SessionCallerClass = string(session.CallerClass)
	return result, nil
}

// GetApproval adapts the read path.
func (a *runtimeStoreAdapter) GetApproval(id string) (ApprovalRecord, error) {
	rec, err := a.store.GetApproval(id)
	if err != nil {
		return ApprovalRecord{}, err
	}
	return a.decorateApproval(*rec)
}

// ListPendingApprovals adapts the pending read model.
func (a *runtimeStoreAdapter) ListPendingApprovals() ([]ApprovalRecord, error) {
	recs, err := a.store.ListPendingApprovals()
	if err != nil {
		return nil, err
	}
	out := make([]ApprovalRecord, 0, len(recs))
	for _, rec := range recs {
		decorated, err := a.decorateApproval(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, decorated)
	}
	return out, nil
}

// ExpirePendingApprovals adapts the fail-closed expiry sweep.
func (a *runtimeStoreAdapter) ExpirePendingApprovals(olderThan time.Time) ([]ApprovalRecord, error) {
	recs, err := a.store.ExpirePendingApprovals(olderThan)
	if err != nil {
		return nil, err
	}
	return toApprovalRecords(recs), nil
}

// LiveGrants adapts the non-consuming grant lookup.
func (a *runtimeStoreAdapter) LiveGrants(verb, selector, sessionID string, at time.Time) ([]GrantRecord, error) {
	grants, err := a.store.LiveGrantsAt(runtime.Verb(verb), selector, sessionID, at)
	if err != nil {
		return nil, err
	}
	return toGrantRecords(grants), nil
}

// ConsumeGrant adapts the atomic once-consumption.
func (a *runtimeStoreAdapter) ConsumeGrant(verb, selector, sessionID string, at time.Time) (*GrantRecord, error) {
	g, err := a.store.ConsumeGrant(runtime.Verb(verb), selector, sessionID, at)
	if err != nil || g == nil {
		return nil, err
	}
	rec := toGrantRecord(*g)
	return &rec, nil
}

func toRuntimeApproval(rec ApprovalRecord) runtime.Approval {
	return runtime.Approval{
		ID:          rec.ID,
		RunID:       rec.RunID,
		SessionID:   rec.SessionID,
		ProjectID:   rec.ProjectID,
		Verb:        runtime.Verb(rec.Verb),
		Selector:    rec.Selector,
		Status:      runtime.ApprovalStatus(rec.Status),
		Channel:     runtime.ApprovalChannel(rec.Channel),
		Reason:      rec.Reason,
		RequestedAt: rec.RequestedAt,
		DecidedAt:   rec.DecidedAt,
	}
}

func toRuntimeGrant(rec GrantRecord) runtime.Grant {
	return runtime.Grant{
		ID:         rec.ID,
		Verb:       runtime.Verb(rec.Verb),
		Selector:   rec.Selector,
		Scope:      runtime.GrantScope(rec.Scope),
		SessionID:  rec.SessionID,
		ProjectID:  rec.ProjectID,
		RunID:      rec.RunID,
		ApprovalID: rec.ApprovalID,
		Channel:    runtime.ApprovalChannel(rec.Channel),
		ExpiresAt:  rec.ExpiresAt,
		CreatedAt:  rec.CreatedAt,
		RevokedAt:  rec.RevokedAt,
	}
}

func toApprovalRecord(a runtime.Approval) ApprovalRecord {
	return ApprovalRecord{
		ID:          a.ID,
		RunID:       a.RunID,
		SessionID:   a.SessionID,
		ProjectID:   a.ProjectID,
		Verb:        string(a.Verb),
		Selector:    a.Selector,
		Status:      string(a.Status),
		Channel:     string(a.Channel),
		Reason:      a.Reason,
		RequestedAt: a.RequestedAt,
		DecidedAt:   a.DecidedAt,
	}
}

func toApprovalRecords(in []runtime.Approval) []ApprovalRecord {
	out := make([]ApprovalRecord, 0, len(in))
	for _, a := range in {
		out = append(out, toApprovalRecord(a))
	}
	return out
}

func toGrantRecord(g runtime.Grant) GrantRecord {
	return GrantRecord{
		ID:         g.ID,
		Verb:       string(g.Verb),
		Selector:   g.Selector,
		Scope:      string(g.Scope),
		SessionID:  g.SessionID,
		ProjectID:  g.ProjectID,
		RunID:      g.RunID,
		ApprovalID: g.ApprovalID,
		Channel:    string(g.Channel),
		ExpiresAt:  g.ExpiresAt,
		CreatedAt:  g.CreatedAt,
		RevokedAt:  g.RevokedAt,
	}
}

func toGrantRecords(in []runtime.Grant) []GrantRecord {
	out := make([]GrantRecord, 0, len(in))
	for _, g := range in {
		out = append(out, toGrantRecord(g))
	}
	return out
}

// --- Credential vault port ---

func toCredentialRecord(c runtime.Credential) CredentialRecord {
	return CredentialRecord{
		ID:          c.ID,
		Label:       c.Label,
		Origin:      c.Origin,
		KeychainRef: c.KeychainRef,
		Revision:    c.Revision,
		Lifecycle:   string(c.Lifecycle),
		Reason:      c.Reason,
		CreatedAtMS: c.CreatedAt.UnixMilli(),
		UpdatedAtMS: c.UpdatedAt.UnixMilli(),
	}
}

func toCredentialRecords(in []runtime.Credential) []CredentialRecord {
	out := make([]CredentialRecord, 0, len(in))
	for _, c := range in {
		out = append(out, toCredentialRecord(c))
	}
	return out
}

func (a *runtimeStoreAdapter) CreateCredential(spec CredentialSpec) (CredentialRecord, error) {
	c, err := a.store.CreateCredential(runtime.Credential{
		ID: spec.ID, Label: spec.Label, Origin: spec.Origin, KeychainRef: spec.KeychainRef,
	}, spec.GrantProjectID)
	if err != nil {
		return CredentialRecord{}, err
	}
	return toCredentialRecord(c), nil
}

func (a *runtimeStoreAdapter) FinalizeCredentialReady(id string) (CredentialRecord, error) {
	c, err := a.store.FinalizeCredentialReady(id)
	return toCredentialRecord(c), err
}

func (a *runtimeStoreAdapter) StageCredentialUpdate(id string, expectedRevision int64, label, origin string) (CredentialRecord, error) {
	c, err := a.store.StageCredentialUpdate(id, expectedRevision, label, origin)
	return toCredentialRecord(c), mapCredentialErr(err)
}

func (a *runtimeStoreAdapter) FinalizeCredentialUpdate(id string) (CredentialRecord, error) {
	c, err := a.store.FinalizeCredentialUpdate(id)
	return toCredentialRecord(c), err
}

func (a *runtimeStoreAdapter) StageCredentialDelete(id string, expectedRevision int64) (CredentialRecord, error) {
	c, err := a.store.StageCredentialDelete(id, expectedRevision)
	return toCredentialRecord(c), mapCredentialErr(err)
}

func (a *runtimeStoreAdapter) FinalizeCredentialDelete(id string) (CredentialRecord, error) {
	c, err := a.store.FinalizeCredentialDelete(id)
	return toCredentialRecord(c), err
}

func (a *runtimeStoreAdapter) FailCredentialStage(id, reason string) (CredentialRecord, error) {
	c, err := a.store.FailCredentialStage(id, reason)
	return toCredentialRecord(c), err
}

func (a *runtimeStoreAdapter) FailCredentialMissingSecret(id, reason string) (CredentialRecord, error) {
	c, err := a.store.FailCredentialMissingSecret(id, reason)
	return toCredentialRecord(c), err
}

func (a *runtimeStoreAdapter) GetCredential(id string) (CredentialRecord, error) {
	c, err := a.store.GetCredential(id)
	if err != nil {
		if errors.Is(err, runtime.ErrNotFound) {
			return CredentialRecord{}, ErrCredentialNotFound
		}
		return CredentialRecord{}, err
	}
	return toCredentialRecord(c), nil
}

func (a *runtimeStoreAdapter) ListCredentials(usableOnly bool) ([]CredentialRecord, error) {
	cs, err := a.store.ListCredentials(usableOnly)
	if err != nil {
		return nil, err
	}
	return toCredentialRecords(cs), nil
}

func (a *runtimeStoreAdapter) ListUnfinishedCredentials() ([]CredentialRecord, error) {
	cs, err := a.store.ListUnfinishedCredentials()
	if err != nil {
		return nil, err
	}
	return toCredentialRecords(cs), nil
}

func (a *runtimeStoreAdapter) StoreInstallID() (string, error) {
	id, err := a.store.StoreInstallID()
	if err != nil {
		if errors.Is(err, runtime.ErrNotFound) {
			return "", ErrStoreInstallIDMissing
		}
		return "", err
	}
	return id, nil
}

// mapCredentialErr translates the runtime store's credential sentinels onto
// the daemon port's.
func mapCredentialErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, runtime.ErrConflict):
		return ErrCredentialConflict
	case errors.Is(err, runtime.ErrNotFound):
		return ErrCredentialNotFound
	default:
		return err
	}
}
