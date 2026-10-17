//go:build darwin && p27qualification

package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func p27ExternalTestData(t *testing.T, backend string) (string, string) {
	t.Helper()
	root, err := os.MkdirTemp("/private/tmp", "cbp27-system.")
	if err != nil {
		t.Fatal("private root unavailable")
	}
	t.Cleanup(func() {
		if os.RemoveAll(root) != nil {
			t.Error("private cleanup failed")
		}
	})
	data := filepath.Join(root, "a")
	if os.Mkdir(data, 0700) != nil {
		t.Fatal("private slot unavailable")
	}
	owner := P27Owner{Schema: "codebridge.p27.external.v1", RunID: strings.Repeat("a", 48), Backend: backend, Team: "ABCDEFGHIJ", HelperTeam: "ABCDEFGHIJ", DaemonSHA256: strings.Repeat("f", 64), DaemonCDHash: strings.Repeat("0", 40), DaemonRequirement: "designated => daemon", HelperSHA256: strings.Repeat("e", 64), HelperCDHash: strings.Repeat("1", 40), HelperRequirement: "designated => helper"}
	body, _ := json.Marshal(owner)
	if os.WriteFile(filepath.Join(data, "owner.json"), body, 0600) != nil {
		t.Fatal("private marker unavailable")
	}
	return data, filepath.Join(data, "run")
}

func TestP27ExternalQualificationGate(t *testing.T) {
	t.Run("KeychainGatePrecedesDBAndBackend", func(t *testing.T) {
		data, run := p27ExternalTestData(t, "keychain")
		if _, err := NewP27Qualification(data, run, "ABCDEFGHIJ"); err == nil {
			t.Fatal("system gate bypassed")
		}
		if _, err := os.Stat(filepath.Join(data, "runtime.db")); !os.IsNotExist(err) {
			t.Fatal("blocked gate touched DB")
		}
	})
	t.Run("KeychainRequiresDistinctHelperTeamBeforeDB", func(t *testing.T) {
		data, run := p27ExternalTestData(t, "keychain")
		marker := filepath.Join(data, "owner.json")
		body, err := os.ReadFile(marker)
		if err != nil {
			t.Fatal("marker unavailable")
		}
		var owner P27Owner
		if json.Unmarshal(body, &owner) != nil {
			t.Fatal("marker invalid")
		}
		owner.SystemApproved = true
		body, _ = json.Marshal(owner)
		if os.WriteFile(marker, body, 0600) != nil {
			t.Fatal("marker update failed")
		}
		if _, err := NewP27Qualification(data, run, "ABCDEFGHIJ"); err == nil {
			t.Fatal("same-Team helper accepted")
		}
		if _, err := os.Stat(filepath.Join(data, "runtime.db")); !os.IsNotExist(err) {
			t.Fatal("distinct-Team gate touched DB")
		}
	})
	t.Run("PrivateMarkerRequired", func(t *testing.T) {
		data, run := p27ExternalTestData(t, "memory")
		if os.Chmod(filepath.Join(data, "owner.json"), 0644) != nil {
			t.Fatal("mode setup failed")
		}
		if _, err := NewP27Qualification(data, run, "ABCDEFGHIJ"); err == nil {
			t.Fatal("public marker accepted")
		}
	})
	t.Run("SymlinkSlotRejected", func(t *testing.T) {
		data, _ := p27ExternalTestData(t, "memory")
		alias := filepath.Join(filepath.Dir(data), "b")
		if os.Symlink(data, alias) != nil {
			t.Fatal("alias setup failed")
		}
		if _, err := NewP27Qualification(alias, filepath.Join(alias, "run"), "ABCDEFGHIJ"); err == nil {
			t.Fatal("alias accepted")
		}
	})
	t.Run("MemoryBackendNeverPersistsMaterial", func(t *testing.T) {
		data, run := p27ExternalTestData(t, "memory")
		d, err := NewP27Qualification(data, run, "ABCDEFGHIJ")
		if err != nil {
			t.Fatal("memory configuration refused")
		}
		material := SecretMaterial{Username: []byte(strings.Repeat("b", 48)), Password: []byte(strings.Repeat("c", 48))}
		defer material.Clear()
		ref := "sec_" + strings.Repeat("d", 32)
		vault, err := d.secretStore()
		if err != nil || vault.Write(ref, material) != nil {
			t.Fatal("memory write failed")
		}
		if d.Config().Store.Close() != nil {
			t.Fatal("store close failed")
		}
		reopened, err := NewP27Qualification(data, run, "ABCDEFGHIJ")
		if err != nil {
			t.Fatal("memory reopen refused")
		}
		defer reopened.Config().Store.Close()
		next, err := reopened.secretStore()
		if err != nil {
			t.Fatal("memory backend unavailable")
		}
		got, err := next.Read(ref)
		got.Clear()
		if err != ErrSecretNotFound {
			t.Fatal("memory falsely persisted material")
		}
		for _, name := range []string{"owner.json", "ledger.json"} {
			body, err := os.ReadFile(filepath.Join(data, name))
			if err != nil || strings.Contains(string(body), string(material.Username)) || strings.Contains(string(body), string(material.Password)) {
				t.Fatal("ledger confidentiality failed")
			}
		}
	})
}
