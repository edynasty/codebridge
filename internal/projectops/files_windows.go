//go:build windows

package projectops

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func openDir(name string) (*os.File, error) {
	info, err := os.Lstat(name)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, errors.New("projectops: directory unavailable")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, errors.New("projectops: directory unavailable")
	}
	st, err := f.Stat()
	if err != nil || !st.IsDir() {
		f.Close()
		return nil, errors.New("projectops: directory unavailable")
	}
	return f, nil
}

func ensureNoSymlinkPath(r *os.Root, rel string, allowMissingLeaf bool) error {
	parts := strings.Split(rel, "/")
	cur := ""
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = cur + string(filepath.Separator) + part
		}
		info, err := r.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			if allowMissingLeaf && i == len(parts)-1 {
				return nil
			}
			return fs.ErrNotExist
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("projectops: symlink forbidden")
		}
	}
	return nil
}

func readFile(root *os.File, rel string, limit int) ([]byte, fs.FileMode, error) {
	r, err := os.OpenRoot(root.Name())
	if err != nil {
		return nil, 0, errors.New("projectops: directory unavailable")
	}
	defer r.Close()
	if err := ensureNoSymlinkPath(r, rel, false); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, 0, fs.ErrNotExist
		}
		return nil, 0, errors.New("projectops: file unavailable or symlink forbidden")
	}
	relOS := filepath.FromSlash(rel)
	f, err := r.Open(relOS)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, fs.ErrNotExist
	}
	if err != nil {
		return nil, 0, errors.New("projectops: file unavailable or symlink forbidden")
	}
	defer f.Close()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return nil, 0, errors.New("projectops: stat failed")
	}
	if info.NumberOfLinks != 1 {
		return nil, 0, errors.New("projectops: hard-linked file forbidden")
	}
	data, err := readBounded(f, limit)
	if err != nil {
		return nil, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		return nil, 0, errors.New("projectops: stat failed")
	}
	return data, st.Mode().Perm(), nil
}

func replaceFile(root *os.File, rel string, data []byte, mode fs.FileMode, createOnly bool) error {
	r, err := os.OpenRoot(root.Name())
	if err != nil {
		return errors.New("projectops: directory unavailable")
	}
	defer r.Close()

	parts := strings.Split(rel, "/")
	if len(parts) > 1 {
		parentSlash := path.Join(parts[:len(parts)-1]...)
		if err := r.MkdirAll(filepath.FromSlash(parentSlash), 0o700); err != nil {
			return errors.New("projectops: directory missing or symlink forbidden")
		}
	}
	if err := ensureNoSymlinkPath(r, rel, true); err != nil {
		return errors.New("projectops: directory missing or symlink forbidden")
	}

	id, err := newID()
	if err != nil {
		return err
	}
	dirSlash := path.Dir(rel)
	tempSlash := ".codebridge-" + id
	if dirSlash != "." && dirSlash != "" {
		tempSlash = dirSlash + "/" + tempSlash
	}
	tempOS := filepath.FromSlash(tempSlash)
	relOS := filepath.FromSlash(rel)

	f, err := r.OpenFile(tempOS, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("projectops: temporary file unavailable")
	}
	defer func() {
		_ = f.Close()
		_ = r.Remove(tempOS)
	}()
	if _, err := f.Write(data); err != nil {
		return errors.New("projectops: write failed")
	}
	if err := f.Sync(); err != nil {
		return errors.New("projectops: sync failed")
	}
	if err := f.Close(); err != nil {
		return errors.New("projectops: close failed")
	}
	if mode.Perm()&0222 == 0 {
		if err := r.Chmod(tempOS, mode.Perm()); err != nil {
			return errors.New("projectops: chmod failed")
		}
	}
	if createOnly {
		if err := r.Link(tempOS, relOS); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return ErrConflict
			}
			return errors.New("projectops: create failed")
		}
		if err := r.Remove(tempOS); err != nil {
			return errors.New("projectops: temporary cleanup failed")
		}
	} else if err := r.Rename(tempOS, relOS); err != nil {
		return errors.New("projectops: replace failed")
	}
	return nil
}

func removeFile(root *os.File, rel string) error {
	r, err := os.OpenRoot(root.Name())
	if err != nil {
		return errors.New("projectops: directory unavailable")
	}
	defer r.Close()
	if err := ensureNoSymlinkPath(r, rel, false); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.ErrNotExist
		}
		return errors.New("projectops: remove failed")
	}
	if err := r.Remove(filepath.FromSlash(rel)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.ErrNotExist
		}
		return errors.New("projectops: remove failed")
	}
	return nil
}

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
