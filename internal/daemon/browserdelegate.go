package daemon

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ModelPolicy is authoritative operator routing, not a request override.
type ModelPolicy struct{ BrowserExecutor BrowserExecutorPolicy }
type BrowserExecutorPolicy struct {
	Enabled        bool
	ShimExecutable string
	Provider       string
	Model          string
	Thinking       string
	MaxTaskBytes   int
	MaxWallSeconds int
}

func (p BrowserExecutorPolicy) effective() BrowserExecutorPolicy {
	if p.MaxTaskBytes == 0 {
		p.MaxTaskBytes = 4096
	}
	if p.MaxWallSeconds == 0 {
		p.MaxWallSeconds = 120
	}
	return p
}

func (p BrowserExecutorPolicy) validBinding() bool {
	if p.MaxTaskBytes < 0 || p.MaxTaskBytes > 4096 || p.MaxWallSeconds < 0 || p.MaxWallSeconds > 120 {
		return false
	}
	if p.Provider == "opencode" {
		return p.Model != "" && p.Thinking == "off"
	}
	provider, model, named := strings.Cut(p.Model, "/")
	if p.Provider != "omp" || !named || provider != "local" || model == "" || len(model) > 128 || strings.ContainsAny(model, "/\\") || strings.ContainsFunc(model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	switch p.Thinking {
	case "off", "minimal", "low", "medium", "high", "xhigh", "max":
		return true
	default:
		return false
	}
}

type browserDelegateScope struct {
	BrowserSessionID string   `json:"browser_session_id"`
	ProfileID        string   `json:"profile_id"`
	Site             string   `json:"site"`
	CredentialIDs    []string `json:"credential_ids,omitempty"`
}
type browserDelegateLease struct {
	run         AgentRunRecord
	scope       browserDelegateScope
	expires     time.Time
	mu          sync.Mutex
	closed      bool
	active      sync.WaitGroup
	authority   runtime.DelegateAuthority
	descriptor  string
	invalid     chan struct{}
	invalidOnce sync.Once
}
type browserDelegateContextKey struct{}

const CallerAgentInternal CallerClass = "agent_internal"

func (d *Daemon) prepareBrowserDelegate(class CallerClass, s *AgentStartSpec) error {
	p := d.cfg.ModelPolicy.BrowserExecutor.effective()
	if s.Role != "browser_executor" {
		return errors.New("unsupported: role_requires_model_policy")
	}
	if !p.Enabled || !filepath.IsAbs(p.ShimExecutable) {
		return errors.New("unavailable: browser_executor_disabled")
	}
	info, err := os.Stat(p.ShimExecutable)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return errors.New("unavailable: browser_shim_unavailable")
	}
	if !p.validBinding() {
		return errors.New("unsupported: browser_model_policy")
	}
	if (s.Provider != "" && s.Provider != p.Provider) || (s.Model != "" && s.Model != p.Model) || (s.Thinking != "" && s.Thinking != p.Thinking) || (s.Autonomy != "" && s.Autonomy != "browser-only") {
		return errors.New("permission_denied: model_policy_override")
	}
	if len(s.Task) == 0 || len(s.Task) > p.MaxTaskBytes || s.TimeoutSeconds <= 0 || s.TimeoutSeconds > p.MaxWallSeconds {
		return errors.New("invalid_state: browser_budget")
	}
	if !canonicalBrowserSiteShape(s.Site) || !validBrowserProfileID(s.ProfileID) || len(s.CredentialIDs) > 4 {
		return errors.New("invalid_state: browser_scope")
	}
	ids := append([]string(nil), s.CredentialIDs...)
	sort.Strings(ids)
	for i, id := range ids {
		if !browserCredentialIDShape(id) || (i > 0 && ids[i-1] == id) {
			return errors.New("invalid_state: credential_scope")
		}
	}
	scope := browserDelegateScope{s.BrowserSessionID, s.ProfileID, s.Site, ids}
	s.Provider, s.Model, s.Thinking, s.Autonomy, s.Root = p.Provider, p.Model, p.Thinking, "browser-only", ""
	s.CredentialIDs = ids
	if restored, err := d.restoreDelegateAdmission(s, p, scope); restored || err != nil {
		return err
	}
	if d.delegateForBrowser(s.BrowserSessionID) != nil {
		return errors.New("conflict: browser_delegate_lease")
	}
	if !d.browserDelegateScopeLive(s.SessionID, s.ProjectID, scope) {
		return errors.New("permission_denied: browser_delegate_scope")
	}
	if err := d.bindDelegateAdmission(s, p, scope); err != nil {
		return err
	}
	return d.cfg.Agents.Validate(*s)
}

// No once grants, wildcard policy bypass, or unrelated Run grants are inherited.
func (d *Daemon) delegateGrants(session, project, verb, selector string) []GrantRecord {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return nil
	}
	if policy := d.agentPolicyStore(); policy == nil {
		return nil
	} else if effect, err := policy.AgentPolicyEffect(verb, selector); err != nil || effect == "deny" {
		return nil
	}
	grants, err := store.LiveBrowserGrants(verb, session, project, []string{selector}, time.Now())
	if err != nil {
		return nil
	}
	out := make([]GrantRecord, 0, len(grants))
	for _, g := range grants {
		if g.Scope == "once" || g.RunID != "" || g.Selector != selector || !g.RevokedAt.IsZero() || (!g.ExpiresAt.IsZero() && !time.Now().Before(g.ExpiresAt)) {
			continue
		}
		if verb == verbSecretRead && g.Channel != "local_ui" {
			continue
		}
		out = append(out, g)
	}
	return out
}
func (d *Daemon) browserDelegateScopeLive(session, project string, scope browserDelegateScope) bool {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return false
	}
	bound, err := store.SessionProject(session)
	if err != nil || bound != project {
		return false
	}
	record, err := store.GetBrowserSession(scope.BrowserSessionID)
	if err != nil || record.SessionID != session || record.ProfileID != scope.ProfileID || (record.State != "active" && record.State != "auth_required") {
		return false
	}
	d.browser.mu.Lock()
	open := d.browser.engines[scope.BrowserSessionID]
	compatible := open != nil && open.sessionID == session && open.profileID == scope.ProfileID && (open.admittedSite == "" || open.admittedSite == scope.Site)
	d.browser.mu.Unlock()
	if !compatible {
		return false
	}
	selector, err := encodeBrowserSelector(scope.ProfileID, scope.Site)
	if err != nil || len(d.delegateGrants(session, project, verbBrowserBrowse, selector)) == 0 {
		return false
	}
	for _, id := range scope.CredentialIDs {
		if len(d.delegateGrants(session, project, verbSecretRead, id)) == 0 {
			return false
		}
	}
	return true
}
func (d *Daemon) browserDelegateLive(lease *browserDelegateLease) bool {
	if lease == nil || !time.Now().Before(lease.expires) {
		return false
	}
	lease.mu.Lock()
	closed := lease.closed
	lease.mu.Unlock()
	if closed {
		return false
	}
	d.delegateMu.Lock()
	present := d.delegates[lease.scope.BrowserSessionID] == lease
	d.delegateMu.Unlock()
	if !present || d.cfg.Agents == nil {
		return false
	}
	run, err := d.cfg.Agents.Get(lease.run.ID)
	if err != nil || run.Terminal || run.Status != "running" || run.SessionID != lease.run.SessionID || run.ProjectID != lease.run.ProjectID {
		return false
	}
	if !run.CancelRequestedAt.IsZero() {
		// Session archive can persist cancellation without a Manager call on
		// this stack. Latch/notify the Run-owned observer; never wait for cleanup
		// from a counted callback, which would wait for itself to return.
		d.invalidateDelegate(lease)
		return false
	}
	if !d.delegateAuthorityLive(run.SessionID, run.ProjectID, lease.descriptor) || !d.browserDelegateScopeLive(run.SessionID, run.ProjectID, lease.scope) {
		d.invalidateDelegate(lease)
		return false
	}
	return true
}
func (d *Daemon) delegateForBrowser(id string) *browserDelegateLease {
	d.delegateMu.Lock()
	defer d.delegateMu.Unlock()
	return d.delegates[id]
}
func (d *Daemon) browserDelegateLane(ctx context.Context, id string) *browserError {
	lease := d.delegateForBrowser(id)
	marker, _ := ctx.Value(browserDelegateContextKey{}).(*browserDelegateLease)
	if lease != nil && (marker != lease || !d.browserDelegateLive(lease)) {
		return browserErr("permission_denied", "browser_delegate_lease", "browser is exclusively leased to a live Run")
	}
	if marker != nil && (marker != lease || marker.scope.BrowserSessionID != id) {
		return browserErr("permission_denied", "browser_delegate_scope", "Run browser binding is invalid")
	}
	return nil
}
func strictDelegateInput(raw json.RawMessage, target any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(target)
}
func (d *Daemon) delegateToolInput(lease *browserDelegateLease, req *mcp.CallToolRequest) error {
	if req == nil || req.Params == nil || !d.browserDelegateLive(lease) {
		return errors.New("permission_denied: delegate_inactive")
	}
	raw := req.Params.Arguments
	var target any
	switch req.Params.Name {
	case "browser_observe":
		target = &browserObserveInput{}
	case "browser_act":
		target = &browserActInput{}
	case "browser_navigate":
		target = &browserNavigateInput{}
	case "browser_status":
		target = &browserStatusInput{}
	case "browser_stop":
		target = &browserStopInput{}
	case "browser_auth_required":
		target = &browserAuthRequiredInput{}
	default:
		return errors.New("permission_denied: delegate_tool")
	}
	if err := strictDelegateInput(raw, target); err != nil {
		return errors.New("invalid_state: delegate_input")
	}
	var binding struct {
		SessionID        string `json:"session_id"`
		BrowserSessionID string `json:"browser_session_id"`
	}
	if json.Unmarshal(raw, &binding) != nil || binding.SessionID != lease.run.SessionID || binding.BrowserSessionID != lease.scope.BrowserSessionID {
		return errors.New("permission_denied: delegate_binding")
	}
	if in, ok := target.(*browserNavigateInput); ok {
		site, err := canonicalBrowserSite(in.URL)
		if err != nil || site != lease.scope.Site {
			return errors.New("permission_denied: delegate_site")
		}
	}
	if in, ok := target.(*browserActInput); ok {
		for _, action := range in.Actions {
			if action.CredentialID == "" {
				continue
			}
			found := false
			for _, id := range lease.scope.CredentialIDs {
				if id == action.CredentialID {
					found = true
				}
			}
			if !found {
				return errors.New("permission_denied: delegate_credential")
			}
		}
	}
	return nil
}

func (d *Daemon) prepareBrowserExecution(run AgentRunRecord, descriptor string, spec *agentport.StartSpec) (func(), error) {
	if run.Role != "browser_executor" {
		return nil, nil
	}
	if _, ok := d.cfg.Agents.(interface {
		RecordBrowserCallback(string, string, string) error
		RequestCancel(string) error
	}); !ok {
		return nil, errors.New("unavailable: delegate_lifecycle_unwired")
	}
	p := d.cfg.ModelPolicy.BrowserExecutor.effective()
	authority, authorityErr := runtime.ParseDelegateAuthority(descriptor)
	scope := browserDelegateScope{authority.BrowserSessionID, authority.ProfileID, authority.Site, authority.CredentialIDs}
	if !p.Enabled || !p.validBinding() || authorityErr != nil || authority.BindingRevision != p.revision() || !run.Deadline.Equal(authority.Deadline) || run.Provider != p.Provider || run.Model != p.Model || run.Autonomy != "browser-only" || spec.RunID != run.ID || spec.Role != run.Role || spec.Model != p.Model || spec.Thinking != p.Thinking || spec.Autonomy != "browser-only" || !d.delegateAuthorityLive(run.SessionID, run.ProjectID, descriptor) || !d.browserDelegateScopeLive(run.SessionID, run.ProjectID, scope) {
		return nil, errors.New("permission_denied: delegate_prepare")
	}
	brief, err := json.Marshal(struct {
		SessionID string `json:"session_id"`
		browserDelegateScope
	}{run.SessionID, scope})
	if err != nil || len(brief) > 1024 {
		return nil, errors.New("permission_denied: delegate_brief_bounds")
	}
	dir, cleanupWorkspace, err := d.createBrowserDelegateWorkspace(run.ID)
	if err != nil {
		return nil, err
	}
	// Claim under the operation lane so parent effects cannot cross lease admission.
	d.browser.mu.Lock()
	open := d.browser.engines[scope.BrowserSessionID]
	d.browser.mu.Unlock()
	if open == nil {
		return nil, errors.Join(errors.New("permission_denied: delegate_browser_closed"), cleanupWorkspace())
	}
	open.opMu.Lock()
	defer open.opMu.Unlock()
	if !d.delegateAuthorityLive(run.SessionID, run.ProjectID, descriptor) || !d.browserDelegateScopeLive(run.SessionID, run.ProjectID, scope) {
		return nil, errors.Join(errors.New("permission_denied: delegate_prepare"), cleanupWorkspace())
	}
	deadline := authority.Deadline
	life, cancel := context.WithDeadline(context.Background(), deadline)
	lease := &browserDelegateLease{run: run, scope: scope, expires: deadline, authority: authority, descriptor: descriptor, invalid: make(chan struct{})}
	d.delegateMu.Lock()
	if d.delegates == nil {
		d.delegates = map[string]*browserDelegateLease{}
	}
	if d.delegates[scope.BrowserSessionID] != nil {
		d.delegateMu.Unlock()
		cancel()
		return nil, errors.Join(errors.New("conflict: browser_delegate_lease"), cleanupWorkspace())
	}
	d.delegates[scope.BrowserSessionID] = lease
	d.delegateMu.Unlock()
	var lifecycle sync.WaitGroup
	observerDone := make(chan struct{})
	lifecycle.Add(1)
	go func() {
		defer lifecycle.Done()
		select {
		case <-lease.invalid:
			_ = d.cfg.Agents.(interface{ RequestCancel(string) error }).RequestCancel(run.ID)
		case <-observerDone:
			select {
			case <-lease.invalid:
				_ = d.cfg.Agents.(interface{ RequestCancel(string) error }).RequestCancel(run.ID)
			default:
			}
		}
	}()
	var srv *http.Server
	var ln net.Listener
	var once sync.Once
	var cleanupErr error
	cleanup := func() {
		once.Do(func() {
			lease.mu.Lock()
			lease.closed = true
			lease.mu.Unlock()
			cancel()
			if srv != nil {
				_ = srv.Close()
			}
			if ln != nil {
				_ = ln.Close()
			}
			lease.active.Wait()
			close(observerDone)
			lifecycle.Wait()
			d.delegateMu.Lock()
			if d.delegates[scope.BrowserSessionID] == lease {
				delete(d.delegates, scope.BrowserSessionID)
			}
			d.delegateMu.Unlock()
			cleanupErr = cleanupWorkspace()
		})
	}
	root := filepath.Join(dir, "root")
	token, err := newIngressToken()
	if err != nil {
		cleanup()
		return nil, errors.Join(err, cleanupErr)
	}
	socket := filepath.Join(dir, "mcp.sock")
	var callbackListener *net.UnixListener
	callbackListener, err = net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err == nil {
		// Only the owned descriptor-relative cleanup may unlink this entry.
		callbackListener.SetUnlinkOnClose(false)
		ln = callbackListener
		err = os.Chmod(socket, 0600)
	}
	if err != nil {
		cleanup()
		return nil, errors.Join(err, cleanupErr)
	}
	if err := d.validateBrowserDelegateWorkspace(dir, run.ID); err != nil {
		cleanup()
		return nil, errors.Join(err, cleanupErr)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "codebridge-browser-delegate", Version: "2"}, nil)
	d.registerBrowserObserve(server, CallerAgentInternal)
	d.registerBrowserAct(server, CallerAgentInternal)
	d.registerBrowserNavigate(server, CallerAgentInternal)
	d.registerBrowserStatus(server, CallerAgentInternal)
	d.registerBrowserStop(server, CallerAgentInternal)
	d.registerBrowserAuthRequired(server, CallerAgentInternal)
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			lease.mu.Lock()
			if lease.closed {
				lease.mu.Unlock()
				return nil, errors.New("permission_denied: delegate_inactive")
			}
			lease.active.Add(1)
			lease.mu.Unlock()
			defer lease.active.Done()
			requestCtx, requestCancel := context.WithCancel(ctx)
			stop := context.AfterFunc(life, requestCancel)
			defer func() { stop(); requestCancel() }()
			if method == "tools/call" {
				call, ok := req.(*mcp.CallToolRequest)
				if !ok {
					return nil, errors.New("permission_denied: delegate_input")
				}
				if err := d.delegateToolInput(lease, call); err != nil {
					return nil, err
				}
				recorder, ok := d.cfg.Agents.(interface {
					RecordBrowserCallback(string, string, string) error
				})
				if !ok {
					return nil, errors.New("unavailable: delegate_journal_unwired")
				}
				if err := recorder.RecordBrowserCallback(run.ID, call.Params.Name, "tool_call"); err != nil {
					d.invalidateDelegate(lease)
					return nil, err
				}
			}
			result, err := next(context.WithValue(requestCtx, browserDelegateContextKey{}, lease), method, req)
			if method == "tools/call" {
				call := req.(*mcp.CallToolRequest)
				recorder := d.cfg.Agents.(interface {
					RecordBrowserCallback(string, string, string) error
				})
				if journalErr := recorder.RecordBrowserCallback(run.ID, call.Params.Name, "tool_result"); journalErr != nil {
					d.invalidateDelegate(lease)
					return nil, journalErr
				}
			}
			if call, ok := result.(*mcp.CallToolResult); ok {
				call.Meta = nil
			}
			return result, err
		}
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, MaxRequestBodyBytes: 64 << 10})
	srv = &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, ConnContext: func(ctx context.Context, c net.Conn) context.Context {
		if uc, ok := c.(*net.UnixConn); ok {
			if cred, err := hostipc.PeerCredentials(uc); err == nil {
				return context.WithValue(ctx, connCredKey{}, cred)
			}
		}
		return ctx
	}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lease.mu.Lock()
		if lease.closed {
			lease.mu.Unlock()
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		lease.active.Add(1)
		lease.mu.Unlock()
		defer lease.active.Done()
		cred, ok := r.Context().Value(connCredKey{}).(hostipc.PeerCred)
		if !hostAllowed(r.Host) || !ok || cred.UID != uint32(os.Getuid()) || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 || !d.browserDelegateLive(lease) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		requestCtx, requestCancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(life, requestCancel)
		defer func() { stop(); requestCancel() }()
		handler.ServeHTTP(w, r.WithContext(withCallerClass(requestCtx, CallerAgentInternal)))
	})}
	go func() { _ = srv.Serve(ln) }()
	config := map[string]any{"mcp": map[string]any{"codebridge": map[string]any{"type": "local", "command": []string{p.ShimExecutable, "agent-mcp-shim"}, "environment": map[string]string{"CODEBRIDGE_AGENT_MCP_SOCKET": socket, "CODEBRIDGE_AGENT_MCP_TOKEN": token}}}}
	encoded, err := json.Marshal(config)
	if err != nil {
		cleanup()
		return nil, errors.Join(err, cleanupErr)
	}
	spec.Root, spec.Tools, spec.Environment = root, []string{"browser_observe", "browser_act", "browser_navigate", "browser_status", "browser_stop", "browser_auth_required"}, []string{"OPENCODE_CONFIG_CONTENT=" + string(encoded)}
	spec.Task = "Browser-only binding (use these exact IDs; only this profile/site and listed credential IDs are authorized):\n" + string(brief) + "\nUse browser_status to obtain current page IDs. Credential values are never provided; use secure_fill with an authorized credential ID, or browser_auth_required for local human login.\nBounded task:\n" + spec.Task
	return func() {
		cleanup()
		if cleanupErr != nil {
			// runengine.safeCleanup converts this existing func() failure
			// contract to authority_cleanup_failed and closes admission.
			panic(cleanupErr)
		}
	}, nil
}
func (d *Daemon) delegateForProfile(session, profile string) *browserDelegateLease {
	d.delegateMu.Lock()
	defer d.delegateMu.Unlock()
	for _, lease := range d.delegates {
		if lease.run.SessionID == session && lease.scope.ProfileID == profile {
			return lease
		}
	}
	return nil
}
func (d *Daemon) delegateSecretGrant(lease *browserDelegateLease, id string) (*GrantRecord, *browserError) {
	if !d.browserDelegateLive(lease) {
		return nil, browserErr("permission_denied", "credential_not_granted", "Run authority is inactive")
	}
	for _, allowed := range lease.scope.CredentialIDs {
		if allowed != id {
			continue
		}
		grants := d.delegateGrants(lease.run.SessionID, lease.run.ProjectID, verbSecretRead, id)
		for _, pinned := range lease.authority.Grants {
			if string(pinned.Verb) != verbSecretRead || pinned.Selector != id {
				continue
			}
			for _, grant := range grants {
				if grant.ID == pinned.ID {
					return &grant, nil
				}
			}
		}
	}
	return nil, browserErr("permission_denied", "credential_not_granted", "credential is outside live Run authority")
}
