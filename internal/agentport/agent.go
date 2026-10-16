// Package agentport defines the frozen V2 v1 agent harness boundary.
package agentport

import (
	"context"
	"encoding/json"
	"time"
)

type Capabilities struct {
	Resume          bool `json:"resume"`
	History         bool `json:"history"`
	LiveEvents      bool `json:"live_events"`
	Cancel          bool `json:"cancel"`
	Reattach        bool `json:"reattach"`
	ApprovalRouting bool `json:"approval_routing"`
}
type AutonomyMode struct {
	Name        string
	Ceiling     string
	Description string
}
type Description struct {
	ID              string
	Version         string
	ContractVersion string
	Capabilities    Capabilities
	Autonomy        []AutonomyMode
	Models          []string
}
type Health struct {
	Status string
	Reason string
}
type SessionRef struct {
	NativeID string
	Locator  string `json:"-"`
}
type StartSpec struct {
	RunID    string
	Root     string
	Task     string
	Model    string
	Role     string
	Thinking string
	Autonomy string
	Session  *SessionRef
	// Environment and Tools are operator/runtime supplied, never arbitrary MCP arguments.
	Environment []string
	Tools       []string
}
type Event struct {
	Kind     string
	TurnRef  string
	Session  *SessionRef
	Text     string
	ToolName string
	// Presentation metadata is adapter-supplied, not a Run transcript or journal.
	// Empty values mean unavailable. At is nil when no native timestamp exists.
	Role       string     `json:"role,omitempty"`
	At         *time.Time `json:"at,omitempty"`
	Status     string     `json:"status,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// Source identifies a projected entry within provider-session history only.
	// Live events without a durable source position leave it nil.
	Source *SourcePosition `json:"source,omitempty"`
	// Raw is local-only; the runtime commits metadata and a local raw reference.
	Raw json.RawMessage `json:"-"`
}

// SourcePosition is a one-based adapter record sequence plus a zero-based
// presentation index within that record. Multiple entries can share Sequence;
// neither Sequence nor Index is a native message ID or a Run event position.
// Identity is (provider, native session ID, Sequence, Index), valid only while
// the native store's ordering is unchanged. Index follows adapter projection
// order before presentation filtering; gaps are therefore valid.
type SourcePosition struct {
	Sequence int64 `json:"sequence"`
	Index    int   `json:"index"`
}

type Outcome struct {
	Status        string
	Output        string
	ErrorCategory string
}
type ProcessIdentity struct {
	PID       int
	StartedAt time.Time
	GroupID   int
}
type Execution interface {
	Events() <-chan Event
	Wait() (Outcome, error)
	Cancel() error
	Process() ProcessIdentity
}
type Provider interface {
	Describe() Description
	Health(context.Context) Health
	Start(context.Context, StartSpec) (Execution, error)
}

// Reattacher and History are optional; capability flags must match support.
type Reattacher interface {
	Reattach(context.Context, SessionRef, ProcessIdentity) (Execution, error)
}

// SessionPage presents provider-session history, which may span several Runs.
// It is not an exact per-Run transcript. Start at cursor 0, then pass NextCursor
// unchanged to ReadSession: it counts consumed source records, not entries.
// Empty filtered pages can advance the cursor; EOF describes this read only.
// JSONL adapters use record order; OpenCode uses part time/id order and an
// offset cursor. Native store rewrites/reordering invalidate positions/cursors;
// there is no snapshot or cross-provider cursor guarantee.
type SessionPage struct {
	Provider   string
	Session    SessionRef
	Entries    []Event
	NextCursor int64
	EOF        bool
}
type History interface {
	ListSessions(context.Context, string, int) ([]SessionRef, error)
	ReadSession(context.Context, SessionRef, int64, int) (SessionPage, error)
}
