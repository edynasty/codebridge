package daemon

import (
	"context"
	"encoding/json"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// Host IPC credential vault operations (design §7, §11).
//
// credential.create/update/delete/list are app_to_daemon methods on the
// signature-verified local_ui connection ONLY. They are the single entry path
// for website credentials: the username/password inputs are never MCP inputs,
// never journaled and never logged; results carry credential metadata only
// (id/label/origin/revision/lifecycle) and never secret material.
//
// Every handler repeats the signature check twice on purpose: the frozen
// method table restricts the role, the connection records the hello-time
// verification, and the handler re-validates the LIVE peer process against the
// designated requirement so a peer that changed identity after handshake can
// never touch the vault.

// credentialCreateParams is the credential.create wire shape
// (schema/hostipc/v1/credential.json). Username and Password are secrets: they
// are decoded straight into the Keychain write and never surfaced again.
type credentialCreateParams struct {
	Label     string `json:"label"`
	Origin    string `json:"origin"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	ProjectID string `json:"project_id,omitempty"`
}

// credentialUpdateParams is the credential.update wire shape.
type credentialUpdateParams struct {
	CredentialID     string `json:"credential_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Label            string `json:"label"`
	Origin           string `json:"origin"`
	Username         string `json:"username"`
	Password         string `json:"password"`
}

// credentialDeleteParams is the credential.delete wire shape.
type credentialDeleteParams struct {
	CredentialID     string `json:"credential_id"`
	ExpectedRevision int64  `json:"expected_revision"`
}

// credentialListParams is the credential.list wire shape.
type credentialListParams struct {
	UsableOnly bool `json:"usable_only,omitempty"`
}

// credentialMetadataResult is the metadata-only result of a vault mutation.
type credentialMetadataResult struct {
	Credential credentialMetadata `json:"credential"`
}

// credentialListResult is the metadata-only list result.
type credentialListResult struct {
	Credentials []credentialMetadata `json:"credentials"`
}

// credentialVaultGate enforces the local-UI-only posture of every vault
// operation: app role, hello-time signature verification, the negotiated
// credentials capability and a live re-verification of the peer process.
func (d *Daemon) credentialVaultGate(c *hostipc.Conn) *hostipc.Error {
	if c == nil || c.Role() != hostipc.RoleApp || !c.SignatureVerified() {
		return hostipc.NewError(hostipc.CodeRoleForbidden, "credential_app_only",
			"credential operations are app-only and require a signature-verified app peer")
	}
	if !connHasCapability(c, hostipc.CapCredentials) {
		return hostipc.NewError(hostipc.CodeRoleForbidden, "credential_capability_missing",
			"the peer did not negotiate the credentials capability at hello")
	}
	if err := d.verifyAppPeer(c.Peer().PID); err != nil {
		return hostipc.NewError(hostipc.CodeUnauthorizedPeer, "credential_signature_invalid",
			"the live peer no longer satisfies the designated signing requirement")
	}
	return nil
}

// connHasCapability reports whether the connection negotiated the capability.
func connHasCapability(c *hostipc.Conn, want hostipc.Capability) bool {
	for _, cap := range c.Capabilities() {
		if cap == want {
			return true
		}
	}
	return false
}

// credentialVaultError maps a credential service refusal onto the Host IPC
// error code space.
func credentialVaultError(cerr *browserError) *hostipc.Error {
	switch cerr.Category {
	case "permission_denied":
		return hostipc.NewError(hostipc.CodeUnauthorizedPeer, cerr.Reason, cerr.Detail)
	case "invalid_state", "invalid_params":
		return hostipc.NewError(hostipc.CodeInvalidParams, cerr.Reason, cerr.Detail)
	case "unavailable":
		return hostipc.NewError(hostipc.CodeUnsupported, cerr.Reason, cerr.Detail)
	default:
		return hostipc.NewError(hostipc.CodeInternal, cerr.Reason, cerr.Detail)
	}
}

func (d *Daemon) handleCredentialCreate(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if herr := d.credentialVaultGate(c); herr != nil {
		return nil, herr
	}
	var in credentialCreateParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	meta, cerr := d.credentialCreate(in.Label, in.Origin, in.Username, in.Password, in.ProjectID)
	if cerr != nil {
		return nil, credentialVaultError(cerr)
	}
	return credentialMetadataResult{Credential: meta}, nil
}

func (d *Daemon) handleCredentialUpdate(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if herr := d.credentialVaultGate(c); herr != nil {
		return nil, herr
	}
	var in credentialUpdateParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	meta, cerr := d.credentialUpdate(in.CredentialID, in.ExpectedRevision, in.Label, in.Origin, in.Username, in.Password)
	if cerr != nil {
		return nil, credentialVaultError(cerr)
	}
	return credentialMetadataResult{Credential: meta}, nil
}

func (d *Daemon) handleCredentialDelete(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if herr := d.credentialVaultGate(c); herr != nil {
		return nil, herr
	}
	var in credentialDeleteParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	meta, cerr := d.credentialDelete(in.CredentialID, in.ExpectedRevision)
	if cerr != nil {
		return nil, credentialVaultError(cerr)
	}
	return credentialMetadataResult{Credential: meta}, nil
}

func (d *Daemon) handleCredentialList(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if herr := d.credentialVaultGate(c); herr != nil {
		return nil, herr
	}
	var in credentialListParams
	if len(params) > 0 {
		if perr := hostipc.DecodeParams(params, &in); perr != nil {
			return nil, perr
		}
	}
	list, cerr := d.credentialList(in.UsableOnly)
	if cerr != nil {
		return nil, credentialVaultError(cerr)
	}
	if list == nil {
		list = []credentialMetadata{}
	}
	return credentialListResult{Credentials: list}, nil
}

type browserOpenLoginParams struct {
	BrowserSessionID string `json:"browser_session_id"`
}

func (d *Daemon) handleBrowserOpenLogin(ctx context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if herr := d.credentialVaultGate(c); herr != nil {
		return nil, herr
	}
	var in browserOpenLoginParams
	if len(params) > 0 {
		if perr := hostipc.DecodeParams(params, &in); perr != nil {
			return nil, perr
		}
	}
	record, cerr := d.openBrowserLogin(ctx, in.BrowserSessionID)
	if cerr != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, cerr.Reason, cerr.Detail)
	}
	return map[string]any{"browser_session_id": record.ID, "state": record.State}, nil
}
