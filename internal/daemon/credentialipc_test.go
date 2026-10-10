package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func credentialIPCTestDaemon(t *testing.T, verify func(int) error) *Daemon {
	t.Helper()
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Secrets = newMemorySecretStore()
	})
	d.verifyAppPeerForTests = verify
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("daemon.Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("daemon did not shut down")
		}
	})
	waitForPath(t, d.Config().HostSocket)
	return d
}

func credentialIPCTestDial(t *testing.T, d *Daemon, role hostipc.Role, capabilities ...hostipc.Capability) (*hostipc.Client, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	client, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         role,
		AppVersion:   "test-credential",
		Protocol:     hostipc.Protocol{Major: 1, Minor: 1},
		Capabilities: capabilities,
		Timeout:      5 * time.Second,
	})
	if err != nil {
		t.Fatalf("%s dial: %v", role, err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, ctx
}

func credentialIPCRequireError(t *testing.T, err error, code int, reason string) {
	t.Helper()
	var ipcErr *hostipc.Error
	if !errors.As(err, &ipcErr) {
		t.Fatalf("error = %v, want Host IPC error %d", err, code)
	}
	if ipcErr.Code != code {
		t.Fatalf("error code = %d, want %d", ipcErr.Code, code)
	}
	if reason != "" && (ipcErr.Data == nil || ipcErr.Data.Reason != reason) {
		t.Fatalf("error data = %+v, want reason %q", ipcErr.Data, reason)
	}
}

func TestCredentialIPCRoundTrip(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapCredentials)
	input := credentialCreateParams{Label: "Example login", Origin: "https://example.com", Username: "private-user-924", Password: "private-password-571"}
	var raw json.RawMessage
	if err := app.Call(ctx, hostipc.MethodCredentialCreate, input, &raw); err != nil {
		t.Fatalf("credential.create: %v", err)
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal create result: %v", err)
	}
	for _, forbidden := range []string{`"username"`, `"password"`, input.Username, input.Password} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatal("credential.create returned secret fields or material")
		}
	}
	var created credentialMetadataResult
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode create result: %v", err)
	}
	meta := created.Credential
	if meta.ID == "" || meta.Label != input.Label || meta.Origin != "https://example.com:443" || meta.Revision != 1 || meta.Lifecycle != "ready" {
		t.Fatalf("create metadata = %+v", meta)
	}
	var listed credentialListResult
	if err := app.Call(ctx, hostipc.MethodCredentialList, credentialListParams{UsableOnly: true}, &listed); err != nil {
		t.Fatalf("credential.list: %v", err)
	}
	if len(listed.Credentials) != 1 || listed.Credentials[0] != meta {
		t.Fatalf("listed credentials = %+v, want created metadata", listed.Credentials)
	}
	var updated credentialMetadataResult
	err = app.Call(ctx, hostipc.MethodCredentialUpdate, credentialUpdateParams{
		CredentialID: meta.ID, ExpectedRevision: meta.Revision + 1,
		Label: input.Label, Origin: input.Origin, Username: input.Username, Password: "replacement-password-382",
	}, &updated)
	credentialIPCRequireError(t, err, hostipc.CodeInvalidParams, "revision_conflict")
	var deleted credentialMetadataResult
	if err := app.Call(ctx, hostipc.MethodCredentialDelete, credentialDeleteParams{CredentialID: meta.ID, ExpectedRevision: meta.Revision}, &deleted); err != nil {
		t.Fatalf("credential.delete: %v", err)
	}
	if deleted.Credential.ID != meta.ID || deleted.Credential.Lifecycle != "deleted" || deleted.Credential.Revision != meta.Revision {
		t.Fatalf("delete metadata = %+v, want deleted tombstone", deleted.Credential)
	}
	if err := app.Call(ctx, hostipc.MethodCredentialList, credentialListParams{UsableOnly: true}, &listed); err != nil {
		t.Fatalf("credential.list after delete: %v", err)
	}
	if len(listed.Credentials) != 0 {
		t.Fatalf("deleted credential still usable: %+v", listed.Credentials)
	}
	if err := app.Call(ctx, hostipc.MethodCredentialList, credentialListParams{}, &listed); err != nil {
		t.Fatalf("credential.list tombstones: %v", err)
	}
	if len(listed.Credentials) != 1 || listed.Credentials[0] != deleted.Credential {
		t.Fatalf("tombstone list = %+v, want deleted metadata", listed.Credentials)
	}
}

func TestCredentialIPCDiagnosticsRoleForbidden(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	diag, ctx := credentialIPCTestDial(t, d, hostipc.RoleDiagnostics, hostipc.CapCredentials)
	var out credentialListResult
	credentialIPCRequireError(t, diag.Call(ctx, hostipc.MethodCredentialList, credentialListParams{}, &out), hostipc.CodeRoleForbidden, "")
}

func TestCredentialIPCCapabilityMissing(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapHost)
	var out credentialMetadataResult
	err := app.Call(ctx, hostipc.MethodCredentialCreate, credentialCreateParams{Label: "Example", Origin: "https://example.com", Username: "user", Password: "password"}, &out)
	credentialIPCRequireError(t, err, hostipc.CodeRoleForbidden, "credential_capability_missing")
}

func TestCredentialIPCLivePeerUnauthorized(t *testing.T) {
	var reject atomic.Bool
	d := credentialIPCTestDaemon(t, func(int) error {
		if reject.Load() {
			return errors.New("test peer signature invalid")
		}
		return nil
	})
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapCredentials)
	reject.Store(true)
	var out credentialMetadataResult
	err := app.Call(ctx, hostipc.MethodCredentialCreate, credentialCreateParams{Label: "Example", Origin: "https://example.com", Username: "user", Password: "password"}, &out)
	credentialIPCRequireError(t, err, hostipc.CodeUnauthorizedPeer, "credential_signature_invalid")
}

func TestCredentialMethodTable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "hostipc", "v1", "methods.json"))
	if err != nil {
		t.Fatalf("read methods schema: %v", err)
	}
	var schema struct {
		Methods []struct {
			Name      string   `json:"name"`
			Direction string   `json:"direction"`
			Roles     []string `json:"roles"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("parse methods schema: %v", err)
	}
	for _, name := range []string{hostipc.MethodCredentialCreate, hostipc.MethodCredentialUpdate, hostipc.MethodCredentialDelete, hostipc.MethodCredentialList} {
		t.Run(name, func(t *testing.T) {
			spec, ok := hostipc.LookupMethod(name)
			if !ok || spec.Direction != hostipc.AppToDaemon || len(spec.Roles) != 1 || spec.Roles[0] != hostipc.RoleApp || !spec.Implemented {
				t.Fatalf("method spec = %+v (exists=%v), want implemented app-only app_to_daemon", spec, ok)
			}
			matches := 0
			for _, row := range schema.Methods {
				if row.Name != name {
					continue
				}
				matches++
				if row.Direction != string(spec.Direction) || len(row.Roles) != 1 || row.Roles[0] != string(hostipc.RoleApp) {
					t.Fatalf("schema method = %+v, disagrees with Go method table", row)
				}
			}
			if matches != 1 {
				t.Fatalf("schema contains %d rows for %s, want exactly one", matches, name)
			}
		})
	}
}
