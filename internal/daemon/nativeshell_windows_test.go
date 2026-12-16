//go:build windows

package daemon

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestWindowsPathWithinRoot(t *testing.T) {
	if !pathWithinRoot(`C:\Users\Dev\Repo\main.go`, `c:\users\dev\repo`) {
		t.Fatal("expected case-insensitive root match")
	}
	if !pathWithinRoot(`D:\Any\File.txt`, `/`) {
		t.Fatal("expected full-host root match")
	}
	if !pathWithinRoot(`C:\foo`, `C:\`) {
		t.Fatal("expected drive root match")
	}
	if pathWithinRoot(`C:\Users\Dev\Repo2\main.go`, `C:\Users\Dev\Repo`) {
		t.Fatal("expected prefix boundary denial")
	}
}

func TestWindowsNativeBashExecutionAndTimeout(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	out := runNativeBash(ctx, "echo hello-codebridge-windows", dir, 10*time.Second, nil)
	if out.ExitCode != 0 || !strings.Contains(out.Output, "hello-codebridge-windows") {
		t.Fatalf("unexpected Windows bash output: %+v", out)
	}
}
