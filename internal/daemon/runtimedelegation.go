package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

func decodeDelegateParams(raw json.RawMessage, target any) *hostipc.Error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(target) != nil {
		return hostipc.NewError(hostipc.CodeInvalidParams, "delegate_args_invalid", "typed delegation args are required and unknown fields are refused")
	}
	var extra any
	if !errors.Is(dec.Decode(&extra), io.EOF) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return hostipc.NewError(hostipc.CodeInvalidParams, "delegate_args_invalid", "exactly one typed argument object is required")
	}
	return nil
}

type delegateCancelInput struct {
	RunID string `json:"run_id"`
}
type delegateRevokeInput struct {
	RunID   string `json:"run_id"`
	GrantID string `json:"grant_id"`
}
type browseGrantsInput struct {
	After string `json:"after"`
}
type browseGrantRevokeInput struct {
	Target         runtime.BrowseGrantTarget `json:"target"`
	AffectedRunIDs []string                  `json:"affected_run_ids"`
}

func (d *Daemon) browseGrantsStatus(in browseGrantsInput) (runtime.BrowseGrantsPage, error) {
	store, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok {
		return runtime.BrowseGrantsPage{}, errors.New("unavailable: delegate_control_unwired")
	}
	return store.store.BrowseGrantsStatus(in.After, time.Now())
}

func (d *Daemon) revokeBrowseGrant(in browseGrantRevokeInput) (runtime.DelegateRevokeResult, error) {
	store, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok || d.cfg.Agents == nil {
		return runtime.DelegateRevokeResult{}, errors.New("unavailable: delegate_control_unwired")
	}
	return d.revokeBrowserAuthority(in.Target.GrantID, func() (runtime.DelegateRevokeResult, error) {
		return store.store.RevokeBrowseGrant(in.Target, in.AffectedRunIDs, time.Now())
	})
}

type delegateControlResult struct {
	RunID           string `json:"run_id"`
	Status          string `json:"status"`
	CancelRequested bool   `json:"cancel_requested"`
	CleanupComplete bool   `json:"cleanup_complete"`
}
type modelPolicyStatus struct {
	Role            string `json:"role"`
	Enabled         bool   `json:"enabled"`
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	Thinking        string `json:"thinking"`
	MaxTaskBytes    int    `json:"max_task_bytes"`
	MaxWallSeconds  int    `json:"max_wall_seconds"`
	BindingRevision string `json:"binding_revision"`
	Qualification   string `json:"qualification"`
}

func (d *Daemon) delegatePolicyStatus() modelPolicyStatus {
	p := d.cfg.ModelPolicy.BrowserExecutor.effective()
	return modelPolicyStatus{Role: "browser_executor", Enabled: p.Enabled, Provider: p.Provider, Model: p.Model, Thinking: p.Thinking, MaxTaskBytes: p.MaxTaskBytes, MaxWallSeconds: p.MaxWallSeconds, BindingRevision: p.revision(), Qualification: "unknown"}
}

func (d *Daemon) cancelDelegateRun(in delegateCancelInput) (delegateControlResult, error) {
	var out delegateControlResult
	store, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok || d.cfg.Agents == nil {
		return out, errors.New("unavailable: delegate_control_unwired")
	}
	if !validRuntimeID(in.RunID, "run_") {
		return out, errors.New("invalid_state: run_id_invalid")
	}
	// The signed local operator is intentionally allowed to stop this role across
	// caller classes. No caller_class is accepted and no grant is created.
	run, err := store.store.RequestDelegateCancel(in.RunID, time.Now())
	if err != nil {
		return out, err
	}
	d.closeRunDelegate(in.RunID)
	if !run.Status.Terminal() {
		if err := d.cfg.Agents.Cancel(in.RunID); err != nil {
			return out, errors.New("unavailable: delegate_cleanup_unknown")
		}
	}
	actual, err := d.cfg.Agents.Get(in.RunID)
	if err != nil || !actual.Terminal {
		return out, errors.New("unavailable: delegate_cleanup_unknown")
	}
	return delegateControlResult{RunID: actual.ID, Status: actual.Status, CancelRequested: !actual.CancelRequestedAt.IsZero(), CleanupComplete: true}, nil
}

func validRuntimeID(id, prefix string) bool {
	if len(id) <= len(prefix) || len(id) > 256 || id[:len(prefix)] != prefix {
		return false
	}
	for _, r := range id[len(prefix):] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
func (d *Daemon) closeRunDelegate(id string) {
	d.delegateMu.Lock()
	var leases []*browserDelegateLease
	for _, lease := range d.delegates {
		if lease.run.ID == id {
			leases = append(leases, lease)
		}
	}
	d.delegateMu.Unlock()
	for _, lease := range leases {
		d.invalidateDelegate(lease)
	}
}

// Revoke is serialized with new MCP admissions and every affected browser's
// operation lane. Store commit is atomic; lifecycle drainage happens after all
// operation locks are released, never on a counted callback stack.
func (d *Daemon) revokeDelegateGrant(in delegateRevokeInput) (runtime.DelegateRevokeResult, error) {
	var out runtime.DelegateRevokeResult
	store, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok || d.cfg.Agents == nil {
		return out, errors.New("unavailable: delegate_control_unwired")
	}
	if !validRuntimeID(in.RunID, "run_") || in.GrantID == "" || len(in.GrantID) > 256 {
		return out, errors.New("invalid_state: delegate_target_invalid")
	}
	return d.revokeBrowserAuthority(in.GrantID, func() (runtime.DelegateRevokeResult, error) {
		return store.store.RevokeDelegateGrant(in.RunID, in.GrantID, time.Now())
	})
}

func (d *Daemon) revokeBrowserAuthority(grantID string, commit func() (runtime.DelegateRevokeResult, error)) (runtime.DelegateRevokeResult, error) {
	var out runtime.DelegateRevokeResult
	if grantID == "" || len(grantID) > 256 {
		return out, errors.New("invalid_state: delegate_target_invalid")
	}
	store, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok || d.cfg.Agents == nil {
		return out, errors.New("unavailable: delegate_control_unwired")
	}
	d.agentAdmission.Lock()
	runs, err := store.store.ActiveRuns()
	if err != nil {
		d.agentAdmission.Unlock()
		return out, err
	}
	browserIDs := map[string]bool{}
	for _, run := range runs {
		if run.Role != "browser_executor" {
			continue
		}
		authority, err := runtime.ParseDelegateAuthority(run.AuthorityDescriptor)
		if err != nil {
			continue
		}
		for _, grant := range authority.Grants {
			if grant.ID == grantID {
				browserIDs[authority.BrowserSessionID] = true
			}
		}
	}
	ids := make([]string, 0, len(browserIDs))
	for id := range browserIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	opens := make([]*browserSessionOpen, 0, len(ids))
	// Copy pointers under mu; never hold it while acquiring a per-browser lane.
	d.browser.mu.Lock()
	for _, id := range ids {
		if open := d.browser.engines[id]; open != nil {
			opens = append(opens, open)
		}
	}
	d.browser.mu.Unlock()
	for _, open := range opens {
		open.opMu.Lock()
	}
	out, err = commit()
	for i := len(opens) - 1; i >= 0; i-- {
		opens[i].opMu.Unlock()
	}
	d.agentAdmission.Unlock()
	if err != nil {
		return out, err
	}
	// Persistent fanout includes queued Runs even when no lease exists.
	for _, id := range out.AffectedRunIDs {
		d.closeRunDelegate(id)
	}
	for _, id := range out.AffectedRunIDs {
		if err := d.cfg.Agents.Cancel(id); err != nil {
			return out, errors.New("unavailable: delegate_cleanup_unknown")
		}
		actual, err := d.cfg.Agents.Get(id)
		if err != nil || !actual.Terminal {
			return out, errors.New("unavailable: delegate_cleanup_unknown")
		}
	}
	out.CleanupComplete = true
	return out, nil
}
