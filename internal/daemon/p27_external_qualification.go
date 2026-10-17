//go:build darwin && p27qualification

package daemon

// This file is deliberately absent from product builds. Inputs carry only fresh
// synthetic material from the signed qualification driver; no read API exists.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/edynasty/codebridge/internal/hostipc"
)

type P27Owner struct {
	Schema            string `json:"schema"`
	RunID             string `json:"run_id"`
	Backend           string `json:"backend"`
	Team              string `json:"team"`
	HelperTeam        string `json:"helper_team"`
	DaemonSHA256      string `json:"daemon_sha256"`
	DaemonCDHash      string `json:"daemon_cdhash"`
	DaemonRequirement string `json:"daemon_requirement"`
	HelperSHA256      string `json:"helper_sha256"`
	HelperCDHash      string `json:"helper_cdhash"`
	HelperRequirement string `json:"helper_requirement"`
	SystemApproved    bool   `json:"system_approved"`
}

type p27Ledger struct {
	Schema    string   `json:"schema"`
	RunID     string   `json:"run_id"`
	InstallID string   `json:"install_id"`
	Backend   string   `json:"backend"`
	State     string   `json:"state"`
	OwnedRefs []string `json:"owned_refs"`
}

type p27ExternalState struct {
	mu      sync.Mutex
	owner   P27Owner
	data    string
	install string
	store   CredentialStore
}

var p27States sync.Map
var p27Hex = regexp.MustCompile(`^[a-f0-9]{48}$`)
var p27SHA = regexp.MustCompile(`^[a-f0-9]{64}$`)
var p27CDHash = regexp.MustCompile(`^[a-f0-9]{40}$`)
var p27Ref = regexp.MustCompile(`^sec_[a-f0-9]{32}$`)

func p27Private(path string, dir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return errors.New("p27 ownership refused")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	mode := os.FileMode(0600)
	if dir {
		mode = 0700
	}
	if !ok || st.Uid != uint32(os.Getuid()) || info.Mode().Perm() != mode || info.IsDir() != dir || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("p27 ownership refused")
	}
	return nil
}

// NewP27Qualification accepts only a private per-run data slot. It does not
// configure agents, a provider, a tunnel, Computer host, or a browser executor.
// Keychain startup is gated BEFORE New/Run (whose recovery accesses the vault).
func NewP27Qualification(data, run, team string) (*Daemon, error) {
	refuse := errors.New("p27 configuration refused")
	canonical, err := filepath.EvalSymlinks(data)
	if err != nil || canonical != data || !filepath.IsAbs(data) {
		return nil, refuse
	}
	root := filepath.Dir(data)
	if filepath.Base(data) != "a" && filepath.Base(data) != "b" {
		return nil, refuse
	}
	if !strings.HasPrefix(filepath.Base(root), "cbp27-system.") || filepath.Dir(root) != "/private/tmp" || run != filepath.Join(data, "run") {
		return nil, refuse
	}
	for _, p := range []string{root, data} {
		if p27Private(p, true) != nil {
			return nil, refuse
		}
	}
	marker := filepath.Join(data, "owner.json")
	if p27Private(marker, false) != nil {
		return nil, refuse
	}
	f, err := os.Open(marker)
	if err != nil {
		return nil, refuse
	}
	var owner P27Owner
	dec := json.NewDecoder(io.LimitReader(f, 4097))
	dec.DisallowUnknownFields()
	err = dec.Decode(&owner)
	var trailing any
	end := dec.Decode(&trailing)
	f.Close()
	teamPattern := regexp.MustCompile(`^[A-Z0-9]{10}$`)
	identityMetadata := p27SHA.MatchString(owner.DaemonSHA256) && p27CDHash.MatchString(owner.DaemonCDHash) && len(owner.DaemonRequirement) > 0 && len(owner.DaemonRequirement) <= 1024 && p27SHA.MatchString(owner.HelperSHA256) && p27CDHash.MatchString(owner.HelperCDHash) && len(owner.HelperRequirement) > 0 && len(owner.HelperRequirement) <= 1024
	if err != nil || end != io.EOF || owner.Schema != "codebridge.p27.external.v1" || !p27Hex.MatchString(owner.RunID) || owner.Team != team || !teamPattern.MatchString(team) || !teamPattern.MatchString(owner.HelperTeam) || !identityMetadata {
		return nil, refuse
	}
	if owner.Backend != "memory" && owner.Backend != "keychain" {
		return nil, refuse
	}
	if owner.Backend == "keychain" {
		if !owner.SystemApproved || owner.HelperTeam == owner.Team {
			return nil, errors.New("p27 DeveloperID gate blocked")
		}
		self, err := os.Executable()
		if err != nil {
			return nil, refuse
		}
		verify := exec.Command("/usr/bin/codesign", "--verify", "--strict", self)
		verify.Env = []string{"PATH=/usr/bin:/bin"}
		verify.Stdout = io.Discard
		verify.Stderr = io.Discard
		if verify.Run() != nil {
			return nil, refuse
		}
		cmd := exec.Command("/usr/bin/codesign", "-dv", "--verbose=4", self)
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		body, readErr := os.ReadFile(self)
		sum := sha256.Sum256(body)
		dr := exec.Command("/usr/bin/codesign", "-d", "-r-", self)
		dr.Env = []string{"PATH=/usr/bin:/bin"}
		designated, drErr := dr.CombinedOutput()
		if err != nil || readErr != nil || drErr != nil || hex.EncodeToString(sum[:]) != owner.DaemonSHA256 || !bytes.Contains(out, []byte("Authority=Developer ID Application:")) || !bytes.Contains(out, []byte("TeamIdentifier="+team+"\n")) || !bytes.Contains(out, []byte("Identifier=com.codebridge.daemon\n")) || !bytes.Contains(out, []byte("CDHash="+owner.DaemonCDHash+"\n")) || !bytes.Contains(designated, []byte(owner.DaemonRequirement)) {
			return nil, errors.New("p27 DeveloperID gate blocked")
		}
	}
	db := filepath.Join(data, "runtime.db")
	if _, err := os.Lstat(db); err == nil && p27Private(db, false) != nil {
		return nil, refuse
	}
	store, err := OpenRuntimeStore(db)
	if err != nil {
		return nil, refuse
	}
	fail := func() (*Daemon, error) { store.Close(); return nil, refuse }
	install, err := credentialStore(store).StoreInstallID()
	if err != nil || install == "" {
		return fail()
	}
	state := &p27ExternalState{owner: owner, data: data, install: install, store: credentialStore(store)}
	ledgerPath := filepath.Join(data, "ledger.json")
	if _, err := os.Lstat(ledgerPath); err == nil {
		if p27Private(ledgerPath, false) != nil {
			return fail()
		}
		body, err := os.ReadFile(ledgerPath)
		var previous p27Ledger
		if err != nil || json.Unmarshal(body, &previous) != nil || previous.InstallID != install || previous.RunID != owner.RunID || previous.Backend != owner.Backend {
			return fail()
		}
	}
	if state.ledger("OPEN") != nil {
		return fail()
	}
	cfg := DefaultConfig()
	cfg.DataDir, cfg.RunDir, cfg.RuntimeDB = data, run, db
	cfg.MCPSocket, cfg.HostSocket = filepath.Join(run, "mcp.sock"), filepath.Join(run, "hostipc.sock")
	cfg.Tunnel.Enabled = false
	cfg.Tunnel.TokenFile, cfg.Tunnel.HealthSocket = filepath.Join(run, "ingress-token"), filepath.Join(run, "unused-health")
	cfg.LogFile, cfg.AppTeamID, cfg.AppBundleID = "", team, "com.codebridge.app"
	cfg.Phase0Debug, cfg.WidgetSpike = false, false
	cfg.Store, cfg.Version = store, "p27-external-qualification-only"
	if owner.Backend == "memory" {
		cfg.Secrets = newMemorySecretStore()
	}
	d, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		return fail()
	}
	p27States.Store(d, state)
	return d, nil
}

func (s *p27ExternalState) ledger(status string) error {
	refs := []string{"sec_" + s.owner.RunID[:32]}
	rows, err := s.store.ListCredentials(false)
	if err != nil {
		return err
	}
	for _, row := range rows {
		refs = append(refs, row.KeychainRef)
	}
	body, err := json.Marshal(p27Ledger{Schema: "codebridge.p27.ledger.v1", RunID: s.owner.RunID, InstallID: s.install, Backend: s.owner.Backend, State: status, OwnedRefs: refs})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.data, ".ledger-*")
	if err != nil {
		return err
	}
	path := f.Name()
	defer os.Remove(path)
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(path, filepath.Join(s.data, "ledger.json"))
	}
	if err != nil {
		return err
	}
	dir, err := os.Open(s.data)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

type p27Input struct {
	Action       string `json:"action"`
	RunID        string `json:"run_id"`
	CredentialID string `json:"credential_id"`
	Revision     int64  `json:"revision"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	ForeignRef   string `json:"foreign_ref"`
}

type p27Result struct {
	RunID        string `json:"run_id"`
	InstallID    string `json:"install_id"`
	PID          int    `json:"pid"`
	CredentialID string `json:"credential_id"`
	Revision     int64  `json:"revision"`
	Origin       string `json:"origin"`
	Matched      bool   `json:"matched"`
	Absent       bool   `json:"absent"`
	Empty        bool   `json:"empty"`
	Backend      string `json:"backend"`
}

func registerP27Qualification(d *Daemon, server *hostipc.Server) {
	value, ok := p27States.Load(d)
	if !ok {
		return
	}
	state := value.(*p27ExternalState)
	server.Handle("p27.qualify", func(_ context.Context, c *hostipc.Conn, raw json.RawMessage) (any, *hostipc.Error) {
		if gate := d.credentialVaultGate(c); gate != nil {
			return nil, gate
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		refuse := func() (any, *hostipc.Error) {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, "p27_refused", "qualification refused")
		}
		var in p27Input
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || in.RunID != state.owner.RunID {
			return refuse()
		}
		result := p27Result{RunID: in.RunID, InstallID: state.install, PID: os.Getpid(), Backend: state.owner.Backend, Origin: "https://p27.example.test:443"}
		label := "P27-" + in.RunID
		orphan := "sec_" + in.RunID[:32]
		cs := credentialStore(d.cfg.Store)
		vault, err := d.secretStore()
		if err != nil {
			return refuse()
		}
		if in.Action == "cleanup" {
			if state.ledger("CLEANUP_PENDING") != nil {
				return refuse()
			}
			refs, err := vault.List()
			if err != nil {
				return refuse()
			}
			failed := false
			for _, ref := range refs {
				if vault.Delete(ref) != nil {
					failed = true
				}
				got, err := vault.Read(ref)
				got.Clear()
				if !errors.Is(err, ErrSecretNotFound) {
					failed = true
				}
			}
			refs, err = vault.List()
			if failed || err != nil || len(refs) != 0 || state.ledger("CLOSED") != nil {
				return refuse()
			}
			result.Empty, result.Absent = true, true
			return result, nil
		}
		if in.Action == "namespace" {
			if !p27Ref.MatchString(in.ForeignRef) {
				return refuse()
			}
			if row, err := cs.GetCredential(in.ForeignRef); err == nil && row.ID != "" {
				return refuse()
			}
			otherSlot := "b"
			if filepath.Base(state.data) == "b" {
				otherSlot = "a"
			}
			otherData := filepath.Join(filepath.Dir(state.data), otherSlot)
			if p27Private(otherData, true) != nil || p27Private(filepath.Join(otherData, "ledger.json"), false) != nil || p27Private(filepath.Join(otherData, "runtime.db"), false) != nil {
				return refuse()
			}
			body, err := os.ReadFile(filepath.Join(otherData, "ledger.json"))
			var ledger p27Ledger
			if err != nil || json.Unmarshal(body, &ledger) != nil || ledger.RunID != in.RunID || ledger.Backend != state.owner.Backend || ledger.InstallID == state.install {
				return refuse()
			}
			other, err := OpenRuntimeStore(filepath.Join(otherData, "runtime.db"))
			if err != nil {
				return refuse()
			}
			foreign, foreignErr := credentialStore(other).GetCredential(in.ForeignRef)
			otherInstall, installErr := credentialStore(other).StoreInstallID()
			closeErr := other.Close()
			if foreignErr != nil || installErr != nil || closeErr != nil || otherInstall != ledger.InstallID || foreign.Label != label || foreign.Origin != result.Origin || foreign.Lifecycle != "ready" || foreign.KeychainRef != in.ForeignRef {
				return refuse()
			}
			got, err := vault.Read(in.ForeignRef)
			got.Clear()
			if !errors.Is(err, ErrSecretNotFound) {
				return refuse()
			}
			refs, err := vault.List()
			if err != nil {
				return refuse()
			}
			for _, ref := range refs {
				if ref == in.ForeignRef {
					return refuse()
				}
			}
			result.Absent = true
			return result, nil
		}
		if in.Action == "orphan" {
			if !p27Hex.MatchString(in.Username) || !p27Hex.MatchString(in.Password) || state.ledger("OPEN") != nil {
				return refuse()
			}
			m := SecretMaterial{Username: []byte(in.Username), Password: []byte(in.Password)}
			defer m.Clear()
			if vault.Write(orphan, m) != nil {
				return refuse()
			}
			result.CredentialID = orphan
			return result, nil
		}
		if in.Action == "create" {
			rows, err := cs.ListCredentials(false)
			if err != nil || len(rows) != 0 || !p27Hex.MatchString(in.Username) || !p27Hex.MatchString(in.Password) || state.ledger("OPEN") != nil {
				return refuse()
			}
			// Keep the concrete pointer. Assigning a nil *browserError to the
			// existing error interface makes a successful create look refused.
			meta, backendErr := d.credentialCreate(label, result.Origin, in.Username, in.Password, "")
			if backendErr != nil {
				return refuse()
			}
			result.CredentialID, result.Revision = meta.ID, meta.Revision
			return result, nil
		}
		if in.Action == "absent" && in.CredentialID == orphan {
			got, err := vault.Read(orphan)
			got.Clear()
			if !errors.Is(err, ErrSecretNotFound) {
				return refuse()
			}
			result.Absent = true
			result.CredentialID = orphan
			return result, nil
		}
		if !p27Ref.MatchString(in.CredentialID) {
			return refuse()
		}
		row, err := cs.GetCredential(in.CredentialID)
		if err != nil || row.ID != in.CredentialID || row.KeychainRef != row.ID || row.Label != label || row.Origin != result.Origin || row.Revision != in.Revision {
			return refuse()
		}
		result.CredentialID, result.Revision = row.ID, row.Revision
		switch in.Action {
		case "match":
			if row.Lifecycle != "ready" || !p27Hex.MatchString(in.Username) || !p27Hex.MatchString(in.Password) {
				return refuse()
			}
			got, err := vault.Read(row.KeychainRef)
			defer got.Clear()
			if err != nil {
				return refuse()
			}
			result.Matched = bytes.Equal(got.Username, []byte(in.Username)) && bytes.Equal(got.Password, []byte(in.Password))
		case "update":
			if row.Lifecycle != "ready" || !p27Hex.MatchString(in.Username) || !p27Hex.MatchString(in.Password) || state.ledger("OPEN") != nil {
				return refuse()
			}
			meta, backendErr := d.credentialUpdate(row.ID, in.Revision, label, result.Origin, in.Username, in.Password)
			if backendErr != nil {
				return refuse()
			}
			result.Revision = meta.Revision
		case "delete":
			if _, err := d.credentialDelete(row.ID, in.Revision); err != nil {
				return refuse()
			}
			got, err := vault.Read(row.ID)
			got.Clear()
			if !errors.Is(err, ErrSecretNotFound) || vault.Delete(row.ID) != nil {
				return refuse()
			}
			result.Absent = true
		case "absent":
			got, err := vault.Read(row.ID)
			got.Clear()
			if !errors.Is(err, ErrSecretNotFound) {
				return refuse()
			}
			result.Absent = true
		default:
			return refuse()
		}
		return result, nil
	})
}
