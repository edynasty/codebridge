package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// PrincipalAllRemote is an owner-authorized shared wildcard principal for
// CallerRemoteAI. When the signed owner app explicitly grants Files, Shell,
// Computer, or Trusted Execution authority to PrincipalAllRemote, any
// authenticated remote AI endpoint (OpenAI tunnel, Embedded HTTP MCP, or Split
// Hub) falls back to it if it does not have a stricter per-principal grant.
// Strict per-principal isolation remains the default until the owner opts in.
const (
	PrincipalAllRemote      = "remote:all"
	PrincipalAllRemoteLabel = "All Remote AI Endpoints (ChatGPT / Gemini / Muse / Hub)"
)

// CallerPrincipal identifies the exact authenticated caller bound to a request
// context. It separates OpenAI tunnel callers (tunnel:<id>), Embedded Universal
// Hub callers (hub:embedded:<id>), Split Universal Hub callers (hub:<id>), and
// same-UID local MCP callers (uid:<uid>:local_mcp) so grants and audit trails
// never bleed across channels or Hubs.
type CallerPrincipal struct {
	ID        string
	Label     string
	Universal bool
}

// PrincipalInfo describes one configured or active principal on this host for
// operator permission management UIs.
type PrincipalInfo struct {
	CallerClass CallerClass `json:"caller_class"`
	PrincipalID string      `json:"principal_id"`
	Label       string      `json:"label"`
	Kind        string      `json:"kind"` // "local_mcp", "remote_all", "tunnel", "hub_embedded", "hub_split"
	Active      bool        `json:"active"`
}

type callerPrincipalKey struct{}

func withCallerPrincipal(ctx context.Context, p CallerPrincipal) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, callerPrincipalKey{}, p)
}

func callerPrincipalFromContext(ctx context.Context) (CallerPrincipal, bool) {
	if ctx == nil {
		return CallerPrincipal{}, false
	}
	p, ok := ctx.Value(callerPrincipalKey{}).(CallerPrincipal)
	return p, ok && p.ID != ""
}

func isUniversalHubCaller(ctx context.Context) bool {
	p, ok := callerPrincipalFromContext(ctx)
	return ok && (p.Universal || strings.HasPrefix(p.ID, "hub:"))
}

func validHubID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 128 || !utf8.ValidString(id) {
		return false
	}
	return !strings.ContainsAny(id, "\x00\r\n\t /\\")
}

// EmbeddedHubToken returns the per-launch ingress secret reserved exclusively
// for the in-process Embedded Universal MCP Hub's remote_ai path.
func (d *Daemon) EmbeddedHubToken() string { return d.embeddedHubToken }

// SplitHubToken returns the per-launch ingress secret reserved exclusively for
// the in-process HubLinkSupervisor connecting to a Split Universal MCP Hub.
func (d *Daemon) SplitHubToken() string { return d.splitHubToken }

// SetLocalHubID sets the persistent hub identifier for the Embedded Hub on this
// PC. Clearing it immediately makes EmbeddedHubToken fail closed at ingress.
func (d *Daemon) SetLocalHubID(id string) {
	d.hubPrincipalMu.Lock()
	d.localHubID = strings.TrimSpace(id)
	d.hubPrincipalMu.Unlock()
}

// LocalHubID returns the active Embedded Hub identifier, if configured.
func (d *Daemon) LocalHubID() string {
	d.hubPrincipalMu.RLock()
	defer d.hubPrincipalMu.RUnlock()
	return d.localHubID
}

// SetRemoteHubID sets the canonical hub_id pinned from a paired Split Hub.
// Switching or clearing it immediately alters/closes the remote Hub principal
// so grants from one Split Hub never carry over to another.
func (d *Daemon) SetRemoteHubID(id string) {
	d.hubPrincipalMu.Lock()
	d.remoteHubID = strings.TrimSpace(id)
	d.hubPrincipalMu.Unlock()
}

// RemoteHubID returns the canonical hub_id of the currently paired Split Hub.
func (d *Daemon) RemoteHubID() string {
	d.hubPrincipalMu.RLock()
	defer d.hubPrincipalMu.RUnlock()
	return d.remoteHubID
}

// resolvePrincipal returns the authenticated principal for an MCP request
// context. When an explicit CallerPrincipal was attached by ingressAuth (for
// example hub:embedded:<id> or hub:<remoteHubID>), that principal is
// authoritative; otherwise it falls back to the legacy class-based mapping
// (tunnel:<ControlPlaneTunnelID> or uid:<uid>:local_mcp).
func (d *Daemon) resolvePrincipal(ctx context.Context, class CallerClass) (string, string, error) {
	if class == CallerRemoteAI {
		if p, ok := callerPrincipalFromContext(ctx); ok {
			if p.ID != "" {
				return p.ID, p.Label, nil
			}
		}
		return d.nativeFilePrincipal(CallerRemoteAI)
	}
	if class == CallerLocalMCP {
		return d.nativeFilePrincipal(CallerLocalMCP)
	}
	return "", "", errors.New("invalid_caller_class")
}

// resolveOperatorPrincipal resolves a target principal for signed local UI
// operator actions (Host IPC trust status/grant/revoke/trusted_execution).
//
// When explicitPrincipalID is provided, it must match a valid principal for the
// requested CallerClass (for CallerRemoteAI: tunnel:<id>, hub:embedded:<id>, or
// hub:<id>; for CallerLocalMCP: uid:<uid>:local_mcp). When omitted, legacy
// fallback applies: CallerLocalMCP -> local uid principal; CallerRemoteAI ->
// configured OpenAI tunnel if set, else paired Split Hub, else Embedded Hub.
func (d *Daemon) resolveOperatorPrincipal(class CallerClass, explicitPrincipalID string) (string, string, error) {
	explicit := strings.TrimSpace(explicitPrincipalID)
	switch class {
	case CallerLocalMCP:
		localID, localLabel, err := d.nativeFilePrincipal(CallerLocalMCP)
		if err != nil {
			return "", "", err
		}
		if explicit != "" && explicit != localID {
			return "", "", errors.New("invalid_principal_id")
		}
		return localID, localLabel, nil
	case CallerRemoteAI:
		if explicit != "" {
			if len(explicit) > 300 || !utf8.ValidString(explicit) || strings.ContainsAny(explicit, "\x00\r\n\t ") {
				return "", "", errors.New("invalid_principal_id")
			}
			for _, p := range d.configuredPrincipals() {
				if p.CallerClass == CallerRemoteAI && p.PrincipalID == explicit {
					return p.PrincipalID, p.Label, nil
				}
			}
			// Allow well-formed tunnel:/hub: principals only if explicitly known or matching active configuration.
			return "", "", errors.New("remote_principal_unconfigured")
		}
		// Legacy default precedence: OpenAI tunnel first (preserves 100% existing behavior),
		// then Split Hub, then Embedded Hub.
		if id, label, err := d.nativeFilePrincipal(CallerRemoteAI); err == nil {
			return id, label, nil
		}
		if remoteID := d.RemoteHubID(); validHubID(remoteID) {
			return "hub:" + remoteID, "Universal MCP Hub (" + remoteID + ")", nil
		}
		if localID := d.LocalHubID(); validHubID(localID) {
			return "hub:embedded:" + localID, "Embedded Universal MCP Hub (" + localID + ")", nil
		}
		return "", "", errors.New("remote_principal_unconfigured")
	default:
		return "", "", errors.New("invalid_caller_class")
	}
}

// configuredPrincipals returns every local and remote principal currently
// configured on this daemon so desktop UIs can present per-principal
// permissions and Activity filters.
func (d *Daemon) configuredPrincipals() []PrincipalInfo {
	localID, localLabel, _ := d.nativeFilePrincipal(CallerLocalMCP)
	out := []PrincipalInfo{
		{
			CallerClass: CallerLocalMCP,
			PrincipalID: localID,
			Label:       localLabel,
			Kind:        "local_mcp",
			Active:      true,
		},
		{
			CallerClass: CallerRemoteAI,
			PrincipalID: PrincipalAllRemote,
			Label:       PrincipalAllRemoteLabel,
			Kind:        "remote_all",
			Active:      true,
		},
	}
	if id, label, err := d.nativeFilePrincipal(CallerRemoteAI); err == nil {
		active := d.tunnelHealth().State == TunnelRunning
		out = append(out, PrincipalInfo{
			CallerClass: CallerRemoteAI,
			PrincipalID: id,
			Label:       label,
			Kind:        "tunnel",
			Active:      active,
		})
	}
	if localHubID := d.LocalHubID(); validHubID(localHubID) {
		out = append(out, PrincipalInfo{
			CallerClass: CallerRemoteAI,
			PrincipalID: "hub:embedded:" + localHubID,
			Label:       fmt.Sprintf("Embedded Universal MCP Hub (%s)", localHubID),
			Kind:        "hub_embedded",
			Active:      true,
		})
	}
	if remoteHubID := d.RemoteHubID(); validHubID(remoteHubID) {
		out = append(out, PrincipalInfo{
			CallerClass: CallerRemoteAI,
			PrincipalID: "hub:" + remoteHubID,
			Label:       fmt.Sprintf("Universal MCP Hub (%s)", remoteHubID),
			Kind:        "hub_split",
			Active:      true,
		})
	}
	return out
}
