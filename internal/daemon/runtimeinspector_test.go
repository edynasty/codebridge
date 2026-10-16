package daemon

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestRuntimeInspectorSignedIPCReadsRealStoreWithoutAuthorityOrEffects(t *testing.T) {
	var rejected atomic.Bool
	d := credentialIPCTestDaemon(t, func(int) error {
		if rejected.Load() {
			return errors.New("signature changed")
		}
		return nil
	})
	s := d.cfg.Store.(*runtimeStoreAdapter).store
	if err := s.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_inspector", Name: "private"}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: "ses_inspector", ProjectID: "prj_inspector", CallerClass: runtime.CallerLocalUI, Status: runtime.SessionOpen}); err != nil {
			return err
		}
		if err := tx.PutRun(runtime.Run{ID: "run_inspector", SessionID: "ses_inspector", ProjectID: "prj_inspector", Kind: runtime.RunAgent, Provider: "omp", Status: runtime.RunCompleted, CreatedAt: time.Now(), Task: "persisted task", Root: "/private/root", RequestFingerprint: "private-fingerprint", AuthorityDescriptor: "private-authority", Result: runtime.RunResult{Output: "persisted final output", OutputBytes: 22}}); err != nil {
			return err
		}
		_, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamRun("run_inspector"), SessionID: "ses_inspector", Kind: "run.completed", Payload: `{"output_bytes":22,"approval_token":"private-token"}`})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	before, err := s.JournalHead()
	if err != nil {
		t.Fatal(err)
	}
	statsBefore, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		OK     bool                   `json:"ok"`
		Detail runtime.RunsListDetail `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "runs_list", Args: json.RawMessage(`{"session_id":"ses_inspector","limit":1}`)}, &listed); err != nil {
		t.Fatal(err)
	}
	if !listed.OK || listed.Detail.RuntimeViewVersion != 1 || len(listed.Detail.Runs) != 1 || listed.Detail.Runs[0].RunID != "run_inspector" {
		t.Fatalf("not persisted data: %+v", listed)
	}
	var inspected struct {
		OK     bool                     `json:"ok"`
		Detail runtime.RunInspectDetail `json:"detail"`
	}
	inspect := runtimeCommandInput{Command: "run_inspect", Args: json.RawMessage(`{"run_id":"run_inspector"}`)}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, inspect, &inspected); err != nil {
		t.Fatal(err)
	}
	if !inspected.OK || inspected.Detail.Run.Task != "persisted task" || inspected.Detail.Run.Output != "persisted final output" || len(inspected.Detail.Events) != 1 {
		t.Fatalf("not persisted detail: %+v", inspected)
	}
	encoded, _ := json.Marshal(inspected)
	for _, secret := range []string{"private-root", "/private/root", "private-fingerprint", "private-authority", "private-token", "request_fingerprint", "authority_descriptor"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
	for _, command := range []string{"runs_list", "run_inspect"} {
		in := runtimeCommandInput{Command: command, Args: inspect.Args}
		noCap, noCtx := credentialIPCTestDial(t, d, hostipc.RoleApp)
		credentialIPCRequireError(t, noCap.Call(noCtx, hostipc.MethodRuntimeCommand, in, &inspected), hostipc.CodeRoleForbidden, "runtime_command_app_only")
		for _, role := range []hostipc.Role{hostipc.RoleDiagnostics, hostipc.RoleHarness} {
			peer, peerCtx := credentialIPCTestDial(t, d, role, hostipc.CapRuntime)
			credentialIPCRequireError(t, peer.Call(peerCtx, hostipc.MethodRuntimeCommand, in, &inspected), hostipc.CodeRoleForbidden, "")
		}
		rejected.Store(true)
		credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, in, &inspected), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
		rejected.Store(false)
	}
	for _, args := range []string{`{"run_id":"run_missing"}`, `{"run_id":"run_inspector","after_seq":-1}`, `{"run_id":"run_inspector","after_seq":2}`, `{"run_id":"run_inspector","limit":101}`, `{"raw_id":1}`, `{"run_id":"run_inspector","limit":"bad"}`} {
		if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "run_inspect", Args: json.RawMessage(args)}, &inspected); err == nil {
			t.Fatalf("invalid args succeeded: %s", args)
		}
	}
	after, err := s.JournalHead()
	if err != nil || before != after {
		t.Fatal("read changed journal")
	}
	statsAfter, err := s.Stats()
	if err != nil || statsBefore != statsAfter {
		t.Fatal("read changed durable runtime counts")
	}
	grants, err := s.LiveGrants(runtime.VerbAgentStart, "*", "")
	if err != nil || len(grants) != 0 {
		t.Fatal("inspector granted execution")
	}
}
