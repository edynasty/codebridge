package mcphub

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Reverse MCP link message types exchanged over GET /hub/v1/connect.
const (
	MsgTypeRegister       = "register"
	MsgTypeRegisterOK     = "register_ok"
	MsgTypeRegisterError  = "register_error"
	MsgTypeCatalogSync    = "catalog_sync"
	MsgTypeListTools      = "mcp_list_tools"
	MsgTypeListToolsReply = "mcp_list_tools_result"
	MsgTypeCallTool       = "mcp_call_tool"
	MsgTypeCallToolResult = "mcp_call_tool_result"
	MsgTypeCancel         = "mcp_cancel"
	MsgTypePing           = "ping"
	MsgTypePong           = "pong"
)

// RegisterRequest is the first message sent by a PC codebridged upon connecting.
type RegisterRequest struct {
	HostID           string `json:"host_id"`
	Name             string `json:"name"`
	OS               string `json:"os"`
	Arch             string `json:"arch"`
	DaemonVersion    string `json:"daemon_version,omitempty"`
	EnrollmentCode   string `json:"enrollment_code,omitempty"`
	DeviceCredential string `json:"device_credential,omitempty"`
}

// RegisterOKResponse confirms authentication and pins the canonical hub_id.
// DeviceCredential is populated ONLY on initial enrollment.
type RegisterOKResponse struct {
	HubID            string `json:"hub_id"`
	HubName          string `json:"hub_name,omitempty"`
	HostID           string `json:"host_id"`
	AccountID        string `json:"account_id"`
	DeviceCredential string `json:"device_credential,omitempty"`
}

// LinkMessage is the multiplexed JSON envelope carried in RFC 6455 text frames
// on /hub/v1/connect.
type LinkMessage struct {
	Type       string              `json:"type"`
	CallID     string              `json:"call_id,omitempty"`
	Register   *RegisterRequest    `json:"register,omitempty"`
	RegisterOK *RegisterOKResponse `json:"register_ok,omitempty"`
	Error      string              `json:"error,omitempty"`
	Tools      []*mcp.Tool         `json:"tools,omitempty"`
	ToolName   string              `json:"tool_name,omitempty"`
	ClientName string              `json:"client_name,omitempty"`
	Arguments  map[string]any      `json:"arguments,omitempty"`
	TimeoutMS  int                 `json:"timeout_ms,omitempty"`
	Result     *mcp.CallToolResult `json:"result,omitempty"`
}
