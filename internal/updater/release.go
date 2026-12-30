package updater

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DefaultRepoURL is the upstream GitHub repository URL. All release discovery
// and downloads use standard GitHub Release web/CDN URLs — NEVER api.github.com.
const DefaultRepoURL = "https://github.com/edynasty/codebridge"

// EnvReleaseRepoURL overrides DefaultRepoURL (useful for forks, mirrors, or tests).
const EnvReleaseRepoURL = "CODEBRIDGE_RELEASE_REPO_URL"

// InstallKind describes how the running binary was installed so the updater can
// choose the matching release asset.
type InstallKind string

const (
	InstallKindLinuxDaemon     InstallKind = "linux_daemon"
	InstallKindDarwinDaemon    InstallKind = "darwin_daemon"
	InstallKindWindowsSetup    InstallKind = "windows_setup"
	InstallKindWindowsPortable InstallKind = "windows_portable"
	InstallKindWindowsDaemon   InstallKind = "windows_daemon"
)

// AssetInfo identifies a concrete release artifact and its verified checksum.
type AssetInfo struct {
	Name              string `json:"name"`
	DownloadURL       string `json:"download_url"`
	SHA256            string `json:"sha256,omitempty"`
	ChecksumAvailable bool   `json:"checksum_available"`
}

// CheckResult is returned by Checker.Check after inspecting GitHub Releases
// without touching api.github.com.
type CheckResult struct {
	CurrentVersion  string      `json:"current_version"`
	LatestTag       string      `json:"latest_tag"`
	LatestVersion   string      `json:"latest_version"`
	UpdateAvailable bool        `json:"update_available"`
	AheadOfLatest   bool        `json:"ahead_of_latest,omitempty"`
	ReleaseURL      string      `json:"release_url"`
	PublishedAt     string      `json:"published_at,omitempty"`
	ReleaseTitle    string      `json:"release_title,omitempty"`
	ReleaseNotes    string      `json:"release_notes,omitempty"`
	InstallKind     InstallKind `json:"install_kind"`
	Source          string      `json:"source"`
	Asset           *AssetInfo  `json:"asset,omitempty"`
	CheckedAt       string      `json:"checked_at"`
}

// Checker queries GitHub Releases directly via HTTP redirect + SHA256SUMS +
// optional releases.atom (zero GitHub API calls).
type Checker struct {
	RepoURL    string
	HTTPClient *http.Client
	UserAgent  string
}

var (
	validTagPattern     = regexp.MustCompile(`^[vV]?\d+\.\d+\.\d+(?:[-.+][0-9A-Za-z._-]+)?$`)
	canonicalTagPattern = regexp.MustCompile(`/releases/tag/([^"'?#<\s]+)`)
	htmlTagStripPattern = regexp.MustCompile(`<[^>]+>`)
)

// NewChecker creates a direct-release Checker configured for repoURL (defaults
// to DefaultRepoURL).
func NewChecker(repoURL string, client *http.Client) *Checker {
	u := strings.TrimRight(strings.TrimSpace(repoURL), "/")
	if u == "" {
		u = DefaultRepoURL
	}
	return &Checker{
		RepoURL:    u,
		HTTPClient: client,
		UserAgent:  "CodeBridge-Updater/1.0",
	}
}

func (c *Checker) baseURL() (*url.URL, error) {
	raw := strings.TrimRight(strings.TrimSpace(c.RepoURL), "/")
	if raw == "" {
		raw = DefaultRepoURL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("invalid release repository URL %q", raw)
	}
	if parsed.Scheme != "https" && !isLoopbackHTTP(parsed) {
		return nil, fmt.Errorf("release repository URL must use https: %q", raw)
	}
	return parsed, nil
}

func isLoopbackHTTP(u *url.URL) bool {
	if u == nil || u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c *Checker) isAllowedURL(base, target *url.URL) bool {
	if target == nil || target.Host == "" {
		return false
	}
	if target.Scheme != "https" {
		if !(isLoopbackHTTP(base) && isLoopbackHTTP(target) && strings.EqualFold(base.Host, target.Host)) {
			return false
		}
	}
	host := strings.ToLower(target.Hostname())
	baseHost := strings.ToLower(base.Hostname())
	if host == baseHost {
		return true
	}
	if host == "github.com" || strings.HasSuffix(host, ".github.com") {
		return true
	}
	if host == "githubusercontent.com" || strings.HasSuffix(host, ".githubusercontent.com") {
		return true
	}
	return false
}

func (c *Checker) baseTransport() http.RoundTripper {
	if c.HTTPClient != nil && c.HTTPClient.Transport != nil {
		return c.HTTPClient.Transport
	}
	return http.DefaultTransport
}

func (c *Checker) noRedirectClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: c.baseTransport(),
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (c *Checker) safeRedirectClient(base *url.URL, timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: c.baseTransport(),
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if !c.isAllowedURL(base, req.URL) {
				return fmt.Errorf("blocked redirect to untrusted host %q", req.URL.Host)
			}
			return nil
		},
	}
}

// Check resolves the latest published GitHub Release tag without calling
// api.github.com, fetches SHA256SUMS to discover and authenticate platform
// assets, and compares versions against currentVersion.
func (c *Checker) Check(ctx context.Context, currentVersion, goos, goarch string, kind InstallKind) (CheckResult, error) {
	base, err := c.baseURL()
	if err != nil {
		return CheckResult{}, err
	}

	tag, err := c.resolveLatestTag(ctx, base)
	if err != nil {
		return CheckResult{}, err
	}

	sums, err := c.fetchSHA256Sums(ctx, base, tag)
	if err != nil {
		return CheckResult{}, err
	}

	asset := selectAsset(base.String(), tag, goos, goarch, kind, sums)
	if asset == nil && len(sums) == 0 {
		// Fallback for releases published without a SHA256SUMS file: probe the
		// primary expected asset URL via HEAD.
		if fallbackName := primaryAssetName(tag, goos, goarch, kind); fallbackName != "" {
			dlURL := fmt.Sprintf("%s/releases/download/%s/%s", base.String(), url.PathEscape(tag), url.PathEscape(fallbackName))
			if c.probeAssetExists(ctx, base, dlURL) {
				asset = &AssetInfo{
					Name:              fallbackName,
					DownloadURL:       dlURL,
					ChecksumAvailable: false,
				}
			}
		}
	}

	cmp := CompareVersions(currentVersion, tag)
	res := CheckResult{
		CurrentVersion:  strings.TrimSpace(currentVersion),
		LatestTag:       tag,
		LatestVersion:   NormalizeVersion(tag),
		UpdateAvailable: cmp < 0,
		AheadOfLatest:   cmp > 0,
		ReleaseURL:      fmt.Sprintf("%s/releases/tag/%s", base.String(), url.PathEscape(tag)),
		InstallKind:     kind,
		Source:          "github_release_direct",
		Asset:           asset,
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
	}

	// Best-effort Atom feed fetch for release title, date, and brief notes.
	if meta, ok := c.fetchAtomEntry(ctx, base, tag); ok {
		res.PublishedAt = meta.PublishedAt
		res.ReleaseTitle = meta.Title
		res.ReleaseNotes = meta.Notes
	}

	return res, nil
}

func (c *Checker) resolveLatestTag(ctx context.Context, base *url.URL) (string, error) {
	latestURL := base.String() + "/releases/latest"
	client := c.noRedirectClient(15 * time.Second)

	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequestWithContext(ctx, method, latestURL, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", c.UserAgent)
		resp, err := client.Do(req)
		if err != nil {
			return "", fmt.Errorf("check latest release: %w", err)
		}

		// Inspect 3xx Location header (GitHub redirects /releases/latest -> /releases/tag/vX.Y.Z).
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := strings.TrimSpace(resp.Header.Get("Location"))
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if tag, ok := extractTagFromLocation(base, loc); ok {
				return tag, nil
			}
			// Some proxies redirect once to canonical host before /releases/tag/<tag>;
			// follow safely via GET if Location stayed on allowed host.
			if loc != "" {
				if nextURL, parseErr := base.Parse(loc); parseErr == nil && c.isAllowedURL(base, nextURL) {
					if tag, followErr := c.resolveTagByFollowing(ctx, base, nextURL.String()); followErr == nil {
						return tag, nil
					}
				}
			}
			return "", fmt.Errorf("unexpected releases/latest redirect location %q", loc)
		}

		if resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented || resp.StatusCode == http.StatusForbidden {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if method == http.MethodHead {
				continue
			}
		}

		if resp.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			_ = resp.Body.Close()
			if tag, ok := extractTagFromPath(resp.Request.URL.Path); ok {
				return tag, nil
			}
			if m := canonicalTagPattern.FindSubmatch(body); len(m) == 2 {
				if decoded, decErr := url.PathUnescape(string(m[1])); decErr == nil && validTagPattern.MatchString(decoded) {
					return decoded, nil
				}
			}
			return "", errors.New("no published release tag found at releases/latest")
		}

		status := resp.StatusCode
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if status == http.StatusNotFound {
			return "", errors.New("no GitHub releases published yet (HTTP 404)")
		}
		return "", fmt.Errorf("check latest release returned HTTP %d", status)
	}
	return "", errors.New("unable to resolve latest release tag")
}

func (c *Checker) resolveTagByFollowing(ctx context.Context, base *url.URL, targetURL string) (string, error) {
	client := c.safeRedirectClient(base, 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if tag, ok := extractTagFromPath(resp.Request.URL.Path); ok {
		return tag, nil
	}
	return "", errors.New("followed URL did not resolve to a release tag")
}

func extractTagFromLocation(base *url.URL, loc string) (string, bool) {
	if loc == "" {
		return "", false
	}
	parsed, err := base.Parse(loc)
	if err != nil {
		return "", false
	}
	return extractTagFromPath(parsed.Path)
}

func extractTagFromPath(p string) (string, bool) {
	const marker = "/releases/tag/"
	idx := strings.Index(p, marker)
	if idx < 0 {
		return "", false
	}
	rest := p[idx+len(marker):]
	if slash := strings.IndexByte(rest, '/'); slash >= 0 {
		rest = rest[:slash]
	}
	decoded, err := url.PathUnescape(strings.TrimSpace(rest))
	if err != nil || !validTagPattern.MatchString(decoded) {
		return "", false
	}
	return decoded, true
}

// fetchSHA256Sums downloads <repo>/releases/download/<tag>/SHA256SUMS.
// Returns (nil, nil) if the release does not publish a SHA256SUMS file (404).
func (c *Checker) fetchSHA256Sums(ctx context.Context, base *url.URL, tag string) (map[string]string, error) {
	sumsURL := fmt.Sprintf("%s/releases/download/%s/SHA256SUMS", base.String(), url.PathEscape(tag))
	client := c.safeRedirectClient(base, 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sumsURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch SHA256SUMS: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch SHA256SUMS returned HTTP %d", resp.StatusCode)
	}
	return ParseSHA256Sums(io.LimitReader(resp.Body, 512*1024))
}

// ParseSHA256Sums parses GNU/BSD sha256sum output ("<64-hex>  <filename>" or
// "<64-hex> *<filename>") while rejecting path-traversal filenames.
func ParseSHA256Sums(r io.Reader) (map[string]string, error) {
	out := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		if len(sum) != 64 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		name = strings.TrimPrefix(name, "./")
		if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			continue
		}
		out[name] = sum
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func candidateAssetNames(tag, goos, goarch string, kind InstallKind) []string {
	switch goos {
	case "linux":
		return []string{
			fmt.Sprintf("codebridged_%s_linux_%s.tar.gz", tag, goarch),
		}
	case "darwin":
		return []string{
			fmt.Sprintf("codebridged_%s_darwin_%s.tar.gz", tag, goarch),
		}
	case "windows":
		setup := fmt.Sprintf("CodeBridge_%s_windows_%s_setup.exe", tag, goarch)
		portable := fmt.Sprintf("codebridged_%s_windows_%s.zip", tag, goarch)
		switch kind {
		case InstallKindWindowsSetup:
			return []string{setup, portable}
		case InstallKindWindowsDaemon:
			return []string{portable}
		default:
			return []string{portable, setup}
		}
	default:
		return nil
	}
}

func primaryAssetName(tag, goos, goarch string, kind InstallKind) string {
	cands := candidateAssetNames(tag, goos, goarch, kind)
	if len(cands) == 0 {
		return ""
	}
	return cands[0]
}

func selectAsset(repoURL, tag, goos, goarch string, kind InstallKind, sums map[string]string) *AssetInfo {
	if len(sums) == 0 {
		return nil
	}
	for _, name := range candidateAssetNames(tag, goos, goarch, kind) {
		if hash, ok := sums[name]; ok {
			return &AssetInfo{
				Name:              name,
				DownloadURL:       fmt.Sprintf("%s/releases/download/%s/%s", repoURL, url.PathEscape(tag), url.PathEscape(name)),
				SHA256:            hash,
				ChecksumAvailable: true,
			}
		}
	}
	return nil
}

func (c *Checker) probeAssetExists(ctx context.Context, base *url.URL, assetURL string) bool {
	client := c.safeRedirectClient(base, 10*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, assetURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID      string     `xml:"id"`
	Updated string     `xml:"updated"`
	Title   string     `xml:"title"`
	Links   []atomLink `xml:"link"`
	Content string     `xml:"content"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
}

type atomMeta struct {
	Title       string
	PublishedAt string
	Notes       string
}

func (c *Checker) fetchAtomEntry(ctx context.Context, base *url.URL, tag string) (atomMeta, bool) {
	atomCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	client := c.safeRedirectClient(base, 5*time.Second)
	req, err := http.NewRequestWithContext(atomCtx, http.MethodGet, base.String()+"/releases.atom", nil)
	if err != nil {
		return atomMeta{}, false
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return atomMeta{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return atomMeta{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return atomMeta{}, false
	}
	return parseAtomEntryForTag(raw, tag)
}

func parseAtomEntryForTag(raw []byte, tag string) (atomMeta, bool) {
	var feed atomFeed
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return atomMeta{}, false
	}
	wantSuffix := "/releases/tag/" + tag
	wantEscapedSuffix := "/releases/tag/" + url.PathEscape(tag)
	for _, e := range feed.Entries {
		matched := strings.HasSuffix(e.ID, "/"+tag)
		for _, l := range e.Links {
			if strings.HasSuffix(l.Href, wantSuffix) || strings.HasSuffix(l.Href, wantEscapedSuffix) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		notes := cleanHTMLText(e.Content)
		if len(notes) > 600 {
			notes = strings.TrimSpace(notes[:600]) + "…"
		}
		return atomMeta{
			Title:       strings.TrimSpace(e.Title),
			PublishedAt: strings.TrimSpace(e.Updated),
			Notes:       notes,
		}, true
	}
	return atomMeta{}, false
}

func cleanHTMLText(raw string) string {
	unescaped := html.UnescapeString(raw)
	noTags := htmlTagStripPattern.ReplaceAllString(unescaped, " ")
	lines := strings.Fields(noTags)
	return strings.TrimSpace(strings.Join(lines, " "))
}
