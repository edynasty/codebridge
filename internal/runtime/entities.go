package runtime

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Identifier prefixes frozen by the V2 architecture (docs/v2/architecture.md
// §7.1). The store validates them so a mistyped id fails at the boundary
// instead of creating an unreachable row.
const (
	idProject         = "prj_"
	idSession         = "ses_"
	idRun             = "run_"
	idProviderSession = "psn_"
	idComputerSession = "cmp_"
	idBrowserSession  = "bws_"
	idBrowserProfile  = "bpr_"
	idArtifact        = "art_"
	idCredential      = "sec_"
)

// CallerClass is a Bridge caller class (architecture §6).
type CallerClass string

const (
	CallerRemoteAI      CallerClass = "remote_ai"
	CallerLocalUI       CallerClass = "local_ui"
	CallerLocalMCP      CallerClass = "local_mcp"
	CallerAgentInternal CallerClass = "agent_internal"
)

// ProjectStatus is registration lifecycle, independent of files on disk.
// Archived Projects remain durable for historical Sessions/Runs but cannot
// authorize new work until explicitly restored by a future owner workflow.
type ProjectStatus string

const (
	ProjectActive   ProjectStatus = "active"
	ProjectArchived ProjectStatus = "archived"
)

// SessionStatus is a Session's lifecycle. A Session never completes; it groups
// Runs and ComputerSessions and is the scope of `session` grants.
type SessionStatus string

const (
	SessionOpen     SessionStatus = "open"
	SessionArchived SessionStatus = "archived"
)

// RunStatus is the V1 run state machine, unchanged in V2 (architecture §7.7).
type RunStatus string

const (
	RunQueued      RunStatus = "queued"
	RunRunning     RunStatus = "running"
	RunCompleted   RunStatus = "completed"
	RunFailed      RunStatus = "failed"
	RunCancelled   RunStatus = "cancelled"
	RunTimeout     RunStatus = "timeout"
	RunInterrupted RunStatus = "interrupted"
)

// Terminal reports whether the status ends the Run.
func (s RunStatus) Terminal() bool {
	switch s {
	case RunCompleted, RunFailed, RunCancelled, RunTimeout, RunInterrupted:
		return true
	default:
		return false
	}
}

// valid reports whether the status is part of the V1 state machine.
func (s RunStatus) valid() bool {
	switch s {
	case RunQueued, RunRunning, RunCompleted, RunFailed, RunCancelled, RunTimeout, RunInterrupted:
		return true
	default:
		return false
	}
}

// RunKind distinguishes a local agent run from a cloud continuation. A Run is
// never migrated between the two; a handoff creates a new Run.
type RunKind string

const (
	RunAgent RunKind = "agent"
	RunCloud RunKind = "cloud"
)

// ComputerSessionState is the leased-resource state machine (architecture §11.4).
type ComputerSessionState string

const (
	ComputerStarting  ComputerSessionState = "starting"
	ComputerActive    ComputerSessionState = "active"
	ComputerSuspended ComputerSessionState = "suspended"
	ComputerClosed    ComputerSessionState = "closed"
	ComputerFailed    ComputerSessionState = "failed"
)

// ControllerKind is who holds input for a ComputerSession.
type ControllerKind string

const (
	ControllerAgent ControllerKind = "agent"
	ControllerHuman ControllerKind = "human"
	ControllerNone  ControllerKind = "none"
)

// ControllerChannel is how a human controller reaches the session.
type ControllerChannel string

const (
	ChannelNone   ControllerChannel = ""
	ChannelLocal  ControllerChannel = "local"
	ChannelRemote ControllerChannel = "remote"
)

// ExecutionChannel is the execution channel of a capability (architecture
// §5.8, frozen decision F18). It is a property of capabilities, recorded per
// journal event; it is never per-Run state and there is no routing component.
type ExecutionChannel string

const (
	// ExecutionBackground: capabilities that execute in the daemon's own
	// process domain with no Computer-TCC privileges and no visible desktop
	// occupation (host shell, managed background browser, agent harnesses).
	ExecutionBackground ExecutionChannel = "background"
	// ExecutionInteractive: the computer.* capability family through the
	// Computer engine against the real desktop.
	ExecutionInteractive ExecutionChannel = "interactive"
)

// BrowserSessionState is the background browser session state machine
// (Phase 1.6 detailed design §9). It mirrors the ComputerSession lifecycle
// shape but is deliberately its own machine: a browser session is not a
// leased desktop resource, so it has no controller, no arbiter and no human
// hold. `auth_required`, `login` and `closing` are nonterminal: the session
// (and its exclusive profile ownership) survives an engine handoff; only
// `closed` and `failed` are terminal, and a restart after them is a NEW bws
// id — sessions are never resurrected.
type BrowserSessionState string

const (
	BrowserStarting     BrowserSessionState = "starting"
	BrowserActive       BrowserSessionState = "active"
	BrowserAuthRequired BrowserSessionState = "auth_required"
	BrowserLogin        BrowserSessionState = "login"
	BrowserClosing      BrowserSessionState = "closing"
	BrowserClosed       BrowserSessionState = "closed"
	BrowserFailed       BrowserSessionState = "failed"
)

// Terminal reports whether the state ends the browser session.
func (s BrowserSessionState) Terminal() bool {
	switch s {
	case BrowserClosed, BrowserFailed:
		return true
	default:
		return false
	}
}

// valid reports whether the state is part of the browser state machine.
func (s BrowserSessionState) valid() bool {
	switch s {
	case BrowserStarting, BrowserActive, BrowserAuthRequired, BrowserLogin,
		BrowserClosing, BrowserClosed, BrowserFailed:
		return true
	default:
		return false
	}
}

// browserNonterminalStates is the SQL literal of the nonterminal set, used by
// the ownership and recovery queries. It must stay in sync with Terminal().
const browserNonterminalStates = "('starting', 'active', 'auth_required', 'login', 'closing')"

// BrowserProfileKind distinguishes durable user-level identities from
// per-session disposable profiles (design §8). A named profile is never
// deleted by session lifecycle; an ephemeral profile is deleted on close and
// on crash recovery via the same safe path.
type BrowserProfileKind string

const (
	BrowserProfileEphemeral BrowserProfileKind = "ephemeral"
	BrowserProfileNamed     BrowserProfileKind = "named"
)

func (k BrowserProfileKind) valid() bool {
	return k == BrowserProfileEphemeral || k == BrowserProfileNamed
}

// BrowserProfileLifecycle is the profile resource state machine (design §9).
type BrowserProfileLifecycle string

const (
	BrowserProfileReady       BrowserProfileLifecycle = "ready"
	BrowserProfileDeleting    BrowserProfileLifecycle = "deleting"
	BrowserProfileDeleted     BrowserProfileLifecycle = "deleted"
	BrowserProfileUnavailable BrowserProfileLifecycle = "unavailable"
)

func (l BrowserProfileLifecycle) valid() bool {
	switch l {
	case BrowserProfileReady, BrowserProfileDeleting, BrowserProfileDeleted, BrowserProfileUnavailable:
		return true
	default:
		return false
	}
}

// EventSource is the event-emission contract's source field (§8).
type EventSource string

const (
	SourceBridge   EventSource = "bridge"
	SourceRuntime  EventSource = "runtime"
	SourceAgent    EventSource = "agent"
	SourceComputer EventSource = "computer"
	SourcePolicy   EventSource = "policy"
	SourceSystem   EventSource = "system"
)

// PolicyEffect is a policy rule's action; deny always wins and an unmatched
// request means `ask` (architecture §13.1).
type PolicyEffect string

const (
	EffectAllow PolicyEffect = "allow"
	EffectDeny  PolicyEffect = "deny"
	EffectAsk   PolicyEffect = "ask"
)

// GrantScope bounds how long a grant survives.
type GrantScope string

const (
	ScopeOnce    GrantScope = "once"
	ScopeSession GrantScope = "session"
	ScopeProject GrantScope = "project"
	ScopeAlways  GrantScope = "always"
)

// ApprovalChannel is the channel a decision came through. No model-visible path
// can create or widen a grant (architecture §13.2).
type ApprovalChannel string

const (
	ApprovalLocalUI     ApprovalChannel = "local_ui"
	ApprovalRemoteHuman ApprovalChannel = "remote_human"
)

// ApprovalStatus is an approval request's state.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalDenied   ApprovalStatus = "denied"
	ApprovalExpired  ApprovalStatus = "expired"
)

// Verb is a permission verb (architecture §13.1).
type Verb string

const (
	VerbFilesystemRead  Verb = "filesystem.read"
	VerbFilesystemWrite Verb = "filesystem.write"
	VerbShellExecute    Verb = "shell.execute"
	VerbAgentStart      Verb = "agent.start"
	VerbAgentCancel     Verb = "agent.cancel"
	VerbComputerObserve Verb = "computer.observe"
	VerbComputerInput   Verb = "computer.input"
	VerbComputerPreview Verb = "computer.preview"
	VerbGitPush         Verb = "git.push"
	VerbCloudUpload     Verb = "cloud.upload"
	VerbCloudExecute    Verb = "cloud.execute"
	VerbNetworkConnect  Verb = "network.connect"
	VerbBrowserBrowse   Verb = "browser.browse"
	VerbSecretRead      Verb = "secret.read"
)

// ArtifactKind lists the durable output kinds (provider-contracts.md §10).
type ArtifactKind string

const (
	ArtifactFile            ArtifactKind = "file"
	ArtifactPatch           ArtifactKind = "patch"
	ArtifactCommit          ArtifactKind = "commit"
	ArtifactBranchRef       ArtifactKind = "branch_ref"
	ArtifactReport          ArtifactKind = "report"
	ArtifactTestResult      ArtifactKind = "test_result"
	ArtifactLogBundle       ArtifactKind = "log_bundle"
	ArtifactCloudResult     ArtifactKind = "cloud_result"
	ArtifactSavedScreenshot ArtifactKind = "saved_screenshot"
)

// ProducerKind is what produced an Artifact.
type ProducerKind string

const (
	ProducedByRun             ProducerKind = "run"
	ProducedByComputerSession ProducerKind = "computer_session"
)

// Journal streams. A stream is `run:<id>`, `computer:<id>`, `session:<id>` or
// `system` (architecture §8).
const (
	streamRunPrefix      = "run:"
	streamComputerPrefix = "computer:"
	streamBrowserPrefix  = "browser:"
	streamSessionPrefix  = "session:"

	// StreamSystem is the daemon-wide journal stream.
	StreamSystem = "system"
)

// StreamRun returns the journal stream of one Run.
func StreamRun(id string) string { return streamRunPrefix + id }

// StreamComputer returns the journal stream of one ComputerSession.
func StreamComputer(id string) string { return streamComputerPrefix + id }

// StreamBrowser returns the journal stream of one BrowserSession.
func StreamBrowser(id string) string { return streamBrowserPrefix + id }

func runIDFromStream(stream string) (string, bool) {
	if id, ok := strings.CutPrefix(stream, streamRunPrefix); ok && id != "" {
		return id, true
	}
	return "", false
}

// StreamSession returns the journal stream of one Session.
func StreamSession(id string) string { return streamSessionPrefix + id }

// Project is the authorization boundary for files, shell and agents. Roots and
// sensitive paths are ordered typed lists, stored in child tables.
type Project struct {
	ID             string
	Name           string
	Status         ProjectStatus
	Roots          []ProjectRoot
	SensitivePaths []string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// ProjectRoot is one authorized root of a Project.
type ProjectRoot struct {
	Path     string
	Writable bool
}

// Session is durable working context: zero or one Project, no running state and
// no result.
type Session struct {
	ID                   string
	ProjectID            string
	Title                string
	CallerClass          CallerClass
	PrincipalID          string
	ExternalConversation string
	Status               SessionStatus
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// Run is one execution with a state machine and a terminal result.
type Run struct {
	ID                  string
	SessionID           string
	ProjectID           string
	Kind                RunKind
	Provider            string
	Model               string
	Autonomy            string
	Role                string
	ParentRunID         string
	ContinuesRunID      string
	ProviderSessionID   string
	Root                string `json:"-"`
	Task                string `json:"-"`
	Thinking            string
	AuthorityDescriptor string `json:"-"`
	Deadline            time.Time
	TimeoutSeconds      int
	RequestFingerprint  string `json:"-"`
	IdempotencyKey      string `json:"-"`
	CancelRequestedAt   time.Time
	Result              RunResult
	Status              RunStatus
	ProcessPID          int
	ProcessStartedAt    time.Time
	ProcessGroupID      int
	OutputRef           string
	ErrorCategory       string
	LastSeq             int64
	CreatedAt           time.Time
	StartedAt           time.Time
	FinishedAt          time.Time
}

// RunResult is bounded terminal output. Raw provider records are held separately
// under local-only retention; neither output nor hidden thinking enters journals.
type RunResult struct {
	Output      string
	OutputBytes int64
	Truncated   bool
}

// ProviderSession is a harness-native conversation binding. The locator is
// local only and never exported.
type ProviderSession struct {
	ID         string
	Provider   string
	NativeID   string
	Locator    string `json:"-"`
	ProjectID  string
	CanResume  bool
	CanHistory bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ComputerSession is leased control of one computer target. It is not a Run.
type ComputerSession struct {
	ID                 string
	SessionID          string
	RunID              string
	Target             string
	State              ComputerSessionState
	Controller         Controller
	ControllerEpoch    int64
	ArbiterInstance    string
	LeaseHolder        string
	LeaseExpiresAt     time.Time
	CanObserve         bool
	CanInput           bool
	CanPreview         bool
	GrantedVerbs       []Verb
	AppSelectors       []string
	LastFrameID        string
	GeometryGeneration int64
	// HumanHold is durable, sticky-across-reset human hold (architecture §11.4,
	// store schema v2). Only an explicit App report that releases it clears it.
	HumanHold bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// BrowserSession is one managed background browser instance (architecture
// §5.8, F19). It is not a ComputerSession: no controller, no arbiter, no
// human hold — the browser never owns the desktop. The durable record exists
// for visibility, recovery and journal correlation, not for authorization:
// the id and its state are never authority; Policy grants are.
//
// Phase 1.6 Slice 2 binds each session to one BrowserProfile (design §8):
// ProfileID is the exclusive profile reservation, Owner is the daemon-assigned
// principal (uid + caller class + parent session), RunID is optional run
// correlation, EngineEpoch survives engine handoffs and Reason carries a
// stable transition code.
type BrowserSession struct {
	ID          string
	SessionID   string
	ProfileID   string
	Owner       string
	RunID       string
	ProfilePath string // retired: kept only for legacy audit rows
	State       BrowserSessionState
	Reason      string
	EngineEpoch int64
	PID         int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// BrowserProfile is a daemon-owned browser profile resource (design §8). The
// id (bpr_, random 128 bits) and label are never authority: authorization
// lives in Policy grants whose selectors name the profile plus a BrowserSite.
// BrowserIdentity is the compact JSON identity (team id, identifier, qualified
// build range, protocol) recorded at creation; every later launch of the
// profile must present the same identity or fail closed. OSCryptMode records
// the key mode the profile was created under.
type BrowserProfile struct {
	ID              string
	Kind            BrowserProfileKind
	Label           string
	Lifecycle       BrowserProfileLifecycle
	BrowserIdentity string
	OSCryptMode     string
	CreatedAt       time.Time
	LastUsedAt      time.Time
	UpdatedAt       time.Time
}

// Controller is who holds input for a ComputerSession.
type Controller struct {
	Kind    ControllerKind
	Holder  string
	Channel ControllerChannel
}

// Artifact is metadata for a durable output; payloads live outside the store.
type Artifact struct {
	ID           string
	ProducerKind ProducerKind
	ProducerID   string
	Kind         ArtifactKind
	Reference    string
	Digest       string
	SizeBytes    int64
	Sensitivity  string
	Retention    string
	CreatedAt    time.Time
}

// PolicyRule is one verb + selector matched against a request.
type PolicyRule struct {
	ID        string
	Effect    PolicyEffect
	Verb      Verb
	Selector  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Grant is a persisted permission. It is never created or widened by a
// model-visible tool.
type Grant struct {
	ID         string
	Verb       Verb
	Selector   string
	Scope      GrantScope
	SessionID  string
	ProjectID  string
	RunID      string
	ApprovalID string
	Channel    ApprovalChannel
	ExpiresAt  time.Time
	CreatedAt  time.Time
	RevokedAt  time.Time
}

// Approval is one approval request and its decision.
type Approval struct {
	ID          string
	RunID       string
	SessionID   string
	ProjectID   string
	Verb        Verb
	Selector    string
	Status      ApprovalStatus
	Channel     ApprovalChannel
	Reason      string
	RequestedAt time.Time
	DecidedAt   time.Time
}

// Event is one journal entry (architecture §8).
type Event struct {
	Pos       int64
	Stream    string
	Seq       int64
	At        time.Time
	SessionID string
	ProjectID string
	Source    EventSource
	Kind      string
	// Channel records which execution channel the capability ran on
	// (schema v3); lifecycle and host-safety events carry none.
	Channel       ExecutionChannel
	TurnRef       string
	CorrelationID string
	Payload       string
	RawRef        string
}

// ValidateContiguous reports the first gap when events, ordered by seq, do not
// continue immediately after afterSeq. Subscribers use it to detect dropped or
// missing events before replaying.
func ValidateContiguous(evs []Event, afterSeq int64) error {
	want := afterSeq + 1
	for _, ev := range evs {
		if ev.Seq != want {
			return fmt.Errorf("runtime: event gap on stream %s: want seq %d, got %d", ev.Stream, want, ev.Seq)
		}
		want++
	}
	return nil
}

// ms renders a timestamp for the store; the zero time stays zero.
func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// timeFromMS is the inverse of ms.
func timeFromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nullText stores an absent optional reference as NULL so foreign keys and
// partial indexes see it as unset.
func nullText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func text(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

// checkID requires a non-empty identifier with the frozen entity prefix.
func checkID(id, prefix string) error {
	switch {
	case id == "":
		return fmt.Errorf("runtime: identifier is required")
	case !strings.HasPrefix(id, prefix):
		return fmt.Errorf("runtime: identifier %q must start with %q", id, prefix)
	default:
		return nil
	}
}

// requireText requires a non-empty free-form identifier or label.
func requireText(label, v string) error {
	if v == "" {
		return fmt.Errorf("runtime: %s is required", label)
	}
	return nil
}
