package daemon

import (
	"context"
	"encoding/json"
	"errors"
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

// PermitsObservation reports whether read-only ScreenCaptureKit use is proven.
func (p ComputerPermissions) PermitsObservation() bool {
	return p.ScreenRecording == ComputerPermissionGranted
}

// AllGranted reports whether input-capable Computer use is proven. Unknown and
// denied both fail closed; observe-only sessions do not call this gate.
func (p ComputerPermissions) AllGranted() bool {
	return p.PermitsObservation() &&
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
	// OwnedSession requires an existing open parent owned by callerClass for
	// starting a new child; historical child operations use OwnedComputerSession.
	OwnedSession(id, callerClass string) error
	// CreateComputerSession creates the durable session (state starting,
	// controller none) and journals computer.session.opened atomically.
	CreateComputerSession(spec ComputerSessionSpec) (ComputerSessionRecord, error)
	// GetComputerSession returns one durable session record.
	GetComputerSession(id string) (ComputerSessionRecord, error)
	// OwnedComputerSession returns the record only when its parent Session's
	// caller class matches, regardless of lifecycle, without changing either.
	OwnedComputerSession(id, callerClass string) (ComputerSessionRecord, error)
	// RecordComputerSessionEvent appends a broker lifecycle event.
	RecordComputerSessionEvent(id string, kind string, payload string) error
	// CloseComputerSession terminates the session conservatively and journals.
	CloseComputerSession(id string) (ComputerSessionRecord, error)
	// ListNonTerminalComputerSessions lists starting/active/suspended
	// sessions for the Client's desktop-ownership view.
	ListNonTerminalComputerSessions() ([]ComputerSessionRecord, error)
}

// BrowserBrokerStore is the optional durable port for the background browser
// broker (architecture §5.8, F19; Phase 1.6 design §2/§8). Separate from
// ComputerBrokerStore so a store that lacks it makes the browser MCP tools
// answer unavailable instead of faking persistence.
type BrowserBrokerStore interface {
	// ResolveSession returns the parent Session, creating it open under the
	// caller class when missing.
	ResolveSession(id, callerClass string) error
	// OwnedSession reports whether id is an existing open Session owned by
	// callerClass. It never creates one. A different caller class, a closed
	// session and a missing id are the same refusal: citing another open
	// Session is not ownership.
	OwnedSession(id, callerClass string) error
	// SessionProject returns the session's project id ("" when none): the
	// attenuation input for project-scoped browser grants.
	SessionProject(sessionID string) (string, error)
	// CreateBrowserProfile records a new profile (lifecycle ready) and
	// journals browser.profile.created on the system stream atomically.
	CreateBrowserProfile(spec BrowserProfileSpec) (BrowserProfileRecord, error)
	// GetBrowserProfile returns one durable profile record.
	GetBrowserProfile(id string) (BrowserProfileRecord, error)
	// ListBrowserProfiles lists profiles; lifecycle "" lists all.
	ListBrowserProfiles(lifecycle string) ([]BrowserProfileRecord, error)
	// TransitionBrowserProfile applies a profile lifecycle transition
	// (deleting/deleted/unavailable/ready) and journals it atomically.
	TransitionBrowserProfile(id, lifecycle, reason string) (BrowserProfileRecord, error)
	// CreateBrowserSession records a new session (state starting), atomically
	// reserving its profile (one nonterminal owner), and journals
	// browser.session.opened (channel background). ErrProfileBusy means
	// another nonterminal session owns the profile.
	CreateBrowserSession(spec BrowserSessionSpec) (BrowserSessionRecord, error)
	// GetBrowserSession returns one durable session record.
	// UpdateBrowserSessionEngine attaches the engine pid (state active) and
	// journals browser.session.active.
	GetBrowserSession(id string) (BrowserSessionRecord, error)
	UpdateBrowserSessionEngine(id string, pid int) (BrowserSessionRecord, error)
	// UpdateBrowserSessionState performs one nonterminal §9 transition and
	// journals it atomically.
	UpdateBrowserSessionState(id, state, reason string) (BrowserSessionRecord, error)
	// BrowserPageEvent journals one navigation (canonical site only).
	BrowserPageEvent(id, site string) error
	// BrowserOperationEvent journals one admitted operation's phase with
	// bounded metadata only (ids, kinds, credential id if applicable,
	// canonical origin, effect codes). credentialID is "" except secure_fill.
	BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase string, index int, effects []string) error
	// TransitionBrowserSession terminates the session (closed or failed) and
	// journals; terminal sessions are sticky.
	TransitionBrowserSession(id string, state string, reason string) (BrowserSessionRecord, error)
	// RecoverBrowserSessionsOnStartup fails-closes every nonterminal session
	// left by a previous daemon life and schedules owned ephemeral profiles
	// for deletion.
	RecoverBrowserSessionsOnStartup() (int, error)
	// ListBrowserSessions lists sessions; nonterminalOnly matches the
	// "what is running" view.
	ListBrowserSessions(nonterminalOnly bool) ([]BrowserSessionRecord, error)
	// LiveBrowserGrants returns the live grants matching any candidate
	// selector (non-consuming revalidation).
	LiveBrowserGrants(verb, sessionID, projectID string, selectors []string, at time.Time) ([]GrantRecord, error)
	// ConsumeBrowserGrant atomically admits one operation against the
	// candidate selectors, revoking a matched once grant.
	ConsumeBrowserGrant(verb, sessionID, projectID string, selectors []string, at time.Time) (*GrantRecord, error)
	// BrowserProfileReferenced reports whether a session row, live grant or
	// pending approval still references the profile (the staged-metadata
	// retirement input for the startup sweep).
	BrowserProfileReferenced(profileID string) (bool, error)
	// JournalHead returns the global journal position for Result cursors.
	JournalHead() (int64, error)
}

// BrowserProfileSpec is the browser profile creation input on the daemon port.
type BrowserProfileSpec struct {
	ID              string
	Kind            string // ephemeral | named
	Label           string
	BrowserIdentity string // compact JSON recorded at creation
	OSCryptMode     string
}

// BrowserProfileRecord is the durable browser profile projection. It carries
// no authorization state: the id is never authority.
type BrowserProfileRecord struct {
	ID              string
	Kind            string
	Label           string
	Lifecycle       string
	BrowserIdentity string
	OSCryptMode     string
}

// BrowserSessionSpec is the browser broker's creation input on the daemon port.
type BrowserSessionSpec struct {
	ID        string
	SessionID string
	ProfileID string
	Owner     string
	RunID     string
}

// BrowserSessionRecord is the durable browser session projection exposed to
// the broker and runtime.health. It carries no authorization state: neither
// the id nor the state is authority; Policy grants are.
type BrowserSessionRecord struct {
	ID          string
	SessionID   string
	ProfileID   string
	Owner       string
	RunID       string
	State       string
	Reason      string
	EngineEpoch int64
	PID         int
}

// ErrBrowserProfileNotFound reports an unknown browser profile id. It is
// the stable not-found sentinel across the store port (the runtime store
// maps its own ErrNotFound onto it).
var ErrBrowserProfileNotFound = errors.New("daemon: browser profile not found")

// ErrBrowserProfileBusy is the stable refusal when another nonterminal
// browser session owns the profile (design §8). It is never a store error:
// no second engine is created.
var ErrBrowserProfileBusy = errors.New("daemon: profile busy")

// ErrBrowserProfileNotReady is the stable refusal when a profile's lifecycle
// cannot serve a launch (deleting, deleted or unavailable).
var ErrBrowserProfileNotReady = errors.New("daemon: browser profile is not ready")

// ErrCredentialNotFound reports an unknown credential id (the stable
// not-found sentinel across the credential port).
var ErrCredentialNotFound = errors.New("daemon: credential not found")

// ErrCredentialConflict reports an optimistic-concurrency refusal: the cited
// expected_revision no longer matches the durable revision.
var ErrCredentialConflict = errors.New("daemon: credential revision conflict")

// ErrStoreInstallIDMissing reports a store without an install identity (a
// pre-v5 store); the Keychain namespace cannot be scoped, so the credential
// vault fails closed.
var ErrStoreInstallIDMissing = errors.New("daemon: store install id missing")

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

// --- Approval port ---

// ApprovalRecord is the daemon-local projection of one durable approval. It
// never carries a token: the approval token lives only in daemon memory.
type ApprovalRecord struct {
	ID                 string
	RunID              string
	SessionID          string
	ProjectID          string
	Verb               string
	Selector           string
	Status             string
	Channel            string
	Reason             string
	RequestedAt        time.Time
	DecidedAt          time.Time
	SessionCallerClass string
	DecisionChannel    string
}

// GrantRecord is the daemon-local projection of one durable grant.
type GrantRecord struct {
	ID         string
	Verb       string
	Selector   string
	Scope      string
	SessionID  string
	ProjectID  string
	RunID      string
	ApprovalID string
	Channel    string
	ExpiresAt  time.Time
	CreatedAt  time.Time
	RevokedAt  time.Time
}

// ApprovalGrantRecord is the durable, token-free Once management projection.
type ApprovalGrantRecord struct {
	GrantRecord
	RequestChannel     string
	SessionCallerClass string
	State              string
	EndReason          string
	EndedAt            time.Time
}

// ApprovalEvent is one policy journal entry the approval service asks the store
// to append in the same transaction as the state change it records. Its payload
// never carries a token.
type ApprovalEvent struct {
	SessionID string
	Kind      string
	Payload   string
}

// ApprovalStore is the optional durable port for the approval service. It is
// deliberately separate from Store, like the other optional ports, so a store
// that does not persist approvals makes the approval path answer unavailable
// instead of faking a decision.
//
// Request creation, decisions and grant ends journal in their state-changing
// transaction. A decision clock is sampled only after acquiring the write lock.
type ApprovalStore interface {
	// PutApproval creates a new pending request; grant must be nil. Terminal
	// changes are exclusively handled by the lifecycle methods below.
	PutApproval(rec ApprovalRecord, grant *GrantRecord, events []ApprovalEvent) error
	// DecideApproval validates durable identity, route, deadline and Session;
	// an expired request commits expiry and returns its expired projection.
	DecideApproval(rec ApprovalRecord, grant *GrantRecord, events []ApprovalEvent, clock func() time.Time, pendingTTL time.Duration) (ApprovalRecord, error)
	// ListApprovalGrants observes expiry and returns all live approval-bound
	// Once/Session grants plus bounded ended history. Project/Always browser
	// grants use the paged exact browse-grant manager.
	ListApprovalGrants(at time.Time, recentLimit int) ([]ApprovalGrantRecord, error)
	// RevokeApprovalGrant validates exact approval binding for a managed Once or
	// Session grant and returns the actual end; retries do not duplicate events.
	RevokeApprovalGrant(grantID, approvalID string, at time.Time) (ApprovalGrantRecord, error)
	// InitializeApprovalLifecycle invalidates old Once and pending atomically.
	InitializeApprovalLifecycle(at time.Time) error
	// GetApproval returns one approval.
	GetApproval(id string) (ApprovalRecord, error)
	// ListPendingApprovals returns every pending approval ordered by
	// requested_at.
	ListPendingApprovals() ([]ApprovalRecord, error)
	// ExpirePendingApprovals marks pending approvals requested before olderThan
	// expired and journals policy.approval.expired for each.
	ExpirePendingApprovals(olderThan time.Time) ([]ApprovalRecord, error)
	// LiveGrants lists live grants matching verb+selector for sessionID without
	// consuming them.
	LiveGrants(verb, selector, sessionID string, at time.Time) ([]GrantRecord, error)
	// ConsumeGrant selects one live grant matching verb+selector for sessionID
	// and revokes a once grant in the same transaction, so a once grant can
	// never be consumed twice. It returns a nil grant when none matches.
	ConsumeGrant(verb, selector, sessionID string, at time.Time) (*GrantRecord, error)
}

// approvalStore returns s as an ApprovalStore, or nil.
func approvalStore(s Store) ApprovalStore {
	if s == nil {
		return nil
	}
	a, _ := s.(ApprovalStore)
	return a
}

// --- Credential vault port (design §7) ---

// CredentialSpec is the credential creation input on the daemon port. It
// carries NO secret material: the secret payload goes straight to the
// SecretStore backend, never through the durable store. GrantProjectID, when
// nonempty, seeds a project-scoped secret.read grant (channel local_ui) in
// the SAME transaction as the metadata ("granted at entry", P27).
type CredentialSpec struct {
	ID             string
	Label          string
	Origin         string // canonical exact HTTPS origin
	KeychainRef    string
	GrantProjectID string
}

// CredentialRecord is the durable credential METADATA projection. It never
// carries secret material. The id and origin are authority-free metadata;
// authorization lives in secret.read Policy grants naming the id.
type CredentialRecord struct {
	ID          string
	Label       string
	Origin      string
	KeychainRef string
	Revision    int64
	Lifecycle   string
	Reason      string
	CreatedAtMS int64
	UpdatedAtMS int64
}

// CredentialStore is the optional durable port for the website credential
// vault metadata (design §7, §11). SQLite and the Keychain are not
// transactional together, so mutations are staged: the metadata row commits
// first (staged/updating/deleting), the Keychain effect follows, and the row
// is finalized (ready/deleted) only after the backend succeeded. An
// interrupted stage is resolved fail-closed by the restart recovery sweep.
type CredentialStore interface {
	// CreateCredential commits a NEW staged row (+ optional entry-time
	// secret.read grant) and journals secret.created in one transaction.
	CreateCredential(spec CredentialSpec) (CredentialRecord, error)
	// FinalizeCredentialReady moves staged -> ready after the Keychain write.
	FinalizeCredentialReady(id string) (CredentialRecord, error)
	// StageCredentialUpdate bumps the revision and stages ready -> updating
	// with optimistic concurrency on expectedRevision.
	StageCredentialUpdate(id string, expectedRevision int64, label, origin string) (CredentialRecord, error)
	// FinalizeCredentialUpdate moves updating -> ready after the Keychain write.
	FinalizeCredentialUpdate(id string) (CredentialRecord, error)
	// StageCredentialDelete stages the tombstone and revokes every live
	// secret.read grant for the credential in one transaction.
	StageCredentialDelete(id string, expectedRevision int64) (CredentialRecord, error)
	// FinalizeCredentialDelete moves deleting -> deleted after the purge.
	FinalizeCredentialDelete(id string) (CredentialRecord, error)
	// FailCredentialStage moves a live staged/updating row to unavailable
	// after an interrupted create/update (uncertain backend content).
	FailCredentialStage(id, reason string) (CredentialRecord, error)
	// FailCredentialMissingSecret fails closed a credential whose Keychain
	// item is provably gone while its metadata claims a live lifecycle.
	FailCredentialMissingSecret(id, reason string) (CredentialRecord, error)
	// GetCredential reads one credential's metadata.
	GetCredential(id string) (CredentialRecord, error)
	// ListCredentials lists metadata; usableOnly restricts to lifecycle ready.
	ListCredentials(usableOnly bool) ([]CredentialRecord, error)
	// ListUnfinishedCredentials returns staged/updating/deleting rows for the
	// restart recovery sweep.
	ListUnfinishedCredentials() ([]CredentialRecord, error)
	// StoreInstallID returns the store install identity that scopes the
	// Keychain service namespace.
	StoreInstallID() (string, error)
}

// credentialStore returns s as a CredentialStore, or nil.
func credentialStore(s Store) CredentialStore {
	if s == nil {
		return nil
	}
	cs, _ := s.(CredentialStore)
	return cs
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

// --- Remote-session port (runtime.health `remote` marker) ---

// RemoteSessionStore is the optional durable port reporting how many open
// sessions were created by the remote_ai caller class. Like the other optional
// ports it is separate from Store so a test store that does not persist
// sessions simply reports no remote sessions instead of faking the marker.
type RemoteSessionStore interface {
	// RemoteSessionsOpen counts open remote_ai sessions.
	RemoteSessionsOpen() (int, error)
}

// remoteSessionStore returns s as a RemoteSessionStore, or nil.
func remoteSessionStore(s Store) RemoteSessionStore {
	if s == nil {
		return nil
	}
	rs, _ := s.(RemoteSessionStore)
	return rs
}
