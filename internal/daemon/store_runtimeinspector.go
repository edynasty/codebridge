package daemon

import (
	"context"

	"github.com/edynasty/codebridge/internal/runtime"
)

type runtimeInspectorStore interface {
	RuntimeRuns(context.Context, runtime.RunsListArgs, func(string) string) (runtime.RunsListDetail, error)
	RuntimeInspect(context.Context, runtime.RunInspectArgs, func(string) string) (runtime.RunInspectDetail, error)
	RuntimeToolCalls(context.Context, runtime.ToolCallsListArgs, func(string) string) (runtime.ToolCallsListDetail, error)
	RuntimeToolCallDetail(context.Context, runtime.ToolCallDetailArgs, func(string) string) (runtime.ToolCallDetailView, error)
	RuntimeDeleteToolCalls(context.Context, runtime.ToolCallsDeleteArgs) (runtime.ToolCallsDeleteDetail, error)
	RuntimeDeleteRuns(context.Context, runtime.RunsDeleteArgs) (runtime.RunsDeleteDetail, error)
}

func (a *runtimeStoreAdapter) RuntimeRuns(ctx context.Context, in runtime.RunsListArgs, redact func(string) string) (runtime.RunsListDetail, error) {
	return a.store.InspectorRuns(ctx, in, redact)
}
func (a *runtimeStoreAdapter) RuntimeInspect(ctx context.Context, in runtime.RunInspectArgs, redact func(string) string) (runtime.RunInspectDetail, error) {
	return a.store.InspectRun(ctx, in, redact)
}
func (a *runtimeStoreAdapter) RuntimeToolCalls(ctx context.Context, in runtime.ToolCallsListArgs, redact func(string) string) (runtime.ToolCallsListDetail, error) {
	return a.store.ListToolCalls(ctx, in, redact)
}
func (a *runtimeStoreAdapter) RuntimeToolCallDetail(ctx context.Context, in runtime.ToolCallDetailArgs, redact func(string) string) (runtime.ToolCallDetailView, error) {
	return a.store.GetToolCall(ctx, in.CallID, redact)
}
func (a *runtimeStoreAdapter) RuntimeDeleteToolCalls(ctx context.Context, in runtime.ToolCallsDeleteArgs) (runtime.ToolCallsDeleteDetail, error) {
	return a.store.DeleteToolCalls(ctx, in)
}
func (a *runtimeStoreAdapter) RuntimeDeleteRuns(ctx context.Context, in runtime.RunsDeleteArgs) (runtime.RunsDeleteDetail, error) {
	return a.store.DeleteRuns(ctx, in)
}

type runtimeMaintenanceStore interface {
	MaintainRuntimeStore(context.Context) (runtime.MaintenanceReport, error)
}

func (a *runtimeStoreAdapter) RecordMCPToolCall(ctx context.Context, rec runtime.ToolCallRecord) (string, error) {
	return a.store.RecordToolCall(ctx, rec)
}

func (a *runtimeStoreAdapter) MaintainRuntimeStore(ctx context.Context) (runtime.MaintenanceReport, error) {
	return a.store.Maintain(ctx)
}
