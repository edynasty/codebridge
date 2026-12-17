package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/runtime"
)

// NativeFileAuditStore is an optional adapter port, independent of Project and agents.
type NativeFileAuditStore interface {
	AuditNativeFile(context.Context, NativeFileAudit) error
}

// NativeFileTrustStore persists owner-created grants and their revocation.
// PrincipalID is derived from authenticated daemon configuration, never MCP input.
type NativeFileTrustStore interface {
	CreateNativeFileGrant(NativeFileGrant) (NativeFileGrant, error)
	LiveNativeFileGrant(CallerClass, string) (*NativeFileGrant, error)
	ListNativeFileGrants() ([]NativeFileGrant, error)
	RevokeNativeFileGrant(string, string) (NativeFileGrant, error)
}

type NativeFileGrant struct {
	ID             string      `json:"grant_id"`
	CallerClass    CallerClass `json:"caller_class"`
	PrincipalID    string      `json:"principal_id"`
	PrincipalLabel string      `json:"principal_label"`
	Roots          []string    `json:"roots"`
	Actions        []string    `json:"actions"`
	Broad          bool        `json:"broad"`
	CreatedAt      time.Time   `json:"created_at"`
	RevokedAt      time.Time   `json:"revoked_at,omitzero"`
	RevokeReason   string      `json:"revoke_reason,omitempty"`
}

type NativeFileAudit struct {
	Operation   string      `json:"operation"`
	Phase       string      `json:"phase"`
	Path        string      `json:"path,omitempty"`
	CallerClass CallerClass `json:"caller_class,omitempty"`
	PrincipalID string      `json:"principal_id,omitempty"`
	GrantID     string      `json:"grant_id,omitempty"`
	Generation  uint64      `json:"grant_generation"`
	Digest      string      `json:"digest,omitempty"`
	Committed   bool        `json:"committed"`
}

func (a *runtimeStoreAdapter) AuditNativeFile(ctx context.Context, ev NativeFileAudit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return a.store.Update(func(tx *runtime.Tx) error {
		_, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamSystem, Source: runtime.SourceSystem, Kind: "native_file." + ev.Phase, At: time.Now(), Payload: string(payload)})
		return err
	})
}

type nativeFileGate struct {
	mu         sync.RWMutex // RLock for all in-flight file ops; Lock only for grant mutation, revocation, and close.
	writeMu    sync.Mutex   // Serializes mutating file ops (write/edit/apply_edits) without blocking concurrent readers.
	auditMu    sync.Mutex
	generation uint64
	closed     bool
	audit      NativeFileAuditStore
	trust      NativeFileTrustStore
	redact     func(string) string
}

func newNativeFileGate(audit NativeFileAuditStore, trust NativeFileTrustStore) *nativeFileGate {
	return &nativeFileGate{audit: audit, trust: trust}
}

func nativeFileClass(class CallerClass) bool {
	return class == CallerRemoteAI || class == CallerLocalMCP
}

func boundNativeFilePath(path string) string {
	if len(path) > 1024 {
		path = path[:1024]
		for !utf8.ValidString(path) {
			path = path[:len(path)-1]
		}
	}
	return path
}

func (g *nativeFileGate) liveGrant(class CallerClass, principalID string) (*NativeFileGrant, error) {
	g.auditMu.Lock()
	defer g.auditMu.Unlock()
	return g.trust.LiveNativeFileGrant(class, principalID)
}

func (g *nativeFileGate) effectiveLiveGrant(class CallerClass, principalID string) (*NativeFileGrant, error) {
	g.auditMu.Lock()
	defer g.auditMu.Unlock()
	grant, err := g.trust.LiveNativeFileGrant(class, principalID)
	if err != nil || grant != nil {
		return grant, err
	}
	if class == CallerRemoteAI && principalID != PrincipalAllRemote {
		return g.trust.LiveNativeFileGrant(CallerRemoteAI, PrincipalAllRemote)
	}
	return nil, nil
}

func (g *nativeFileGate) record(ctx context.Context, op, phase, path string, class CallerClass, principalID, grantID, digest string, committed bool) error {
	if g.audit == nil {
		return errors.New("native file audit unavailable")
	}
	if g.redact != nil {
		path = g.redact(path)
	}
	ev := NativeFileAudit{Operation: op, Phase: phase, Path: boundNativeFilePath(path), CallerClass: class, PrincipalID: principalID, GrantID: grantID, Generation: g.generation, Digest: digest, Committed: committed}
	g.auditMu.Lock()
	defer g.auditMu.Unlock()
	return g.audit.AuditNativeFile(ctx, ev)
}

func (g *nativeFileGate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	g.generation++
}
