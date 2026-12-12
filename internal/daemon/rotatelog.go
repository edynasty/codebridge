package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// DefaultRotatingLogMaxBytes bounds a single active log file before rotating it
// to "<path>.1" (keeping at most ~2x this size on disk).
const DefaultRotatingLogMaxBytes int64 = 10 * 1024 * 1024 // 10 MiB

// RotatingLogWriter is a concurrency-safe size-bounded file writer that rotates
// to "<path>.1" with 0600 permissions whenever appending would exceed maxBytes.
type RotatingLogWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	size     int64
	file     *os.File
}

// NewRotatingLogWriter opens path for appending, rotating it first if it is
// already at or above maxBytes.
func NewRotatingLogWriter(path string, maxBytes int64) (*RotatingLogWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	if maxBytes <= 0 {
		maxBytes = DefaultRotatingLogMaxBytes
	}
	if info, err := os.Stat(path); err == nil && info.Size() >= maxBytes {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	var curSize int64
	if info, err := f.Stat(); err == nil {
		curSize = info.Size()
	}
	return &RotatingLogWriter{
		path:     path,
		maxBytes: maxBytes,
		size:     curSize,
		file:     f,
	}, nil
}

func (w *RotatingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		_ = w.file.Close()
		_ = os.Rename(w.path, w.path+".1")
		f, err := os.OpenFile(w.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			w.file = nil
			return 0, err
		}
		_ = os.Chmod(w.path, 0o600)
		w.file = f
		w.size = 0
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *RotatingLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}
