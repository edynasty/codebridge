//go:build darwin

package daemon

// Acceptance-only: compiled by go test, never by cmd/codebridged. This harness
// deliberately keeps its memory backend alive across Daemon instance restarts;
// it does NOT claim a process/launchd restart or a Keychain persistence result.
import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type p27Marker struct {
	Schema       string `json:"schema"`
	RunID        string `json:"run_id"`
	Nonce        string `json:"nonce"`
	Backend      string `json:"backend"`
	Socket       string `json:"socket"`
	PID          int    `json:"pid"`
	InstallID    string `json:"install_id"`
	Team         string `json:"team"`
	CredentialID string `json:"credential_id"`
	Revision     int64  `json:"revision"`
	Action       string `json:"action"`
}

type p27Receipt struct {
	RunID        string `json:"run_id"`
	Nonce        string `json:"nonce"`
	Action       string `json:"action"`
	CredentialID string `json:"credential_id"`
	Revision     int64  `json:"revision"`
	Lifecycle    string `json:"lifecycle"`
}

func p27Random(t *testing.T) string {
	t.Helper()
	var value [24]byte
	if _, err := rand.Read(value[:]); err != nil {
		t.Fatal("p27 random generation failed")
	}
	return hex.EncodeToString(value[:])
}

func p27Material(t *testing.T) SecretMaterial {
	t.Helper()
	return SecretMaterial{Username: []byte(p27Random(t)), Password: []byte(p27Random(t))}
}

// No stringification, hash or body is ever returned from this oracle. Both the
// owned marker and the DB row are checked before reaching the existing vault.
func p27Matched(d *Daemon, marker p27Marker, id string, expected SecretMaterial) bool {
	if marker.Schema != "codebridge.p27.memory.v1" || marker.Backend != "synthetic-in-memory" ||
		marker.RunID == "" || marker.CredentialID != id || marker.Socket != d.cfg.HostSocket ||
		marker.PID != os.Getpid() || marker.Revision < 1 {
		return false
	}
	if _, ok := d.cfg.Secrets.(*memorySecretStore); !ok {
		return false
	}
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return false
	}
	install, err := cs.StoreInstallID()
	if err != nil || install != marker.InstallID {
		return false
	}
	row, err := cs.GetCredential(id)
	if err != nil || row.ID != id || row.KeychainRef != id || row.Revision != marker.Revision ||
		row.Lifecycle != "ready" || row.Label != "P27-"+marker.RunID {
		return false
	}
	vault, err := d.secretStore()
	if err != nil {
		return false
	}
	got, err := vault.Read(row.KeychainRef)
	defer got.Clear()
	return err == nil && bytes.Equal(got.Username, expected.Username) && bytes.Equal(got.Password, expected.Password)
}

func TestP27LocalMemoryQualification(t *testing.T) { p27Qualify(t, "", "") }

func TestP27SignedCredentialQualification(t *testing.T) {
	driver, team := os.Getenv("CODEBRIDGE_P27_SIGNED_DRIVER"), os.Getenv("CODEBRIDGE_P27_SIGNED_TEAM")
	if driver == "" {
		t.Skip("requires a new explicitly signed P27 acceptance driver and signed test binary")
	}
	if !filepath.IsAbs(driver) || team == "" {
		t.Fatal("p27 explicit signed driver and team required")
	}
	if resolved, err := filepath.EvalSymlinks(driver); err != nil || resolved != driver {
		t.Fatal("p27 driver must be canonical and not a symlink")
	}
	p27Qualify(t, driver, team)
}

// Bounded output is parsed but NEVER printed, even on a failing signed peer.
// Arbitrary transport/backend error text is likewise deliberately discarded.
type p27BoundedOutput struct {
	data     []byte
	exceeded bool
}

func (b *p27BoundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if len(b.data)+n > 4096 {
		b.exceeded = true
		return n, nil
	}
	b.data = append(b.data, p...)
	return n, nil
}

func p27SignedAction(t *testing.T, driver, root string, marker p27Marker, material SecretMaterial) p27Receipt {
	t.Helper()
	marker.Nonce = p27Random(t)
	data, err := json.Marshal(marker)
	if err != nil || os.WriteFile(filepath.Join(root, "owner.json"), data, 0600) != nil {
		t.Fatal("p27 ownership marker write failed")
	}
	input, err := json.Marshal(struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{string(material.Username), string(material.Password)})
	if err != nil {
		t.Fatal("p27 private input encoding failed")
	}
	defer clear(input)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, driver, "--owned-root", root)
	// Equivalent to env -i: no inherited credentials, model, debug or peer bypass.
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + root, "TMPDIR=" + root}
	cmd.Stdin = bytes.NewReader(input)
	var output p27BoundedOutput
	cmd.Stdout, cmd.Stderr = &output, io.Discard
	if err := cmd.Run(); err != nil || output.exceeded {
		var exited *exec.ExitError
		if errors.As(err, &exited) {
			t.Fatalf("p27 signed action refused at fixed phase %d", exited.ExitCode())
		}
		t.Fatal("p27 signed action failed or exceeded bounded output")
	}
	defer clear(output.data)
	var receipt p27Receipt
	decoder := json.NewDecoder(bytes.NewReader(output.data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&receipt) != nil {
		t.Fatal("p27 invalid signed acknowledgement")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF || receipt.RunID != marker.RunID || receipt.Nonce != marker.Nonce || receipt.Action != marker.Action {
		t.Fatal("p27 missing fresh matching acknowledgement")
	}
	return receipt
}

func p27Qualify(t *testing.T, driver, team string) {
	t.Helper()
	base, err := os.MkdirTemp("", "cbp27-")
	if err != nil {
		t.Fatal("p27 private root creation failed")
	}
	root, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal("p27 root canonicalization failed")
	}
	defer func() {
		if os.RemoveAll(root) != nil {
			t.Error("p27 owned file cleanup failed")
		}
	}()
	if os.Chmod(root, 0700) != nil {
		t.Fatal("p27 private root permissions failed")
	}
	cfg := DefaultConfig()
	cfg.DataDir, cfg.RunDir = filepath.Join(root, "a"), filepath.Join(root, "run")
	cfg.MCPSocket, cfg.HostSocket = filepath.Join(cfg.RunDir, "mcp.sock"), filepath.Join(cfg.RunDir, "hostipc.sock")
	cfg.Tunnel.Enabled, cfg.LogFile, cfg.AppTeamID, cfg.AppBundleID = false, "", team, "com.codebridge.app"
	cfg.Tunnel.TokenFile, cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "unused-token"), filepath.Join(cfg.RunDir, "unused-health")
	cfg.Phase0Debug, cfg.WidgetSpike = false, false
	cfg.Secrets = newMemorySecretStore()
	cfg.Version = "p27-memory-qualification-only"
	if os.MkdirAll(cfg.DataDir, 0700) != nil {
		t.Fatal("p27 data directory creation failed")
	}
	open := func(path string) *runtimeStoreAdapter {
		port, err := OpenRuntimeStore(path)
		if err != nil {
			t.Fatal("p27 fresh/reopened store failed")
		}
		return port.(*runtimeStoreAdapter)
	}
	store := open(filepath.Join(cfg.DataDir, "runtime.db"))
	storeOpen := true
	defer func() {
		if storeOpen && store.Close() != nil {
			t.Error("p27 store close failed")
		}
	}()
	cfg.Store = store
	install, err := store.StoreInstallID()
	if err != nil || install == "" {
		t.Fatal("p27 install identity missing")
	}
	marker := p27Marker{Schema: "codebridge.p27.memory.v1", Backend: "synthetic-in-memory", RunID: p27Random(t), Socket: cfg.HostSocket, PID: os.Getpid(), InstallID: install, Team: team}
	memory := cfg.Secrets.(*memorySecretStore)
	// Register cleanup of the whole owned *memory* namespace before any write.
	defer func() {
		refs, err := memory.List()
		if err != nil {
			t.Error("p27 cleanup enumeration failed")
			return
		}
		for _, ref := range refs {
			if memory.Delete(ref) != nil {
				t.Error("p27 cleanup delete failed")
			}
			got, err := memory.Read(ref)
			got.Clear()
			if !errors.Is(err, ErrSecretNotFound) {
				t.Error("p27 cleanup absence unproven")
			}
		}
		refs, err = memory.List()
		if err != nil || len(refs) != 0 {
			t.Error("p27 cleanup namespace not empty")
		}
	}()
	var d *Daemon
	var stop func()
	start := func() {
		var err error
		d, err = New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal("p27 daemon construction failed")
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Run(ctx) }()
		stop = func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Error("p27 daemon drain failed")
				}
			case <-time.After(15 * time.Second):
				t.Fatal("p27 daemon drain timed out")
			}
			storeOpen = false // Daemon.shutdown owns Store.Close.
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(cfg.HostSocket); err == nil {
				return
			}
			select {
			case <-done:
				cancel()
				stop = nil
				t.Fatal("p27 daemon exited before readiness")
			default:
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("p27 private socket readiness timeout")
	}
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	start()
	v1, v2, v3 := p27Material(t), p27Material(t), p27Material(t)
	defer v1.Clear()
	defer v2.Clear()
	defer v3.Clear()
	action := func(name string, material SecretMaterial) {
		marker.Action = name
		if driver != "" {
			receipt := p27SignedAction(t, driver, root, marker, material)
			if !browserCredentialIDShape(receipt.CredentialID) {
				t.Fatal("p27 acknowledgement credential id invalid")
			}
			if name != "create" && receipt.CredentialID != marker.CredentialID {
				t.Fatal("p27 acknowledgement changed owned credential")
			}
			wantRevision, wantLifecycle := marker.Revision, "ready"
			if name == "create" {
				wantRevision = 1
			}
			if name == "update" {
				wantRevision++
			}
			if name == "delete" {
				wantLifecycle = "deleted"
			}
			if receipt.Revision != wantRevision || receipt.Lifecycle != wantLifecycle {
				t.Fatal("p27 acknowledgement metadata mismatch")
			}
			marker.CredentialID, marker.Revision = receipt.CredentialID, receipt.Revision
			return
		}
		var meta credentialMetadata
		var cerr *browserError
		switch name {
		case "create":
			meta, cerr = d.credentialCreate("P27-"+marker.RunID, "https://p27.example.test", string(material.Username), string(material.Password), "")
		case "update":
			meta, cerr = d.credentialUpdate(marker.CredentialID, marker.Revision, "P27-"+marker.RunID, "https://p27.example.test", string(material.Username), string(material.Password))
		case "delete":
			meta, cerr = d.credentialDelete(marker.CredentialID, marker.Revision)
		}
		if cerr != nil {
			t.Fatal("p27 local vault mutation failed")
		}
		marker.CredentialID, marker.Revision = meta.ID, meta.Revision
	}
	action("create", v1)
	if !p27Matched(d, marker, marker.CredentialID, v1) {
		t.Fatal("p27 v1 target-daemon equality failed")
	}
	reads := memory.countReads()
	wrong := marker
	wrong.InstallID = "not-owned"
	if p27Matched(d, wrong, marker.CredentialID, v1) || p27Matched(d, marker, "sec_not_owned", v1) || memory.countReads() != reads {
		t.Fatal("p27 ownership rejection failed or read the backend")
	}
	if p27Matched(d, marker, marker.CredentialID, v2) {
		t.Fatal("p27 mismatching material unexpectedly matched")
	}
	action("update", v2)
	if marker.Revision != 2 || !p27Matched(d, marker, marker.CredentialID, v2) {
		t.Fatal("p27 v2 equality/revision failed")
	}
	// Fresh second DB/backend: not a real Keychain namespace/ACL simulation.
	other := open(filepath.Join(root, "b.db"))
	defer func() {
		if other.Close() != nil {
			t.Error("p27 second store close failed")
		}
	}()
	otherID, err := other.StoreInstallID()
	if err != nil || otherID == install || otherID == "" {
		t.Fatal("p27 second install identity not fresh")
	}
	otherMemory := newMemorySecretStore()
	foreignRef := "sec_" + p27Random(t)[:32]
	defer func() {
		if otherMemory.Delete(foreignRef) != nil {
			t.Error("p27 foreign cleanup failed")
		}
		got, err := otherMemory.Read(foreignRef)
		got.Clear()
		refs, listErr := otherMemory.List()
		if !errors.Is(err, ErrSecretNotFound) || listErr != nil || len(refs) != 0 {
			t.Error("p27 foreign cleanup unproven")
		}
	}()
	if otherMemory.Write(foreignRef, v1) != nil {
		t.Fatal("p27 foreign memory write failed")
	}
	got, err := otherMemory.Read(marker.CredentialID)
	got.Clear()
	if !errors.Is(err, ErrSecretNotFound) {
		t.Fatal("p27 foreign namespace isolation failed")
	}
	orphan := "sec_" + p27Random(t)[:32]
	if memory.Write(orphan, v1) != nil {
		t.Fatal("p27 owned memory orphan write failed")
	}
	stop()
	stop = nil
	store = open(filepath.Join(cfg.DataDir, "runtime.db"))
	storeOpen = true
	cfg.Store = store
	if reopened, err := store.StoreInstallID(); err != nil || reopened != install {
		t.Fatal("p27 restart changed install identity")
	}
	start()
	if !p27Matched(d, marker, marker.CredentialID, v2) {
		t.Fatal("p27 restarted instance v2 equality failed")
	}
	got, err = memory.Read(orphan)
	got.Clear()
	if !errors.Is(err, ErrSecretNotFound) {
		t.Fatal("p27 startup orphan absence unproven")
	}
	got, err = otherMemory.Read(foreignRef)
	foreignMatched := err == nil && bytes.Equal(got.Username, v1.Username) && bytes.Equal(got.Password, v1.Password)
	got.Clear()
	if !foreignMatched {
		t.Fatal("p27 startup touched foreign memory namespace")
	}
	action("update", v3)
	if marker.Revision != 3 || !p27Matched(d, marker, marker.CredentialID, v3) {
		t.Fatal("p27 restarted instance v3 equality failed")
	}
	action("delete", SecretMaterial{})
	got, err = memory.Read(marker.CredentialID)
	got.Clear()
	if !errors.Is(err, ErrSecretNotFound) || memory.Delete(marker.CredentialID) != nil {
		t.Fatal("p27 delete absence/idempotence failed")
	}
	refs, err := memory.List()
	if err != nil || len(refs) != 0 {
		t.Fatal("p27 owned namespace not empty")
	}
	t.Logf("p27 synthetic qualification: signed_ipc=%t matched_v1_v2_restart_v2_v3=true revision=3 owned_namespace_empty=true daemon_instance_restart=true process_restart=false installer=false keychain=false computer_host=false", driver != "")
}
