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
type NativeFileAudit struct {
	Operation   string      `json:"operation"`
	Phase       string      `json:"phase"`
	Path        string      `json:"path,omitempty"`
	CallerClass CallerClass `json:"caller_class,omitempty"`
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
	mu         sync.Mutex
	grants     map[CallerClass]bool
	generation uint64
	closed     bool
	audit      NativeFileAuditStore
	redact     func(string) string
}

func newNativeFileGate(audit NativeFileAuditStore) *nativeFileGate {
	return &nativeFileGate{grants: map[CallerClass]bool{CallerRemoteAI: false, CallerLocalMCP: false}, audit: audit}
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
func (g *nativeFileGate) record(ctx context.Context, op, phase, path string, class CallerClass, digest string, committed bool) error {
	if g.audit == nil {
		return errors.New("native file audit unavailable")
	}
	if g.redact != nil {
		path = g.redact(path)
	}
	return g.audit.AuditNativeFile(ctx, NativeFileAudit{Operation: op, Phase: phase, Path: boundNativeFilePath(path), CallerClass: class, Generation: g.generation, Digest: digest, Committed: committed})
}
func (g *nativeFileGate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	for class := range g.grants {
		g.grants[class] = false
	}
	g.generation++
}
