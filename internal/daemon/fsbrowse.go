package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	fsBrowseMaxEntries = 300
	fsBrowseTimeout    = 10 * time.Second
)

type fsBrowseInput struct {
	HostID     string `json:"host_id,omitempty"`
	Path       string `json:"path,omitempty"`
	ShowHidden bool   `json:"show_hidden,omitempty"`
}

type fsBrowseRoot struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Kind  string `json:"kind"` // "grant" | "home" | "system"
}

type fsBrowseEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type fsBrowseOutput struct {
	HostID    string           `json:"host_id,omitempty"`
	Path      string           `json:"path"`
	Parent    string           `json:"parent,omitempty"`
	Roots     []fsBrowseRoot   `json:"roots,omitempty"`
	Entries   []fsBrowseEntry  `json:"entries"`
	Truncated bool             `json:"truncated,omitempty"`
	Error     *nativeFileError `json:"error,omitempty"`
}

func fsBrowseRootLabel(p string) string {
	clean := filepath.Clean(p)
	if clean == "/" || clean == string(filepath.Separator) {
		return "/"
	}
	base := filepath.Base(clean)
	if base == "" || base == "." {
		return clean
	}
	return base
}

func isRootDirPath(p string) bool {
	clean := filepath.Clean(p)
	return clean == "/" || clean == string(filepath.Separator) || filepath.Dir(clean) == clean
}

func readBrowseSubdirs(dir string, showHidden bool) ([]fsBrowseEntry, bool, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, err
	}
	entries := make([]fsBrowseEntry, 0, len(items))
	for _, item := range items {
		name := item.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := item.IsDir()
		if !isDir && item.Type()&os.ModeSymlink != 0 {
			if info, serr := os.Stat(full); serr == nil && info.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		entries = append(entries, fsBrowseEntry{
			Name: name,
			Path: full,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		li := strings.ToLower(entries[i].Name)
		lj := strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
	truncated := false
	if len(entries) > fsBrowseMaxEntries {
		entries = entries[:fsBrowseMaxEntries]
		truncated = true
	}
	return entries, truncated, nil
}

func (d *Daemon) localBrowseRoots() []fsBrowseRoot {
	seen := map[string]bool{}
	roots := make([]fsBrowseRoot, 0, 8)
	add := func(label, p, kind string) {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" || !filepath.IsAbs(clean) {
			return
		}
		if real, err := filepath.EvalSymlinks(clean); err == nil {
			clean = real
		}
		info, err := os.Stat(clean)
		if err != nil || !info.IsDir() {
			return
		}
		if seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, fsBrowseRoot{Label: label, Path: clean, Kind: kind})
	}

	if d.nativeFiles != nil && d.nativeFiles.trust != nil {
		d.nativeFiles.mu.RLock()
		grants, err := d.nativeFiles.trust.ListNativeFileGrants()
		d.nativeFiles.mu.RUnlock()
		if err == nil {
			for _, g := range grants {
				if !g.RevokedAt.IsZero() {
					continue
				}
				for _, r := range g.Roots {
					add(fsBrowseRootLabel(r), r, "grant")
				}
			}
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add("Home", home, "home")
	}

	if goruntime.GOOS == "windows" {
		for ch := 'A'; ch <= 'Z'; ch++ {
			drv := fmt.Sprintf("%c:\\", ch)
			if info, err := os.Stat(drv); err == nil && info.IsDir() {
				add(fmt.Sprintf("%c:", ch), drv, "system")
			}
		}
	} else {
		add("/", "/", "system")
	}
	return roots
}

func (d *Daemon) localBrowseDirectories(_ context.Context, in fsBrowseInput) (fsBrowseOutput, error) {
	roots := d.localBrowseRoots()
	target := strings.TrimSpace(in.Path)
	if target == "" {
		for _, r := range roots {
			if r.Kind == "grant" && !isRootDirPath(r.Path) {
				target = r.Path
				break
			}
		}
		if target == "" {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				target = home
			} else if len(roots) > 0 {
				target = roots[0].Path
			} else if goruntime.GOOS == "windows" {
				target = `C:\`
			} else {
				target = "/"
			}
		}
	}
	if !filepath.IsAbs(target) || len(target) > 4096 {
		return fsBrowseOutput{}, errors.New("absolute directory path required")
	}
	clean := filepath.Clean(target)
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		real = clean
	}
	info, err := os.Stat(real)
	if err != nil {
		return fsBrowseOutput{}, err
	}
	if !info.IsDir() {
		return fsBrowseOutput{}, errors.New("path is not a directory")
	}
	entries, truncated, err := readBrowseSubdirs(real, in.ShowHidden)
	if err != nil {
		return fsBrowseOutput{}, err
	}
	parent := filepath.Dir(real)
	if parent == real {
		parent = ""
	}
	return fsBrowseOutput{
		HostID:    d.localHostID(),
		Path:      real,
		Parent:    parent,
		Roots:     roots,
		Entries:   entries,
		Truncated: truncated,
	}, nil
}

func (d *Daemon) mcpBrowseDirectories(ctx context.Context, class CallerClass, in fsBrowseInput) (fsBrowseOutput, error) {
	if d.nativeFiles == nil || d.nativeFiles.trust == nil {
		return fsBrowseOutput{}, errors.New("native_files_grant_required")
	}
	d.nativeFiles.mu.RLock()
	defer d.nativeFiles.mu.RUnlock()

	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil {
		return fsBrowseOutput{}, errors.New("trusted_principal_required")
	}
	grant, err := d.nativeFiles.effectiveLiveGrant(class, principalID)
	if err != nil {
		return fsBrowseOutput{}, errors.New("trust_store_unavailable")
	}
	if grant == nil {
		return fsBrowseOutput{}, errors.New("native_files_grant_required")
	}

	seen := map[string]bool{}
	roots := make([]fsBrowseRoot, 0, len(grant.Roots)+1)
	addRoot := func(label, p, kind string) {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" || !filepath.IsAbs(clean) {
			return
		}
		if real, serr := filepath.EvalSymlinks(clean); serr == nil {
			clean = real
		}
		if !nativeFileGrantPermits(grant, "list", clean) {
			return
		}
		info, serr := os.Stat(clean)
		if serr != nil || !info.IsDir() || seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, fsBrowseRoot{Label: label, Path: clean, Kind: kind})
	}
	for _, r := range grant.Roots {
		addRoot(fsBrowseRootLabel(r), r, "grant")
	}
	if home, herr := os.UserHomeDir(); herr == nil && home != "" {
		addRoot("Home", home, "home")
	}
	if len(roots) == 0 {
		return fsBrowseOutput{}, errors.New("native_files_scope_denied")
	}

	target := strings.TrimSpace(in.Path)
	if target == "" {
		for _, r := range roots {
			if r.Kind == "grant" && !isRootDirPath(r.Path) {
				target = r.Path
				break
			}
		}
		if target == "" {
			target = roots[0].Path
		}
	}
	if !filepath.IsAbs(target) || len(target) > 4096 {
		return fsBrowseOutput{}, errors.New("absolute directory path required")
	}
	clean := filepath.Clean(target)
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return fsBrowseOutput{}, errors.New("path_not_found")
	}
	if !nativeFileGrantPermits(grant, "list", real) {
		return fsBrowseOutput{}, errors.New("native_files_scope_denied")
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return fsBrowseOutput{}, errors.New("path is not a directory")
	}
	entries, truncated, err := readBrowseSubdirs(real, in.ShowHidden)
	if err != nil {
		return fsBrowseOutput{}, err
	}
	parent := filepath.Dir(real)
	if parent == real || !nativeFileGrantPermits(grant, "list", parent) {
		parent = ""
	}
	return fsBrowseOutput{
		HostID:    d.localHostID(),
		Path:      real,
		Parent:    parent,
		Roots:     roots,
		Entries:   entries,
		Truncated: truncated,
	}, nil
}

func (d *Daemon) remoteBrowseDirectories(ctx context.Context, hostID string, in fsBrowseInput) (fsBrowseOutput, *hostipc.Error) {
	peerReg, ok := d.embeddedPeerRegistry()
	if !ok {
		return fsBrowseOutput{}, hostipc.NewError(hostipc.CodeUnsupported, "embedded_hub_peers_disabled", "Embedded Hub peer mode is not enabled")
	}
	args := map[string]any{
		"show_hidden": in.ShowHidden,
	}
	if p := strings.TrimSpace(in.Path); p != "" {
		args["path"] = p
	}
	res, err := peerReg.CallTool(ctx, "", hostID, "fs_browse", args, fsBrowseTimeout)
	if err != nil {
		switch {
		case errors.Is(err, mcphub.ErrHostOffline):
			return fsBrowseOutput{}, hostipc.NewError(hostipc.CodeInvalidParams, "host_offline", fmt.Sprintf("Host %s is currently offline", hostID))
		case errors.Is(err, mcphub.ErrHostNotFound):
			return fsBrowseOutput{}, hostipc.NewError(hostipc.CodeInvalidParams, "host_not_found", fmt.Sprintf("Host %s is not paired with this Hub", hostID))
		case errors.Is(err, mcphub.ErrHostForbidden):
			return fsBrowseOutput{}, hostipc.NewError(hostipc.CodeRoleForbidden, "host_forbidden", fmt.Sprintf("Access to host %s is forbidden", hostID))
		default:
			return fsBrowseOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_host_call_failed", err.Error())
		}
	}
	if res == nil {
		return fsBrowseOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_browse_error", "remote host returned an empty response")
	}

	var out fsBrowseOutput
	decoded := false
	if res.StructuredContent != nil {
		if raw, merr := json.Marshal(res.StructuredContent); merr == nil {
			if uerr := json.Unmarshal(raw, &out); uerr == nil {
				decoded = true
			}
		}
	}
	var fallbackText string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok && strings.TrimSpace(tc.Text) != "" {
			fallbackText = strings.TrimSpace(tc.Text)
			break
		}
	}
	if !decoded && fallbackText != "" {
		if uerr := json.Unmarshal([]byte(fallbackText), &out); uerr == nil {
			decoded = true
		}
	}
	if out.Error != nil {
		return fsBrowseOutput{}, remoteProjectErrorToHostIPC(out.Error.Category, out.Error.Reason, hostID)
	}
	if res.IsError {
		if cat, reason, ok := strings.Cut(fallbackText, ":"); ok {
			return fsBrowseOutput{}, remoteProjectErrorToHostIPC(strings.TrimSpace(cat), strings.TrimSpace(reason), hostID)
		}
		if fallbackText == "" {
			fallbackText = fmt.Sprintf("fs_browse failed on %s", hostID)
		}
		return fsBrowseOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_browse_error", fallbackText)
	}
	out.HostID = hostID
	if out.Entries == nil {
		out.Entries = []fsBrowseEntry{}
	}
	return out, nil
}
