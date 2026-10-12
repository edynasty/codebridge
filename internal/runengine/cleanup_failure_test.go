package runengine

import (
	"context"
	"errors"
	"testing"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestCleanupFailureRetainsNativeOwnershipAndRefusesAcknowledgment(t *testing.T) {
	launches := make(chan testLaunch, 1)
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("cleanup-native")
		launches <- testLaunch{s, e}
		return e, nil
	}}
	m, store, spec := setup(t, p, 1)
	if err := m.SetPrepareExecution(func(runtime.Run, *agentport.StartSpec) (func(), error) {
		return func() { panic("authority lease still live") }, nil
	}); err != nil {
		t.Fatal(err)
	}
	r, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	launch := awaitLaunch(t, launches)
	eventually(t, func() bool { r, _ := store.GetRun(r.ID); return r != nil && r.ProviderSessionID != "" })
	close(launch.execution.release)
	if err := m.Close(); err == nil {
		t.Fatal("cleanup failure hidden at shutdown")
	}
	persisted, err := store.GetRun(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Status.Terminal() || persisted.Result.Output != "" {
		t.Fatalf("failed authority cleanup released ownership or published a result: status=%s output=%q", persisted.Status, persisted.Result.Output)
	}
	if err := m.Cancel(r.ID); err == nil {
		t.Fatal("cancellation acknowledged with failed authority cleanup")
	}
	if _, err := m.Start(context.Background(), spec); !errors.Is(err, ErrClosed) {
		t.Fatalf("admission after failed shutdown: %v", err)
	}
}
