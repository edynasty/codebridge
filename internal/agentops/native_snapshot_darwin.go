package agentops

import (
	"os"
	"syscall"
)

const snapshotSupported = true

func snapshotOpenFile(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

func snapshotNativeIdentity(info os.FileInfo) (any, any) {
	st := info.Sys().(*syscall.Stat_t)
	return [2]uint64{uint64(st.Dev), uint64(st.Ino)}, st.Ctimespec
}
