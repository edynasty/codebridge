//go:build !windows

// Command unified-smoke exercises a real, disposable codebridged process offline.
// It proves isolated-process ingress and refusal boundaries, not production or
// remote ChatGPT acceptance. It never connects to the production App or daemon.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	_ "modernc.org/sqlite"
)

type check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}
type report struct {
	Evidence       string                       `json:"evidence_level"`
	Checks         []check                      `json:"checks"`
	Tools          map[string][]string          `json:"tools"`
	RegistrySHA256 map[string]map[string]string `json:"tool_registry_sha256"`
	Audit          map[string]int               `json:"audit_counts,omitempty"`
	Launchd        bool                         `json:"launchd"`
	Cleaned        bool                         `json:"private_resources_removed"`
	ComputerTCC    map[string]bool              `json:"passive_daemon_computer_tcc,omitempty"`
}

func (r *report) pass(name string) { r.Checks = append(r.Checks, check{name, "PASS", ""}) }
func main() {
	binary := flag.String("daemon-binary", "", "absolute path to a user-built codebridged executable")
	launchd := flag.Bool("launchd", false, "launch isolated daemon using a unique temporary gui launchd job, without KeepAlive")
	compare := flag.Bool("compare-files-only", true, "sequentially launch a separate disposable files-only instance for schema comparison")
	seconds := flag.Int("timeout-seconds", 120, "total acceptance deadline")
	flag.Parse()
	r := report{Evidence: "isolated-process-integration", Tools: map[string][]string{}, RegistrySHA256: map[string]map[string]string{}, Launchd: *launchd}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*seconds)*time.Second)
	defer cancel()
	err := run(ctx, *binary, *launchd, *compare, &r)
	if err != nil {
		r.Checks = append(r.Checks, check{"acceptance", "FAIL", err.Error()})
	}
	for _, gate := range []string{"signed_app_computer_positive", "signed_app_runtime_health_positive", "qualified_browser_positive", "chatgpt_live_remote"} {
		r.Checks = append(r.Checks, check{gate, "BLOCKED", "not exercised by offline isolated acceptance"})
	}
	_ = json.NewEncoder(os.Stdout).Encode(r)
	if err != nil {
		os.Exit(1)
	}
}

// All error strings emitted by the command are fixed diagnostics. Daemon logs,
// paths, file contents, raw tool output and bearer values never leave the temp root.
func run(ctx context.Context, binary string, launchd, compare bool, r *report) (ret error) {
	if !filepath.IsAbs(binary) {
		return errors.New("daemon-binary must be absolute")
	}
	fi, err := os.Stat(binary)
	if err != nil || fi.IsDir() || fi.Mode()&0111 == 0 {
		return errors.New("daemon binary is not executable")
	}
	// Short /tmp prefix avoids Darwin's Unix socket path limit.
	base, err := os.MkdirTemp("/tmp", "cbu-")
	if err != nil {
		return errors.New("private temporary directory unavailable")
	}
	defer func() {
		if os.RemoveAll(base) != nil {
			ret = errors.New("private resource cleanup failed")
		} else {
			r.Cleaned = true
		}
	}()
	p, err := start(ctx, binary, filepath.Join(base, "full"), "run", launchd)
	if err != nil {
		return err
	}
	defer func() {
		if p != nil {
			if err := p.stop(); err != nil {
				ret = err
			}
		}
	}()
	remote, err := connect(ctx, p.socket, p.token)
	if err != nil {
		return errors.New("remote MCP initialize failed")
	}
	defer remote.Close()
	local, err := connect(ctx, p.socket, "")
	if err != nil {
		return errors.New("local MCP initialize failed")
	}
	defer local.Close()
	r.pass("mcp_initialize_remote_ai_and_local")
	for i, session := range []*mcp.ClientSession{remote, local} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "health", Arguments: map[string]any{}})
		if err != nil || result.IsError {
			return errors.New("MCP health failed")
		}
		var h struct {
			CallerClass string `json:"caller_class"`
			PID         int    `json:"daemon_pid"`
			Store       struct {
				Wired         bool `json:"wired"`
				SchemaVersion int  `json:"schema_version"`
			} `json:"store"`
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil || json.Unmarshal(raw, &h) != nil || h.CallerClass != []string{"remote_ai", "local_mcp"}[i] || h.PID != p.pid || !h.Store.Wired || h.Store.SchemaVersion <= 0 {
			return errors.New("MCP caller or runtime store health mismatch")
		}
	}
	r.pass("bridge_bearer_and_local_classification_runtime_store_health")
	fullSchemas, names, err := schemas(ctx, remote)
	if err != nil {
		return err
	}
	r.Tools["full_remote_ai"] = names
	if err := r.recordRegistry("full_remote_ai", fullSchemas); err != nil {
		return err
	}
	localSchemas, names, err := schemas(ctx, local)
	if err != nil {
		return err
	}
	r.Tools["full_local"] = names
	if err := r.recordRegistry("full_local", localSchemas); err != nil {
		return err
	}
	for _, name := range []string{"approval_decide", "approvals_pending", "events_wait"} {
		definition, ok := fullSchemas[name].(map[string]any)
		if !ok {
			return errors.New("remote UI tool definition missing")
		}
		meta, _ := definition["_meta"].(map[string]any)
		ui, _ := meta["ui"].(map[string]any)
		if !reflect.DeepEqual(ui["visibility"], []any{"app"}) || contains(r.Tools["full_local"], name) {
			return errors.New("UI-only discovery boundary mismatch")
		}
	}
	r.pass("approval_and_runtime_wait_app_only_discovery_metadata")
	for _, name := range []string{"read", "write", "edit", "bash", "grep", "find", "ls", "health", "computer_start", "browser_start", "agent_start", "project_list"} {
		if !contains(r.Tools["full_remote_ai"], name) {
			return fmt.Errorf("required tool absent: %s", name)
		}
	}
	if contains(r.Tools["full_remote_ai"], "list") {
		return errors.New("legacy native file list alias exposed")
	}
	r.pass("tools_list_full_native_pi_seven")
	fixture := filepath.Join(p.root, "oracle.txt")
	requests := map[string]map[string]any{
		"read":  {"path": fixture},
		"write": {"path": fixture, "content": "alpha\n"},
		"edit":  {"path": fixture, "edits": []map[string]string{{"oldText": "alpha", "newText": "beta"}}},
		"bash":  {"command": "uname -s", "cwd": p.root},
		"grep":  {"pattern": "alpha", "path": p.root},
		"find":  {"pattern": "*.txt", "path": p.root},
		"ls":    {"path": p.root},
	}
	for _, tc := range []struct {
		session *mcp.ClientSession
		reason  string
	}{{remote, "native_files_trusted_principal_required"}, {local, "native_files_grant_required"}} {
		for _, name := range []string{"read", "write", "edit", "grep", "find", "ls"} {
			if err := refusal(ctx, tc.session, name, requests[name], tc.reason); err != nil {
				return err
			}
		}
	}
	if err := shellRefusal(ctx, remote, requests["bash"], "native_shell_trusted_principal_required"); err != nil {
		return err
	}
	if err := shellRefusal(ctx, local, requests["bash"], "native_shell_grant_required"); err != nil {
		return err
	}
	if _, err := os.Stat(fixture); !os.IsNotExist(err) {
		return errors.New("denied write changed filesystem")
	}
	r.pass("native_pi_tools_default_denied_both_classes")
	status, err := daemon.NativeFileAccess(ctx, p.control, daemon.NativeFileAccessRequest{Action: "grant", CallerClass: daemon.CallerRemoteAI})
	if err == nil || !strings.Contains(err.Error(), "signed_owner_app_required") || !status.Wired || len(status.Grants) != 0 {
		return errors.New("control socket unexpectedly granted Native Files trust")
	}
	r.pass("native_files_control_socket_cannot_grant")
	computerResult, err := remote.CallTool(ctx, &mcp.CallToolParams{Name: "computer_start", Arguments: map[string]any{"session_id": "ses_acceptance", "target_display_id": "main", "input": false, "idempotency_key": "offline-negative"}})
	if err != nil {
		return errors.New("computer negative transport failed")
	}
	computerOut, err := decode(computerResult)
	if err != nil || !computerResult.IsError || computerOut.Error == nil || !contains([]string{"engine_unavailable", "daemon_tcc_unsafe"}, computerOut.Error.Reason) {
		return errors.New("computer did not fail closed without App")
	}
	r.Checks = append(r.Checks, check{"computer_start_fail_closed_without_app_no_capture_or_input", "PASS", computerOut.Error.Reason})
	if err := computerOwnership(ctx, p, remote, local, r); err != nil {
		return err
	}
	if err := refusal(ctx, remote, "browser_start", map[string]any{"session_id": ""}, "invalid_params"); err != nil {
		return err
	}
	if err := refusal(ctx, remote, "browser_status", map[string]any{"session_id": "ses_acceptance", "browser_session_id": "legacy-browser-id"}, "session_not_owned", "invalid_params"); err != nil {
		return err
	}
	r.pass("browser_missing_session_and_legacy_id_refused_no_launch")
	if err := bridge(ctx, p, r); err != nil {
		return err
	}
	if _, err := daemon.NativeFileAccess(ctx, p.control, daemon.NativeFileAccessRequest{Action: "revoke", CallerClass: daemon.CallerRemoteAI}); err == nil || !strings.Contains(err.Error(), "grant_not_found") {
		return errors.New("empty emergency revocation returned unexpected state")
	}
	r.pass("native_files_empty_emergency_revoke_fails_closed")
	if err := audit(ctx, p.db, r); err != nil {
		return err
	}
	oldToken := p.token
	// No trust is staged: restart must remain denied while rotating the bearer.
	_ = remote.Close()
	_ = local.Close()
	if err := p.stop(); err != nil {
		return err
	}
	p, err = start(ctx, binary, p.root, "run", launchd)
	if err != nil {
		return err
	}
	if p.token == oldToken {
		return errors.New("restart bearer did not rotate")
	}
	restarted, err := connect(ctx, p.socket, p.token)
	if err != nil {
		return errors.New("restarted MCP initialize failed")
	}
	defer restarted.Close()
	if err := refusal(ctx, restarted, "read", requests["read"], "native_files_trusted_principal_required"); err != nil {
		return err
	}
	if stale, err := connect(ctx, p.socket, oldToken); err == nil {
		_ = stale.Close()
		return errors.New("old bearer accepted after restart")
	}
	r.pass("restart_remains_denied_rotates_bearer_and_rejects_old_bearer")
	_ = restarted.Close()
	if err := p.stop(); err != nil {
		return err
	}
	if compare {
		files, err := start(ctx, binary, filepath.Join(base, "files"), "files-only", launchd)
		if err != nil {
			return err
		}
		defer func() {
			if err := files.stop(); err != nil {
				ret = err
			}
		}()
		session, err := connect(ctx, files.socket, files.token)
		if err != nil {
			return errors.New("files-only initialize failed")
		}
		defer session.Close()
		fileSchemas, names, err := schemas(ctx, session)
		if err != nil {
			return err
		}
		r.Tools["files_only_remote_ai"] = names
		if err := r.recordRegistry("files_only_remote_ai", fileSchemas); err != nil {
			return err
		}
		if !reflect.DeepEqual(names, []string{"edit", "find", "grep", "health", "ls", "read", "write"}) {
			return errors.New("files-only unexpected tool exposure")
		}
		for _, name := range []string{"read", "write", "edit", "grep", "find", "ls"} {
			if !reflect.DeepEqual(fullSchemas[name], fileSchemas[name]) {
				return fmt.Errorf("native tool schema mismatch: %s", name)
			}
		}
		r.pass("files_only_full_native_input_output_schema_compatibility")
	}
	return nil
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

type authTransport struct {
	base  *http.Transport
	token string
}

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if t.token != "" {
		r.Header.Set("Authorization", "Bearer "+t.token)
	}
	return t.base.RoundTrip(r)
}
func connect(ctx context.Context, socket, token string) (*mcp.ClientSession, error) {
	transport := &http.Transport{DisableCompression: true, DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	client := mcp.NewClient(&mcp.Implementation{Name: "codebridge-unified-acceptance", Version: "1"}, nil)
	return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: "http://localhost/mcp", HTTPClient: &http.Client{Transport: authTransport{transport, token}, Timeout: 10 * time.Second}}, nil)
}
func (r *report) recordRegistry(class string, definitions map[string]any) error {
	fingerprints := make(map[string]string, len(definitions))
	for name, definition := range definitions {
		raw, err := json.Marshal(definition)
		if err != nil {
			return errors.New("registry fingerprint encoding failed")
		}
		fingerprints[name] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	r.RegistrySHA256[class] = fingerprints
	return nil
}

func schemas(ctx context.Context, session *mcp.ClientSession) (map[string]any, []string, error) {
	result := map[string]any{}
	var names []string
	cursor := ""
	for {
		page, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, nil, errors.New("MCP tools/list failed")
		}
		for _, tool := range page.Tools {
			names = append(names, tool.Name)
			raw, err := json.Marshal(tool)
			if err != nil {
				return nil, nil, errors.New("tool schema encoding failed")
			}
			var normalized any
			if json.Unmarshal(raw, &normalized) != nil {
				return nil, nil, errors.New("tool schema decoding failed")
			}
			result[tool.Name] = normalized
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	sort.Strings(names)
	return result, names, nil
}

type outputError struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
}
type output struct {
	Read struct {
		Content string `json:"content"`
		Digest  string `json:"digest"`
	} `json:"read"`
	Mutation struct {
		Committed      bool   `json:"committed"`
		Digest         string `json:"digest"`
		PreviousDigest string `json:"previous_digest"`
	} `json:"mutation"`
	List struct {
		Entries []struct {
			Name string `json:"name"`
		} `json:"entries"`
	} `json:"list"`
	Error *outputError `json:"error"`
}

func decode(result *mcp.CallToolResult) (output, error) {
	var out output
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return out, errors.New("tool output encoding failed")
	}
	if result.StructuredContent == nil {
		for _, c := range result.Content {
			if text, ok := c.(*mcp.TextContent); ok {
				raw = []byte(text.Text)
				break
			}
		}
	}
	decodeErr := json.Unmarshal(raw, &out)
	if result.IsError && out.Error == nil {
		// The generic SDK handler may discard typed output when its callback
		// returns an error. Accept only the broker's fixed error grammar; never
		// turn arbitrary text or a transport failure into a successful refusal.
		for _, content := range result.Content {
			text, ok := content.(*mcp.TextContent)
			if !ok {
				continue
			}
			message := strings.TrimPrefix(text.Text, "computer error ")
			if message == text.Text {
				message = strings.TrimPrefix(text.Text, "computer ")
			}
			if message == text.Text {
				continue
			}
			category, reason, ok := strings.Cut(message, ": ")
			fields := strings.Fields(reason)
			if ok && len(fields) > 0 && contains([]string{"unavailable", "permission_denied", "invalid_state", "invalid_input"}, category) {
				out.Error = &outputError{Category: category, Reason: fields[0]}
				return out, nil
			}
		}
	}
	if decodeErr != nil {
		return out, errors.New("tool output decoding failed")
	}
	return out, nil
}
func tool(ctx context.Context, s *mcp.ClientSession, name string, args map[string]any) (output, error) {
	result, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return output{}, fmt.Errorf("tool transport failed: %s", name)
	}
	out, err := decode(result)
	if err != nil {
		return out, err
	}
	if result.IsError || out.Error != nil {
		return out, fmt.Errorf("tool unexpectedly refused: %s", name)
	}
	return out, nil
}
func refusal(ctx context.Context, s *mcp.ClientSession, name string, args map[string]any, reasons ...string) error {
	result, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return fmt.Errorf("refusal transport failed: %s", name)
	}
	out, err := decode(result)
	if err != nil || !result.IsError || out.Error == nil || !contains(reasons, out.Error.Reason) {
		return fmt.Errorf("expected refusal missing: %s", name)
	}
	return nil
}

func shellRefusal(ctx context.Context, s *mcp.ClientSession, args map[string]any, reasons ...string) error {
	result, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "bash", Arguments: args})
	if err != nil {
		return errors.New("bash refusal transport failed")
	}
	var out struct {
		Error string `json:"error"`
	}
	raw, encodeErr := json.Marshal(result.StructuredContent)
	if encodeErr != nil || json.Unmarshal(raw, &out) != nil || !result.IsError || !contains(reasons, out.Error) {
		return errors.New("expected bash refusal missing")
	}
	return nil
}

func bridge(ctx context.Context, p *process, r *report) error {
	c, err := hostipc.Dial(ctx, hostipc.ClientOptions{SocketPath: p.host, Role: hostipc.RoleDiagnostics, AppVersion: "isolated-acceptance", Timeout: 5 * time.Second})
	if err != nil {
		return errors.New("host IPC diagnostics handshake failed")
	}
	defer c.Close()
	var health struct {
		PID    int `json:"pid"`
		Caller struct {
			Role              string `json:"role"`
			SignatureVerified bool   `json:"signature_verified"`
		} `json:"caller"`
		Listeners struct {
			TCP int `json:"tcp_listeners"`
		} `json:"listeners"`
		Tunnel struct {
			Configured bool `json:"configured"`
		} `json:"tunnel"`
		Store map[string]any `json:"store"`
		TCC   *struct {
			Safe   bool `json:"safe"`
			Screen bool `json:"screen_preflight_granted"`
			AX     bool `json:"ax_trusted"`
			Listen bool `json:"listen_preflight_granted"`
		} `json:"computer_tcc"`
	}
	if err := c.Call(ctx, hostipc.MethodHealth, map[string]any{}, &health); err != nil {
		return errors.New("host IPC health failed")
	}
	if health.TCC != nil {
		r.ComputerTCC = map[string]bool{"safe": health.TCC.Safe, "screen_preflight_granted": health.TCC.Screen, "ax_trusted": health.TCC.AX, "listen_preflight_granted": health.TCC.Listen}
	}
	if health.PID <= 0 || health.Caller.Role != "diagnostics" || health.Caller.SignatureVerified || health.Listeners.TCP != 0 || health.Tunnel.Configured {
		return errors.New("host IPC isolation metadata mismatch")
	}
	p.pid = health.PID
	if p.launchd {
		parent, err := exec.CommandContext(ctx, "/bin/ps", "-o", "ppid=", "-p", fmt.Sprint(health.PID)).Output()
		if err != nil || strings.TrimSpace(string(parent)) != "1" {
			return errors.New("launchd daemon PPID is not 1")
		}
		r.pass("launchd_daemon_ppid_1")
	}
	r.pass("host_ipc_handshake_health_diagnostics_private_unix_no_tunnel")
	for _, method := range []string{hostipc.MethodRuntimeHealth, hostipc.MethodRuntimeCommand} {
		params := map[string]any{}
		if method == hostipc.MethodRuntimeCommand {
			params = map[string]any{"command": "ping", "args": map[string]any{}}
		}
		if err := c.Call(ctx, method, params, nil); err == nil || err.Code != hostipc.CodeRoleForbidden {
			return errors.New("host IPC runtime role boundary failed")
		}
	}
	r.pass("runtime_health_and_actual_runtime_command_diagnostics_role_forbidden")
	return nil
}

// computerOwnership seeds only the disposable SQLite store. The real daemon
// serves every operation over Unix MCP without an App or Computer grants.
func computerOwnership(ctx context.Context, p *process, remote, local *mcp.ClientSession, r *report) error {
	store, err := daemon.OpenRuntimeStore(p.db)
	if err != nil {
		return errors.New("isolated Computer fixture store unavailable")
	}
	defer store.Close()
	broker, ok := store.(daemon.ComputerBrokerStore)
	if !ok {
		return errors.New("isolated Computer fixture port unavailable")
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p.db)+"?mode=ro")
	if err != nil {
		return errors.New("isolated Computer journal oracle unavailable")
	}
	defer db.Close()
	journal := func() (int, error) {
		var count int
		err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE kind LIKE 'computer.%'").Scan(&count)
		return count, err
	}
	runtimeStore, err := runtime.Open(p.db)
	if err != nil {
		return errors.New("isolated Computer parent store unavailable")
	}
	defer runtimeStore.Close()
	clients := []*mcp.ClientSession{remote, local}
	for i, class := range []daemon.CallerClass{daemon.CallerRemoteAI, daemon.CallerLocalMCP} {
		parent := fmt.Sprintf("ses_computer_smoke_%d", i)
		id := fmt.Sprintf("cmp_computer_smoke_%d", i)
		principalID := ""
		if class == daemon.CallerLocalMCP {
			principalID = fmt.Sprintf("uid:%d:local_mcp", os.Getuid())
		}
		now := time.Now().UTC()
		if err := runtimeStore.Update(func(tx *runtime.Tx) error {
			return tx.PutSession(runtime.Session{
				ID: parent, CallerClass: runtime.CallerClass(class), PrincipalID: principalID,
				Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now,
			})
		}); err != nil {
			return errors.New("isolated Computer parent creation failed")
		}
		_, err := broker.CreateComputerSession(daemon.ComputerSessionSpec{
			ID: id, SessionID: parent, Target: "display:main", CanObserve: true,
			LeaseHolder: "caller:" + string(class), LeaseExpires: time.Now().Add(time.Minute),
		})
		if err != nil {
			return errors.New("isolated Computer session creation failed")
		}
		before, err := broker.GetComputerSession(id)
		if err != nil {
			return errors.New("isolated Computer persisted snapshot unavailable")
		}
		count, err := journal()
		if err != nil {
			return errors.New("isolated Computer journal read failed")
		}
		for _, name := range []string{"computer_status", "computer_stop", "computer_observe", "computer_action"} {
			args := map[string]any{"computer_session_id": id}
			if name == "computer_stop" {
				args["idempotency_key"] = "foreign-stop"
			}
			if name == "computer_action" {
				args["frame_id"] = "frm_foreign"
				args["actions"] = []map[string]any{{"kind": "wait", "duration_ms": 1}}
			}
			result, err := clients[1-i].CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil {
				return errors.New("computer foreign operation transport failed")
			}
			out, err := decode(result)
			if err != nil || !result.IsError || out.Error == nil || out.Error.Category != "permission_denied" || out.Error.Reason != "session_not_owned" {
				return fmt.Errorf("computer foreign ownership refusal failed: %s", name)
			}
			after, err := broker.GetComputerSession(id)
			afterCount, journalErr := journal()
			if err != nil || journalErr != nil || !reflect.DeepEqual(before, after) || count != afterCount {
				return errors.New("computer foreign operation changed SQLite state or journal")
			}
		}
		if class == daemon.CallerLocalMCP {
			for _, name := range []string{"computer_status", "computer_stop", "computer_status"} {
				args := map[string]any{"computer_session_id": id}
				if name == "computer_stop" {
					args["idempotency_key"] = "owner-stop"
				}
				if _, err := tool(ctx, clients[i], name, args); err != nil {
					return err
				}
			}
		} else if _, err := broker.CloseComputerSession(id); err != nil {
			return errors.New("isolated remote Computer fixture cleanup failed")
		}
		closed, err := broker.GetComputerSession(id)
		if err != nil || closed.State != "closed" || closed.ControllerKind != "none" {
			return errors.New("computer owner stop did not persist terminal state")
		}
	}
	r.pass("computer_foreign_and_unconfigured_principals_four_operations_denied_sqlite_unchanged")
	r.pass("computer_local_owner_status_stop_terminal_status_without_app_or_grants")
	return nil
}

func audit(ctx context.Context, path string, r *report) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return errors.New("isolated read-only audit database unavailable")
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "SELECT kind, source, payload FROM events WHERE stream = 'system' AND kind LIKE 'native_file.%' ORDER BY pos")
	if err != nil {
		return errors.New("isolated audit query failed")
	}
	defer rows.Close()
	r.Audit = map[string]int{}
	for rows.Next() {
		var kind, source, payload string
		if rows.Scan(&kind, &source, &payload) != nil {
			return errors.New("audit scan failed")
		}
		var ev daemon.NativeFileAudit
		if json.Unmarshal([]byte(payload), &ev) != nil || source != "system" || ev.Operation == "" {
			return errors.New("audit event metadata invalid")
		}
		if ev.CallerClass != daemon.CallerRemoteAI && ev.CallerClass != daemon.CallerLocalMCP {
			return errors.New("audit caller class invalid")
		}
		r.Audit[kind]++
		r.Audit[ev.Operation+"."+ev.Phase]++
	}
	if rows.Err() != nil {
		return errors.New("audit read failed")
	}
	for _, phase := range []string{"request", "denied"} {
		if r.Audit["native_file."+phase] == 0 {
			return fmt.Errorf("required audit phase absent: %s", phase)
		}
	}
	for _, operation := range []string{"read", "write", "edit", "grep", "find", "ls"} {
		if r.Audit[operation+".request"] == 0 || r.Audit[operation+".denied"] == 0 {
			return fmt.Errorf("required denied audit operation absent: %s", operation)
		}
	}
	if r.Audit["grant.denied"] == 0 {
		return errors.New("blocked control-socket grant audit absent")
	}
	shellRows, err := db.QueryContext(ctx, "SELECT kind, source, payload FROM events WHERE stream = 'system' AND kind LIKE 'native_shell.%' ORDER BY pos")
	if err != nil {
		return errors.New("isolated native shell audit query failed")
	}
	defer shellRows.Close()
	for shellRows.Next() {
		var kind, source, payload string
		if shellRows.Scan(&kind, &source, &payload) != nil {
			return errors.New("native shell audit scan failed")
		}
		var ev daemon.NativeShellAudit
		if json.Unmarshal([]byte(payload), &ev) != nil || source != "system" || ev.Operation != "bash" {
			return errors.New("native shell audit event metadata invalid")
		}
		if ev.CallerClass != daemon.CallerRemoteAI && ev.CallerClass != daemon.CallerLocalMCP {
			return errors.New("native shell audit caller class invalid")
		}
		r.Audit[kind]++
		r.Audit[ev.Operation+"."+ev.Phase]++
	}
	if shellRows.Err() != nil || r.Audit["native_shell.request"] == 0 || r.Audit["native_shell.denied"] == 0 || r.Audit["bash.request"] == 0 || r.Audit["bash.denied"] == 0 {
		return errors.New("required native shell denial audit absent")
	}
	r.pass("sqlite_read_only_system_native_file_and_shell_audit_metadata")
	return nil
}

type process struct {
	root, socket, host, control, db, token string
	cmd                                    *exec.Cmd
	done                                   chan error
	launchd                                bool
	label, domain                          string
	pid                                    int
	stopped                                bool
}

func start(ctx context.Context, binary, root, mode string, launchd bool) (*process, error) {
	p := &process{root: root, launchd: launchd}
	run := filepath.Join(root, "run")
	p.socket = filepath.Join(run, "mcp.sock")
	p.host = filepath.Join(run, "hostipc.sock")
	p.control = filepath.Join(run, "files-control.sock")
	p.db = filepath.Join(root, "runtime.db")
	// Keep HOME beside, not beneath, either service data dir: files-only
	// correctly refuses a data root containing the default legacy store.
	home := filepath.Join(filepath.Dir(root), "home")
	if os.MkdirAll(run, 0700) != nil || os.MkdirAll(home, 0700) != nil {
		return nil, errors.New("private instance directory unavailable")
	}
	args := []string{mode, "-data-dir", root, "-run-dir", run, "-runtime-db", p.db, "-mcp-socket", p.socket}
	tokenFile := filepath.Join(run, "tunnel-token")
	if mode == "run" {
		args = append(args, "-host-socket", p.host, "-log", filepath.Join(root, "daemon.log"), "-tunnel=false", "-tunnel-token-file", tokenFile, "-tunnel-health-socket", filepath.Join(run, "tunnel.sock"), "-app-team-id=", "-app-bundle-id=", "-phase0-debug=false", "-widget-spike=false", "-browser-policy=ask")
	} else {
		args = append(args, "-log-file", filepath.Join(root, "daemon.log"), "-enable-tunnel=false")
	}
	environment := []string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR=" + root, "LANG=C"}
	if launchd {
		p.domain = fmt.Sprintf("gui/%d", os.Getuid())
		p.label = fmt.Sprintf("com.codebridge.unified-acceptance.%d.%d", os.Getpid(), time.Now().UnixNano())
		plist := filepath.Join(root, "acceptance.plist")
		var b bytes.Buffer
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>Label</key><string>`)
		_ = xml.EscapeText(&b, []byte(p.label))
		b.WriteString(`</string><key>ProgramArguments</key><array>`)
		// env -i prevents inheritance from launchd's global environment as well
		// as the invoking shell. env execs the daemon, preserving launchd PPID 1.
		launchArgs := append([]string{"/usr/bin/env", "-i"}, environment...)
		launchArgs = append(launchArgs, binary)
		launchArgs = append(launchArgs, args...)
		for _, arg := range launchArgs {
			b.WriteString("<string>")
			_ = xml.EscapeText(&b, []byte(arg))
			b.WriteString("</string>")
		}
		b.WriteString(`</array><key>EnvironmentVariables</key><dict>`)
		for _, env := range environment {
			key, value, _ := strings.Cut(env, "=")
			b.WriteString("<key>")
			_ = xml.EscapeText(&b, []byte(key))
			b.WriteString("</key><string>")
			_ = xml.EscapeText(&b, []byte(value))
			b.WriteString("</string>")
		}
		b.WriteString(`</dict><key>RunAtLoad</key><true/><key>KeepAlive</key><false/><key>StandardOutPath</key><string>`)
		_ = xml.EscapeText(&b, []byte(filepath.Join(root, "stdout.log")))
		b.WriteString(`</string><key>StandardErrorPath</key><string>`)
		_ = xml.EscapeText(&b, []byte(filepath.Join(root, "stderr.log")))
		b.WriteString(`</string></dict></plist>`)
		if os.WriteFile(plist, b.Bytes(), 0600) != nil {
			return nil, errors.New("temporary launchd plist write failed")
		}
		if exec.CommandContext(ctx, "/bin/launchctl", "bootstrap", p.domain, plist).Run() != nil {
			return nil, errors.New("isolated launchd bootstrap failed")
		}
	} else {
		p.cmd = exec.Command(binary, args...)
		p.cmd.Env = environment
		// Output is intentionally discarded; private daemon logs remain in the temp root.
		if p.cmd.Start() != nil {
			return nil, errors.New("isolated daemon process start failed")
		}
		p.pid = p.cmd.Process.Pid
		p.done = make(chan error, 1)
		go func() { p.done <- p.cmd.Wait() }()
	}
	ready := time.NewTimer(20 * time.Second)
	defer ready.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = p.stop()
			return nil, errors.New("acceptance deadline during daemon startup")
		case <-ready.C:
			_ = p.stop()
			return nil, errors.New("isolated daemon startup timed out")
		case <-p.done:
			p.stopped = true
			return nil, errors.New("isolated daemon exited during startup")
		case <-tick.C:
			if fi, err := os.Stat(p.socket); err != nil || fi.Mode()&os.ModeSocket == 0 {
				continue
			}
			token, err := daemon.ReadTokenFile(tokenFile)
			if err != nil || token == "" {
				continue
			}
			p.token = token
			if mode == "run" {
				if _, err := os.Stat(p.host); err != nil {
					continue
				}
			}
			controlCtx, cancel := context.WithTimeout(ctx, time.Second)
			status, err := daemon.NativeFileAccess(controlCtx, p.control, daemon.NativeFileAccessRequest{Action: "status"})
			cancel()
			if err != nil || !status.Wired || status.DaemonPID <= 0 {
				continue
			}
			p.pid = status.DaemonPID
			for _, path := range []string{p.socket, p.control, tokenFile} {
				fi, err := os.Stat(path)
				if err != nil || fi.Mode().Perm() != 0600 {
					_ = p.stop()
					return nil, errors.New("private socket or bearer file mode mismatch")
				}
			}
			return p, nil
		}
	}
}
func (p *process) stop() error {
	if p.stopped {
		return nil
	}
	p.stopped = true
	if p.launchd {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if exec.CommandContext(ctx, "/bin/launchctl", "bootout", p.domain+"/"+p.label).Run() != nil {
			return errors.New("isolated launchd bootout failed")
		}
		if p.pid > 0 {
			for syscall.Kill(p.pid, 0) == nil {
				select {
				case <-ctx.Done():
					return errors.New("launchd daemon did not terminate")
				case <-time.After(50 * time.Millisecond):
				}
			}
		}
		return nil
	}
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
		return nil
	case <-time.After(8 * time.Second):
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
			return nil
		case <-time.After(3 * time.Second):
			return errors.New("isolated daemon could not be reaped")
		}
	}
}
