package daemon

import (
	"errors"
	"path/filepath"
	"sort"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// NativeDevelopmentTrustStore provides the atomic store operation behind the
// ordinary user's single Full Development Access decision.
type NativeDevelopmentTrustStore interface {
	ReplaceNativeDevelopmentGrants(NativeFileGrant, NativeShellGrant) (NativeDevelopmentGrants, error)
	RevokeNativeDevelopmentGrants(CallerClass, string, string) (NativeDevelopmentGrants, error)
}

type NativeDevelopmentGrants struct {
	Files NativeFileGrant  `json:"files"`
	Shell NativeShellGrant `json:"shell"`
}

type nativeDevelopmentAccessInput struct {
	CallerClass CallerClass `json:"caller_class"`
	ConfirmFull bool        `json:"confirm_full_development_access"`
}

type nativeDevelopmentAccessStatus struct {
	State          string            `json:"state"`
	PrincipalID    string            `json:"principal_id,omitempty"`
	PrincipalLabel string            `json:"principal_label,omitempty"`
	Files          *NativeFileGrant  `json:"files,omitempty"`
	Shell          *NativeShellGrant `json:"shell,omitempty"`
}

func fullNativeFileGrant(g *NativeFileGrant) bool {
	if g == nil || !g.RevokedAt.IsZero() || !g.Broad || len(g.Roots) != 1 || g.Roots[0] != string(filepath.Separator) {
		return false
	}
	actions := append([]string(nil), g.Actions...)
	sort.Strings(actions)
	return len(actions) == 4 && actions[0] == "edit" && actions[1] == "list" && actions[2] == "read" && actions[3] == "write"
}

func (d *Daemon) nativeDevelopmentStore() NativeDevelopmentTrustStore {
	if d.nativeFiles == nil || d.nativeShell == nil || d.nativeFiles.trust == nil || d.nativeShell.trust == nil {
		return nil
	}
	// Both gates are constructed from cfg.Store. Resolve the transaction owner
	// from that single source instead of trusting two independent interface
	// assertions that could accidentally point at different stores in tests or
	// future wiring.
	store, ok := d.cfg.Store.(NativeDevelopmentTrustStore)
	if !ok {
		return nil
	}
	return store
}

func (d *Daemon) nativeDevelopmentAccessStatus(class CallerClass) (nativeDevelopmentAccessStatus, error) {
	store := d.nativeDevelopmentStore()
	if store == nil || !nativeFileClass(class) {
		return nativeDevelopmentAccessStatus{}, errors.New("native_development_access_unwired")
	}
	principalID, label, err := d.nativeFilePrincipal(class)
	if err != nil {
		return nativeDevelopmentAccessStatus{}, err
	}
	files, err := d.nativeFiles.trust.LiveNativeFileGrant(class, principalID)
	if err != nil {
		return nativeDevelopmentAccessStatus{}, err
	}
	shell, err := d.nativeShell.trust.LiveNativeShellGrant(class, principalID)
	if err != nil {
		return nativeDevelopmentAccessStatus{}, err
	}
	state := "disabled"
	if fullNativeFileGrant(files) && shell != nil && shell.RevokedAt.IsZero() {
		state = "enabled"
	} else if files != nil || shell != nil {
		state = "partial"
	}
	return nativeDevelopmentAccessStatus{State: state, PrincipalID: principalID, PrincipalLabel: label, Files: files, Shell: shell}, nil
}

func (d *Daemon) grantNativeDevelopmentAccess(in nativeDevelopmentAccessInput) (nativeDevelopmentAccessStatus, error) {
	store := d.nativeDevelopmentStore()
	if store == nil {
		return nativeDevelopmentAccessStatus{}, errors.New("native_development_access_unwired")
	}
	if !nativeFileClass(in.CallerClass) || !in.ConfirmFull {
		return nativeDevelopmentAccessStatus{}, errors.New("full_development_confirmation_required")
	}
	principalID, label, err := d.nativeFilePrincipal(in.CallerClass)
	if err != nil {
		return nativeDevelopmentAccessStatus{}, err
	}
	// Stop shell descendants first, then serialize every Native Files effect.
	// The shell revoking gate keeps new Bash admissions closed while the single
	// store transaction replaces both authorities.
	d.nativeShell.stopActive(false)
	defer d.nativeShell.resumeAdmissions()
	d.nativeFiles.mu.Lock()
	defer d.nativeFiles.mu.Unlock()
	pair, err := store.ReplaceNativeDevelopmentGrants(
		NativeFileGrant{CallerClass: in.CallerClass, PrincipalID: principalID, PrincipalLabel: label,
			Roots: []string{string(filepath.Separator)}, Actions: append([]string(nil), nativeFileActions...), Broad: true},
		NativeShellGrant{CallerClass: in.CallerClass, PrincipalID: principalID, PrincipalLabel: label, Scope: "macos_user_identity"},
	)
	if err != nil {
		return nativeDevelopmentAccessStatus{}, err
	}
	d.nativeFiles.generation++
	d.nativeShell.mu.Lock()
	d.nativeShell.generation++
	d.nativeShell.mu.Unlock()
	return nativeDevelopmentAccessStatus{State: "enabled", PrincipalID: principalID, PrincipalLabel: label, Files: &pair.Files, Shell: &pair.Shell}, nil
}

func (d *Daemon) revokeNativeDevelopmentAccess(class CallerClass) (nativeDevelopmentAccessStatus, error) {
	store := d.nativeDevelopmentStore()
	if store == nil || !nativeFileClass(class) {
		return nativeDevelopmentAccessStatus{}, errors.New("native_development_access_unwired")
	}
	principalID, label, err := d.nativeFilePrincipal(class)
	if err != nil {
		return nativeDevelopmentAccessStatus{}, err
	}
	d.nativeShell.stopActive(false)
	defer d.nativeShell.resumeAdmissions()
	d.nativeFiles.mu.Lock()
	defer d.nativeFiles.mu.Unlock()
	if _, err := store.RevokeNativeDevelopmentGrants(class, principalID, "signed_owner_app_full_development"); err != nil {
		return nativeDevelopmentAccessStatus{}, err
	}
	d.nativeFiles.generation++
	d.nativeShell.mu.Lock()
	d.nativeShell.generation++
	d.nativeShell.mu.Unlock()
	return nativeDevelopmentAccessStatus{State: "disabled", PrincipalID: principalID, PrincipalLabel: label}, nil
}

func nativeDevelopmentAccessHostError(err error) *hostipc.Error {
	if err == nil {
		return nil
	}
	switch reason := err.Error(); reason {
	case "remote_principal_unconfigured", "full_development_confirmation_required", "invalid_caller_class":
		return hostipc.NewError(hostipc.CodeInvalidParams, reason, "full development access request was refused")
	default:
		return hostipc.NewError(hostipc.CodeInternal, "native_development_access_failed", "full development access state could not be confirmed")
	}
}
