package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// State represents the current lifecycle phase of the updater.
type State string

const (
	StateIdle           State = "idle"
	StateChecking       State = "checking"
	StateUpToDate       State = "up_to_date"
	StateAvailable      State = "available"
	StateDownloading    State = "downloading"
	StateVerifying      State = "verifying"
	StateInstalling     State = "installing"
	StateRestarting     State = "restarting"
	StateManualRequired State = "manual_required"
	StateError          State = "error"
)

// StatusSnapshot is serialized to WebUI/CLI callers to report version check
// and download/install progress.
type StatusSnapshot struct {
	State           State        `json:"state"`
	CurrentVersion  string       `json:"current_version"`
	Platform        string       `json:"platform"`
	Arch            string       `json:"arch"`
	InstallKind     InstallKind  `json:"install_kind"`
	RepoURL         string       `json:"repo_url"`
	Source          string       `json:"source"`
	Result          *CheckResult `json:"result,omitempty"`
	BytesDownloaded int64        `json:"bytes_downloaded,omitempty"`
	BytesTotal      int64        `json:"bytes_total,omitempty"`
	Percent         int          `json:"percent,omitempty"`
	Message         string       `json:"message,omitempty"`
	Error           string       `json:"error,omitempty"`
	StagedPath      string       `json:"staged_path,omitempty"`
	ManualCommand   string       `json:"manual_command,omitempty"`
	UpdatedAt       string       `json:"updated_at,omitempty"`
}

// ApplyOutcome describes the platform-specific installation result.
type ApplyOutcome struct {
	RestartScheduled bool
	ManualRequired   bool
	ManualCommand    string
	StagedBinary     string
	Message          string
}

// ManagerOptions configures a Manager instance.
type ManagerOptions struct {
	CurrentVersion   string
	DataDir          string
	RepoURL          string
	GOOS             string
	GOARCH           string
	ExecutablePath   string
	InstallKind      InstallKind
	HTTPClient       *http.Client
	SkipBinaryVerify bool
	// OnBeforeRestart is invoked asynchronously after an in-place update
	// succeeds so the host shell or daemon can stop gracefully and restart.
	OnBeforeRestart func()
	// RestartDelay delays OnBeforeRestart so pending HTTP responses flush first.
	RestartDelay time.Duration
}

// Manager coordinates check, download, SHA-256 verification, and self-update
// operations safely across concurrent HTTP/CLI callers.
type Manager struct {
	opt     ManagerOptions
	checker *Checker

	mu     sync.RWMutex
	status StatusSnapshot
	busy   bool
}

const maxDownloadBytes = 512 * 1024 * 1024 // 512 MiB hard safety cap
const maxExtractBytes = 256 * 1024 * 1024  // 256 MiB per extracted file

// NewManager creates an updater Manager ready for check and apply requests.
func NewManager(opt ManagerOptions) *Manager {
	if strings.TrimSpace(opt.RepoURL) == "" {
		if env := strings.TrimSpace(os.Getenv(EnvReleaseRepoURL)); env != "" {
			opt.RepoURL = env
		} else {
			opt.RepoURL = DefaultRepoURL
		}
	}
	if strings.TrimSpace(opt.GOOS) == "" {
		opt.GOOS = runtime.GOOS
	}
	if strings.TrimSpace(opt.GOARCH) == "" {
		opt.GOARCH = runtime.GOARCH
	}
	if strings.TrimSpace(opt.CurrentVersion) == "" {
		opt.CurrentVersion = "dev"
	}
	if strings.TrimSpace(opt.ExecutablePath) == "" {
		if exe, err := os.Executable(); err == nil {
			if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
				opt.ExecutablePath = resolved
			} else {
				opt.ExecutablePath = exe
			}
		}
	}
	if opt.InstallKind == "" {
		opt.InstallKind = detectInstallKind(opt.ExecutablePath, opt.GOOS)
	}
	if opt.RestartDelay <= 0 {
		opt.RestartDelay = 700 * time.Millisecond
	}

	m := &Manager{
		opt:     opt,
		checker: NewChecker(opt.RepoURL, opt.HTTPClient),
		status: StatusSnapshot{
			State:          StateIdle,
			CurrentVersion: opt.CurrentVersion,
			Platform:       opt.GOOS,
			Arch:           opt.GOARCH,
			InstallKind:    opt.InstallKind,
			RepoURL:        strings.TrimRight(opt.RepoURL, "/"),
			Source:         "github_release_direct",
		},
	}
	return m
}

// Status returns a point-in-time copy of the updater state.
func (m *Manager) Status() StatusSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := m.status
	if m.status.Result != nil {
		r := *m.status.Result
		if r.Asset != nil {
			a := *r.Asset
			r.Asset = &a
		}
		cp.Result = &r
	}
	return cp
}

// Check queries GitHub Releases directly (without api.github.com) and updates
// the Manager's cached StatusSnapshot.
func (m *Manager) Check(ctx context.Context) (StatusSnapshot, error) {
	m.mu.Lock()
	if m.busy {
		snap := m.status
		m.mu.Unlock()
		return snap, nil
	}
	m.busy = true
	m.status.State = StateChecking
	m.status.Error = ""
	m.status.Message = ""
	m.status.ManualCommand = ""
	m.status.StagedPath = ""
	m.status.BytesDownloaded = 0
	m.status.BytesTotal = 0
	m.status.Percent = 0
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Unlock()

	res, err := m.checker.Check(ctx, m.opt.CurrentVersion, m.opt.GOOS, m.opt.GOARCH, m.opt.InstallKind)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.busy = false
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		m.status.State = StateError
		m.status.Error = err.Error()
		return m.copyStatusLocked(), err
	}
	resCopy := res
	m.status.Result = &resCopy
	if res.UpdateAvailable {
		m.status.State = StateAvailable
		m.status.Message = fmt.Sprintf("Update %s available (current %s)", res.LatestTag, m.opt.CurrentVersion)
	} else {
		m.status.State = StateUpToDate
		if res.AheadOfLatest {
			m.status.Message = fmt.Sprintf("Running %s (ahead of latest release %s)", m.opt.CurrentVersion, res.LatestTag)
		} else {
			m.status.Message = fmt.Sprintf("Already up to date (%s)", res.LatestTag)
		}
	}
	return m.copyStatusLocked(), nil
}

// StartApply launches a background check/download/verify/install workflow and
// immediately returns the in-progress snapshot so callers can poll Status().
func (m *Manager) StartApply() (StatusSnapshot, error) {
	m.mu.Lock()
	if m.busy {
		snap := m.copyStatusLocked()
		m.mu.Unlock()
		return snap, nil
	}
	m.busy = true
	m.status.State = StateChecking
	m.status.Error = ""
	m.status.Message = ""
	m.status.ManualCommand = ""
	m.status.StagedPath = ""
	m.status.BytesDownloaded = 0
	m.status.BytesTotal = 0
	m.status.Percent = 0
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	snap := m.copyStatusLocked()
	m.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		m.runApplyLockedBusy(ctx, false)
	}()
	return snap, nil
}

// ApplySync synchronously checks, downloads, verifies, and applies the latest
// release. Set force=true to re-apply even if currentVersion >= latestTag.
func (m *Manager) ApplySync(ctx context.Context, force bool) (StatusSnapshot, error) {
	m.mu.Lock()
	if m.busy {
		snap := m.copyStatusLocked()
		m.mu.Unlock()
		return snap, errors.New("an update operation is already in progress")
	}
	m.busy = true
	m.status.State = StateChecking
	m.status.Error = ""
	m.status.Message = ""
	m.status.ManualCommand = ""
	m.status.StagedPath = ""
	m.status.BytesDownloaded = 0
	m.status.BytesTotal = 0
	m.status.Percent = 0
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Unlock()

	err := m.runApplyLockedBusy(ctx, force)
	return m.Status(), err
}

func (m *Manager) runApplyLockedBusy(ctx context.Context, force bool) error {
	var finalErr error
	defer func() {
		m.mu.Lock()
		m.busy = false
		if finalErr != nil {
			m.status.State = StateError
			m.status.Error = finalErr.Error()
		}
		m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		m.mu.Unlock()
	}()

	res, err := m.checker.Check(ctx, m.opt.CurrentVersion, m.opt.GOOS, m.opt.GOARCH, m.opt.InstallKind)
	if err != nil {
		finalErr = err
		return err
	}
	m.mu.Lock()
	resCopy := res
	m.status.Result = &resCopy
	m.mu.Unlock()

	if !res.UpdateAvailable && !force {
		m.mu.Lock()
		m.status.State = StateUpToDate
		m.status.Message = fmt.Sprintf("Already up to date (%s)", res.LatestTag)
		m.mu.Unlock()
		return nil
	}
	if res.Asset == nil {
		finalErr = fmt.Errorf("release %s does not include a matching asset for %s/%s (%s)", res.LatestTag, m.opt.GOOS, m.opt.GOARCH, m.opt.InstallKind)
		return finalErr
	}

	stageBase := m.updatesRootDir()
	stageDir := filepath.Join(stageBase, sanitizeStageName(res.LatestTag))
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		finalErr = fmt.Errorf("prepare update directory: %w", err)
		return finalErr
	}

	m.mu.Lock()
	m.status.State = StateDownloading
	m.status.Message = fmt.Sprintf("Downloading %s…", res.Asset.Name)
	m.status.BytesDownloaded = 0
	m.status.BytesTotal = 0
	m.status.Percent = 0
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Unlock()

	downloadedPath, err := m.downloadAndVerify(ctx, *res.Asset, stageDir)
	if err != nil {
		finalErr = err
		return err
	}

	m.mu.Lock()
	m.status.State = StateInstalling
	m.status.Percent = 100
	m.status.Message = fmt.Sprintf("Installing %s…", res.LatestTag)
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Unlock()

	outcome, err := m.applyPlatform(ctx, res, downloadedPath, stageDir)
	if err != nil {
		finalErr = err
		return err
	}

	m.mu.Lock()
	m.status.StagedPath = outcome.StagedBinary
	m.status.ManualCommand = outcome.ManualCommand
	m.status.Message = outcome.Message
	if outcome.ManualRequired {
		m.status.State = StateManualRequired
	} else {
		m.status.State = StateRestarting
	}
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Unlock()

	if outcome.RestartScheduled && m.opt.OnBeforeRestart != nil {
		delay := m.opt.RestartDelay
		cb := m.opt.OnBeforeRestart
		go func() {
			time.Sleep(delay)
			cb()
		}()
	}
	return nil
}

func (m *Manager) downloadAndVerify(ctx context.Context, asset AssetInfo, stageDir string) (string, error) {
	base, err := m.checker.baseURL()
	if err != nil {
		return "", err
	}
	client := m.checker.safeRedirectClient(base, 0)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", m.checker.UserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", asset.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s returned HTTP %d", asset.Name, resp.StatusCode)
	}

	destPath := filepath.Join(stageDir, filepath.Base(asset.Name))
	partPath := destPath + ".part"
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("create temp download file: %w", err)
	}

	hasher := sha256.New()
	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	lastUpdate := time.Now()

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > maxDownloadBytes {
				_ = f.Close()
				_ = os.Remove(partPath)
				return "", fmt.Errorf("download exceeded safety limit (%d bytes)", maxDownloadBytes)
			}
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				_ = os.Remove(partPath)
				return "", fmt.Errorf("write download file: %w", wErr)
			}
			_, _ = hasher.Write(buf[:n])
			if time.Since(lastUpdate) >= 120*time.Millisecond || readErr == io.EOF {
				lastUpdate = time.Now()
				m.updateProgress(downloaded, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			_ = os.Remove(partPath)
			return "", fmt.Errorf("stream download %s: %w", asset.Name, readErr)
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(partPath)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}

	m.mu.Lock()
	m.status.State = StateVerifying
	m.status.BytesDownloaded = downloaded
	if total > 0 {
		m.status.BytesTotal = total
		m.status.Percent = 100
	}
	m.status.Message = fmt.Sprintf("Verifying SHA-256 of %s…", asset.Name)
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Unlock()

	actualSum := hex.EncodeToString(hasher.Sum(nil))
	if asset.ChecksumAvailable && asset.SHA256 != "" {
		wantSum := strings.ToLower(strings.TrimSpace(asset.SHA256))
		if subtle.ConstantTimeCompare([]byte(actualSum), []byte(wantSum)) != 1 {
			_ = os.Remove(partPath)
			return "", fmt.Errorf("SHA-256 mismatch for %s (expected %s, got %s)", asset.Name, wantSum, actualSum)
		}
	}

	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(partPath)
		return "", fmt.Errorf("finalize download file: %w", err)
	}
	return destPath, nil
}

func (m *Manager) updateProgress(downloaded, total int64) {
	pct := 0
	if total > 0 {
		pct = int((downloaded * 100) / total)
		if pct > 99 {
			pct = 99
		}
	}
	m.mu.Lock()
	m.status.BytesDownloaded = downloaded
	m.status.BytesTotal = total
	m.status.Percent = pct
	m.status.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	m.mu.Unlock()
}

func (m *Manager) updatesRootDir() string {
	if strings.TrimSpace(m.opt.DataDir) != "" {
		return filepath.Join(m.opt.DataDir, "updates")
	}
	return filepath.Join(os.TempDir(), "codebridge-updates")
}

func (m *Manager) resolveTargetExecutable() (string, error) {
	if strings.TrimSpace(m.opt.ExecutablePath) != "" {
		return m.opt.ExecutablePath, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate current executable: %w", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
		return resolved, nil
	}
	return exe, nil
}

func (m *Manager) copyStatusLocked() StatusSnapshot {
	cp := m.status
	if m.status.Result != nil {
		r := *m.status.Result
		if r.Asset != nil {
			a := *r.Asset
			r.Asset = &a
		}
		cp.Result = &r
	}
	return cp
}

func sanitizeStageName(tag string) string {
	var b strings.Builder
	for _, r := range tag {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if s == "" || s == "." || s == ".." {
		return "latest"
	}
	return s
}

// extractTarGzSelected safely extracts matching regular files by basename from
// archivePath into destDir, rejecting path traversal and symlinks.
func extractTarGzSelected(archivePath, destDir string, wanted map[string]bool) (map[string]string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	found := make(map[string]string)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := filepath.Clean(hdr.Name)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) || strings.Contains(clean, string(filepath.Separator)+".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("archive contains unsafe path %q", hdr.Name)
		}
		base := filepath.Base(clean)
		if !wanted[base] {
			continue
		}
		if hdr.Size > maxExtractBytes {
			return nil, fmt.Errorf("archive entry %q exceeds size limit", base)
		}
		dst := filepath.Join(destDir, base)
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
		if err != nil {
			return nil, err
		}
		written, copyErr := io.Copy(out, io.LimitReader(tr, maxExtractBytes+1))
		closeErr := out.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if written > maxExtractBytes {
			_ = os.Remove(dst)
			return nil, fmt.Errorf("archive entry %q exceeded extraction limit", base)
		}
		found[base] = dst
	}
	return found, nil
}

// extractZipSelected safely extracts matching files (case-insensitive basename
// lookup in wanted) from archivePath into destDir.
func extractZipSelected(archivePath, destDir string, wantedLower map[string]bool) (map[string]string, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	found := make(map[string]string)
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() || zf.Mode()&os.ModeSymlink != 0 {
			continue
		}
		clean := filepath.Clean(zf.Name)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) || strings.Contains(clean, string(filepath.Separator)+".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("zip contains unsafe path %q", zf.Name)
		}
		base := filepath.Base(clean)
		key := strings.ToLower(base)
		if !wantedLower[key] {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		dst := filepath.Join(destDir, base)
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		written, copyErr := io.Copy(out, io.LimitReader(rc, maxExtractBytes+1))
		closeErr := errors.Join(rc.Close(), out.Close())
		if copyErr != nil {
			return nil, copyErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if written > maxExtractBytes {
			_ = os.Remove(dst)
			return nil, fmt.Errorf("zip entry %q exceeded extraction limit", base)
		}
		found[key] = dst
	}
	return found, nil
}
