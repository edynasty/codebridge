package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/updater"
	"github.com/edynasty/codebridge/internal/webui"
)

// WebUIAddr returns the effective listener host:port of the in-process Web
// Management Console, or empty when disabled.
func (d *Daemon) WebUIAddr() string {
	d.webUIMu.RLock()
	srv := d.webUI
	d.webUIMu.RUnlock()
	if srv == nil {
		return ""
	}
	return srv.Addr()
}

func (d *Daemon) startWebUI() error {
	addr := strings.TrimSpace(d.cfg.WebUI.ListenAddr)
	if addr == "" {
		return nil
	}
	if err := validateWebUIListenAddr(addr, d.cfg.WebUI.AllowRemote); err != nil {
		return fmt.Errorf("daemon: web ui: %w", err)
	}
	resolvedAddr, err := resolveWebUIListenAddr(addr)
	if err != nil {
		return fmt.Errorf("daemon: web ui: %w", err)
	}
	srv, err := webui.New(webui.Options{
		Version:           d.cfg.Version,
		DataDir:           d.cfg.DataDir,
		RunDir:            d.cfg.RunDir,
		HostSocket:        d.cfg.HostSocket,
		MCPSocket:         d.cfg.MCPSocket,
		LogFile:           d.cfg.LogFile,
		Platform:          runtime.GOOS,
		ListenAddr:        resolvedAddr,
		AuthMode:          webui.AuthModeSession,
		TrustProxyHeaders: d.cfg.WebUI.TrustProxyHeaders,
		Capabilities: &webui.Capabilities{
			DaemonControl: false,
			Autostart:     false,
			OpenFolder:    false,
			SessionAuth:   true,
		},
		Actions:          daemonWebActions{d: d},
		OnRequestRestart: updater.DefaultSelfRestart,
		DialIPC: func(context.Context) (webui.IPCClient, error) {
			return &daemonWebIPC{d: d}, nil
		},
	})
	if err != nil {
		return fmt.Errorf("daemon: start web ui: %w", err)
	}
	d.webUIMu.Lock()
	d.webUI = srv
	d.webUIMu.Unlock()

	attrs := []any{
		"addr", srv.Addr(),
		"url", srv.BaseURL() + "/",
		"platform", runtime.GOOS,
		"auth_mode", string(webui.AuthModeSession),
	}
	if initFile := srv.InitialPasswordFile(); initFile != "" {
		attrs = append(attrs, "initial_password_file", initFile)
	}
	d.log.Info("web management console listening", attrs...)
	return nil
}

func (d *Daemon) stopWebUI(ctx context.Context) {
	d.webUIMu.Lock()
	srv := d.webUI
	d.webUI = nil
	d.webUIMu.Unlock()
	if srv != nil {
		_ = srv.CloseContext(ctx)
		d.log.Info("web management console stopped")
	}
}

type daemonWebActions struct {
	d *Daemon
}

func (a daemonWebActions) DaemonState() webui.DaemonState {
	exe, _ := os.Executable()
	return webui.DaemonState{
		Running:    true,
		Managed:    false,
		PID:        os.Getpid(),
		BinaryPath: exe,
	}
}

func (a daemonWebActions) StartDaemon(context.Context) error {
	return errors.New("daemon control is managed externally by systemd or launchd")
}

func (a daemonWebActions) StopDaemon(context.Context) error {
	return errors.New("daemon control is managed externally by systemd or launchd")
}

func (a daemonWebActions) RestartDaemon(context.Context) error {
	return errors.New("daemon control is managed externally by systemd or launchd")
}

func (a daemonWebActions) AutostartEnabled() (bool, error) { return false, nil }
func (a daemonWebActions) SetAutostart(bool) error {
	return errors.New("autostart is managed externally on this host")
}
func (a daemonWebActions) OpenFolder(string) error {
	return errors.New("open folder is unavailable on headless hosts")
}

// daemonWebIPC dispatches authenticated Web UI requests directly into the
// in-process Daemon methods without relaxing Unix Host IPC role/signature checks.
type daemonWebIPC struct {
	d *Daemon
}

func (w *daemonWebIPC) Close() error { return nil }

func (w *daemonWebIPC) Call(ctx context.Context, method string, params any, out any) error {
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = b
	}

	var (
		res  any
		herr *hostipc.Error
	)
	switch method {
	case hostipc.MethodHealth:
		res = w.d.hostHealthSnapshot(hostCaller{
			Role:    "webui",
			Class:   "operator",
			PeerUID: uint32(os.Getuid()),
			PeerPID: os.Getpid(),
		})
	case hostipc.MethodTunnelStatus:
		res = w.d.tunnelStatus()
	case hostipc.MethodTunnelConfigure:
		var in tunnelConfigureParams
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &in); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid tunnel.configure params")
			}
		}
		in.TunnelID = strings.TrimSpace(in.TunnelID)
		in.APIKeyFile = strings.TrimSpace(in.APIKeyFile)
		if in.TunnelID == "" || in.APIKeyFile == "" {
			return hostipc.NewError(hostipc.CodeInvalidParams, "tunnel_target_incomplete", "tunnel_id and api_key_file are both required")
		}
		st, err := w.d.switchTunnel(in.TunnelID, in.APIKeyFile)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "tunnel_target_refused", err.Error())
		}
		res = st
	case hostipc.MethodHubStatus:
		res = w.d.HubLinkStatus()
	case hostipc.MethodHubConfigure:
		var req HubLinkConfigureRequest
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.configure params")
			}
		}
		st, err := w.d.ConfigureHubLink(ctx, req)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_configure_failed", err.Error())
		}
		res = st
	case hostipc.MethodHubDisconnect:
		if err := w.d.DisconnectHubLink(ctx); err != nil {
			return hostipc.NewError(hostipc.CodeInternal, "hub_disconnect_failed", err.Error())
		}
		res = w.d.HubLinkStatus()
	case hostipc.MethodHubEmbeddedStatus:
		res = w.d.EmbeddedHubStatus()
	case hostipc.MethodHubEmbeddedConfigure:
		var req EmbeddedHubConfigureRequest
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.embedded_configure params")
			}
		}
		st, err := w.d.ConfigureEmbeddedHubRequest(ctx, req)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_embedded_configure_failed", err.Error())
		}
		res = st
	case hostipc.MethodHubEmbeddedPeerEnroll:
		res, herr = w.d.embeddedPeerEnroll(raw)
	case hostipc.MethodHubEmbeddedPeerRevoke:
		res, herr = w.d.embeddedPeerRevoke(raw)
	case hostipc.MethodHubEmbeddedHostUpdate:
		res, herr = w.d.embeddedHostUpdate(raw)
	case hostipc.MethodHubTokenRotate:
		res, herr = w.d.hubTokenRotate(raw)
	case hostipc.MethodHubCloudflareStatus:
		res = w.d.CloudflareTunnelStatus()
	case hostipc.MethodHubCloudflareConfigure:
		var req CloudflareTunnelConfig
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.cloudflare_configure params")
			}
		}
		st, err := w.d.ConfigureCloudflareTunnel(ctx, req)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_cloudflare_configure_failed", err.Error())
		}
		res = st
	case hostipc.MethodHubCloudflareProbe:
		var req CloudflareLatencyProbeRequest
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.cloudflare_probe params")
			}
		}
		probe, err := w.d.ProbeCloudflareLatency(ctx, req)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_cloudflare_probe_failed", err.Error())
		}
		res = probe
	case hostipc.MethodHubOAuthClientCreate:
		var in hubOAuthClientCreateParams
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &in); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.oauth_client_create params")
			}
		}
		client, secret, err := w.d.CreateEmbeddedOAuthClient(in.Name, in.Note, in.RedirectURIs)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_oauth_client_create_failed", err.Error())
		}
		res = hubOAuthClientCreateResult{
			Client:         client,
			ClientSecret:   secret,
			EmbeddedStatus: w.d.EmbeddedHubStatus(),
		}
	case hostipc.MethodHubOAuthClientUpdate:
		var in hubOAuthClientUpdateParams
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &in); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.oauth_client_update params")
			}
		}
		client, err := w.d.UpdateEmbeddedOAuthClient(in.ClientID, in.Name, in.Note)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_oauth_client_update_failed", err.Error())
		}
		res = hubOAuthClientUpdateResult{
			Client:         client,
			EmbeddedStatus: w.d.EmbeddedHubStatus(),
		}
	case hostipc.MethodHubOAuthClientDelete:
		var in hubOAuthClientDeleteParams
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &in); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.oauth_client_delete params")
			}
		}
		deleted, err := w.d.DeleteEmbeddedOAuthClient(in.ClientID)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_oauth_client_delete_failed", err.Error())
		}
		res = hubOAuthClientDeleteResult{
			Deleted:        deleted,
			EmbeddedStatus: w.d.EmbeddedHubStatus(),
		}
	case hostipc.MethodHubExportPackage:
		var req ExportPackageRequest
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.export_package params")
			}
		}
		exported, err := w.d.ExportClientPackage(ctx, req)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_export_package_failed", err.Error())
		}
		res = exported
	case hostipc.MethodHubReconnect:
		var req ChannelsReconnectRequest
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid hub.reconnect params")
			}
		}
		r, err := w.d.ReconnectChannels(ctx, req)
		if err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "hub_reconnect_failed", err.Error())
		}
		res = r
	case hostipc.MethodRuntimeCommand:
		var in runtimeCommandInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", "invalid runtime.command params")
		}
		res, herr = w.d.executeRuntimeCommand(ctx, in)
	default:
		return hostipc.NewError(hostipc.CodeUnsupported, "unsupported", fmt.Sprintf("webui method %q is unsupported", method))
	}
	if herr != nil {
		return herr
	}
	if out == nil || res == nil {
		return nil
	}
	encoded, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, out)
}
