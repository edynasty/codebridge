//go:build windows

package hostipc

import (
	"fmt"
	"net"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// sioAFUnixGetPeerPID is Microsoft's SIO_AF_UNIX_GETPEERPID (_WSAIOR(IOC_VENDOR, 256)).
const sioAFUnixGetPeerPID = 0x58000100

// PeerCred identifies the process at the other end of a connected Unix socket.
type PeerCred struct {
	UID uint32
	PID int
}

// ErrPeerCredUnsupported reports that the platform cannot report peer
// credentials; the caller must fail closed.
var ErrPeerCredUnsupported = fmt.Errorf("hostipc: peer credentials are unavailable on this platform")

// PeerCredentials reads the peer PID via SIO_AF_UNIX_GETPEERPID and verifies
// that the peer process belongs to the exact same Windows user SID as this
// process before returning PeerCred.
func PeerCredentials(c *net.UnixConn) (PeerCred, error) {
	pid, err := PeerPID(c)
	if err != nil {
		return PeerCred{}, err
	}
	if err := verifyWindowsSameUser(pid); err != nil {
		return PeerCred{}, err
	}
	return PeerCred{UID: uint32(os.Getuid()), PID: pid}, nil
}

// PeerPID reads the peer process ID from a connected Windows AF_UNIX socket.
func PeerPID(c *net.UnixConn) (int, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, fmt.Errorf("hostipc: syscall conn: %w", err)
	}
	var pid int
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		pid, sockErr = socketPeerPIDWindows(windows.Handle(fd))
	}); err != nil {
		return 0, fmt.Errorf("hostipc: peer credential control: %w", err)
	}
	if sockErr != nil {
		return 0, fmt.Errorf("hostipc: %w", sockErr)
	}
	return pid, nil
}

// SocketPeerCredentials reads and verifies peer credentials from a raw Windows socket handle.
func SocketPeerCredentials(fd int) (PeerCred, error) {
	pid, err := socketPeerPIDWindows(windows.Handle(fd))
	if err != nil {
		return PeerCred{}, fmt.Errorf("hostipc: %w", err)
	}
	if err := verifyWindowsSameUser(pid); err != nil {
		return PeerCred{}, err
	}
	return PeerCred{UID: uint32(os.Getuid()), PID: pid}, nil
}

func socketPeerPIDWindows(handle windows.Handle) (int, error) {
	// Microsoft's afunix.h defines SIO_AF_UNIX_GETPEERPID as returning a ULONG PID.
	// Note: afunix.sys may leave bytesReturned == 0 even when it populates the output
	// buffer, so do not reject a non-zero PID when bytesReturned == 0.
	var pid32 uint32
	var bytesReturned uint32
	err := windows.WSAIoctl(
		handle,
		sioAFUnixGetPeerPID,
		nil,
		0,
		(*byte)(unsafe.Pointer(&pid32)),
		uint32(unsafe.Sizeof(pid32)),
		&bytesReturned,
		nil,
		0,
	)
	if err == nil && pid32 != 0 {
		return int(pid32), nil
	}

	// Fallback to pointer-sized ULONG_PTR storage in case a build expects 8 bytes on amd64.
	var pidPtr uintptr
	var bytesReturnedPtr uint32
	errPtr := windows.WSAIoctl(
		handle,
		sioAFUnixGetPeerPID,
		nil,
		0,
		(*byte)(unsafe.Pointer(&pidPtr)),
		uint32(unsafe.Sizeof(pidPtr)),
		&bytesReturnedPtr,
		nil,
		0,
	)
	if errPtr == nil && pidPtr != 0 {
		return int(pidPtr), nil
	}
	if err != nil {
		return 0, fmt.Errorf("SIO_AF_UNIX_GETPEERPID: u32=%v ptr=%v", err, errPtr)
	}
	return 0, fmt.Errorf("SIO_AF_UNIX_GETPEERPID returned empty pid (u32=%d bytes=%d ptr=%d bytesPtr=%d)",
		pid32, bytesReturned, pidPtr, bytesReturnedPtr)
}

func processUserSID(proc windows.Handle) (*windows.SID, error) {
	var tok windows.Token
	if err := windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &tok); err != nil {
		return nil, err
	}
	defer tok.Close()
	user, err := tok.GetTokenUser()
	if err != nil {
		return nil, err
	}
	if user == nil || user.User.Sid == nil {
		return nil, fmt.Errorf("missing token user SID")
	}
	return user.User.Sid.Copy()
}

func verifyWindowsSameUser(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("hostipc: invalid peer pid %d", pid)
	}
	selfSID, err := processUserSID(windows.CurrentProcess())
	if err != nil {
		return fmt.Errorf("hostipc: current user SID unavailable: %w", err)
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("hostipc: open peer process %d: %w", pid, err)
	}
	defer windows.CloseHandle(h)
	peerSID, err := processUserSID(h)
	if err != nil {
		return fmt.Errorf("hostipc: peer user SID unavailable: %w", err)
	}
	if !selfSID.Equals(peerSID) {
		return fmt.Errorf("hostipc: peer user SID does not match daemon user")
	}
	return nil
}
