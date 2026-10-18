package daemon

import (
	"context"
	"errors"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/edynasty/codebridge/internal/runtime"
)

// ProjectToolService is the operation-scoped Project filesystem port. The
// adapter owns root selection; no request supplies a physical root or locator.
type ProjectToolService interface {
	Close() error
	Read(string, int64, int) (projectops.ReadResult, error)
	ReadText(string) (projectops.ReadResult, error)
	Write(string, string, string, projectops.Scope) (projectops.PatchResult, error)
	ApplyPatch([]projectops.FileEdit, bool, projectops.Scope) (projectops.PatchResult, error)
	PatchPaths(string) ([]string, error)
	RollbackPatch(string, projectops.Scope) (projectops.PatchResult, error)
	Checkpoint(context.Context, projectops.CheckpointSpec) (projectops.CheckpointResult, error)
}

// ProjectToolStore is optional, never a parallel store or permission state.
type ProjectToolStore interface {
	OpenProjectToolService(projectID, artifactDir string) (ProjectToolService, error)
	ProjectArtifactOwned(artifactID, sessionID, projectID string) error
	LiveProjectGrant(verb, selector, sessionID, projectID, runID string) (bool, error)
}

func (a *runtimeStoreAdapter) OpenProjectToolService(projectID, artifactDir string) (ProjectToolService, error) {
	project, err := a.store.GetProject(projectID)
	if err != nil || project.Status != runtime.ProjectActive || len(project.Roots) == 0 {
		return nil, errors.New("permission_denied: project_unavailable")
	}
	return projectops.New(*project, project.Roots[0].Path, artifactDir, a.store)
}

func (a *runtimeStoreAdapter) ProjectArtifactOwned(id, sessionID, projectID string) error {
	artifact, err := a.store.GetArtifact(id)
	if err != nil || artifact.ProducerKind != runtime.ProducedByRun || artifact.Kind != runtime.ArtifactPatch {
		return errors.New("permission_denied: artifact_not_owned")
	}
	run, err := a.store.GetRun(artifact.ProducerID)
	if err != nil || run.SessionID != sessionID || run.ProjectID != projectID {
		return errors.New("permission_denied: artifact_not_owned")
	}
	return nil
}

func (a *runtimeStoreAdapter) LiveProjectGrant(verb, selector, sessionID, projectID, runID string) (bool, error) {
	// Empty session filter returns every exact-selector live grant; explicit
	// scope checks below preserve the same attenuation as ConsumeExactGrant.
	grants, err := a.store.LiveGrants(runtime.Verb(verb), selector, "")
	if err != nil {
		return false, err
	}
	for _, grant := range grants {
		if grant.RunID != "" && grant.RunID != runID {
			continue
		}
		switch grant.Scope {
		case runtime.ScopeOnce, runtime.ScopeSession:
			if sessionID != "" && grant.SessionID == sessionID {
				return true, nil
			}
		case runtime.ScopeProject:
			if projectID != "" && grant.ProjectID == projectID {
				return true, nil
			}
		case runtime.ScopeAlways:
			return true, nil
		}
	}
	return false, nil
}
