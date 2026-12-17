package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

// NativeShellTrustStore persists explicit owner authority for arbitrary shell
// execution. It is separate from Native Files because cwd is not a sandbox.
type NativeShellTrustStore interface {
	CreateNativeShellGrant(NativeShellGrant) (NativeShellGrant, error)
	LiveNativeShellGrant(CallerClass, string) (*NativeShellGrant, error)
	ListNativeShellGrants() ([]NativeShellGrant, error)
	RevokeNativeShellGrant(string, string) (NativeShellGrant, error)
}

type NativeShellAuditStore interface {
	AuditNativeShell(context.Context, NativeShellAudit) error
}

type NativeShellGrant struct {
	ID             string      `json:"grant_id"`
	CallerClass    CallerClass `json:"caller_class"`
	PrincipalID    string      `json:"principal_id"`
	PrincipalLabel string      `json:"principal_label"`
	Scope          string      `json:"scope"`
	Roots          []string    `json:"roots,omitempty"`
	AllowNetwork   bool        `json:"allow_network"`
	CreatedAt      time.Time   `json:"created_at"`
	RevokedAt      time.Time   `json:"revoked_at,omitzero"`
	RevokeReason   string      `json:"revoke_reason,omitempty"`
}

type NativeShellAudit struct {
	Operation     string      `json:"operation"`
	Phase         string      `json:"phase"`
	CallerClass   CallerClass `json:"caller_class,omitempty"`
	PrincipalID   string      `json:"principal_id,omitempty"`
	GrantID       string      `json:"grant_id,omitempty"`
	Generation    uint64      `json:"grant_generation"`
	Cwd           string      `json:"cwd,omitempty"`
	CommandSHA256 string      `json:"command_sha256,omitempty"`
	ExitCode      int         `json:"exit_code,omitempty"`
	TimedOut      bool        `json:"timed_out,omitempty"`
	Cancelled     bool        `json:"cancelled,omitempty"`
}

func (a *runtimeStoreAdapter) AuditNativeShell(ctx context.Context, ev NativeShellAudit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return a.store.Update(func(tx *runtime.Tx) error {
		_, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamSystem, Source: runtime.SourceSystem, Kind: "native_shell." + ev.Phase, At: time.Now(), Payload: string(payload)})
		return err
	})
}

type nativeShellGate struct {
	mu         sync.Mutex
	cond       *sync.Cond
	generation uint64
	closed     bool
	revoking   bool
	next       uint64
	active     map[uint64]context.CancelFunc
	audit      NativeShellAuditStore
	trust      NativeShellTrustStore
	redact     func(string) string
}

func newNativeShellGate(audit NativeShellAuditStore, trust NativeShellTrustStore) *nativeShellGate {
	g := &nativeShellGate{audit: audit, trust: trust, active: make(map[uint64]context.CancelFunc)}
	g.cond = sync.NewCond(&g.mu)
	return g
}

func nativeShellCommandDigest(command string) string {
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:])
}

func (g *nativeShellGate) effectiveLiveGrant(class CallerClass, principalID string) (*NativeShellGrant, error) {
	grant, err := g.trust.LiveNativeShellGrant(class, principalID)
	if err != nil || grant != nil {
		return grant, err
	}
	if class == CallerRemoteAI && principalID != PrincipalAllRemote {
		return g.trust.LiveNativeShellGrant(CallerRemoteAI, PrincipalAllRemote)
	}
	return nil, nil
}

func (g *nativeShellGate) record(ctx context.Context, ev NativeShellAudit) error {
	if g.audit == nil {
		return errors.New("native shell audit unavailable")
	}
	if g.redact != nil {
		ev.Cwd = g.redact(ev.Cwd)
	}
	return g.audit.AuditNativeShell(ctx, ev)
}

func (g *nativeShellGate) finish(id uint64) {
	g.mu.Lock()
	if cancel := g.active[id]; cancel != nil {
		cancel()
		delete(g.active, id)
	}
	g.cond.Broadcast()
	g.mu.Unlock()
}

func (g *nativeShellGate) generationValue() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.generation
}

// stopActive blocks new admissions, cancels every process and waits until each
// process group has been reaped. The caller must invoke resumeAdmissions after
// a non-shutdown revocation attempt.
func (g *nativeShellGate) stopActive(closing bool) {
	g.mu.Lock()
	g.revoking = true
	if closing {
		g.closed = true
	}
	for _, cancel := range g.active {
		cancel()
	}
	for len(g.active) != 0 {
		g.cond.Wait()
	}
	g.mu.Unlock()
}

func (g *nativeShellGate) resumeAdmissions() {
	g.mu.Lock()
	if !g.closed {
		g.revoking = false
	}
	g.mu.Unlock()
}

type nativeShellTrustGrantInput struct {
	CallerClass CallerClass `json:"caller_class"`
	PrincipalID string      `json:"principal_id,omitempty"`
	ConfirmFull bool        `json:"confirm_full_user_shell"`
}

type nativeShellTrustRevokeInput struct {
	GrantID string `json:"grant_id"`
}

type nativeShellTrustStatus struct {
	PrincipalID    string             `json:"principal_id,omitempty"`
	PrincipalLabel string             `json:"principal_label,omitempty"`
	Scope          string             `json:"scope"`
	Grants         []NativeShellGrant `json:"grants"`
}

func (d *Daemon) nativeShellTrustStatus(class CallerClass) (nativeShellTrustStatus, error) {
	return d.nativeShellTrustStatusFor(class, "")
}

func (d *Daemon) nativeShellTrustStatusFor(class CallerClass, explicitPrincipalID string) (nativeShellTrustStatus, error) {
	if d.nativeShell == nil || d.nativeShell.trust == nil {
		return nativeShellTrustStatus{}, errors.New("native_shell_trust_unwired")
	}
	principalID, label, err := d.resolveOperatorPrincipal(class, explicitPrincipalID)
	if err != nil {
		return nativeShellTrustStatus{}, err
	}
	grants, err := d.nativeShell.trust.ListNativeShellGrants()
	return nativeShellTrustStatus{PrincipalID: principalID, PrincipalLabel: label, Scope: "macos_user_identity", Grants: grants}, err
}

func (d *Daemon) createNativeShellTrust(in nativeShellTrustGrantInput) (NativeShellGrant, error) {
	if d.nativeShell == nil || d.nativeShell.trust == nil {
		return NativeShellGrant{}, errors.New("native_shell_trust_unwired")
	}
	if !nativeFileClass(in.CallerClass) {
		return NativeShellGrant{}, errors.New("invalid_caller_class")
	}
	if !in.ConfirmFull {
		return NativeShellGrant{}, errors.New("full_user_shell_confirmation_required")
	}
	principalID, label, err := d.resolveOperatorPrincipal(in.CallerClass, in.PrincipalID)
	if err != nil {
		return NativeShellGrant{}, err
	}
	d.nativeShell.mu.Lock()
	defer d.nativeShell.mu.Unlock()
	if d.nativeShell.closed || d.nativeShell.revoking {
		return NativeShellGrant{}, errors.New("native_shell_unavailable")
	}
	if existing, err := d.nativeShell.trust.LiveNativeShellGrant(in.CallerClass, principalID); err != nil {
		return NativeShellGrant{}, err
	} else if existing != nil {
		return NativeShellGrant{}, errors.New("native_shell_live_grant_exists")
	}
	grant, err := d.nativeShell.trust.CreateNativeShellGrant(NativeShellGrant{CallerClass: in.CallerClass, PrincipalID: principalID, PrincipalLabel: label, Scope: "macos_user_identity", AllowNetwork: true})
	if err == nil {
		d.nativeShell.generation++
	}
	return grant, err
}

func (d *Daemon) revokeNativeShellTrust(id string) (NativeShellGrant, error) {
	if d.nativeShell == nil || d.nativeShell.trust == nil {
		return NativeShellGrant{}, errors.New("native_shell_trust_unwired")
	}
	if !strings.HasPrefix(id, "nsg_") || len(id) > 256 {
		return NativeShellGrant{}, errors.New("native_shell_grant_invalid")
	}
	d.nativeShell.stopActive(false)
	defer d.nativeShell.resumeAdmissions()
	d.nativeShell.mu.Lock()
	grant, err := d.nativeShell.trust.RevokeNativeShellGrant(id, "signed_owner_app")
	if err == nil {
		d.nativeShell.generation++
	}
	d.nativeShell.mu.Unlock()
	return grant, err
}

func nativeShellTrustHostError(err error) *hostipc.Error {
	if err == nil {
		return nil
	}
	switch reason := err.Error(); reason {
	case "remote_principal_unconfigured", "invalid_principal_id", "full_user_shell_confirmation_required", "native_shell_live_grant_exists", "native_shell_grant_invalid", "invalid_caller_class":
		return hostipc.NewError(hostipc.CodeInvalidParams, reason, "native shell owner trust request was refused")
	default:
		return hostipc.NewError(hostipc.CodeInternal, "native_shell_trust_failed", "durable native shell trust state could not be confirmed")
	}
}
