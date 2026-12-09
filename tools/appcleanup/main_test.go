package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testEngine(t *testing.T) (*engine, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, protectedAppName, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	quarantine := filepath.Join(t.TempDir(), "quarantine")
	e := newEngine(root, quarantine, nil)
	e.listProcesses = func() ([]process, error) { return nil, nil }
	e.now = func() time.Time { return time.Date(2026, 10, 23, 8, 0, 0, 0, time.UTC) }
	e.pid = func() int { return 4242 }
	return e, root
}

func addCandidate(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(path, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.codebridge.app</string>
<key>CFBundleShortVersionString</key><string>0.1.0</string>
<key>CFBundleVersion</key><string>deadbeef</string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "Contents", "payload"), []byte("test payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolveRejectsUnsafeCandidates(t *testing.T) {
	e, root := testEngine(t)
	other := filepath.Join(root, "Other.app")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, ".CodeBridge-link.app")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		protectedAppName,
		filepath.Join(root, protectedAppName),
		"Other.app",
		"../escape.app",
		filepath.Join(t.TempDir(), ".CodeBridge-outside.app"),
		"nested/.CodeBridge-nested.app",
		".CodeBridge-link.app",
	} {
		if _, err := e.resolve(raw); err == nil {
			t.Fatalf("resolve(%q) was accepted", raw)
		}
	}
	if _, err := e.resolve(".CodeBridge-valid.app"); err != nil {
		t.Fatalf("valid candidate rejected: %v", err)
	}
	if _, err := e.resolve(".CodeBridge.app.previous"); err == nil {
		t.Fatal("rollback bundle was accepted without --allow-rollback")
	}
	e.allowRollback = true
	if _, err := e.resolve(".CodeBridge.app.previous"); err != nil {
		t.Fatalf("rollback bundle rejected with opt-in: %v", err)
	}
}

func TestInspectReportsRunningBundleAndReferences(t *testing.T) {
	e, root := testEngine(t)
	path := addCandidate(t, root, ".CodeBridge-review-abc.app")
	e.listProcesses = func() ([]process, error) {
		return []process{{PID: 991, Command: path + "/Contents/MacOS/CodeBridge --desktop-host"}}, nil
	}
	refs := t.TempDir()
	if err := os.WriteFile(filepath.Join(refs, "agent.plist"), []byte(path), 0o644); err != nil {
		t.Fatal(err)
	}
	e.referenceRoots = []string{refs}

	info, err := e.inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Present || !info.Running || len(info.RunningPIDs) != 1 || info.RunningPIDs[0] != 991 {
		t.Fatalf("running metadata = %+v", info)
	}
	if len(info.References) != 1 || info.References[0] != filepath.Join(refs, "agent.plist") {
		t.Fatalf("references = %v", info.References)
	}
	if info.BundleID != "com.codebridge.app" || info.ShortVersion != "0.1.0" || info.BuildVersion != "deadbeef" {
		t.Fatalf("bundle metadata = %+v", info)
	}
	if _, err := e.quarantine([]string{path}, false); err == nil {
		t.Fatal("running and referenced bundle was quarantined")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("refused bundle moved: %v", err)
	}
}

func TestQuarantineAndPurgeAreRepeatable(t *testing.T) {
	e, root := testEngine(t)
	path := addCandidate(t, root, ".CodeBridge-approvals-abc.app")

	result, err := e.quarantine([]string{path}, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Batch == "" || len(result.Moved) != 1 {
		t.Fatalf("quarantine result = %+v", result)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("candidate still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, protectedAppName)); err != nil {
		t.Fatalf("formal app missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(result.Batch, manifestName)); err != nil {
		t.Fatalf("manifest missing: %v", err)
	}

	again, err := e.quarantine([]string{path}, false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Batch != "" || len(again.Moved) != 0 {
		t.Fatalf("second quarantine = %+v", again)
	}

	if err := e.purge(result.Batch); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(result.Batch); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("batch still present: %v", err)
	}
	if err := e.purge(result.Batch); err != nil {
		t.Fatalf("repeated purge: %v", err)
	}
}

func TestQuarantineRollsBackOnMoveFailure(t *testing.T) {
	e, root := testEngine(t)
	first := addCandidate(t, root, ".CodeBridge-first.app")
	second := addCandidate(t, root, ".CodeBridge-second.app")
	calls := 0
	e.rename = func(old, new string) error {
		calls++
		if calls == 2 {
			return errors.New("injected move failure")
		}
		return os.Rename(old, new)
	}
	if _, err := e.quarantine([]string{first, second}, false); err == nil {
		t.Fatal("expected move failure")
	}
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s was not restored: %v", path, err)
		}
	}
}

func TestQuarantineRefusesWithoutFormalApp(t *testing.T) {
	e, root := testEngine(t)
	path := addCandidate(t, root, ".CodeBridge-review-abc.app")
	if err := os.RemoveAll(filepath.Join(root, protectedAppName)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.quarantine([]string{path}, false); err == nil {
		t.Fatal("quarantine proceeded without the formal app")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("candidate moved without the formal app: %v", err)
	}
}

func TestRestoreReturnsBundle(t *testing.T) {
	e, root := testEngine(t)
	path := addCandidate(t, root, ".CodeBridge-pre-ux-abc.app")
	result, err := e.quarantine([]string{path}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.restore(result.Batch); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(path, "Contents", "Info.plist")); err != nil {
		t.Fatalf("bundle not restored: %v", err)
	}
	if _, err := os.Stat(result.Batch); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("batch not removed after restore: %v", err)
	}
}

func TestPurgeRefusesUnmarkedOrOutsideBatch(t *testing.T) {
	e, _ := testEngine(t)
	if err := os.MkdirAll(filepath.Join(e.quarantineRoot, "20261023T080000Z-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.purge(filepath.Join(e.quarantineRoot, "20261023T080000Z-1")); err == nil {
		t.Fatal("unmarked batch was purged")
	}
	outside := t.TempDir()
	if err := e.purge(outside); err == nil {
		t.Fatal("outside path was purged")
	}
	if err := e.purge("../escape"); err == nil {
		t.Fatal("traversal batch was purged")
	}
}

func TestIgnoredReferenceDoesNotBlock(t *testing.T) {
	e, root := testEngine(t)
	path := addCandidate(t, root, ".CodeBridge-review-abc.app")
	refs := t.TempDir()
	ignored := filepath.Join(refs, "cleanup.sh")
	if err := os.WriteFile(ignored, []byte(path), 0o644); err != nil {
		t.Fatal(err)
	}
	e.referenceRoots = []string{refs}
	e.ignoreRefs[ignored] = true
	info, err := e.inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.References) != 0 {
		t.Fatalf("ignored reference reported: %v", info.References)
	}
	if _, err := e.quarantine([]string{path}, false); err != nil {
		t.Fatalf("quarantine blocked by ignored reference: %v", err)
	}
}

func TestInspectAbsentCandidateIsIdempotent(t *testing.T) {
	e, root := testEngine(t)
	info, err := e.inspect(filepath.Join(root, ".CodeBridge-missing.app"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Present {
		t.Fatalf("absent candidate reported present: %+v", info)
	}
	if !strings.HasSuffix(info.Path, ".CodeBridge-missing.app") {
		t.Fatalf("path = %q", info.Path)
	}
}

func TestAllowedCandidateName(t *testing.T) {
	for _, name := range []string{".CodeBridge-review-abc.app", ".CodeBridge.app.previous"} {
		if !allowedCandidateName(name) {
			t.Fatalf("%s should be allowed", name)
		}
	}
	for _, name := range []string{"CodeBridge.app", "Other.app", ".CodeBridge", ".CodeBridge-notes.txt"} {
		if allowedCandidateName(name) {
			t.Fatalf("%s should be refused", name)
		}
	}
}
