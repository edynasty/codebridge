//go:build !windows

package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
	"golang.org/x/sys/unix"
)

func workspaceTestDaemon(t *testing.T) (*Daemon, *runtimeStoreAdapter, string) {
	t.Helper()
	d, store, _, in := projectDaemonFixture(t)
	if err := os.MkdirAll(d.cfg.RunDir, 0700); err != nil {
		t.Fatal(err)
	}
	runID := in.RunID
	workspaceTestRun(t, store, runID, "browser_executor", runtime.RunRunning)
	path, err := browserDelegateNamespacePath(d.cfg.RunDir)
	if err != nil {
		t.Fatal(err)
	}
	// Test-owned namespaces outlive RunDir intentionally in the product. Tests
	// remove their exact private namespace only after every assertion finishes.
	t.Cleanup(func() { _ = os.RemoveAll(path) })
	return d, store, runID
}

func workspaceTestRun(t *testing.T, store *runtimeStoreAdapter, id, role string, status runtime.RunStatus) {
	t.Helper()
	if err := store.store.Update(func(tx *runtime.Tx) error {
		run, err := tx.GetRun(id)
		if err != nil {
			return err
		}
		run.Role, run.Status = role, status
		if status.Terminal() {
			run.FinishedAt = time.Now()
		}
		return tx.PutRun(*run)
	}); err != nil {
		t.Fatal(err)
	}
}

func workspaceTestAudit(t *testing.T, d *Daemon, runID string) []browserDelegateWorkspaceAudit {
	t.Helper()
	events, err := d.cfg.Store.EventsForStream(runtime.StreamSystem, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []browserDelegateWorkspaceAudit
	for _, ev := range events {
		if ev.Kind != browserDelegateWorkspaceEvent {
			continue
		}
		if bytes.Contains(ev.Payload, []byte("/tmp")) || bytes.Contains(ev.Payload, []byte("mcp.sock")) || bytes.Contains(ev.Payload, []byte("token")) {
			t.Fatalf("unsafe audit payload: %s", ev.Payload)
		}
		var audit browserDelegateWorkspaceAudit
		if err := json.Unmarshal([]byte(ev.Payload), &audit); err != nil {
			t.Fatal(err)
		}
		if audit.RunID == runID {
			out = append(out, audit)
		}
	}
	return out
}

// Reconstruct the exact on-disk result of completed creation with the lifetime
// descriptor already gone, without exercising the normal cleanup closure.
func workspaceTestDead(t *testing.T, d *Daemon, runID string) string {
	t.Helper()
	ns, err := d.openBrowserDelegateNamespace(true)
	if err != nil {
		t.Fatal(err)
	}
	defer ns.dir.Close()
	name := "w-0011223344556677"
	if err := unix.Mkdirat(int(ns.dir.Fd()), name, 0700); err != nil {
		t.Fatal(err)
	}
	workspace, err := openBrowserDelegateChild(ns.dir, name)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()
	st, err := browserDelegatePrivateStat(int(workspace.Fd()), unix.S_IFDIR, 0700)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkdirat(int(workspace.Fd()), "root", 0700); err != nil {
		t.Fatal(err)
	}
	root, err := openBrowserDelegateChild(workspace, "root")
	if err != nil {
		t.Fatal(err)
	}
	rootStat, err := browserDelegatePrivateStat(int(root.Fd()), unix.S_IFDIR, 0700)
	root.Close()
	if err != nil {
		t.Fatal(err)
	}
	owner := browserDelegateWorkspaceOwner{Version: 1, Role: "browser_executor", RunID: runID, Device: uint64(st.Dev), Inode: uint64(st.Ino), RootDevice: uint64(rootStat.Dev), RootInode: uint64(rootStat.Ino)}
	if err := writeBrowserDelegateOwner(workspace, owner); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(ns.path, name)
}

func TestBrowserDelegateWorkspaceOrdinaryCleanup(t *testing.T) {
	d, _, runID := workspaceTestDaemon(t)
	dir, cleanup, err := d.createBrowserDelegateWorkspace(runID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup() })
	if len(filepath.Join(dir, "mcp.sock")) > 100 {
		t.Fatal("socket bound exceeded")
	}
	if err := os.WriteFile(filepath.Join(dir, "root", "provider-state"), []byte("private provider state"), 0600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "mcp.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	if err := os.Chmod(filepath.Join(dir, "mcp.sock"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("live callback was removed", err)
	}
	if got := workspaceTestAudit(t, d, runID); len(got) != 0 {
		t.Fatalf("live callback audited as cleanup: %+v", got)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err != nil {
		t.Fatal("cleanup is not idempotent", err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("workspace remains: %v", err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	audit := workspaceTestAudit(t, d, runID)
	if len(audit) != 2 || audit[0].Phase != "planned" || audit[1].Phase != "completed" || audit[0].Reason != "normal" || audit[1].Reason != "normal" {
		t.Fatalf("normal cleanup audit: %+v", audit)
	}
}

func TestBrowserDelegateWorkspaceDeadRecoveryAndAudit(t *testing.T) {
	d, store, runID := workspaceTestDaemon(t)
	dir := workspaceTestDead(t, d, runID)
	workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
	if err := os.Mkdir(filepath.Join(dir, "root", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "root", "provider", "state"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dead workspace remains: %v", err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	audit := workspaceTestAudit(t, d, runID)
	if len(audit) != 2 || audit[0] != (browserDelegateWorkspaceAudit{Version: 1, RunID: runID, Role: "browser_executor", Reason: "recovery", Phase: "planned"}) || audit[1].Phase != "completed" || audit[1].Reason != "recovery" {
		t.Fatalf("recovery audit: %+v", audit)
	}
}

func TestBrowserDelegateWorkspaceAmbiguityPreserved(t *testing.T) {
	for _, scenario := range []string{"active", "nonbrowser", "missing_run", "missing_owner", "truncated_owner", "unknown_metadata", "workspace_mode", "owner_mode", "owner_hardlink", "extra_entry", "root_symlink", "root_replaced", "workspace_symlink", "workspace_replaced", "root_content_symlink"} {
		t.Run(scenario, func(t *testing.T) {
			d, store, runID := workspaceTestDaemon(t)
			dir := workspaceTestDead(t, d, runID)
			workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
			sentinel := filepath.Join(t.TempDir(), "sentinel")
			if err := os.WriteFile(sentinel, []byte("untouched"), 0600); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "active":
				workspaceTestRun(t, store, runID, "browser_executor", runtime.RunRunning)
			case "nonbrowser":
				workspaceTestRun(t, store, runID, "worker", runtime.RunCompleted)
			case "missing_run":
				ownerPath := filepath.Join(dir, ".owner")
				data, err := os.ReadFile(ownerPath)
				if err != nil {
					t.Fatal(err)
				}
				var owner browserDelegateWorkspaceOwner
				if err := json.Unmarshal(data, &owner); err != nil {
					t.Fatal(err)
				}
				owner.RunID = "run_unknown"
				data, err = json.Marshal(owner)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(ownerPath, data, 0600); err != nil {
					t.Fatal(err)
				}
			case "missing_owner":
				if err := os.Remove(filepath.Join(dir, ".owner")); err != nil {
					t.Fatal(err)
				}
			case "truncated_owner":
				if err := os.WriteFile(filepath.Join(dir, ".owner"), []byte(`{"version":`), 0600); err != nil {
					t.Fatal(err)
				}
			case "unknown_metadata":
				path := filepath.Join(dir, ".owner")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				data = append(data[:len(data)-1], []byte(`,"unknown":true}`)...)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			case "workspace_mode":
				if err := os.Chmod(dir, 0755); err != nil {
					t.Fatal(err)
				}
			case "owner_mode":
				if err := os.Chmod(filepath.Join(dir, ".owner"), 0644); err != nil {
					t.Fatal(err)
				}
			case "owner_hardlink":
				if err := os.Link(filepath.Join(dir, ".owner"), filepath.Join(t.TempDir(), "owner-link")); err != nil {
					t.Fatal(err)
				}
			case "extra_entry":
				if err := os.WriteFile(filepath.Join(dir, "unknown"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "root_symlink":
				if err := os.Remove(filepath.Join(dir, "root")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Dir(sentinel), filepath.Join(dir, "root")); err != nil {
					t.Fatal(err)
				}
			case "root_replaced":
				if err := os.Rename(filepath.Join(dir, "root"), filepath.Join(dir, "old-root")); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(dir, "root"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(dir, "old-root")); err != nil {
					t.Fatal(err)
				}
			case "workspace_symlink":
				if err := os.Rename(dir, dir+"-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Dir(sentinel), dir); err != nil {
					t.Fatal(err)
				}
			case "workspace_replaced":
				data, err := os.ReadFile(filepath.Join(dir, ".owner"))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(dir, dir+"-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(dir, "root"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".owner"), data, 0600); err != nil {
					t.Fatal(err)
				}
			case "root_content_symlink":
				if err := os.Symlink(sentinel, filepath.Join(dir, "root", "provider-link")); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.recoverBrowserDelegateWorkspaces(); err == nil {
				t.Fatal("ambiguous workspace was accepted")
			}
			if _, err := os.Lstat(dir); err != nil {
				t.Fatalf("ambiguous workspace removed: %v", err)
			}
			if data, err := os.ReadFile(sentinel); err != nil || string(data) != "untouched" {
				t.Fatalf("foreign file touched: %q %v", data, err)
			}
			if got := workspaceTestAudit(t, d, runID); len(got) != 0 {
				t.Fatalf("unsafe deletion planned: %+v", got)
			}
		})
	}
}

func TestBrowserDelegateWorkspaceNamespaceSubstitution(t *testing.T) {
	for _, scenario := range []string{"symlink", "copied_manifest", "mode", "missing_manifest", "run_inode"} {
		t.Run(scenario, func(t *testing.T) {
			d, store, runID := workspaceTestDaemon(t)
			dir := workspaceTestDead(t, d, runID)
			workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
			namespace := filepath.Dir(dir)
			switch scenario {
			case "symlink", "copied_manifest":
				data, err := os.ReadFile(filepath.Join(namespace, ".owner"))
				if err != nil {
					t.Fatal(err)
				}
				moved := namespace + "-original"
				if err := os.Rename(namespace, moved); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.RemoveAll(moved) })
				if scenario == "symlink" {
					if err := os.Symlink(moved, namespace); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := os.Mkdir(namespace, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(namespace, ".owner"), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "mode":
				if err := os.Chmod(namespace, 0755); err != nil {
					t.Fatal(err)
				}
			case "missing_manifest":
				if err := os.Remove(filepath.Join(namespace, ".owner")); err != nil {
					t.Fatal(err)
				}
			case "run_inode":
				moved := d.cfg.RunDir + "-original"
				if err := os.Rename(d.cfg.RunDir, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(d.cfg.RunDir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.recoverBrowserDelegateWorkspaces(); err == nil {
				t.Fatal("unsafe namespace accepted")
			}
			if got := workspaceTestAudit(t, d, runID); len(got) != 0 {
				t.Fatalf("unsafe deletion planned: %+v", got)
			}
		})
	}
}

func TestBrowserDelegateWorkspaceForeignNamespacePreserved(t *testing.T) {
	d, _, runID := workspaceTestDaemon(t)
	legacy, err := os.MkdirTemp("/tmp", "cbd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(legacy) })
	other, _, otherRunID := workspaceTestDaemon(t)
	otherDir, otherCleanup, err := other.createBrowserDelegateWorkspace(otherRunID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = otherCleanup() })
	dir, cleanup, err := d.createBrowserDelegateWorkspace(runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{legacy, otherDir, dir} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("foreign/live directory removed: %v", err)
		}
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserDelegateWorkspaceConcurrentCreateReconcile(t *testing.T) {
	d, _, runID := workspaceTestDaemon(t)
	var wg sync.WaitGroup
	errorsCh := make(chan error, 24)
	for range 12 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			dir, cleanup, err := d.createBrowserDelegateWorkspace(runID)
			if err != nil {
				errorsCh <- err
				return
			}
			if _, err := os.Stat(filepath.Join(dir, "root")); err != nil {
				errorsCh <- err
			}
			if err := cleanup(); err != nil {
				errorsCh <- err
			}
		}()
		go func() {
			defer wg.Done()
			if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
				errorsCh <- err
			}
		}()
	}
	wg.Wait()
	close(errorsCh)
	for err := range errorsCh {
		t.Error(err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	audit := workspaceTestAudit(t, d, runID)
	if len(audit) != 24 {
		t.Fatalf("cleanup audit count: %d", len(audit))
	}
	for _, ev := range audit {
		if ev.Reason != "normal" {
			t.Fatalf("live workspace reaped: %+v", ev)
		}
	}
}

type workspaceFailAuditStore struct {
	Store
	browserDelegateWorkspaceStore
	failPhase string
}

func (s *workspaceFailAuditStore) auditBrowserDelegateWorkspace(ev browserDelegateWorkspaceAudit) error {
	if ev.Phase == s.failPhase {
		return errors.New("injected audit failure")
	}
	return s.browserDelegateWorkspaceStore.auditBrowserDelegateWorkspace(ev)
}

func TestBrowserDelegateWorkspaceAuditFailure(t *testing.T) {
	for _, phase := range []string{"planned", "completed"} {
		t.Run(phase, func(t *testing.T) {
			d, store, runID := workspaceTestDaemon(t)
			dir, cleanup, err := d.createBrowserDelegateWorkspace(runID)
			if err != nil {
				t.Fatal(err)
			}
			d.cfg.Store = &workspaceFailAuditStore{Store: store, browserDelegateWorkspaceStore: store, failPhase: phase}
			if err := cleanup(); err == nil {
				t.Fatal("audit failure hidden")
			}
			_, statErr := os.Lstat(dir)
			if phase == "planned" && statErr != nil {
				t.Fatal("unaudited cleanup deleted workspace", statErr)
			}
			if phase == "completed" && !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("cleanup did not finish before outcome failure: %v", statErr)
			}
			if phase == "completed" {
				if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "d-"+filepath.Base(dir)[2:])); err != nil {
					t.Fatal("failed outcome lost retry intent", err)
				}
			}
			d.cfg.Store = store
			workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
			if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
				t.Fatal(err)
			}
			if got := workspaceTestAudit(t, d, runID); len(got) != 2 || got[0].Phase != "planned" || got[1].Phase != "completed" {
				t.Fatalf("audit failure retry duplicated/lost outcome: %+v", got)
			}
		})
	}
}

func TestBrowserDelegateWorkspaceNormalCleanupRejectsSubstitution(t *testing.T) {
	d, _, runID := workspaceTestDaemon(t)
	dir, cleanup, err := d.createBrowserDelegateWorkspace(runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "root"), filepath.Join(dir, "old-root")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "root"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "old-root")); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err == nil {
		t.Fatal("normal cleanup accepted root replacement")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("substituted workspace removed", err)
	}
}

func TestBrowserDelegateWorkspaceProcessHelper(t *testing.T) {
	if os.Getenv("CODEBRIDGE_WORKSPACE_HELPER") != "1" {
		return
	}
	raw, err := OpenRuntimeStore(os.Getenv("CODEBRIDGE_WORKSPACE_DB"))
	if err != nil {
		t.Fatal(err)
	}
	d := &Daemon{cfg: Config{RunDir: os.Getenv("CODEBRIDGE_WORKSPACE_RUNDIR"), Store: raw}}
	dir, _, err := d.createBrowserDelegateWorkspace(os.Getenv("CODEBRIDGE_WORKSPACE_RUN"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]string{"dir": dir}); err != nil {
		t.Fatal(err)
	}
	for {
		time.Sleep(time.Hour)
	}
}

func TestBrowserDelegateWorkspaceProcessLifetimeAndSIGKILL(t *testing.T) {
	d, store, runID := workspaceTestDaemon(t)
	// A second Store handle must point at the same injected DB, not cfg.RuntimeDB.
	// This fixture creates that path explicitly and copies only the seeded facts
	// needed by the callback workspace ownership port.
	dbPath := filepath.Join(t.TempDir(), "workspace-process.db")
	raw, err := OpenRuntimeStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	processStore := raw.(*runtimeStoreAdapter)
	t.Cleanup(func() { _ = processStore.Close() })
	run, err := store.store.GetRun(runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := processStore.store.Update(func(tx *runtime.Tx) error {
		now := time.Now()
		if err := tx.PutProject(runtime.Project{ID: run.ProjectID, Name: "workspace-process", CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: run.SessionID, ProjectID: run.ProjectID, CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutRun(*run)
	}); err != nil {
		t.Fatal(err)
	}
	d.cfg.Store = processStore
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestBrowserDelegateWorkspaceProcessHelper$")
	cmd.Env = append(os.Environ(), "CODEBRIDGE_WORKSPACE_HELPER=1", "CODEBRIDGE_WORKSPACE_DB="+dbPath, "CODEBRIDGE_WORKSPACE_RUNDIR="+d.cfg.RunDir, "CODEBRIDGE_WORKSPACE_RUN="+runID)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	t.Cleanup(func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	line, err := bufio.NewReader(stdout).ReadBytes('\n')
	if err != nil {
		t.Fatalf("workspace helper failed: %v", err)
	}
	var ready struct {
		Dir string `json:"dir"`
	}
	if err := json.Unmarshal(line, &ready); err != nil || ready.Dir == "" {
		t.Fatalf("workspace helper readiness: %s %v", line, err)
	}
	// Even an already terminalized durable Run cannot authorize cleanup while
	// another daemon still holds the callback's kernel lifetime lock.
	workspaceTestRun(t, processStore, runID, "browser_executor", runtime.RunInterrupted)
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ready.Dir); err != nil {
		t.Fatal("live process workspace removed", err)
	}
	if err := cmd.Process.Signal(unix.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("SIGKILL helper unexpectedly succeeded")
	}
	waited = true
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(ready.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SIGKILL workspace remains: %v", err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal(err)
	}
	audit := workspaceTestAudit(t, d, runID)
	if len(audit) != 2 || fmt.Sprint(audit[0].Phase, "/", audit[1].Phase) != "planned/completed" || audit[0].Reason != "recovery" {
		t.Fatalf("SIGKILL recovery audit: %+v", audit)
	}
}

func TestBrowserDelegateWorkspaceInterruptedRemovalResumes(t *testing.T) {
	for _, step := range []string{"intent_published", "root_removed", "owner_removed", "workspace_removed", "completed_audit"} {
		t.Run(step, func(t *testing.T) {
			d, store, runID := workspaceTestDaemon(t)
			dir := workspaceTestDead(t, d, runID)
			workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
			ns, err := d.openBrowserDelegateNamespace(false)
			if err != nil {
				t.Fatal(err)
			}
			workspace, err := openBrowserDelegateChild(ns.dir, filepath.Base(dir))
			if err != nil {
				t.Fatal(err)
			}
			var owner browserDelegateWorkspaceOwner
			if err := readBrowserDelegateOwner(workspace, &owner); err != nil {
				t.Fatal(err)
			}
			if err := writeBrowserDelegateMetadata(ns.dir, "d-"+filepath.Base(dir)[2:], owner); err != nil {
				t.Fatal(err)
			}
			if step == "completed_audit" {
				if err := store.auditBrowserDelegateWorkspace(browserDelegateWorkspaceAuditFor(owner, "recovery", "planned")); err != nil {
					t.Fatal(err)
				}
				if err := store.auditBrowserDelegateWorkspace(browserDelegateWorkspaceAuditFor(owner, "recovery", "completed")); err != nil {
					t.Fatal(err)
				}
			}
			workspace.Close()
			ns.dir.Close()
			if step != "intent_published" {
				if err := os.Remove(filepath.Join(dir, "root")); err != nil {
					t.Fatal(err)
				}
			}
			if step == "owner_removed" || step == "workspace_removed" || step == "completed_audit" {
				if err := os.Remove(filepath.Join(dir, ".owner")); err != nil {
					t.Fatal(err)
				}
			}
			if step == "workspace_removed" || step == "completed_audit" {
				if err := os.Remove(dir); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("interrupted workspace remains: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(filepath.Dir(dir), "d-"+filepath.Base(dir)[2:])); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("cleanup intent remains: %v", err)
			}
			if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
				t.Fatal(err)
			}
			if got := workspaceTestAudit(t, d, runID); len(got) != 2 || got[0].Phase != "planned" || got[1].Phase != "completed" {
				t.Fatalf("resumed cleanup audit: %+v", got)
			}
		})
	}
}

func TestBrowserDelegateWorkspaceMissingRootWithoutIntentPreserved(t *testing.T) {
	d, store, runID := workspaceTestDaemon(t)
	dir := workspaceTestDead(t, d, runID)
	workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
	if err := os.Remove(filepath.Join(dir, "root")); err != nil {
		t.Fatal(err)
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err == nil {
		t.Fatal("missing root adopted without cleanup intent")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("ambiguous partial creation removed", err)
	}
}

func TestBrowserDelegateWorkspaceBoundedTreePreserved(t *testing.T) {
	d, store, runID := workspaceTestDaemon(t)
	dir := workspaceTestDead(t, d, runID)
	workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
	deep := filepath.Join(dir, "root")
	for range 33 {
		deep = filepath.Join(deep, "nested")
		if err := os.Mkdir(deep, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err == nil {
		t.Fatal("unbounded tree accepted")
	}
	if _, err := os.Stat(deep); err != nil {
		t.Fatal("oversized tree partially deleted", err)
	}
	if got := workspaceTestAudit(t, d, runID); len(got) != 0 {
		t.Fatalf("oversized deletion planned: %+v", got)
	}
}

func TestBrowserDelegateWorkspaceCreationRejectsUnboundRun(t *testing.T) {
	d, store, runID := workspaceTestDaemon(t)
	for _, role := range []string{"worker", ""} {
		workspaceTestRun(t, store, runID, role, runtime.RunRunning)
		if _, _, err := d.createBrowserDelegateWorkspace(runID); err == nil {
			t.Fatalf("nonbrowser role %q accepted", role)
		}
	}
	workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
	if _, _, err := d.createBrowserDelegateWorkspace(runID); err == nil {
		t.Fatal("terminal Run callback resurrected")
	}
	if _, _, err := d.createBrowserDelegateWorkspace("run_missing"); err == nil {
		t.Fatal("unknown Run callback created")
	}
}

func TestBrowserDelegateCallbackOrdinaryWorkspaceCleanup(t *testing.T) {
	d, _, spec, run := delegateFixture(t)
	execution := agentport.StartSpec{RunID: run.ID, Role: run.Role, Model: run.Model, Thinking: spec.Thinking, Autonomy: run.Autonomy}
	cleanup, err := d.prepareBrowserExecution(run, spec.AuthorityDescriptor, &execution)
	if err != nil {
		t.Fatal(err)
	}
	namespace := filepath.Dir(filepath.Dir(execution.Root))
	t.Cleanup(func() { _ = os.RemoveAll(namespace) })
	cleanup()
	cleanup()
	if _, err := os.Lstat(filepath.Dir(execution.Root)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("callback workspace remains: %v", err)
	}
}

func TestBrowserDelegateCallbackCleanupFailureUsesRuntimeContract(t *testing.T) {
	d, _, spec, run := delegateFixture(t)
	execution := agentport.StartSpec{RunID: run.ID, Role: run.Role, Model: run.Model, Thinking: spec.Thinking, Autonomy: run.Autonomy}
	cleanup, err := d.prepareBrowserExecution(run, spec.AuthorityDescriptor, &execution)
	if err != nil {
		t.Fatal(err)
	}
	namespace := filepath.Dir(filepath.Dir(execution.Root))
	t.Cleanup(func() { _ = os.RemoveAll(namespace) })
	if err := os.Rename(execution.Root, execution.Root+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(execution.Root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(execution.Root + "-original"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("cleanup failure did not reach runengine.safeCleanup panic contract")
		}
		if _, err := os.Stat(filepath.Dir(execution.Root)); err != nil {
			t.Error("substituted callback workspace removed", err)
		}
	}()
	cleanup()
}

func TestBrowserDelegateWorkspaceReadinessRejectsSubstitution(t *testing.T) {
	d, _, runID := workspaceTestDaemon(t)
	dir, cleanup, err := d.createBrowserDelegateWorkspace(runID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup() })
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "mcp.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	t.Cleanup(func() { _ = ln.Close() })
	if err := os.Chmod(filepath.Join(dir, "mcp.sock"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.validateBrowserDelegateWorkspace(dir, runID); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "root"), filepath.Join(dir, "old-root")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "root"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "old-root")); err != nil {
		t.Fatal(err)
	}
	if err := d.validateBrowserDelegateWorkspace(dir, runID); err == nil {
		t.Fatal("callback root replacement accepted before launch")
	}
}

func TestBrowserDelegateWorkspaceUncertainAuditHistoryPreserved(t *testing.T) {
	d, store, runID := workspaceTestDaemon(t)
	dir, cleanup, err := d.createBrowserDelegateWorkspace(runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		for range 4097 {
			if _, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamSystem, Source: runtime.SourceSystem, Kind: "test.unrelated"}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err == nil {
		t.Fatal("truncated audit history treated as proof")
	}
	if _, err := os.Stat(filepath.Join(dir, "root")); err != nil {
		t.Fatal("uncertain audit cleanup deleted root", err)
	}
	workspaceTestRun(t, store, runID, "browser_executor", runtime.RunInterrupted)
	if err := d.recoverBrowserDelegateWorkspaces(); err == nil {
		t.Fatal("uncertain audit recovery silently succeeded")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("uncertain audit recovery removed workspace", err)
	}
}
