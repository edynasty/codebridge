package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

func runtimeSetupID(prefix string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b[:]), nil
}
func (a *runtimeStoreAdapter) RegisterRuntimeProject(ctx context.Context, in projectRegisterInput) (map[string]any, error) {
	if len(in.Roots) < 1 || len(in.Roots) > 8 || len(in.SensitivePaths) > 128 || len(in.Name) > 128 {
		return nil, errors.New("invalid Project configuration")
	}
	if in.ProjectID == "" {
		var err error
		in.ProjectID, err = runtimeSetupID("prj_")
		if err != nil {
			return nil, err
		}
	}
	now := time.Now().UTC()
	project := runtime.Project{ID: in.ProjectID, Name: in.Name, Status: runtime.ProjectActive, SensitivePaths: in.SensitivePaths, CreatedAt: now, UpdatedAt: now}
	for _, root := range in.Roots {
		if !filepath.IsAbs(root.Path) {
			return nil, errors.New("project roots must be absolute")
		}
		real, err := filepath.EvalSymlinks(root.Path)
		if err != nil {
			return nil, err
		}
		dir, err := os.Open(real)
		if err != nil {
			return nil, err
		}
		info, err := dir.Stat()
		dir.Close()
		if err != nil || !info.IsDir() {
			return nil, errors.New("project root is not an accessible directory")
		}
		project.Roots = append(project.Roots, runtime.ProjectRoot{Path: real, Writable: root.Writable})
	}
	result := map[string]any{"project_id": project.ID, "name": project.Name, "roots": len(project.Roots)}
	err := a.store.UpdateContext(ctx, func(tx *runtime.Tx) error {
		existing, err := tx.GetProject(project.ID)
		if err == nil {
			if existing.Name == project.Name && reflect.DeepEqual(existing.Roots, project.Roots) && reflect.DeepEqual(existing.SensitivePaths, project.SensitivePaths) {
				return nil
			}
			return errors.New("existing Project cannot be reconfigured by registration")
		}
		if !errors.Is(err, runtime.ErrNotFound) {
			return err
		}
		if err := tx.PutProject(project); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"project_id": project.ID, "roots": len(project.Roots)})
		_, err = tx.AppendEvent(runtime.Event{Stream: runtime.StreamSystem, ProjectID: project.ID, Source: runtime.SourceRuntime, Kind: "project.registered", At: now, Payload: string(payload)})
		return err
	})
	return result, err
}
func (a *runtimeStoreAdapter) OpenRuntimeSession(ctx context.Context, in sessionOpenInput) (map[string]any, error) {
	switch in.CallerClass {
	case "local_ui", "local_mcp", "remote_ai":
	default:
		return nil, errors.New("invalid Session caller class")
	}
	if strings.TrimSpace(in.PrincipalID) == "" || len(in.PrincipalID) > 512 || len(in.Title) > 128 || strings.TrimSpace(in.ProjectID) == "" {
		return nil, errors.New("invalid Session configuration")
	}
	if in.SessionID == "" {
		var err error
		in.SessionID, err = runtimeSetupID("ses_")
		if err != nil {
			return nil, err
		}
	}
	now := time.Now().UTC()
	ses := runtime.Session{ID: in.SessionID, ProjectID: in.ProjectID, Title: in.Title, CallerClass: runtime.CallerClass(in.CallerClass), PrincipalID: in.PrincipalID, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}
	err := a.store.UpdateContext(ctx, func(tx *runtime.Tx) error {
		project, err := tx.GetProject(ses.ProjectID)
		if err != nil {
			return err
		}
		if project.Status != runtime.ProjectActive {
			return errors.New("project is archived")
		}
		existing, err := tx.GetSession(ses.ID)
		if err == nil {
			if existing.ProjectID == ses.ProjectID && existing.CallerClass == ses.CallerClass && existing.PrincipalID == ses.PrincipalID && existing.Title == ses.Title && existing.Status == runtime.SessionOpen {
				return nil
			}
			return errors.New("existing Session ownership cannot be changed")
		}
		if !errors.Is(err, runtime.ErrNotFound) {
			return err
		}
		if err := tx.PutSession(ses); err != nil {
			return err
		}
		_, err = tx.AppendEvent(runtime.Event{Stream: runtime.StreamSession(ses.ID), SessionID: ses.ID, ProjectID: ses.ProjectID, Source: runtime.SourceRuntime, Kind: "session.opened", At: now, Payload: `{"status":"open"}`})
		return err
	})
	return map[string]any{"session_id": ses.ID, "project_id": ses.ProjectID, "caller_class": in.CallerClass}, err
}
func (a *runtimeStoreAdapter) ImportRuntimeV1(ctx context.Context, in v1ImportInput, redact func(string) string) (map[string]any, error) {
	result, err := a.store.ImportV1(ctx, runtime.ImportV1Spec{Source: in.Source, Workspace: in.Workspace, ProjectID: in.ProjectID, CallerClass: runtime.CallerLocalUI, Redact: redact})
	return map[string]any{"session_id": result.SessionID, "runs": result.Runs, "events": result.Events, "already_imported": result.AlreadyImported}, err
}

func (a *runtimeStoreAdapter) ListRuntimeProjects(includeArchived bool) ([]projectOutput, error) {
	projects, err := a.store.ListProjects(includeArchived)
	if err != nil {
		return nil, err
	}
	out := make([]projectOutput, 0, len(projects))
	for _, project := range projects {
		out = append(out, projectProjection(project))
	}
	return out, nil
}

func (a *runtimeStoreAdapter) GetRuntimeProject(id string) (projectOutput, error) {
	project, err := a.store.GetProject(id)
	if err != nil {
		return projectOutput{}, err
	}
	return projectProjection(*project), nil
}

func (a *runtimeStoreAdapter) RenameRuntimeProject(ctx context.Context, id, name string) (projectOutput, error) {
	project, err := a.store.RenameProject(ctx, id, name)
	return projectProjection(project), err
}

func (a *runtimeStoreAdapter) ArchiveRuntimeProject(ctx context.Context, id string) (projectOutput, error) {
	project, err := a.store.ArchiveProject(ctx, id)
	return projectProjection(project), err
}

func (a *runtimeStoreAdapter) ListRuntimeSessions(projectID string, includeArchived bool) ([]projectSessionOutput, error) {
	sessions, err := a.store.ListSessions(projectID, "", includeArchived)
	if err != nil {
		return nil, err
	}
	out := make([]projectSessionOutput, 0, len(sessions))
	for _, session := range sessions {
		out = append(out, sessionProjection(session))
	}
	return out, nil
}

func (a *runtimeStoreAdapter) ArchiveRuntimeSession(ctx context.Context, id string) (projectSessionOutput, error) {
	session, err := a.store.ArchiveSession(ctx, id, "")
	return sessionProjection(session), err
}

func (a *runtimeStoreAdapter) OpenStandaloneSession(ctx context.Context, class, principalID, title string) (*runtime.Session, error) {
	ses, err := a.store.OpenStandaloneSession(ctx, runtime.CallerClass(class), principalID, title)
	if err != nil {
		return nil, err
	}
	return &ses, nil
}
