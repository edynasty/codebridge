package hostipc

// Direction describes who issues a method and who implements it.
//
// The ComputerProvider lives INSIDE CodeBridge.app: the app implements the
// operation requests issued by the daemon. computer.state is the sole reverse
// path: an acknowledged state report, never an input or grant command.
type Direction string

const (
	// AppToDaemon is a request the app/CLI sends and the daemon answers.
	AppToDaemon Direction = "app_to_daemon"
	// DaemonToApp is a request the daemon sends and the app answers.
	DaemonToApp Direction = "daemon_to_app"
	// DaemonToAppNotification is a notification the daemon sends to the app.
	DaemonToAppNotification Direction = "daemon_to_app_notification"
)

// MethodSpec is one row of the frozen Host IPC v1 method table
// (schema/hostipc/v1/methods.json, README.md §6).
type MethodSpec struct {
	Name string
	// Direction is who issues the method.
	Direction Direction
	// Roles lists the connection roles allowed to call (AppToDaemon) or
	// answer (DaemonToApp) it. For DaemonToApp methods this is the receiver
	// set: only an app connection implements the ComputerProvider.
	Roles []Role
	// Implemented is false for methods that are part of the frozen contract
	// but intentionally not available in Phase 0.
	Implemented bool
}

// Method name constants.
const (
	MethodHello           = "host.hello"
	MethodHealth          = "host.health"
	MethodPrepareRestart  = "host.prepare_restart"
	MethodPhase0Probe     = "host.phase0_probe"
	MethodNativeHostSmoke = "host.native_host_smoke"

	MethodComputerDescribe     = "computer.describe"
	MethodComputerTargets      = "computer.targets"
	MethodComputerOpenSession  = "computer.open_session"
	MethodComputerObserve      = "computer.observe"
	MethodComputerAct          = "computer.act"
	MethodComputerControl      = "computer.control"
	MethodComputerCloseSession = "computer.close_session"
	MethodComputerPreviewStart = "computer.preview_start"
	MethodComputerPreviewFrame = "computer.preview_frame"
	MethodComputerPreviewEvent = "computer.preview_event"
	MethodComputerPreviewStop  = "computer.preview_stop"
	MethodComputerState        = "computer.state"

	MethodApprovalPresent  = "approval.present"
	MethodApprovalDecision = "approval.decision"
	MethodApprovalCancel   = "approval.cancel"

	MethodNotifyPost = "notify.post"

	MethodRuntimeHealth  = "runtime.health"
	MethodRuntimeEvents  = "runtime.events"
	MethodRuntimeCommand = "runtime.command"

	// Local credential vault operations (design §7): ONLY the
	// signature-verified local_ui app with an explicit human gesture may call
	// these. The username/password inputs are never MCP inputs and never
	// logged; results are metadata only (never secret material).
	MethodCredentialCreate = "credential.create"
	MethodCredentialUpdate = "credential.update"
	MethodCredentialDelete = "credential.delete"
	MethodCredentialList   = "credential.list"
	MethodBrowserOpenLogin = "browser.open_login"

	// Operator tunnel target (Phase 1): app-only. tunnel.status is the
	// read model for the app's tunnel section; tunnel.configure switches the
	// control-plane tunnel by restarting only the tunnel-client child. Both
	// carry non-secret references only (tunnel id, key-file path).
	MethodTunnelStatus    = "tunnel.status"
	MethodTunnelConfigure = "tunnel.configure"

	// Universal MCP Hub control (Embedded HTTP Hub + Remote Multi-PC Hub link):
	// app-only, requires CapHub and live signature re-verification in every
	// handler. Status responses never carry secrets; hub.token_rotate returns
	// a newly minted Bearer token once for the local operator to copy.
	MethodHubStatus              = "hub.status"
	MethodHubConfigure           = "hub.configure"
	MethodHubDisconnect          = "hub.disconnect"
	MethodHubEmbeddedStatus      = "hub.embedded_status"
	MethodHubEmbeddedConfigure   = "hub.embedded_configure"
	MethodHubEmbeddedPeerEnroll  = "hub.embedded_peer_enroll"
	MethodHubEmbeddedPeerRevoke  = "hub.embedded_peer_revoke"
	MethodHubEmbeddedHostUpdate  = "hub.embedded_host_update"
	MethodHubTokenRotate         = "hub.token_rotate"
	MethodHubCloudflareStatus    = "hub.cloudflare_status"
	MethodHubCloudflareConfigure = "hub.cloudflare_configure"
	MethodHubCloudflareProbe     = "hub.cloudflare_probe"
	MethodHubOAuthClientCreate   = "hub.oauth_client_create"
	MethodHubOAuthClientUpdate   = "hub.oauth_client_update"
	MethodHubOAuthClientDelete   = "hub.oauth_client_delete"
	MethodHubReconnect           = "hub.reconnect"
	MethodHubExportPackage       = "hub.export_package"
)

// methodTable is the single source of truth for method existence, direction and
// role authorization.
//
// Phase 0 implements host.hello/host.health/host.native_host_smoke (plus the
// debug-gated host.phase0_probe and the store-backed runtime.health/
// runtime.events when they are registered). Every other row is part of the
// frozen contract and answers unsupported:
//
//   - host.prepare_restart, runtime.command and approval.decision are served by
//     the daemon in a later phase, so Phase 0 must NOT fake them;
//   - computer.* and approval.present/approval.cancel are daemon -> app
//     requests, so the daemon answers unsupported to a peer that sends them.
var methodTable = []MethodSpec{
	{Name: MethodHello, Direction: AppToDaemon, Roles: []Role{RoleApp, RoleDiagnostics, RoleHarness}, Implemented: true},
	{Name: MethodHealth, Direction: AppToDaemon, Roles: []Role{RoleApp, RoleDiagnostics, RoleHarness}, Implemented: true},
	{Name: MethodNativeHostSmoke, Direction: AppToDaemon, Roles: []Role{RoleApp, RoleDiagnostics, RoleHarness}, Implemented: true},
	{Name: MethodPhase0Probe, Direction: AppToDaemon, Roles: []Role{RoleApp, RoleDiagnostics}, Implemented: false},
	{Name: MethodPrepareRestart, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: false},
	{Name: MethodRuntimeHealth, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: false},
	{Name: MethodRuntimeEvents, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: false},
	{Name: MethodRuntimeCommand, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodApprovalDecision, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerState, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: false},

	// Local credential vault (design §7): app-only, signature re-verified in
	// the handler; the daemon answers unsupported to any other role. Secrets
	// travel one-way app -> daemon and are never returned or logged.
	{Name: MethodCredentialCreate, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodCredentialUpdate, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodCredentialDelete, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodCredentialList, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodBrowserOpenLogin, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},

	// Tunnel target switching is a remote-authentication-boundary decision:
	// app-only, signature re-verified in the handler, never model-reachable.
	{Name: MethodTunnelStatus, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodTunnelConfigure, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},

	// Universal MCP Hub (Embedded HTTP Hub + Remote Multi-PC Hub link):
	// app-only, CapHub required, live signature re-verified in the handler.
	{Name: MethodHubStatus, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubConfigure, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubDisconnect, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubEmbeddedStatus, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubEmbeddedConfigure, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubEmbeddedPeerEnroll, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubEmbeddedPeerRevoke, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubEmbeddedHostUpdate, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubTokenRotate, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubCloudflareStatus, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubCloudflareConfigure, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubCloudflareProbe, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubOAuthClientCreate, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubOAuthClientUpdate, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubOAuthClientDelete, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubReconnect, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodHubExportPackage, Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true},

	{Name: MethodComputerDescribe, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: false},
	{Name: MethodComputerTargets, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerOpenSession, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerObserve, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerAct, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerControl, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerCloseSession, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerPreviewStart, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerPreviewFrame, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerPreviewEvent, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodComputerPreviewStop, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodApprovalPresent, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},
	{Name: MethodApprovalCancel, Direction: DaemonToApp, Roles: []Role{RoleApp}, Implemented: true},

	{Name: MethodNotifyPost, Direction: DaemonToAppNotification, Roles: []Role{RoleApp}, Implemented: true},
}

var methodIndex = func() map[string]MethodSpec {
	m := make(map[string]MethodSpec, len(methodTable))
	for _, spec := range methodTable {
		m[spec.Name] = spec
	}
	return m
}()

// LookupMethod returns the frozen spec for a method name.
func LookupMethod(name string) (MethodSpec, bool) {
	spec, ok := methodIndex[name]
	return spec, ok
}

// Phase0Implemented reports whether the frozen table marks a method as
// available in Phase 0. Handler registration, not this flag, decides whether a
// request is actually served.
func Phase0Implemented(method string) bool {
	spec, ok := methodIndex[method]
	return ok && spec.Implemented
}

// ServableByDaemon reports whether the daemon can answer a method at all: only
// app_to_daemon methods are answered by the daemon. computer.* and the approval
// presentation calls are issued BY the daemon, so it answers unsupported to a
// peer that sends them.
func ServableByDaemon(method string) bool {
	spec, ok := methodIndex[method]
	return ok && spec.Direction == AppToDaemon
}

// MethodTable returns a copy of the frozen table.
func MethodTable() []MethodSpec {
	out := make([]MethodSpec, len(methodTable))
	copy(out, methodTable)
	return out
}

// RoleAllowed reports whether role may call (AppToDaemon) or answer
// (DaemonToApp) spec.
func RoleAllowed(spec MethodSpec, role Role) bool {
	for _, r := range spec.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// Authorize checks method existence, direction and role for an inbound request.
// Unknown methods and methods the daemon does not serve answer -32601; a method
// the daemon does serve but the role may not call answers -32011.
func Authorize(method string, role Role) (MethodSpec, *Error) {
	spec, ok := LookupMethod(method)
	if !ok {
		return MethodSpec{}, errUnsupported(method)
	}
	if spec.Direction != AppToDaemon {
		// The daemon issues this method to the app; it never serves it.
		return spec, errUnsupported(method)
	}
	if !RoleAllowed(spec, role) {
		return spec, errRoleForbidden(method, role)
	}
	return spec, nil
}
