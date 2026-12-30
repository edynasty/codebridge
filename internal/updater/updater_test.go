package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		current string
		latest  string
		want    int
	}{
		{"0.5.2", "v0.5.3", -1},
		{"v0.5.3", "v0.5.3", 0},
		{"0.5.3", "v0.5.2", 1},
		{"0.5.3-c212ea1", "v0.5.3", 0},
		{"0.5.3-c212ea1", "v0.5.4", -1},
		{"0.5.3-rc.1", "v0.5.3", -1},
		{"0.1.0-phase0", "v0.5.2", -1},
		{"dev", "v0.5.2", -1},
		{"", "v0.5.2", -1},
		{"0.10.0", "v0.9.9", 1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.current, tc.latest); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.current, tc.latest, got, tc.want)
		}
	}
}

func makeTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestCheckerDirectReleaseWithoutGitHubAPI(t *testing.T) {
	linuxTar := makeTarGz(t, map[string][]byte{
		"codebridged_v0.6.0_linux_amd64/codebridged": []byte("binary-linux"),
	})
	winSetup := []byte("setup-exe-bytes")
	winPortable := makeZip(t, map[string][]byte{
		"codebridged_v0.6.0_windows_amd64/CodeBridge.exe":  []byte("win-gui"),
		"codebridged_v0.6.0_windows_amd64/codebridged.exe": []byte("win-daemon"),
	})

	sums := strings.Join([]string{
		fmt.Sprintf("%s  codebridged_v0.6.0_linux_amd64.tar.gz", sha256Hex(linuxTar)),
		fmt.Sprintf("%s  CodeBridge_v0.6.0_windows_amd64_setup.exe", sha256Hex(winSetup)),
		fmt.Sprintf("%s  codebridged_v0.6.0_windows_amd64.zip", sha256Hex(winPortable)),
	}, "\n") + "\n"

	atom := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>tag:github.com,2008:Repository/1/v0.6.0</id>
    <updated>2026-12-30T01:00:00Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/edynasty/codebridge/releases/tag/v0.6.0"/>
    <title>CodeBridge v0.6.0</title>
    <content type="html">&lt;p&gt;Added direct release updater.&lt;/p&gt;</content>
  </entry>
</feed>`

	var apiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "api.github.com") || strings.HasPrefix(r.URL.Path, "/repos/") {
			apiHits.Add(1)
			http.Error(w, "api forbidden", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/edynasty/codebridge/releases/latest":
			w.Header().Set("Location", "/edynasty/codebridge/releases/tag/v0.6.0")
			w.WriteHeader(http.StatusFound)
		case "/edynasty/codebridge/releases/download/v0.6.0/SHA256SUMS":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(sums))
		case "/edynasty/codebridge/releases.atom":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(atom))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	checker := NewChecker(srv.URL+"/edynasty/codebridge", srv.Client())

	res, err := checker.Check(t.Context(), "0.5.3", "linux", "amd64", InstallKindLinuxDaemon)
	if err != nil {
		t.Fatalf("Check linux: %v", err)
	}
	if apiHits.Load() != 0 {
		t.Fatalf("expected 0 GitHub API calls, got %d", apiHits.Load())
	}
	if res.LatestTag != "v0.6.0" || !res.UpdateAvailable || res.Source != "github_release_direct" {
		t.Fatalf("unexpected check result: %+v", res)
	}
	if res.Asset == nil || res.Asset.Name != "codebridged_v0.6.0_linux_amd64.tar.gz" || !res.Asset.ChecksumAvailable {
		t.Fatalf("unexpected linux asset: %+v", res.Asset)
	}
	if !strings.Contains(res.ReleaseNotes, "Added direct release updater.") {
		t.Fatalf("expected parsed atom notes, got %q", res.ReleaseNotes)
	}

	// Windows setup selects setup.exe; portable selects .zip.
	winSetupRes, err := checker.Check(t.Context(), "0.5.3", "windows", "amd64", InstallKindWindowsSetup)
	if err != nil {
		t.Fatalf("Check windows setup: %v", err)
	}
	if winSetupRes.Asset == nil || winSetupRes.Asset.Name != "CodeBridge_v0.6.0_windows_amd64_setup.exe" {
		t.Fatalf("expected windows setup asset, got %+v", winSetupRes.Asset)
	}
	winPortRes, err := checker.Check(t.Context(), "0.5.3", "windows", "amd64", InstallKindWindowsPortable)
	if err != nil {
		t.Fatalf("Check windows portable: %v", err)
	}
	if winPortRes.Asset == nil || winPortRes.Asset.Name != "codebridged_v0.6.0_windows_amd64.zip" {
		t.Fatalf("expected windows portable asset, got %+v", winPortRes.Asset)
	}
}

func TestManagerApplyUnixAtomicReplaceAndChecksumFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix atomic replacement test")
	}

	newScript := []byte("#!/bin/sh\necho v0.6.0\n")
	assetName := fmt.Sprintf("codebridged_v0.6.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	archiveBytes := makeTarGz(t, map[string][]byte{
		fmt.Sprintf("codebridged_v0.6.0_%s_%s/codebridged", runtime.GOOS, runtime.GOARCH):           newScript,
		fmt.Sprintf("codebridged_v0.6.0_%s_%s/install-linux-node.sh", runtime.GOOS, runtime.GOARCH): []byte("#!/bin/sh\n"),
	})
	goodHash := sha256Hex(archiveBytes)
	serveCorrupted := atomic.Bool{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/edynasty/codebridge/releases/latest":
			w.Header().Set("Location", "/edynasty/codebridge/releases/tag/v0.6.0")
			w.WriteHeader(http.StatusFound)
		case "/edynasty/codebridge/releases/download/v0.6.0/SHA256SUMS":
			fmt.Fprintf(w, "%s  %s\n", goodHash, assetName)
		case "/edynasty/codebridge/releases/download/v0.6.0/" + assetName:
			if serveCorrupted.Load() {
				_, _ = w.Write([]byte("corrupted-payload"))
				return
			}
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1) Checksum mismatch must fail closed without touching target executable.
	tmp := t.TempDir()
	exePath := filepath.Join(tmp, "codebridged")
	if err := os.WriteFile(exePath, []byte("#!/bin/sh\necho v0.5.2\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	serveCorrupted.Store(true)
	mgrFail := NewManager(ManagerOptions{
		CurrentVersion: "0.5.2",
		DataDir:        filepath.Join(tmp, "data"),
		RepoURL:        srv.URL + "/edynasty/codebridge",
		ExecutablePath: exePath,
		HTTPClient:     srv.Client(),
	})
	if _, err := mgrFail.ApplySync(t.Context(), false); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	stillOld, _ := os.ReadFile(exePath)
	if !strings.Contains(string(stillOld), "v0.5.2") {
		t.Fatalf("target binary was modified after checksum failure: %q", string(stillOld))
	}

	// 2) Valid checksum atomically replaces target binary and invokes restart hook.
	serveCorrupted.Store(false)
	restarted := make(chan struct{}, 1)
	mgrOK := NewManager(ManagerOptions{
		CurrentVersion: "0.5.2",
		DataDir:        filepath.Join(tmp, "data2"),
		RepoURL:        srv.URL + "/edynasty/codebridge",
		ExecutablePath: exePath,
		HTTPClient:     srv.Client(),
		RestartDelay:   20 * time.Millisecond,
		OnBeforeRestart: func() {
			restarted <- struct{}{}
		},
	})
	snap, err := mgrOK.ApplySync(t.Context(), false)
	if err != nil {
		t.Fatalf("ApplySync: %v", err)
	}
	if snap.State != StateRestarting {
		t.Fatalf("expected restarting state, got %+v", snap)
	}
	updatedBytes, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updatedBytes), "v0.6.0") {
		t.Fatalf("expected updated binary content, got %q", string(updatedBytes))
	}
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected OnBeforeRestart callback to fire")
	}
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	tmp := t.TempDir()
	badTar := makeTarGz(t, map[string][]byte{
		"../evil/codebridged": []byte("nope"),
	})
	tarPath := filepath.Join(tmp, "bad.tar.gz")
	if err := os.WriteFile(tarPath, badTar, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := extractTarGzSelected(tarPath, tmp, map[string]bool{"codebridged": true}); err == nil {
		t.Fatal("expected tar path traversal error")
	}

	badZip := makeZip(t, map[string][]byte{
		"../../CodeBridge.exe": []byte("nope"),
	})
	zipPath := filepath.Join(tmp, "bad.zip")
	if err := os.WriteFile(zipPath, badZip, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := extractZipSelected(zipPath, tmp, map[string]bool{"codebridge.exe": true}); err == nil {
		t.Fatal("expected zip path traversal error")
	}
}

func TestManagerReadOnlyTargetFallsBackToManualCommand(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("non-root unix permission test")
	}

	tmp := t.TempDir()
	roDir := filepath.Join(tmp, "ro-bin")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(roDir, "codebridged")
	if err := os.WriteFile(exePath, []byte("#!/bin/sh\necho v0.5.2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(roDir, 0o755) }()

	assetName := fmt.Sprintf("codebridged_v0.6.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	archiveBytes := makeTarGz(t, map[string][]byte{
		fmt.Sprintf("codebridged_v0.6.0_%s_%s/codebridged", runtime.GOOS, runtime.GOARCH):           []byte("#!/bin/sh\necho v0.6.0\n"),
		fmt.Sprintf("codebridged_v0.6.0_%s_%s/install-linux-node.sh", runtime.GOOS, runtime.GOARCH): []byte("#!/bin/sh\n"),
	})
	goodHash := sha256Hex(archiveBytes)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/edynasty/codebridge/releases/latest":
			w.Header().Set("Location", "/edynasty/codebridge/releases/tag/v0.6.0")
			w.WriteHeader(http.StatusFound)
		case "/edynasty/codebridge/releases/download/v0.6.0/SHA256SUMS":
			fmt.Fprintf(w, "%s  %s\n", goodHash, assetName)
		case "/edynasty/codebridge/releases/download/v0.6.0/" + assetName:
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(ManagerOptions{
		CurrentVersion: "0.5.2",
		DataDir:        filepath.Join(tmp, "data"),
		RepoURL:        srv.URL + "/edynasty/codebridge",
		ExecutablePath: exePath,
		HTTPClient:     srv.Client(),
	})
	snap, err := mgr.ApplySync(context.Background(), false)
	if err != nil {
		t.Fatalf("ApplySync read-only fallback returned error: %v", err)
	}
	if snap.State != StateManualRequired {
		t.Fatalf("expected manual_required state, got %+v", snap)
	}
	if !strings.Contains(snap.ManualCommand, "sudo ") || !strings.Contains(snap.ManualCommand, "--upgrade-only") {
		t.Fatalf("expected sudo upgrade command, got %q", snap.ManualCommand)
	}
}
