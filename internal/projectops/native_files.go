package projectops

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

var (
	ErrInvalidInput    = errors.New("projectops: invalid input")
	ErrPermission      = errors.New("projectops: permission denied")
	ErrUnavailable     = errors.New("projectops: filesystem unavailable")
	ErrCommitUncertain = errors.New("projectops: publication committed; durability uncertain")
)

// NativeFiles uses the process filesystem identity, not Project authority. The
// caller must authenticate and authorize every operation before entering here.
// Mutations are serialized within this instance. External writers are checked
// immediately before publication, but POSIX rename is not an inode CAS: an
// external replacement between that check and rename cannot be excluded.
type NativeFiles struct {
	mu sync.Mutex
	// authorize evaluates the canonical path after symlink resolution and before
	// any bytes or directory entries are read or changed. Nil preserves the
	// caller-authorized legacy constructor.
	authorize func(string) bool
	// Optional internal fault seams; nil uses real filesystem operations.
	writeTemp func(*os.File, []byte) error
	syncDir   func(*os.File) error
}

func NewNativeFiles() *NativeFiles { return &NativeFiles{} }

// NewScopedNativeFiles enforces a canonical-path scope inside the filesystem
// operation, after nativePath resolves symlinks. This prevents a lexically
// in-scope symlink from escaping an owner-approved root.
func NewScopedNativeFiles(authorize func(string) bool) *NativeFiles {
	return &NativeFiles{authorize: authorize}
}

func (s *NativeFiles) authorized(real string) bool {
	return s.authorize == nil || s.authorize(real)
}

type NativeMutation struct {
	Path           string `json:"path"`
	Digest         string `json:"digest"`
	PreviousDigest string `json:"previous_digest,omitempty"`
	Created        bool   `json:"created"`
	Committed      bool   `json:"committed"`
}

type NativeEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type NativeList struct {
	Path       string        `json:"path"`
	Entries    []NativeEntry `json:"entries"`
	NextOffset int           `json:"next_offset"`
	EOF        bool          `json:"eof"`
}

func nativeError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return fs.ErrNotExist
	case errors.Is(err, unix.ENOTDIR):
		return ErrInvalidInput
	case errors.Is(err, fs.ErrPermission), errors.Is(err, unix.EROFS):
		return ErrPermission
	default:
		return ErrUnavailable
	}
}

func (s *NativeFiles) resolveCreateTarget(name string) (string, []string, string, error) {
	if !filepath.IsAbs(name) || strings.ContainsRune(name, 0) || !utf8.ValidString(name) {
		return "", nil, "", ErrInvalidInput
	}
	clean := filepath.Clean(name)
	if clean == string(filepath.Separator) {
		return "", nil, "", ErrInvalidInput
	}
	if info, lerr := os.Lstat(clean); lerr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			if _, serr := filepath.EvalSymlinks(clean); serr != nil {
				return "", nil, "", ErrUnavailable
			}
		}
	} else if !errors.Is(lerr, fs.ErrNotExist) {
		return "", nil, "", nativeError(lerr)
	}

	parentDir := filepath.Dir(clean)
	var reversed []string
	cur := parentDir
	for {
		_, lerr := os.Lstat(cur)
		if lerr == nil {
			break
		}
		if !errors.Is(lerr, fs.ErrNotExist) {
			return "", nil, "", nativeError(lerr)
		}
		next := filepath.Dir(cur)
		if next == cur {
			return "", nil, "", ErrUnavailable
		}
		seg := filepath.Base(cur)
		if seg == "" || seg == "." || seg == ".." {
			return "", nil, "", ErrInvalidInput
		}
		reversed = append(reversed, seg)
		cur = next
	}

	realAncestor, err := filepath.EvalSymlinks(cur)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, "", ErrUnavailable
		}
		return "", nil, "", nativeError(err)
	}
	st, err := os.Stat(realAncestor)
	if err != nil {
		return "", nil, "", nativeError(err)
	}
	if !st.IsDir() {
		return "", nil, "", ErrInvalidInput
	}

	missing := make([]string, len(reversed))
	for i := range reversed {
		missing[i] = reversed[len(reversed)-1-i]
	}

	walk := realAncestor
	for _, seg := range missing {
		walk = filepath.Join(walk, seg)
		if !s.authorized(walk) {
			return "", nil, "", ErrPermission
		}
	}
	canonicalTarget := filepath.Join(walk, filepath.Base(clean))
	if !s.authorized(canonicalTarget) {
		return "", nil, "", ErrPermission
	}
	return realAncestor, missing, canonicalTarget, nil
}

// ValidateCreateTarget checks that creating a new file at name (including any
// missing ancestor directories) stays strictly inside the authorized canonical
// roots without traversing dangling symlinks or non-directory ancestors.
func (s *NativeFiles) ValidateCreateTarget(name string) error {
	_, _, _, err := s.resolveCreateTarget(name)
	return err
}

// EnsureParentDir safely creates missing parent directories for name inside
// authorized roots using O_NOFOLLOW directory descriptors and unix.Mkdirat.
// It returns the canonical paths of directories actually created (top-down).
func (s *NativeFiles) EnsureParentDir(ctx context.Context, name string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	realAncestor, missing, _, err := s.resolveCreateTarget(name)
	if err != nil || len(missing) == 0 {
		return nil, err
	}
	current, err := nativeOpenDir(realAncestor)
	if err != nil {
		return nil, err
	}
	var created []string
	walk := realAncestor
	cleanupCreated := func() {
		for i := len(created) - 1; i >= 0; i-- {
			_ = os.Remove(created[i])
		}
	}
	for _, part := range missing {
		if err := ctx.Err(); err != nil {
			current.Close()
			cleanupCreated()
			return nil, err
		}
		walk = filepath.Join(walk, part)
		next, openErr := unix.Openat(int(current.Fd()), part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(openErr, unix.ENOENT) {
			mkErr := unix.Mkdirat(int(current.Fd()), part, 0o755)
			if mkErr == nil {
				created = append(created, walk)
				next, openErr = unix.Openat(int(current.Fd()), part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			} else if errors.Is(mkErr, unix.EEXIST) {
				next, openErr = unix.Openat(int(current.Fd()), part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			} else {
				openErr = mkErr
			}
		}
		current.Close()
		if openErr != nil {
			cleanupCreated()
			return nil, nativeError(openErr)
		}
		current = os.NewFile(uintptr(next), "native directory")
	}
	current.Close()
	return created, nil
}

func nativePath(name string, allowMissing bool) (string, error) {
	if !filepath.IsAbs(name) || strings.ContainsRune(name, 0) || !utf8.ValidString(name) {
		return "", ErrInvalidInput
	}
	name = filepath.Clean(name)
	real, err := filepath.EvalSymlinks(name)
	if err == nil {
		return real, nil
	}
	if !allowMissing || !errors.Is(err, fs.ErrNotExist) {
		return "", nativeError(err)
	}
	// A dangling final symlink is not an absent file eligible for creation.
	if _, e := os.Lstat(name); e == nil {
		return "", ErrUnavailable
	} else if !errors.Is(e, fs.ErrNotExist) {
		return "", nativeError(e)
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(name))
	if err != nil {
		return "", nativeError(err)
	}
	return filepath.Join(dir, filepath.Base(name)), nil
}

func nativeOpenDir(name string) (*os.File, error) {
	current, err := openDir("/")
	if err != nil {
		return nil, ErrUnavailable
	}
	for _, part := range strings.Split(strings.TrimPrefix(name, "/"), "/") {
		if part == "" {
			continue
		}
		fd, err := unix.Openat(int(current.Fd()), part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		current.Close()
		if err != nil {
			return nil, nativeError(err)
		}
		current = os.NewFile(uintptr(fd), "native directory")
	}
	return current, nil
}

func nativeParent(name string) (*os.File, string, error) {
	// Resolve ordinary symlinks first, then walk without following replacements.
	// Every effect below is relative to this pinned parent descriptor.
	dir, err := nativeOpenDir(filepath.Dir(name))
	if err != nil {
		return nil, "", err
	}
	return dir, filepath.Base(name), nil
}

type nativeSnapshot struct {
	data []byte
	info fs.FileInfo
}

func nativeSnapshotAt(dir *os.File, base string, writable bool) (nativeSnapshot, error) {
	// NONBLOCK avoids hanging on FIFOs; metadata is inspected before bytes.
	flags := unix.O_RDONLY | unix.O_NONBLOCK | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if writable {
		flags = unix.O_RDWR | unix.O_NONBLOCK | unix.O_NOFOLLOW | unix.O_CLOEXEC
	}
	var st unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), base, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nativeSnapshot{}, nativeError(err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return nativeSnapshot{}, ErrInvalidInput
	}
	// Atomic rename must not bypass a file's explicit read-only mode even if
	// the process is privileged or the containing directory permits writes.
	if writable && st.Mode&0222 == 0 {
		return nativeSnapshot{}, ErrPermission
	}
	fd, err := unix.Openat(int(dir.Fd()), base, flags, 0)
	if err != nil {
		return nativeSnapshot{}, nativeError(err)
	}
	f := os.NewFile(uintptr(fd), "native file")
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nativeSnapshot{}, nativeError(err)
	}
	if !info.Mode().IsRegular() {
		return nativeSnapshot{}, ErrInvalidInput
	}
	if writable && info.Mode().Perm()&0222 == 0 {
		return nativeSnapshot{}, ErrPermission
	}
	if writable {
		if err := nativeReplacementMetadata(f); err != nil {
			return nativeSnapshot{}, err
		}
	}
	if info.Size() > MaxFileBytes {
		return nativeSnapshot{}, ErrInvalidInput
	}
	data, err := readBounded(f, MaxFileBytes)
	if err != nil {
		return nativeSnapshot{}, ErrUnavailable
	}
	return nativeSnapshot{data: data, info: info}, nil
}

func (s *NativeFiles) Read(ctx context.Context, name string, offset int64, limit int) (ReadResult, error) {
	return s.ReadFiltered(ctx, name, offset, limit, nil)
}

// ReadFiltered filters one bounded snapshot before egress. Digest and page
// boundaries describe original source bytes; filter must preserve byte length.
func (s *NativeFiles) ReadFiltered(ctx context.Context, name string, offset int64, limit int, filter func([]byte)) (ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return ReadResult{}, err
	}
	if limit == 0 {
		limit = MaxReadBytes
	}
	if offset < 0 || limit < 1 || limit > MaxReadBytes {
		return ReadResult{}, ErrInvalidInput
	}
	real, err := nativePath(name, false)
	if err != nil {
		return ReadResult{}, err
	}
	if !s.authorized(real) {
		return ReadResult{}, ErrPermission
	}
	dir, base, err := nativeParent(real)
	if err != nil {
		return ReadResult{}, err
	}
	defer dir.Close()
	snap, err := nativeSnapshotAt(dir, base, false)
	if err != nil {
		return ReadResult{}, err
	}
	data := snap.data
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || offset > int64(len(data)) {
		return ReadResult{}, ErrInvalidInput
	}
	if offset < int64(len(data)) && !utf8.RuneStart(data[offset]) {
		return ReadResult{}, ErrInvalidInput
	}
	end := min(int64(len(data)), offset+int64(limit))
	for end < int64(len(data)) && end > offset && !utf8.RuneStart(data[end]) {
		end--
	}
	if end == offset && offset < int64(len(data)) {
		return ReadResult{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return ReadResult{}, err
	}
	sourceDigest := digest(data)
	if filter != nil {
		filter(data)
	}
	return ReadResult{Path: real, Content: string(data[offset:end]), Digest: sourceDigest, Size: int64(len(data)), NextOffset: end, EOF: end == int64(len(data))}, nil
}

func nativeDigestValid(expected string) bool {
	if len(expected) != 64 {
		return false
	}
	_, err := hex.DecodeString(expected)
	return err == nil
}

func (s *NativeFiles) Write(ctx context.Context, name, content, expectedDigest string) (NativeMutation, error) {
	if len(content) > MaxFileBytes || !validText(content) || (expectedDigest != "" && !nativeDigestValid(expectedDigest)) {
		return NativeMutation{}, ErrInvalidInput
	}
	return s.mutate(ctx, name, expectedDigest, func(_ []byte) ([]byte, error) { return []byte(content), nil })
}

func (s *NativeFiles) Edit(ctx context.Context, name, oldText, newText, expectedDigest string) (NativeMutation, error) {
	if oldText == "" || !nativeDigestValid(expectedDigest) || len(oldText) > MaxFileBytes || len(newText) > MaxFileBytes || !validText(oldText) || !validText(newText) {
		return NativeMutation{}, ErrInvalidInput
	}
	return s.mutate(ctx, name, expectedDigest, func(data []byte) ([]byte, error) {
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, ErrInvalidInput
		}
		// Count overlapping occurrences too: "aa" in "aaa" is ambiguous.
		first := bytes.Index(data, []byte(oldText))
		if first < 0 || bytes.Contains(data[first+1:], []byte(oldText)) {
			return nil, ErrConflict
		}
		if len(data)-len(oldText)+len(newText) > MaxFileBytes {
			return nil, ErrInvalidInput
		}
		return []byte(strings.Replace(string(data), oldText, newText, 1)), nil
	})
}

func (s *NativeFiles) mutate(ctx context.Context, name, expected string, transform func([]byte) ([]byte, error)) (NativeMutation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return NativeMutation{}, err
	}
	real, err := nativePath(name, expected == "")
	if err != nil {
		if expected != "" && errors.Is(err, fs.ErrNotExist) {
			err = ErrConflict
		}
		return NativeMutation{}, err
	}
	if !s.authorized(real) {
		return NativeMutation{}, ErrPermission
	}
	dir, base, err := nativeParent(real)
	if err != nil {
		return NativeMutation{}, err
	}
	defer dir.Close()
	before, err := nativeSnapshotAt(dir, base, expected != "")
	created := errors.Is(err, fs.ErrNotExist)
	if expected == "" {
		if !created {
			if err == nil {
				err = ErrConflict
			}
			return NativeMutation{}, err
		}
	} else {
		if created {
			return NativeMutation{}, ErrConflict
		}
		if err != nil {
			return NativeMutation{}, err
		}
		if digest(before.data) != expected {
			return NativeMutation{}, ErrConflict
		}
	}
	data, err := transform(before.data)
	if err != nil {
		return NativeMutation{}, err
	}
	mode := fs.FileMode(0644)
	if !created {
		mode = before.info.Mode() & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
	}
	result := NativeMutation{Path: real, Digest: digest(data), PreviousDigest: expected, Created: created}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := nativeSnapshotAt(dir, base, !created)
		if created {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err == nil {
				return ErrConflict
			}
			return err
		}
		if errors.Is(err, fs.ErrNotExist) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if !os.SameFile(before.info, current.info) || before.info.Mode() != current.info.Mode() || digest(current.data) != expected {
			return ErrConflict
		}
		return nil
	}
	committed, err := s.publish(dir, base, data, mode, before.info, created, check)
	result.Committed = committed
	if err != nil && !committed {
		return NativeMutation{}, err
	}
	return result, err
}

// replaceFile cannot be used here: it has no prepublication CAS check and its
// post-rename errors do not distinguish a committed publication. This retains
// its durable-temp and atomic link/rename protocol against the pinned parent.
func (s *NativeFiles) publish(dir *os.File, base string, data []byte, mode fs.FileMode, original fs.FileInfo, createOnly bool, check func() error) (bool, error) {
	id, err := newID()
	if err != nil {
		return false, ErrUnavailable
	}
	temp := ".codebridge-" + id
	fd, err := unix.Openat(int(dir.Fd()), temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return false, nativeError(err)
	}
	f := os.NewFile(uintptr(fd), "native temporary file")
	defer func() { f.Close(); _ = unix.Unlinkat(int(dir.Fd()), temp, 0) }()
	if s.writeTemp != nil {
		err = s.writeTemp(f, data)
	} else {
		var n int
		n, err = f.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
	}
	if err != nil {
		return false, nativeError(err)
	}
	if original != nil {
		stat, ok := original.Sys().(*syscall.Stat_t)
		if !ok {
			return false, ErrUnavailable
		}
		if err := f.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
			return false, nativeError(err)
		}
	}
	if err := f.Chmod(mode); err != nil {
		return false, nativeError(err)
	}
	if err := f.Sync(); err != nil {
		return false, nativeError(err)
	}
	if err := f.Close(); err != nil {
		return false, nativeError(err)
	}
	if err := check(); err != nil {
		return false, err
	}
	if createOnly {
		if err := unix.Linkat(int(dir.Fd()), temp, int(dir.Fd()), base, 0); err != nil {
			if errors.Is(err, unix.EEXIST) {
				return false, ErrConflict
			}
			return false, nativeError(err)
		}
		if err := unix.Unlinkat(int(dir.Fd()), temp, 0); err != nil {
			return true, ErrCommitUncertain
		}
	} else if err := unix.Renameat(int(dir.Fd()), temp, int(dir.Fd()), base); err != nil {
		return false, nativeError(err)
	}
	if s.syncDir != nil {
		err = s.syncDir(dir)
	} else {
		err = dir.Sync()
	}
	if err != nil {
		return true, ErrCommitUncertain
	}
	return true, nil
}

func (s *NativeFiles) List(ctx context.Context, name string, offset, limit int) (NativeList, error) {
	if err := ctx.Err(); err != nil {
		return NativeList{}, err
	}
	if limit == 0 {
		limit = 100
	}
	if offset < 0 || limit < 1 || limit > 1000 {
		return NativeList{}, ErrInvalidInput
	}
	real, err := nativePath(name, false)
	if err != nil {
		return NativeList{}, err
	}
	if !s.authorized(real) {
		return NativeList{}, ErrPermission
	}
	dir, err := nativeOpenDir(real)
	if err != nil {
		return NativeList{}, err
	}
	defer dir.Close()
	out := make([]NativeEntry, 0, limit)
	seen := 0
	for {
		if err := ctx.Err(); err != nil {
			return NativeList{}, err
		}
		entries, readErr := dir.ReadDir(128)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return NativeList{}, nativeError(readErr)
		}
		for _, entry := range entries {
			if seen < offset {
				seen++
				continue
			}
			if len(out) == limit {
				return NativeList{Path: real, Entries: out, NextOffset: offset + len(out)}, nil
			}
			kind := "other"
			switch {
			case entry.Type()&fs.ModeSymlink != 0:
				kind = "symlink"
			case entry.IsDir():
				kind = "directory"
			case entry.Type().IsRegular():
				kind = "file"
			}
			out = append(out, NativeEntry{Name: entry.Name(), Kind: kind})
			seen++
		}
		if errors.Is(readErr, io.EOF) {
			if seen < offset {
				return NativeList{}, ErrInvalidInput
			}
			return NativeList{Path: real, Entries: out, NextOffset: offset + len(out), EOF: true}, nil
		}
	}
}
