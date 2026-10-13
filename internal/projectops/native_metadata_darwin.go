//go:build darwin

package projectops

import (
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Replacing an inode must not silently erase a macOS ACL. The bounded metadata
// query returns an attribute reference; a nonzero ACL payload is unsupported
// by our mode-preserving atomic publisher, so replacement fails closed.
func nativeReplacementMetadata(f *os.File) error {
	attrs := struct {
		Count, Reserved                       uint16
		Common, Volume, Directory, File, Fork uint32
	}{Count: 5, Common: unix.ATTR_CMN_EXTENDED_SECURITY}
	var result struct {
		Length   uint32
		Offset   int32
		ACLBytes uint32
	}
	_, _, errno := unix.Syscall6(unix.SYS_FGETATTRLIST, f.Fd(), uintptr(unsafe.Pointer(&attrs)), uintptr(unsafe.Pointer(&result)), unsafe.Sizeof(result), 0, 0)
	if errno != 0 {
		return nativeError(errno)
	}
	if result.Length != uint32(unsafe.Sizeof(result)) || result.ACLBytes != 0 {
		return ErrPermission
	}
	return nil
}
