// Package projectops implements Project-confined file changes and private git
// checkpoints. The caller must authorize every operation and affected path;
// these APIs never grant permissions. Rollback records are durable artifacts,
// not a separate history database.
package projectops

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/runtime"
)

const (
	MaxFileBytes     = 512 * 1024
	MaxReadBytes     = 64 * 1024
	MaxPatchBytes    = 2 * 1024 * 1024
	MaxPatchFiles    = 20
	maxArtifactBytes = 6 * 1024 * 1024
)

var ErrConflict = errors.New("projectops: file changed; operation conflicts")

// Scope is supplied by the authorized caller, never derived from a file or ID.
type Scope struct {
	SessionID string
	RunID     string
}

// Service owns directory handles. Close it when the Project binding is retired.
// A binding is a snapshot: callers must refresh it after Project policy changes.
type Service struct {
	project      runtime.Project
	rootPath     string
	root         *os.File
	artifacts    *os.File
	artifactPath string
	writable     bool
	store        *runtime.Store
	mu           sync.Mutex
}

func New(project runtime.Project, authorizedRoot, artifactDir string, store *runtime.Store) (*Service, error) {
	if store == nil || project.ID == "" {
		return nil, errors.New("projectops: Project and runtime store required")
	}
	real, err := filepath.EvalSymlinks(authorizedRoot)
	if err != nil {
		return nil, errors.New("projectops: root unavailable")
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return nil, errors.New("projectops: root unavailable")
	}
	matched, writable := false, false
	for _, registered := range project.Roots {
		candidate, e := filepath.EvalSymlinks(registered.Path)
		if e != nil {
			continue
		}
		candidate, e = filepath.Abs(candidate)
		if e == nil && candidate == real {
			matched = true
			writable = registered.Writable
			break
		}
	}
	if !matched || sensitive(filepath.Base(real), nil) {
		return nil, errors.New("projectops: unauthorized root")
	}
	for _, pattern := range project.SensitivePaths {
		if _, err := path.Match(pattern, ""); err != nil {
			return nil, errors.New("projectops: invalid sensitive pattern")
		}
	}
	root, err := openDir(real)
	if err != nil {
		return nil, errors.New("projectops: root unavailable")
	}
	if err := os.MkdirAll(artifactDir, 0700); err != nil {
		root.Close()
		return nil, errors.New("projectops: artifact directory unavailable")
	}
	artifacts, err := openDir(artifactDir)
	if err != nil {
		root.Close()
		return nil, errors.New("projectops: artifact directory unavailable")
	}
	if err := artifacts.Chmod(0700); err != nil {
		root.Close()
		artifacts.Close()
		return nil, err
	}
	artifactPath, err := filepath.Abs(artifactDir)
	if err != nil {
		root.Close()
		artifacts.Close()
		return nil, err
	}
	project.Roots = append([]runtime.ProjectRoot(nil), project.Roots...)
	project.SensitivePaths = append([]string(nil), project.SensitivePaths...)
	for index, pattern := range project.SensitivePaths {
		project.SensitivePaths[index] = strings.ToLower(pattern)
	}
	return &Service{project: project, rootPath: real, root: root, artifacts: artifacts, artifactPath: artifactPath, writable: writable, store: store}, nil
}

func (s *Service) Close() error { return errors.Join(s.root.Close(), s.artifacts.Close()) }

func cleanPath(name string) (string, error) {
	if name == "" || filepath.IsAbs(name) || strings.ContainsRune(name, 0) {
		return "", errors.New("projectops: relative file path required")
	}
	// Reject traversal even when cleaning would happen to stay inside the root.
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == ".." {
			return "", errors.New("projectops: traversal forbidden")
		}
	}
	name = path.Clean(filepath.ToSlash(name))
	if name == "." {
		return "", errors.New("projectops: file path required")
	}
	return name, nil
}

// Defaults mirror V1 sensitive.go without its process-global opt-in. Project
// patterns are additional deny rules; a directory pattern denies descendants.
func sensitive(name string, patterns []string) bool {
	lower := strings.ToLower(name)
	parts := strings.Split(lower, "/")
	for _, part := range parts {
		switch part {
		case ".git", ".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".secrets":
			return true
		}
	}
	base := path.Base(lower)
	switch base {
	case ".env", ".envrc", ".npmrc", ".pypirc", ".netrc", ".git-credentials", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519":
		return true
	}
	if strings.HasPrefix(base, ".env.") {
		switch base {
		case ".env.example", ".env.sample", ".env.template", ".env.dist":
		default:
			return true
		}
	}
	if strings.HasSuffix(base, ".tfstate") || strings.Contains(base, ".tfstate.") || strings.HasSuffix(base, ".tfvars") || strings.HasSuffix(base, ".tfvars.json") {
		return true
	}
	switch path.Ext(base) {
	case ".pem", ".key", ".p12", ".pfx", ".jks", ".keystore":
		return true
	}
	for _, pattern := range patterns {
		prefix := lower
		for {
			if ok, _ := path.Match(pattern, prefix); ok {
				return true
			}
			if !strings.Contains(prefix, "/") {
				break
			}
			prefix = path.Dir(prefix)
		}
		// A recursive directory glob is common in Project registrations.
		if directory, ok := strings.CutSuffix(pattern, "/**"); ok && (lower == directory || strings.HasPrefix(lower, directory+"/")) {
			return true
		}
	}
	return false
}

func (s *Service) allowed(name string) (string, error) {
	rel, err := cleanPath(name)
	if err != nil {
		return "", err
	}
	if sensitive(rel, s.project.SensitivePaths) {
		return "", errors.New("projectops: sensitive path forbidden")
	}
	return rel, nil
}

func digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "art_" + hex.EncodeToString(b[:]), nil
}

func readBounded(f *os.File, limit int) ([]byte, error) {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("projectops: regular file required")
	}
	if info.Size() > int64(limit) {
		return nil, errors.New("projectops: file exceeds byte limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, errors.New("projectops: read failed")
	}
	if len(data) > limit {
		return nil, errors.New("projectops: file exceeds byte limit")
	}
	return data, nil
}

type ReadResult struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	Digest     string `json:"digest"`
	Size       int64  `json:"size"`
	NextOffset int64  `json:"next_offset"`
	EOF        bool   `json:"eof"`
}

func (s *Service) Read(name string, offset int64, limit int) (ReadResult, error) {
	rel, err := s.allowed(name)
	if err != nil {
		return ReadResult{}, err
	}
	if offset < 0 || limit < 1 || limit > MaxReadBytes {
		return ReadResult{}, errors.New("projectops: invalid read bounds")
	}
	data, _, err := readFile(s.root, rel, MaxFileBytes)
	if err != nil {
		return ReadResult{}, err
	}
	if offset > int64(len(data)) {
		return ReadResult{}, errors.New("projectops: offset exceeds file")
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return ReadResult{}, errors.New("projectops: binary read forbidden")
	}
	if offset < int64(len(data)) && !utf8.RuneStart(data[offset]) {
		return ReadResult{}, errors.New("projectops: offset splits UTF-8 character")
	}
	end := min(int64(len(data)), offset+int64(limit))
	for end < int64(len(data)) && end > offset && !utf8.RuneStart(data[end]) {
		end--
	}
	if end == offset && offset < int64(len(data)) {
		return ReadResult{}, errors.New("projectops: limit smaller than next UTF-8 character")
	}
	return ReadResult{Path: rel, Content: string(data[offset:end]), Digest: digest(data), Size: int64(len(data)), NextOffset: end, EOF: end == int64(len(data))}, nil
}

// ReadText returns one bounded complete snapshot for trusted local output
// gates. Callers must redact the complete text before paginating for egress.
func (s *Service) ReadText(name string) (ReadResult, error) {
	rel, err := s.allowed(name)
	if err != nil {
		return ReadResult{}, err
	}
	data, _, err := readFile(s.root, rel, MaxFileBytes)
	if err != nil {
		return ReadResult{}, err
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return ReadResult{}, errors.New("projectops: binary read forbidden")
	}
	return ReadResult{Path: rel, Content: string(data), Digest: digest(data), Size: int64(len(data)), NextOffset: int64(len(data)), EOF: true}, nil
}

func (s *Service) validateScope(scope Scope) error {
	run, err := s.store.GetRun(scope.RunID)
	if err != nil || run.SessionID != scope.SessionID || run.ProjectID != s.project.ID {
		return errors.New("projectops: producer outside Project/session")
	}
	session, err := s.store.GetSession(scope.SessionID)
	if err != nil || session.ProjectID != s.project.ID || session.Status != runtime.SessionOpen {
		return errors.New("projectops: open Project session required")
	}
	return nil
}

func (s *Service) persistArtifact(scope Scope, kind runtime.ArtifactKind, payload []byte, id string) (runtime.Artifact, error) {
	if len(payload) > maxArtifactBytes {
		return runtime.Artifact{}, errors.New("projectops: artifact exceeds byte limit")
	}
	if err := replaceFile(s.artifacts, id+".json", payload, 0600, true); err != nil {
		return runtime.Artifact{}, err
	}
	a := runtime.Artifact{ID: id, ProducerKind: runtime.ProducedByRun, ProducerID: scope.RunID, Kind: kind, Reference: filepath.Join(s.artifactPath, id+".json"), Digest: digest(payload), SizeBytes: int64(len(payload)), Sensitivity: "project", Retention: "project", CreatedAt: time.Now().UTC()}
	// Journal only bounded metadata, never file contents or local paths.
	metadata, _ := json.Marshal(struct {
		ID          string               `json:"id"`
		Kind        runtime.ArtifactKind `json:"kind"`
		Digest      string               `json:"digest"`
		Size        int64                `json:"size"`
		Sensitivity string               `json:"sensitivity"`
		Retention   string               `json:"retention"`
	}{a.ID, a.Kind, a.Digest, a.SizeBytes, a.Sensitivity, a.Retention})
	err := s.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutArtifact(a); err != nil {
			return err
		}
		_, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamRun(scope.RunID), At: a.CreatedAt, SessionID: scope.SessionID, ProjectID: s.project.ID, Source: runtime.SourceRuntime, Kind: "artifact.created", Channel: runtime.ExecutionBackground, Payload: string(metadata)})
		return err
	})
	if err != nil {
		_ = removeFile(s.artifacts, id+".json")
		return runtime.Artifact{}, err
	}
	return a, nil
}

func (s *Service) loadArtifact(id string, kind runtime.ArtifactKind) ([]byte, error) {
	if len(id) != 36 || !strings.HasPrefix(id, "art_") {
		return nil, errors.New("projectops: invalid artifact ID")
	}
	if _, err := hex.DecodeString(id[4:]); err != nil {
		return nil, errors.New("projectops: invalid artifact ID")
	}
	a, err := s.store.GetArtifact(id)
	if err != nil || a.Kind != kind || a.Reference != filepath.Join(s.artifactPath, id+".json") {
		return nil, errors.New("projectops: artifact unavailable")
	}
	data, _, err := readFile(s.artifacts, id+".json", maxArtifactBytes)
	if err != nil || digest(data) != a.Digest || int64(len(data)) != a.SizeBytes {
		return nil, fmt.Errorf("projectops: artifact integrity failure")
	}
	return data, nil
}
