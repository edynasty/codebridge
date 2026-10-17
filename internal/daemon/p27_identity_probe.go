//go:build darwin && p27qualification

package daemon

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// P27IdentityProbe never exports material. The helper has a separately signed,
// independently verified DR; the driver must compare that DR to the owner DR.
// Status 2 is narrowly an actual authorization refusal; not-found stays 3.
func P27IdentityProbe(data, ref, action string) int {
	if !p27Ref.MatchString(ref) || (action != "control" && action != "reject" && action != "cleanup") {
		return 1
	}
	physical, err := filepath.EvalSymlinks(data)
	root := filepath.Dir(data)
	if err != nil || physical != data || filepath.Dir(root) != "/private/tmp" || !strings.HasPrefix(filepath.Base(root), "cbp27-system.") || (filepath.Base(data) != "a" && filepath.Base(data) != "b") || p27Private(root, true) != nil || p27Private(data, true) != nil {
		return 1
	}
	markerPath := filepath.Join(data, "owner.json")
	if p27Private(markerPath, false) != nil {
		return 1
	}
	body, err := os.ReadFile(markerPath)
	var owner P27Owner
	if err != nil || len(body) > 4096 || json.Unmarshal(body, &owner) != nil || owner.Schema != "codebridge.p27.external.v1" || owner.Backend != "keychain" || !owner.SystemApproved || !p27Hex.MatchString(owner.RunID) {
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		return 1
	}
	verify := exec.Command("/usr/bin/codesign", "--verify", "--strict", self)
	verify.Env = []string{"PATH=/usr/bin:/bin"}
	verify.Stdout, verify.Stderr = io.Discard, io.Discard
	if verify.Run() != nil {
		return 1
	}
	cmd := exec.Command("/usr/bin/codesign", "-dv", "--verbose=4", self)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	signature, err := cmd.CombinedOutput()
	selfBody, readErr := os.ReadFile(self)
	sum := sha256.Sum256(selfBody)
	dr := exec.Command("/usr/bin/codesign", "-d", "-r-", self)
	dr.Env = []string{"PATH=/usr/bin:/bin"}
	designated, drErr := dr.CombinedOutput()
	if err != nil || readErr != nil || drErr != nil || hex.EncodeToString(sum[:]) != owner.HelperSHA256 || !bytes.Contains(signature, []byte("Authority=Developer ID Application:")) || !bytes.Contains(signature, []byte("TeamIdentifier="+owner.HelperTeam+"\n")) || !bytes.Contains(signature, []byte("Identifier=com.codebridge.p27.identity-helper\n")) || !bytes.Contains(signature, []byte("CDHash="+owner.HelperCDHash+"\n")) || !bytes.Contains(designated, []byte(owner.HelperRequirement)) {
		return 1
	}
	ledgerPath := filepath.Join(data, "ledger.json")
	if p27Private(ledgerPath, false) != nil {
		return 1
	}
	body, err = os.ReadFile(ledgerPath)
	var ledger p27Ledger
	if err != nil || json.Unmarshal(body, &ledger) != nil || ledger.RunID != owner.RunID || ledger.Backend != "keychain" || ledger.InstallID == "" {
		return 1
	}
	if p27Private(filepath.Join(data, "runtime.db"), false) != nil {
		return 1
	}
	store, err := OpenRuntimeStore(filepath.Join(data, "runtime.db"))
	if err != nil {
		return 1
	}
	defer store.Close()
	cs := credentialStore(store)
	install, err := cs.StoreInstallID()
	if err != nil || install != ledger.InstallID {
		return 1
	}
	row, err := cs.GetCredential(ref)
	if action != "cleanup" && (err != nil || row.ID != ref || row.KeychainRef != ref || row.Label != "P27-"+owner.RunID || row.Origin != "https://p27.example.test:443" || row.Lifecycle != "ready") {
		return 1
	}
	own := newKeychainSecretStore(install + "-p27helper")
	ownedRef := "sec_" + owner.RunID[:32]
	helperLedger := filepath.Join(data, "helper-ledger.json")
	writeLedger := func(status string) bool {
		payload, _ := json.Marshal(p27Ledger{Schema: "codebridge.p27.helper-ledger.v1", RunID: owner.RunID, InstallID: install + "-p27helper", Backend: "keychain", State: status, OwnedRefs: []string{ownedRef}})
		file, err := os.CreateTemp(data, ".helper-ledger-*")
		if err != nil {
			return false
		}
		pending := file.Name()
		defer os.Remove(pending)
		_, err = file.Write(payload)
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil || closeErr != nil || os.Rename(pending, helperLedger) != nil {
			return false
		}
		dir, err := os.Open(data)
		if err != nil {
			return false
		}
		defer dir.Close()
		return dir.Sync() == nil
	}
	if action == "control" {
		if _, err := os.Lstat(helperLedger); !os.IsNotExist(err) {
			return 1
		}
		if !writeLedger("OPEN") {
			return 1
		}
		var random [48]byte
		if _, err := rand.Read(random[:]); err != nil {
			return 1
		}
		material := SecretMaterial{Username: []byte(hex.EncodeToString(random[:24])), Password: []byte(hex.EncodeToString(random[24:]))}
		clear(random[:])
		defer material.Clear()
		if own.Write(ownedRef, material) != nil {
			return 1
		}
		got, err := own.Read(ownedRef)
		defer got.Clear()
		if err != nil || !bytes.Equal(got.Username, material.Username) || !bytes.Equal(got.Password, material.Password) {
			return 1
		}
		return 0
	}
	if p27Private(helperLedger, false) != nil {
		return 1
	}
	body, err = os.ReadFile(helperLedger)
	var helper p27Ledger
	if err != nil || json.Unmarshal(body, &helper) != nil || helper.InstallID != install+"-p27helper" || helper.RunID != owner.RunID {
		return 1
	}
	if action == "cleanup" {
		if !writeLedger("CLEANUP_PENDING") {
			return 1
		}
		deleteErr := own.Delete(ownedRef)
		got, err := own.Read(ownedRef)
		got.Clear()
		refs, listErr := own.List()
		if deleteErr != nil || !errors.Is(err, ErrSecretNotFound) || listErr != nil || len(refs) != 0 || !writeLedger("CLOSED") {
			return 1
		}
		return 0
	}
	got, err := newKeychainSecretStore(install).Read(ref)
	got.Clear()
	if err == nil {
		return 0
	}
	if errors.Is(err, ErrSecretNotFound) {
		return 3
	}
	if errors.Is(err, ErrSecretUnavailable) && (strings.HasSuffix(err.Error(), "(OSStatus -25308)") || strings.HasSuffix(err.Error(), "(OSStatus -25293)")) {
		return 2
	}
	return 1
}
