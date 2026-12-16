//go:build windows

package projectops

import "os"

func nativeReplacementMetadata(_ *os.File) error {
	return nil
}
