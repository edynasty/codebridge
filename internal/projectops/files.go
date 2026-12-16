//go:build !windows

package projectops

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// Walk directory descriptors with O_NOFOLLOW, rather than check-then-open
// pathname resolution. This excludes both escaping and sensitive-target
// symlinks even when another process swaps a directory during an operation.
func openDir(name string) (*os.File, error) {
	fd, err := unix.Open(name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("projectops: directory unavailable")
	}
	return os.NewFile(uintptr(fd), name), nil
}

func parent(root *os.File, rel string, create bool) (*os.File, string, error) {
	fd, err := unix.Dup(int(root.Fd()))
	if err != nil {
		return nil, "", errors.New("projectops: directory unavailable")
	}
	current := os.NewFile(uintptr(fd), "project directory")
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		next, err := unix.Openat(int(current.Fd()), part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.ENOENT) && create {
			err = unix.Mkdirat(int(current.Fd()), part, 0700)
			if err == nil || errors.Is(err, unix.EEXIST) {
				next, err = unix.Openat(int(current.Fd()), part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			}
		}
		current.Close()
		if errors.Is(err, unix.ENOENT) {
			return nil, "", fs.ErrNotExist
		}
		if err != nil {
			return nil, "", errors.New("projectops: directory missing or symlink forbidden")
		}
		current = os.NewFile(uintptr(next), "project directory")
	}
	return current, parts[len(parts)-1], nil
}

func readFile(root *os.File, rel string, limit int) ([]byte, fs.FileMode, error) {
	dir, base, err := parent(root, rel, false)
	if err != nil {
		return nil, 0, err
	}
	defer dir.Close()
	fd, err := unix.Openat(int(dir.Fd()), base, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil, 0, fs.ErrNotExist
	}
	if err != nil {
		return nil, 0, errors.New("projectops: file unavailable or symlink forbidden")
	}
	f := os.NewFile(uintptr(fd), base)
	defer f.Close()
	// A pathname grant cannot authorize the other names of a hard-linked
	// inode. Those names may be sensitive or outside the registered Project.
	// Inspect the opened descriptor, not the pathname, before reading bytes.
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return nil, 0, errors.New("projectops: stat failed")
	}
	if stat.Nlink != 1 {
		return nil, 0, errors.New("projectops: hard-linked file forbidden")
	}
	data, err := readBounded(f, limit)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, 0, errors.New("projectops: stat failed")
	}
	return data, info.Mode().Perm(), nil
}

// Replacement does not truncate hard-linked files or follow a symlink. Temp
// bytes and permissions are durable before the atomic directory-entry change.
func replaceFile(root *os.File, rel string, data []byte, mode fs.FileMode, createOnly bool) error {
	dir, base, err := parent(root, rel, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	id, err := newID()
	if err != nil {
		return err
	}
	temp := ".codebridge-" + id
	fd, err := unix.Openat(int(dir.Fd()), temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("projectops: temporary file unavailable")
	}
	f := os.NewFile(uintptr(fd), temp)
	defer func() { f.Close(); _ = unix.Unlinkat(int(dir.Fd()), temp, 0) }()
	if _, err := f.Write(data); err != nil {
		return errors.New("projectops: write failed")
	}
	if err := f.Chmod(mode.Perm()); err != nil {
		return errors.New("projectops: chmod failed")
	}
	if err := f.Sync(); err != nil {
		return errors.New("projectops: sync failed")
	}
	if err := f.Close(); err != nil {
		return errors.New("projectops: close failed")
	}
	if createOnly {
		// linkat is a portable atomic no-replace publication; unlink the temp.
		if err := unix.Linkat(int(dir.Fd()), temp, int(dir.Fd()), base, 0); err != nil {
			if errors.Is(err, unix.EEXIST) {
				return ErrConflict
			}
			return errors.New("projectops: create failed")
		}
		if err := unix.Unlinkat(int(dir.Fd()), temp, 0); err != nil {
			return errors.New("projectops: temporary cleanup failed")
		}
	} else if err := unix.Renameat(int(dir.Fd()), temp, int(dir.Fd()), base); err != nil {
		return errors.New("projectops: replace failed")
	}
	if err := dir.Sync(); err != nil {
		return errors.New("projectops: directory sync failed")
	}
	return nil
}

func removeFile(root *os.File, rel string) error {
	dir, base, err := parent(root, rel, false)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := unix.Unlinkat(int(dir.Fd()), base, 0); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return fs.ErrNotExist
		}
		return errors.New("projectops: remove failed")
	}
	return dir.Sync()
}

// existence must not hide a symlink, a special file or a failed parent walk.
func snapshot(root *os.File, rel string) ([]byte, fs.FileMode, bool, error) {
	data, mode, err := readFile(root, rel, MaxFileBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	return data, mode, true, nil
}
