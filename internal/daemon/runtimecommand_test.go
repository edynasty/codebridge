package daemon

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestRuntimeCommandRegistersContextWithoutGrantingAuthority(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	d.cfg.Tunnel.ControlPlaneTunnelID = "runtime-command-owner"
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	root := t.TempDir()
	args, _ := json.Marshal(projectRegisterInput{ProjectID: "prj_command", Name: "user chosen", Roots: []projectRootInput{{Path: root, Writable: true}}, SensitivePaths: []string{"private/**"}})
	var out runtimeCommandOutput
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "project_register", Args: args}, &out); err != nil {
		t.Fatal(err)
	}
	session, _ := json.Marshal(sessionOpenInput{SessionID: "ses_command", ProjectID: "prj_command", CallerClass: "remote_ai", Title: "work"})
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "session_open", Args: session}, &out); err != nil {
		t.Fatal(err)
	}
	store := d.cfg.Store.(*runtimeStoreAdapter).store
	project, err := store.GetProject("prj_command")
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if project.Roots[0].Path != real || !project.Roots[0].Writable || project.SensitivePaths[0] != "private/**" {
		t.Fatal("registered Project contract changed")
	}
	if err := d.agentPolicyStore().OwnedSession("ses_command", "remote_ai"); err != nil {
		t.Fatal(err)
	}
	if err := d.agentPolicyStore().OwnedSession("ses_command", "local_mcp"); err == nil {
		t.Fatal("Session ownership widened")
	}
	grants, err := store.LiveGrants(runtime.VerbAgentStart, "*", "")
	if err != nil || len(grants) != 0 {
		t.Fatal("setup granted model execution authority")
	}
	before, _ := store.JournalHead()
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "project_register", Args: args}, &out); err != nil {
		t.Fatal(err)
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "session_open", Args: session}, &out); err != nil {
		t.Fatal(err)
	}
	after, _ := store.JournalHead()
	if before != after {
		t.Fatal("retry duplicated lifecycle events")
	}
	takeover, _ := json.Marshal(sessionOpenInput{SessionID: "ses_command", ProjectID: "prj_command", CallerClass: "local_mcp", Title: "work"})
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "session_open", Args: takeover}, &out); err == nil {
		t.Fatal("Session registration reassigned existing ownership")
	}
	changed, _ := json.Marshal(projectRegisterInput{ProjectID: "prj_command", Name: "changed", Roots: []projectRootInput{{Path: t.TempDir(), Writable: true}}})
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "project_register", Args: changed}, &out); err == nil {
		t.Fatal("Project registration changed existing roots")
	}
	diag, diagCtx := credentialIPCTestDial(t, d, hostipc.RoleDiagnostics, hostipc.CapRuntime)
	credentialIPCRequireError(t, diag.Call(diagCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "project_register", Args: args}, &out), hostipc.CodeRoleForbidden, "")
}
func TestRuntimeCommandRevalidatesLiveSignatureAndCapability(t *testing.T) {
	var rejected atomic.Bool
	d := credentialIPCTestDaemon(t, func(int) error {
		if rejected.Load() {
			return errors.New("identity changed")
		}
		return nil
	})
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	rejected.Store(true)
	var out runtimeCommandOutput
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "status"}, &out), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejected.Store(false)
	noCap, noCapCtx := credentialIPCTestDial(t, d, hostipc.RoleApp)
	credentialIPCRequireError(t, noCap.Call(noCapCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "status"}, &out), hostipc.CodeRoleForbidden, "runtime_command_app_only")
}

func TestRuntimeCommandArchiveMapsActiveWorkAndClosesSuspendedComputerSessions(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	d.cfg.Tunnel.ControlPlaneTunnelID = "runtime-archive-owner"
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	store := d.cfg.Store.(*runtimeStoreAdapter).store
	root := t.TempDir()

	if err := store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_busy_rpc", Name: "Busy RPC", Status: runtime.ProjectActive, Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: "ses_busy_rpc", ProjectID: "prj_busy_rpc", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen}); err != nil {
			return err
		}
		if err := tx.PutRun(runtime.Run{ID: "run_busy_rpc", SessionID: "ses_busy_rpc", ProjectID: "prj_busy_rpc", Kind: runtime.RunAgent, Status: runtime.RunRunning}); err != nil {
			return err
		}
		if err := tx.PutProject(runtime.Project{ID: "prj_susp_rpc", Name: "Suspended RPC", Status: runtime.ProjectActive, Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: "ses_susp_rpc", ProjectID: "prj_susp_rpc", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen}); err != nil {
			return err
		}
		return tx.PutComputerSession(runtime.ComputerSession{ID: "cmp_susp_rpc", SessionID: "ses_susp_rpc", Target: "display:1", State: runtime.ComputerSuspended, Controller: runtime.Controller{Kind: runtime.ControllerNone}, ControllerEpoch: 1, ArbiterInstance: "arb_dead", HumanHold: true})
	}); err != nil {
		t.Fatal(err)
	}

	var out runtimeCommandOutput
	busyProjArgs, _ := json.Marshal(projectManageInput{ProjectID: "prj_busy_rpc"})
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "project_archive", Args: busyProjArgs}, &out), hostipc.CodeInvalidParams, "project_has_active_work")

	busySesArgs, _ := json.Marshal(sessionManageInput{SessionID: "ses_busy_rpc"})
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "session_archive", Args: busySesArgs}, &out), hostipc.CodeInvalidParams, "session_has_active_work")

	suspProjArgs, _ := json.Marshal(projectManageInput{ProjectID: "prj_susp_rpc"})
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "project_archive", Args: suspProjArgs}, &out); err != nil {
		t.Fatalf("archive project with suspended computer session: %v", err)
	}
	proj, err := store.GetProject("prj_susp_rpc")
	if err != nil || proj.Status != runtime.ProjectArchived {
		t.Fatalf("project status after archive: %+v %v", proj, err)
	}
	ses, err := store.GetSession("ses_susp_rpc")
	if err != nil || ses.Status != runtime.SessionArchived {
		t.Fatalf("session status after archive: %+v %v", ses, err)
	}
	comp, err := store.GetComputerSession("cmp_susp_rpc")
	if err != nil || comp.State != runtime.ComputerClosed {
		t.Fatalf("computer session after archive: %+v %v", comp, err)
	}
}
