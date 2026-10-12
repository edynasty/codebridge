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
	// Raw is local-only; the runtime commits metadata and a local raw reference.
	Raw json.RawMessage `json:"-"`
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
type SessionPage struct {
	Entries    []Event
	NextCursor int64
	EOF        bool
}
type History interface {
	ListSessions(context.Context, string, int) ([]SessionRef, error)
	ReadSession(context.Context, SessionRef, int64, int) (SessionPage, error)
}
