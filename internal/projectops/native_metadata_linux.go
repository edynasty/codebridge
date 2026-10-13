//go:build linux

package projectops

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func nativeReplacementMetadata(f *os.File) error {
	n, err := unix.Fgetxattr(int(f.Fd()), "system.posix_acl_access", nil)
	if errors.Is(err, unix.ENODATA) || errors.Is(err, unix.ENOTSUP) {
		return nil
	}
	if err != nil {
		return nativeError(err)
	}
	if n != 0 {
		return ErrPermission
	}
	return nil
}
