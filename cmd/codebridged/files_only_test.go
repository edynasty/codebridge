package main

import (
	"github.com/edynasty/codebridge/internal/daemon"
	"os"
	"path/filepath"
	"testing"
)

func TestFilesOnlyRejectsLegacyAndEscapingPaths(t *testing.T) {
	base := t.TempDir()
	cfg := daemon.DefaultConfig()
	cfg.DataDir = base
	cfg.RunDir = filepath.Join(base, "run")
	cfg.LogFile = ""
	cfg.DerivePaths(map[string]bool{})
	if err := validateFilesOnlyPaths(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeDB = filepath.Join(filepath.Dir(base), "outside.db")
	if err := validateFilesOnlyPaths(cfg); err == nil {
		t.Fatal("accepted escaping database")
	}
	cfg.DerivePaths(map[string]bool{})
	legacy := daemon.DefaultConfig().DataDir
	cfg.DataDir = legacy
	if err := validateFilesOnlyPaths(cfg); err == nil {
		t.Fatal("accepted legacy data directory")
	}
	cfg.DataDir = base
	cfg.RuntimeDB = filepath.Join(base, "alias", "runtime.db")
	if err := os.Symlink(filepath.Dir(base), filepath.Join(base, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := validateFilesOnlyPaths(cfg); err == nil {
		t.Fatal("accepted symlink escape")
	}
}
