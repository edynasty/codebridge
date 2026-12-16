//go:build windows

package projectops

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func isNotDirError(err error) bool {
	return errors.Is(err, windows.ERROR_DIRECTORY)
}

func nativeError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return fs.ErrNotExist
	case errors.Is(err, windows.ERROR_DIRECTORY):
		return ErrInvalidInput
	case errors.Is(err, fs.ErrPermission), errors.Is(err, windows.ERROR_WRITE_PROTECT), errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return ErrPermission
	default:
		return ErrUnavailable
	}
}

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
	r, err := os.OpenRoot(realAncestor)
	if err != nil {
		return nil, nativeError(err)
	}
	defer r.Close()
	var created []string
	walk := realAncestor
	rel := ""
	cleanupCreated := func() {
		for i := len(created) - 1; i >= 0; i-- {
			_ = os.Remove(created[i])
		}
	}
	for _, part := range missing {
		if err := ctx.Err(); err != nil {
			cleanupCreated()
			return nil, err
		}
		walk = filepath.Join(walk, part)
		if rel == "" {
			rel = part
		} else {
			rel = filepath.Join(rel, part)
		}
		fi, statErr := r.Lstat(rel)
		if errors.Is(statErr, fs.ErrNotExist) {
			if mkErr := r.Mkdir(rel, 0o755); mkErr == nil {
				created = append(created, walk)
			} else if !errors.Is(mkErr, fs.ErrExist) {
				cleanupCreated()
				return nil, nativeError(mkErr)
			}
			fi, statErr = r.Lstat(rel)
		}
		if statErr != nil {
			cleanupCreated()
			return nil, nativeError(statErr)
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			cleanupCreated()
			return nil, ErrInvalidInput
		}
	}
	return created, nil
}

func nativeOpenDir(name string) (*os.File, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, nativeError(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, ErrInvalidInput
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, nativeError(err)
	}
	return f, nil
}

func nativeSnapshotAt(dir *os.File, base string, writable bool) (nativeSnapshot, error) {
	r, err := os.OpenRoot(dir.Name())
	if err != nil {
		return nativeSnapshot{}, nativeError(err)
	}
	defer r.Close()
	linfo, err := r.Lstat(base)
	if err != nil {
		return nativeSnapshot{}, nativeError(err)
	}
	if !linfo.Mode().IsRegular() {
		return nativeSnapshot{}, ErrInvalidInput
	}
	if writable && linfo.Mode().Perm()&0222 == 0 {
		return nativeSnapshot{}, ErrPermission
	}
	flags := os.O_RDONLY
	if writable {
		flags = os.O_RDWR
	}
	f, err := r.OpenFile(base, flags, 0)
	if err != nil {
		return nativeSnapshot{}, nativeError(err)
	}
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

func (s *NativeFiles) publish(dir *os.File, base string, data []byte, mode fs.FileMode, _ fs.FileInfo, createOnly bool, check func() error) (bool, error) {
	r, err := os.OpenRoot(dir.Name())
	if err != nil {
		return false, nativeError(err)
	}
	defer r.Close()
	id, err := newID()
	if err != nil {
		return false, ErrUnavailable
	}
	temp := ".codebridge-" + id
	f, err := r.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, nativeError(err)
	}
	defer func() {
		_ = f.Close()
		_ = r.Remove(temp)
	}()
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
	if err := f.Sync(); err != nil {
		return false, nativeError(err)
	}
	if err := f.Close(); err != nil {
		return false, nativeError(err)
	}
	if mode.Perm()&0222 == 0 {
		if err := r.Chmod(temp, mode.Perm()); err != nil {
			return false, nativeError(err)
		}
	}
	if err := check(); err != nil {
		return false, err
	}
	if createOnly {
		if err := r.Link(temp, base); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return false, ErrConflict
			}
			return false, nativeError(err)
		}
		if err := r.Remove(temp); err != nil {
			return true, ErrCommitUncertain
		}
	} else if err := r.Rename(temp, base); err != nil {
		return false, nativeError(err)
	}
	if s.syncDir != nil {
		if err := s.syncDir(dir); err != nil {
			return true, ErrCommitUncertain
		}
	}
	return true, nil
}
