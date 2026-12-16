package daemon

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

// TestRuntimeHealthChannelSummaries verifies the execution-model Client
// visibility surface: runtime.health reports desktop ownership (interactive
// channel), background browser sessions, the host reporting posture and the
// guard state.
func TestRuntimeHealthChannelSummaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	seed, err := runtime.Open(path)
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	now := time.Now().UTC()
	if err := seed.Update(func(tx *runtime.Tx) error {
		if err := tx.PutSession(runtime.Session{
			ID: "ses_rh", CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{
			ID: "ses_rh_remote", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen,
			CreatedAt: now, UpdatedAt: now,
		})
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if _, err := seed.CreateComputerSession(runtime.ComputerSessionSpec{
		ID: "cmp_rh", SessionID: "ses_rh", Target: "main", CanObserve: true, CanInput: true,
	}); err != nil {
		t.Fatalf("CreateComputerSession: %v", err)
	}
	if _, err := seed.CreateBrowserProfile(runtime.BrowserProfile{ID: "bpr_rh", Kind: runtime.BrowserProfileEphemeral}); err != nil {
		t.Fatalf("CreateBrowserProfile: %v", err)
	}
	if _, err := seed.CreateBrowserSession(runtime.BrowserSession{ID: "bws_rh", SessionID: "ses_rh", ProfileID: "bpr_rh"}); err != nil {
		t.Fatalf("CreateBrowserSession: %v", err)
	}
	if _, err := seed.UpdateBrowserSessionEngine("bws_rh", 4321); err != nil {
		t.Fatalf("UpdateBrowserSessionEngine: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed: %v", err)
	}

	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true

	res, herr := d.handleRuntimeHealth(context.Background(), nil, nil)
	if herr != nil {
		t.Fatalf("runtime.health: %v", herr)
	}
	out, ok := res.(runtimeHealthResult)
	if !ok || !out.StoreWired || out.SchemaVersion != runtime.SchemaVersion {
		t.Fatalf("runtime.health base = %#v", res)
	}
	if len(out.ComputerSessions) != 1 {
		t.Fatalf("computer summaries: %+v", out.ComputerSessions)
	}
	cmp := out.ComputerSessions[0]
	if cmp.ID != "cmp_rh" || cmp.State != "starting" || cmp.ControllerKind != "none" {
		t.Fatalf("computer summary: %+v", cmp)
	}
	if len(out.BrowserSessions) != 1 {
		t.Fatalf("browser summaries: %+v", out.BrowserSessions)
	}
	bws := out.BrowserSessions[0]
	if bws.ID != "bws_rh" || bws.State != "active" || bws.PID != 4321 {
		t.Fatalf("browser summary: %+v", bws)
	}
	// No app has ever reported: the host posture must read unknown/not reporting.
	if out.Host == nil || out.Host.Reporting || out.Host.Environment != "unknown" {
		t.Fatalf("host summary: %+v", out.Host)
	}
	if out.Host.ScreenRecording != "unknown" || out.Host.Accessibility != "unknown" || out.Host.InputMonitoring != "unknown" {
		t.Fatalf("host permissions: %+v", out.Host)
	}
	// Tunnel supervision is reported as a nested block (presence only).
	if out.Tunnel.State == "" {
		t.Fatalf("tunnel block missing: %+v", out.Tunnel)
	}
	// The open remote_ai session above must raise the remote marker.
	if !out.Remote {
		t.Fatalf("remote marker = false with an open remote_ai session")
	}
	// No approvals were ever created.
	if out.ApprovalsPending != 0 || len(out.Approvals) != 0 {
		t.Fatalf("approvals = %d/%v, want none", out.ApprovalsPending, out.Approvals)
	}
}

// TestRuntimeHealthRemoteMarkerAbsent verifies the remote marker stays false
// when only local sessions are open, and that an archived remote session does
// not count.
func TestRuntimeHealthRemoteMarkerAbsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	seed, err := runtime.Open(path)
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	now := time.Now().UTC()
	if err := seed.Update(func(tx *runtime.Tx) error {
		if err := tx.PutSession(runtime.Session{
			ID: "ses_local", CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{
			ID: "ses_remote_archived", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionArchived,
			CreatedAt: now, UpdatedAt: now,
		})
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed: %v", err)
	}
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true

	res, herr := d.handleRuntimeHealth(context.Background(), nil, nil)
	if herr != nil {
		t.Fatalf("runtime.health: %v", herr)
	}
	out, ok := res.(runtimeHealthResult)
	if !ok {
		t.Fatalf("runtime.health result = %#v", res)
	}
	if out.Remote {
		t.Fatalf("remote marker = true without an open remote_ai session")
	}
}
