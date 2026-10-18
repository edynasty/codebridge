package projectops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeFindAndGrepWorkflow(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	if err := os.MkdirAll(filepath.Join(root, "src", "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"README.md":                 "CodeBridge native tools\n",
		"src/main.go":               "package main\n// NativeNeedle\n",
		"src/nested/helper_test.go": "package nested\n// nativeneedle\n",
		"src/ignored.txt":           "other\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scoped := NewScopedNativeFiles(func(path string) bool {
		return path == root || len(path) > len(root) && path[:len(root)+1] == root+string(filepath.Separator)
	})
	found, err := scoped.Find(context.Background(), root, "**/*.go", 100)
	if err != nil || len(found.Entries) != 2 || found.Entries[0] != "src/main.go" || found.Entries[1] != "src/nested/helper_test.go" {
		t.Fatalf("find: %+v %v", found, err)
	}
	matches, err := scoped.Grep(context.Background(), root, "NativeNeedle", "**/*.go", true, false, 1, 100)
	if err != nil || len(matches.Matches) != 2 || matches.Matches[0].Line != 2 || matches.Matches[0].Path != "src/main.go" {
		t.Fatalf("grep: %+v %v", matches, err)
	}
	literal, err := scoped.Grep(context.Background(), root, "// NativeNeedle", "src/*.go", false, true, 0, 1)
	if err != nil || len(literal.Matches) != 1 {
		t.Fatalf("literal grep: %+v %v", literal, err)
	}
}
func TestNativeSearchRejectsScopeEscapeAndSkipsSymlinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("forbidden needle"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	scoped := NewScopedNativeFiles(func(path string) bool {
		return path == root || len(path) > len(root) && path[:len(root)+1] == root+string(filepath.Separator)
	})
	if _, err := scoped.Find(context.Background(), outside, "*", 10); !errors.Is(err, ErrPermission) {
		t.Fatalf("outside find: %v", err)
	}
	found, err := scoped.Find(context.Background(), root, "**/*", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range found.Entries {
		if entry == "escape/secret.txt" {
			t.Fatal("find followed directory symlink")
		}
	}
	matches, err := scoped.Grep(context.Background(), root, "forbidden", "", false, false, 0, 100)
	if err != nil || len(matches.Matches) != 0 {
		t.Fatalf("grep followed directory symlink: %+v %v", matches, err)
	}
}
