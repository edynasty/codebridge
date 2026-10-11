package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFixtureP21EditableOutputBoundary(t *testing.T) {
	const html = `<!doctype html><title>Editable boundary fixture</title>
 <h1>Boundary heading</h1><label>Visible field label <textarea aria-label="Notes">NATIVE-TEXTAREA-PRIVATE</textarea></label>
 <input aria-label="Account" value="NATIVE-INPUT-PRIVATE"><input type="password" aria-label="Password" value="PASSWORD-PRIVATE">
 <textarea readonly aria-label="Readonly notes">READONLY-PRIVATE</textarea>
 <div id="editor" contenteditable="true" role="textbox" aria-label="Message">EDITOR-PRIVATE<span>NESTED-PRIVATE</span><span contenteditable="false">HOST-FRAGMENT-PRIVATE</span></div>
 <div contenteditable=""><div><span>INHERITED-PRIVATE</span></div></div>
 <div contenteditable="true"><select aria-label="Editor embedded select"><option>OPTION-PRIVATE</option></select></div>
 <div contenteditable="plaintext-only">PLAINTEXT-PRIVATE</div>
 <div role="textbox" aria-readonly="true">ARIA-TEXTBOX-PRIVATE</div>
 <button aria-labelledby="editor">Dangerous DOM label</button>
 <div id="shadow"></div><div id="shadowHost" contenteditable="true"></div>
 <div id="result">Ready for message</div><p>PUBLIC-ECHO</p><input aria-label="Public echo input" value="PUBLIC-ECHO">
 <button aria-label="Send message" onclick="if(editor.textContent==='FILLED-PRIVATE'){window.accepted=true;result.textContent='Message sent'}">Send message</button>
 <script>
 window.accepted=false;window.inputs=0;editor.addEventListener('input',()=>window.inputs++);
 shadow.attachShadow({mode:'open'}).innerHTML='<span>Shadow business result</span><div contenteditable="true"><span>SHADOW-PRIVATE</span></div>';
 shadowHost.attachShadow({mode:'open'}).innerHTML='<span>SHADOW-INHERITED-PRIVATE</span>';
 </script>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, html) }))
	defer server.Close()
	d, bws, page := slice3RealBroker(t, &slice3RealServer{Server: server, grantedURL: server.URL}, "ses_output_real", "/")
	mserver := mcp.NewServer(&mcp.Implementation{Name: "output-boundary", Version: "test"}, nil)
	d.registerBrowserTools(mserver, CallerLocalMCP)
	transport := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mserver }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer transport.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "output-consumer", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: transport.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call := func(tool string, args map[string]any) json.RawMessage {
		args["session_id"] = "ses_output_real"
		args["browser_session_id"] = bws
		if tool != "browser_navigate" {
			args["page_id"] = page
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		if result.IsError {
			failure, _ := json.Marshal(result)
			t.Fatalf("%s: %s", tool, failure)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"OPTION-PRIVATE", "NATIVE-TEXTAREA-PRIVATE", "NATIVE-INPUT-PRIVATE", "PASSWORD-PRIVATE", "READONLY-PRIVATE", "EDITOR-PRIVATE", "NESTED-PRIVATE", "HOST-FRAGMENT-PRIVATE", "INHERITED-PRIVATE", "PLAINTEXT-PRIVATE", "ARIA-TEXTBOX-PRIVATE", "SHADOW-PRIVATE", "SHADOW-INHERITED-PRIVATE", "FILLED-PRIVATE", "REPLACEMENT-PRIVATE", "POISONED-PRIVATE"} {
			if strings.Contains(string(wire), secret) {
				t.Fatalf("%s exposed prohibited source %q", tool, secret)
			}
		}
		return raw
	}
	observe := func() *observationOutput {
		raw := call("browser_observe", map[string]any{})
		var out observationOutput
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return &out
	}
	assertText := func(obs *observationOutput, confirmation bool) {
		t.Helper()
		if obs == nil {
			t.Fatal("missing observation")
		}
		for _, text := range []string{"Boundary heading", "Visible field label", "PUBLIC-ECHO", "Shadow business result"} {
			if !strings.Contains(obs.TextExcerpt, text) {
				t.Fatalf("missing business text %q: %q", text, obs.TextExcerpt)
			}
		}
		if confirmation && !strings.Contains(obs.TextExcerpt, "Message sent") {
			t.Fatalf("missing confirmation: %q", obs.TextExcerpt)
		}
		if len(obs.TextExcerpt) > browserExcerptLimit {
			t.Fatalf("unbounded excerpt: %d", len(obs.TextExcerpt))
		}
	}
	var nav browserResultOutput
	json.Unmarshal(call("browser_navigate", map[string]any{"url": server.URL}), &nav)
	assertText(nav.Observation, false)
	obs := observe()
	assertText(obs, false)
	target := slice3FindTarget(t, obs, "textbox", "Message")
	if !target.Editable {
		t.Fatal("editor lost fill eligibility")
	}
	var filled browserResultOutput
	json.Unmarshal(call("browser_act", map[string]any{"observation_id": obs.ObservationID, "actions": []browserAction{{Kind: "fill", Ref: target.Ref, Text: "FILLED-PRIVATE"}}}), &filled)
	if len(filled.Actions) != 1 || filled.Actions[0].Status != "completed" {
		t.Fatalf("fill: %+v", filled)
	}
	assertText(filled.Observation, false)
	if customComboFixtureEval(t, d, bws, "editor.textContent==='FILLED-PRIVATE' && window.inputs===1") != "true" {
		t.Fatal("fill/event business oracle failed")
	}
	obs = observe()
	send := slice3FindTarget(t, obs, "button", "Send message")
	var sent browserResultOutput
	json.Unmarshal(call("browser_act", map[string]any{"observation_id": obs.ObservationID, "actions": []browserAction{{Kind: "click", Ref: send.Ref}}}), &sent)
	assertText(sent.Observation, true)
	if customComboFixtureEval(t, d, bws, "window.accepted") != "true" {
		t.Fatal("send business oracle failed")
	}
	// A replacement editing host is filtered afresh. Page-realm getter poisoning
	// cannot alter the broker's isolated-world source classification or text.
	customComboFixtureEval(t, d, bws, `var fresh=editor.cloneNode(true);fresh.textContent='REPLACEMENT-PRIVATE';editor.replaceWith(fresh);Object.defineProperty(document.body,'innerText',{get(){return 'POISONED-PRIVATE'}});Object.defineProperty(Element.prototype,'textContent',{get(){return 'POISONED-PRIVATE'}});true`)
	assertText(observe(), true)
	raw := call("browser_observe", map[string]any{"max_bytes": 1024, "max_targets": 1})
	var small observationOutput
	json.Unmarshal(raw, &small)
	if len(small.Targets) != 1 {
		t.Fatalf("target bound not enforced: %d", len(small.Targets))
	}
	if !small.Truncated {
		t.Fatal("bounded observation did not report truncation")
	}
	t.Log("MCP explicit/navigate/fill/click observations exclude native/password/nested/inherited/plaintext/shadow/ARIA input contents; independent labels, heading, shadow business text and confirmation retained; replacement and page getter poisoning excluded")
}
