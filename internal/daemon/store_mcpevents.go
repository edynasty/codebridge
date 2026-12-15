package daemon

import (
	"context"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

type mcpEventsStore interface {
	UpsertMCPEventSubscription(context.Context, runtime.MCPEventSubscription, time.Duration) (runtime.MCPEventSubscription, error)
	DeleteMCPEventSubscription(context.Context, string, string) (bool, error)
	ListMCPEventSubscriptions(context.Context, string, bool, time.Time) ([]runtime.MCPEventSubscription, error)
	RecordMCPEventDelivery(context.Context, string, int, string, time.Time) error
	RecordDotMessage(context.Context, runtime.DotMessage) (runtime.DotMessage, bool, error)
	UpdateDotMessageDelivery(context.Context, string, int, int, string) error
	GetDotMessage(context.Context, string) (runtime.DotMessage, error)
	ListDotMessages(context.Context, runtime.DotMessageListArgs) ([]runtime.DotMessage, error)
	ClearDotMessagesByChannel(context.Context, string) (int64, error)
}

func (a *runtimeStoreAdapter) UpsertMCPEventSubscription(ctx context.Context, sub runtime.MCPEventSubscription, rotationWindow time.Duration) (runtime.MCPEventSubscription, error) {
	return a.store.UpsertMCPEventSubscription(ctx, sub, rotationWindow)
}

func (a *runtimeStoreAdapter) DeleteMCPEventSubscription(ctx context.Context, principalID, id string) (bool, error) {
	return a.store.DeleteMCPEventSubscription(ctx, principalID, id)
}

func (a *runtimeStoreAdapter) ListMCPEventSubscriptions(ctx context.Context, eventName string, activeOnly bool, now time.Time) ([]runtime.MCPEventSubscription, error) {
	return a.store.ListMCPEventSubscriptions(ctx, eventName, activeOnly, now)
}

func (a *runtimeStoreAdapter) RecordMCPEventDelivery(ctx context.Context, id string, status int, errMsg string, at time.Time) error {
	return a.store.RecordMCPEventDelivery(ctx, id, status, errMsg, at)
}

func (a *runtimeStoreAdapter) RecordDotMessage(ctx context.Context, msg runtime.DotMessage) (runtime.DotMessage, bool, error) {
	return a.store.RecordDotMessage(ctx, msg)
}

func (a *runtimeStoreAdapter) UpdateDotMessageDelivery(ctx context.Context, messageID string, delivered, failed int, errMsg string) error {
	return a.store.UpdateDotMessageDelivery(ctx, messageID, delivered, failed, errMsg)
}

func (a *runtimeStoreAdapter) GetDotMessage(ctx context.Context, messageID string) (runtime.DotMessage, error) {
	return a.store.GetDotMessage(ctx, messageID)
}

func (a *runtimeStoreAdapter) ListDotMessages(ctx context.Context, in runtime.DotMessageListArgs) ([]runtime.DotMessage, error) {
	return a.store.ListDotMessages(ctx, in)
}

func (a *runtimeStoreAdapter) ClearDotMessagesByChannel(ctx context.Context, channel string) (int64, error) {
	return a.store.ClearDotMessagesByChannel(ctx, channel)
}
