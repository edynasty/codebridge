package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const AgentMCPSocketEnv = "CODEBRIDGE_AGENT_MCP_SOCKET"
const AgentMCPTokenEnv = "CODEBRIDGE_AGENT_MCP_TOKEN"

var browserOnlyToolNames = []string{"browser_observe", "browser_act", "browser_navigate", "browser_status", "browser_stop", "browser_auth_required"}

func browserOnlyTool(name string) bool {
	for _, allowed := range browserOnlyToolNames {
		if name == allowed {
			return true
		}
	}
	return false
}

// RunAgentMCPShim serves the provider's stdio MCP connection over an isolated
// run-scoped Unix socket. It never receives the main daemon ingress secret.
func RunAgentMCPShim(ctx context.Context) error {
	socket := os.Getenv(AgentMCPSocketEnv)
	token := os.Getenv(AgentMCPTokenEnv)
	if !filepath.IsAbs(socket) || len(token) != 64 || strings.ContainsAny(token, " \r\n\t") {
		return errors.New("agent MCP callback is not configured")
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "codebridge-agent-callback", Version: Version}, nil)
	upstream, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: "http://localhost/mcp", HTTPClient: dialUnixClient(socket, "Bearer "+token)}, nil)
	if err != nil {
		return errors.New("agent MCP callback unavailable")
	}
	defer upstream.Close()
	listed, err := upstream.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return errors.New("agent MCP callback tools unavailable")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "codebridge-browser-delegate", Version: Version}, nil)
	for _, tool := range listed.Tools {
		if !browserOnlyTool(tool.Name) {
			return errors.New("agent MCP callback exposed unexpected authority")
		}
		name := tool.Name
		server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			result, err := upstream.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: req.Params.Arguments})
			if err != nil {
				return nil, errors.New("browser delegate operation unavailable")
			}
			// Approval tokens and other human-only metadata never flow to a delegate.
			result.Meta = nil
			return result, nil
		})
	}
	return server.Run(ctx, &mcp.StdioTransport{MaxLineLength: 1 << 20})
}
