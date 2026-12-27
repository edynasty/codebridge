package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Phase 1.6 Slice 2 — qualified dedicated-browser identity enforcement
// (design §3.1, §8, §13.1; spike evidence 2026-10-06).
//
// The production browser identity is the dedicated CodeBridge-controlled,
// production-signed qualified Chromium strategy resolved by commit 81623a9:
// a pinned operator-controlled bundle signed with the production identity
// (Team HXAV5ALQQG), NEVER the user-installed auto-updating daily Chrome.
//
// Every engine launch, headless or headed, first verifies:
//
//  1. the binary's code-signing identity against the designated requirement
//     (codesign -R), fail closed on any mismatch or missing tool;
//  2. Browser.getVersion's product/protocol against the qualified build range
//     recorded for the profile, fail closed BEFORE any page exists;
//  3. the profile's recorded identity equals the current qualified identity:
//     every launch of a profile uses the same identity, key mode and
//     hardened baseline.
//
// An unqualified or changed build fails closed with
// unavailable/browser_unqualified; an auto-updating installation makes
// profiles unavailable until requalification, never silently running an
// unqualified build. The user's daily Chrome is never selected, read or
// mounted.

// qualifiedBrowserIdentity is the identity a browser bundle must present.
// It is recorded verbatim on each browser_profiles row at creation.
type qualifiedBrowserIdentity struct {
	V          int    `json:"v"`
	TeamID     string `json:"team_id"`
	Identifier string `json:"identifier"`
	Product    string `json:"product"`
	MinBuild   string `json:"min_build"`
	MaxBuild   string `json:"max_build"`
	Protocol   string `json:"protocol"`
	OSCrypt    string `json:"oscrypt_mode"`
}

// browserDesignatedRequirement renders the macOS designated requirement the
// dedicated bundle must satisfy: its identifier anchored to the production
// Team ID (spike B2 pattern).
func (q qualifiedBrowserIdentity) designatedRequirement() string {
	if strings.Contains(q.Identifier, `"`) {
		// A hostile identifier never becomes part of a shell-free argv
		// element; codesign receives it as one argument. Still refuse the
		// quote to keep the DR unambiguous.
		q.Identifier = strings.ReplaceAll(q.Identifier, `"`, ``)
	}
	return fmt.Sprintf("=identifier %q and anchor apple generic and certificate leaf[subject.OU] = %q",
		q.Identifier, q.TeamID)
}

// encode renders the identity as compact JSON for the profile row.
func (q qualifiedBrowserIdentity) encode() (string, error) {
	q.V = 1
	b, err := json.Marshal(q)
	if err != nil {
		return "", fmt.Errorf("browser identity: encode: %w", err)
	}
	return string(b), nil
}

// decodeQualifiedBrowserIdentity parses a profile's recorded identity.
// A malformed or missing recorded identity fails closed.
func decodeQualifiedBrowserIdentity(raw string) (qualifiedBrowserIdentity, error) {
	var q qualifiedBrowserIdentity
	if strings.TrimSpace(raw) == "" {
		return q, fmt.Errorf("browser identity: profile has no recorded identity")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil {
		return q, fmt.Errorf("browser identity: parse: %w", err)
	}
	if q.V != 1 {
		return q, fmt.Errorf("browser identity: unsupported version %d", q.V)
	}
	return q, nil
}

// browserVersion is the product/protocol pair Browser.getVersion reports.
type browserVersion struct {
	Product  string
	Protocol string
}

// parseBrowserProduct splits a Browser.getVersion product string such as
// "Chrome/154.0.8037.98" into its name and version.
func parseBrowserProduct(product string) (name, version string, err error) {
	parts := strings.SplitN(strings.TrimSpace(product), "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("browser version: malformed product %q", product)
	}
	return parts[0], parts[1], nil
}

// parseBuildVersion parses a dotted numeric build version into comparable
// parts (missing parts are zero).
func parseBuildVersion(v string) ([4]uint64, error) {
	var out [4]uint64
	fields := strings.Split(strings.TrimSpace(v), ".")
	if len(fields) == 0 || len(fields) > 4 {
		return out, fmt.Errorf("browser version: malformed build %q", v)
	}
	for i, f := range fields {
		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return out, fmt.Errorf("browser version: malformed build %q: %w", v, err)
		}
		out[i] = n
	}
	return out, nil
}

// compareBuildVersions returns -1/0/1 for a<b, a==b, a>b.
func compareBuildVersions(a, b string) (int, error) {
	av, err := parseBuildVersion(a)
	if err != nil {
		return 0, err
	}
	bv, err := parseBuildVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 4; i++ {
		switch {
		case av[i] < bv[i]:
			return -1, nil
		case av[i] > bv[i]:
			return 1, nil
		}
	}
	return 0, nil
}

// qualifies reports whether the running browser's reported product/protocol
// is inside the qualified build range. An exact product-name mismatch, a
// build outside [MinBuild, MaxBuild] or a protocol mismatch fails closed.
func (q qualifiedBrowserIdentity) qualifies(v browserVersion) error {
	name, build, err := parseBrowserProduct(v.Product)
	if err != nil {
		return err
	}
	if name != q.Product {
		return fmt.Errorf("browser version: product %q is not the qualified %q", name, q.Product)
	}
	if cmp, err := compareBuildVersions(build, q.MinBuild); err != nil {
		return err
	} else if cmp < 0 {
		return fmt.Errorf("browser version: build %s is below the qualified minimum %s", build, q.MinBuild)
	}
	if cmp, err := compareBuildVersions(build, q.MaxBuild); err != nil {
		return err
	} else if cmp > 0 {
		return fmt.Errorf("browser version: build %s is above the qualified maximum %s", build, q.MaxBuild)
	}
	if strings.TrimSpace(v.Protocol) != q.Protocol {
		return fmt.Errorf("browser version: protocol %q is not the qualified %q", v.Protocol, q.Protocol)
	}
	return nil
}

// sameIdentityAs reports whether the profile's recorded identity equals the
// current qualified identity: every launch of a profile uses the same
// identity and key mode (design §8).
func (q qualifiedBrowserIdentity) sameIdentityAs(recorded qualifiedBrowserIdentity) error {
	if q.TeamID != recorded.TeamID || q.Identifier != recorded.Identifier ||
		q.Product != recorded.Product || q.MinBuild != recorded.MinBuild ||
		q.MaxBuild != recorded.MaxBuild || q.Protocol != recorded.Protocol ||
		q.OSCrypt != recorded.OSCrypt {
		return fmt.Errorf("browser identity: profile identity changed (team %s/%s identifier %s/%s product %s/%s build %s..%s/%s..%s protocol %s/%s)",
			q.TeamID, recorded.TeamID, q.Identifier, recorded.Identifier, q.Product, recorded.Product,
			q.MinBuild, q.MaxBuild, recorded.MinBuild, recorded.MaxBuild, q.Protocol, recorded.Protocol)
	}
	return nil
}

// verifyBrowserCodeSigning verifies the binary's signing identity against
// the designated requirement. It fails closed: a missing codesign tool, a
// non-darwin host, a missing binary or any verification failure refuses the
// launch. No TCC permission is requested and no tccutil reset is ever run.
func verifyBrowserCodeSigning(binary string, q qualifiedBrowserIdentity) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("browser identity: code-signing verification requires macOS")
	}
	if strings.TrimSpace(binary) == "" {
		return fmt.Errorf("browser identity: no qualified browser binary configured")
	}
	if strings.TrimSpace(q.TeamID) == "" {
		return fmt.Errorf("browser identity: no qualified browser team ID configured (set %s or sign CodeBridge.app)", EnvBrowserTeamID)
	}
	// Both checks run against the .app bundle ROOT, not merely the main
	// executable: the 2026-10-06 spike (commit 81623a9) proved a partial
	// re-sign crashes at first use and required every nested code item
	// (framework, helpers, Libraries dylibs) to be signed coherently.
	root := browserBundleRoot(binary)
	deep := exec.Command("codesign", "--verify", "--deep", "--strict", "--verbose=1", root)
	if out, err := deep.CombinedOutput(); err != nil {
		return fmt.Errorf("browser identity: %s fails the deep strict bundle verification (nested code integrity): %s",
			root, boundCommandOutput(out))
	}
	dr := exec.Command("codesign", "--verify", "--strict", "-R", q.designatedRequirement(), root)
	if out, err := dr.CombinedOutput(); err != nil {
		return fmt.Errorf("browser identity: %s does not satisfy the designated requirement: %s",
			root, boundCommandOutput(out))
	}
	return nil
}

// boundCommandOutput trims a codesign diagnostic to a bounded printable
// excerpt; it never carries page content (there is none at this stage).
func boundCommandOutput(out []byte) string {
	detail := strings.TrimSpace(string(out))
	if len(detail) > 200 {
		detail = detail[:200]
	}
	return detail
}

// browserBundleRoot resolves the .app bundle root a bundled executable
// belongs to (e.g. .../Chromium.app/Contents/MacOS/Chromium ->
// .../Chromium.app), walking up at most five levels. A bare executable with
// no .app ancestor is verified as itself. The result is always used as the
// codesign target so --deep covers the whole bundle's nested code.
func browserBundleRoot(binary string) string {
	dir := filepath.Dir(binary)
	for i := 0; i < 5; i++ {
		if strings.HasSuffix(filepath.Base(dir), ".app") {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return binary
}

// qualifyBrowserLaunch runs the full per-launch qualification sequence for a
// profile: the signing DR of the binary, the running version from
// Browser.getVersion, and the profile's recorded identity. It fails closed
// BEFORE any page exists (design §3.1). The engine must already be launched
// (version is read over the pipe) but must not yet have any page.
func (d *Daemon) qualifyBrowserLaunch(ctx context.Context, binary string, engine browserEngine, recordedIdentity string) error {
	q := d.qualifiedBrowserIdentity()
	if d.verifyBrowserSigningForTests != nil {
		if err := d.verifyBrowserSigningForTests(binary, q); err != nil {
			return err
		}
	} else if err := verifyBrowserCodeSigning(binary, q); err != nil {
		return err
	}
	product, protocol, err := engine.Version(ctx)
	if err != nil {
		return fmt.Errorf("browser identity: Browser.getVersion failed: %w", err)
	}
	if err := q.qualifies(browserVersion{Product: product, Protocol: protocol}); err != nil {
		return err
	}
	if strings.TrimSpace(recordedIdentity) != "" {
		recorded, err := decodeQualifiedBrowserIdentity(recordedIdentity)
		if err != nil {
			return err
		}
		if err := q.sameIdentityAs(recorded); err != nil {
			return err
		}
	}
	return nil
}

// qualifiedBrowserIdentity projects the daemon configuration onto the
// identity struct used for signing verification, version qualification and
// profile recording.
func (d *Daemon) qualifiedBrowserIdentity() qualifiedBrowserIdentity {
	teamID := strings.TrimSpace(d.cfg.BrowserTeamID)
	if teamID == "" {
		teamID = strings.TrimSpace(d.cfg.AppTeamID)
	}
	return qualifiedBrowserIdentity{
		TeamID:     teamID,
		Identifier: d.cfg.BrowserIdentifier,
		Product:    d.cfg.BrowserProduct,
		MinBuild:   d.cfg.BrowserMinBuild,
		MaxBuild:   d.cfg.BrowserMaxBuild,
		Protocol:   d.cfg.BrowserProtocol,
		OSCrypt:    d.cfg.BrowserOSCryptMode,
	}
}
