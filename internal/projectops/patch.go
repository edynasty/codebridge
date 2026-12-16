package projectops

import (
	"encoding/json"
	"errors"
	"io/fs"
	goruntime "runtime"
	"strings"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/runtime"
)

// FileEdit retains V1 exact-match semantics: empty OldText creates a file,
// empty NewText deletes a full-content match, otherwise replace one occurrence.
type FileEdit struct {
	Path    string `json:"path"`
	OldText string `json:"old_text"`
	NewText string `json:"new_text"`
}
type Change struct {
	Path         string `json:"path"`
	Action       string `json:"action"`
	BeforeDigest string `json:"before_digest,omitempty"`
	AfterDigest  string `json:"after_digest,omitempty"`
}
type PatchResult struct {
	Applied  bool              `json:"applied"`
	Preview  bool              `json:"preview"`
	Changes  []Change          `json:"changes"`
	Artifact *runtime.Artifact `json:"artifact,omitempty"`
}

type fileVersion struct {
	Exists  bool   `json:"exists"`
	Content []byte `json:"content,omitempty"`
	Mode    uint32 `json:"mode,omitempty"`
}
type patchFile struct {
	Path   string      `json:"path"`
	Before fileVersion `json:"before"`
	After  fileVersion `json:"after"`
}
type patchRecord struct {
	ProjectID string      `json:"project_id"`
	Root      string      `json:"root"`
	SessionID string      `json:"session_id"`
	Files     []patchFile `json:"files"`
}

func validText(text string) bool { return utf8.ValidString(text) && !strings.ContainsRune(text, 0) }

func (s *Service) version(name string) (fileVersion, error) {
	data, mode, exists, err := snapshot(s.root, name)
	return fileVersion{Exists: exists, Content: data, Mode: uint32(mode)}, err
}
func same(a, b fileVersion) bool {
	if a.Exists != b.Exists {
		return false
	}
	if !a.Exists {
		return true
	}
	if digest(a.Content) != digest(b.Content) {
		return false
	}
	if goruntime.GOOS == "windows" {
		return (a.Mode&0222 == 0) == (b.Mode&0222 == 0)
	}
	return a.Mode == b.Mode
}

func summarize(files []patchFile) []Change {
	out := make([]Change, 0, len(files))
	for _, f := range files {
		c := Change{Path: f.Path, Action: "replace"}
		if !f.Before.Exists {
			c.Action = "create"
		} else {
			c.BeforeDigest = digest(f.Before.Content)
		}
		if !f.After.Exists {
			c.Action = "delete"
		} else {
			c.AfterDigest = digest(f.After.Content)
		}
		out = append(out, c)
	}
	return out
}

func (s *Service) ApplyPatch(edits []FileEdit, preview bool, scope Scope) (PatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable {
		return PatchResult{}, errors.New("projectops: root is read-only")
	}
	if err := s.validateScope(scope); err != nil {
		return PatchResult{}, err
	}
	if len(edits) == 0 || len(edits) > MaxPatchFiles {
		return PatchResult{}, errors.New("projectops: invalid patch file count")
	}
	files := make([]patchFile, 0, len(edits))
	seen := map[string]bool{}
	total := 0
	for _, edit := range edits {
		rel, err := s.allowed(edit.Path)
		if err != nil {
			return PatchResult{}, err
		}
		if seen[rel] {
			return PatchResult{}, errors.New("projectops: duplicate patch path")
		}
		seen[rel] = true
		if len(edit.OldText) > MaxFileBytes || len(edit.NewText) > MaxFileBytes || !validText(edit.OldText) || !validText(edit.NewText) {
			return PatchResult{}, errors.New("projectops: text patch exceeds bounds or contains binary data")
		}
		before, err := s.version(rel)
		if err != nil {
			return PatchResult{}, err
		}
		if !validText(string(before.Content)) {
			return PatchResult{}, errors.New("projectops: binary patch forbidden")
		}
		after := fileVersion{Exists: true, Mode: before.Mode}
		if !before.Exists {
			after.Mode = 0644
		}
		switch {
		case edit.OldText == "" && edit.NewText != "":
			if before.Exists {
				return PatchResult{}, ErrConflict
			}
			after.Content = []byte(edit.NewText)
		case edit.OldText != "" && edit.NewText == "":
			if !before.Exists || string(before.Content) != edit.OldText {
				return PatchResult{}, ErrConflict
			}
			after = fileVersion{}
		case edit.OldText != "" && edit.NewText != "":
			if !before.Exists || strings.Count(string(before.Content), edit.OldText) != 1 {
				return PatchResult{}, ErrConflict
			}
			after.Content = []byte(strings.Replace(string(before.Content), edit.OldText, edit.NewText, 1))
		default:
			return PatchResult{}, errors.New("projectops: empty edit")
		}
		total += len(before.Content) + len(after.Content)
		if len(after.Content) > MaxFileBytes || total > MaxPatchBytes {
			return PatchResult{}, errors.New("projectops: patch exceeds byte limit")
		}
		files = append(files, patchFile{Path: rel, Before: before, After: after})
	}
	if preview {
		return PatchResult{Preview: true, Changes: summarize(files)}, nil
	}
	return s.apply(files, scope)
}

// Write is an exact full-file replacement. An existing file requires its
// current digest; an empty expectedDigest means create-only (including empty).
func (s *Service) Write(name, content, expectedDigest string, scope Scope) (PatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable {
		return PatchResult{}, errors.New("projectops: root is read-only")
	}
	if err := s.validateScope(scope); err != nil {
		return PatchResult{}, err
	}
	rel, err := s.allowed(name)
	if err != nil {
		return PatchResult{}, err
	}
	if len(content) > MaxFileBytes || !validText(content) {
		return PatchResult{}, errors.New("projectops: text write exceeds bounds or contains binary data")
	}
	before, err := s.version(rel)
	if err != nil {
		return PatchResult{}, err
	}
	if (before.Exists && (expectedDigest == "" || digest(before.Content) != expectedDigest)) || (!before.Exists && expectedDigest != "") {
		return PatchResult{}, ErrConflict
	}
	after := fileVersion{Exists: true, Content: []byte(content), Mode: before.Mode}
	if !before.Exists {
		after.Mode = 0644
	}
	return s.apply([]patchFile{{Path: rel, Before: before, After: after}}, scope)
}

func (s *Service) install(name string, version fileVersion, createOnly bool) error {
	if !version.Exists {
		return removeFile(s.root, name)
	}
	return replaceFile(s.root, name, version.Content, fs.FileMode(version.Mode), createOnly)
}

func (s *Service) apply(files []patchFile, scope Scope) (PatchResult, error) {
	// Recheck every precondition before publishing the durable rollback record.
	// External editors aren't locked: compare again immediately before each
	// replacement; replacements never modify a hard-link's other pathname.
	for _, f := range files {
		current, err := s.version(f.Path)
		if err != nil {
			return PatchResult{}, err
		}
		if !same(current, f.Before) {
			return PatchResult{}, ErrConflict
		}
	}
	record := patchRecord{ProjectID: s.project.ID, Root: s.rootPath, SessionID: scope.SessionID, Files: files}
	payload, err := json.Marshal(record)
	if err != nil {
		return PatchResult{}, err
	}
	id, err := newID()
	if err != nil {
		return PatchResult{}, err
	}
	artifact, err := s.persistArtifact(scope, runtime.ArtifactPatch, payload, id)
	if err != nil {
		return PatchResult{}, err
	}
	result := PatchResult{Changes: summarize(files), Artifact: &artifact}
	for i, f := range files {
		current, err := s.version(f.Path)
		attempted := false
		if err == nil && !same(current, f.Before) {
			err = ErrConflict
		}
		if err == nil {
			attempted = true
			err = s.install(f.Path, f.After, !f.Before.Exists)
		}
		if err != nil {
			end := i
			if attempted {
				end++
			}
			// Compensation only restores our exact post-state. A concurrent
			// user's change is never silently overwritten to hide a failure.
			for j := end - 1; j >= 0; j-- {
				previous := files[j]
				now, e := s.version(previous.Path)
				if e != nil {
					err = errors.Join(err, e)
					continue
				}
				if same(now, previous.Before) {
					continue
				}
				if !same(now, previous.After) {
					err = errors.Join(err, ErrConflict)
					continue
				}
				if e := s.install(previous.Path, previous.Before, !previous.After.Exists); e != nil {
					err = errors.Join(err, e)
				}
			}
			return result, err
		}
	}
	result.Applied = true
	return result, nil
}

func (s *Service) patch(id string) (patchRecord, error) {
	data, err := s.loadArtifact(id, runtime.ArtifactPatch)
	if err != nil {
		return patchRecord{}, err
	}
	var record patchRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return patchRecord{}, errors.New("projectops: invalid patch artifact")
	}
	if record.ProjectID != s.project.ID || record.Root != s.rootPath || len(record.Files) == 0 || len(record.Files) > MaxPatchFiles {
		return patchRecord{}, errors.New("projectops: patch outside Project")
	}
	for _, f := range record.Files {
		if _, err := s.allowed(f.Path); err != nil {
			return patchRecord{}, err
		}
	}
	return record, nil
}

// PatchPaths lets callers authorize every rollback path before calling rollback.
// It does not itself authorize access to an artifact or session.
func (s *Service) PatchPaths(id string) ([]string, error) {
	record, err := s.patch(id)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(record.Files))
	for _, f := range record.Files {
		paths = append(paths, f.Path)
	}
	return paths, nil
}

func (s *Service) RollbackPatch(id string, scope Scope) (PatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable {
		return PatchResult{}, errors.New("projectops: root is read-only")
	}
	if err := s.validateScope(scope); err != nil {
		return PatchResult{}, err
	}
	record, err := s.patch(id)
	if err != nil {
		return PatchResult{}, err
	}
	if record.SessionID != scope.SessionID {
		return PatchResult{}, errors.New("projectops: patch belongs to another session")
	}
	inverse := make([]patchFile, 0, len(record.Files))
	for _, f := range record.Files {
		inverse = append(inverse, patchFile{Path: f.Path, Before: f.After, After: f.Before})
	}
	return s.apply(inverse, scope)
}
