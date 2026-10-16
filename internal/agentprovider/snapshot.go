package agentprovider

import (
	"context"

	"github.com/edynasty/codebridge/internal/agentops"
	"github.com/edynasty/codebridge/internal/agentport"
)

// ReadSessionSnapshot never discovers a missing durable locator or executes a provider.
func (p *Provider) ReadSessionSnapshot(ctx context.Context, ref agentport.SessionRef, cursor int64, limit int, expected string) (agentport.SessionSnapshot, error) {
	h, ok := p.history.(interface {
		ReadSnapshot(context.Context, agentops.HarnessSessionRef, agentops.SessionReadRequest, string) (agentops.SessionPage, string, error)
	})
	if !ok {
		return agentport.SessionSnapshot{}, agentport.ErrHistoryUnavailable
	}
	page, revision, err := h.ReadSnapshot(ctx, agentops.HarnessSessionRef{Harness: p.id, ID: ref.NativeID, Locator: ref.Locator}, agentops.SessionReadRequest{After: cursor, Limit: limit}, expected)
	if err != nil {
		return agentport.SessionSnapshot{}, err
	}
	if page.Session.ID != ref.NativeID || page.Session.Locator != ref.Locator {
		return agentport.SessionSnapshot{}, agentport.ErrHistoryUnsafe
	}
	return agentport.SessionSnapshot{Page: projectSessionPage(p.id, ref, page), Revision: revision}, nil
}

var _ agentport.SnapshotHistory = (*Provider)(nil)
