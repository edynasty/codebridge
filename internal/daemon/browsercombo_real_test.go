package daemon

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const customComboFixtureHTML = `<!doctype html><title>Custom workspace popup</title>
<button id="trigger" role="combobox" aria-label="Workspace" aria-haspopup="listbox" aria-expanded="false" onclick="openMenu()">Workspace</button>
<button id="popupButton" aria-haspopup="listbox" onclick="openMenu()">Popup button</button>
<input id="editable" role="combobox" aria-label="Search workspace" onclick="openMenu()" oninput="window.query=this.value">
<div id="portal"></div><p id="selection">No workspace selected</p>
<button id="dependent" disabled onclick="window.saved++">Save association</button>
<button id="decoy" onclick="window.decoys++">Unrelated workspace</button>
<script>
window.opened=0;window.chosen=0;window.saved=0;window.decoys=0;window.query='';
function openMenu(){window.opened++;trigger.setAttribute('aria-expanded','true');portal.innerHTML='<div id="popup" role="listbox" aria-label="Workspaces"><div id="option" role="option" tabindex="0" aria-selected="false" onclick="chooseWorkspace()">Fixture workspace</div><div role="option" tabindex="0" onclick="window.decoys++">Other workspace</div></div>'}
function chooseWorkspace(){window.chosen++;selection.textContent='fixture-workspace';dependent.disabled=false;trigger.setAttribute('aria-expanded','false');portal.innerHTML=''}
</script>`

func newCustomComboServer(t *testing.T) *slice3RealServer {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, customComboFixtureHTML)
	}))
	t.Cleanup(server.Close)
	return &slice3RealServer{Server: server, grantedURL: server.URL}
}

// Evaluate is confined to fixture setup and business-oracle reads. Consumer
// actions below use only broker refs, grants, Policy, origin guards and lanes.
func customComboFixtureEval(t *testing.T, d *Daemon, bws, script string) string {
	t.Helper()
	d.browser.mu.Lock()
	open := d.browser.engines[bws]
	d.browser.mu.Unlock()
	value, err := open.engine.Evaluate(context.Background(), open.session, script)
	if err != nil {
		t.Fatalf("fixture setup/oracle: %v", err)
	}
	return value
}

func customComboAct(t *testing.T, d *Daemon, bws, page string, obs *observationOutput, action browserAction) browserResultOutput {
	t.Helper()
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_combo_real", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{action},
	})
	if cerr != nil || len(res.Actions) != 1 || res.Actions[0].Status != "completed" {
		t.Fatalf("typed combo action: %+v, %v", res, cerr)
	}
	return res
}

func TestFixtureCustomComboFreshPopupFlow(t *testing.T) {
	for _, trigger := range []struct{ role, name string }{
		{"combobox", "Workspace"},
		{"button", "Popup button"},
		{"combobox", "Search workspace"},
	} {
		t.Run(trigger.name, func(t *testing.T) {
			fs := newCustomComboServer(t)
			d, bws, page := slice3RealBroker(t, fs, "ses_combo_real", "/")
			obs := slice3ObserveOne(t, d, bws, "ses_combo_real", page)
			target := slice3FindTarget(t, obs, trigger.role, trigger.name)
			if trigger.name == "Search workspace" {
				customComboAct(t, d, bws, page, obs, browserAction{Kind: "fill", Ref: target.Ref, Text: "fixture"})
				if got := customComboFixtureEval(t, d, bws, "window.query === 'fixture'"); got != "true" {
					t.Fatalf("editable combo did not deliver input: %s", got)
				}
				obs = slice3ObserveOne(t, d, bws, "ses_combo_real", page)
				target = slice3FindTarget(t, obs, trigger.role, trigger.name)
			}
			customComboAct(t, d, bws, page, obs, browserAction{Kind: "click", Ref: target.Ref})
			// Explicit fresh observation after the popup, not a label rematch
			// against the pre-popup observation or a guessed option index.
			popupObs := slice3ObserveOne(t, d, bws, "ses_combo_real", page)
			option := slice3FindTarget(t, popupObs, "option", "Fixture workspace")
			customComboAct(t, d, bws, page, popupObs, browserAction{Kind: "click", Ref: option.Ref})
			dependentObs := slice3ObserveOne(t, d, bws, "ses_combo_real", page)
			dependent := slice3FindTarget(t, dependentObs, "button", "Save association")
			customComboAct(t, d, bws, page, dependentObs, browserAction{Kind: "click", Ref: dependent.Ref})
			if got := customComboFixtureEval(t, d, bws, "window.opened===1 && window.chosen===1 && window.saved===1 && window.decoys===0 && selection.textContent==='fixture-workspace'"); got != "true" {
				t.Fatalf("dependent business state: %s", got)
			}
		})
	}
}

func TestFixtureCustomComboStaleAndIneligibleNeverDispatch(t *testing.T) {
	cases := []struct {
		name     string
		popup    bool
		mutation string
	}{
		{"replaced trigger", false, "var fresh=trigger.cloneNode(true);fresh.onclick=function(){window.decoys++};trigger.replaceWith(fresh)"},
		{"hidden trigger", false, "trigger.hidden=true"},
		{"inert trigger", false, "var holder=document.createElement('div');trigger.before(holder);holder.append(trigger);holder.inert=true"},
		{"aria disabled trigger", false, "var holder=document.createElement('div');trigger.before(holder);holder.append(trigger);holder.setAttribute('aria-disabled','true')"},
		{"native disabled trigger", false, "trigger.disabled=true"},
		{"same label replaced option", true, "var fresh=option.cloneNode(true);fresh.onclick=function(){window.decoys++};option.replaceWith(fresh)"},
		{"changed popup list", true, "portal.innerHTML='<div role=\"listbox\" aria-label=\"Workspaces\"><div role=\"option\" tabindex=\"0\" onclick=\"window.decoys++\">Fixture workspace</div></div>'"},
		{"closed popup", true, "popup.hidden=true;trigger.setAttribute('aria-expanded','false')"},
		{"removed option", true, "option.remove()"},
		{"aria disabled option", true, "popup.setAttribute('aria-disabled','true')"},
		{"inert popup", true, "popup.inert=true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := newCustomComboServer(t)
			d, bws, page := slice3RealBroker(t, fs, "ses_combo_real", "/")
			obs := slice3ObserveOne(t, d, bws, "ses_combo_real", page)
			target := slice3FindTarget(t, obs, "combobox", "Workspace")
			if tc.popup {
				customComboAct(t, d, bws, page, obs, browserAction{Kind: "click", Ref: target.Ref})
				obs = slice3ObserveOne(t, d, bws, "ses_combo_real", page)
				target = slice3FindTarget(t, obs, "option", "Fixture workspace")
			}
			customComboFixtureEval(t, d, bws, tc.mutation)
			res, cerr := d.actBrowser(context.Background(), browserActInput{
				BrowserSessionID: bws, SessionID: "ses_combo_real", PageID: page, ObservationID: obs.ObservationID,
				Actions: []browserAction{{Kind: "click", Ref: target.Ref}},
			})
			if cerr != nil || res.Error == nil || res.Error.Dispatch != "none" || len(res.Actions) != 1 || res.Actions[0].Status != "refused" {
				t.Fatalf("expected pre-effect refusal: %+v, %v", res, cerr)
			}
			wantOpened := 0
			if tc.popup {
				wantOpened = 1
			}
			oracle := fmt.Sprintf("window.opened===%d && window.chosen===0 && window.saved===0 && window.decoys===0 && dependent.disabled && selection.textContent==='No workspace selected'", wantOpened)
			if got := customComboFixtureEval(t, d, bws, oracle); got != "true" {
				t.Fatalf("sentinel/decoy/business effect after refusal: %s", got)
			}
			if tc.name == "hidden trigger" || tc.name == "inert trigger" || tc.name == "aria disabled trigger" || tc.name == "native disabled trigger" || tc.name == "closed popup" || tc.name == "aria disabled option" || tc.name == "inert popup" {
				fresh := slice3ObserveOne(t, d, bws, "ses_combo_real", page)
				for _, observed := range fresh.Targets {
					if observed.Role != target.Role || observed.Name != target.Name {
						continue
					}
					for _, action := range observed.AllowedActions {
						if action == "click" {
							t.Fatalf("fresh ineligible target advertises click: %+v", observed)
						}
					}
				}
			}
		})
	}
}
