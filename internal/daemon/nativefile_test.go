package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/projectops"
)

type nativeAuditFixture struct {
	mu        sync.Mutex
	failPhase string
	events    []NativeFileAudit
}

func (a *nativeAuditFixture) AuditNativeFile(_ context.Context, ev NativeFileAudit) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ev.Phase == a.failPhase {
		return errors.New("journal failed")
	}
	a.events = append(a.events, ev)
	return nil
}
func nativeDaemonFixture() (*Daemon, *nativeAuditFixture) {
	audit := &nativeAuditFixture{}
	return &Daemon{started: time.Now(), nativeFiles: newNativeFileGate(audit), redactor: newSecretRedactor()}, audit
}
func nativeGrant(t *testing.T, d *Daemon, class CallerClass) {
	t.Helper()
	out := d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "grant", CallerClass: class, ConfirmFullAccess: true})
	if out.Error != "" || !out.Status.Grants[class] {
		t.Fatalf("grant: %+v", out)
	}
}
func TestNativeFileClassesAndDeniedAudit(t *testing.T) {
	d, audit := nativeDaemonFixture()
	nativeGrant(t, d, CallerRemoteAI)
	invoked := false
	callback := func(*projectops.NativeFiles) (nativeFileOutput, error) {
		invoked = true
		return nativeFileOutput{}, nil
	}
	result := d.nativeFileCall(context.Background(), CallerLocalMCP, "read", "/tmp/example", callback)
	if !result.IsError || invoked {
		t.Fatal("remote grant authorized local caller")
	}
	if audit.events[len(audit.events)-1].Phase != "denied" {
		t.Fatal("denial not journaled")
	}
	if out := d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "grant", CallerClass: CallerLocalMCP}); out.Error != "full_access_confirmation_required" {
		t.Fatalf("confirmation: %+v", out)
	}
	if out := d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "grant", CallerClass: "other", ConfirmFullAccess: true}); out.Error != "invalid_caller_class" {
		t.Fatalf("class: %+v", out)
	}
	d.nativeFileCall(context.Background(), CallerRemoteAI, "read", "/tmp/example", callback)
	if !invoked {
		t.Fatal("authorized caller denied")
	}
	fresh, _ := nativeDaemonFixture()
	if fresh.nativeFiles.grants[CallerRemoteAI] {
		t.Fatal("grant survived new daemon")
	}
}
func TestNativeFileRevocationWaitsAndLaterCallsDeny(t *testing.T) {
	d, _ := nativeDaemonFixture()
	nativeGrant(t, d, CallerRemoteAI)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		d.nativeFileCall(context.Background(), CallerRemoteAI, "write", "/tmp/example", func(*projectops.NativeFiles) (nativeFileOutput, error) {
			close(entered)
			<-release
			return nativeFileOutput{}, nil
		})
		close(done)
	}()
	<-entered
	revoked := make(chan nativeFileAccessResponse)
	go func() {
		revoked <- d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "revoke", CallerClass: CallerRemoteAI})
	}()
	select {
	case <-revoked:
		t.Fatal("revoke acknowledged before effect completed")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	<-done
	if out := <-revoked; out.Error != "" || out.Status.Grants[CallerRemoteAI] {
		t.Fatalf("revoke: %+v", out)
	}
	invoked := false
	result := d.nativeFileCall(context.Background(), CallerRemoteAI, "read", "/tmp/example", func(*projectops.NativeFiles) (nativeFileOutput, error) {
		invoked = true
		return nativeFileOutput{}, nil
	})
	if invoked || !result.IsError {
		t.Fatal("post-revoke effect")
	}
	d.stopNativeFileControl()
	if out := d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "grant", CallerClass: CallerRemoteAI, ConfirmFullAccess: true}); out.Error != "daemon_closed" {
		t.Fatalf("closed grant: %+v", out)
	}
}
func TestNativeFileAuditFailureBeforeAndAfterCommit(t *testing.T) {
	d, audit := nativeDaemonFixture()
	nativeGrant(t, d, CallerRemoteAI)
	audit.failPhase = "request"
	path := filepath.Join(t.TempDir(), "file")
	callback := func(files *projectops.NativeFiles) (nativeFileOutput, error) {
		out, err := files.Write(context.Background(), path, "text", "")
		return nativeFileOutput{Mutation: &out}, err
	}
	if result := d.nativeFileCall(context.Background(), CallerRemoteAI, "write", path, callback); !result.IsError {
		t.Fatal("audit failure accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("IO before durable request")
	}
	audit.failPhase = "completed"
	result := d.nativeFileCall(context.Background(), CallerRemoteAI, "write", path, callback)
	var out nativeFileOutput
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !result.IsError || out.Mutation == nil || !out.Mutation.Committed || out.Error == nil || out.Error.Reason != "file_committed_audit_failed" {
		t.Fatalf("postcommit result: %+v", out)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "text" {
		t.Fatalf("commit: %q %v", content, err)
	}
	revoked := d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "revoke", CallerClass: CallerRemoteAI})
	if revoked.Status.Grants[CallerRemoteAI] {
		t.Fatal("audit failure retained revoked grant")
	}
}
func TestNativeFileReadMasksSplitSecretAndKeepsSourcePagination(t *testing.T) {
	d, _ := nativeDaemonFixture()
	d.redactor.register("abcd-secret")
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("prefix abcd-secret suffix"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := projectops.NewNativeFiles()
	in := nativeReadInput{Path: path, Offset: 9, Limit: 5}
	original, err := files.Read(context.Background(), path, in.Offset, in.Limit)
	if err != nil {
		t.Fatal(err)
	}
	out, err := d.readNativeFile(context.Background(), files, in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Content != "*****" || out.Digest != original.Digest || out.NextOffset != original.NextOffset || out.Size != original.Size {
		t.Fatalf("masked pagination: %+v vs %+v", out, original)
	}
}
