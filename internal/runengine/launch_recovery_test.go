package runengine

import (
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestRecoveryWithoutDurableProcessIdentityDoesNotReleaseNativeOwner(t *testing.T) {
	m, store, spec := setup(t, testProvider{}, 1)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProviderSession(runtime.ProviderSession{ID: "psn_unbound_process", Provider: "test", NativeID: "launch-window", ProjectID: spec.ProjectID, CanResume: true}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: "run_unbound_process", SessionID: spec.SessionID, ProjectID: spec.ProjectID, Kind: runtime.RunAgent, Provider: "test", ProviderSessionID: "psn_unbound_process", Status: runtime.RunRunning, StartedAt: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	recovered, err := New(Config{Store: store, Providers: map[string]agentport.Provider{"test": testProvider{}}})
	if err == nil {
		_ = recovered.Close()
		t.Fatal("admitted work without proving disposal of a possibly launched provider")
	}
	r, err := store.GetRun("run_unbound_process")
	if err != nil || r.Status != runtime.RunRunning || r.ProviderSessionID != "psn_unbound_process" {
		t.Fatalf("unreconciled launch released native ownership: %+v %v", r, err)
	}
}
