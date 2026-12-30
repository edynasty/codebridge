// Package updater checks and applies CodeBridge updates directly from GitHub
// Releases without using the GitHub REST/GraphQL API (api.github.com).
package updater

import (
	"fmt"
	"strconv"
	"strings"
)

// SemVer represents a parsed semantic version with optional prerelease tag.
type SemVer struct {
	Major      int
	Minor      int
	Patch      int
	PreRelease string
	IsDev      bool
	Valid      bool
}

// NormalizeVersion strips surrounding whitespace and a leading "v" or "V".
func NormalizeVersion(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	return strings.TrimSpace(s)
}

// FormatTag ensures a non-empty version carries a leading "v" (e.g. "v0.5.3").
func FormatTag(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "v") || strings.HasPrefix(s, "V") {
		return "v" + s[1:]
	}
	return "v" + s
}

// ParseVersion parses versions such as "v0.5.3", "0.5.3-c212ea1",
// "0.1.0-phase0", "0.5.3-rc.1", or "dev".
func ParseVersion(raw string) SemVer {
	s := NormalizeVersion(raw)
	if s == "" || strings.EqualFold(s, "dev") {
		return SemVer{IsDev: true}
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = strings.TrimSpace(s[idx+1:])
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return SemVer{IsDev: true}
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major < 0 {
		return SemVer{IsDev: true}
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil || minor < 0 {
		return SemVer{IsDev: true}
	}
	patch := 0
	if len(parts) == 3 {
		p, err := strconv.Atoi(parts[2])
		if err != nil || p < 0 {
			return SemVer{IsDev: true}
		}
		patch = p
	}
	// Local deploy-local.sh / Makefile builds append a 7..40-char hex git SHA
	// (e.g. "0.5.3-c212ea1"). Treat a pure git commit hash suffix as metadata of
	// the same release version rather than a lower prerelease, so local builds
	// of v0.5.3 do not falsely flag v0.5.3 as an upgrade while still upgrading
	// when v0.5.4 ships. Named suffixes like "phase0", "alpha.1", "rc.1" remain
	// lower prereleases.
	if isGitCommitSuffix(pre) {
		pre = ""
	}
	return SemVer{
		Major:      major,
		Minor:      minor,
		Patch:      patch,
		PreRelease: pre,
		Valid:      true,
	}
}

func isGitCommitSuffix(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// CompareVersions returns -1 if current < latest, 0 if equal, +1 if current > latest.
// A "dev" / unparseable version is considered older than any valid release version.
func CompareVersions(current, latest string) int {
	a := ParseVersion(current)
	b := ParseVersion(latest)
	if !a.Valid && !b.Valid {
		return 0
	}
	if !a.Valid {
		return -1
	}
	if !b.Valid {
		return 1
	}
	if a.Major != b.Major {
		return cmpInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return cmpInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return cmpInt(a.Patch, b.Patch)
	}
	if a.PreRelease == b.PreRelease {
		return 0
	}
	if a.PreRelease == "" {
		return 1
	}
	if b.PreRelease == "" {
		return -1
	}
	return comparePreRelease(a.PreRelease, b.PreRelease)
}

// IsNewer reports whether latest is strictly newer than current.
func IsNewer(current, latest string) bool {
	return CompareVersions(current, latest) < 0
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func comparePreRelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) < n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		ai, aErr := strconv.Atoi(pa[i])
		bi, bErr := strconv.Atoi(pb[i])
		switch {
		case aErr == nil && bErr == nil:
			return cmpInt(ai, bi)
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		default:
			return strings.Compare(strings.ToLower(pa[i]), strings.ToLower(pb[i]))
		}
	}
	return cmpInt(len(pa), len(pb))
}

func (v SemVer) String() string {
	if !v.Valid {
		return "dev"
	}
	if v.PreRelease != "" {
		return fmt.Sprintf("%d.%d.%d-%s", v.Major, v.Minor, v.Patch, v.PreRelease)
	}
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}
