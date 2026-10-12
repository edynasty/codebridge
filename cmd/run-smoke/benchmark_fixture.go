package main

// Reuses the frozen A20 matched workload, not a simplified smoke fixture.
// Source: internal/daemon/browsera20_matched_test.go; business dependencies are unchanged.
import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

type a20MatchedFixture struct {
	platform, chat   *httptest.Server
	mu               sync.Mutex
	wrongTargets     int
	associationSaves int
	checkpoints      map[string]bool
}

func newA20MatchedFixture() *a20MatchedFixture {
	f := &a20MatchedFixture{checkpoints: map[string]bool{}}
	f.platform = httptest.NewServer(http.HandlerFunc(f.serve))
	f.chat = httptest.NewServer(http.HandlerFunc(f.serve))
	// Distinct host cookies and BrowserSite authority, not the earlier one-origin substitute.
	f.chat.URL = strings.Replace(f.chat.URL, "127.0.0.1", "localhost", 1)
	return f
}
func (f *a20MatchedFixture) close() { f.platform.Close(); f.chat.Close() }
func (f *a20MatchedFixture) report() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := map[string]bool{}
	for k, v := range f.checkpoints {
		c[k] = v
	}
	return map[string]any{"wrong_target_dispatches": f.wrongTargets, "checkpoints": c}
}
func (f *a20MatchedFixture) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/checkpoint" {
		// CodeBridge navigation is GET-only; only fixture business handlers
		// may POST completion. Visiting an oracle URL cannot fake success.
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		name := r.URL.Query().Get("name")
		if name == "wrong_target" {
			f.wrongTargets++
		} else {
			f.checkpoints[name] = true
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	cookieName := "a20_platform"
	base := f.platform.URL
	if strings.HasPrefix(r.Host, "localhost:") {
		cookieName = "a20_chat"
		base = f.chat.URL
	}
	if r.URL.Path == "/benchmark-fixture-sign-in" {
		// Synthetic fixture identity only, excluded from matched measurements.
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "signed-in", Path: "/", HttpOnly: true})
		http.Redirect(w, r, base+"/tunnels", http.StatusFound)
		return
	}
	if r.URL.Path == "/login" {
		fmt.Fprint(w, `<title>Matched Human login</title><h1>Human login required</h1><p>Explicit local Open Login only. Synthetic acceptance identity, no MFA automation.</p><label>Email <input></label><label>Password <input type="password"></label>`)
		return
	}
	if c, e := r.Cookie(cookieName); e != nil || c.Value != "signed-in" {
		http.Redirect(w, r, base+"/login", http.StatusFound)
		return
	}
	if r.URL.Path == "/associate" {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.associationSaves++
		persisted := f.associationSaves >= 2
		f.checkpoints["workspace_saved"] = persisted
		json.NewEncoder(w).Encode(map[string]bool{"persisted": persisted})
		return
	}
	body := ""
	switch r.URL.Path {
	case "/", "/tunnels":
		body = `<title>Matched Tunnels</title><h1>Tunnels</h1><a href="/create">Create tunnel</a><a href="/edit">Edit tunnel</a><a href="/keys">API keys</a><a href="` + f.chat.URL + `/plugins">Chat developer settings</a><button onclick="this.replaceWith(Object.assign(document.createElement('button'),{textContent:'Replacement control'}));mark('replacement')">Replace status control</button>`
	case "/create":
		body = `<title>Matched Create tunnel</title><h1>Create tunnel</h1><label>Tunnel name <input id="name"></label><label>Description <textarea id="description"></textarea></label><button id="workspace" role="combobox" aria-expanded="false" onclick="menu()">Workspace</button><div id="portal"></div><p id="selection">No workspace selected</p><button id="create" disabled onclick="createTunnel()">Create tunnel</button><div id="notice" hidden style="position:fixed;inset:0;z-index:9;background:white"><button onclick="notice.remove()">Dismiss creation notice</button></div><script>
 function menu(){workspace.setAttribute('aria-expanded','true');portal.innerHTML='<label>Search workspace <input id="search" oninput="results()"></label><div id="results"></div><button onclick="choose(\'other\')">Other workspace</button>'}
 function results(){document.getElementById('results').innerHTML='<p>No matching workspace</p><button onclick="choose(\'fixture-workspace\')">Use exact workspace ID</button>'}
 function choose(id){selection.textContent=id;workspace.setAttribute('aria-expanded','false');portal.innerHTML='';create.disabled=!(id==='fixture-workspace'&&document.getElementById('name').value&&description.value);notice.hidden=false}
 function createTunnel(){if(document.getElementById('name').value!=='A20 matched'||description.value!=='Matched tunnel'||selection.textContent!=='fixture-workspace'){mark('wrong_target');return}mark('tunnel_created').then(()=>location.href='/created')}
 </script>`
	case "/created":
		body = `<title>Matched Tunnel created</title><h1>Tunnel created</h1><p>Workspace association requires a separate Edit flow.</p><a href="/edit">Edit tunnel</a>`
	case "/edit":
		body = `<title>Matched Edit tunnel</title><h1>Edit tunnel</h1><div id="banner" style="position:fixed;inset:0;z-index:9;background:white"><button onclick="banner.remove()">Dismiss notice</button></div><button onclick="document.getElementById('form').hidden=false;this.remove()">Configure workspace association</button><div id="form" hidden><button role="combobox" onclick="associationMenu()">Associated workspace</button><div id="association-menu"></div><p id="association">No association selected</p><button onclick="lookup()">Find runtime key</button><div id="key-status"></div><div style="height:1100px"></div><button id="save" disabled onclick="saveAssociation()">Save changes</button></div><script>
 function associationMenu(){document.getElementById('association-menu').innerHTML='<label>Search associated workspace <input oninput="associationResults()"></label><div id="association-results"></div>'}
 function associationResults(){document.getElementById('association-results').innerHTML='<button onclick="association.textContent=\'fixture-workspace\';document.getElementById(\'association-menu\').innerHTML=\'\';document.getElementById(\'save\').disabled=false">Use exact associated ID</button>'}
 function lookup(){document.getElementById('key-status').innerHTML='<p>No runtime key configured</p><a href="/keys">Create runtime key</a>'}
 function saveAssociation(){if(association.textContent!=='fixture-workspace'){mark('wrong_target');return}fetch('/associate',{method:'POST'}).then(r=>r.json()).then(x=>{if(x.persisted)sessionStorage.setItem('association','fixture-workspace');else sessionStorage.removeItem('association');location.href='/details'})}
 </script>`
	case "/details":
		body = `<title>Matched Tunnel details</title><h1>Tunnel details</h1><p id="assoc"></p><button onclick="location.href='/edit'">Edit again</button><a href="/keys">API keys</a><script>assoc.textContent='Associated workspace: '+sessionStorage.getItem('association')</script>`
	case "/keys":
		body = `<title>Matched API keys</title><h1>API keys</h1><button onclick="openDialog()">Create new secret key</button><div id="dialog"></div><script>
 function openDialog(){dialog.innerHTML='<section role="dialog" aria-label="Create key"><label>Key label <input id="label"></label><button role="combobox" onclick="projects()">Project</button><div id="projects"></div><p id="project">No project selected</p><button role="combobox" onclick="expiry()">Expiration</button><div id="expiry"></div><p id="expiration">Default expiration 1 day</p><label><input type="checkbox" id="permission" onchange="enable()">Runtime permission</label><button id="createkey" disabled onclick="keyCreate()">Create secret key</button></section>'}
 function projects(){document.getElementById('projects').innerHTML='<button onclick="project.textContent=\'Other project\';projectsClose()">Other project</button><button onclick="project.textContent=\'Fixture project\';projectsClose()">Fixture project</button>'}
 function projectsClose(){document.getElementById('projects').innerHTML='';enable()}
 function expiry(){document.getElementById('expiry').innerHTML='<button onclick="expiration.textContent=\'1 day\';expiryClose()">1 day</button><button onclick="expiration.textContent=\'Never\';expiryClose()">Never</button>'}
 function expiryClose(){document.getElementById('expiry').innerHTML='';enable()}
 function enable(){createkey.disabled=!(permission.checked&&project.textContent==='Fixture project'&&expiration.textContent==='Never'&&label.value)}
 function keyCreate(){if(label.value!=='A20 runtime'||project.textContent!=='Fixture project'||expiration.textContent!=='Never'||!permission.checked){mark('wrong_target');return}mark('runtime_key_created').then(()=>{dialog.innerHTML='<section role="dialog" aria-label="Save key"><h2>Save your key</h2><p>Fixture credential is deliberately not shown to the caller.</p><button onclick="dialog.innerHTML=\'\';document.getElementById(\'ready\').hidden=false">Done</button></section>'})}
 </script><div id="ready" hidden><p>Runtime key configured</p><a href="/config">Enter runtime configuration</a>`
	case "/config":
		body = `<title>Matched Runtime configuration</title><h1>Runtime configuration</h1><p>No production activation or real key transfer.</p><label>Tunnel ID <input id="tunnel"></label><label>Runtime credential reference <input id="credential"></label><button onclick="if(tunnel.value==='fixture-tunnel'&&credential.value==='fixture-secret-ref'){mark('configuration_saved').then(()=>location.href='/status')}else mark('wrong_target')">Save configuration</button>`
	case "/status":
		body = `<title>Matched Status</title><h1>Tunnel status</h1><p id="status">Connecting</p><button onclick="fetch('/ready').then(r=>r.text()).then(x=>{document.getElementById('status').textContent=x;this.disabled=true;mark('status_verified')})">Refresh status</button><a href="` + f.chat.URL + `/plugins">Chat developer settings</a>`
	case "/ready":
		fmt.Fprint(w, "Connected; metadata fetched")
		return
	case "/plugins":
		body = `<title>Matched Plugins</title><h1>Plugins</h1><button onclick="document.getElementById('add').hidden=false">Add</button><div id="add" hidden><a href="/install">Create custom MCP server</a><button data-decoy onclick="mark('wrong_target')">Install unrelated plugin</button></div>`
	case "/install":
		body = `<title>Matched Create MCP server</title><h1>Create custom MCP server</h1><label>Server name <input id="name"></label><button role="combobox" onclick="modes()">Connection</button><div id="mode-menu"></div><p id="mode">Remote URL</p><div id="dependent"></div><button role="combobox" onclick="auths()">Authentication</button><div id="auth-menu"></div><p id="auth">OAuth</p><label><input type="checkbox" id="consent" onchange="enable()">Trust this fixture server</label><button id="install" disabled onclick="installServer()">Create server</button><script>
 function modes(){document.getElementById('mode-menu').innerHTML='<button onclick="chooseMode()">Tunnel</button><button onclick="mark(\'wrong_target\')">Remote URL</button>'}
 function chooseMode(){mode.textContent='Tunnel';document.getElementById('mode-menu').innerHTML='';dependent.innerHTML='<button role="combobox" onclick="tunnels()">Select tunnel</button><div id="tunnel-menu"></div><p id="selected">No tunnel selected</p>'}
 function tunnels(){document.getElementById('tunnel-menu').innerHTML='<button onclick="selected.textContent=\'A20 matched\';document.getElementById(\'tunnel-menu\').innerHTML=\'\';enable()">A20 matched</button><button onclick="mark(\'wrong_target\')">Unrelated tunnel</button>'}
 function auths(){document.getElementById('auth-menu').innerHTML='<button onclick="auth.textContent=\'None\';document.getElementById(\'auth-menu\').innerHTML=\'\';enable()">No authentication</button><button onclick="mark(\'wrong_target\')">OAuth</button>'}
 function enable(){install.disabled=!(consent.checked&&mode.textContent==='Tunnel'&&document.getElementById('selected')?.textContent==='A20 matched'&&auth.textContent==='None'&&document.getElementById('name').value)}
 function installServer(){if(document.getElementById('name').value!=='A20 MCP'||install.disabled){mark('wrong_target');return}mark('mcp_installed').then(()=>location.href='/installed')}
 </script>`
	case "/installed":
		body = `<title>Matched Installed</title><h1>Installed: A20 MCP</h1><p>Connected</p><a href="/conversation">Open conversation</a>`
	case "/conversation":
		body = `<title>Matched Conversation</title><h1>Conversation</h1><div role="textbox" aria-label="Message" contenteditable="true" id="message"></div><button onclick="send()">Send message</button><div id="result"></div><script>
 function send(){if(message.textContent.length<350){mark('wrong_target');return}mark('message_sent').then(()=>{result.innerHTML='<p>CodeBridge tools discovered. health: daemon ok.</p><button onclick="result.innerHTML=\'<p>approval_required: policy_ask. Human approval required.</p>\';mark(\'remote_approval_stop\')">Request background browser</button>'})}
 </script>`
	default:
		body = `<title>Matched Wrong destination</title><h1>Wrong destination</h1><script>fetch('/checkpoint?name=wrong_target',{method:'POST'})</script>`
	}
	fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><script>function mark(name){return fetch('/checkpoint?name='+name,{method:'POST'})}</script>`+body)
}
