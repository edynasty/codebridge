//go:build linux

package hostipc

import (
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// PeerCred identifies the process at the other end of a connected Unix socket.
type PeerCred struct {
	// UID is the effective UID of the peer (SO_PEERCRED).
	UID uint32
	// PID is the peer's process id (SO_PEERCRED).
	PID int
}

// ErrPeerCredUnsupported reports that the platform cannot report peer
// credentials; the caller must fail closed.
var ErrPeerCredUnsupported = fmt.Errorf("hostipc: peer credentials are unavailable on this platform")

// PeerCredentials reads the kernel-verified peer UID and PID from a connected
// Unix domain socket using SO_PEERCRED.
func PeerCredentials(c *net.UnixConn) (PeerCred, error) {
	return readPeerCred(c)
}

// PeerPID re-reads only the peer PID from SO_PEERCRED.
func PeerPID(c *net.UnixConn) (int, error) {
	cred, err := readPeerCred(c)
	if err != nil {
		return 0, err
	}
	return cred.PID, nil
}

func readPeerCred(c *net.UnixConn) (PeerCred, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return PeerCred{}, fmt.Errorf("hostipc: syscall conn: %w", err)
	}
	var cred PeerCred
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		cred, sockErr = SocketPeerCredentials(int(fd))
	}); err != nil {
		return PeerCred{}, fmt.Errorf("hostipc: peer credential control: %w", err)
	}
	if sockErr != nil {
		return PeerCred{}, sockErr
	}
	return cred, nil
}

// SocketPeerCredentials reads SO_PEERCRED from a Unix socket fd.
func SocketPeerCredentials(fd int) (PeerCred, error) {
	ucred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return PeerCred{}, fmt.Errorf("hostipc: SO_PEERCRED: %w", err)
	}
	return PeerCred{UID: ucred.Uid, PID: int(ucred.Pid)}, nil
}
