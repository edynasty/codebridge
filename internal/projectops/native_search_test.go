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

func TestNativeFindStaticPrefixPruningAndDepthBounds(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	outside, _ = filepath.EvalSymlinks(outside)

	for _, rel := range []string{
		"docs/reviews/run1/top.md",
		"docs/reviews/run1/deep/nested.md",
		"docs/other.md",
		".git/config",
	} {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("ok\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "leak.md"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	scoped := NewScopedNativeFiles(func(path string) bool {
		return path == root || len(path) > len(root) && path[:len(root)+1] == root+string(filepath.Separator)
	})
	ctx := context.Background()

	// Depth-1 glob under static prefix must return direct children (file + subdir) only.
	shallow, err := scoped.Find(ctx, root, "docs/reviews/run1/*", 100)
	if err != nil {
		t.Fatalf("shallow find: %v", err)
	}
	if len(shallow.Entries) != 2 || shallow.Entries[0] != "docs/reviews/run1/deep/" || shallow.Entries[1] != "docs/reviews/run1/top.md" {
		t.Fatalf("shallow find entries = %v", shallow.Entries)
	}

	// Recursive glob under static prefix includes nested files.
	recursive, err := scoped.Find(ctx, root, "docs/reviews/run1/**/*.md", 100)
	if err != nil {
		t.Fatalf("recursive find: %v", err)
	}
	if len(recursive.Entries) != 2 || recursive.Entries[0] != "docs/reviews/run1/deep/nested.md" || recursive.Entries[1] != "docs/reviews/run1/top.md" {
		t.Fatalf("recursive find entries = %v", recursive.Entries)
	}

	// Literal file and literal directory both match cleanly.
	exactFile, err := scoped.Find(ctx, root, "docs/reviews/run1/top.md", 100)
	if err != nil || len(exactFile.Entries) != 1 || exactFile.Entries[0] != "docs/reviews/run1/top.md" {
		t.Fatalf("exact file find: %+v %v", exactFile, err)
	}
	exactDir, err := scoped.Find(ctx, root, "docs/reviews/run1", 100)
	if err != nil || len(exactDir.Entries) != 1 || exactDir.Entries[0] != "docs/reviews/run1/" {
		t.Fatalf("exact dir find: %+v %v", exactDir, err)
	}

	// Non-existent prefix, symlinked prefix, and .git prefix all return empty safely.
	for _, pat := range []string{"wt/nonexistent/*", "escape/*", ".git/*"} {
		res, err := scoped.Find(ctx, root, pat, 100)
		if err != nil || len(res.Entries) != 0 {
			t.Fatalf("find(%q) = %+v %v, want empty", pat, res, err)
		}
	}
}
