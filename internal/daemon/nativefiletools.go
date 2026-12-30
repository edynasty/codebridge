package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type nativeReadInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative paths against the project root."`
	Path      string `json:"path" jsonschema:"File path (relative to project_id or absolute)."`
	Offset    int64  `json:"offset,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}
type nativeWriteInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative paths against the project root."`
	Path      string `json:"path" jsonschema:"File path (relative to project_id or absolute)."`
	Content   string `json:"content"`
}
type nativeEditBlock struct {
	OldText string `json:"oldText"`
	NewText string `json:"newText"`
}
type nativeEditInput struct {
	ProjectID string            `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative paths against the project root."`
	Path      string            `json:"path" jsonschema:"File path (relative to project_id or absolute)."`
	Edits     []nativeEditBlock `json:"edits"`
}
type nativeListInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and defaults path to the project root."`
	Path      string `json:"path,omitempty" jsonschema:"Directory path (relative to project_id or absolute; defaults to project root when project_id is set)."`
	Limit     int    `json:"limit,omitempty"`
}
type nativeFindInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and defaults path to the project root."`
	Pattern   string `json:"pattern"`
	Path      string `json:"path,omitempty" jsonschema:"Directory path (relative to project_id or absolute; defaults to project root when project_id is set)."`
	Limit     int    `json:"limit,omitempty"`
}
type nativeGrepInput struct {
	ProjectID  string `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and defaults path to the project root."`
	Pattern    string `json:"pattern"`
	Path       string `json:"path,omitempty" jsonschema:"Directory or file path (relative to project_id or absolute; defaults to project root when project_id is set)."`
	Glob       string `json:"glob,omitempty"`
	IgnoreCase bool   `json:"ignoreCase,omitempty"`
	Literal    bool   `json:"literal,omitempty"`
	Context    int    `json:"context,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}
type nativeFileError struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
}
type nativeFileOutput struct {
	Read     *projectops.ReadResult     `json:"read,omitempty"`
	Mutation *projectops.NativeMutation `json:"mutation,omitempty"`
	List     *projectops.NativeList     `json:"list,omitempty"`
	Find     *projectops.NativeFind     `json:"find,omitempty"`
	Grep     *projectops.NativeGrep     `json:"grep,omitempty"`
	Error    *nativeFileError           `json:"error,omitempty"`
}

func nativeFileFailure(err error) *nativeFileError {
	switch {
	case errors.Is(err, projectops.ErrConflict):
		return &nativeFileError{"conflict", "file_changed_or_edit_not_unique"}
	case errors.Is(err, projectops.ErrInvalidInput):
		return &nativeFileError{"invalid_input", "invalid_file_request"}
	case errors.Is(err, projectops.ErrPermission), errors.Is(err, os.ErrPermission):
		return &nativeFileError{"permission_denied", "filesystem_permission_denied"}
	case errors.Is(err, os.ErrNotExist):
		return &nativeFileError{"not_found", "path_not_found"}
	case errors.Is(err, projectops.ErrCommitUncertain):
		return &nativeFileError{"commit_uncertain", "publication_durability_uncertain"}
	default:
		return &nativeFileError{"unavailable", "filesystem_operation_failed"}
	}
}
func nativeFileResult(out nativeFileOutput) *mcp.CallToolResult {
	// Encoding and secret filtering finish while the grant mutex is held. The SDK
	// receives immutable JSON, not a live result that could leak after revoke.
	data, err := json.Marshal(out)
	if err != nil {
		data = []byte(`{"error":{"category":"unavailable","reason":"output_encoding_failed"}}`)
	}
	return &mcp.CallToolResult{IsError: out.Error != nil || err != nil, StructuredContent: json.RawMessage(data), Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
}
func nativeFileGrantPermits(grant *NativeFileGrant, op, canonicalPath string) bool {
	if grant == nil || !grant.RevokedAt.IsZero() {
		return false
	}
	action := false
	for _, allowed := range grant.Actions {
		if allowed == op {
			action = true
			break
		}
	}
	if !action {
		return false
	}
	clean := filepath.Clean(canonicalPath)
	for _, root := range grant.Roots {
		root = filepath.Clean(root)
		if pathWithinRoot(clean, root) {
			return true
		}
	}
	return false
}

func (d *Daemon) nativeFileCall(ctx context.Context, class CallerClass, op, path string, call func(*projectops.NativeFiles) (nativeFileOutput, error)) *mcp.CallToolResult {
	return d.nativeFileCallAs(ctx, class, op, op, path, call)
}

func (d *Daemon) nativeFileCallAs(ctx context.Context, class CallerClass, operation, action, path string, call func(*projectops.NativeFiles) (nativeFileOutput, error)) *mcp.CallToolResult {
	return d.nativeFileCallProjectAs(ctx, class, operation, action, "", path, false, func(files *projectops.NativeFiles, _ string) (nativeFileOutput, error) {
		return call(files)
	})
}

func (d *Daemon) nativeFileCallProjectAs(
	ctx context.Context,
	class CallerClass,
	operation, action, projectID, path string,
	defaultRootOnEmpty bool,
	call func(*projectops.NativeFiles, string) (nativeFileOutput, error),
) *mcp.CallToolResult {
	g := d.nativeFiles
	// Hold RLock for all file operations so revocation/close (which takes Lock)
	// still drains in-flight reads and writes, while writeMu serializes mutating
	// calls without letting long-running find/read calls convoy-block writes or
	// letting writes starve concurrent readers.
	g.mu.RLock()
	defer g.mu.RUnlock()
	if action != "read" && action != "list" {
		g.writeMu.Lock()
		defer g.writeMu.Unlock()
	}
	failure := func(category, reason string) *mcp.CallToolResult {
		return nativeFileResult(nativeFileOutput{Error: &nativeFileError{category, reason}})
	}
	pid := strings.TrimSpace(projectID)
	auditTarget := path
	if pid != "" {
		auditTarget = fastBatchTargetLabel(operation, "", pid, path)
	}
	principalID, _, principalErr := d.resolvePrincipal(ctx, class)
	if err := g.record(ctx, operation, "request", auditTarget, class, principalID, "", "", false); err != nil {
		return failure("unavailable", "audit_unavailable")
	}
	if g.closed || !nativeFileClass(class) || principalErr != nil || g.trust == nil {
		if err := g.record(ctx, operation, "denied", auditTarget, class, principalID, "", "", false); err != nil {
			return failure("unavailable", "audit_unavailable")
		}
		return failure("permission_denied", "native_files_trusted_principal_required")
	}
	grant, err := g.effectiveLiveGrant(class, principalID)
	if err != nil {
		return failure("unavailable", "trust_store_unavailable")
	}
	grantID := ""
	if grant != nil {
		grantID = grant.ID
	}

	var (
		base         fastProjectBase
		resolvedPath string
	)
	if pid == "" {
		if !filepath.IsAbs(path) || len(path) > 4096 {
			if err := g.record(ctx, operation, "failed", auditTarget, class, principalID, grantID, "", false); err != nil {
				return failure("unavailable", "audit_unavailable")
			}
			return failure("invalid_input", "absolute_path_required")
		}
		if grant == nil {
			if err := g.record(ctx, operation, "denied", auditTarget, class, principalID, "", "", false); err != nil {
				return failure("unavailable", "audit_unavailable")
			}
			return failure("permission_denied", "native_files_grant_required")
		}
		if len(grant.Roots) == 0 || !nativeFileGrantPermits(grant, action, grant.Roots[0]) {
			if err := g.record(ctx, operation, "denied", auditTarget, class, principalID, grantID, "", false); err != nil {
				return failure("unavailable", "audit_unavailable")
			}
			return failure("permission_denied", "native_files_scope_denied")
		}
		resolvedPath = path
	} else {
		if grant == nil {
			if err := g.record(ctx, operation, "denied", auditTarget, class, principalID, "", "", false); err != nil {
				return failure("unavailable", "audit_unavailable")
			}
			return failure("permission_denied", "native_files_grant_required")
		}
		var baseErr *fastBaseError
		base, baseErr = d.resolveFastProjectBase(grant, pid, "", []string{action})
		if baseErr != nil {
			phase := "failed"
			if baseErr.category == "permission_denied" {
				phase = "denied"
			}
			if err := g.record(ctx, operation, phase, auditTarget, class, principalID, grantID, "", false); err != nil {
				return failure("unavailable", "audit_unavailable")
			}
			return failure(baseErr.category, baseErr.reason)
		}
		targetRaw := strings.TrimSpace(path)
		if targetRaw == "" && defaultRootOnEmpty {
			targetRaw = "."
		}
		var pathErr error
		resolvedPath, pathErr = base.resolvePath(targetRaw)
		if pathErr != nil {
			category, reason, phase := "invalid_input", pathErr.Error(), "failed"
			if errors.Is(pathErr, errFastPathOutsideProject) {
				category, reason, phase = "permission_denied", "path_outside_project", "denied"
			}
			if err := g.record(ctx, operation, phase, auditTarget, class, principalID, grantID, "", false); err != nil {
				return failure("unavailable", "audit_unavailable")
			}
			return failure(category, reason)
		}
	}

	files := projectops.NewScopedNativeFiles(func(canonicalPath string) bool {
		return nativeFileGrantPermits(grant, action, canonicalPath) && base.containsCanonical(canonicalPath)
	})
	out, err := call(files, resolvedPath)
	digest, committed := "", false
	if out.Mutation != nil {
		digest, committed = out.Mutation.Digest, out.Mutation.Committed
	}
	if out.Read != nil {
		digest = out.Read.Digest
	}
	phase := "completed"
	if err != nil {
		phase, out.Error = "failed", nativeFileFailure(err)
	}
	if auditErr := g.record(context.WithoutCancel(ctx), operation, phase, resolvedPath, class, principalID, grantID, digest, committed); auditErr != nil {
		out.Read, out.List, out.Find, out.Grep = nil, nil, nil, nil
		out.Error = &nativeFileError{"unavailable", "audit_unavailable"}
		if committed {
			out.Error = &nativeFileError{"commit_uncertain", "file_committed_audit_failed"}
		}
	}
	if base.projectScoped {
		if out.Read != nil && out.Read.Path != "" {
			out.Read.Path = base.displayPath(out.Read.Path)
		}
		if out.List != nil && out.List.Path != "" {
			out.List.Path = base.displayPath(out.List.Path)
		}
		if out.Find != nil && out.Find.Path != "" {
			out.Find.Path = base.displayPath(out.Find.Path)
		}
		if out.Grep != nil && out.Grep.Path != "" {
			out.Grep.Path = base.displayPath(out.Grep.Path)
		}
		if out.Mutation != nil && out.Mutation.Path != "" {
			out.Mutation.Path = base.displayPath(out.Mutation.Path)
		}
	}
	if d.redactor != nil {
		if out.Read != nil {
			out.Read.Path = d.redactor.redact(out.Read.Path)
		}
		if out.List != nil {
			out.List.Path = d.redactor.redact(out.List.Path)
			for i := range out.List.Entries {
				out.List.Entries[i].Name = d.redactor.redact(out.List.Entries[i].Name)
			}
		}
		if out.Find != nil {
			out.Find.Path = d.redactor.redact(out.Find.Path)
			for i := range out.Find.Entries {
				out.Find.Entries[i] = d.redactor.redact(out.Find.Entries[i])
			}
		}
		if out.Grep != nil {
			out.Grep.Path = d.redactor.redact(out.Grep.Path)
			for i := range out.Grep.Matches {
				match := &out.Grep.Matches[i]
				match.Path, match.Text = d.redactor.redact(match.Path), d.redactor.redact(match.Text)
				for j := range match.Before {
					match.Before[j] = d.redactor.redact(match.Before[j])
				}
				for j := range match.After {
					match.After[j] = d.redactor.redact(match.After[j])
				}
			}
		}
		if out.Mutation != nil {
			out.Mutation.Path = d.redactor.redact(out.Mutation.Path)
		}
	}
	return nativeFileResult(out)
}

const (
	toolDescRead = `Read one known native file within durable owner-approved roots, returning digest, size, and continuation offset. Pass project_id (from project_list) to target a registered project workspace (accepts project-relative or absolute paths within the project); also supports absolute paths directly.

Prefer read_batch for multiple files or exact line ranges. Authority is bound to the authenticated ingress principal; digest and offsets describe source bytes even if known daemon secrets are redacted.`

	toolDescWrite = `Create or atomically replace one entire native text file within durable owner-approved roots. Parent directories must exist. Pass project_id (from project_list) to target a registered project workspace (accepts project-relative or absolute paths within the project); also supports absolute paths directly.

Prefer apply_edits for multi-file changes and edit for targeted replacements. Requires native write authority bound to the authenticated ingress principal.`

	toolDescEdit = `Apply exact, unique, non-overlapping replacements to one native text file within durable owner-approved roots, matched against its original content. Pass project_id (from project_list) to target a registered project workspace (accepts project-relative or absolute paths within the project); also supports absolute paths directly.

Prefer apply_edits for multiple files or complex hunks. Requires native edit authority bound to the authenticated ingress principal.`

	toolDescList = `List one durable owner-approved native directory (sorted entries, directories suffixed with '/'). Pass project_id (from project_list) to target a registered project workspace (omitting path lists the project root; relative or absolute paths within the project are supported); also supports an absolute path. Use for a simple single-directory listing.

Prefer batch_search (type='ls') when listing multiple directories, or for repository-wide discovery and searches. Requires native list authority.`

	toolDescFind = `Perform one simple glob search for files and directories under an owner-approved native root. Pass project_id (from project_list) to target a registered project workspace (omitting path searches the project root; relative or absolute paths within the project are supported); also supports an absolute path. Directory symlinks are not followed; .git and node_modules are skipped.

Prefer batch_search for multiple discovery queries. Requires native list authority.`

	toolDescGrep = `Perform one UTF-8 text search (regex or literal) under an owner-approved native root, with optional glob, case folding, context, and match limit. Pass project_id (from project_list) to target a registered project workspace (omitting path searches the project root; relative or absolute paths within the project are supported); also supports an absolute path. Directory symlinks are not followed; .git and node_modules are skipped.

Prefer batch_search for multiple searches. Requires native read authority and applies secret redaction.`
)

func (d *Daemon) registerNativeFileTools(s *mcp.Server, class CallerClass) {
	if d.nativeFiles == nil || d.nativeFiles.audit == nil || d.nativeFiles.trust == nil {
		return
	}
	tool := func(name, description string, readOnly bool) *mcp.Tool {
		return &mcp.Tool{
			Name:        name,
			Description: description,
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    readOnly,
				DestructiveHint: new(false),
				IdempotentHint:  readOnly,
				OpenWorldHint:   new(false),
			},
		}
	}
	mcp.AddTool(s, tool("read", toolDescRead, true), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeReadInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCallProjectAs(ctx, class, "read", "read", in.ProjectID, in.Path, false, func(files *projectops.NativeFiles, resolvedPath string) (nativeFileOutput, error) {
			if in.Limit > projectops.MaxReadBytes {
				in.Limit = projectops.MaxReadBytes
			}
			in.Path = resolvedPath
			out, err := d.readNativeFile(ctx, files, in)
			return nativeFileOutput{Read: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("write", toolDescWrite, false), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeWriteInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCallProjectAs(ctx, class, "write", "write", in.ProjectID, in.Path, false, func(files *projectops.NativeFiles, resolvedPath string) (nativeFileOutput, error) {
			out, err := nativePiWrite(ctx, files, resolvedPath, in.Content)
			return nativeFileOutput{Mutation: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("edit", toolDescEdit, false), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeEditInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCallProjectAs(ctx, class, "edit", "edit", in.ProjectID, in.Path, false, func(files *projectops.NativeFiles, resolvedPath string) (nativeFileOutput, error) {
			in.Path = resolvedPath
			out, err := nativePiEdit(ctx, files, in)
			return nativeFileOutput{Mutation: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("ls", toolDescList, true), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeListInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCallProjectAs(ctx, class, "ls", "list", in.ProjectID, in.Path, true, func(files *projectops.NativeFiles, resolvedPath string) (nativeFileOutput, error) {
			limit := in.Limit
			if limit == 0 {
				limit = 500
			} else if limit > 1000 {
				limit = 1000
			}
			out, err := files.List(ctx, resolvedPath, 0, limit)
			sort.Slice(out.Entries, func(i, j int) bool {
				return strings.ToLower(out.Entries[i].Name) < strings.ToLower(out.Entries[j].Name)
			})
			for i := range out.Entries {
				if out.Entries[i].Kind == "directory" {
					out.Entries[i].Name += "/"
				}
			}
			return nativeFileOutput{List: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("find", toolDescFind, true), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeFindInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCallProjectAs(ctx, class, "find", "list", in.ProjectID, in.Path, true, func(files *projectops.NativeFiles, resolvedPath string) (nativeFileOutput, error) {
			limit := in.Limit
			if limit > 10000 {
				limit = 10000
			}
			out, err := files.Find(ctx, resolvedPath, in.Pattern, limit)
			return nativeFileOutput{Find: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("grep", toolDescGrep, true), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeGrepInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCallProjectAs(ctx, class, "grep", "read", in.ProjectID, in.Path, true, func(files *projectops.NativeFiles, resolvedPath string) (nativeFileOutput, error) {
			limit := in.Limit
			if limit > 10000 {
				limit = 10000
			}
			out, err := files.Grep(ctx, resolvedPath, in.Pattern, in.Glob, in.IgnoreCase, in.Literal, in.Context, limit)
			return nativeFileOutput{Grep: &out}, err
		}), nil, nil
	})
}

func nativePiWrite(ctx context.Context, files *projectops.NativeFiles, path, content string) (projectops.NativeMutation, error) {
	expected := ""
	if current, err := files.Read(ctx, path, 0, 1); err == nil {
		expected = current.Digest
	} else if !errors.Is(err, os.ErrNotExist) {
		return projectops.NativeMutation{}, err
	}
	return files.Write(ctx, path, content, expected)
}

func nativePiReadAll(ctx context.Context, files *projectops.NativeFiles, path string) (string, string, error) {
	var content strings.Builder
	var digest string
	var offset int64
	for {
		page, err := files.Read(ctx, path, offset, projectops.MaxReadBytes)
		if err != nil {
			return "", "", err
		}
		if digest != "" && digest != page.Digest {
			return "", "", projectops.ErrConflict
		}
		digest = page.Digest
		content.WriteString(page.Content)
		if page.EOF {
			return content.String(), digest, nil
		}
		offset = page.NextOffset
	}
}

type nativeEditPosition struct {
	start int
	end   int
	text  string
}

func nativePiEdit(ctx context.Context, files *projectops.NativeFiles, in nativeEditInput) (projectops.NativeMutation, error) {
	if len(in.Edits) == 0 || len(in.Edits) > 100 {
		return projectops.NativeMutation{}, projectops.ErrInvalidInput
	}
	content, digest, err := nativePiReadAll(ctx, files, in.Path)
	if err != nil {
		return projectops.NativeMutation{}, err
	}
	positions := make([]nativeEditPosition, 0, len(in.Edits))
	for _, edit := range in.Edits {
		if edit.OldText == "" || len(edit.OldText) > projectops.MaxFileBytes || len(edit.NewText) > projectops.MaxFileBytes {
			return projectops.NativeMutation{}, projectops.ErrInvalidInput
		}
		start := strings.Index(content, edit.OldText)
		if start < 0 || strings.Contains(content[start+1:], edit.OldText) {
			return projectops.NativeMutation{}, projectops.ErrConflict
		}
		positions = append(positions, nativeEditPosition{start: start, end: start + len(edit.OldText), text: edit.NewText})
	}
	sort.Slice(positions, func(i, j int) bool { return positions[i].start < positions[j].start })
	for i := 1; i < len(positions); i++ {
		if positions[i].start < positions[i-1].end {
			return projectops.NativeMutation{}, projectops.ErrConflict
		}
	}
	finalSize := len(content)
	for _, position := range positions {
		finalSize += len(position.text) - (position.end - position.start)
	}
	if finalSize < 0 || finalSize > projectops.MaxFileBytes {
		return projectops.NativeMutation{}, projectops.ErrInvalidInput
	}
	var result strings.Builder
	result.Grow(finalSize)
	cursor := 0
	for _, position := range positions {
		result.WriteString(content[cursor:position.start])
		result.WriteString(position.text)
		cursor = position.end
	}
	result.WriteString(content[cursor:])
	return files.Write(ctx, in.Path, result.String(), digest)
}

// Mask intersecting secret spans using source-byte coordinates, including secrets
// crossing either page boundary. Length-preserving masking keeps pagination true.
func (d *Daemon) readNativeFile(ctx context.Context, files *projectops.NativeFiles, in nativeReadInput) (projectops.ReadResult, error) {
	if d.redactor == nil {
		return files.Read(ctx, in.Path, in.Offset, in.Limit)
	}
	d.redactor.mu.Lock()
	secrets := append([]string(nil), d.redactor.secrets...)
	d.redactor.mu.Unlock()
	return files.ReadFiltered(ctx, in.Path, in.Offset, in.Limit, func(data []byte) {
		if len(secrets) == 0 {
			return
		}
		text := string(data)
		for _, secret := range secrets {
			if secret == "" {
				continue
			}
			for cursor := 0; cursor < len(text); {
				match := strings.Index(text[cursor:], secret)
				if match < 0 {
					break
				}
				left := cursor + match
				right := left + len(secret)
				cursor = left + 1
				for index := left; index < right; index++ {
					data[index] = '*'
				}
			}
		}
	})
}
