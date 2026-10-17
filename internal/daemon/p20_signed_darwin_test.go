//go:build darwin

package daemon

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

// Opt-in signed acceptance uses actual peer verification, product AppKit
// controls and a disposable Store/controlled engine. It never opens a Browser,
// production socket, Keychain item or external Provider transport.
func TestP20SignedNativeOperatorAcceptance(t *testing.T) {
	driver := os.Getenv("CODEBRIDGE_P20_SIGNED_UI_DRIVER")
	if driver == "" {
		t.Skip("requires an explicitly signed isolated AppKit driver")
	}
	evidence := os.Getenv("CODEBRIDGE_P20_SIGNED_EVIDENCE")
	team := os.Getenv("CODEBRIDGE_P20_SIGNED_TEAM")
	if !filepath.IsAbs(driver) || !filepath.IsAbs(evidence) || team == "" {
		t.Fatal("explicit signed driver, team and isolated evidence directory required")
	}
	if err := os.MkdirAll(evidence, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t)
	// Signed IPC qualification must not enumerate the operator's real Keychain.
	cfg.Secrets = newMemorySecretStore()
	cfg.Version = "p20-ab-isolated-signed-acceptance"
	cfg.AppTeamID, cfg.AppBundleID = team, "com.codebridge.app"
	port, err := OpenRuntimeStore(filepath.Join(cfg.DataDir, "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := port.(*runtimeStoreAdapter)
	t.Cleanup(func() { _ = store.Close() })
	provider := &delegateLifecycleProvider{launched: make(chan agentport.StartSpec, 4)}
	agents, err := NewAgentRuntime(port, map[string]agentport.Provider{"omp": provider}, 1)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Store, cfg.Agents = port, agents
	cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: exe, Provider: "omp", Model: "local/controlled-provider", Thinking: "high"}
	cfg.BrowserPolicy = BrowserPolicyAllow
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Only Browser construction/signature are fixture seams. The two Host IPC
	// peers are genuinely signed; no App identity or TCC guard seam is installed.
	d.newBrowserEngineForTests = func() browserEngine { return newFakeBrowserEngine() }
	d.verifyBrowserSigningForTests = func(string, qualifiedBrowserIdentity) error { return nil }
	if guard := d.computerTCCGuard(); guard == nil || !guard.Safe {
		t.Fatal("signed acceptance host has unsafe Computer privileges")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(15 * time.Second):
			t.Error("isolated daemon did not drain")
		}
	})
	waitForPath(t, cfg.HostSocket)
	now := time.Now()
	root := t.TempDir()
	if err := store.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_signed_p20", Name: "isolated signed delegation", Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{ID: "ses_signed_p20", ProjectID: "prj_signed_p20", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	var reports []map[string]any
	// Genuine signed native control, without ever manufacturing a Run pin or
	// launching the controlled Provider. The profile selector is synthetic; no
	// Browser construction or Keychain operation is required for retirement.
	const unpinnedID = "gr_signed_p20_unpinned"
	selector, err := encodeBrowserSelector("bpr_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "https://signed-fixture.test:443")
	if err != nil {
		t.Fatal(err)
	}
	projectTestGrant(t, store, unpinnedID, verbBrowserBrowse, selector, "ses_signed_p20", "prj_signed_p20", runtime.ScopeSession)
	d.cfg.ModelPolicy.BrowserExecutor.Enabled = false
	unpinnedOutput := filepath.Join(evidence, "signed-revoke-unpinned.json")
	unpinnedCtx, unpinnedCancel := context.WithTimeout(context.Background(), 90*time.Second)
	unpinnedCommand := exec.CommandContext(unpinnedCtx, driver, "--socket", cfg.HostSocket, "--action", "revoke-unpinned", "--confirm-grant", unpinnedID, "--output", unpinnedOutput)
	unpinnedCommand.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "CODEBRIDGE_EXPECT_DAEMON_SIGNING_ID=com.codebridge.daemon", "CODEBRIDGE_EXPECT_TEAM_ID=" + team, "CODEBRIDGE_HOSTIPC_ALLOW_UNVERIFIED_DAEMON_PEER=0"}
	unpinnedLog, unpinnedErr := unpinnedCommand.CombinedOutput()
	unpinnedCancel()
	if err := os.WriteFile(filepath.Join(evidence, "signed-revoke-unpinned.log"), unpinnedLog, 0600); err != nil {
		t.Fatal(err)
	}
	if unpinnedErr != nil {
		t.Fatalf("signed unpinned retirement failed: %v", unpinnedErr)
	}
	var unpinnedReceipt struct {
		GrantID      string `json:"grant_id"`
		RunID        string `json:"run_id"`
		Socket       string `json:"socket"`
		Action       string `json:"action"`
		Acknowledged bool   `json:"control_dispatched_and_acknowledged"`
	}
	unpinnedData, err := os.ReadFile(unpinnedOutput)
	if err != nil || json.Unmarshal(unpinnedData, &unpinnedReceipt) != nil || unpinnedReceipt.GrantID != unpinnedID || unpinnedReceipt.RunID != "" || unpinnedReceipt.Socket != cfg.HostSocket || unpinnedReceipt.Action != "revoke-unpinned" || !unpinnedReceipt.Acknowledged {
		t.Fatal("no matching fresh unpinned signed IPC receipt")
	}
	unpinnedGrant, err := store.store.GetGrant(unpinnedID)
	if err != nil || unpinnedGrant.RevokedAt.IsZero() {
		t.Fatal("signed unpinned retirement not durable", err)
	}
	unpinnedEvents, err := store.store.EventsForStream(runtime.StreamSession("ses_signed_p20"), 0, 100)
	if err != nil || len(unpinnedEvents) != 1 || unpinnedEvents[0].Kind != "policy.grant.revoked" {
		t.Fatal("unpinned Session audit missing", err)
	}
	select {
	case <-provider.launched:
		t.Fatal("unpinned retirement launched Provider")
	default:
	}
	reports = append(reports, map[string]any{"action": "revoke-unpinned", "grant_id": unpinnedID, "run_pin_required": false, "role_enabled": false, "revoke_events": 1, "real_browser": false, "real_provider": false})
	d.cfg.ModelPolicy.BrowserExecutor.Enabled = true
	for _, action := range []string{"cancel", "revoke"} {
		record, cerr := d.startBrowserSession(context.Background(), "ses_signed_p20", string(CallerRemoteAI), "")
		if cerr != nil {
			t.Fatal(cerr)
		}
		site, _ := canonicalBrowserSite("https://signed-fixture.test/")
		selector, _ := encodeBrowserSelector(record.ProfileID, site)
		grantID := "gr_signed_p20_" + action
		projectTestGrant(t, store, grantID, verbBrowserBrowse, selector, "ses_signed_p20", "prj_signed_p20", runtime.ScopeSession)
		d.cfg.BrowserPolicy = BrowserPolicyAsk
		spec := AgentStartSpec{SessionID: "ses_signed_p20", ProjectID: "prj_signed_p20", Role: "browser_executor", Task: "observe fixture metadata only", TimeoutSeconds: 120, IdempotencyKey: "signed-" + action, BrowserSessionID: record.ID, ProfileID: record.ProfileID, Site: site}
		if err := d.prepareAgentStart(CallerRemoteAI, &spec); err != nil {
			t.Fatal(err)
		}
		run, err := agents.Start(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		var execution agentport.StartSpec
		select {
		case execution = <-provider.launched:
		case <-time.After(5 * time.Second):
			t.Fatal("controlled execution not launched")
		}
		if negative := os.Getenv("CODEBRIDGE_P20_REJECTED_UI_DRIVER"); action == "cancel" && negative != "" {
			negativeCtx, negativeCancel := context.WithTimeout(context.Background(), 15*time.Second)
			cmd := exec.CommandContext(negativeCtx, negative, "--socket", cfg.HostSocket, "--run-id", run.ID, "--action", "cancel", "--output", filepath.Join(evidence, "rejected-peer.json"))
			cmd.Env = append(os.Environ(), "CODEBRIDGE_EXPECT_DAEMON_SIGNING_ID=com.codebridge.daemon", "CODEBRIDGE_EXPECT_TEAM_ID="+team, "CODEBRIDGE_HOSTIPC_ALLOW_UNVERIFIED_DAEMON_PEER=0")
			output, rejected := cmd.CombinedOutput()
			timedOut := negativeCtx.Err() != nil
			negativeCancel()
			if err := os.WriteFile(filepath.Join(evidence, "rejected-peer.log"), output, 0600); err != nil {
				t.Fatal(err)
			}
			if rejected == nil || timedOut {
				t.Fatal("untrusted peer was accepted or failed without bounded refusal", rejected)
			}
			unchanged, err := agents.Get(run.ID)
			if err != nil || unchanged.Terminal || !unchanged.CancelRequestedAt.IsZero() {
				t.Fatal("untrusted peer changed Run authority", err)
			}
		}
		out := filepath.Join(evidence, "signed-"+action+".json")
		args := []string{"--socket", cfg.HostSocket, "--run-id", run.ID, "--action", action, "--output", out}
		if action == "revoke" {
			args = append(args, "--confirm-grant", grantID)
		}
		childCtx, childCancel := context.WithTimeout(context.Background(), 90*time.Second)
		cmd := exec.CommandContext(childCtx, driver, args...)
		cmd.Env = append(os.Environ(), "CODEBRIDGE_EXPECT_DAEMON_SIGNING_ID=com.codebridge.daemon", "CODEBRIDGE_EXPECT_TEAM_ID="+team, "CODEBRIDGE_HOSTIPC_ALLOW_UNVERIFIED_DAEMON_PEER=0")
		output, runErr := cmd.CombinedOutput()
		childCancel()
		if err := os.WriteFile(filepath.Join(evidence, "signed-"+action+".log"), output, 0600); err != nil {
			t.Fatal(err)
		}
		if runErr != nil {
			t.Fatalf("actual signed AppKit %s failed: %v; evidence=%s", action, runErr, out)
		}
		// AppKit may terminate before async main resumes; exit zero is not an IPC ack.
		var receipt struct {
			RunID        string `json:"run_id"`
			Socket       string `json:"socket"`
			GrantID      string `json:"grant_id"`
			Action       string `json:"action"`
			Acknowledged bool   `json:"control_dispatched_and_acknowledged"`
		}
		expectedGrant := ""
		if action == "revoke" {
			expectedGrant = grantID
		}
		data, receiptErr := os.ReadFile(out)
		if receiptErr != nil || json.Unmarshal(data, &receipt) != nil || receipt.RunID != run.ID || receipt.Action != action || receipt.Socket != cfg.HostSocket || receipt.GrantID != expectedGrant || !receipt.Acknowledged {
			t.Fatal("signed UI child exited without a fresh matching control acknowledgement", action)
		}
		actual, err := agents.Get(run.ID)
		if err != nil || actual.Status != "cancelled" || !actual.Terminal {
			t.Fatal("operator control not durable", actual, err)
		}
		if d.delegateForBrowser(record.ID) != nil {
			t.Fatal("terminal retained callback lease")
		}
		if _, err := os.Stat(execution.Root); !os.IsNotExist(err) {
			t.Fatal("terminal retained root")
		}
		grant, err := store.store.GetGrant(grantID)
		if err != nil {
			t.Fatal(err)
		}
		if action == "revoke" && grant.RevokedAt.IsZero() {
			t.Fatal("signed Revoke did not revoke original grant")
		}
		if action == "cancel" && !grant.RevokedAt.IsZero() {
			t.Fatal("Cancel unexpectedly revoked browse grant")
		}
		events, err := store.store.EventsForStream("run:"+run.ID, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		cancels, revokes := 0, 0
		for _, event := range events {
			if event.Kind == "run.cancel_requested" {
				cancels++
			}
			if event.Kind == "policy.grant.revoked" {
				revokes++
			}
		}
		expectedRevokes := 0
		if action == "revoke" {
			expectedRevokes = 1
		}
		if cancels != 1 || revokes != expectedRevokes {
			t.Fatal("operator audit not unique", cancels, revokes)
		}
		reports = append(reports, map[string]any{"action": action, "run_id": run.ID, "grant_id": grantID, "status": actual.Status, "cancel_events": cancels, "revoke_events": revokes, "callback_root_removed": true, "real_browser": false, "real_provider": false})
		// Test fixture cleanup revokes its remaining synthetic authority, never
		// asks a model/Agent to approve or consume a protected operation.
		if action == "cancel" {
			if _, err := d.revokeDelegateGrant(delegateRevokeInput{RunID: run.ID, GrantID: grantID}); err != nil {
				t.Fatal(err)
			}
		}
		d.cfg.BrowserPolicy = BrowserPolicyAllow
	}
	var ipcOut runtimeCommandOutput
	diagnostics, err := hostipc.Dial(context.Background(), hostipc.ClientOptions{SocketPath: cfg.HostSocket, Role: hostipc.RoleDiagnostics, AppVersion: "p20-signed-negative", Protocol: hostipc.Protocol{Major: 1, Minor: 1}, Capabilities: []hostipc.Capability{hostipc.CapRuntime}, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer diagnostics.Close()
	if err := diagnostics.Call(context.Background(), hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "model_policy_status", Args: json.RawMessage(`{}`)}, &ipcOut); err == nil {
		t.Fatal("signed diagnostics gained operator controls")
	}
	data, err := json.MarshalIndent(map[string]any{"evidence": "actual signed AppKit controls and live Host IPC; isolated Store, controlled Browser/Provider", "reports": reports, "computer_host_constructed": false, "diagnostics_refused": true, "production_contacted": false}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(evidence, "signed-oracle.json"), append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}
