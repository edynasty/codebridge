package mcphub

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	// ErrHostNotFound indicates the requested host_id or host name does not exist.
	ErrHostNotFound = errors.New("host not found")
	// ErrHostOffline indicates the requested host is registered but currently offline.
	ErrHostOffline = errors.New("host offline")
	// ErrHostForbidden indicates the caller is not authorized to access the host.
	ErrHostForbidden = errors.New("host access forbidden")
	// ErrHostAmbiguous indicates multiple hosts are online and no host was specified.
	ErrHostAmbiguous = errors.New("multiple hosts online; specify host argument")
)

// HostCapabilities summarizes high-level capability groups advertised by a PC.
type HostCapabilities struct {
	Files    bool `json:"files"`
	Shell    bool `json:"shell"`
	Browser  bool `json:"browser"`
	Computer bool `json:"computer"`
}

// HostInfo is the non-secret metadata view of one managed PC connected to a hub.
type HostInfo struct {
	HostID        string           `json:"host_id"`
	Name          string           `json:"name"`
	ReportedName  string           `json:"reported_name,omitempty"`
	Note          string           `json:"note,omitempty"`
	OS            string           `json:"os"`
	Arch          string           `json:"arch"`
	DaemonVersion string           `json:"daemon_version,omitempty"`
	AccountID     string           `json:"account_id"`
	Online        bool             `json:"online"`
	IsLocal       bool             `json:"is_local"`
	IsDefault     bool             `json:"is_default"`
	ConnectedAt   *time.Time       `json:"connected_at,omitempty"`
	LastSeen      *time.Time       `json:"last_seen,omitempty"`
	ToolCount     int              `json:"tool_count"`
	Capabilities  HostCapabilities `json:"capabilities"`
}

// ToolProvider abstracts single-PC (Embedded local daemon) and multi-PC
// (Embedded-with-peers or Split hub router) backends behind one hub HTTP server.
type ToolProvider interface {
	IsMultiHost() bool
	ListHosts(ctx context.Context, id AuthIdentity) ([]HostInfo, error)
	ListTools(ctx context.Context, id AuthIdentity, fixedHostID string) ([]*mcp.Tool, error)
	CallTool(ctx context.Context, id AuthIdentity, fixedHostID, toolName string, args map[string]any) (*mcp.CallToolResult, error)
	OnCatalogChanged(fn func()) (unsubscribe func())
	Close() error
}

// SummarizeCapabilities infers coarse capability flags from a sanitized tool catalog.
func SummarizeCapabilities(tools []*mcp.Tool) HostCapabilities {
	var caps HostCapabilities
	for _, t := range tools {
		if t == nil {
			continue
		}
		name := t.Name
		switch {
		case name == "read" || name == "search" || name == "write" || name == "edit" || name == "apply_edits" || name == "batch_search" || name == "read_batch" || name == "quick_outline" || name == "project_read":
			caps.Files = true
		case name == "bash" || name == "run_checks" || name == "shell_wait" || name == "shell_status" || name == "shell_cancel":
			caps.Shell = true
		case name == "browser_start" || name == "browser_navigate" || name == "browser_status":
			caps.Browser = true
		case name == "computer_start" || name == "computer_observe" || name == "computer_action":
			caps.Computer = true
		}
	}
	return caps
}
