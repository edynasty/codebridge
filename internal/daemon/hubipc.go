package daemon

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/edynasty/codebridge/internal/authserver"
	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
)

// hubTokenRotateParams is the wire shape for hub.token_rotate
// (schema/hostipc/v1/hub.json).
type hubTokenRotateParams struct {
	ScopeChannel  string   `json:"scope_channel,omitempty"`
	Label         string   `json:"label,omitempty"`
	AllowComputer *bool    `json:"allow_computer,omitempty"`
	AllowedHosts  []string `json:"allowed_hosts,omitempty"`
}

// hubTokenRotateResult returns the newly minted Bearer token once to the
// verified local desktop app, plus its metadata and current embedded status.
type hubTokenRotateResult struct {
	Token          string                   `json:"token"`
	Record         mcphub.PublicTokenRecord `json:"record"`
	EmbeddedStatus EmbeddedHubStatus        `json:"embedded_status"`
}

// hubOperatorGate enforces app-only, CapHub negotiated, and live signature
// re-verification on every hub.* Host IPC verb.
func (d *Daemon) hubOperatorGate(c *hostipc.Conn) *hostipc.Error {
	if c == nil || c.Role() != hostipc.RoleApp || !c.SignatureVerified() {
		return hostipc.NewError(hostipc.CodeRoleForbidden, "hub_app_only",
			"hub operations are app-only and require a signature-verified app peer")
	}
	if !connHasCapability(c, hostipc.CapHub) {
		return hostipc.NewError(hostipc.CodeRoleForbidden, "hub_capability_missing",
			"the peer did not negotiate the hub capability at hello")
	}
	if err := d.verifyAppPeer(c.Peer().PID); err != nil {
		return hostipc.NewError(hostipc.CodeUnauthorizedPeer, "hub_signature_invalid",
			"the live peer no longer satisfies the designated signing requirement")
	}
	return nil
}

func (d *Daemon) handleHubStatus(_ context.Context, c *hostipc.Conn, _ json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	return d.HubLinkStatus(), nil
}

func (d *Daemon) handleHubConfigure(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var req HubLinkConfigureRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.configure params must be a JSON object")
		}
	}
	st, err := d.ConfigureHubLink(ctx, req)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_configure_failed", err.Error())
	}
	return st, nil
}

func (d *Daemon) handleHubDisconnect(ctx context.Context, c *hostipc.Conn, _ json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	if err := d.DisconnectHubLink(ctx); err != nil {
		return nil, hostipc.NewError(hostipc.CodeInternal, "hub_disconnect_failed", err.Error())
	}
	return d.HubLinkStatus(), nil
}

func (d *Daemon) handleHubEmbeddedStatus(_ context.Context, c *hostipc.Conn, _ json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	return d.EmbeddedHubStatus(), nil
}

type hubOAuthClientCreateParams struct {
	Name         string   `json:"name,omitempty"`
	Note         string   `json:"note,omitempty"`
	RedirectURIs []string `json:"redirect_uris"`
}

type hubOAuthClientCreateResult struct {
	Client         authserver.PublicClientRecord `json:"client"`
	ClientSecret   string                        `json:"client_secret"`
	EmbeddedStatus EmbeddedHubStatus             `json:"embedded_status"`
}

type hubOAuthClientUpdateParams struct {
	ClientID string  `json:"client_id"`
	Name     *string `json:"name,omitempty"`
	Note     *string `json:"note,omitempty"`
}

type hubOAuthClientUpdateResult struct {
	Client         authserver.PublicClientRecord `json:"client"`
	EmbeddedStatus EmbeddedHubStatus             `json:"embedded_status"`
}

type hubOAuthClientDeleteParams struct {
	ClientID string `json:"client_id"`
}

type hubOAuthClientDeleteResult struct {
	Deleted        bool              `json:"deleted"`
	EmbeddedStatus EmbeddedHubStatus `json:"embedded_status"`
}

func (d *Daemon) handleHubEmbeddedConfigure(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var req EmbeddedHubConfigureRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.embedded_configure params must be a JSON object")
		}
	}
	st, err := d.ConfigureEmbeddedHubRequest(ctx, req)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_embedded_configure_failed", err.Error())
	}
	return st, nil
}

func (d *Daemon) handleHubOAuthClientCreate(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var in hubOAuthClientCreateParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.oauth_client_create params must be a JSON object")
		}
	}
	client, secret, err := d.CreateEmbeddedOAuthClient(in.Name, in.Note, in.RedirectURIs)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_oauth_client_create_failed", err.Error())
	}
	return hubOAuthClientCreateResult{
		Client:         client,
		ClientSecret:   secret,
		EmbeddedStatus: d.EmbeddedHubStatus(),
	}, nil
}

func (d *Daemon) handleHubOAuthClientUpdate(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var in hubOAuthClientUpdateParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.oauth_client_update params must be a JSON object")
		}
	}
	client, err := d.UpdateEmbeddedOAuthClient(in.ClientID, in.Name, in.Note)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_oauth_client_update_failed", err.Error())
	}
	return hubOAuthClientUpdateResult{
		Client:         client,
		EmbeddedStatus: d.EmbeddedHubStatus(),
	}, nil
}

func (d *Daemon) handleHubOAuthClientDelete(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var in hubOAuthClientDeleteParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.oauth_client_delete params must be a JSON object")
		}
	}
	deleted, err := d.DeleteEmbeddedOAuthClient(in.ClientID)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_oauth_client_delete_failed", err.Error())
	}
	return hubOAuthClientDeleteResult{
		Deleted:        deleted,
		EmbeddedStatus: d.EmbeddedHubStatus(),
	}, nil
}

func (d *Daemon) handleHubTokenRotate(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var in hubTokenRotateParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.token_rotate params must be a JSON object")
		}
	}
	scope := strings.TrimSpace(in.ScopeChannel)
	if scope == "" || scope == string(mcphub.ScopeChannelLocalMCP) {
		tok, rec, err := d.RotateEmbeddedLocalToken(in.AllowComputer)
		if err != nil {
			return nil, hostipc.NewError(hostipc.CodeInternal, "hub_token_rotate_failed", err.Error())
		}
		return hubTokenRotateResult{
			Token:          tok,
			Record:         rec,
			EmbeddedStatus: d.EmbeddedHubStatus(),
		}, nil
	}
	if scope != string(mcphub.ScopeChannelRemoteAI) {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_scope_channel",
			"scope_channel must be local_mcp or remote_ai")
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = "embedded-remote"
	}
	allowComp := false
	if in.AllowComputer != nil {
		allowComp = *in.AllowComputer
	}
	tok, rec, err := d.CreateEmbeddedToken(mcphub.CreateTokenRequest{
		Label:         label,
		AccountID:     authstore.DefaultAccount,
		ScopeChannel:  mcphub.ScopeChannelRemoteAI,
		AllowComputer: allowComp,
		AllowedHosts:  in.AllowedHosts,
	})
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_token_create_failed", err.Error())
	}
	return hubTokenRotateResult{
		Token:          tok,
		Record:         rec,
		EmbeddedStatus: d.EmbeddedHubStatus(),
	}, nil
}

func (d *Daemon) handleHubCloudflareStatus(_ context.Context, c *hostipc.Conn, _ json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	return d.CloudflareTunnelStatus(), nil
}

func (d *Daemon) handleHubCloudflareConfigure(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var req CloudflareTunnelConfig
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.cloudflare_configure params must be a JSON object")
		}
	}
	st, err := d.ConfigureCloudflareTunnel(ctx, req)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_cloudflare_configure_failed", err.Error())
	}
	return st, nil
}

func (d *Daemon) handleHubCloudflareProbe(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var req CloudflareLatencyProbeRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.cloudflare_probe params must be a JSON object")
		}
	}
	res, err := d.ProbeCloudflareLatency(ctx, req)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_cloudflare_probe_failed", err.Error())
	}
	return res, nil
}

func (d *Daemon) handleHubReconnect(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var req ChannelsReconnectRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.reconnect params must be a JSON object")
		}
	}
	res, err := d.ReconnectChannels(ctx, req)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_reconnect_failed", err.Error())
	}
	return res, nil
}

func (d *Daemon) handleHubExportPackage(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	var req ExportPackageRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.export_package params must be a JSON object")
		}
	}
	res, err := d.ExportClientPackage(ctx, req)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "hub_export_package_failed", err.Error())
	}
	return res, nil
}
