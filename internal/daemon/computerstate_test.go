package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

const (
	testArbiterA = "11111111-1111-4111-8111-111111111111"
	testArbiterB = "22222222-2222-4222-8222-222222222222"
)

// fakePeer is a computerStatePeer that needs no socket and no code signing, so
// the ownership, gate and ordering rules can be exercised deterministically.
type fakePeer struct {
	roleValue  hostipc.Role
	signed     bool
	minorValue int
	caps       []hostipc.Capability
}

func (p *fakePeer) role() hostipc.Role {
	return p.roleValue
}

func (p *fakePeer) signatureVerified() bool {
	return p.signed
}

func (p *fakePeer) minor() int {
	return p.minorValue
}

func (p *fakePeer) capabilities() []hostipc.Capability {
	return p.caps
}

func (p *fakePeer) conn() *hostipc.Conn { return nil }

func appPeer() *fakePeer {
	return &fakePeer{
		roleValue: hostipc.RoleApp, signed: true, minorValue: computerStateMinMinor,
		caps: []hostipc.Capability{hostipc.CapComputerState},
	}
}

// testComputerStorePath creates a durable store on disk with one
// ComputerSession and returns its path, so a test can close and reopen it.
func testComputerStorePath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runtime.db")
	seed, err := runtime.Open(path)
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	now := time.Now().UTC()
	err = seed.Update(func(tx *runtime.Tx) error {
		if err := tx.PutSession(runtime.Session{
			ID: "ses_t", CallerClass: runtime.CallerLocalUI, Status: runtime.SessionOpen,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return tx.PutComputerSession(runtime.ComputerSession{
			ID: "cmp_a", SessionID: "ses_t", Target: "display:1", State: runtime.ComputerStarting,
			Controller: runtime.Controller{Kind: runtime.ControllerNone},
			CreatedAt:  now, UpdatedAt: now,
		})
	})
	if err != nil {
		t.Fatalf("seed store: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}
	return path
}

// testComputerStore opens the durable store the daemon tests report against.
func testComputerStore(t *testing.T) Store {
	t.Helper()
	store, err := OpenRuntimeStore(testComputerStorePath(t))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// rawSession renders one session snapshot for the wire params.
func rawSession(id, state, controller string, epoch, geometry int64, hold bool) map[string]any {
	return map[string]any{
		"computer_session_id": id,
		"state":               state,
		"controller":          controller,
		"controller_epoch":    epoch,
		"geometry_generation": geometry,
		"human_hold":          hold,
	}
}

// statePayload builds a valid computer.state params map; tests delete or
// replace keys to exercise the required-field and type checks.
func statePayload(instance string, sequence int64, reason string, sessions ...map[string]any) map[string]any {
	if sessions == nil {
		sessions = []map[string]any{}
	}
	return map[string]any{
		"arbiter_instance": instance,
		"sequence":         sequence,
		"reason":           reason,
		"environment":      "available",
		"permissions": map[string]any{
			"screen_recording": "granted",
			"accessibility":    "granted",
			"input_monitoring": "granted",
		},
		"sessions": sessions,
	}
}

func mustMarshal(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	return raw
}

func reportState(t *testing.T, d *Daemon, peer computerStatePeer, payload map[string]any) (computerStateResult, *hostipc.Error) {
	t.Helper()
	res, herr := d.computerStateReport(peer, mustMarshal(t, payload))
	if herr != nil {
		return computerStateResult{}, herr
	}
	out, ok := res.(computerStateResult)
	if !ok {
		t.Fatalf("computer.state result = %#v", res)
	}
	return out, nil
}

func TestComputerStateRequiresDurablePersistence(t *testing.T) {
	// Reporting without persistence must reject rather than fabricate an ACK.
	plain := testDaemon(t, nil)
	if _, herr := plain.computerStateReport(appPeer(), mustMarshal(t, statePayload(testArbiterA, 1, "reset"))); herr == nil {
		t.Fatal("computer.state served without a durable store")
	} else if herr.Code != hostipc.CodeUnsupported {
		t.Fatalf("code = %d, want %d", herr.Code, hostipc.CodeUnsupported)
	}

	// A store wired but without the Computer-state port is still unsupported.
	partial := testDaemon(t, func(cfg *Config) { cfg.Store = statsOnlyStore{Store: testComputerStore(t)} })
	if _, herr := partial.computerStateReport(appPeer(), mustMarshal(t, statePayload(testArbiterA, 1, "reset"))); herr == nil {
		t.Fatal("computer.state served by a store without the port")
	} else if herr.Code != hostipc.CodeUnsupported {
		t.Fatalf("code = %d, want %d", herr.Code, hostipc.CodeUnsupported)
	}
}

func TestComputerStateGateRejectsUnprivilegedReporters(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	payload := statePayload(testArbiterA, 1, "reset")

	unsigned := appPeer()
	unsigned.signed = false
	if _, herr := d.computerStateReport(unsigned, mustMarshal(t, payload)); herr == nil {
		t.Fatal("an unsigned app peer reported state")
	} else if herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("code = %d, want %d", herr.Code, hostipc.CodeRoleForbidden)
	}

	for name, peer := range map[string]*fakePeer{
		"diagnostics": {roleValue: hostipc.RoleDiagnostics, signed: true, minorValue: computerStateMinMinor,
			caps: []hostipc.Capability{hostipc.CapComputerState}},
		"harness": {roleValue: hostipc.RoleHarness, signed: true, minorValue: computerStateMinMinor,
			caps: []hostipc.Capability{hostipc.CapComputerState}},
	} {
		if _, herr := d.computerStateReport(peer, mustMarshal(t, payload)); herr == nil {
			t.Fatalf("%s reported computer state", name)
		} else if herr.Code != hostipc.CodeRoleForbidden {
			t.Fatalf("%s: code = %d, want %d", name, herr.Code, hostipc.CodeRoleForbidden)
		}
	}

	// The negotiated capability and minor are both required.
	minorZero := appPeer()
	minorZero.minorValue = 0
	if _, herr := d.computerStateReport(minorZero, mustMarshal(t, payload)); herr == nil {
		t.Fatal("minor 0 reported computer state")
	} else if herr.Data == nil || herr.Data.Reason != "computer_state_not_negotiated" {
		t.Fatalf("minor 0 error = %+v", herr)
	}
	noCap := appPeer()
	noCap.caps = nil
	if _, herr := d.computerStateReport(noCap, mustMarshal(t, payload)); herr == nil {
		t.Fatal("a peer without the capability reported computer state")
	} else if herr.Data == nil || herr.Data.Reason != "computer_state_not_negotiated" {
		t.Fatalf("capability error = %+v", herr)
	}
	if state, err := store.(ComputerStateStore).ComputerHostState(); err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	} else if state.Sequence != 0 || state.Reporting {
		t.Fatalf("a rejected reporter advanced durable state: %+v", state)
	}
}

func TestComputerStateReportCommitsAndAcknowledges(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	peer := appPeer()

	res, herr := reportState(t, d, peer, statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false)))
	if herr != nil {
		t.Fatalf("computer.state: %v", herr)
	}
	if res.ArbiterInstance != testArbiterA || res.Sequence != 1 || res.JournalPos < 1 {
		t.Fatalf("result = %+v", res)
	}
	state, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if !state.Reporting || state.Sequence != 1 {
		t.Fatalf("host state = %+v", state)
	}
	// The read-model reaches both health surfaces.
	health := computerHealthOf(store)
	if !health.Wired || !health.Reporting || health.Sequence != 1 || health.JournalPos != res.JournalPos {
		t.Fatalf("health read-model = %+v", health)
	}
	if health.Permissions == nil || health.Permissions.ScreenRecording != "granted" {
		t.Fatalf("health permissions = %+v", health.Permissions)
	}
	if computerHealthOf(statsOnlyStore{Store: store}).Wired {
		t.Fatal("a store without the port reported wired computer health")
	}
}

func TestComputerStateOwnershipFencesSecondOwner(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	first := appPeer()
	second := appPeer()

	if _, herr := reportState(t, d, first, statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("first report: %v", herr)
	}
	// A competing connection is refused until the owner's disconnect has been
	// committed: stealing ownership could let a reset bypass the ordered
	// disconnect journal entry.
	if _, herr := reportState(t, d, second, statePayload(testArbiterB, 1, "reset")); herr == nil {
		t.Fatal("a second owner was accepted while the first was bound")
	} else if herr.Data == nil || herr.Data.Reason != "computer_state_owned" {
		t.Fatalf("second owner error = %+v", herr)
	}
	// A gap and a stale sequence are refused by the gate before the store.
	if _, herr := reportState(t, d, first, statePayload(testArbiterA, 3, "suspension")); herr == nil {
		t.Fatal("a sequence gap was accepted")
	} else if herr.Data == nil || herr.Data.Reason != "sequence_gap" {
		t.Fatalf("gap error = %+v", herr)
	}
	// The owner's connection is lost: the disconnect hook releases it and
	// commits the durable suspension. Only now can a new owner bind.
	d.computerStateLost(first)
	if _, herr := reportState(t, d, second, statePayload(testArbiterB, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("new owner after disconnect: %v", herr)
	}
	// The instance that was released can never be presented again. The exact
	// reason belongs to the durable fence (runtime owns it); what matters here is
	// that the reuse is refused and does not take effect.
	beforeReuse, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if _, herr := reportState(t, d, second, statePayload(testArbiterA, 1, "reset")); herr == nil {
		t.Fatal("a released arbiter instance was reused")
	} else if herr.Data != nil && herr.Data.Reason == "" {
		t.Fatalf("reuse refusal carried no stable reason: %+v", herr)
	}
	afterReuse, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if beforeReuse != afterReuse {
		t.Fatalf("a refused reuse changed durable state: %+v -> %+v", beforeReuse, afterReuse)
	}
	// The refused reuse did not disturb the live binding.
	if _, herr := reportState(t, d, second, statePayload(testArbiterB, 2, "suspension", rawSession("cmp_a", "suspended", "none", 1, 1, true))); herr != nil {
		t.Fatalf("report after a refused reuse: %v", herr)
	}
	// A duplicate retransmission returns the original acknowledgement.
	dup, herr := reportState(t, d, second, statePayload(testArbiterB, 2, "suspension", rawSession("cmp_a", "suspended", "none", 1, 1, true)))
	if herr != nil {
		t.Fatalf("duplicate: %v", herr)
	}
	if dup.JournalPos == 0 {
		t.Fatalf("duplicate result = %+v", dup)
	}
	// A changed payload at the same sequence is refused by the durable store.
	changed := statePayload(testArbiterB, 2, "suspension", rawSession("cmp_a", "suspended", "none", 1, 1, true))
	changed["environment"] = "off_console"
	if _, herr := reportState(t, d, second, changed); herr == nil {
		t.Fatal("a changed payload at the accepted sequence was accepted")
	} else if herr.Data == nil || herr.Data.Reason != "duplicate_conflict" {
		t.Fatalf("conflict error = %+v", herr)
	}
}

// TestComputerStateConcurrentOwnersRaceSafely pins the serialized ownership
// decision: two connections racing for the single reporting slot must produce
// exactly one owner, never two accepted reports that interleave claim -> Apply
// -> commit.
func TestComputerStateConcurrentOwnersRaceSafely(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	peers := []*fakePeer{appPeer(), appPeer()}
	instances := []string{testArbiterA, testArbiterB}

	type outcome struct {
		index int
		herr  *hostipc.Error
	}
	// Build the payloads on the test goroutine: t.Fatalf must not run inside the
	// racing goroutines.
	payloads := make([]json.RawMessage, len(peers))
	for i, instance := range instances {
		payloads[i] = mustMarshal(t, statePayload(instance, 1, "reset",
			rawSession("cmp_a", "starting", "none", 0, 0, false)))
	}
	results := make(chan outcome, len(peers))
	var wg sync.WaitGroup
	for i, peer := range peers {
		wg.Add(1)
		go func(i int, peer *fakePeer) {
			defer wg.Done()
			_, herr := d.computerStateReport(peer, payloads[i])
			results <- outcome{index: i, herr: herr}
		}(i, peer)
	}
	wg.Wait()
	close(results)

	accepted, refused := 0, 0
	for res := range results {
		if res.herr == nil {
			accepted++
			continue
		}
		refused++
		if res.herr.Data == nil || res.herr.Data.Reason != "computer_state_owned" {
			t.Fatalf("loser %d error = %+v, want computer_state_owned", res.index, res.herr)
		}
	}
	if accepted != 1 || refused != 1 {
		t.Fatalf("accepted=%d refused=%d, want exactly one owner", accepted, refused)
	}
	// The durable head holds exactly the winner's instance at sequence 1.
	state, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if !state.Reporting || state.Sequence != 1 {
		t.Fatalf("durable head after the race: %+v", state)
	}
	if state.ArbiterInstance != testArbiterA && state.ArbiterInstance != testArbiterB {
		t.Fatalf("durable head instance = %q, want one of the racing instances", state.ArbiterInstance)
	}
}

func TestComputerStateDisconnectSuspendsDurableAuthority(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	peer := appPeer()

	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("reset: %v", herr)
	}
	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 2, "controller_changed", rawSession("cmp_a", "active", "agent", 1, 1, false))); herr != nil {
		t.Fatalf("agent control: %v", herr)
	}

	d.computerStateLost(peer)
	state, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Reporting {
		t.Fatalf("disconnect left the host reporting: %+v", state)
	}
	if state.ArbiterInstance != testArbiterA || state.Sequence != 2 {
		t.Fatalf("disconnect changed the arbiter head: %+v", state)
	}
	// A report on the released instance is refused: a non-reset continuation is
	// rejected by the gate, and presenting it as a fresh reset is rejected by the
	// durable instance fence (runtime owns that reason).
	for name, payload := range map[string]map[string]any{
		"continuation": statePayload(testArbiterA, 3, "suspension"),
		"fresh reset":  statePayload(testArbiterA, 1, "reset"),
	} {
		before, err := store.(ComputerStateStore).ComputerHostState()
		if err != nil {
			t.Fatalf("ComputerHostState: %v", err)
		}
		if _, herr := reportState(t, d, peer, payload); herr == nil {
			t.Fatalf("%s on a released instance was accepted", name)
		}
		after, err := store.(ComputerStateStore).ComputerHostState()
		if err != nil {
			t.Fatalf("ComputerHostState: %v", err)
		}
		if before != after {
			t.Fatalf("%s changed durable state: %+v -> %+v", name, before, after)
		}
	}
	// A connection that never reported is not the owner: its disconnect is a
	// no-op and does not disturb the durable read-model.
	other := appPeer()
	before, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	d.computerStateLost(other)
	after, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if before != after {
		t.Fatalf("a non-owner disconnect changed durable state: %+v -> %+v", before, after)
	}
}

func TestComputerStateStartupRecoveryIsFailClosed(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	peer := appPeer()

	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("reset: %v", herr)
	}
	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 2, "controller_changed", rawSession("cmp_a", "active", "agent", 1, 1, false))); herr != nil {
		t.Fatalf("agent control: %v", herr)
	}
	if err := d.recoverComputerStateOnStartup(); err != nil {
		t.Fatalf("recoverComputerStateOnStartup: %v", err)
	}
	state, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Reporting {
		t.Fatal("startup recovery left the host reporting")
	}
	if state.ArbiterInstance != testArbiterA || state.Sequence != 2 {
		t.Fatalf("startup recovery invented an arbiter epoch: %+v", state)
	}
	// A store whose recovery fails must stop startup and latch the fault, so the
	// host is never reported as available on an uncommitted projection.
	failing := testDaemon(t, func(cfg *Config) {
		cfg.Store = failingComputerStore{Store: store, cs: store.(ComputerStateStore)}
	})
	if err := failing.recoverComputerStateOnStartup(); err == nil {
		t.Fatal("a failing startup recovery was ignored")
	}
	if health := failing.computerHealth(); !health.Faulted || health.Reporting {
		t.Fatalf("health after a failed startup recovery = %+v, want faulted and unavailable", health)
	}
	// No store at all is not a failure: there is nothing to recover.
	if err := testDaemon(t, nil).recoverComputerStateOnStartup(); err != nil {
		t.Fatalf("recovery without a store: %v", err)
	}
}

func TestComputerStateRequiredFieldsAndTypes(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	peer := appPeer()

	base := func() map[string]any {
		return statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))
	}
	drop := func(field string) map[string]any {
		p := base()
		delete(p, field)
		return p
	}
	null := func(field string) map[string]any {
		p := base()
		p[field] = nil
		return p
	}
	cases := map[string]map[string]any{
		"missing arbiter_instance": drop("arbiter_instance"),
		"missing sequence":         drop("sequence"),
		"missing reason":           drop("reason"),
		"missing environment":      drop("environment"),
		"missing permissions":      drop("permissions"),
		"null permissions":         null("permissions"),
		"missing sessions":         drop("sessions"),
		"null sessions":            null("sessions"),
	}
	for name, payload := range cases {
		if _, herr := d.computerStateReport(peer, mustMarshal(t, payload)); herr == nil {
			t.Fatalf("%s: accepted", name)
		} else if herr.Code != hostipc.CodeInvalidParams {
			t.Fatalf("%s: code = %d, want %d", name, herr.Code, hostipc.CodeInvalidParams)
		}
	}

	// A missing nested permission, a missing counter, a missing human_hold and a
	// missing session field are all refused rather than read as zero/false.
	nested := map[string]any{
		"missing permission": func() map[string]any {
			p := base()
			delete(p["permissions"].(map[string]any), "accessibility")
			return p
		}(),
		"missing session id": func() map[string]any {
			p := base()
			delete(p["sessions"].([]map[string]any)[0], "computer_session_id")
			return p
		}(),
		"missing state": func() map[string]any {
			p := base()
			delete(p["sessions"].([]map[string]any)[0], "state")
			return p
		}(),
		"missing controller": func() map[string]any {
			p := base()
			delete(p["sessions"].([]map[string]any)[0], "controller")
			return p
		}(),
		"missing controller_epoch": func() map[string]any {
			p := base()
			delete(p["sessions"].([]map[string]any)[0], "controller_epoch")
			return p
		}(),
		"missing geometry_generation": func() map[string]any {
			p := base()
			delete(p["sessions"].([]map[string]any)[0], "geometry_generation")
			return p
		}(),
		"missing human_hold": func() map[string]any {
			p := base()
			delete(p["sessions"].([]map[string]any)[0], "human_hold")
			return p
		}(),
		"null human_hold": func() map[string]any {
			p := base()
			p["sessions"].([]map[string]any)[0]["human_hold"] = nil
			return p
		}(),
	}
	for name, payload := range nested {
		if _, herr := d.computerStateReport(peer, mustMarshal(t, payload)); herr == nil {
			t.Fatalf("%s: accepted", name)
		} else if herr.Data == nil || herr.Data.Reason != "missing_field" {
			t.Fatalf("%s: error = %+v, want missing_field", name, herr)
		}
	}

	// Wrong types and out-of-enum values are invalid params.
	typed := map[string]map[string]any{
		"string sequence": func() map[string]any {
			p := base()
			p["sequence"] = "1"
			return p
		}(),
		"boolean sequence": func() map[string]any {
			p := base()
			p["sequence"] = true
			return p
		}(),
		"fractional epoch": func() map[string]any {
			p := base()
			p["sessions"].([]map[string]any)[0]["controller_epoch"] = 1.5
			return p
		}(),
		"string human_hold": func() map[string]any {
			p := base()
			p["sessions"].([]map[string]any)[0]["human_hold"] = "true"
			return p
		}(),
		"non-uuid arbiter": func() map[string]any {
			p := base()
			p["arbiter_instance"] = "not-a-uuid"
			return p
		}(),
		"unknown reason": func() map[string]any {
			p := base()
			p["reason"] = "made_up"
			return p
		}(),
		"unknown environment": func() map[string]any {
			p := base()
			p["environment"] = "orbiting"
			return p
		}(),
		"unknown permission": func() map[string]any {
			p := base()
			p["permissions"].(map[string]any)["accessibility"] = "maybe"
			return p
		}(),
		"unknown state": func() map[string]any {
			p := base()
			p["sessions"].([]map[string]any)[0]["state"] = "sleeping"
			return p
		}(),
		"unknown controller": func() map[string]any {
			p := base()
			p["sessions"].([]map[string]any)[0]["controller"] = "robot"
			return p
		}(),
		"foreign session id": func() map[string]any {
			p := base()
			p["sessions"].([]map[string]any)[0]["computer_session_id"] = "ses_other"
			return p
		}(),
		"too many sessions": func() map[string]any {
			p := base()
			sessions := make([]map[string]any, 0, computerStateMaxSessions+1)
			for range computerStateMaxSessions + 1 {
				sessions = append(sessions, rawSession("cmp_a", "starting", "none", 0, 0, false))
			}
			p["sessions"] = sessions
			return p
		}(),
	}
	for name, payload := range typed {
		if _, herr := d.computerStateReport(peer, mustMarshal(t, payload)); herr == nil {
			t.Fatalf("%s: accepted", name)
		} else if herr.Code != hostipc.CodeInvalidParams {
			t.Fatalf("%s: code = %d, want %d (%+v)", name, herr.Code, hostipc.CodeInvalidParams, herr)
		}
	}

	// Unknown fields are ignored, as the wire contract requires.
	extra := base()
	extra["pixels"] = "AAAA"
	extra["grants"] = []string{"computer.input"}
	extra["sessions"].([]map[string]any)[0]["frame_id"] = "frame-1"
	if _, herr := d.computerStateReport(peer, mustMarshal(t, extra)); herr != nil {
		t.Fatalf("unknown fields were rejected: %v", herr)
	}
	// Nothing above advanced the durable head except the last accepted report.
	state, err := store.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Sequence != 1 {
		t.Fatalf("sequence after the accepted report: want 1, got %d", state.Sequence)
	}
}

func TestComputerStateDiagnosticsCannotReportOverTheWire(t *testing.T) {
	store := testComputerStore(t)
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleDiagnostics,
		Capabilities: []hostipc.Capability{hostipc.CapComputerState},
	})
	if err != nil {
		t.Fatalf("dial diagnostics: %v", err)
	}
	defer func() { _ = client.Close() }()

	var out computerStateResult
	perr := client.Call(ctx, hostipc.MethodComputerState,
		statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false)), &out)
	if perr == nil {
		t.Fatal("a diagnostics connection reported computer state")
	}
	if perr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("code = %d, want %d (%v)", perr.Code, hostipc.CodeRoleForbidden, perr)
	}
	if state, err := store.(ComputerStateStore).ComputerHostState(); err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	} else if state.Sequence != 0 || state.Reporting {
		t.Fatalf("a diagnostics report advanced durable state: %+v", state)
	}
}

// TestComputerStateDaemonRestartSuspendsAndPreservesHold covers the restart
// path: a stopping daemon suspends durable authority before the store closes, a
// starting daemon re-suspends whatever it finds, and a surviving session keeps
// its human hold across both.
func TestComputerStateDaemonRestartSuspendsAndPreservesHold(t *testing.T) {
	path := testComputerStorePath(t)

	store1, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d1 := testDaemon(t, func(cfg *Config) { cfg.Store = store1 })
	peer := appPeer()
	if _, herr := reportState(t, d1, peer, statePayload(testArbiterA, 1, "reset",
		rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("reset: %v", herr)
	}
	if _, herr := reportState(t, d1, peer, statePayload(testArbiterA, 2, "controller_changed",
		rawSession("cmp_a", "active", "agent", 1, 1, false))); herr != nil {
		t.Fatalf("agent control: %v", herr)
	}

	// Daemon 1 stops.
	d1.suspendComputerStateOnShutdown()
	state, err := store1.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Reporting || state.ArbiterInstance != testArbiterA || state.Sequence != 2 {
		t.Fatalf("state after daemon 1 stopped: %+v", state)
	}
	if err := store1.Close(); err != nil {
		t.Fatalf("close store 1: %v", err)
	}

	// Daemon 2 starts on the same durable store and must not trust it.
	store2, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { _ = store2.Close() })
	d2 := testDaemon(t, func(cfg *Config) { cfg.Store = store2 })
	if err := d2.recoverComputerStateOnStartup(); err != nil {
		t.Fatalf("startup recovery: %v", err)
	}
	if state, err := store2.(ComputerStateStore).ComputerHostState(); err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	} else if state.Reporting {
		t.Fatalf("startup recovery left reporting: %+v", state)
	}

	// The App reconnects with a new arbiter instance and reports no sessions: the
	// surviving session stays suspended and keeps its hold.
	if _, herr := reportState(t, d2, appPeer(), statePayload(testArbiterB, 1, "reset")); herr != nil {
		t.Fatalf("reset after restart: %v", herr)
	}
	state, err = store2.(ComputerStateStore).ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if !state.Reporting || state.ArbiterInstance != testArbiterB || state.Sequence != 1 {
		t.Fatalf("state after reconnect: %+v", state)
	}
	// Inspect the session through a raw runtime handle: the projection must still
	// be suspended, with the hold intact and the epoch untouched.
	raw, err := runtime.Open(path)
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	defer func() { _ = raw.Close() }()
	session, err := raw.GetComputerSession("cmp_a")
	if err != nil {
		t.Fatalf("GetComputerSession: %v", err)
	}
	if session.State != runtime.ComputerSuspended || session.Controller.Kind != runtime.ControllerNone {
		t.Fatalf("session after restart: %+v", session)
	}
	if !session.HumanHold {
		t.Fatal("the human hold did not survive the restart")
	}
	if session.ControllerEpoch != 1 || session.GeometryGeneration != 1 {
		t.Fatalf("the restart invented an epoch: %+v", session)
	}
}

// TestComputerStateFaultLatchesWhenSuspensionFails pins the fail-closed
// behaviour of a persistence failure on disconnect: the read-model reports the
// host as faulted and unavailable, and no report is accepted until a suspension
// actually commits.
func TestComputerStateFaultLatchesWhenSuspensionFails(t *testing.T) {
	real := testComputerStore(t)
	flaky := &flakyComputerStore{Store: real, cs: real.(ComputerStateStore)}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = flaky })
	peer := appPeer()

	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("reset: %v", herr)
	}
	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 2, "controller_changed", rawSession("cmp_a", "active", "agent", 1, 1, false))); herr != nil {
		t.Fatalf("agent control: %v", herr)
	}

	// The connection is lost and the durable suspension fails: the daemon must
	// not log it away. The next report's repair attempt fails too, so the report
	// is refused.
	flaky.failNext(2)
	d.computerStateLost(peer)
	health := d.computerHealth()
	if health.Reporting || !health.Faulted || health.Error == "" {
		t.Fatalf("health after a failed suspension = %+v, want faulted and unavailable", health)
	}
	reconnect := appPeer()
	if _, herr := reportState(t, d, reconnect, statePayload(testArbiterB, 1, "reset")); herr == nil {
		t.Fatal("a report was accepted while the durable suspension was uncommitted")
	} else if herr.Code != hostipc.CodeInternal || herr.Data == nil || herr.Data.Reason != "computer_state_faulted" {
		t.Fatalf("faulted report error = %+v, want -32603 computer_state_faulted", herr)
	}
	// Once a suspension commits, the latch clears and reporting is available
	// again on a fresh instance.
	if _, herr := reportState(t, d, reconnect, statePayload(testArbiterB, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("report after a committed recovery: %v", herr)
	}
	health = d.computerHealth()
	if health.Faulted || !health.Reporting || health.Error != "" {
		t.Fatalf("health after recovery = %+v, want reporting and not faulted", health)
	}
}

// flakyComputerStore fails the next N loss suspensions and forwards everything
// else to a working store.
type flakyComputerStore struct {
	Store
	cs ComputerStateStore

	mu       sync.Mutex
	failures int
}

func (s *flakyComputerStore) failNext(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = n
}

func (s *flakyComputerStore) ApplyComputerState(u ComputerStateUpdate) (ComputerStateReceipt, error) {
	return s.cs.ApplyComputerState(u)
}

func (s *flakyComputerStore) ComputerHostState() (ComputerHostState, error) {
	return s.cs.ComputerHostState()
}

func (s *flakyComputerStore) SuspendComputerStateOnLoss(trigger string, at time.Time) (ComputerStateReceipt, error) {
	s.mu.Lock()
	if s.failures > 0 {
		s.failures--
		s.mu.Unlock()
		return ComputerStateReceipt{}, errors.New("store unavailable")
	}
	s.mu.Unlock()
	return s.cs.SuspendComputerStateOnLoss(trigger, at)
}

// statsOnlyStore is a Store that deliberately does not implement the optional
// ComputerStateStore port, so the daemon must answer unsupported.
type statsOnlyStore struct{ Store }

// failingComputerStore forwards the Store port to a working store but fails the
// loss recovery, so the fail-closed startup path is observable.
type failingComputerStore struct {
	Store
	cs ComputerStateStore
}

func (s failingComputerStore) ApplyComputerState(u ComputerStateUpdate) (ComputerStateReceipt, error) {
	return s.cs.ApplyComputerState(u)
}

func (s failingComputerStore) ComputerHostState() (ComputerHostState, error) {
	return s.cs.ComputerHostState()
}

func (s failingComputerStore) SuspendComputerStateOnLoss(string, time.Time) (ComputerStateReceipt, error) {
	return ComputerStateReceipt{}, errors.New("store unavailable")
}

// TestComputerStateReportsDoNotGrantAuthority pins the invariant that the
// projection is a read-model: a report that names a session with an agent
// controller on an available host changes no grant, verb or approval.
func TestComputerStateReportsDoNotGrantAuthority(t *testing.T) {
	store := testComputerStore(t)
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	peer := appPeer()

	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 1, "reset", rawSession("cmp_a", "starting", "none", 0, 0, false))); herr != nil {
		t.Fatalf("reset: %v", herr)
	}
	if _, herr := reportState(t, d, peer, statePayload(testArbiterA, 2, "controller_changed", rawSession("cmp_a", "active", "agent", 1, 1, false))); herr != nil {
		t.Fatalf("agent control: %v", herr)
	}
	stats, err := store.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.PendingApprovals != 0 {
		t.Fatalf("a report created an approval: %+v", stats)
	}
	// The only Computer surface the daemon serves is computer.state.
	srv := hostipc.NewServer(hostipc.ServerOptions{})
	d.registerHostServices(srv)
	registered := 0
	for _, spec := range hostipc.MethodTable() {
		if ok, _ := srv.HasHandler(spec.Name); ok && strings.HasPrefix(spec.Name, "computer.") {
			registered++
		}
	}
	if registered != 1 {
		t.Fatalf("computer.* handlers registered = %d, want only computer.state", registered)
	}
}
