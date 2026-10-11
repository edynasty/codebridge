package daemon

import (
	"context"
	"testing"
)

// Exercise the public observation and broker admission boundary, not just the
// eligibility helper: every advertised action must actually reach the engine.
func TestCustomComboBrokerEligibility(t *testing.T) {
	cases := []struct {
		name        string
		node        fakeDOMNode
		click, fill bool
	}{
		{"button combo", fakeDOMNode{tag: "button", roleAttr: "combobox"}, true, false},
		{"editable combo", fakeDOMNode{tag: "input", typeAttr: "text", roleAttr: "combobox", editable: true}, true, true},
		{"custom option", fakeDOMNode{tag: "div", roleAttr: "option"}, true, false},
		{"native option", fakeDOMNode{tag: "option", roleAttr: "option"}, false, false},
		{"popup button", fakeDOMNode{tag: "button", roleAttr: "button"}, true, false},
		{"listbox container", fakeDOMNode{tag: "div", roleAttr: "listbox"}, false, false},
		{"role only textbox", fakeDOMNode{tag: "div", roleAttr: "textbox"}, false, false},
		{"disabled combo", fakeDOMNode{tag: "button", roleAttr: "combobox", behavior: "disabled"}, false, false},
		{"hidden combo", fakeDOMNode{tag: "button", roleAttr: "combobox", behavior: "hidden"}, false, false},
		{"hidden editable combo", fakeDOMNode{tag: "input", typeAttr: "text", roleAttr: "combobox", editable: true, behavior: "hidden"}, false, false},
		{"disabled editable combo", fakeDOMNode{tag: "input", typeAttr: "text", roleAttr: "combobox", editable: true, behavior: "disabled"}, false, false},
		{"cross origin combo", fakeDOMNode{tag: "button", roleAttr: "combobox", crossOrigin: true}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, kind := range []string{"click", "fill"} {
				fake := newFakeBrowserEngine()
				bws, page, session := slice3Session(t, fake, "ses_combo", "https://combo.example:443/")
				d := fakeLastDaemon(t)
				node := tc.node
				node.backendNodeID, node.name = 801, "Workspace"
				node.enabled, node.visible = node.behavior != "disabled", node.behavior != "hidden"
				node.behavior = ""
				fake.mu.Lock()
				fake.dom[session] = []*fakeDOMNode{&node}
				fake.mu.Unlock()
				obs := slice3ObserveOne(t, d, bws, "ses_combo", page)
				target := slice3FindTarget(t, obs, roleOf(&node), "Workspace")
				want := tc.click
				if kind == "fill" {
					want = tc.fill
				}
				advertised := false
				for _, action := range target.AllowedActions {
					advertised = advertised || action == kind
				}
				if advertised != want {
					t.Fatalf("advertised %s = %v, want %v: %+v", kind, advertised, want, target)
				}
				res, cerr := d.actBrowser(context.Background(), browserActInput{
					BrowserSessionID: bws, SessionID: "ses_combo", PageID: page, ObservationID: obs.ObservationID,
					Actions: []browserAction{{Kind: kind, Ref: target.Ref, Text: "fixture workspace"}},
				})
				if want {
					if cerr != nil || len(res.Actions) != 1 || res.Actions[0].Status != "completed" {
						t.Fatalf("admission: %+v, %v", res, cerr)
					}
				} else if cerr == nil {
					t.Fatalf("ineligible action admitted: %+v", res)
				}
				fake.mu.Lock()
				count := fake.dispatchCount
				fake.mu.Unlock()
				if (count == 1) != want || count > 1 {
					t.Fatalf("dispatch count = %d, eligible = %v", count, want)
				}
			}
		})
	}
}
