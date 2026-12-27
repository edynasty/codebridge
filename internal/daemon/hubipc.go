package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"time"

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

type hubEmbeddedPeerEnrollParams struct {
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
	AccountID  string `json:"account_id,omitempty"`
}

type hubEmbeddedPeerEnrollResult struct {
	EnrollmentCode string            `json:"enrollment_code"`
	ExpiresAt      string            `json:"expires_at"`
	HubID          string            `json:"hub_id"`
	HubURL         string            `json:"hub_url,omitempty"`
	EmbeddedStatus EmbeddedHubStatus `json:"embedded_status"`
}

type hubEmbeddedPeerRevokeParams struct {
	HostID string `json:"host_id"`
}

type hubEmbeddedPeerRevokeResult struct {
	Revoked        bool              `json:"revoked"`
	HostID         string            `json:"host_id"`
	EmbeddedStatus EmbeddedHubStatus `json:"embedded_status"`
}

type hubEmbeddedHostUpdateParams struct {
	HostID string `json:"host_id"`
	Name   string `json:"name"`
	Note   string `json:"note"`
}

type hubEmbeddedHostUpdateResult struct {
	HostID         string            `json:"host_id"`
	Name           string            `json:"name"`
	Note           string            `json:"note"`
	EmbeddedStatus EmbeddedHubStatus `json:"embedded_status"`
}

func (d *Daemon) embeddedPeerEnroll(params json.RawMessage) (hubEmbeddedPeerEnrollResult, *hostipc.Error) {
	var in hubEmbeddedPeerEnrollParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return hubEmbeddedPeerEnrollResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.embedded_peer_enroll params must be a JSON object")
		}
	}
	ttl := 10 * time.Minute
	if in.TTLSeconds > 0 {
		ttl = time.Duration(in.TTLSeconds) * time.Second
		if ttl < time.Minute {
			ttl = time.Minute
		}
		if ttl > 24*time.Hour {
			ttl = 24 * time.Hour
		}
	}
	acct := strings.TrimSpace(in.AccountID)
	if acct == "" {
		acct = authstore.DefaultAccount
	}
	code, expiresAt, err := d.CreateEmbeddedPeerEnrollment(ttl, acct)
	if err != nil {
		return hubEmbeddedPeerEnrollResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "hub_embedded_peer_enroll_failed", err.Error())
	}
	st := d.EmbeddedHubStatus()
	hubURL := strings.TrimSpace(d.effectiveEmbeddedPublicURL())
	if hubURL == "" && strings.TrimSpace(st.EffectiveAddr) != "" {
		hubURL = "http://" + st.EffectiveAddr
	}
	return hubEmbeddedPeerEnrollResult{
		EnrollmentCode: code,
		ExpiresAt:      expiresAt.UTC().Format(time.RFC3339),
		HubID:          st.LocalHubID,
		HubURL:         hubURL,
		EmbeddedStatus: st,
	}, nil
}

func (d *Daemon) handleHubEmbeddedPeerEnroll(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	res, herr := d.embeddedPeerEnroll(params)
	if herr != nil {
		return nil, herr
	}
	return res, nil
}

func (d *Daemon) embeddedPeerRevoke(params json.RawMessage) (hubEmbeddedPeerRevokeResult, *hostipc.Error) {
	var in hubEmbeddedPeerRevokeParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return hubEmbeddedPeerRevokeResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.embedded_peer_revoke params must be a JSON object")
		}
	}
	hostID := strings.TrimSpace(in.HostID)
	if hostID == "" {
		return hubEmbeddedPeerRevokeResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "host_id is required")
	}
	if err := d.RevokeEmbeddedPeer(hostID); err != nil {
		return hubEmbeddedPeerRevokeResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "hub_embedded_peer_revoke_failed", err.Error())
	}
	return hubEmbeddedPeerRevokeResult{
		Revoked:        true,
		HostID:         hostID,
		EmbeddedStatus: d.EmbeddedHubStatus(),
	}, nil
}

func (d *Daemon) handleHubEmbeddedPeerRevoke(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	res, herr := d.embeddedPeerRevoke(params)
	if herr != nil {
		return nil, herr
	}
	return res, nil
}

func (d *Daemon) embeddedHostUpdate(params json.RawMessage) (hubEmbeddedHostUpdateResult, *hostipc.Error) {
	var in hubEmbeddedHostUpdateParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return hubEmbeddedHostUpdateResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.embedded_host_update params must be a JSON object")
		}
	}
	hostID := strings.TrimSpace(in.HostID)
	if hostID == "" {
		return hubEmbeddedHostUpdateResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "host_id is required")
	}
	updated, err := d.UpdateEmbeddedHostMeta(hostID, in.Name, in.Note)
	if err != nil {
		return hubEmbeddedHostUpdateResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "hub_embedded_host_update_failed", err.Error())
	}
	return hubEmbeddedHostUpdateResult{
		HostID:         updated.HostID,
		Name:           updated.Name,
		Note:           updated.Note,
		EmbeddedStatus: d.EmbeddedHubStatus(),
	}, nil
}

func (d *Daemon) handleHubEmbeddedHostUpdate(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	res, herr := d.embeddedHostUpdate(params)
	if herr != nil {
		return nil, herr
	}
	return res, nil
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

func (d *Daemon) hubTokenRotate(params json.RawMessage) (hubTokenRotateResult, *hostipc.Error) {
	var in hubTokenRotateParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return hubTokenRotateResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				"hub.token_rotate params must be a JSON object")
		}
	}
	scope := strings.TrimSpace(in.ScopeChannel)
	if scope == "" || scope == string(mcphub.ScopeChannelLocalMCP) {
		tok, rec, err := d.RotateEmbeddedLocalToken(in.AllowComputer)
		if err != nil {
			return hubTokenRotateResult{}, hostipc.NewError(hostipc.CodeInternal, "hub_token_rotate_failed", err.Error())
		}
		return hubTokenRotateResult{
			Token:          tok,
			Record:         rec,
			EmbeddedStatus: d.EmbeddedHubStatus(),
		}, nil
	}
	if scope != string(mcphub.ScopeChannelRemoteAI) {
		return hubTokenRotateResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_scope_channel",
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
		return hubTokenRotateResult{}, hostipc.NewError(hostipc.CodeInvalidParams, "hub_token_create_failed", err.Error())
	}
	return hubTokenRotateResult{
		Token:          tok,
		Record:         rec,
		EmbeddedStatus: d.EmbeddedHubStatus(),
	}, nil
}

func (d *Daemon) handleHubTokenRotate(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if gateErr := d.hubOperatorGate(c); gateErr != nil {
		return nil, gateErr
	}
	res, herr := d.hubTokenRotate(params)
	if herr != nil {
		return nil, herr
	}
	return res, nil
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
