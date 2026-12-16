//go:build !windows

package projectops

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func isNotDirError(err error) bool {
	return errors.Is(err, unix.ENOTDIR)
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
