package daemon

import (
	"sync"
	"time"
)

// Phase 1.6 Slice 1 — broker caller-output gate (design §3, §3.2).
//
// No page-derived content, targets, title, full URL or dialog text from an
// ungranted document reaches a caller. Even when Fetch interception passes,
// the output gate is mandatory: it re-checks principal/state/engine epoch and
// the committed security origin against the caller-admitted destination before
// any title/text is returned, and withholds all content otherwise.
//
// Slice 1 authorization model: a destination is "admitted" when the caller
// explicitly navigated to it via the broker (the existing browser_navigate
// surface) and it survived the in-engine site gate. The output gate then
// compares the page's committed origin to that admitted destination. A
// redirect/popup/document transition that lands on a different BrowserSite
// invalidates the continuation: content is withheld and the engine is closed
// when the mapping cannot be trusted.
//
// The full Policy store (BrowserSite grants, principal ceilings, revocation)
// is Slice 2. Slice 1 establishes the gate surface and the fail-closed
// withholding behavior the later Policy plugs into.

// browserOutputPage is the gate state for one broker page.
type browserOutputPage struct {
	mu sync.Mutex
	// admittedSite is the canonical BrowserSite the caller explicitly
	// navigated to, or "" while at internal about:blank (no identity). It is
	// set by an admitted browser_navigate and cleared on any transition that
	// invalidates the continuation.
	admittedSite string
	// admittedAt records when admittedSite was set, for ordering checks.
	admittedAt time.Time
	// committedSite is the canonical BrowserSite last observed committed on the
	// page (origin-derived), or "" if unknown/blank. It is updated from
	// post-navigation origin evidence and never from page-supplied text.
	committedSite string
	// withholding is true when page content must not escape: an ungranted
	// transition was observed, the origin could not be derived, or the
	// committed site disagrees with the admitted site. Once true it stays true
	// for the life of this page mapping; the engine is closed when the mapping
	// cannot be trusted.
	withholding bool
	// unsafeContinuation is true when a popup/redirect/origin change has
	// invalidated the safe continuation of the current caller operation.
	unsafeContinuation bool
}

func newBrowserOutputPage() *browserOutputPage { return &browserOutputPage{} }

// admitNavigation records the caller-admitted destination. The site must
// already be canonical (derived from the navigation URL). Internal blank
// (no http(s) site) is admitted as "".
func (p *browserOutputPage) admitNavigation(site string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.admittedSite = site
	p.admittedAt = time.Now()
	p.committedSite = ""
	p.withholding = false
	p.unsafeContinuation = false
}

// recordCommittedSite records origin-derived committed site evidence. If it
// disagrees with the admitted site, the gate flips to withholding and marks
// the continuation unsafe. An empty committed site (blank/opaque) clears the
// committed record and, when there is a non-empty admitted site, withholds.
func (p *browserOutputPage) recordCommittedSite(site string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.committedSite = site
	if p.admittedSite == "" {
		// Internal blank or no destination yet: only http(s) commits withhold.
		if site != "" {
			p.withholding = true
			p.unsafeContinuation = true
		}
		return
	}
	if site != p.admittedSite {
		p.withholding = true
		p.unsafeContinuation = true
	}
}

// markUnsafe flips the gate to withholding + unsafe continuation without
// claiming a committed site (used for popups, unknown targets, lost mappings).
func (p *browserOutputPage) markUnsafe() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.withholding = true
	p.unsafeContinuation = true
}

// allowOutput reports whether page content may be returned to the caller. It
// requires a known admitted site, a matching committed site, and no prior
// unsafe transition.
func (p *browserOutputPage) allowOutput() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.withholding || p.unsafeContinuation {
		return false
	}
	if p.admittedSite == "" {
		// about:blank admits no content surface; v1 returns no page content.
		return false
	}
	return p.committedSite == p.admittedSite
}

// withheldReason returns the stable caller-facing reason when allowOutput is
// false, distinguishing "the page went somewhere ungranted" from "no content
// surface here". It never echoes page text.
func (p *browserOutputPage) withheldReason() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.withholding || p.unsafeContinuation {
		return "navigation_blocked"
	}
	return "no_content_surface"
}
