package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/runtime"
)

var errFastPathOutsideProject = errors.New("permission_denied: path_outside_project")

type fastProjectBase struct {
	projectID     string
	rawRoot       string
	root          string
	cwd           string
	projectScoped bool
}

type fastBaseError struct {
	category string
	reason   string
}

func fastBatchTargetLabel(op, summary, rawProjectID, rawCwd string) string {
	if pid := strings.TrimSpace(rawProjectID); pid != "" {
		if relCwd := strings.TrimSpace(rawCwd); relCwd != "" {
			return "project:" + pid + "/" + relCwd
		}
		return "project:" + pid
	}
	if cwd := strings.TrimSpace(rawCwd); cwd != "" {
		return cwd
	}
	return fmt.Sprintf("%s(%s)", op, summary)
}

func grantPermitsAnyAction(grant *NativeFileGrant, actions []string, target string) bool {
	for _, action := range actions {
		if nativeFileGrantPermits(grant, action, target) {
			return true
		}
	}
	return false
}

// resolveFastProjectBase resolves either legacy cwd mode (projectID == "") or
// project-scoped mode (projectID != "") while the caller already holds
// d.nativeFiles.mu.RLock and a verified live NativeFileGrant.
func (d *Daemon) resolveFastProjectBase(grant *NativeFileGrant, rawProjectID, rawCwd string, requiredActions []string) (fastProjectBase, *fastBaseError) {
	projectID := strings.TrimSpace(rawProjectID)
	cwd := strings.TrimSpace(rawCwd)
	if projectID == "" {
		return fastProjectBase{
			cwd:           cwd,
			projectScoped: false,
		}, nil
	}
	if len(projectID) > 256 || strings.ContainsRune(projectID, 0) || !utf8.ValidString(projectID) {
		return fastProjectBase{}, &fastBaseError{category: "invalid_input", reason: "invalid_project_id"}
	}

	store, err := d.projectRegistry()
	if err != nil {
		return fastProjectBase{}, &fastBaseError{category: "unavailable", reason: "project_registry_unavailable"}
	}
	project, err := store.store.GetProject(projectID)
	if err != nil {
		if errors.Is(err, runtime.ErrNotFound) {
			return fastProjectBase{}, &fastBaseError{category: "not_found", reason: "project_not_found"}
		}
		return fastProjectBase{}, &fastBaseError{category: "unavailable", reason: "project_registry_operation_failed"}
	}
	if project.Status != runtime.ProjectActive {
		return fastProjectBase{}, &fastBaseError{category: "conflict", reason: "project_archived"}
	}
	if len(project.Roots) == 0 || strings.TrimSpace(project.Roots[0].Path) == "" {
		return fastProjectBase{}, &fastBaseError{category: "invalid_input", reason: "project_has_no_roots"}
	}

	rawRoot := filepath.Clean(strings.TrimSpace(project.Roots[0].Path))
	if !filepath.IsAbs(rawRoot) {
		return fastProjectBase{}, &fastBaseError{category: "invalid_input", reason: "project_root_invalid"}
	}

	canonicalRoot, err := filepath.EvalSymlinks(rawRoot)
	if err != nil {
		if !grantPermitsAnyAction(grant, requiredActions, rawRoot) {
			return fastProjectBase{}, &fastBaseError{category: "permission_denied", reason: "native_files_scope_denied"}
		}
		return fastProjectBase{}, &fastBaseError{category: "not_found", reason: "project_root_unavailable"}
	}
	canonicalRoot = filepath.Clean(canonicalRoot)
	if !grantPermitsAnyAction(grant, requiredActions, canonicalRoot) {
		return fastProjectBase{}, &fastBaseError{category: "permission_denied", reason: "native_files_scope_denied"}
	}
	info, err := os.Stat(canonicalRoot)
	if err != nil || !info.IsDir() {
		return fastProjectBase{}, &fastBaseError{category: "not_found", reason: "project_root_unavailable"}
	}

	effectiveCwd := canonicalRoot
	if cwd != "" {
		if len(cwd) > 4096 || strings.ContainsRune(cwd, 0) || !utf8.ValidString(cwd) {
			return fastProjectBase{}, &fastBaseError{category: "invalid_input", reason: "invalid_cwd"}
		}
		joined := filepath.Clean(cwd)
		if !filepath.IsAbs(joined) {
			joined = filepath.Clean(filepath.Join(canonicalRoot, joined))
			if !pathWithinRoot(joined, canonicalRoot) {
				return fastProjectBase{}, &fastBaseError{category: "permission_denied", reason: "path_outside_project"}
			}
		}
		if len(joined) > 4096 {
			return fastProjectBase{}, &fastBaseError{category: "invalid_input", reason: "path_too_long"}
		}
		canonicalCwd, err := filepath.EvalSymlinks(joined)
		if err != nil {
			return fastProjectBase{}, &fastBaseError{category: "not_found", reason: "cwd_not_found"}
		}
		canonicalCwd = filepath.Clean(canonicalCwd)
		if !pathWithinRoot(canonicalCwd, canonicalRoot) {
			return fastProjectBase{}, &fastBaseError{category: "permission_denied", reason: "path_outside_project"}
		}
		cwdInfo, err := os.Stat(canonicalCwd)
		if err != nil || !cwdInfo.IsDir() {
			return fastProjectBase{}, &fastBaseError{category: "invalid_input", reason: "cwd_not_directory"}
		}
		effectiveCwd = canonicalCwd
	}

	return fastProjectBase{
		projectID:     projectID,
		rawRoot:       rawRoot,
		root:          canonicalRoot,
		cwd:           effectiveCwd,
		projectScoped: true,
	}, nil
}

func (b fastProjectBase) containsCanonical(canonicalPath string) bool {
	if !b.projectScoped {
		return true
	}
	return pathWithinRoot(filepath.Clean(canonicalPath), b.root)
}

func (b fastProjectBase) resolvePath(raw string) (string, error) {
	if !b.projectScoped {
		return resolveFastPath(b.cwd, raw)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 || strings.ContainsRune(raw, 0) || !utf8.ValidString(raw) {
		return "", errors.New("invalid_path")
	}
	if filepath.IsAbs(raw) {
		clean := filepath.Clean(raw)
		if len(clean) > 4096 {
			return "", errors.New("path_too_long")
		}
		if pathWithinRoot(clean, b.root) {
			return clean, nil
		}
		if b.rawRoot != "" && b.rawRoot != b.root && pathWithinRoot(clean, b.rawRoot) {
			if rel, err := filepath.Rel(b.rawRoot, clean); err == nil {
				return filepath.Clean(filepath.Join(b.root, rel)), nil
			}
		}
		if real, err := filepath.EvalSymlinks(clean); err == nil {
			real = filepath.Clean(real)
			if pathWithinRoot(real, b.root) {
				return real, nil
			}
		} else if parentReal, perr := filepath.EvalSymlinks(filepath.Dir(clean)); perr == nil {
			parentReal = filepath.Clean(parentReal)
			if pathWithinRoot(parentReal, b.root) {
				return filepath.Clean(filepath.Join(parentReal, filepath.Base(clean))), nil
			}
		}
		return "", errFastPathOutsideProject
	}
	joined := filepath.Clean(filepath.Join(b.cwd, raw))
	if len(joined) > 4096 {
		return "", errors.New("path_too_long")
	}
	if !pathWithinRoot(joined, b.root) {
		return "", errFastPathOutsideProject
	}
	return joined, nil
}

func (b fastProjectBase) displayPath(resolved string) string {
	return filepath.Clean(resolved)
}

func (b fastProjectBase) sanitizeText(s string) string {
	return s
}

// validateShellProjectArgs validates pure syntax of (project_id, cwd) before
// acquiring shell authority so unauthorized callers never probe project state
// or filesystem paths.
func validateShellProjectArgs(rawProjectID, rawCwd string) (string, string) {
	pid := strings.TrimSpace(rawProjectID)
	cwd := strings.TrimSpace(rawCwd)
	if pid == "" {
		if !filepath.IsAbs(rawCwd) || len(rawCwd) > 4096 || strings.ContainsRune(rawCwd, 0) {
			return "", "absolute_cwd_required"
		}
		return rawCwd, ""
	}
	if len(pid) > 256 || strings.ContainsRune(pid, 0) || !utf8.ValidString(pid) {
		return "", "invalid_project_id"
	}
	if cwd != "" {
		if len(cwd) > 4096 || strings.ContainsRune(cwd, 0) || !utf8.ValidString(cwd) {
			return "", "invalid_cwd"
		}
	}
	return fastBatchTargetLabel("bash", "", pid, cwd), ""
}

// resolveShellProjectBase resolves either legacy absolute cwd mode or
// project-scoped mode AFTER live Shell Access authority has been verified.
func (d *Daemon) resolveShellProjectBase(grant *NativeShellGrant, rawProjectID, rawCwd string) (fastProjectBase, string) {
	projectID := strings.TrimSpace(rawProjectID)
	cwd := strings.TrimSpace(rawCwd)
	if projectID == "" {
		canonical, err := canonicalShellCwd(rawCwd)
		if err != nil {
			return fastProjectBase{}, err.Error()
		}
		return fastProjectBase{
			cwd:           canonical,
			projectScoped: false,
		}, ""
	}
	store, err := d.projectRegistry()
	if err != nil {
		return fastProjectBase{}, "project_registry_unavailable"
	}
	project, err := store.store.GetProject(projectID)
	if err != nil {
		if errors.Is(err, runtime.ErrNotFound) {
			return fastProjectBase{}, "project_not_found"
		}
		return fastProjectBase{}, "project_registry_operation_failed"
	}
	if project.Status != runtime.ProjectActive {
		return fastProjectBase{}, "project_archived"
	}
	if len(project.Roots) == 0 || strings.TrimSpace(project.Roots[0].Path) == "" {
		return fastProjectBase{}, "project_has_no_roots"
	}

	rawRoot := filepath.Clean(strings.TrimSpace(project.Roots[0].Path))
	if !filepath.IsAbs(rawRoot) {
		return fastProjectBase{}, "project_root_invalid"
	}
	sandboxed := grant != nil && grant.Scope == "project"
	canonicalRoot, err := filepath.EvalSymlinks(rawRoot)
	if err != nil {
		if sandboxed && !nativeShellPathAllowed(rawRoot, grant.Roots) {
			return fastProjectBase{}, "native_shell_scope_denied"
		}
		return fastProjectBase{}, "project_root_unavailable"
	}
	canonicalRoot = filepath.Clean(canonicalRoot)
	if sandboxed && !nativeShellPathAllowed(canonicalRoot, grant.Roots) {
		return fastProjectBase{}, "native_shell_scope_denied"
	}
	info, err := os.Stat(canonicalRoot)
	if err != nil || !info.IsDir() {
		return fastProjectBase{}, "project_root_unavailable"
	}

	effectiveCwd := canonicalRoot
	if cwd != "" {
		joined := filepath.Clean(cwd)
		if !filepath.IsAbs(joined) {
			joined = filepath.Clean(filepath.Join(canonicalRoot, joined))
			if !pathWithinRoot(joined, canonicalRoot) {
				return fastProjectBase{}, "path_outside_project"
			}
		}
		if len(joined) > 4096 {
			return fastProjectBase{}, "path_too_long"
		}
		canonicalCwd, err := filepath.EvalSymlinks(joined)
		if err != nil {
			return fastProjectBase{}, "cwd_unavailable"
		}
		canonicalCwd = filepath.Clean(canonicalCwd)
		if !pathWithinRoot(canonicalCwd, canonicalRoot) {
			return fastProjectBase{}, "path_outside_project"
		}
		cwdInfo, err := os.Stat(canonicalCwd)
		if err != nil || !cwdInfo.IsDir() {
			return fastProjectBase{}, "cwd_not_directory"
		}
		effectiveCwd = canonicalCwd
	}

	return fastProjectBase{
		projectID:     projectID,
		rawRoot:       rawRoot,
		root:          canonicalRoot,
		cwd:           effectiveCwd,
		projectScoped: true,
	}, ""
}
