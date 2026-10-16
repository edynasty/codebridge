package daemon

import (
	"context"

	"github.com/edynasty/codebridge/internal/runtime"
)

type runtimeInspectorStore interface {
	RuntimeRuns(context.Context, runtime.RunsListArgs, func(string) string) (runtime.RunsListDetail, error)
	RuntimeInspect(context.Context, runtime.RunInspectArgs, func(string) string) (runtime.RunInspectDetail, error)
}

func (a *runtimeStoreAdapter) RuntimeRuns(ctx context.Context, in runtime.RunsListArgs, redact func(string) string) (runtime.RunsListDetail, error) {
	return a.store.InspectorRuns(ctx, in, redact)
}
func (a *runtimeStoreAdapter) RuntimeInspect(ctx context.Context, in runtime.RunInspectArgs, redact func(string) string) (runtime.RunInspectDetail, error) {
	return a.store.InspectRun(ctx, in, redact)
}
