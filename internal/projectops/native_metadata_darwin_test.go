//go:build darwin

package projectops

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNativeReplacementDoesNotEraseACL(t *testing.T) {
	files, path := nativeFixture(t, "protected")
	if out, err := exec.Command("/bin/chmod", "+a", "user:nobody deny read", path).CombinedOutput(); err != nil {
		t.Fatalf("fixture ACL: %s %v", out, err)
	}
	before, err := files.Read(context.Background(), path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []bool{false, true} {
		var err error
		if edit {
			_, err = files.Edit(context.Background(), path, "protected", "changed", before.Digest)
		} else {
			_, err = files.Write(context.Background(), path, "changed", before.Digest)
		}
		if !errors.Is(err, ErrPermission) {
			t.Fatalf("ACL replacement accepted: %v", err)
		}
		nativeAssertContent(t, path, "protected")
	}
	nativeAssertNoTemps(t, filepath.Dir(path))
}
