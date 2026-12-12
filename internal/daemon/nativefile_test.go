package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

type nativeTrustFixture struct {
	mu     sync.Mutex
	grant  *NativeFileGrant
	nextID int
}

func (s *nativeTrustFixture) CreateNativeFileGrant(g NativeFileGrant) (NativeFileGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.grant != nil && s.grant.RevokedAt.IsZero() {
		return NativeFileGrant{}, errors.New("live")
	}
	s.nextID++
	g.ID = "nfg_test"
	g.CreatedAt = time.Now()
	copy := g
	s.grant = &copy
	return copy, nil
}
func (s *nativeTrustFixture) LiveNativeFileGrant(class CallerClass, principal string) (*NativeFileGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.grant == nil || !s.grant.RevokedAt.IsZero() || s.grant.CallerClass != class || s.grant.PrincipalID != principal {
		return nil, nil
	}
	copy := *s.grant
	return &copy, nil
}
func (s *nativeTrustFixture) ListNativeFileGrants() ([]NativeFileGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.grant == nil {
		return nil, nil
	}
	return []NativeFileGrant{*s.grant}, nil
}
func (s *nativeTrustFixture) RevokeNativeFileGrant(id, reason string) (NativeFileGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.grant == nil || s.grant.ID != id {
		return NativeFileGrant{}, errors.New("not found")
	}
	if s.grant.RevokedAt.IsZero() {
		s.grant.RevokedAt, s.grant.RevokeReason = time.Now(), reason
	}
	return *s.grant, nil
}

func nativeDaemonFixture(root string) (*Daemon, *nativeAuditFixture, *nativeTrustFixture) {
	audit, trust := &nativeAuditFixture{}, &nativeTrustFixture{}
	d := &Daemon{started: time.Now(), cfg: Config{Tunnel: TunnelConfig{ControlPlaneTunnelID: "tunnel_owner"}}, nativeFiles: newNativeFileGate(audit, trust), redactor: newSecretRedactor()}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		panic(err)
	}
	trust.grant = &NativeFileGrant{ID: "nfg_test", CallerClass: CallerRemoteAI, PrincipalID: "tunnel:tunnel_owner", Roots: []string{realRoot}, Actions: []string{"read", "list", "write", "edit"}, CreatedAt: time.Now()}
	return d, audit, trust
}

func TestNativeFilePrincipalScopeAndDeniedAudit(t *testing.T) {
	root := t.TempDir()
	d, audit, _ := nativeDaemonFixture(root)
	invoked := false
	callback := func(*projectops.NativeFiles) (nativeFileOutput, error) {
		invoked = true
		return nativeFileOutput{}, nil
	}
	if result := d.nativeFileCall(context.Background(), CallerLocalMCP, "read", filepath.Join(root, "a"), callback); !result.IsError || invoked {
		t.Fatal("remote principal grant authorized local caller")
	}
	outsideFile := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := d.nativeFileCall(context.Background(), CallerRemoteAI, "read", outsideFile, func(files *projectops.NativeFiles) (nativeFileOutput, error) {
		out, err := files.Read(context.Background(), outsideFile, 0, 0)
		return nativeFileOutput{Read: &out}, err
	})
	if !result.IsError {
		t.Fatal("root scope escaped")
	}
	if audit.events[len(audit.events)-1].Phase != "failed" || audit.events[len(audit.events)-1].PrincipalID != "tunnel:tunnel_owner" {
		t.Fatal("bound denial not audited")
	}
	if out := d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "grant", CallerClass: CallerRemoteAI}); out.Error != "signed_owner_app_required" {
		t.Fatalf("control socket granted: %+v", out)
	}
}

func TestNativeFileGrantBindsTunnelActionAndResolvedPath(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	d, _, trust := nativeDaemonFixture(root)
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "escape.txt")
	if err := os.Symlink(outsideFile, link); err != nil {
		t.Fatal(err)
	}
	result := d.nativeFileCall(context.Background(), CallerRemoteAI, "read", link, func(files *projectops.NativeFiles) (nativeFileOutput, error) {
		out, err := files.Read(context.Background(), link, 0, 0)
		return nativeFileOutput{Read: &out}, err
	})
	if !result.IsError || strings.Contains(fmt.Sprint(result.Content), "outside-secret") {
		t.Fatal("scoped grant followed symlink outside approved root")
	}
	trust.grant.Actions = []string{"read", "list"}
	invoked := false
	result = d.nativeFileCall(context.Background(), CallerRemoteAI, "write", filepath.Join(root, "new.txt"), func(*projectops.NativeFiles) (nativeFileOutput, error) {
		invoked = true
		return nativeFileOutput{}, nil
	})
	if !result.IsError || invoked {
		t.Fatal("read-only grant admitted write")
	}
	d.cfg.Tunnel.ControlPlaneTunnelID = "different_tunnel"
	result = d.nativeFileCall(context.Background(), CallerRemoteAI, "read", filepath.Join(root, "ordinary.txt"), func(*projectops.NativeFiles) (nativeFileOutput, error) {
		invoked = true
		return nativeFileOutput{}, nil
	})
	if !result.IsError {
		t.Fatal("different authenticated tunnel inherited grant")
	}
}

func TestNativeFileDurableGrantSurvivesRestartAndRevocationBlocks(t *testing.T) {
	root := t.TempDir()
	d, _, trust := nativeDaemonFixture(root)
	fresh := &Daemon{started: time.Now(), cfg: d.cfg, nativeFiles: newNativeFileGate(d.nativeFiles.audit, trust), redactor: newSecretRedactor()}
	invoked := false
	path := filepath.Join(root, "example")
	fresh.nativeFileCall(context.Background(), CallerRemoteAI, "write", path, func(*projectops.NativeFiles) (nativeFileOutput, error) {
		invoked = true
		return nativeFileOutput{}, nil
	})
	if !invoked {
		t.Fatal("durable grant did not survive daemon reconstruction")
	}
	out := fresh.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "revoke", GrantID: "nfg_test"})
	if out.Error != "" || len(out.Status.Grants) != 1 || out.Status.Grants[0].RevokedAt.IsZero() {
		t.Fatalf("revoke: %+v", out)
	}
	invoked = false
	if result := fresh.nativeFileCall(context.Background(), CallerRemoteAI, "read", path, func(*projectops.NativeFiles) (nativeFileOutput, error) {
		invoked = true
		return nativeFileOutput{}, nil
	}); !result.IsError || invoked {
		t.Fatal("revoked grant admitted effect")
	}
}

func TestNativeFileRevocationWaitsForInFlightEffect(t *testing.T) {
	root := t.TempDir()
	d, _, _ := nativeDaemonFixture(root)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		d.nativeFileCall(context.Background(), CallerRemoteAI, "write", filepath.Join(root, "a"), func(*projectops.NativeFiles) (nativeFileOutput, error) {
			close(entered)
			<-release
			return nativeFileOutput{}, nil
		})
		close(done)
	}()
	<-entered
	revoked := make(chan nativeFileAccessResponse)
	go func() {
		revoked <- d.changeNativeFileAccess(context.Background(), NativeFileAccessRequest{Action: "revoke", GrantID: "nfg_test"})
	}()
	select {
	case <-revoked:
		t.Fatal("revoke acknowledged before effect completed")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	<-done
	if out := <-revoked; out.Error != "" {
		t.Fatalf("revoke: %+v", out)
	}
}

func TestNativeFileSlowReadDoesNotBlockWriteOrConcurrentReaders(t *testing.T) {
	root := t.TempDir()
	d, _, _ := nativeDaemonFixture(root)

	findEntered, releaseFind, findDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		d.nativeFileCallAs(context.Background(), CallerRemoteAI, "find", "list", root, func(*projectops.NativeFiles) (nativeFileOutput, error) {
			close(findEntered)
			<-releaseFind
			return nativeFileOutput{}, nil
		})
		close(findDone)
	}()
	<-findEntered

	// While find holds RLock, a write must NOT wait for find to finish.
	writeDone := make(chan struct{})
	go func() {
		d.nativeFileCall(context.Background(), CallerRemoteAI, "write", filepath.Join(root, "w.txt"), func(*projectops.NativeFiles) (nativeFileOutput, error) {
			return nativeFileOutput{}, nil
		})
		close(writeDone)
	}()
	select {
	case <-writeDone:
	case <-time.After(500 * time.Millisecond):
		close(releaseFind)
		t.Fatal("slow find blocked concurrent write")
	}

	// While a write holds writeMu, a concurrent read must NOT wait, while a second
	// write must stay serialized behind the first write.
	w1Entered, releaseW1, w1Done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		d.nativeFileCall(context.Background(), CallerRemoteAI, "write", filepath.Join(root, "w1.txt"), func(*projectops.NativeFiles) (nativeFileOutput, error) {
			close(w1Entered)
			<-releaseW1
			return nativeFileOutput{}, nil
		})
		close(w1Done)
	}()
	<-w1Entered

	readDone := make(chan struct{})
	go func() {
		d.nativeFileCall(context.Background(), CallerRemoteAI, "read", filepath.Join(root, "r.txt"), func(*projectops.NativeFiles) (nativeFileOutput, error) {
			return nativeFileOutput{}, nil
		})
		close(readDone)
	}()
	select {
	case <-readDone:
	case <-time.After(500 * time.Millisecond):
		close(releaseW1)
		close(releaseFind)
		t.Fatal("in-flight write blocked concurrent read")
	}

	w2Entered, w2Done := make(chan struct{}), make(chan struct{})
	go func() {
		d.nativeFileCall(context.Background(), CallerRemoteAI, "write", filepath.Join(root, "w2.txt"), func(*projectops.NativeFiles) (nativeFileOutput, error) {
			close(w2Entered)
			return nativeFileOutput{}, nil
		})
		close(w2Done)
	}()
	select {
	case <-w2Entered:
		close(releaseW1)
		close(releaseFind)
		t.Fatal("second write overlapped first write")
	case <-time.After(30 * time.Millisecond):
	}

	close(releaseW1)
	<-w1Done
	<-w2Done
	close(releaseFind)
	<-findDone
}

func TestNativeFileAuditFailureBeforeAndAfterCommit(t *testing.T) {
	root := t.TempDir()
	d, audit, _ := nativeDaemonFixture(root)
	audit.failPhase = "request"
	path := filepath.Join(root, "file")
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
	data, _ := json.Marshal(result.StructuredContent)
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !result.IsError || out.Mutation == nil || !out.Mutation.Committed || out.Error == nil || out.Error.Reason != "file_committed_audit_failed" {
		t.Fatalf("postcommit result: %+v", out)
	}
}

func TestNativeFileReadMasksSplitSecretAndKeepsSourcePagination(t *testing.T) {
	d, _, _ := nativeDaemonFixture(t.TempDir())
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
