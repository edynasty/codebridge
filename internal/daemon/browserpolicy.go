package daemon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Phase 1.6 Slice 2 — BrowserSite Policy v2 (design §2).
//
// A browser grant selector is canonical compact JSON with exactly these keys
// in this order:
//
//	{"v":1,"profile_id":"bpr_example","site":"https://example.com:443"}
//
// site is a canonical BrowserSite string, "*" (wildcard, ephemeral profiles
// only, never named), or null (start authority: allocate one engine on
// internal about:blank, not browsing any site). Selectors carry no paths and
// no mutable labels; profile ids and session/profile records are never
// authority by themselves — only a matching live grant is.
//
// Matching is exact-string against the candidate set built by the broker from
// the canonical selector codec below, so a malformed or legacy stored
// selector simply never matches: fail closed.

// browserSelectorV1 is the wire shape. Field order fixes the canonical JSON
// key order (encoding/json emits struct fields in declaration order).
type browserSelectorV1 struct {
	V         int     `json:"v"`
	ProfileID string  `json:"profile_id"`
	Site      *string `json:"site"`
}

// browserProfileIDPattern is the public profile id shape: bpr_ + 32 lowercase
// hex characters (random 128 bits, design §8).
var browserProfileIDPattern = regexp.MustCompile(`^bpr_[0-9a-f]{32}$`)

// validBrowserProfileID reports whether id is a well-formed bpr_ id.
func validBrowserProfileID(id string) bool {
	return browserProfileIDPattern.MatchString(id)
}

// encodeBrowserSelector renders the canonical compact JSON selector for
// (profileID, site). site "" encodes as null (start authority); site "*"
// encodes the ephemeral wildcard. The profile id must be a valid bpr_ id.
func encodeBrowserSelector(profileID, site string) (string, error) {
	if !validBrowserProfileID(profileID) {
		return "", fmt.Errorf("browser selector: invalid profile id %q", profileID)
	}
	if site != "" && site != "*" && !canonicalBrowserSiteShape(site) {
		return "", fmt.Errorf("browser selector: site %q is not a canonical BrowserSite", site)
	}
	sel := browserSelectorV1{V: 1, ProfileID: profileID}
	if site != "" {
		s := site
		sel.Site = &s
	}
	b, err := json.Marshal(sel)
	if err != nil {
		return "", fmt.Errorf("browser selector: encode: %w", err)
	}
	return string(b), nil
}

// decodeBrowserSelector parses a stored selector strictly: v must be 1, the
// profile id must be a valid bpr_ id, unknown fields are rejected, and the
// site must be null, "*" or a canonical BrowserSite. It returns the profile
// id and site ("" for null).
func decodeBrowserSelector(raw string) (profileID, site string, err error) {
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	var sel browserSelectorV1
	if err := dec.Decode(&sel); err != nil {
		return "", "", fmt.Errorf("browser selector: parse: %w", err)
	}
	if dec.More() {
		return "", "", fmt.Errorf("browser selector: trailing content")
	}
	if sel.V != 1 {
		return "", "", fmt.Errorf("browser selector: unsupported version %d", sel.V)
	}
	if !validBrowserProfileID(sel.ProfileID) {
		return "", "", fmt.Errorf("browser selector: invalid profile id %q", sel.ProfileID)
	}
	if sel.Site == nil {
		return sel.ProfileID, "", nil
	}
	switch {
	case *sel.Site == "*":
		return sel.ProfileID, "*", nil
	case canonicalBrowserSiteShape(*sel.Site):
		return sel.ProfileID, *sel.Site, nil
	default:
		return "", "", fmt.Errorf("browser selector: site %q is not a canonical BrowserSite", *sel.Site)
	}
}

// canonicalBrowserSiteShape validates that site has the canonical
// "scheme://host:port" serialization shape produced by
// canonicalBrowserSite. It is a shape check for selector hygiene, not a
// re-derivation: selectors are built only by encodeBrowserSelector from
// canonical sites.
func canonicalBrowserSiteShape(site string) bool {
	if !strings.Contains(site, "://") {
		return false
	}
	rest := site[strings.Index(site, "://")+3:]
	if rest == "" || strings.ContainsAny(rest, "/?#") || strings.Contains(rest, "@") {
		return false
	}
	scheme := site[:strings.Index(site, "://")]
	return scheme == "http" || scheme == "https"
}

// browserGrantCandidates returns the canonical selectors a request for
// (profileID, site) can match, in preference order. site "" is the start
// (null) authority. The wildcard selector participates ONLY for ephemeral
// profiles: a named profile never accepts a wildcard browsing grant (design
// §2), so the wildcard candidate is simply absent for named profiles and a
// stored wildcard grant for a named profile can never match — fail closed.
func browserGrantCandidates(profileID, site string, ephemeral bool) ([]string, error) {
	exact, err := encodeBrowserSelector(profileID, site)
	if err != nil {
		return nil, err
	}
	candidates := []string{exact}
	if ephemeral {
		wildcard, err := encodeBrowserSelector(profileID, "*")
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, wildcard)
	}
	return candidates, nil
}

// browserGrantAdmission is the outcome of one Policy v2 admission check.
type browserGrantAdmission struct {
	// granted is true when a live grant covers the request (or the explicit
	// dev wildcard policy covers an ephemeral profile).
	granted bool
	// consumed is the grant consumed by this admission (a once grant that
	// was revoked atomically with the admission; nil otherwise).
	consumed *GrantRecord
	// err is a hard refusal (invalid params or store failure).
	err *browserError
}

// admitBrowserGrant applies the Policy v2 gate for one operation (design §2):
//
//   - candidates are built from the canonical selector codec; a named
//     profile never generates or matches a wildcard candidate;
//   - under the ask policy the store atomically consumes the best matching
//     live grant (once scope is revoked in the same transaction as the
//     admission — one admitted API call, never one engine lifetime);
//   - under the allow policy the explicit local dev wildcard covers ONLY an
//     ephemeral profile: there is no allow bypass for named profiles;
//   - project scope requires a nonempty matching Project (the store filters
//     by the requesting session's project); session scope binds to the
//     requesting session; always is local-channel-only by the grants CHECK.
//
// The check never launches an engine and never creates durable state.
func (d *Daemon) admitBrowserGrant(sessionID, profileID, site string, ephemeral bool, consume bool) browserGrantAdmission {
	if lease := d.delegateForProfile(sessionID, profileID); lease != nil {
		if site != lease.scope.Site || !d.browserDelegateLive(lease) {
			return browserGrantAdmission{}
		}
		selector, err := encodeBrowserSelector(profileID, site)
		if err != nil {
			return browserGrantAdmission{}
		}
		grants := d.delegateGrants(sessionID, lease.run.ProjectID, verbBrowserBrowse, selector)
		if len(grants) == 0 {
			return browserGrantAdmission{}
		}
		return browserGrantAdmission{granted: true, consumed: &grants[0]}
	}
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return browserGrantAdmission{err: browserErr("unavailable", "browser_store_unwired", "the durable runtime store is not wired")}
	}
	candidates, err := browserGrantCandidates(profileID, site, ephemeral)
	if err != nil {
		return browserGrantAdmission{err: browserErr("invalid_state", "invalid_params", err.Error())}
	}
	projectID, err := store.SessionProject(sessionID)
	if err != nil {
		return browserGrantAdmission{err: browserErr("unavailable", "internal", err.Error())}
	}
	now := time.Now()
	if consume {
		grant, err := store.ConsumeBrowserGrant(verbBrowserBrowse, sessionID, projectID, candidates, now)
		if err != nil {
			return browserGrantAdmission{err: browserErr("unavailable", "internal", err.Error())}
		}
		if grant != nil {
			return browserGrantAdmission{granted: true, consumed: grant}
		}
	} else {
		grants, err := store.LiveBrowserGrants(verbBrowserBrowse, sessionID, projectID, candidates, now)
		if err != nil {
			return browserGrantAdmission{err: browserErr("unavailable", "internal", err.Error())}
		}
		if len(grants) > 0 {
			return browserGrantAdmission{granted: true}
		}
	}
	if d.trustedBrowserAllows(sessionID, profileID, site, ephemeral) {
		return browserGrantAdmission{granted: true}
	}
	// No live grant. The explicit local dev wildcard covers only an
	// explicitly ephemeral profile (design §11: no `-browser-policy allow`
	// bypass for named profiles).
	if d.cfg.BrowserPolicy == BrowserPolicyAllow && ephemeral {
		return browserGrantAdmission{granted: true}
	}
	return browserGrantAdmission{}
}

// browserGrantLive revalidates, non-consuming, that a live grant still covers
// (profileID, site) for the session. It is the check the engine site gate
// runs before every paused Document request (design §2: revalidate
// deny/revocation/expiry before every action and every paused Document
// request). A consumed once grant does not count: only the broker's
// in-memory reservation extends a once grant past its admission.
func (d *Daemon) browserGrantLive(sessionID, profileID, site string, ephemeral bool) bool {
	admission := d.admitBrowserGrant(sessionID, profileID, site, ephemeral, false)
	return admission.granted && admission.err == nil
}

// browserSelectorLabel renders the human-facing approval label for a
// selector: the canonical site (or a start/wildcard description). It never
// leaks a profile path.
func browserSelectorLabel(profileID, site string) string {
	switch site {
	case "":
		return fmt.Sprintf("start the browser on profile %s (about:blank, no site)", profileID)
	case "*":
		return fmt.Sprintf("browse ANY site on the ephemeral profile %s", profileID)
	default:
		return fmt.Sprintf("browse %s on profile %s (the grant covers every subdomain grouped under that host, on that scheme and port)", site, profileID)
	}
}
