package daemon

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// Host IPC tunnel configuration (tunnel.status / tunnel.configure).
//
// The tunnel is the remote authentication boundary, so switching it is an
// operator action: app role only, signature-verified at hello AND re-verified
// live in the handler, exactly like the credential vault. The model has no path
// here — MCP exposes no tunnel configuration tool.
//
// tunnel.configure carries only non-secret references: the tunnel identifier
// and the path of a 0600 key file the app wrote. The key value never crosses
// Host IPC, is never logged and is never read by the daemon.
//
// The switch restarts ONLY the tunnel-client child: the daemon, the MCP ingress
// socket, the runtime store, running Runs and the App connection are untouched.
// A running ChatGPT conversation sees a short transport outage, not a reset.

// tunnelConfigureParams is the tunnel.configure wire shape
// (schema/hostipc/v1/tunnel.json).
type tunnelConfigureParams struct {
	TunnelID   string `json:"tunnel_id"`
	APIKeyFile string `json:"api_key_file"`
}

// tunnelOperatorGate enforces the app-only, signature-verified posture.
func (d *Daemon) tunnelOperatorGate(c *hostipc.Conn) *hostipc.Error {
	if c == nil || c.Role() != hostipc.RoleApp || !c.SignatureVerified() {
		return hostipc.NewError(hostipc.CodeRoleForbidden, "tunnel_app_only",
			"tunnel configuration is app-only and requires a signature-verified app peer")
	}
	if err := d.verifyAppPeer(c.Peer().PID); err != nil {
		return hostipc.NewError(hostipc.CodeUnauthorizedPeer, "tunnel_signature_invalid",
			"the live peer no longer satisfies the designated signing requirement")
	}
	return nil
}

func (d *Daemon) handleTunnelStatus(_ context.Context, c *hostipc.Conn, _ json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.tunnelOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	return d.tunnelStatus(), nil
}

func (d *Daemon) handleTunnelConfigure(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.tunnelOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var input tunnelConfigureParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"tunnel.configure params must be an object with tunnel_id and api_key_file")
		}
	}
	input.TunnelID = strings.TrimSpace(input.TunnelID)
	input.APIKeyFile = strings.TrimSpace(input.APIKeyFile)
	if input.TunnelID == "" || input.APIKeyFile == "" {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "tunnel_target_incomplete",
			"tunnel_id and api_key_file are both required")
	}
	status, err := d.switchTunnel(input.TunnelID, input.APIKeyFile)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "tunnel_target_refused", err.Error())
	}
	return status, nil
}
