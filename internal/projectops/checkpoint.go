package projectops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/edynasty/codebridge/internal/runtime"
)

// Paths is an explicit tracked-file selection, not a directory or implicit
// dirty-tree scan. Untracked is a separate exact-path allowlist. Empty lists
// capture the base tree without the user's unrelated staged/unstaged changes.
type CheckpointSpec struct {
	Paths     []string `json:"paths"`
	Untracked []string `json:"untracked"`
	Scope     Scope    `json:"-"`
}
type CheckpointResult struct {
	Base     string           `json:"base"`
	Commit   string           `json:"commit"`
	Ref      string           `json:"ref"`
	Artifact runtime.Artifact `json:"artifact"`
}
type checkpointRecord struct {
	ProjectID string   `json:"project_id"`
	Root      string   `json:"root"`
	Base      string   `json:"base"`
	Commit    string   `json:"commit"`
	Ref       string   `json:"ref"`
	Paths     []string `json:"paths"`
}

type boundedOutput struct {
	bytes.Buffer
	limit int
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("git output exceeds limit")
	}
	return b.Buffer.Write(p)
}

// Never inherit GIT_INDEX_FILE, repository overrides, injected configuration,
// external diff commands or author identity from the daemon's environment.
func gitEnvironment(index string) []string {
	env := make([]string, 0)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "GIT_INDEX_FILE="+index, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=CodeBridge", "GIT_AUTHOR_EMAIL=codebridge@localhost", "GIT_COMMITTER_NAME=CodeBridge", "GIT_COMMITTER_EMAIL=codebridge@localhost")
}

func (s *Service) git(ctx context.Context, index string, input io.Reader, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"--literal-pathspecs", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "commit.gpgsign=false", "-C", s.rootPath}, args...)...)
	command.Env = gitEnvironment(index)
	command.Stdin = input
	output := &boundedOutput{limit: MaxPatchBytes}
	diagnostic := &boundedOutput{limit: MaxReadBytes}
	command.Stdout = output
	command.Stderr = diagnostic
	if err := command.Run(); err != nil {
		return nil, errors.New("projectops: git operation failed")
	}
	return output.Bytes(), nil
}

func objectID(output []byte) (string, error) {
	id := strings.TrimSpace(string(output))
	if len(id) != 40 && len(id) != 64 {
		return "", errors.New("projectops: invalid git object ID")
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", errors.New("projectops: invalid git object ID")
		}
	}
	return id, nil
}

func (s *Service) Checkpoint(ctx context.Context, spec CheckpointSpec) (CheckpointResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable {
		return CheckpointResult{}, errors.New("projectops: root is read-only")
	}
	if err := s.validateScope(spec.Scope); err != nil {
		return CheckpointResult{}, err
	}
	if len(spec.Paths)+len(spec.Untracked) > MaxPatchFiles {
		return CheckpointResult{}, errors.New("projectops: checkpoint selection exceeds file limit")
	}
	current, err := os.Stat(s.rootPath)
	held, e := s.root.Stat()
	if err != nil || e != nil || !os.SameFile(current, held) {
		return CheckpointResult{}, errors.New("projectops: root binding changed")
	}
	id, err := newID()
	if err != nil {
		return CheckpointResult{}, err
	}
	// The temp directory and index are private; no operation touches .git/index.
	temp, err := os.MkdirTemp(s.artifactPath, ".checkpoint-")
	if err != nil {
		return CheckpointResult{}, errors.New("projectops: checkpoint directory unavailable")
	}
	defer os.RemoveAll(temp)
	index := filepath.Join(temp, "index")
	top, err := s.git(ctx, index, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return CheckpointResult{}, err
	}
	topReal, err := filepath.EvalSymlinks(strings.TrimSpace(string(top)))
	if err != nil || topReal != s.rootPath {
		return CheckpointResult{}, errors.New("projectops: checkpoint requires Project repository root")
	}
	baseOutput, err := s.git(ctx, index, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return CheckpointResult{}, err
	}
	base, err := objectID(baseOutput)
	if err != nil {
		return CheckpointResult{}, err
	}
	if _, err := s.git(ctx, index, nil, "read-tree", base); err != nil {
		return CheckpointResult{}, err
	}
	tree, err := s.git(ctx, index, nil, "ls-tree", "-r", "-z", base)
	if err != nil {
		return CheckpointResult{}, err
	}
	tracked := map[string]bool{}
	for _, row := range bytes.Split(tree, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		header, name, ok := strings.Cut(string(row), "\t")
		if !ok {
			return CheckpointResult{}, errors.New("projectops: invalid git tree")
		}
		rel, err := cleanPath(name)
		if err != nil {
			return CheckpointResult{}, err
		}
		fields := strings.Fields(header)
		if len(fields) != 3 {
			return CheckpointResult{}, errors.New("projectops: invalid git tree entry")
		}
		tracked[rel] = true
		// Do not retain secret paths or symlink/gitlink entries in the WIP
		// tree, including paths already committed in the base repository.
		if sensitive(rel, s.project.SensitivePaths) || fields[0] == "120000" || fields[0] == "160000" {
			if _, err := s.git(ctx, index, nil, "update-index", "--force-remove", "--", rel); err != nil {
				return CheckpointResult{}, err
			}
		}
	}
	selected := make([]string, 0, len(spec.Paths)+len(spec.Untracked))
	seen := map[string]bool{}
	total := 0
	for group, paths := range [][]string{spec.Paths, spec.Untracked} {
		for _, name := range paths {
			rel, err := s.allowed(name)
			if err != nil {
				return CheckpointResult{}, err
			}
			if seen[rel] {
				return CheckpointResult{}, errors.New("projectops: duplicate checkpoint path")
			}
			seen[rel] = true
			if (group == 0 && !tracked[rel]) || (group == 1 && tracked[rel]) {
				return CheckpointResult{}, errors.New("projectops: tracked/untracked selection mismatch")
			}
			data, mode, exists, err := snapshot(s.root, rel)
			if err != nil {
				return CheckpointResult{}, err
			}
			if !exists {
				if group == 1 {
					return CheckpointResult{}, errors.New("projectops: allowlisted untracked file missing")
				}
				if _, err := s.git(ctx, index, nil, "update-index", "--force-remove", "--", rel); err != nil {
					return CheckpointResult{}, err
				}
			} else {
				total += len(data)
				if total > MaxPatchBytes {
					return CheckpointResult{}, errors.New("projectops: checkpoint exceeds byte limit")
				}
				hashOutput, err := s.git(ctx, index, bytes.NewReader(data), "hash-object", "-w", "--stdin")
				if err != nil {
					return CheckpointResult{}, err
				}
				hash, err := objectID(hashOutput)
				if err != nil {
					return CheckpointResult{}, err
				}
				gitMode := "100644"
				if mode&0111 != 0 {
					gitMode = "100755"
				}
				// index-info's NUL mode handles tabs/newlines without shell or
				// pathspec interpretation. No git clean/smudge filters run.
				entry := fmt.Sprintf("%s %s\t%s\x00", gitMode, hash, rel)
				if _, err := s.git(ctx, index, strings.NewReader(entry), "update-index", "-z", "--index-info"); err != nil {
					return CheckpointResult{}, err
				}
			}
			selected = append(selected, rel)
		}
	}
	treeOutput, err := s.git(ctx, index, nil, "write-tree")
	if err != nil {
		return CheckpointResult{}, err
	}
	treeID, err := objectID(treeOutput)
	if err != nil {
		return CheckpointResult{}, err
	}
	commitOutput, err := s.git(ctx, index, strings.NewReader("CodeBridge private Project checkpoint\n"), "commit-tree", treeID, "-p", base)
	if err != nil {
		return CheckpointResult{}, err
	}
	commit, err := objectID(commitOutput)
	if err != nil {
		return CheckpointResult{}, err
	}
	ref := "refs/codebridge/checkpoints/" + id
	zero := strings.Repeat("0", len(commit))
	if _, err := s.git(ctx, index, nil, "update-ref", ref, commit, zero); err != nil {
		return CheckpointResult{}, err
	}
	record := checkpointRecord{ProjectID: s.project.ID, Root: s.rootPath, Base: base, Commit: commit, Ref: ref, Paths: selected}
	payload, err := json.Marshal(record)
	if err != nil {
		return CheckpointResult{}, err
	}
	artifact, err := s.persistArtifact(spec.Scope, runtime.ArtifactCommit, payload, id)
	if err != nil {
		_, cleanupErr := s.git(context.WithoutCancel(ctx), index, nil, "update-ref", "-d", ref, commit)
		return CheckpointResult{}, errors.Join(err, cleanupErr)
	}
	return CheckpointResult{Base: base, Commit: commit, Ref: ref, Artifact: artifact}, nil
}
