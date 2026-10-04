package daemon

import (
	"context"
	"encoding/json"
	"time"
)

// JournalEvent is the daemon-local projection of one runtime journal entry
// (architecture.md §8). internal/runtime's concrete Event is adapted to this
// shape by the integration owner so the daemon core never imports the store.
type JournalEvent struct {
	Pos           int64           `json:"pos"`
	Stream        string          `json:"stream"`
	Seq           int64           `json:"seq"`
	Kind          string          `json:"kind"`
	Source        string          `json:"source"`
	Channel       string          `json:"channel,omitempty"`
	At            time.Time       `json:"at"`
	SessionID     string          `json:"session_id,omitempty"`
	ProjectID     string          `json:"project_id,omitempty"`
	RunID         string          `json:"run_id,omitempty"`
	CorrelationID string          `json:"correlation_id,omitempty"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	RawRef        string          `json:"raw_ref,omitempty"`
}

// StoreStats is the read model behind host.health, runtime.health and the MCP
// health tool.
type StoreStats struct {
	SchemaVersion        int   `json:"schema_version"`
	RunsActive           int   `json:"runs_active"`
	RunsTotal            int   `json:"runs_total"`
	SessionsOpen         int   `json:"sessions_open"`
	ComputerSessionsOpen int   `json:"computer_sessions_open"`
	PendingApprovals     int   `json:"pending_approvals"`
	JournalPos           int64 `json:"journal_pos"`
}

// Store is the narrow runtime-store port the daemon consumes. It is satisfied
// by an adapter over internal/runtime's *Store; the daemon never imports that
// package, so store and daemon stay independently replaceable.
type Store interface {
	// Close releases the store.
	Close() error
	// Ping is a cheap liveness check.
	Ping(ctx context.Context) error
	// SchemaVersion reports the durable schema version.
	SchemaVersion() int
	// JournalHead reports the highest committed global position (0 when empty).
	JournalHead() (int64, error)
	// EventsAfter returns events with pos > after, oldest first, bounded.
	EventsAfter(pos int64, limit int) ([]JournalEvent, error)
	// EventsForStream returns events on one stream with seq > afterSeq.
	EventsForStream(stream string, afterSeq int64, limit int) ([]JournalEvent, error)
	// Stats returns the runtime counters.
	Stats() (StoreStats, error)
}

// ComputerPermission is one macOS privacy permission posture reported by the
// App. Unknown and denied both fail closed.
type ComputerPermission string

const (
	ComputerPermissionGranted ComputerPermission = "granted"
	ComputerPermissionDenied  ComputerPermission = "denied"
	ComputerPermissionUnknown ComputerPermission = "unknown"
)

// ComputerPermissions is the passive permission preflight carried by a report.
type ComputerPermissions struct {
	ScreenRecording ComputerPermission
	Accessibility   ComputerPermission
	InputMonitoring ComputerPermission
}

// AllGranted reports whether every Computer permission is explicitly granted.
func (p ComputerPermissions) AllGranted() bool {
	return p.ScreenRecording == ComputerPermissionGranted &&
		p.Accessibility == ComputerPermissionGranted &&
		p.InputMonitoring == ComputerPermissionGranted
}

// ComputerStateSession is one session snapshot in a report. It carries no
// authority: it can never create a ComputerSession, grant input or approve.
type ComputerStateSession struct {
	ComputerSessionID  string
	State              string
	Controller         string
	ControllerEpoch    int64
	GeometryGeneration int64
	HumanHold          bool
}

// ComputerStateUpdate is one validated report to persist.
type ComputerStateUpdate struct {
	ArbiterInstance string
	Sequence        int64
	Reason          string
	Environment     string
	Permissions     ComputerPermissions
	Sessions        []ComputerStateSession
	At              time.Time
}

// ComputerStateReceipt acknowledges one report. Duplicate is true when a
// semantically identical retransmission was answered from durable state with
// the original JournalPos and no new journal entry.
type ComputerStateReceipt struct {
	ArbiterInstance string
	Sequence        int64
	JournalPos      int64
	Duplicate       bool
}

// ComputerHostState is the durable host safety read-model.
type ComputerHostState struct {
	ArbiterInstance string
	Sequence        int64
	Reason          string
	Environment     string
	Permissions     ComputerPermissions
	Reporting       bool
	JournalPos      int64
	UpdatedAt       time.Time
}

// ComputerStateRejection is a stable, machine-readable refusal from the
// durable store. The daemon maps Reason onto the Host IPC error data.
type ComputerStateRejection struct {
	Reason string
	Detail string
}

func (e *ComputerStateRejection) Error() string {
	if e.Detail == "" {
		return "computer state rejected: " + e.Reason
	}
	return "computer state rejected: " + e.Reason + ": " + e.Detail
}

// ComputerStateStore is the optional durable Computer-state port. It is
// deliberately separate from Store: a test store that does not persist Computer
// state simply does not implement it, and computer.state then answers
// unsupported instead of faking persistence.
type ComputerStateStore interface {
	// ApplyComputerState commits the host read-model, the session projections and
	// the journal in one transaction and returns the receipt.
	ApplyComputerState(update ComputerStateUpdate) (ComputerStateReceipt, error)
	// SuspendComputerStateOnLoss marks the host unavailable and suspends every
	// nonterminal ComputerSession after a connection loss or daemon restart.
	SuspendComputerStateOnLoss(trigger string, at time.Time) (ComputerStateReceipt, error)
	// ComputerHostState returns the durable host safety read-model.
	ComputerHostState() (ComputerHostState, error)
}

// ComputerStateTriggers are the accepted loss triggers.
const (
	ComputerSuspendOnStartup    = "startup"
	ComputerSuspendOnDisconnect = "disconnect"
)

// ComputerBrokerStore is the optional durable port for the Computer broker:
// session creation, broker lifecycle events and terminal close. Like
// ComputerStateStore it is deliberately separate so a test store that lacks
// it makes the computer MCP tools answer unavailable instead of faking
// persistence.
type ComputerBrokerStore interface {
	// ResolveSession returns the parent Session, creating it open under the
	// caller class when missing.
	ResolveSession(id, callerClass string) error
	// CreateComputerSession creates the durable session (state starting,
	// controller none) and journals computer.session.opened atomically.
	CreateComputerSession(spec ComputerSessionSpec) (ComputerSessionRecord, error)
	// GetComputerSession returns one durable session record.
	GetComputerSession(id string) (ComputerSessionRecord, error)
	// RecordComputerSessionEvent appends a broker lifecycle event.
	RecordComputerSessionEvent(id string, kind string, payload string) error
	// CloseComputerSession terminates the session conservatively and journals.
	CloseComputerSession(id string) (ComputerSessionRecord, error)
	// ListNonTerminalComputerSessions lists starting/active/suspended
	// sessions for the Client's desktop-ownership view.
	ListNonTerminalComputerSessions() ([]ComputerSessionRecord, error)
}

// BrowserBrokerStore is the optional durable port for the background browser
// broker (architecture §5.8, F19). Separate from ComputerBrokerStore so a
// store that lacks it makes the browser MCP tools answer unavailable instead
// of faking persistence.
type BrowserBrokerStore interface {
	// ResolveSession returns the parent Session, creating it open under the
	// caller class when missing.
	ResolveSession(id, callerClass string) error
	// CreateBrowserSession records a new session (state starting) and
	// journals browser.session.opened (channel background) atomically.
	CreateBrowserSession(spec BrowserSessionSpec) (BrowserSessionRecord, error)
	// GetBrowserSession returns one durable session record.
	// UpdateBrowserSessionEngine attaches the engine pid (state active) and
	// journals browser.session.active.
	GetBrowserSession(id string) (BrowserSessionRecord, error)
	UpdateBrowserSessionEngine(id string, pid int) (BrowserSessionRecord, error)
	// BrowserPageEvent journals one navigation (metadata only).
	BrowserPageEvent(id, url, title string) error
	// TransitionBrowserSession terminates the session (closed or failed) and
	// journals; terminal sessions are sticky.
	TransitionBrowserSession(id string, state string, reason string) (BrowserSessionRecord, error)
	// RecoverBrowserSessionsOnStartup fails-closes every nonterminal session
	// left by a previous daemon life.
	RecoverBrowserSessionsOnStartup() (int, error)
	// ListBrowserSessions lists sessions; nonterminalOnly matches the
	// "what is running" view.
	ListBrowserSessions(nonterminalOnly bool) ([]BrowserSessionRecord, error)
}

// BrowserSessionSpec is the browser broker's creation input on the daemon port.
type BrowserSessionSpec struct {
	ID          string
	SessionID   string
	ProfilePath string
}

// BrowserSessionRecord is the durable browser session projection exposed to
// the broker and runtime.health. It carries no authorization state.
type BrowserSessionRecord struct {
	ID          string
	SessionID   string
	ProfilePath string
	State       string
	PID         int
}

// browserBrokerStore returns s as a BrowserBrokerStore, or nil.
func browserBrokerStore(s Store) BrowserBrokerStore {
	if s == nil {
		return nil
	}
	if b, ok := s.(BrowserBrokerStore); ok {
		return b
	}
	return nil
}

// ComputerSessionSpec is the broker's creation input on the daemon port.
type ComputerSessionSpec struct {
	ID           string
	SessionID    string
	RunID        string
	Target       string
	CanObserve   bool
	CanInput     bool
	GrantedVerbs []string
	AppSelectors []string
	LeaseHolder  string
	LeaseExpires time.Time
}

// ComputerSessionRecord is the durable ComputerSession projection exposed to
// the broker. It carries the same fields as the report-path session snapshot
// plus the broker-owned grants and lease.
type ComputerSessionRecord struct {
	ID                 string
	SessionID          string
	RunID              string
	Target             string
	State              string
	ControllerKind     string
	ControllerHolder   string
	ControllerChannel  string
	ControllerEpoch    int64
	ArbiterInstance    string
	GeometryGeneration int64
	HumanHold          bool
	CanObserve         bool
	CanInput           bool
	LeaseHolder        string
	LeaseExpiresAt     time.Time
	GrantedVerbs       []string
	AppSelectors       []string
	LastFrameID        string
}

// computerBrokerStore returns s as a ComputerBrokerStore, or nil.
func computerBrokerStore(s Store) ComputerBrokerStore {
	if s == nil {
		return nil
	}
	if b, ok := s.(ComputerBrokerStore); ok {
		return b
	}
	return nil
}

// computerStateStore returns s as a ComputerStateStore, or nil when the store
// does not persist Computer state.
func computerStateStore(s Store) ComputerStateStore {
	if s == nil {
		return nil
	}
	cs, _ := s.(ComputerStateStore)
	return cs
}

// storeHealth renders the store block shared by both health surfaces.
func storeHealth(store Store) map[string]any {
	out := map[string]any{"wired": store != nil}
	if store == nil {
		return out
	}
	out["schema_version"] = store.SchemaVersion()
	if stats, err := store.Stats(); err == nil {
		out["stats"] = stats
	} else {
		out["error"] = err.Error()
	}
	return out
}
