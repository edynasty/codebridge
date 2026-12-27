package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
	"strings"
)

type projectRegisterInput struct {
	HostID         string             `json:"host_id,omitempty"`
	ProjectID      string             `json:"project_id,omitempty"`
	Name           string             `json:"name"`
	Roots          []projectRootInput `json:"roots"`
	SensitivePaths []string           `json:"sensitive_paths,omitempty"`
}
type projectRootInput struct {
	Path     string `json:"path"`
	Writable bool   `json:"writable"`
}
type sessionOpenInput struct {
	HostID      string `json:"host_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	ProjectID   string `json:"project_id"`
	Title       string `json:"title,omitempty"`
	CallerClass string `json:"caller_class"`
	PrincipalID string `json:"-"`
}
type v1ImportInput struct {
	Source    string `json:"source"`
	ProjectID string `json:"project_id"`
	Workspace string `json:"workspace"`
}
type runtimeCommandInput struct {
	Command string          `json:"command"`
	Args    json.RawMessage `json:"args"`
}
type runtimeCommandOutput struct {
	Command string `json:"command"`
	OK      bool   `json:"ok"`
	Detail  any    `json:"detail,omitempty"`
}
type runtimeSetupStore interface {
	RegisterRuntimeProject(context.Context, projectRegisterInput) (map[string]any, error)
	OpenRuntimeSession(context.Context, sessionOpenInput) (map[string]any, error)
	ImportRuntimeV1(context.Context, v1ImportInput, func(string) string) (map[string]any, error)
	ListRuntimeProjects(bool) ([]projectOutput, error)
	GetRuntimeProject(string) (projectOutput, error)
	RenameRuntimeProject(context.Context, string, string) (projectOutput, error)
	ArchiveRuntimeProject(context.Context, string) (projectOutput, error)
	ListRuntimeSessions(string, bool) ([]projectSessionOutput, error)
	ArchiveRuntimeSession(context.Context, string) (projectSessionOutput, error)
}

// runtime.command stays on the frozen app-only method: new typed commands
// register Project/Session and explicitly import V1 history. No shell, model
// permission grant, credential migration or caller-supplied executable exists.
func (d *Daemon) handleRuntimeCommand(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if c == nil || c.Role() != hostipc.RoleApp || !c.SignatureVerified() || !connHasCapability(c, hostipc.CapRuntime) {
		return nil, hostipc.NewError(hostipc.CodeRoleForbidden, "runtime_command_app_only", "runtime.command requires the signed local UI and runtime capability")
	}
	if err := d.verifyAppPeer(c.Peer().PID); err != nil {
		return nil, hostipc.NewError(hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid", "the live peer no longer satisfies the designated requirement")
	}
	if _, ok := d.cfg.Store.(runtimeSetupStore); !ok {
		return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_setup_unwired", "the durable runtime store is not wired")
	}
	var in runtimeCommandInput
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	if in.Command == "principals_list" || in.Command == "model_policy_status" || in.Command == "run_cancel" || in.Command == "browser_delegate_revoke" || in.Command == "browser_grants_status" || in.Command == "browser_grant_revoke" || strings.HasPrefix(in.Command, "trusted_execution_") || strings.HasPrefix(in.Command, "native_files_trust_") || strings.HasPrefix(in.Command, "native_shell_trust_") || strings.HasPrefix(in.Command, "native_computer_trust_") || strings.HasPrefix(in.Command, "dot_") || strings.HasPrefix(in.Command, "message_") {
		if c.Peer().UID != uint32(os.Getuid()) || d.cfg.NativeFilesOnly {
			return nil, hostipc.NewError(hostipc.CodeRoleForbidden, "delegate_operator_required", "delegation control requires the signed same-user operator of the unified daemon")
		}
	}
	if in.Command == "tool_calls_delete" || in.Command == "runs_delete" {
		if c.Peer().UID != uint32(os.Getuid()) {
			return nil, hostipc.NewError(hostipc.CodeRoleForbidden, "delegate_operator_required", "deleting runtime logs requires the signed same-user operator")
		}
	}
	return d.executeRuntimeCommand(ctx, in)
}

func (d *Daemon) executeRuntimeCommand(ctx context.Context, in runtimeCommandInput) (any, *hostipc.Error) {
	store, ok := d.cfg.Store.(runtimeSetupStore)
	if !ok {
		return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_setup_unwired", "the durable runtime store is not wired")
	}
	if d.cfg.NativeFilesOnly {
		return nil, hostipc.NewError(hostipc.CodeRoleForbidden, "delegate_operator_required", "runtime commands are disabled in files-only mode")
	}
	out := runtimeCommandOutput{Command: in.Command, OK: true}
	var err error
	switch in.Command {
	case "model_policy_status":
		var args struct{}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail = d.delegatePolicyStatus()
	case "run_cancel":
		var args delegateCancelInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.cancelDelegateRun(args)
	case "browser_delegate_revoke":
		var args delegateRevokeInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.revokeDelegateGrant(args)
	case "browser_grants_status":
		var args browseGrantsInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.browseGrantsStatus(args)
	case "browser_grant_revoke":
		var args browseGrantRevokeInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.revokeBrowseGrant(args)
	case "run_history":
		args, perr := nativeHistoryParams(in.Args)
		if perr != nil {
			return nil, perr
		}
		detail, perr := d.runNativeHistory(ctx, args)
		if perr != nil {
			return nil, perr
		}
		out.Detail = detail
	case "completion_events":
		args, perr := completionArgs(in.Args)
		if perr != nil {
			return nil, perr
		}
		reader, wired := d.cfg.Store.(runtimeCompletionStore)
		if !wired || d.cfg.NativeFilesOnly {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_completion_unwired", "the durable completion journal is not wired")
		}
		out.Detail, err = reader.RuntimeCompletions(ctx, args, d.redactor.redact)
	case "runs_list":
		var args runtime.RunsListArgs
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		reader, wired := d.cfg.Store.(runtimeInspectorStore)
		if !wired {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_inspector_unwired", "the durable runtime inspector is not wired")
		}
		out.Detail, err = reader.RuntimeRuns(ctx, args, d.redactor.redact)
	case "run_inspect":
		var args runtime.RunInspectArgs
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		reader, wired := d.cfg.Store.(runtimeInspectorStore)
		if !wired {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_inspector_unwired", "the durable runtime inspector is not wired")
		}
		out.Detail, err = reader.RuntimeInspect(ctx, args, d.redactor.redact)
	case "tool_calls_list":
		var args runtime.ToolCallsListArgs
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		if hid := strings.TrimSpace(args.HostID); hid != "" && strings.EqualFold(hid, d.localHostID()) {
			args.IncludeEmptyHost = true
		}
		reader, wired := d.cfg.Store.(runtimeInspectorStore)
		if !wired {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_inspector_unwired", "the durable runtime inspector is not wired")
		}
		out.Detail, err = reader.RuntimeToolCalls(ctx, args, d.redactor.redact)
	case "tool_call_detail":
		var args runtime.ToolCallDetailArgs
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		reader, wired := d.cfg.Store.(runtimeInspectorStore)
		if !wired {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_inspector_unwired", "the durable runtime inspector is not wired")
		}
		out.Detail, err = reader.RuntimeToolCallDetail(ctx, args, d.redactor.redact)
	case "tool_calls_delete":
		var args runtime.ToolCallsDeleteArgs
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		reader, wired := d.cfg.Store.(runtimeInspectorStore)
		if !wired {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_inspector_unwired", "the durable runtime inspector is not wired")
		}
		out.Detail, err = reader.RuntimeDeleteToolCalls(ctx, args)
	case "runs_delete":
		var args runtime.RunsDeleteArgs
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		reader, wired := d.cfg.Store.(runtimeInspectorStore)
		if !wired {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "runtime_inspector_unwired", "the durable runtime inspector is not wired")
		}
		out.Detail, err = reader.RuntimeDeleteRuns(ctx, args)
	case "approval_status":
		var args struct{}
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.approvals.status()
	case "approval_revoke":
		var args approvalRevokeInput
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.approvals.revoke(args)
	case "principals_list":
		var args struct{}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail = map[string]any{"principals": d.configuredPrincipals()}
	case "native_files_trust_status":
		var args struct {
			CallerClass CallerClass `json:"caller_class"`
			PrincipalID string      `json:"principal_id,omitempty"`
		}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.nativeFileTrustStatusFor(args.CallerClass, args.PrincipalID)
	case "native_files_trust_grant":
		var args nativeFileTrustGrantInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.createNativeFileTrust(args)
	case "native_files_trust_revoke":
		var args nativeFileTrustRevokeInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.revokeNativeFileTrust(args.GrantID)
	case "native_shell_trust_status":
		var args struct {
			CallerClass CallerClass `json:"caller_class"`
			PrincipalID string      `json:"principal_id,omitempty"`
		}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.nativeShellTrustStatusFor(args.CallerClass, args.PrincipalID)
	case "native_shell_trust_grant":
		var args nativeShellTrustGrantInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.createNativeShellTrust(args)
	case "native_shell_trust_revoke":
		var args nativeShellTrustRevokeInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.revokeNativeShellTrust(args.GrantID)
	case "native_computer_trust_status":
		var args struct {
			CallerClass CallerClass `json:"caller_class"`
			PrincipalID string      `json:"principal_id,omitempty"`
		}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.nativeComputerTrustStatusFor(args.CallerClass, args.PrincipalID)
	case "native_computer_trust_grant":
		var args nativeComputerTrustGrantInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.createNativeComputerTrust(args)
	case "native_computer_trust_revoke":
		var args struct {
			GrantID string `json:"grant_id"`
		}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.revokeNativeComputerTrust(ctx, args.GrantID)
	case "trusted_execution_status":
		var args struct {
			CallerClass CallerClass `json:"caller_class"`
			PrincipalID string      `json:"principal_id,omitempty"`
		}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.trustedExecutionStatusForPrincipal(args.CallerClass, args.PrincipalID)
	case "trusted_execution_apply":
		var args trustedExecutionApplyInput
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.applyTrustedExecution(args)
	case "trusted_execution_revoke":
		var args struct {
			CallerClass CallerClass `json:"caller_class"`
			PrincipalID string      `json:"principal_id,omitempty"`
		}
		if perr := decodeDelegateParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.revokeTrustedExecutionFor(ctx, args.CallerClass, args.PrincipalID)
	case "ping":
		out.Detail = map[string]string{"status": "ok"}
	case "status":
		out.Detail, err = d.cfg.Store.Stats()
	case "project_register":
		var args projectRegisterInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "project_register must target a specific host")
			case "remote":
				var herr *hostipc.Error
				out.Detail, herr = d.remoteRegisterProject(ctx, targetHost, args)
				if herr != nil {
					return nil, herr
				}
			default:
				d.agentAdmission.Lock()
				var detail map[string]any
				detail, err = store.RegisterRuntimeProject(ctx, args)
				d.agentAdmission.Unlock()
				if err == nil && detail != nil {
					detail["host_id"] = d.localHostID()
				}
				out.Detail = detail
			}
		}
	case "session_open":
		var args struct {
			sessionOpenInput
			TargetPrincipalID string `json:"principal_id,omitempty"`
		}
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "session_open must target a specific host")
			case "remote":
				var herr *hostipc.Error
				out.Detail, herr = d.remoteOpenSession(ctx, targetHost, args.ProjectID, args.Title)
				if herr != nil {
					return nil, herr
				}
			default:
				args.PrincipalID, _, err = d.sessionPrincipalFor(CallerClass(args.CallerClass), args.TargetPrincipalID)
				if err == nil {
					d.agentAdmission.Lock()
					var detail map[string]any
					detail, err = store.OpenRuntimeSession(ctx, args.sessionOpenInput)
					d.agentAdmission.Unlock()
					if err == nil && detail != nil {
						detail["host_id"] = d.localHostID()
					}
					out.Detail = detail
				}
			}
		}
	case "project_list":
		var args projectListInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				out.Detail, err = d.listAllHostProjects(ctx, store, args.IncludeArchived)
			case "remote":
				var projects []projectOutput
				var herr *hostipc.Error
				projects, herr = d.remoteListProjects(ctx, targetHost, args.IncludeArchived)
				if herr != nil {
					return nil, herr
				}
				out.Detail = projects
			default:
				var projects []projectOutput
				projects, err = store.ListRuntimeProjects(args.IncludeArchived)
				if err == nil {
					out.Detail = stampLocalProjects(projects, d.localHostID())
				}
			}
		}
	case "project_get":
		var args projectGetInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "project_get must target a specific host")
			case "remote":
				var proj projectOutput
				var herr *hostipc.Error
				proj, herr = d.remoteGetProject(ctx, targetHost, args.ProjectID)
				if herr != nil {
					return nil, herr
				}
				out.Detail = proj
			default:
				var proj projectOutput
				proj, err = store.GetRuntimeProject(args.ProjectID)
				if err == nil {
					out.Detail = stampLocalProject(proj, d.localHostID())
				}
			}
		}
	case "project_update":
		var args projectManageInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "project_update must target a specific host")
			case "remote":
				var proj projectOutput
				var herr *hostipc.Error
				proj, herr = d.remoteRenameProject(ctx, targetHost, args.ProjectID, args.Name)
				if herr != nil {
					return nil, herr
				}
				out.Detail = proj
			default:
				var proj projectOutput
				proj, err = store.RenameRuntimeProject(ctx, args.ProjectID, args.Name)
				if err == nil {
					out.Detail = stampLocalProject(proj, d.localHostID())
				}
			}
		}
	case "project_archive":
		var args projectManageInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "project_archive must target a specific host")
			case "remote":
				var proj projectOutput
				var herr *hostipc.Error
				proj, herr = d.remoteArchiveProject(ctx, targetHost, args.ProjectID)
				if herr != nil {
					return nil, herr
				}
				out.Detail = proj
			default:
				d.closeLiveSuspendedComputerSessions(ctx, "project_id", args.ProjectID)
				var proj projectOutput
				proj, err = store.ArchiveRuntimeProject(ctx, args.ProjectID)
				if err == nil {
					out.Detail = stampLocalProject(proj, d.localHostID())
				}
			}
		}
	case "session_list":
		var args sessionListInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "session_list must target a specific host")
			case "remote":
				var sessions []projectSessionOutput
				var herr *hostipc.Error
				sessions, herr = d.remoteListSessions(ctx, targetHost, args.ProjectID, args.IncludeArchived)
				if herr != nil {
					return nil, herr
				}
				out.Detail = sessions
			default:
				var sessions []projectSessionOutput
				sessions, err = store.ListRuntimeSessions(args.ProjectID, args.IncludeArchived)
				if err == nil {
					out.Detail = stampLocalSessions(sessions, d.localHostID())
				}
			}
		}
	case "session_archive":
		var args sessionManageInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "session_archive must target a specific host")
			case "remote":
				var sess projectSessionOutput
				var herr *hostipc.Error
				sess, herr = d.remoteArchiveSession(ctx, targetHost, args.SessionID)
				if herr != nil {
					return nil, herr
				}
				out.Detail = sess
			default:
				d.closeLiveSuspendedComputerSessions(ctx, "session_id", args.SessionID)
				var sess projectSessionOutput
				sess, err = store.ArchiveRuntimeSession(ctx, args.SessionID)
				if err == nil {
					out.Detail = stampLocalSession(sess, d.localHostID())
				}
			}
		}
	case "fs_browse":
		var args fsBrowseInput
		if len(in.Args) > 0 {
			err = json.Unmarshal(in.Args, &args)
		}
		if err == nil {
			targetHost, mode := d.resolveProjectTargetHost(args.HostID)
			switch mode {
			case "all":
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_id_required", "fs_browse must target a specific host")
			case "remote":
				var browsed fsBrowseOutput
				var herr *hostipc.Error
				browsed, herr = d.remoteBrowseDirectories(ctx, targetHost, args)
				if herr != nil {
					return nil, herr
				}
				out.Detail = browsed
			default:
				out.Detail, err = d.localBrowseDirectories(ctx, args)
			}
		}
	case "message_dispatch":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args dotSendInput
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.mcpEvents.dispatchDotMessage(ctx, args, "codebridge_app")
	case "message_list":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args runtime.DotMessageListArgs
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		var msgs []runtime.DotMessage
		msgs, err = d.mcpEvents.store.ListDotMessages(ctx, args)
		if err == nil {
			if msgs == nil {
				msgs = []runtime.DotMessage{}
			}
			var latest int64
			for _, msg := range msgs {
				if msg.Seq > latest {
					latest = msg.Seq
				}
			}
			out.Detail = dotInboxOutput{Messages: msgs, LatestSeq: latest}
		}
	case "message_subscriptions":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args dotSubscriptionsInput
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		var views []runtime.MCPEventSubscriptionView
		views, err = d.mcpEvents.listSubscriptions(ctx, args.IncludeExpired)
		if err == nil {
			out.Detail = dotSubscriptionsOutput{Subscriptions: views}
		}
	case "message_subscription_delete":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args struct {
			SubscriptionID string `json:"subscription_id"`
		}
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		subID := strings.TrimSpace(args.SubscriptionID)
		if subID == "" {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "message_subscription_id_required", "subscription_id is required")
		}
		var deleted bool
		deleted, err = d.mcpEvents.store.DeleteMCPEventSubscription(ctx, "", subID)
		if err == nil {
			out.Detail = map[string]any{"subscription_id": subID, "deleted": deleted}
		}
	case "message_channel_clear":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args struct {
			Channel string `json:"channel"`
		}
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		ch := strings.TrimSpace(args.Channel)
		if ch == "" {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "message_channel_required", "channel is required")
		}
		var deletedCount int64
		deletedCount, err = d.mcpEvents.store.ClearDotMessagesByChannel(ctx, ch)
		if err == nil {
			out.Detail = map[string]any{"channel": ch, "deleted_count": deletedCount}
		}
	case "message_webhooks_list":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var webhooks []MessageWebhookView
		webhooks, err = d.mcpEvents.listStaticWebhooks()
		if err == nil {
			out.Detail = map[string]any{"webhooks": webhooks}
		}
	case "message_webhook_upsert":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args MessageWebhookUpsertInput
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		out.Detail, err = d.mcpEvents.upsertStaticWebhook(args)
	case "message_webhook_delete":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args struct {
			WebhookID string `json:"webhook_id"`
		}
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		whID := strings.TrimSpace(args.WebhookID)
		if whID == "" {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "webhook_id_required", "webhook_id is required")
		}
		var deleted bool
		deleted, err = d.mcpEvents.deleteStaticWebhook(whID)
		if err == nil {
			out.Detail = map[string]any{"webhook_id": whID, "deleted": deleted}
		}
	case "message_webhook_test":
		if d.mcpEvents == nil {
			return nil, hostipc.NewError(hostipc.CodeUnsupported, "host_messages_unwired", "MCP Events / host messaging is not wired")
		}
		var args struct {
			WebhookID string `json:"webhook_id"`
		}
		if perr := hostipc.DecodeParams(in.Args, &args); perr != nil {
			return nil, perr
		}
		whID := strings.TrimSpace(args.WebhookID)
		if whID == "" {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "webhook_id_required", "webhook_id is required")
		}
		out.Detail, err = d.mcpEvents.testStaticWebhook(ctx, whID)
	case "import_v1":
		var args v1ImportInput
		if err = json.Unmarshal(in.Args, &args); err == nil {
			d.agentAdmission.Lock()
			out.Detail, err = store.ImportRuntimeV1(ctx, args, d.redactor.redact)
			d.agentAdmission.Unlock()
		}
	default:
		err = errors.New("unsupported runtime command")
	}
	if err != nil {
		if in.Command == "run_cancel" || in.Command == "browser_delegate_revoke" || in.Command == "browser_grants_status" || in.Command == "browser_grant_revoke" {
			if errors.Is(err, runtime.ErrRunConflict) || errors.Is(err, runtime.ErrNotFound) {
				return nil, hostipc.NewError(hostipc.CodeRoleForbidden, "delegate_control_refused", "the role or original grant is not eligible for this operator action")
			}
			return nil, hostipc.NewError(hostipc.CodeInternal, "delegate_control_failed", "delegation state or cleanup could not be confirmed; refresh before any further action")
		}
		if in.Command == "completion_events" {
			if errors.Is(err, runtime.ErrCompletionStore) {
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_completion_store_mismatch", "the completion cursor belongs to a different store")
			}
			if errors.Is(err, runtime.ErrCompletionCursor) {
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_completion_cursor_invalid", "the completion cursor or limit is invalid")
			}
			return nil, hostipc.NewError(hostipc.CodeInternal, "runtime_completion_failed", "the durable completion journal could not be read")
		}
		if in.Command == "runs_list" || in.Command == "run_inspect" || in.Command == "runs_delete" || in.Command == "tool_calls_list" || in.Command == "tool_call_detail" || in.Command == "tool_calls_delete" {
			if errors.Is(err, runtime.ErrRunConflict) {
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_run_active", "active runs cannot be deleted while queued or running")
			}
			if errors.Is(err, runtime.ErrInspectorCursor) || errors.Is(err, runtime.ErrNotFound) {
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_inspector_refused", "the Run, tool call, or pagination cursor is invalid")
			}
			return nil, hostipc.NewError(hostipc.CodeInternal, "runtime_inspector_failed", "the durable runtime view could not be read or updated")
		}
		if in.Command == "approval_status" || in.Command == "approval_revoke" {
			var aerr *approvalError
			if errors.As(err, &aerr) {
				return nil, hostipc.NewError(approvalErrorCode(aerr.category), aerr.reason, aerr.detail)
			}
			return nil, hostipc.NewError(hostipc.CodeInternal, "approval_management_failed", "the durable approval state could not be read or changed")
		}
		if strings.HasPrefix(in.Command, "native_files_trust_") {
			return nil, nativeFileTrustHostError(err)
		}
		if strings.HasPrefix(in.Command, "native_shell_trust_") {
			return nil, nativeShellTrustHostError(err)
		}
		if strings.HasPrefix(in.Command, "native_computer_trust_") {
			return nil, nativeComputerTrustHostError(err)
		}
		if strings.HasPrefix(in.Command, "trusted_execution_") {
			return nil, trustedExecutionHostError(err)
		}
		if strings.HasPrefix(in.Command, "message_") {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "host_message_command_failed", err.Error())
		}
		if in.Command == "project_archive" || in.Command == "session_archive" {
			if errors.Is(err, runtime.ErrRunConflict) {
				if in.Command == "project_archive" {
					return nil, hostipc.NewError(hostipc.CodeInvalidParams, "project_has_active_work", "active runs or computer sessions must be stopped before removing this project")
				}
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "session_has_active_work", "active runs or computer sessions must be stopped before archiving this session")
			}
			if errors.Is(err, runtime.ErrNotFound) {
				return nil, hostipc.NewError(hostipc.CodeInvalidParams, "project_or_session_not_found", "the requested project or session could not be found")
			}
		}
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_command_refused", "the typed runtime command could not be applied")
	}
	return out, nil
}

func (d *Daemon) closeLiveSuspendedComputerSessions(ctx context.Context, column, id string) {
	rsa, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok || rsa == nil || rsa.store == nil {
		return
	}
	ids, err := rsa.store.ListLiveSuspendedComputerSessions(column, id)
	if err != nil || len(ids) == 0 {
		return
	}
	conn := d.engineConn()
	if conn == nil {
		return
	}
	for _, cid := range ids {
		_ = d.engineRequest(ctx, conn, hostipc.MethodComputerCloseSession, hostipc.ComputerCloseSessionParams{ComputerSessionID: cid}, nil)
	}
}
