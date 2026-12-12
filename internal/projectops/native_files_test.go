package projectops

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

func nativeFixture(t *testing.T, content string) (*NativeFiles, string) {
	t.Helper()
	name := filepath.Join(t.TempDir(), "text")
	if err := os.WriteFile(name, []byte(content), 0640); err != nil {
		t.Fatal(err)
	}
	return NewNativeFiles(), name
}

func nativeAssertContent(t *testing.T, name, want string) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("content = %q, want %q", data, want)
	}
}

func nativeAssertNoTemps(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".codebridge-") {
			t.Fatalf("temporary file remains: %s", entry.Name())
		}
	}
}

func TestNativeFilesStandaloneWorkflow(t *testing.T) {
	ctx := context.Background()
	s, name := nativeFixture(t, "hello world")
	read, err := s.Read(ctx, name, 0, 0)
	if err != nil || read.Content != "hello world" || read.Digest != digest([]byte("hello world")) || !read.EOF {
		t.Fatalf("read: %+v %v", read, err)
	}
	edit, err := s.Edit(ctx, name, "world", "native", read.Digest)
	if err != nil || !edit.Committed || edit.Created || edit.PreviousDigest != read.Digest {
		t.Fatalf("edit: %+v %v", edit, err)
	}
	again, err := s.Read(ctx, name, 0, 0)
	if err != nil || again.Content != "hello native" || again.Digest != edit.Digest {
		t.Fatalf("read after edit: %+v %v", again, err)
	}
	info, err := os.Stat(name)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("mode: %v %v", info, err)
	}
	createdPath := filepath.Join(filepath.Dir(name), "new")
	created, err := s.Write(ctx, createdPath, "", "")
	if err != nil || !created.Created || !created.Committed || created.Digest != digest(nil) {
		t.Fatalf("create: %+v %v", created, err)
	}
	if _, err := s.Write(ctx, createdPath, "overwrite", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("create overwrite: %v", err)
	}
	page, err := s.List(ctx, filepath.Dir(name), 0, 1)
	if err != nil || page.EOF || page.NextOffset != 1 || len(page.Entries) != 1 || page.Entries[0].Kind != "file" {
		t.Fatalf("first list: %+v %v", page, err)
	}
	first := page.Entries[0].Name
	page, err = s.List(ctx, filepath.Dir(name), page.NextOffset, 1)
	if err != nil || !page.EOF || page.NextOffset != 2 || len(page.Entries) != 1 || page.Entries[0].Kind != "file" {
		t.Fatalf("second list: %+v %v", page, err)
	}
	names := map[string]bool{first: true, page.Entries[0].Name: true}
	if len(names) != 2 || !names["new"] || !names["text"] {
		t.Fatalf("pagination lost or repeated entries: %v", names)
	}
	deleted, err := s.Edit(ctx, name, "hello native", "", again.Digest)
	if err != nil || !deleted.Committed {
		t.Fatalf("empty replacement: %+v %v", deleted, err)
	}
	nativeAssertContent(t, name, "")
}

func TestNativeFilesSameDigestSingleWinner(t *testing.T) {
	s, name := nativeFixture(t, "before")
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, text := range []string{"one", "two"} {
		wg.Add(1)
		go func(text string) {
			defer wg.Done()
			<-start
			_, err := s.Write(context.Background(), name, text, digest([]byte("before")))
			results <- err
		}(text)
	}
	close(start)
	wg.Wait()
	close(results)
	wins, conflicts := 0, 0
	for err := range results {
		if err == nil {
			wins++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("winners=%d conflicts=%d", wins, conflicts)
	}
	nativeAssertNoTemps(t, filepath.Dir(name))
}

func TestNativeFilesConflictsNeverMutate(t *testing.T) {
	s, name := nativeFixture(t, "aaa")
	ctx := context.Background()
	for _, tc := range []struct{ old, expected string }{{"aa", digest([]byte("aaa"))}, {"missing", digest([]byte("aaa"))}, {"a", digest([]byte("stale"))}} {
		if _, err := s.Edit(ctx, name, tc.old, "replacement", tc.expected); !errors.Is(err, ErrConflict) {
			t.Fatalf("edit conflict: %v", err)
		}
		nativeAssertContent(t, name, "aaa")
	}
	if _, err := s.Write(ctx, name, "replace", digest([]byte("stale"))); !errors.Is(err, ErrConflict) {
		t.Fatalf("write conflict: %v", err)
	}
	if _, err := s.Edit(ctx, name, "", "x", digest([]byte("aaa"))); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty old: %v", err)
	}
	nativeAssertNoTemps(t, filepath.Dir(name))
}

func TestNativeFilesWriteFailureAndCommittedUncertainty(t *testing.T) {
	s, name := nativeFixture(t, "before")
	s.writeTemp = func(f *os.File, data []byte) error {
		if _, err := f.Write(data[:1]); err != nil {
			return err
		}
		return io.ErrShortWrite
	}
	result, err := s.Write(context.Background(), name, "after", digest([]byte("before")))
	if !errors.Is(err, ErrUnavailable) || result.Committed {
		t.Fatalf("write failure: %+v %v", result, err)
	}
	nativeAssertContent(t, name, "before")
	nativeAssertNoTemps(t, filepath.Dir(name))
	s.writeTemp = nil
	s.syncDir = func(*os.File) error { return unix.EIO }
	result, err = s.Write(context.Background(), name, "after", digest([]byte("before")))
	if !errors.Is(err, ErrCommitUncertain) || !result.Committed || result.Digest != digest([]byte("after")) {
		t.Fatalf("committed failure: %+v %v", result, err)
	}
	nativeAssertContent(t, name, "after")
	nativeAssertNoTemps(t, filepath.Dir(name))
	result, err = s.Write(context.Background(), filepath.Join(filepath.Dir(name), "created"), "new", "")
	if !errors.Is(err, ErrCommitUncertain) || !result.Committed || !result.Created {
		t.Fatalf("committed create: %+v %v", result, err)
	}
	nativeAssertContent(t, filepath.Join(filepath.Dir(name), "created"), "new")
	nativeAssertNoTemps(t, filepath.Dir(name))
}

func TestNativeFilesRecheckExternalReplacement(t *testing.T) {
	s, name := nativeFixture(t, "before")
	s.writeTemp = func(f *os.File, data []byte) error {
		if _, err := f.Write(data); err != nil {
			return err
		}
		// Install a same-digest different inode while the publication is staged.
		other := name + "-other"
		if err := os.WriteFile(other, []byte("before"), 0640); err != nil {
			return err
		}
		return os.Rename(other, name)
	}
	if _, err := s.Write(context.Background(), name, "after", digest([]byte("before"))); !errors.Is(err, ErrConflict) {
		t.Fatalf("inode replacement: %v", err)
	}
	nativeAssertContent(t, name, "before")
	nativeAssertNoTemps(t, filepath.Dir(name))
}

func TestNativeFilesFullAuthorityAndSymlinks(t *testing.T) {
	ctx := context.Background()
	s := NewNativeFiles()
	outside := t.TempDir()
	sensitive := filepath.Join(outside, ".ssh")
	if err := os.Mkdir(sensitive, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(sensitive, "id_ed25519")
	if err := os.WriteFile(name, []byte("ordinary test text"), 0600); err != nil {
		t.Fatal(err)
	}
	aliasDir := filepath.Join(t.TempDir(), "outside")
	if err := os.Symlink(outside, aliasDir); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "file")
	if err := os.Symlink(name, alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{name, alias, filepath.Join(aliasDir, ".ssh", "id_ed25519")} {
		read, err := s.Read(ctx, path, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Write(ctx, path, "ordinary test text", read.Digest); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Lstat(alias); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("alias replaced: %v %v", info, err)
	}
	if _, err := s.Write(ctx, filepath.Join(aliasDir, "created"), "created", ""); err != nil {
		t.Fatal(err)
	}
	nativeAssertContent(t, filepath.Join(outside, "created"), "created")
	if _, err := s.List(ctx, aliasDir, 0, 0); err != nil {
		t.Fatal(err)
	}
	// System temporary paths include /tmp -> /private/tmp on macOS.
	if _, err := s.List(ctx, os.TempDir(), 0, 1); err != nil {
		t.Fatal(err)
	}
}

func TestScopedNativeFilesRejectResolvedSymlinkEscape(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	outsideFile := filepath.Join(outside, "secret")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(outsideFile, link); err != nil {
		t.Fatal(err)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	permit := func(path string) bool {
		return path == realRoot || strings.HasPrefix(path, realRoot+string(filepath.Separator))
	}
	s := NewScopedNativeFiles(permit)
	if _, err := s.Read(context.Background(), link, 0, 0); !errors.Is(err, ErrPermission) {
		t.Fatalf("scoped read escape: %v", err)
	}
	if _, err := s.List(context.Background(), filepath.Join(root, "..", filepath.Base(outside)), 0, 1); !errors.Is(err, ErrPermission) {
		t.Fatalf("scoped list escape: %v", err)
	}
	if _, err := s.Write(context.Background(), filepath.Join(root, "created"), "ok", ""); err != nil {
		t.Fatalf("scoped in-root create: %v", err)
	}
}

func TestNativeFilesSpecialFilesAndPermissions(t *testing.T) {
	s, name := nativeFixture(t, "readonly")
	ctx := context.Background()
	if err := os.Chmod(name, 0444); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(ctx, name, "bypass", digest([]byte("readonly"))); !errors.Is(err, ErrPermission) {
		t.Fatalf("readonly overwrite: %v", err)
	}
	nativeAssertContent(t, name, "readonly")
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

func TestNativeFilesInvalidTextAndBounds(t *testing.T) {
	s, name := nativeFixture(t, "éx")
	ctx := context.Background()
	for _, tc := range []struct {
		offset int64
		limit  int
	}{{-1, 0}, {1, 0}, {0, 1}, {4, 0}, {0, MaxReadBytes + 1}, {0, -1}} {
		if _, err := s.Read(ctx, name, tc.offset, tc.limit); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("bounds %+v: %v", tc, err)
		}
	}
	read, err := s.Read(ctx, name, 0, 2)
	if err != nil || read.Content != "é" || read.NextOffset != 2 || read.EOF {
		t.Fatalf("UTF8 page: %+v %v", read, err)
	}
	for _, text := range []string{string([]byte{0xff}), "zero\x00byte", strings.Repeat("x", MaxFileBytes+1)} {
		if _, err := s.Write(ctx, name, text, digest([]byte("éx"))); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("invalid write: %v", err)
		}
	}
	if _, err := s.Write(ctx, name, "x", "not-a-digest"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("digest: %v", err)
	}
	if _, err := s.Read(ctx, "relative", 0, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("relative: %v", err)
	}
	if err := os.WriteFile(name, []byte{0xff}, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(ctx, name, 0, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("binary: %v", err)
	}
	if err := os.WriteFile(name, []byte(strings.Repeat("x", MaxFileBytes+1)), 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(ctx, name, 0, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("oversize: %v", err)
	}
	for _, tc := range []struct{ offset, limit int }{{-1, 0}, {0, 1001}, {0, -1}, {999, 1}} {
		if _, err := s.List(ctx, filepath.Dir(name), tc.offset, tc.limit); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("list bounds: %v", err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Write(cancelled, name, "cancelled", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestNativeFilesPinnedParentCannotWriteThroughReplacement(t *testing.T) {
	ctx := context.Background()
	outer := t.TempDir()
	dir := filepath.Join(outer, "parent")
	moved := filepath.Join(outer, "moved")
	other := filepath.Join(outer, "other")
	for _, path := range []string{dir, other} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "file"), []byte("before"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := NewNativeFiles()
	s.writeTemp = func(f *os.File, data []byte) error {
		if _, err := f.Write(data); err != nil {
			return err
		}
		if err := os.Rename(dir, moved); err != nil {
			return err
		}
		return os.Symlink(other, dir)
	}
	result, err := s.Write(ctx, filepath.Join(dir, "file"), "after", digest([]byte("before")))
	if err != nil || !result.Committed {
		t.Fatalf("pinned write: %+v %v", result, err)
	}
	nativeAssertContent(t, filepath.Join(moved, "file"), "after")
	nativeAssertContent(t, filepath.Join(other, "file"), "before")
	nativeAssertNoTemps(t, moved)
}

func TestNativeFilesFinalSymlinkReplacementNeverFollowed(t *testing.T) {
	s, name := nativeFixture(t, "before")
	other := filepath.Join(t.TempDir(), "untouched")
	if err := os.WriteFile(other, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	s.writeTemp = func(f *os.File, data []byte) error {
		if _, err := f.Write(data); err != nil {
			return err
		}
		if err := os.Remove(name); err != nil {
			return err
		}
		return os.Symlink(other, name)
	}
	result, err := s.Write(context.Background(), name, "after", digest([]byte("before")))
	if !errors.Is(err, ErrInvalidInput) || result.Committed {
		t.Fatalf("symlink swap: %+v %v", result, err)
	}
	nativeAssertContent(t, other, "outside")
	if info, err := os.Lstat(name); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink overwritten: %v %v", info, err)
	}
	nativeAssertNoTemps(t, filepath.Dir(name))
}

func TestScopedNativeFilesEnsureParentDirSafety(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "allowed")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(allowed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	realAllowed, err := filepath.EvalSymlinks(allowed)
	if err != nil {
		t.Fatal(err)
	}
	s := NewScopedNativeFiles(func(canonical string) bool {
		return canonical == realAllowed || strings.HasPrefix(canonical, realAllowed+string(filepath.Separator))
	})

	// 1. Creates nested missing directories inside approved root.
	nested := filepath.Join(allowed, "docs", "reviews", "2026", "audit.json")
	if err := s.ValidateCreateTarget(nested); err != nil {
		t.Fatalf("ValidateCreateTarget nested: %v", err)
	}
	created, err := s.EnsureParentDir(context.Background(), nested)
	if err != nil {
		t.Fatalf("EnsureParentDir nested: %v", err)
	}
	if len(created) != 3 {
		t.Fatalf("expected 3 created dirs, got %v", created)
	}
	if _, err := s.Write(context.Background(), nested, `{"ok":true}`, ""); err != nil {
		t.Fatalf("Write after EnsureParentDir: %v", err)
	}

	// 2. Rejects symlink pointing outside approved root.
	escapeLink := filepath.Join(allowed, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Fatal(err)
	}
	escapeTarget := filepath.Join(escapeLink, "sub", "evil.txt")
	if err := s.ValidateCreateTarget(escapeTarget); !errors.Is(err, ErrPermission) {
		t.Fatalf("expected ErrPermission on symlink escape, got %v", err)
	}
	if _, err := s.EnsureParentDir(context.Background(), escapeTarget); !errors.Is(err, ErrPermission) {
		t.Fatalf("EnsureParentDir symlink escape = %v, want ErrPermission", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "sub")); !os.IsNotExist(err) {
		t.Fatalf("directory created outside root via symlink: %v", err)
	}

	// 3. Rejects dangling symlink ancestor.
	dangling := filepath.Join(allowed, "dangling")
	if err := os.Symlink(filepath.Join(outside, "missing"), dangling); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateCreateTarget(filepath.Join(dangling, "sub", "x.txt")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable on dangling ancestor, got %v", err)
	}

	// 4. Rejects regular file used as parent directory.
	regFile := filepath.Join(allowed, "plain.txt")
	if err := os.WriteFile(regFile, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateCreateTarget(filepath.Join(regFile, "child", "x.txt")); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when ancestor is regular file, got %v", err)
	}
}
