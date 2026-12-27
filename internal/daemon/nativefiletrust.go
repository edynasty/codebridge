package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/edynasty/codebridge/internal/hostipc"
)

var nativeFileActions = []string{"edit", "list", "read", "write"}

type nativeFileTrustGrantInput struct {
	CallerClass  CallerClass `json:"caller_class"`
	PrincipalID  string      `json:"principal_id,omitempty"`
	Roots        []string    `json:"roots"`
	Actions      []string    `json:"actions"`
	ConfirmBroad bool        `json:"confirm_broad"`
}

type nativeFileTrustRevokeInput struct {
	GrantID string `json:"grant_id"`
}

type nativeFileTrustStatus struct {
	PrincipalID    string            `json:"principal_id,omitempty"`
	PrincipalLabel string            `json:"principal_label,omitempty"`
	Grants         []NativeFileGrant `json:"grants"`
}

// CanonicalNativeFileRoots validates, symlink-resolves, deduplicates, and sorts
// absolute directory roots for Native Files grants.
func CanonicalNativeFileRoots(roots []string) ([]string, error) {
	return canonicalNativeFileRoots(roots)
}

// CanonicalNativeFileActions validates, deduplicates, and sorts Native Files actions.
func CanonicalNativeFileActions(actions []string) ([]string, error) {
	return canonicalNativeFileActions(actions)
}

func canonicalNativeFileRoots(roots []string) ([]string, error) {
	if len(roots) == 0 || len(roots) > 64 {
		return nil, errors.New("native_files_roots_invalid")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(roots))
	for _, root := range roots {
		if runtime.GOOS == "windows" && root == "/" {
			if !seen["/"] {
				seen["/"], out = true, append(out, "/")
			}
			continue
		}
		if !filepath.IsAbs(root) || len(root) > 4096 {
			return nil, errors.New("native_files_roots_invalid")
		}
		real, err := filepath.EvalSymlinks(filepath.Clean(root))
		if err != nil {
			return nil, errors.New("native_files_root_unavailable")
		}
		info, err := os.Stat(real)
		if err != nil || !info.IsDir() {
			return nil, errors.New("native_files_root_not_directory")
		}
		if !seen[real] {
			seen[real], out = true, append(out, real)
		}
	}
	sort.Strings(out)
	return out, nil
}

func canonicalNativeFileActions(actions []string) ([]string, error) {
	if len(actions) == 0 || len(actions) > len(nativeFileActions) {
		return nil, errors.New("native_files_actions_invalid")
	}
	seen := map[string]bool{}
	for _, action := range actions {
		switch action {
		case "read", "list", "write", "edit":
			seen[action] = true
		default:
			return nil, errors.New("native_files_actions_invalid")
		}
	}
	out := make([]string, 0, len(seen))
	for action := range seen {
		out = append(out, action)
	}
	sort.Strings(out)
	return out, nil
}

func (d *Daemon) nativeFileTrustStatus(class CallerClass) (nativeFileTrustStatus, error) {
	return d.nativeFileTrustStatusFor(class, "")
}

func (d *Daemon) nativeFileTrustStatusFor(class CallerClass, explicitPrincipalID string) (nativeFileTrustStatus, error) {
	if d.nativeFiles == nil || d.nativeFiles.trust == nil {
		return nativeFileTrustStatus{}, errors.New("native_files_trust_unwired")
	}
	d.nativeFiles.mu.Lock()
	defer d.nativeFiles.mu.Unlock()
	principalID, label, err := d.resolveOperatorPrincipal(class, explicitPrincipalID)
	if err != nil {
		return nativeFileTrustStatus{}, err
	}
	grants, err := d.nativeFiles.trust.ListNativeFileGrants()
	return nativeFileTrustStatus{PrincipalID: principalID, PrincipalLabel: label, Grants: grants}, err
}

func (d *Daemon) createNativeFileTrust(in nativeFileTrustGrantInput) (NativeFileGrant, error) {
	if d.nativeFiles == nil || d.nativeFiles.trust == nil {
		return NativeFileGrant{}, errors.New("native_files_trust_unwired")
	}
	if !nativeFileClass(in.CallerClass) {
		return NativeFileGrant{}, errors.New("invalid_caller_class")
	}
	principalID, label, err := d.resolveOperatorPrincipal(in.CallerClass, in.PrincipalID)
	if err != nil {
		return NativeFileGrant{}, err
	}
	roots, err := canonicalNativeFileRoots(in.Roots)
	if err != nil {
		return NativeFileGrant{}, err
	}
	actions, err := canonicalNativeFileActions(in.Actions)
	if err != nil {
		return NativeFileGrant{}, err
	}
	broad := len(roots) == 1 && (roots[0] == string(filepath.Separator) || roots[0] == "/" || roots[0] == filepath.Dir(roots[0]))
	if broad && !in.ConfirmBroad {
		return NativeFileGrant{}, errors.New("broad_scope_confirmation_required")
	}
	d.nativeFiles.mu.Lock()
	defer d.nativeFiles.mu.Unlock()
	if existing, err := d.nativeFiles.trust.LiveNativeFileGrant(in.CallerClass, principalID); err != nil {
		return NativeFileGrant{}, err
	} else if existing != nil {
		return NativeFileGrant{}, errors.New("native_files_live_grant_exists")
	}
	grant, err := d.nativeFiles.trust.CreateNativeFileGrant(NativeFileGrant{CallerClass: in.CallerClass, PrincipalID: principalID, PrincipalLabel: label, Roots: roots, Actions: actions, Broad: broad})
	if err == nil {
		d.nativeFiles.generation++
	}
	return grant, err
}

func (d *Daemon) revokeNativeFileTrust(id string) (NativeFileGrant, error) {
	if d.nativeFiles == nil || d.nativeFiles.trust == nil {
		return NativeFileGrant{}, errors.New("native_files_trust_unwired")
	}
	if !strings.HasPrefix(id, "nfg_") || len(id) > 256 {
		return NativeFileGrant{}, errors.New("native_files_grant_invalid")
	}
	d.nativeFiles.mu.Lock()
	defer d.nativeFiles.mu.Unlock()
	grant, err := d.nativeFiles.trust.RevokeNativeFileGrant(id, "signed_owner_app")
	if err == nil {
		d.nativeFiles.generation++
	}
	return grant, err
}

func nativeFileTrustHostError(err error) *hostipc.Error {
	if err == nil {
		return nil
	}
	reason := err.Error()
	switch reason {
	case "remote_principal_unconfigured", "invalid_principal_id", "broad_scope_confirmation_required", "native_files_live_grant_exists", "native_files_roots_invalid", "native_files_root_unavailable", "native_files_root_not_directory", "native_files_actions_invalid", "native_files_grant_invalid", "invalid_caller_class":
		return hostipc.NewError(hostipc.CodeInvalidParams, reason, "Native Files owner trust request was refused")
	default:
		return hostipc.NewError(hostipc.CodeInternal, "native_files_trust_failed", "durable Native Files trust state could not be confirmed")
	}
}
