//go:build !darwin && !linux

package agentops

import (
	"os"

	"github.com/edynasty/codebridge/internal/agentport"
)

// Other platforms retain the original history API. Snapshot reads fail closed
// until equivalent regular-file open and change-identity guards are available.
const snapshotSupported = false

func snapshotOpenFile(_ *os.Root, _ string) (*os.File, error) {
	return nil, agentport.ErrHistoryUnavailable
}

func snapshotNativeIdentity(_ os.FileInfo) (any, any) { return nil, nil }
