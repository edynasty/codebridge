//go:build darwin && cgo

package hostipc

import (
	"errors"
	"os"
	"testing"
)

func TestProcessStartTimeSelfAndInvalidPID(t *testing.T) {
	sec, usec, ok := processStartTime(os.Getpid())
	if !ok || sec == 0 {
		t.Fatalf("expected valid start time for self pid, got ok=%v sec=%d usec=%d", ok, sec, usec)
	}
	if _, _, ok := processStartTime(-1); ok {
		t.Fatalf("expected invalid pid -1 to fail processStartTime")
	}
}

func TestVerifyPeerCodeSignatureRejectsInvalidPIDWithoutCaching(t *testing.T) {
	err := VerifyPeerCodeSignature(-1, "identifier \"com.example.none\"")
	var sigErr *SignatureError
	if !errors.As(err, &sigErr) || sigErr.Reason != "app_signature_invalid" {
		t.Fatalf("unexpected error: %v", err)
	}
}
