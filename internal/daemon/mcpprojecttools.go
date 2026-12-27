package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// All tools bind an already-owned Session and Run. Optional operation fields
// are interpreted only by the named operation; no root/argv/locator is input.
type projectToolInput struct {
	SessionID      string                `json:"session_id"`
	ProjectID      string                `json:"project_id"`
	RunID          string                `json:"run_id"`
	Path           string                `json:"path,omitempty"`
	Content        string                `json:"content,omitempty"`
	ExpectedDigest string                `json:"expected_digest,omitempty"`
	Offset         int64                 `json:"offset,omitempty"`
	Limit          int                   `json:"limit,omitempty"`
	Edits          []projectops.FileEdit `json:"edits,omitempty"`
	Preview        bool                  `json:"preview,omitempty"`
	ArtifactID     string                `json:"artifact_id,omitempty"`
	Paths          []string              `json:"paths,omitempty"`
	Untracked      []string              `json:"untracked,omitempty"`
}

type projectArtifactOutput struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Digest      string `json:"digest"`
	Size        int64  `json:"size"`
	Sensitivity string `json:"sensitivity"`
	Retention   string `json:"retention"`
}
type projectPatchOutput struct {
	Applied  bool                   `json:"applied"`
	Preview  bool                   `json:"preview"`
	Changes  []projectops.Change    `json:"changes"`
	Artifact *projectArtifactOutput `json:"artifact,omitempty"`
}
type projectCheckpointOutput struct {
	Base     string                `json:"base"`
	Commit   string                `json:"commit"`
	Ref      string                `json:"ref"`
	Artifact projectArtifactOutput `json:"artifact"`
}
type projectToolOutput struct {
	Read       *projectops.ReadResult   `json:"read,omitempty"`
	Patch      *projectPatchOutput      `json:"patch,omitempty"`
	Checkpoint *projectCheckpointOutput `json:"checkpoint,omitempty"`
	Error      *computerErrorOutput     `json:"error,omitempty"`
	Approval   *approvalHintOutput      `json:"approval,omitempty"`
}

func projectArtifact(a runtime.Artifact) projectArtifactOutput {
	return projectArtifactOutput{a.ID, string(a.Kind), a.Digest, a.SizeBytes, a.Sensitivity, a.Retention}
}
func projectRefusal(err error) (*mcp.CallToolResult, projectToolOutput, error) {
	if errors.Is(err, projectops.ErrConflict) {
		err = errors.New("conflict: file_changed")
	}
	out := projectToolOutput{Error: agentError(err)}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: out.Error.Category + ": " + out.Error.Reason}}}, out, nil
}

func projectPath(name string, root bool) (string, error) {
	if root && name == "." {
		return ".", nil
	}
	if name == "" || filepath.IsAbs(name) || strings.ContainsRune(name, 0) {
		return "", errors.New("invalid_state: relative_path_required")
	}
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == ".." {
			return "", errors.New("permission_denied: traversal_forbidden")
		}
	}
	rel := path.Clean(filepath.ToSlash(name))
	if rel == "." || len(rel) > 4096 {
		return "", errors.New("invalid_state: file_path_required")
	}
	return rel, nil
}
func projectSelector(projectID, name string) string {
	bytes, _ := json.Marshal(struct {
		V         int    `json:"v"`
		ProjectID string `json:"project_id"`
		Path      string `json:"path"`
	}{1, projectID, name})
	return string(bytes)
}

type projectPermission struct {
	verb     string
	path     string
	selector string
	grant    bool
}

// Preflight every path before consuming any once grant. This allows a human to
// approve successive paths without earlier approvals being burned by retries.
// Revocation/expiry between preflight and consumption fails closed before IO;
// sequential consumption can still consume an earlier grant in that race.
func (d *Daemon) authorizeProject(class CallerClass, in projectToolInput, permissions []projectPermission, store ProjectToolStore) (*ApprovalRequest, error) {
	policy := d.agentPolicyStore()
	if policy == nil {
		return nil, errors.New("unavailable: project_policy_unwired")
	}
	missing := -1
	for i := range permissions {
		p := &permissions[i]
		p.selector = projectSelector(in.ProjectID, p.path)
		effect, err := policy.AgentPolicyEffect(p.verb, p.selector)
		if err != nil {
			return nil, errors.New("unavailable: policy_store_failed")
		}
		if effect == "deny" {
			return nil, errors.New("permission_denied: policy_deny")
		}
		if effect == "allow" {
			continue
		}
		p.grant = true
		allowed, err := store.LiveProjectGrant(p.verb, p.selector, in.SessionID, in.ProjectID, in.RunID)
		if err != nil {
			return nil, errors.New("unavailable: policy_store_failed")
		}
		if !allowed && missing < 0 {
			missing = i
		}
	}
	if missing >= 0 {
		p := permissions[missing]
		req, err := d.approvals.requestApproval(in.SessionID, string(class), p.verb, p.selector, fmt.Sprintf("%s on registered Project %s", p.verb, in.ProjectID))
		if err != nil {
			return nil, err
		}
		return &req, nil
	}
	for _, p := range permissions {
		if !p.grant {
			continue
		}
		allowed, err := policy.ConsumeAgentGrant(p.verb, p.selector, in.SessionID, in.ProjectID, in.RunID)
		if err != nil {
			return nil, errors.New("unavailable: policy_store_failed")
		}
		if !allowed {
			return nil, errors.New("permission_denied: grant_no_longer_live")
		}
	}
	return nil, nil
}

// Read the bounded complete file before redaction and pagination. Redacting
// independently requested pages would leak a known secret split at a boundary.
func (d *Daemon) projectRead(service ProjectToolService, in projectToolInput) (projectops.ReadResult, error) {
	if in.Limit == 0 {
		in.Limit = projectops.MaxReadBytes
	}
	if in.Limit < 1 || in.Limit > projectops.MaxReadBytes || in.Offset < 0 {
		return projectops.ReadResult{}, errors.New("invalid_state: read_bounds")
	}
	first, err := service.ReadText(in.Path)
	if err != nil {
		return projectops.ReadResult{}, err
	}
	redacted := d.redactor.redact(first.Content)
	if in.Offset > int64(len(redacted)) || (in.Offset < int64(len(redacted)) && !utf8.RuneStart(redacted[in.Offset])) {
		return projectops.ReadResult{}, errors.New("invalid_state: read_offset")
	}
	end := min(int64(len(redacted)), in.Offset+int64(in.Limit))
	for end < int64(len(redacted)) && end > in.Offset && !utf8.RuneStart(redacted[end]) {
		end--
	}
	if end == in.Offset && in.Offset < int64(len(redacted)) {
		return projectops.ReadResult{}, errors.New("invalid_state: read_limit")
	}
	first.Path = d.redactor.redact(first.Path)
	first.Content = redacted[in.Offset:end]
	// Digest remains the source-file conditional-write token, not a hash of
	// redacted text. Paging offsets and size describe the redacted view.
	first.Size = int64(len(redacted))
	first.NextOffset = end
	first.EOF = end == int64(len(redacted))
	return first, nil
}

func (d *Daemon) projectTool(ctx context.Context, class CallerClass, operation string, in projectToolInput) (*mcp.CallToolResult, projectToolOutput, error) {
	d.agentAdmission.Lock()
	defer d.agentAdmission.Unlock()
	store, ok := d.cfg.Store.(ProjectToolStore)
	if !ok || d.cfg.Agents == nil {
		return projectRefusal(errors.New("unavailable: project_runtime_unwired"))
	}
	if err := d.ownedAgentSessionCtx(ctx, class, in.SessionID, in.ProjectID); err != nil {
		return projectRefusal(err)
	}
	run, err := d.agentReadCtx(ctx, class, in.RunID)
	if err != nil {
		return projectRefusal(err)
	}
	if run.SessionID != in.SessionID || run.ProjectID != in.ProjectID {
		return projectRefusal(errors.New("permission_denied: run_not_bound"))
	}
	if !d.guardAllowForTests {
		if state := d.computerTCCGuard(); state == nil || !state.Safe {
			return projectRefusal(errors.New("permission_denied: host_permission_conflict"))
		}
	}
	// Artifact producer ownership precedes opening or decoding rollback bytes.
	if operation == "rollback_patch" {
		if err := store.ProjectArtifactOwned(in.ArtifactID, in.SessionID, in.ProjectID); err != nil {
			return projectRefusal(err)
		}
	}
	service, err := store.OpenProjectToolService(in.ProjectID, filepath.Join(d.cfg.DataDir, "artifacts", "project"))
	if err != nil {
		return projectRefusal(err)
	}
	defer service.Close()
	permissions := make([]projectPermission, 0)
	seen := map[string]bool{}
	add := func(verb, name string, root bool) error {
		rel, err := projectPath(name, root)
		if err != nil {
			return err
		}
		key := verb + "\x00" + rel
		if !seen[key] {
			seen[key] = true
			permissions = append(permissions, projectPermission{verb: verb, path: rel})
		}
		return nil
	}
	switch operation {
	case "project_read", "project_write":
		in.Path, err = projectPath(in.Path, false)
		if err == nil {
			verb := "filesystem.read"
			if operation == "project_write" {
				verb = "filesystem.write"
			}
			err = add(verb, in.Path, false)
		}
	case "apply_patch":
		if len(in.Edits) == 0 || len(in.Edits) > projectops.MaxPatchFiles {
			err = errors.New("invalid_state: patch_file_count")
			break
		}
		for i := range in.Edits {
			in.Edits[i].Path, err = projectPath(in.Edits[i].Path, false)
			if err != nil {
				break
			}
			if err = add("filesystem.write", in.Edits[i].Path, false); err != nil {
				break
			}
		}
	case "rollback_patch":
		var paths []string
		paths, err = service.PatchPaths(in.ArtifactID)
		if err == nil {
			for _, name := range paths {
				if err = add("filesystem.write", name, false); err != nil {
					break
				}
			}
		}
	case "project_checkpoint":
		if len(in.Paths)+len(in.Untracked) > projectops.MaxPatchFiles {
			err = errors.New("invalid_state: checkpoint_file_count")
			break
		}
		err = add("filesystem.read", ".", true)
		if err == nil {
			err = add("filesystem.write", ".", true)
		}
		if err == nil {
			for _, name := range append(append([]string(nil), in.Paths...), in.Untracked...) {
				if err = add("filesystem.read", name, false); err != nil {
					break
				}
			}
		}
	default:
		err = errors.New("unsupported: project_operation")
	}
	if err != nil {
		return projectRefusal(err)
	}
	approval, err := d.authorizeProject(class, in, permissions, store)
	if err != nil {
		return projectRefusal(err)
	}
	if approval != nil {
		return approvalRequiredResultForContext(ctx, projectToolOutput{Error: approvalRequiredErrorOutput(), Approval: approvalHintForContext(ctx, *approval)}, *approval)
	}
	out := projectToolOutput{}
	scope := projectops.Scope{SessionID: in.SessionID, RunID: in.RunID}
	if operation == "project_read" {
		read, err := d.projectRead(service, in)
		if err != nil {
			return projectRefusal(err)
		}
		out.Read = &read
	} else if operation == "project_checkpoint" {
		result, err := service.Checkpoint(ctx, projectops.CheckpointSpec{Paths: in.Paths, Untracked: in.Untracked, Scope: scope})
		if err != nil {
			return projectRefusal(err)
		}
		out.Checkpoint = &projectCheckpointOutput{Base: result.Base, Commit: result.Commit, Ref: result.Ref, Artifact: projectArtifact(result.Artifact)}
	} else {
		var result projectops.PatchResult
		switch operation {
		case "project_write":
			result, err = service.Write(in.Path, in.Content, in.ExpectedDigest, scope)
		case "apply_patch":
			result, err = service.ApplyPatch(in.Edits, in.Preview, scope)
		case "rollback_patch":
			result, err = service.RollbackPatch(in.ArtifactID, scope)
		}
		if err != nil {
			return projectRefusal(err)
		}
		for i := range result.Changes {
			result.Changes[i].Path = d.redactor.redact(result.Changes[i].Path)
		}
		patch := &projectPatchOutput{Applied: result.Applied, Preview: result.Preview, Changes: result.Changes}
		if result.Artifact != nil {
			metadata := projectArtifact(*result.Artifact)
			patch.Artifact = &metadata
		}
		out.Patch = patch
	}
	return nil, out, nil
}

// registerProjectTools is the sole hook the existing MCP registration owner
// calls. Tools are absent without both an Agent runtime and concrete store.
func (d *Daemon) registerProjectTools(server *mcp.Server, class CallerClass) {
	if d.cfg.Agents == nil {
		return
	}
	if _, ok := d.cfg.Store.(*runtimeStoreAdapter); !ok {
		return
	}
	tools := []struct {
		name, description string
		readOnly          bool
	}{
		{"project_read", "Read a bounded redacted UTF-8 file from an owned Project/Session/Run. No arbitrary root. Digest is the source-file conditional-write token; offsets address the redacted view.", true},
		{"project_write", "Create a Project text file or replace it with the current expected_digest. Requires exact filesystem.write Policy; no model-grantable permissions.", false},
		{"apply_patch", "Apply or preview bounded exact-match Project edits. Empty old_text creates, empty new_text deletes a full-content match. Durable artifact ID enables conflict-safe rollback.", false},
		{"rollback_patch", "Roll back an owned patch artifact only if every affected file still matches its post-state. Requires filesystem.write authorization on every path.", false},
		{"project_checkpoint", "Create a private git base+WIP checkpoint using explicit tracked Paths and allowlisted Untracked files. Excludes sensitive paths; preserves user index/worktree/branch. Requires read access on selection and read/write on logical repository root '.', and does not upload.", false},
	}
	for _, tool := range tools {
		operation := tool.name
		mcp.AddTool(server, &mcp.Tool{Name: tool.name, Meta: d.approvalEntryMeta(class), Description: tool.description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: tool.readOnly, DestructiveHint: new(false), IdempotentHint: tool.readOnly, OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in projectToolInput) (*mcp.CallToolResult, projectToolOutput, error) {
			return d.projectTool(ctx, class, operation, in)
		})
	}
}
