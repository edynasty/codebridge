package daemon

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// NativeComputerTrustStore persists the owner's durable CodeBridge desktop
// delegation. macOS TCC remains an independent App-owned prerequisite.
type NativeComputerTrustStore interface {
	CreateNativeComputerGrant(NativeComputerGrant) (NativeComputerGrant, error)
	LiveNativeComputerGrant(CallerClass, string) (*NativeComputerGrant, error)
	ListNativeComputerGrants() ([]NativeComputerGrant, error)
	RevokeNativeComputerGrant(string, string) (NativeComputerGrant, error)
	ActiveComputerSessionIDs(CallerClass) ([]string, error)
}

type NativeComputerGrant struct {
	ID             string      `json:"grant_id"`
	CallerClass    CallerClass `json:"caller_class"`
	PrincipalID    string      `json:"principal_id"`
	PrincipalLabel string      `json:"principal_label"`
	CanObserve     bool        `json:"can_observe"`
	CanInput       bool        `json:"can_input"`
	Displays       []string    `json:"displays"`
	AppSelectors   []string    `json:"app_selectors"`
	CreatedAt      time.Time   `json:"created_at"`
	RevokedAt      time.Time   `json:"revoked_at,omitzero"`
	RevokeReason   string      `json:"revoke_reason,omitempty"`
}

type nativeComputerGate struct {
	mu         sync.Mutex
	trust      NativeComputerTrustStore
	generation uint64
}

func (g *nativeComputerGate) effectiveLiveGrant(class CallerClass, principalID string) (*NativeComputerGrant, error) {
	grant, err := g.trust.LiveNativeComputerGrant(class, principalID)
	if err != nil || grant != nil {
		return grant, err
	}
	if class == CallerRemoteAI && principalID != PrincipalAllRemote {
		return g.trust.LiveNativeComputerGrant(CallerRemoteAI, PrincipalAllRemote)
	}
	return nil, nil
}

type nativeComputerTrustGrantInput struct {
	CallerClass   CallerClass `json:"caller_class"`
	PrincipalID   string      `json:"principal_id,omitempty"`
	CanInput      bool        `json:"can_input"`
	Displays      []string    `json:"displays"`
	AppSelectors  []string    `json:"app_selectors"`
	ConfirmAccess bool        `json:"confirm_desktop_access"`
	ConfirmInput  bool        `json:"confirm_input_control"`
}

type nativeComputerTrustStatus struct {
	PrincipalID    string                `json:"principal_id,omitempty"`
	PrincipalLabel string                `json:"principal_label,omitempty"`
	Generation     uint64                `json:"generation"`
	Grants         []NativeComputerGrant `json:"grants"`
}

func (d *Daemon) nativeComputerTrustStatus(class CallerClass) (nativeComputerTrustStatus, error) {
	return d.nativeComputerTrustStatusFor(class, "")
}

func (d *Daemon) nativeComputerTrustStatusFor(class CallerClass, explicitPrincipalID string) (nativeComputerTrustStatus, error) {
	if d.nativeComputer == nil || d.nativeComputer.trust == nil {
		return nativeComputerTrustStatus{}, errors.New("native_computer_trust_unwired")
	}
	d.nativeComputer.mu.Lock()
	defer d.nativeComputer.mu.Unlock()
	principalID, label, err := d.resolveOperatorPrincipal(class, explicitPrincipalID)
	if err != nil {
		return nativeComputerTrustStatus{}, err
	}
	grants, err := d.nativeComputer.trust.ListNativeComputerGrants()
	if err != nil {
		return nativeComputerTrustStatus{}, err
	}
	visible := make([]NativeComputerGrant, 0, len(grants))
	for _, grant := range grants {
		if grant.CallerClass == class && (grant.PrincipalID == principalID || (class == CallerRemoteAI && grant.PrincipalID == PrincipalAllRemote && grant.RevokedAt.IsZero())) {
			visible = append(visible, grant)
		}
	}
	return nativeComputerTrustStatus{PrincipalID: principalID, PrincipalLabel: label, Generation: d.nativeComputer.generation, Grants: visible}, nil
}

func canonicalDesktopScope(values []string, fallback string, max int) ([]string, error) {
	if len(values) == 0 {
		values = []string{fallback}
	}
	if len(values) > max {
		return nil, errors.New("native_computer_scope_invalid")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 256 {
			return nil, errors.New("native_computer_scope_invalid")
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out, nil
}

func (d *Daemon) createNativeComputerTrust(in nativeComputerTrustGrantInput) (NativeComputerGrant, error) {
	if d.nativeComputer == nil || d.nativeComputer.trust == nil {
		return NativeComputerGrant{}, errors.New("native_computer_trust_unwired")
	}
	if !nativeFileClass(in.CallerClass) {
		return NativeComputerGrant{}, errors.New("invalid_caller_class")
	}
	if !in.ConfirmAccess || in.CanInput && !in.ConfirmInput {
		return NativeComputerGrant{}, errors.New("desktop_access_confirmation_required")
	}
	displays, err := canonicalDesktopScope(in.Displays, "*", 32)
	if err != nil {
		return NativeComputerGrant{}, err
	}
	selectors, err := canonicalDesktopScope(in.AppSelectors, "*", 64)
	if err != nil {
		return NativeComputerGrant{}, err
	}
	principalID, label, err := d.resolveOperatorPrincipal(in.CallerClass, in.PrincipalID)
	if err != nil {
		return NativeComputerGrant{}, err
	}
	d.nativeComputer.mu.Lock()
	defer d.nativeComputer.mu.Unlock()
	if existing, err := d.nativeComputer.trust.LiveNativeComputerGrant(in.CallerClass, principalID); err != nil {
		return NativeComputerGrant{}, err
	} else if existing != nil {
		return NativeComputerGrant{}, errors.New("native_computer_live_grant_exists")
	}
	grant, err := d.nativeComputer.trust.CreateNativeComputerGrant(NativeComputerGrant{
		CallerClass: in.CallerClass, PrincipalID: principalID, PrincipalLabel: label,
		CanObserve: true, CanInput: in.CanInput, Displays: displays, AppSelectors: selectors,
	})
	if err == nil {
		d.nativeComputer.generation++
	}
	return grant, err
}

func (d *Daemon) revokeNativeComputerTrust(ctx context.Context, id string) (NativeComputerGrant, error) {
	if d.nativeComputer == nil || d.nativeComputer.trust == nil {
		return NativeComputerGrant{}, errors.New("native_computer_trust_unwired")
	}
	if !strings.HasPrefix(id, "ncg_") || len(id) > 256 {
		return NativeComputerGrant{}, errors.New("native_computer_grant_invalid")
	}
	d.nativeComputer.mu.Lock()
	grant, err := d.nativeComputer.trust.RevokeNativeComputerGrant(id, "signed_owner_app")
	if err == nil {
		d.nativeComputer.generation++
	}
	d.nativeComputer.mu.Unlock()
	if err != nil {
		return NativeComputerGrant{}, err
	}
	ids, listErr := d.nativeComputer.trust.ActiveComputerSessionIDs(grant.CallerClass)
	if listErr != nil {
		return grant, listErr
	}
	broker := computerBrokerStore(d.cfg.Store)
	psStore, _ := d.cfg.Store.(principalSessionStore)
	for _, computerSessionID := range ids {
		if broker != nil && psStore != nil {
			if rec, err := broker.GetComputerSession(computerSessionID); err == nil {
				if parent, err := psStore.RuntimeSession(rec.SessionID); err == nil && parent != nil && parent.PrincipalID != "" {
					if d.hasLiveNativeComputerGrantForPrincipal(grant.CallerClass, parent.PrincipalID) {
						continue
					}
					_, _ = d.stopComputer(withCallerPrincipal(ctx, CallerPrincipal{ID: parent.PrincipalID}), grant.CallerClass, computerSessionID)
					continue
				}
			}
		}
		_, _ = d.stopComputer(ctx, grant.CallerClass, computerSessionID)
	}
	return grant, nil
}

func (d *Daemon) hasLiveNativeComputerGrantCtx(ctx context.Context, class CallerClass) bool {
	if d.nativeComputer == nil || d.nativeComputer.trust == nil {
		return false
	}
	d.nativeComputer.mu.Lock()
	defer d.nativeComputer.mu.Unlock()
	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil {
		return false
	}
	grant, err := d.nativeComputer.effectiveLiveGrant(class, principalID)
	return err == nil && grant != nil
}

func (d *Daemon) hasLiveNativeComputerGrantForPrincipal(class CallerClass, principalID string) bool {
	if d.nativeComputer == nil || d.nativeComputer.trust == nil || strings.TrimSpace(principalID) == "" {
		return false
	}
	d.nativeComputer.mu.Lock()
	defer d.nativeComputer.mu.Unlock()
	grant, err := d.nativeComputer.effectiveLiveGrant(class, principalID)
	return err == nil && grant != nil
}

func nativeComputerTrustHostError(err error) *hostipc.Error {
	if err == nil {
		return nil
	}
	switch reason := err.Error(); reason {
	case "remote_principal_unconfigured", "invalid_principal_id", "desktop_access_confirmation_required", "native_computer_live_grant_exists", "native_computer_scope_invalid", "native_computer_grant_invalid", "invalid_caller_class":
		return hostipc.NewError(hostipc.CodeInvalidParams, reason, "native Computer owner trust request was refused")
	default:
		return hostipc.NewError(hostipc.CodeInternal, "native_computer_trust_failed", "durable native Computer trust state could not be confirmed")
	}
}

func scopeContains(scope []string, value string) bool {
	for _, item := range scope {
		if item == "*" || item == value {
			return true
		}
	}
	return false
}

// lockNativeComputerGrant returns with the trust mutex held when durable
// authority is present. The caller must invoke release after the App operation,
// which makes revocation wait for the bounded in-flight operation to finish.
func (d *Daemon) lockNativeComputerGrant(class CallerClass, verb, display string) (*NativeComputerGrant, func(), error) {
	return d.lockNativeComputerGrantCtx(context.Background(), class, verb, display)
}

func (d *Daemon) lockNativeComputerGrantCtx(ctx context.Context, class CallerClass, verb, display string) (*NativeComputerGrant, func(), error) {
	if d.nativeComputer == nil || d.nativeComputer.trust == nil {
		return nil, func() {}, errors.New("native_computer_grant_required")
	}
	d.nativeComputer.mu.Lock()
	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil {
		d.nativeComputer.mu.Unlock()
		return nil, func() {}, errors.New("trusted_principal_required")
	}
	grant, err := d.nativeComputer.effectiveLiveGrant(class, principalID)
	if err != nil || grant == nil {
		d.nativeComputer.mu.Unlock()
		return nil, func() {}, errors.New("native_computer_grant_required")
	}
	if verb == verbComputerInput && !grant.CanInput || verb == verbComputerObserve && !grant.CanObserve || display != "" && !scopeContains(grant.Displays, display) {
		d.nativeComputer.mu.Unlock()
		return nil, func() {}, errors.New("native_computer_scope_denied")
	}
	return grant, d.nativeComputer.mu.Unlock, nil
}
