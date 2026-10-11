package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// These opt-in fixtures exercise the production engine and broker against real
// Chromium. Mutations are synchronous fixture controls, never timers; readiness
// waits on the page's load event rather than sleeping or polling assertions.
func newContenteditableRealServer(t *testing.T) *slice3RealServer {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shape := r.URL.Query().Get("shape")
		markup := `<div id="editor" aria-label="Editor" contenteditable="true">original text</div>`
		switch shape {
		case "empty-attribute":
			markup = `<div id="editor" aria-label="Editor" contenteditable>original text</div>`
		case "empty-editor":
			markup = `<div id="editor" aria-label="Editor" contenteditable="true"></div>`
		case "plaintext-only":
			markup = `<div id="editor" aria-label="Editor" contenteditable="plaintext-only">original text</div>`
		case "nested":
			markup = `<div id="editor" aria-label="Editor" contenteditable="true"><span>original <b>text</b></span></div>`
		case "inherited":
			markup = `<div id="host" aria-label="Host" contenteditable="true">` + strings.Repeat(`<span>x</span>`, engineMaxWalkCandidates+1) + `<div id="editor" role="textbox" aria-label="Editor">original text</div><span id="sibling" contenteditable="false">host sentinel</span></div>`
		case "role-only":
			markup = `<div id="editor" role="textbox" aria-label="Editor">original text</div>`
		case "native":
			markup = `<input id="editor" aria-label="Editor" type="text" value="original text">`
		case "password":
			markup = `<input id="editor" aria-label="Editor" type="password" value="password-original">`
		case "password-contenteditable":
			markup = `<input id="editor" aria-label="Editor" type="password" contenteditable="true" value="password-original">`
		}
		fmt.Fprintf(w, `<!doctype html><html><head><title>Contenteditable fixture</title>
<style>#editor {display:block; width:420px; min-height:40px; margin:16px; border:1px solid black} #host {min-height:100px; width:500px} #sentinel {display:block; margin:16px}</style></head><body>
<section id="wrap">%s</section><input id="sentinel" aria-label="Sentinel" value="sentinel-value"><p id="sentinel-text">sentinel text</p>
<script>
window.originalNode = document.getElementById('editor');
window.model = {input:0, change:0, trustedInput:0, value:null};
window.injected = false;
function editorValue(el) { return el ? (el.tagName === 'INPUT' ? el.value : el.textContent) : null; }
var eventHost = document.getElementById('host') || window.originalNode;
['input', 'change'].forEach(function(kind) {
  eventHost.addEventListener(kind, function(ev) {
    window.model[kind]++;
    if (kind === 'input' && ev.isTrusted) window.model.trustedInput++;
    window.model.value = editorValue(document.getElementById('editor'));
  });
});
window.fixtureMutation = function(mode) {
  var el = document.getElementById('editor');
  function mutate() {
    switch (mode.replace(/^focus-/, '')) {
    case 'false': el.contentEditable = 'false'; break;
    case 'clone': el.replaceWith(el.cloneNode(true)); break;
    case 'detach': el.remove(); break;
    case 'hidden': el.hidden = true; break;
    case 'parent-hidden': document.getElementById('wrap').hidden = true; break;
    case 'inert': document.getElementById('wrap').inert = true; break;
    case 'aria-disabled': document.getElementById('wrap').setAttribute('aria-disabled', 'true'); break;
    case 'aria-readonly': document.getElementById('wrap').setAttribute('aria-readonly', 'true'); break;
    case 'native-disabled': el.disabled = true; break;
    case 'native-readonly': el.readOnly = true; break;
    case 'role': el.setAttribute('role', 'button'); break;
    case 'name': el.setAttribute('aria-label', 'Renamed editor'); break;
    case 'redirect': document.getElementById('sentinel').focus(); break;
    case 'overlay':
      var overlay = document.createElement('div');
      overlay.style.cssText = 'position:fixed;inset:0;z-index:99999;background:white';
      document.body.appendChild(overlay); break;
    }
  }
  if (mode.indexOf('focus-') === 0) eventHost.addEventListener('focus', mutate, {once:true});
  else mutate();
};
window.fixtureOracle = function() {
  var live = document.getElementById('editor');
  var sibling = document.getElementById('sibling');
  return {original:editorValue(window.originalNode), live:editorValue(live), sentinel:document.getElementById('sentinel').value,
    sentinelText:document.getElementById('sentinel-text').textContent, sibling:sibling ? sibling.textContent : '',
    input:window.model.input, change:window.model.change, trustedInput:window.model.trustedInput, model:window.model.value,
    injected:window.injected, image:!!(live && live.querySelector('img'))};
};
</script></body></html>`, markup)
	}))
	t.Cleanup(server.Close)
	return &slice3RealServer{Server: server, grantedURL: server.URL}
}

func contenteditableFixtureReady(t *testing.T, ctx context.Context, b *cdpBrowser, session string) {
	t.Helper()
	raw, err := b.sendSession(ctx, session, "Runtime.evaluate", map[string]any{
		"expression":    `new Promise(function(resolve) { if (document.readyState === 'complete') resolve(!!window.fixtureOracle); else window.addEventListener('load', function() { resolve(!!window.fixtureOracle); }, {once:true}); })`,
		"returnByValue": true, "awaitPromise": true,
	})
	var result struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	if err != nil || json.Unmarshal(raw, &result) != nil || !result.Result.Value {
		t.Fatalf("fixture readiness: %s %v", raw, err)
	}
}

func contenteditableFixtureMutate(t *testing.T, ctx context.Context, b *cdpBrowser, session, mode string) {
	t.Helper()
	argument, err := json.Marshal(mode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Evaluate(ctx, session, "window.fixtureMutation("+string(argument)+")"); err != nil {
		t.Fatalf("mutate %s: %v", mode, err)
	}
}

type contenteditableOracle struct {
	Original     string  `json:"original"`
	Live         *string `json:"live"`
	Sentinel     string  `json:"sentinel"`
	SentinelText string  `json:"sentinelText"`
	Sibling      string  `json:"sibling"`
	Input        int     `json:"input"`
	Change       int     `json:"change"`
	TrustedInput int     `json:"trustedInput"`
	Model        *string `json:"model"`
	Injected     bool    `json:"injected"`
	Image        bool    `json:"image"`
}

func readContenteditableOracle(t *testing.T, ctx context.Context, b *cdpBrowser, session string) contenteditableOracle {
	t.Helper()
	value, err := b.Evaluate(ctx, session, "window.fixtureOracle()")
	var oracle contenteditableOracle
	if err != nil || json.Unmarshal([]byte(value), &oracle) != nil {
		t.Fatalf("fixture oracle: %s %v", value, err)
	}
	return oracle
}

func assertContenteditableNoWrite(t *testing.T, oracle contenteditableOracle, detached bool, original string) {
	t.Helper()
	if oracle.Original != original || oracle.Sentinel != "sentinel-value" || oracle.SentinelText != "sentinel text" || oracle.Input != 0 || oracle.Change != 0 || oracle.Model != nil || oracle.Injected || oracle.Image {
		t.Fatalf("refusal changed original/business/sentinel state: %+v", oracle)
	}
	if detached {
		if oracle.Live != nil {
			t.Fatalf("detached editor remains live: %+v", oracle)
		}
	} else if oracle.Live == nil || *oracle.Live != original {
		t.Fatalf("live/replacement editor changed: %+v", oracle)
	}
}

func contenteditableFixtureRef(t *testing.T, ctx context.Context, b *cdpBrowser, session string) (engineNodeRef, engineNodeState) {
	t.Helper()
	candidates, err := b.CollectFrame(ctx, session, engineMaxWalkCandidates)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	for _, candidate := range candidates {
		state, err := b.ProbeNode(ctx, session, candidate.Ref)
		if err != nil {
			t.Fatalf("probe collected node: %v", err)
		}
		if state.Name == "Editor" {
			ref := candidate.Ref
			ref.Name = state.Name
			return ref, state
		}
	}
	t.Fatal("editor candidate missing")
	return engineNodeRef{}, engineNodeState{}
}

func contenteditableBrokerEngine(t *testing.T, d *Daemon, bws string) (*cdpBrowser, string) {
	t.Helper()
	d.browser.mu.Lock()
	open := d.browser.engines[bws]
	d.browser.mu.Unlock()
	if open == nil {
		t.Fatal("browser engine missing")
	}
	engine, ok := open.engine.(*cdpBrowser)
	if !ok {
		t.Fatal("fixture requires production CDP engine")
	}
	return engine, open.session
}

func TestFixtureContenteditableBrokerPlainTextFill(t *testing.T) {
	server := newContenteditableRealServer(t)
	d, bws, page := slice3RealBroker(t, server, "ses_ce_fill", "/?shape=true")
	engine, session := contenteditableBrokerEngine(t, d, bws)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	literal := `<b>literal</b> "quote" & 'apostrophe' <img src=x onerror=window.injected=true>`
	for _, shape := range []string{"true", "empty-attribute", "empty-editor", "plaintext-only", "nested", "inherited", "native"} {
		t.Run(shape, func(t *testing.T) {
			if _, err := d.navigateBrowser(ctx, bws, "ses_ce_fill", server.grantedURL+"/?shape="+shape); err != nil {
				t.Fatalf("navigate: %v", err)
			}
			contenteditableFixtureReady(t, ctx, engine, session)
			observation, err := d.observeBrowser(ctx, bws, "ses_ce_fill", page, observationScope{Kind: "page"}, 0, 0)
			if err != nil {
				t.Fatalf("observe: %v", err)
			}
			target := slice3FindTarget(t, observation, "textbox", "Editor")
			if !target.Editable || !target.Enabled || !target.Visible || !containsEffect(target.AllowedActions, "fill") {
				t.Fatalf("genuine editing target cannot fill: %+v", target)
			}
			result, err := d.actBrowser(ctx, browserActInput{
				BrowserSessionID: bws, SessionID: "ses_ce_fill", PageID: page, ObservationID: observation.ObservationID,
				Actions: []browserAction{{Kind: "fill", Ref: target.Ref, Text: literal}},
			})
			if err != nil || len(result.Actions) != 1 || result.Actions[0].Status != "completed" || !containsEffect(result.Actions[0].Effects, "value_changed") {
				t.Fatalf("ordinary fill: %+v %v", result, err)
			}
			oracle := readContenteditableOracle(t, ctx, engine, session)
			if oracle.Live == nil || *oracle.Live != literal || oracle.Original != literal || oracle.Model == nil || *oracle.Model != literal || oracle.Input != 1 || oracle.Change != 1 || oracle.Injected || oracle.Image || oracle.Sentinel != "sentinel-value" || oracle.SentinelText != "sentinel text" {
				t.Fatalf("literal text / event-driven business state: %+v", oracle)
			}
			if shape != "native" && oracle.TrustedInput != 1 {
				t.Fatalf("native contenteditable editing did not drive app input: %+v", oracle)
			}
			if shape == "inherited" && oracle.Sibling != "host sentinel" {
				t.Fatalf("inherited textbox fill crossed its node boundary: %+v", oracle)
			}
			journal := readActionJournal(t, d, bws)
			assertJournalClosed(t, journal, 0)
			if len(journal) < 2 || journal[len(journal)-2].Phase != "started" || journal[len(journal)-1].Phase != "completed" {
				t.Fatalf("fill journal phases: %+v", journal)
			}
			// Replacement means clearing existing contents too; no append or
			// insertText('') no-op may leave the prior business value behind.
			fresh, err := d.observeBrowser(ctx, bws, "ses_ce_fill", page, observationScope{Kind: "page"}, 0, 0)
			if err != nil {
				t.Fatalf("observe before clear: %v", err)
			}
			clearTarget := slice3FindTarget(t, fresh, "textbox", "Editor")
			cleared, err := d.actBrowser(ctx, browserActInput{
				BrowserSessionID: bws, SessionID: "ses_ce_fill", PageID: page, ObservationID: fresh.ObservationID,
				Actions: []browserAction{{Kind: "fill", Ref: clearTarget.Ref, Text: ""}},
			})
			if err != nil || len(cleared.Actions) != 1 || cleared.Actions[0].Status != "completed" || !containsEffect(cleared.Actions[0].Effects, "value_changed") {
				t.Fatalf("clear ordinary fill: %+v %v", cleared, err)
			}
			oracle = readContenteditableOracle(t, ctx, engine, session)
			if oracle.Live == nil || *oracle.Live != "" || oracle.Model == nil || *oracle.Model != "" || oracle.Input != 2 || oracle.Change != 2 || oracle.Sentinel != "sentinel-value" || oracle.SentinelText != "sentinel text" {
				t.Fatalf("clear did not update exact app state: %+v", oracle)
			}
		})
	}
}

func TestFixtureContenteditableEngineRefusesWithoutWriting(t *testing.T) {
	server := newContenteditableRealServer(t)
	gate := EngineSiteGateFunc(func(site string) bool { return site == canonicalSiteOf(t, server.grantedURL) })
	engine, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	session, err := engine.NewPage(ctx)
	if err != nil {
		t.Fatalf("new page: %v", err)
	}
	for _, boundary := range []string{"observed", "after-hook", "focus"} {
		for _, mutation := range []string{"false", "clone", "detach", "hidden", "parent-hidden", "overlay", "inert", "aria-disabled", "aria-readonly", "role", "name", "native-disabled", "native-readonly", "redirect"} {
			if mutation == "redirect" && boundary != "focus" {
				continue
			}
			t.Run(boundary+"/"+mutation, func(t *testing.T) {
				shape := "true"
				if strings.HasPrefix(mutation, "native-") {
					shape = "native"
				}
				if _, err := engine.Navigate(ctx, session, server.grantedURL+"/?shape="+shape, nil); err != nil {
					t.Fatalf("navigate: %v", err)
				}
				contenteditableFixtureReady(t, ctx, engine, session)
				ref, state := contenteditableFixtureRef(t, ctx, engine, session)
				if !state.Editable || !state.Enabled || !state.Visible {
					t.Fatalf("initial editor state: %+v", state)
				}
				if boundary == "observed" {
					contenteditableFixtureMutate(t, ctx, engine, session, mutation)
					live, probeErr := engine.ProbeNode(ctx, session, ref)
					switch mutation {
					case "clone", "detach", "role", "name":
						if !errors.Is(probeErr, errEngineStaleNode) {
							t.Fatalf("probe accepted replaced/renamed identity: %+v %v", live, probeErr)
						}
					default:
						if probeErr != nil {
							t.Fatalf("live restricted node became stale: %v", probeErr)
						}
						switch mutation {
						case "false", "aria-readonly", "native-readonly":
							if live.Editable {
								t.Fatalf("probe advertises noneditable DOM as editable: %+v", live)
							}
						case "inert", "aria-disabled", "native-disabled":
							if live.Enabled || live.Editable {
								t.Fatalf("probe ignores inherited disabled/inert state: %+v", live)
							}
						case "hidden", "parent-hidden":
							if live.Visible {
								t.Fatalf("probe ignores hidden ancestor/target: %+v", live)
							}
						case "overlay":
							if live.HitOK {
								t.Fatalf("probe hit-tests through overlay: %+v", live)
							}
						}
					}
				} else if boundary == "focus" {
					contenteditableFixtureMutate(t, ctx, engine, session, "focus-"+mutation)
				}
				hooks := 0
				effects, err := engine.FillNode(ctx, session, session, ref, "must not appear", func() error {
					hooks++
					if boundary == "after-hook" {
						contenteditableFixtureMutate(t, ctx, engine, session, mutation)
					}
					return nil
				})
				want := errEngineIneligible
				if mutation == "clone" || mutation == "detach" || mutation == "role" || mutation == "name" {
					want = errEngineStaleNode
				}
				if !errors.Is(err, want) || effects != (engineEffects{}) {
					t.Fatalf("guard refusal: effects=%+v err=%v want=%v", effects, err, want)
				}
				wantHooks := 1
				if boundary == "observed" {
					wantHooks = 0
				}
				if hooks != wantHooks {
					t.Fatalf("beforeEffect count=%d want=%d", hooks, wantHooks)
				}
				assertContenteditableNoWrite(t, readContenteditableOracle(t, ctx, engine, session), mutation == "detach", "original text")
			})
		}
	}
}

func TestFixtureContenteditableCollectionAndEligibility(t *testing.T) {
	server := newContenteditableRealServer(t)
	gate := EngineSiteGateFunc(func(site string) bool { return site == canonicalSiteOf(t, server.grantedURL) })
	engine, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	session, err := engine.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, shape := range []string{"inherited", "role-only", "password-contenteditable"} {
		t.Run(shape, func(t *testing.T) {
			if _, err := engine.Navigate(ctx, session, server.grantedURL+"/?shape="+shape, nil); err != nil {
				t.Fatal(err)
			}
			contenteditableFixtureReady(t, ctx, engine, session)
			ref, state := contenteditableFixtureRef(t, ctx, engine, session)
			if shape == "inherited" {
				// Unnamed inherited spans preceding the editor must not exhaust
				// collection and erase the consumer's actual textbox candidate.
				if !state.Editable || state.Role != "textbox" {
					t.Fatalf("inherited editor candidate lost: %+v", state)
				}
				return
			}
			if state.Editable {
				t.Fatalf("ARIA role/password CE attribute implied editability: %+v", state)
			}
			hooks := 0
			_, err := engine.FillNode(ctx, session, session, ref, "must not appear", func() error { hooks++; return nil })
			want, original := errEngineIneligible, "original text"
			if shape == "password-contenteditable" {
				want, original = errEnginePasswordField, "password-original"
			}
			if !errors.Is(err, want) || hooks != 0 {
				t.Fatalf("ineligible fill: err=%v want=%v hooks=%d", err, want, hooks)
			}
			assertContenteditableNoWrite(t, readContenteditableOracle(t, ctx, engine, session), false, original)
		})
	}
}

func TestFixtureContenteditableBrokerObservedMutationRefusal(t *testing.T) {
	server := newContenteditableRealServer(t)
	d, bws, page := slice3RealBroker(t, server, "ses_ce_refuse", "/?shape=true")
	engine, session := contenteditableBrokerEngine(t, d, bws)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for _, mutation := range []string{"false", "clone", "detach", "hidden", "overlay", "inert", "aria-disabled", "aria-readonly", "role", "name"} {
		t.Run(mutation, func(t *testing.T) {
			if _, err := d.navigateBrowser(ctx, bws, "ses_ce_refuse", server.grantedURL+"/?shape=true"); err != nil {
				t.Fatal(err)
			}
			contenteditableFixtureReady(t, ctx, engine, session)
			observation, err := d.observeBrowser(ctx, bws, "ses_ce_refuse", page, observationScope{Kind: "page"}, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			target := slice3FindTarget(t, observation, "textbox", "Editor")
			before := len(readActionJournal(t, d, bws))
			contenteditableFixtureMutate(t, ctx, engine, session, mutation)
			result, err := d.actBrowser(ctx, browserActInput{
				BrowserSessionID: bws, SessionID: "ses_ce_refuse", PageID: page, ObservationID: observation.ObservationID,
				Actions: []browserAction{{Kind: "fill", Ref: target.Ref, Text: "must not appear"}},
			})
			if err == nil {
				if len(result.Actions) != 1 || result.Actions[0].Status != "refused" || result.Error == nil || result.Error.Dispatch != "none" {
					t.Fatalf("observed mutation not refused before dispatch: %+v", result)
				}
			} else if err.Reason != "stale_ref" && err.Reason != "invalid_params" {
				t.Fatalf("unexpected pre-admission refusal: %+v", err)
			}
			if after := len(readActionJournal(t, d, bws)); after != before {
				t.Fatalf("pre-effect refusal journaled started: before=%d after=%d", before, after)
			}
			assertContenteditableNoWrite(t, readContenteditableOracle(t, ctx, engine, session), mutation == "detach", "original text")
		})
	}
}

func TestFixtureContenteditablePasswordRouteUnchanged(t *testing.T) {
	for _, shape := range []string{"password", "password-contenteditable"} {
		t.Run(shape, func(t *testing.T) {
			server := newContenteditableRealServer(t)
			d, bws, page := slice3RealBroker(t, server, "ses_ce_password", "/?shape="+shape)
			engine, session := contenteditableBrokerEngine(t, d, bws)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			contenteditableFixtureReady(t, ctx, engine, session)
			observation, err := d.observeBrowser(ctx, bws, "ses_ce_password", page, observationScope{Kind: "page"}, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			target := slice3FindTarget(t, observation, "textbox", "Editor")
			if target.InputKind != "password" || target.Editable || containsEffect(target.AllowedActions, "fill") {
				t.Fatalf("password route eligibility changed: %+v", target)
			}
			before := len(readActionJournal(t, d, bws))
			if _, err := d.actBrowser(ctx, browserActInput{
				BrowserSessionID: bws, SessionID: "ses_ce_password", PageID: page, ObservationID: observation.ObservationID,
				Actions: []browserAction{{Kind: "fill", Ref: target.Ref, Text: "must not appear"}},
			}); err == nil || err.Reason != "auth_required" {
				t.Fatalf("password ordinary fill route: %v", err)
			}
			if entries := readActionJournal(t, d, bws); len(entries) != before {
				t.Fatalf("password refusal journaled execution: %+v", entries)
			}
			assertContenteditableNoWrite(t, readContenteditableOracle(t, ctx, engine, session), false, "password-original")
		})
	}
}

func TestFixtureContenteditablePressRefusesLostEligibilityAndFocus(t *testing.T) {
	server := newContenteditableRealServer(t)
	gate := EngineSiteGateFunc(func(site string) bool { return site == canonicalSiteOf(t, server.grantedURL) })
	engine, recorder, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	session, err := engine.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"false", "inert", "aria-readonly", "focus-false", "focus-detach", "focus-name", "focus-redirect"} {
		t.Run(mutation, func(t *testing.T) {
			if _, err := engine.Navigate(ctx, session, server.grantedURL+"/?shape=true", nil); err != nil {
				t.Fatal(err)
			}
			contenteditableFixtureReady(t, ctx, engine, session)
			ref, state := contenteditableFixtureRef(t, ctx, engine, session)
			if !state.Editable {
				t.Fatalf("initial editor not editable: %+v", state)
			}
			contenteditableFixtureMutate(t, ctx, engine, session, mutation)
			before := recorder.count("Input.dispatchKeyEvent")
			hooks := 0
			effects, err := engine.PressKeyNode(ctx, session, session, ref, "Enter", func() error { hooks++; return nil })
			want := errEngineIneligible
			if mutation == "focus-detach" || mutation == "focus-name" {
				want = errEngineStaleNode
			}
			if !errors.Is(err, want) || effects != (engineEffects{}) || hooks != 0 || recorder.count("Input.dispatchKeyEvent") != before {
				t.Fatalf("press sent despite stale/ineligible/focus target: effects=%+v err=%v hooks=%d", effects, err, hooks)
			}
			assertContenteditableNoWrite(t, readContenteditableOracle(t, ctx, engine, session), mutation == "focus-detach", "original text")
		})
	}
}

func TestFixtureContenteditableBatchKeepsSiblingRef(t *testing.T) {
	server := newContenteditableRealServer(t)
	d, bws, page := slice3RealBroker(t, server, "ses_ce_batch", "/?shape=true")
	engine, session := contenteditableBrokerEngine(t, d, bws)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	contenteditableFixtureReady(t, ctx, engine, session)
	obs := slice3ObserveOne(t, d, bws, "ses_ce_batch", page)
	editor := slice3FindTarget(t, obs, "textbox", "Editor")
	sibling := slice3FindTarget(t, obs, "textbox", "Sentinel")
	result, err := d.actBrowser(ctx, browserActInput{
		BrowserSessionID: bws, SessionID: "ses_ce_batch", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "fill", Ref: editor.Ref, Text: "batch editor"}, {Kind: "fill", Ref: sibling.Ref, Text: "batch sibling"}},
	})
	if err != nil || result.Error != nil || len(result.Actions) != 2 || result.Actions[0].Status != "completed" || result.Actions[1].Status != "completed" {
		t.Fatalf("isolated world invalidated sibling ref: %+v %v", result, err)
	}
	oracle := readContenteditableOracle(t, ctx, engine, session)
	if oracle.Live == nil || *oracle.Live != "batch editor" || oracle.Model == nil || *oracle.Model != "batch editor" || oracle.Sentinel != "batch sibling" || oracle.Input != 1 || oracle.Change != 1 {
		t.Fatalf("two-target business state: %+v", oracle)
	}
}
