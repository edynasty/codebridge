package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type nativeReadInput struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}
type nativeWriteInput struct {
	Path           string `json:"path"`
	Content        string `json:"content"`
	ExpectedDigest string `json:"expected_digest,omitempty"`
}
type nativeEditInput struct {
	Path           string `json:"path"`
	OldText        string `json:"old_text"`
	NewText        string `json:"new_text"`
	ExpectedDigest string `json:"expected_digest"`
}
type nativeListInput struct {
	Path   string `json:"path"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}
type nativeFileError struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
}
type nativeFileOutput struct {
	Read     *projectops.ReadResult     `json:"read,omitempty"`
	Mutation *projectops.NativeMutation `json:"mutation,omitempty"`
	List     *projectops.NativeList     `json:"list,omitempty"`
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
		if root == string(filepath.Separator) || clean == root || strings.HasPrefix(clean, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (d *Daemon) nativeFileCall(ctx context.Context, class CallerClass, op, path string, call func(*projectops.NativeFiles) (nativeFileOutput, error)) *mcp.CallToolResult {
	g := d.nativeFiles
	g.mu.Lock()
	defer g.mu.Unlock()
	failure := func(category, reason string) *mcp.CallToolResult {
		return nativeFileResult(nativeFileOutput{Error: &nativeFileError{category, reason}})
	}
	principalID, _, principalErr := d.nativeFilePrincipal(class)
	if err := g.record(ctx, op, "request", path, class, principalID, "", "", false); err != nil {
		return failure("unavailable", "audit_unavailable")
	}
	if g.closed || !nativeFileClass(class) || principalErr != nil || g.trust == nil {
		if err := g.record(ctx, op, "denied", path, class, principalID, "", "", false); err != nil {
			return failure("unavailable", "audit_unavailable")
		}
		return failure("permission_denied", "native_files_trusted_principal_required")
	}
	grant, err := g.trust.LiveNativeFileGrant(class, principalID)
	if err != nil {
		return failure("unavailable", "trust_store_unavailable")
	}
	grantID := ""
	if grant != nil {
		grantID = grant.ID
	}
	if !filepath.IsAbs(path) || len(path) > 4096 {
		if err := g.record(ctx, op, "failed", path, class, principalID, grantID, "", false); err != nil {
			return failure("unavailable", "audit_unavailable")
		}
		return failure("invalid_input", "absolute_path_required")
	}
	if grant == nil {
		if err := g.record(ctx, op, "denied", path, class, principalID, "", "", false); err != nil {
			return failure("unavailable", "audit_unavailable")
		}
		return failure("permission_denied", "native_files_grant_required")
	}
	if len(grant.Roots) == 0 || !nativeFileGrantPermits(grant, op, grant.Roots[0]) {
		if err := g.record(ctx, op, "denied", path, class, principalID, grantID, "", false); err != nil {
			return failure("unavailable", "audit_unavailable")
		}
		return failure("permission_denied", "native_files_scope_denied")
	}
	files := projectops.NewScopedNativeFiles(func(canonicalPath string) bool {
		return nativeFileGrantPermits(grant, op, canonicalPath)
	})
	out, err := call(files)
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
	if auditErr := g.record(context.WithoutCancel(ctx), op, phase, path, class, principalID, grantID, digest, committed); auditErr != nil {
		out.Read, out.List = nil, nil
		out.Error = &nativeFileError{"unavailable", "audit_unavailable"}
		if committed {
			out.Error = &nativeFileError{"commit_uncertain", "file_committed_audit_failed"}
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
		if out.Mutation != nil {
			out.Mutation.Path = d.redactor.redact(out.Mutation.Path)
		}
	}
	return nativeFileResult(out)
}
func (d *Daemon) registerNativeFileTools(s *mcp.Server, class CallerClass) {
	if d.nativeFiles == nil || d.nativeFiles.audit == nil || d.nativeFiles.trust == nil {
		return
	}
	tool := func(name, description string, readOnly bool) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: new(!readOnly), OpenWorldHint: new(true)}}
	}
	mcp.AddTool(s, tool("read", "Read an absolute native file path within durable owner-approved roots. Authority is bound to the authenticated ingress principal; digest and offsets describe source bytes even if known daemon secrets are redacted.", true), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeReadInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCall(ctx, class, "read", in.Path, func(files *projectops.NativeFiles) (nativeFileOutput, error) {
			out, err := d.readNativeFile(ctx, files, in)
			return nativeFileOutput{Read: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("write", "Atomically write an absolute native file path with locally granted authority. Empty expected_digest creates only; replacing requires the current source digest.", false), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeWriteInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCall(ctx, class, "write", in.Path, func(files *projectops.NativeFiles) (nativeFileOutput, error) {
			out, err := files.Write(ctx, in.Path, in.Content, in.ExpectedDigest)
			return nativeFileOutput{Mutation: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("edit", "Atomically replace exactly one old_text occurrence in an absolute native file path. Requires locally granted authority and current expected_digest; empty new_text deletes the match.", false), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeEditInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCall(ctx, class, "edit", in.Path, func(files *projectops.NativeFiles) (nativeFileOutput, error) {
			out, err := files.Edit(ctx, in.Path, in.OldText, in.NewText, in.ExpectedDigest)
			return nativeFileOutput{Mutation: &out}, err
		}), nil, nil
	})
	mcp.AddTool(s, tool("list", "List an absolute native directory within durable owner-approved roots; paginated, no Project, Session or Run required.", true), func(ctx context.Context, _ *mcp.CallToolRequest, in nativeListInput) (*mcp.CallToolResult, any, error) {
		return d.nativeFileCall(ctx, class, "list", in.Path, func(files *projectops.NativeFiles) (nativeFileOutput, error) {
			out, err := files.List(ctx, in.Path, in.Offset, in.Limit)
			return nativeFileOutput{List: &out}, err
		}), nil, nil
	})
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
