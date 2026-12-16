//go:build !windows

package projectops

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestNativeFilesSpecialUnixFiles(t *testing.T) {
	s, name := nativeFixture(t, "readonly")
	ctx := context.Background()
	fifo := filepath.Join(filepath.Dir(name), "fifo")
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	for _, special := range []string{fifo, "/dev/null"} {
		if _, err := s.Read(ctx, special, 0, 0); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("special read %s: %v", special, err)
		}
		if _, err := s.Write(ctx, special, "bad", digest(nil)); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("special write %s: %v", special, err)
		}
	}
	nativeAssertNoTemps(t, filepath.Dir(name))
}
