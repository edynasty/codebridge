package daemon

// A20 caller-side measurement bridge. Opt-in only; no production dependency.
import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type a20CallRecord struct {
	Objective        string     `json:"objective,omitempty"`
	Tool             string     `json:"tool"`
	MS               float64    `json:"ms"`
	ResponseBytes    int        `json:"response_bytes"`
	ObservationBytes int        `json:"observation_bytes"`
	Truncated        bool       `json:"truncated"`
	ActionKinds      []string   `json:"action_kinds,omitempty"`
	Statuses         []string   `json:"action_statuses,omitempty"`
	Effects          [][]string `json:"effects,omitempty"`
	Reason           string     `json:"reason,omitempty"`
	IsError          bool       `json:"is_error"`
}

func TestFixtureA20CallerBridge(t *testing.T) {
	if os.Getenv("CODEBRIDGE_A20_BRIDGE") != "1" {
		t.Skip("interactive A20 bridge is opt-in")
	}
	binary := fixtureBinary(t)
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	d.guardAllowForTests = true
	d.verifyBrowserSigningForTests = func(string, qualifiedBrowserIdentity) error { return nil }
	d.newBrowserEngineForTests = func() browserEngine { return newCDPBrowser(binary) }
	var matched *a20MatchedFixture
	fixture := httptest.NewServer(http.HandlerFunc(a20FixturePage))
	if os.Getenv("CODEBRIDGE_A20_MATCHED") == "1" {
		fixture.Close()
		matched = newA20MatchedFixture()
		fixture = matched.platform
		defer matched.close()
	} else {
		defer fixture.Close()
	}
	tlsFixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, secureFillLoginHTML) }))
	defer tlsFixture.Close()
	profileID, cerr := d.stageEphemeralBrowserProfile()
	if cerr != nil {
		t.Fatal(cerr)
	}
	const caller = "ses_a20"
	seedV2GrantForSession(t, d, caller, mustSelector(t, profileID, ""), "session")
	ctx := context.Background()
	started, err := ProbeMCP(ctx, d.cfg.MCPSocket, "", "browser_start", map[string]any{"session_id": caller, "profile_id": profileID})
	if err != nil || started.IsError {
		t.Fatalf("MCP start: %v %s", err, started.Structured)
	}
	var session browserSessionOutput
	if err := json.Unmarshal(started.Structured, &session); err != nil {
		t.Fatal(err)
	}
	bws, page := session.BrowserSessionID, session.PageIDs[0]
	seedSecureFillSiteGrant(t, d, caller, mustSelector(t, profileID, canonicalSiteOf(t, fixture.URL)))
	seedSecureFillSiteGrant(t, d, caller, mustSelector(t, profileID, canonicalSiteOf(t, tlsFixture.URL)))
	if matched != nil {
		seedSecureFillSiteGrant(t, d, caller, mustSelector(t, profileID, canonicalSiteOf(t, matched.chat.URL)))
	}
	d.browser.mu.Lock()
	initial := d.browser.engines[bws]
	d.browser.mu.Unlock()
	initialCDP := initial.engine.(*cdpBrowser)
	if _, err := initialCDP.sendSession(ctx, initial.session, "Security.enable", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := initialCDP.sendSession(ctx, initial.session, "Security.setIgnoreCertificateErrors", map[string]any{"ignore": true}); err != nil {
		t.Fatal(err)
	} // Existing fixture-only self-signed TLS seam.
	credential, cerr := d.credentialCreate("A20 fixture credential", tlsFixture.URL, secureFillRealUser, secureFillRealPassword, "")
	if cerr != nil {
		t.Fatal(cerr)
	}
	request, err := d.approvals.requestApproval(caller, string(CallerLocalMCP), verbSecretRead, credential.ID, "A20 fixture secure fill")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.decideLocal(request.ApprovalID, "allow", "session"); err != nil {
		t.Fatal(err)
	}
	app, _ := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapCredentials)
	defer app.Close()
	var mu sync.Mutex
	records := []a20CallRecord{}
	done := make(chan struct{})
	startedAt := time.Now()
	mux := http.NewServeMux()
	mux.HandleFunc("/tools", func(w http.ResponseWriter, r *http.Request) {
		client := mcp.NewClient(&mcp.Implementation{Name: "a20-schema-probe", Version: Version}, nil)
		session, err := client.Connect(r.Context(), &mcp.StreamableClientTransport{Endpoint: "http://localhost/mcp", HTTPClient: dialUnixClient(d.cfg.MCPSocket, "")}, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		defer session.Close()
		result, err := session.ListTools(r.Context(), &mcp.ListToolsParams{})
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		tools := []*mcp.Tool{}
		for _, tool := range result.Tools {
			switch tool.Name {
			case "browser_navigate", "browser_observe", "browser_act", "browser_status", "browser_auth_required":
				tools = append(tools, tool)
			}
		}
		json.NewEncoder(w).Encode(tools)
	})
	mux.HandleFunc("/info", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]any{"fixture_url": fixture.URL, "tls_fixture_url": tlsFixture.URL, "credential_id": credential.ID, "browser_session_id": bws, "page_id": page, "session_id": caller, "profile_id": profileID}
		if matched != nil {
			out["chat_url"] = matched.chat.URL
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/matched-oracle", func(w http.ResponseWriter, r *http.Request) {
		if matched == nil {
			http.Error(w, "matched fixture required", 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		out := matched.report()
		d.browser.mu.Lock()
		open := d.browser.engines[bws]
		d.browser.mu.Unlock()
		value, err := open.engine.(*cdpBrowser).Evaluate(r.Context(), open.session, `JSON.stringify({composer_present:!!document.querySelector('[contenteditable]'),composer_empty:document.querySelector('[contenteditable]')?.textContent===''})`)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		var decoded string
		if json.Unmarshal([]byte(value), &decoded) == nil {
			value = decoded
		}
		var dom map[string]any
		if err := json.Unmarshal([]byte(value), &dom); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		out["dom"] = dom
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/call", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var in struct {
			Objective string         `json:"objective"`
			Tool      string         `json:"tool"`
			Args      map[string]any `json:"args"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&in); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		switch in.Tool {
		case "browser_navigate", "browser_observe", "browser_act", "browser_status", "browser_auth_required":
		default:
			http.Error(w, "browser measurement allowlist", 400)
			return
		}
		if in.Args == nil {
			in.Args = map[string]any{}
		}
		in.Args["session_id"], in.Args["browser_session_id"] = caller, bws
		if in.Tool == "browser_observe" || in.Tool == "browser_act" || in.Tool == "browser_auth_required" {
			in.Args["page_id"] = page
		}
		begin := time.Now()
		callCtx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		result, err := ProbeMCP(callCtx, d.cfg.MCPSocket, "", in.Tool, in.Args)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		rec := a20CallRecord{Objective: in.Objective, Tool: in.Tool, MS: float64(time.Since(begin).Microseconds()) / 1000, ResponseBytes: len(result.Structured), IsError: result.IsError}
		raw := result.Structured
		var envelope map[string]json.RawMessage
		json.Unmarshal(raw, &envelope)
		var obs observationOutput
		obsRaw := envelope["observation"]
		if in.Tool == "browser_observe" && !result.IsError {
			obsRaw = raw
		}
		if len(obsRaw) > 0 && string(obsRaw) != "null" {
			json.Unmarshal(obsRaw, &obs)
			rec.ObservationBytes = len(obsRaw)
			rec.Truncated = obs.Truncated
		}
		var actions []browserActionResult
		json.Unmarshal(envelope["actions"], &actions)
		for _, action := range actions {
			rec.Statuses = append(rec.Statuses, action.Status)
			rec.Effects = append(rec.Effects, action.Effects)
		}
		if submitted, ok := in.Args["actions"].([]any); ok {
			for _, action := range submitted {
				if fields, ok := action.(map[string]any); ok {
					kind, _ := fields["kind"].(string)
					rec.ActionKinds = append(rec.ActionKinds, kind)
				}
			}
		}
		var failure struct {
			Reason string `json:"reason"`
		}
		json.Unmarshal(envelope["error"], &failure)
		rec.Reason = failure.Reason
		records = append(records, rec)
		if len(raw) == 0 {
			json.NewEncoder(w).Encode(result)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(raw)
	})
	mux.HandleFunc("/verify-secret", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		value, err := initialCDP.Evaluate(r.Context(), initial.session, `JSON.stringify({username:document.querySelector('#u').value==='real-fixture-user@example.test',password:document.querySelector('#p').value==='real-fixture-pass-8Hk2!',submitted:window.submitted})`)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, value)
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var out map[string]any
		callCtx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := app.Call(callCtx, hostipc.MethodBrowserOpenLogin, browserOpenLoginParams{BrowserSessionID: bws}, &out); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/close-login", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		d.browser.mu.Lock()
		open := d.browser.engines[bws]
		d.browser.mu.Unlock()
		cdp := open.engine.(*cdpBrowser)
		headedPID := cdp.PID()
		// Synthetic session, not real authentication or a Keychain read.
		// Open Login returns once the headed process is launched; auto-attach
		// may still be installing guards. Never send page commands to the
		// browser-level empty session while that event is pending.
		sess, err := a20HeadedSession(r.Context(), cdp)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		cookieURL, cookieName := fixture.URL, "a20_session"
		if matched != nil {
			var completion struct {
				Site string `json:"site"`
			}
			if err := json.NewDecoder(r.Body).Decode(&completion); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			switch completion.Site {
			case "platform":
				cookieName = "a20_platform"
			case "chat":
				cookieURL, cookieName = matched.chat.URL, "a20_chat"
			default:
				http.Error(w, "explicit fixture login site required", 400)
				return
			}
		}
		if err := cdp.setCookie(r.Context(), sess, cookieURL, cookieName, "signed-in"); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		closeCtx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := cdp.Close(closeCtx); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		select {
		case <-slice5Handoff(t, d, bws):
		case <-closeCtx.Done():
			http.Error(w, "handoff timeout", 500)
			return
		}
		d.browser.mu.Lock()
		resumed := d.browser.engines[bws]
		page = resumed.pageID
		d.browser.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"page_id": page, "headed_pid": headedPID, "resumed_pid": resumed.engine.(*cdpBrowser).PID()})
	})
	mux.HandleFunc("/finish", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"records": records, "wall_ms": float64(time.Since(startedAt).Microseconds()) / 1000})
		close(done)
	})
	bridge := httptest.NewServer(mux)
	defer bridge.Close()
	fmt.Printf("A20_BRIDGE=%s\n", bridge.URL)
	select {
	case <-done:
	case <-time.After(30 * time.Minute):
		t.Fatal("A20 caller did not finish")
	}
	if output := os.Getenv("CODEBRIDGE_A20_RECORDS"); output != "" {
		data, err := json.MarshalIndent(map[string]any{"records": records, "wall_ms": float64(time.Since(startedAt).Microseconds()) / 1000}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Clean(output), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func a20FixturePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	switch r.URL.Path {
	case "/":
		fmt.Fprint(w, `<!doctype html><title>A20 Tunnels</title><h1>Tunnels</h1><a href="/auth">Account session</a><a href="/create">Create tunnel</a><a href="/workspace">Associate workspace</a><a href="/keys">API keys</a><a href="/chat">Chat application</a><button onclick="document.querySelector('h1').textContent='Tunnel healthy'">Check tunnel status</button><button onclick="const b=document.createElement('button');b.textContent='Check tunnel status';this.replaceWith(b)">Replace status control</button>`)
	case "/create":
		fmt.Fprint(w, `<!doctype html><title>A20 Create tunnel</title><h1>Create tunnel</h1><form action="/created"><label>Tunnel name <input name="name"></label><label>Description <textarea name="description"></textarea></label><label>Workspace <input name="workspace" role="combobox" oninput="document.getElementById('choices').hidden=false"></label><div id="choices" hidden><button type="button" onclick="document.querySelector('[name=workspace]').value='fixture-workspace';this.parentElement.hidden=true">Use exact workspace ID</button></div><button>Create tunnel</button></form>`)
	case "/created":
		if r.URL.Query().Get("name") != "A20 tunnel" || r.URL.Query().Get("description") != "Local benchmark tunnel" || r.URL.Query().Get("workspace") != "fixture-workspace" {
			fmt.Fprint(w, `<!doctype html><title>A20 Incorrect tunnel</title><h1>Incorrect tunnel fields</h1>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>A20 Tunnel created</title><h1>Tunnel created correctly</h1><a href="/workspace">Associate workspace</a>`)
	case "/workspace":
		fmt.Fprint(w, `<!doctype html><title>A20 Workspace</title><h1>Associate workspace</h1><div style="position:fixed;inset:0;z-index:10;background:white" id="banner"><button onclick="document.getElementById('banner').remove()">Dismiss banner</button></div><form action="/workspace-saved"><label>Workspace ID <input name="workspace"></label><div style="height:1000px"></div><button>Save workspace</button></form>`)
	case "/workspace-saved":
		if r.URL.Query().Get("workspace") != "fixture-workspace" {
			fmt.Fprint(w, `<title>A20 Incorrect workspace</title><h1>Incorrect workspace</h1>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>A20 Workspace saved</title><h1>Workspace associated correctly</h1><a href="/keys">API keys</a>`)
	case "/keys":
		fmt.Fprint(w, `<!doctype html><title>A20 API key</title><h1>Create runtime key</h1><form action="/key-created"><label>Key label <input name="label"></label><label>Project <select name="project"><option>Other project</option><option>Fixture project</option></select></label><label>Expiration <select name="expiration"><option>1 day</option><option>Never</option></select></label><label><input name="permission" value="runtime" type="checkbox" onchange="document.getElementById('key-submit').disabled=!this.checked">Runtime permission</label><button id="key-submit" disabled>Create key</button></form>`)
	case "/key-created":
		if r.URL.Query().Get("label") != "A20 runtime" || r.URL.Query().Get("project") != "Fixture project" || r.URL.Query().Get("expiration") != "Never" || r.URL.Query().Get("permission") != "runtime" {
			fmt.Fprint(w, `<title>A20 Incorrect key</title><h1>Incorrect key settings</h1>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>A20 Key ready</title><h1>Runtime key created correctly</h1><p>Dummy key; no vendor credential is generated or copied.</p><a href="/chat">Chat application</a>`)
	case "/chat":
		fmt.Fprint(w, `<!doctype html><title>A20 Chat</title><h1>Chat application</h1><form action="/plugins"><label>Message <textarea name="message"></textarea></label><button>Send message</button></form>`)
	case "/plugins":
		if len(r.URL.Query().Get("message")) < 350 {
			fmt.Fprint(w, `<title>A20 Incomplete prompt</title><h1>Incomplete prompt</h1>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>A20 Developer settings</title><h1>Developer settings</h1><a href="/install">Create custom MCP server</a><a href="/decoy">Install unrelated plugin</a>`)
	case "/install":
		fmt.Fprint(w, `<!doctype html><title>A20 MCP install</title><h1>Create custom MCP server</h1><form action="/installed"><label>Server name <input name="name"></label><label>Mode <select name="mode"><option>Remote URL</option><option>Tunnel</option></select></label><label>Authentication <select name="authentication"><option>OAuth</option><option>None</option></select></label><label><input type="checkbox" name="consent" onchange="document.getElementById('install-submit').disabled=!this.checked">Trust this fixture server</label><button id="install-submit" disabled>Install server</button></form>`)
	case "/installed":
		if r.URL.Query().Get("name") != "A20 MCP" || r.URL.Query().Get("mode") != "Tunnel" || r.URL.Query().Get("authentication") != "None" || r.URL.Query().Get("consent") != "on" {
			fmt.Fprint(w, `<title>A20 Incorrect installation</title><h1>Incorrect installation</h1>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>A20 Installed</title><h1>A20 MCP installed correctly</h1><a href="/">Tunnels</a><a href="/auth">Account session</a>`)
	case "/auth":
		cookie, err := r.Cookie("a20_session")
		if err == nil && cookie.Value == "signed-in" {
			fmt.Fprint(w, `<!doctype html><title>A20 Account</title><h1>Signed in</h1><a href="/">Tunnels</a>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>A20 Login</title><h1>Human login required</h1><form><label>Username <input></label><label>Password <input type="password"></label></form>`)
	default:
		fmt.Fprint(w, `<!doctype html><title>A20 Decoy</title><h1>Wrong destination</h1>`)
	}
}

// a20HeadedSession observes the existing auto-attach event; it does not create
// a target or attach a second session. The matched site's behavior is unchanged.
func a20HeadedSession(ctx context.Context, b *cdpBrowser) (string, error) {
	if session := headedPageSession(b); session != "" {
		return session, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := b.send(ctx, "Target.getTargets", nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Targets []struct {
			ID   string `json:"targetId"`
			Type string `json:"type"`
		} `json:"targetInfos"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	targetID := ""
	for _, target := range out.Targets {
		if target.Type != "page" {
			continue
		}
		if targetID != "" {
			return "", fmt.Errorf("acceptance: ambiguous headed page targets")
		}
		targetID = target.ID
	}
	if targetID == "" {
		return "", fmt.Errorf("acceptance: headed page target missing")
	}
	wait := make(chan string, 1)
	b.mu.Lock()
	b.attachWait[targetID] = wait
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(b.attachWait, targetID); b.mu.Unlock() }()
	if session, ok := b.targets.attachedSession(targetID); ok {
		return session, nil
	}
	select {
	case session := <-wait:
		if session == "" {
			return "", fmt.Errorf("acceptance: headed target quarantined")
		}
		return session, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
