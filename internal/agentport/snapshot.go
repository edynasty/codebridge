package agentport

import (
	"context"
	"errors"
)

// SessionSnapshot fences pagination against changes to the native authority.
// Revision is opaque and must not be interpreted as a native path or identifier.
type SessionSnapshot struct {
	Page     SessionPage
	Revision string
}

// SnapshotHistory is optional; the original History interface remains unchanged.
type SnapshotHistory interface {
	ReadSessionSnapshot(context.Context, SessionRef, int64, int, string) (SessionSnapshot, error)
}

var (
	ErrHistoryChanged     = errors.New("native history changed")
	ErrHistoryUnavailable = errors.New("native history unavailable")
	ErrHistoryUnsafe      = errors.New("native history unsafe")
)
