package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/edynasty/codebridge/internal/runtime"
)

type projectTestAgents struct {
	AgentRuntime
	runs map[string]AgentRunRecord
}

func (a *projectTestAgents) Get(id string) (AgentRunRecord, error) {
	run, ok := a.runs[id]
	if !ok {
		return AgentRunRecord{}, explicitAgentError("permission_denied", "run_not_owned")
	}
	return run, nil
}

func (a *projectTestAgents) Close() error { return nil }

func projectDaemonFixture(t *testing.T) (*Daemon, *runtimeStoreAdapter, string, projectToolInput) {
	t.Helper()
	cfg := testConfig(t)
	raw, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := raw.(*runtimeStoreAdapter)
	t.Cleanup(func() { _ = store.Close() })
	root := t.TempDir()
	now := time.Now()
	in := projectToolInput{SessionID: "ses_project", ProjectID: "prj_project", RunID: "run_project"}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: in.ProjectID, Name: "project", Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: in.SessionID, ProjectID: in.ProjectID, CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: "ses_other", ProjectID: in.ProjectID, CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: in.RunID, SessionID: in.SessionID, ProjectID: in.ProjectID, Kind: runtime.RunAgent, Status: runtime.RunCompleted, CreatedAt: now, FinishedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	cfg.Store = store
	cfg.Agents = &projectTestAgents{runs: map[string]AgentRunRecord{in.RunID: {ID: in.RunID, SessionID: in.SessionID, ProjectID: in.ProjectID, Status: "completed", Terminal: true}}}
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.guardAllowForTests = true
	return d, store, root, in
}

func projectTestRule(t *testing.T, store *runtimeStoreAdapter, id, effect, verb, selector string) {
	t.Helper()
	now := time.Now()
	if err := store.store.Update(func(tx *runtime.Tx) error {
		return tx.PutPolicyRule(runtime.PolicyRule{ID: id, Effect: runtime.PolicyEffect(effect), Verb: runtime.Verb(verb), Selector: selector, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
}
func projectTestGrant(t *testing.T, store *runtimeStoreAdapter, id, verb, selector, sessionID, projectID string, scope runtime.GrantScope) {
	t.Helper()
	if err := store.store.Update(func(tx *runtime.Tx) error {
		return tx.PutGrant(runtime.Grant{ID: id, Verb: runtime.Verb(verb), Selector: selector, Scope: scope, SessionID: sessionID, ProjectID: projectID, Channel: runtime.ApprovalLocalUI, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProjectToolOwnedRunAndNoLocalReferenceEgress(t *testing.T) {
	d, store, root, in := projectDaemonFixture(t)
	projectTestRule(t, store, "allow-write", "allow", "filesystem.write", "*")
	in.Path = "new.txt"
	in.Content = "text"
	result, out, err := d.projectTool(context.Background(), CallerRemoteAI, "project_write", in)
	if err != nil || result == nil || !result.IsError || out.Error == nil || out.Error.Category != "permission_denied" {
		t.Fatalf("cross-caller write: %+v %+v %v", result, out, err)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("cross-caller write reached filesystem")
	}
	wrong := in
	wrong.ProjectID = "prj_other"
	_, out, err = d.projectTool(context.Background(), CallerLocalMCP, "project_write", wrong)
	if err != nil || out.Error == nil || out.Error.Category != "permission_denied" {
		t.Fatalf("cross-project write: %+v %v", out, err)
	}
	result, out, err = d.projectTool(context.Background(), CallerLocalMCP, "project_write", in)
	if err != nil || out.Patch == nil || !out.Patch.Applied || out.Patch.Artifact == nil || (result != nil && result.IsError) {
		t.Fatalf("owned terminal-run write: %+v %+v %v", result, out, err)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), root) || strings.Contains(string(encoded), d.cfg.DataDir) || strings.Contains(strings.ToLower(string(encoded)), "reference") {
		t.Fatalf("local reference escaped: %s", encoded)
	}
	if out.Patch.Artifact.Digest == "" || out.Patch.Artifact.Size <= 0 || out.Patch.Artifact.Sensitivity == "" || out.Patch.Artifact.Retention == "" {
		t.Fatalf("artifact metadata missing: %+v", out.Patch.Artifact)
	}
}

func TestProjectPolicyAskPreservesEarlierOnceGrantAndDenyWins(t *testing.T) {
	d, store, root, in := projectDaemonFixture(t)
	in.Edits = []projectops.FileEdit{{Path: "first", NewText: "one"}, {Path: "second", NewText: "two"}}
	projectTestGrant(t, store, "grant-first", "filesystem.write", projectSelector(in.ProjectID, "first"), in.SessionID, "", runtime.ScopeOnce)
	result, out, err := d.projectTool(context.Background(), CallerLocalMCP, "apply_patch", in)
	if err != nil || result == nil || !result.IsError || out.Approval == nil || out.Error.Category != "approval_required" {
		t.Fatalf("missing path approval: %+v %+v %v", result, out, err)
	}
	metadata, ok := result.Meta["codebridge/approval"].(map[string]any)
	if !ok {
		t.Fatal("approval metadata missing")
	}
	token, _ := metadata["token"].(string)
	if token == "" {
		t.Fatal("approval token missing from _meta")
	}
	modelOutput, _ := json.Marshal(out)
	if strings.Contains(string(modelOutput), token) {
		t.Fatal("approval token entered model-visible output")
	}
	grant, err := store.store.GetGrant("grant-first")
	if err != nil || !grant.RevokedAt.IsZero() {
		t.Fatal("ask burned earlier once grant")
	}
	if _, err := os.Stat(filepath.Join(root, "first")); !os.IsNotExist(err) {
		t.Fatal("ask partially applied patch")
	}
	projectTestGrant(t, store, "grant-second", "filesystem.write", projectSelector(in.ProjectID, "second"), in.SessionID, "", runtime.ScopeOnce)
	projectTestRule(t, store, "allow-all", "allow", "filesystem.write", "*")
	projectTestRule(t, store, "deny-second", "deny", "filesystem.write", projectSelector(in.ProjectID, "second"))
	_, out, err = d.projectTool(context.Background(), CallerLocalMCP, "apply_patch", in)
	if err != nil || out.Error == nil || out.Error.Category != "permission_denied" {
		t.Fatalf("deny did not beat wildcard allow: %+v %v", out, err)
	}
	grant, err = store.store.GetGrant("grant-first")
	if err != nil || !grant.RevokedAt.IsZero() {
		t.Fatal("denied patch burned earlier once grant")
	}
	if _, err := os.Stat(filepath.Join(root, "first")); !os.IsNotExist(err) {
		t.Fatal("deny partially applied patch")
	}
	projectTestRule(t, store, "allow-all", "ask", "filesystem.write", "*")
	projectTestRule(t, store, "deny-second", "ask", "filesystem.write", projectSelector(in.ProjectID, "second"))
	_, out, err = d.projectTool(context.Background(), CallerLocalMCP, "apply_patch", in)
	if err != nil || out.Patch == nil || !out.Patch.Applied {
		t.Fatalf("approved retry failed: %+v %v", out, err)
	}
	for _, id := range []string{"grant-first", "grant-second"} {
		grant, err := store.store.GetGrant(id)
		if err != nil || grant.RevokedAt.IsZero() {
			t.Fatalf("successful operation did not consume %s", id)
		}
	}
	first, e := os.ReadFile(filepath.Join(root, "first"))
	second, e2 := os.ReadFile(filepath.Join(root, "second"))
	if e != nil || e2 != nil || string(first) != "one" || string(second) != "two" {
		t.Fatal("approved patch did not apply both files")
	}
}

func TestProjectExactGrantScopes(t *testing.T) {
	_, store, _, in := projectDaemonFixture(t)
	selector := projectSelector(in.ProjectID, "file")
	projectTestGrant(t, store, "wrong-session", "filesystem.write", selector, "ses_other", "", runtime.ScopeOnce)
	allowed, err := store.LiveProjectGrant("filesystem.write", selector, in.SessionID, in.ProjectID, in.RunID)
	if err != nil || allowed {
		t.Fatalf("other session grant matched: %v %v", allowed, err)
	}
	projectTestGrant(t, store, "project-scope", "filesystem.write", selector, "", in.ProjectID, runtime.ScopeProject)
	allowed, err = store.LiveProjectGrant("filesystem.write", selector, in.SessionID, in.ProjectID, in.RunID)
	if err != nil || !allowed {
		t.Fatalf("project grant missed: %v %v", allowed, err)
	}
	allowed, err = store.LiveProjectGrant("filesystem.write", selector, in.SessionID, "prj_other", in.RunID)
	if err != nil || allowed {
		t.Fatalf("project grant broadened: %v %v", allowed, err)
	}
	projectTestGrant(t, store, "always-scope", "filesystem.write", selector, "", "", runtime.ScopeAlways)
	allowed, err = store.LiveProjectGrant("filesystem.write", selector, in.SessionID, in.ProjectID, in.RunID)
	if err != nil || !allowed {
		t.Fatalf("always grant missed: %v %v", allowed, err)
	}
	allowed, err = store.LiveProjectGrant("filesystem.write", projectSelector(in.ProjectID, "other"), in.SessionID, in.ProjectID, in.RunID)
	if err != nil || allowed {
		t.Fatalf("exact selector broadened: %v %v", allowed, err)
	}
}

func TestProjectReadRedactsSecretAcrossInternalAndRequestedPages(t *testing.T) {
	d, store, root, in := projectDaemonFixture(t)
	projectTestRule(t, store, "read-allow", "allow", "filesystem.read", "*")
	secret := "cross-page-secret-1234"
	text := strings.Repeat("x", projectops.MaxReadBytes-5) + secret + "tail"
	if err := os.WriteFile(filepath.Join(root, "text"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	d.redactor.register(secret)
	in.Path = "text"
	in.Offset = projectops.MaxReadBytes - 5
	in.Limit = 4
	var assembled strings.Builder
	for {
		result, out, err := d.projectTool(context.Background(), CallerLocalMCP, "project_read", in)
		if err != nil || out.Read == nil || (result != nil && result.IsError) {
			t.Fatalf("read: %+v %+v %v", result, out, err)
		}
		assembled.WriteString(out.Read.Content)
		if out.Read.EOF {
			break
		}
		in.Offset = out.Read.NextOffset
	}
	if assembled.String() != redactedPlaceholder+"tail" {
		t.Fatalf("page-spanning secret leaked: %q", assembled.String())
	}
}

func TestProjectRollbackChecksArtifactOwnerBeforeDecodingBytes(t *testing.T) {
	d, store, _, in := projectDaemonFixture(t)
	projectTestRule(t, store, "write-allow", "allow", "filesystem.write", "*")
	in.Path = "owned"
	in.Content = "original"
	_, out, err := d.projectTool(context.Background(), CallerLocalMCP, "project_write", in)
	if err != nil || out.Patch == nil || out.Patch.Artifact == nil {
		t.Fatalf("seed artifact: %+v %v", out, err)
	}
	artifactID := out.Patch.Artifact.ID
	artifact, err := store.store.GetArtifact(artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact.Reference, []byte("not valid artifact bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	other := projectToolInput{SessionID: "ses_other", ProjectID: in.ProjectID, RunID: "run_other", ArtifactID: artifactID}
	now := time.Now()
	if err := store.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutSession(runtime.Session{ID: other.SessionID, ProjectID: other.ProjectID, CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: other.RunID, SessionID: other.SessionID, ProjectID: other.ProjectID, Kind: runtime.RunAgent, Status: runtime.RunCompleted, CreatedAt: now, FinishedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	d.cfg.Agents.(*projectTestAgents).runs[other.RunID] = AgentRunRecord{ID: other.RunID, SessionID: other.SessionID, ProjectID: other.ProjectID, Status: "completed", Terminal: true}
	_, out, err = d.projectTool(context.Background(), CallerLocalMCP, "rollback_patch", other)
	if err != nil || out.Error == nil || out.Error.Category != "permission_denied" || out.Error.Reason != "artifact_not_owned" {
		t.Fatalf("artifact decoded before owner gate: %+v %v", out, err)
	}
}

func TestProjectReadRejectsHardLinkedSensitiveAlias(t *testing.T) {
	d, store, root, in := projectDaemonFixture(t)
	projectTestRule(t, store, "read-allow", "allow", "filesystem.read", "*")
	secret := "unknown-to-redactor-secret"
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(root, ".env"), filepath.Join(root, "allowed.txt")); err != nil {
		t.Fatal(err)
	}
	in.Path = "allowed.txt"
	result, out, err := d.projectTool(context.Background(), CallerLocalMCP, "project_read", in)
	if err != nil || result == nil || !result.IsError || out.Error == nil || out.Read != nil {
		t.Fatalf("hard-linked secret reached MCP: %+v %+v %v", result, out, err)
	}
	encoded, err := json.Marshal(out)
	if err != nil || strings.Contains(string(encoded), secret) {
		t.Fatalf("secret escaped through refusal: %s %v", encoded, err)
	}
}
