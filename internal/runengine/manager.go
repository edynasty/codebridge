// Package runengine schedules daemon-owned durable Runs over the frozen agent port.
package runengine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

var ErrClosed = errors.New("runengine: closed")
var ErrUnavailable = errors.New("runengine: durable state unavailable")

// ProcessControl is the verified-identity orphan disposal boundary. Inspect
// distinguishes absent/reused identities from confirmed live recorded processes.
type ProcessControl interface {
	Inspect(agentport.ProcessIdentity) (bool, error)
	Stop(agentport.ProcessIdentity) error
}

type PrepareExecution func(runtime.Run, *agentport.StartSpec) (cleanup func(), err error)

type Config struct {
	Store         *runtime.Store
	Providers     map[string]agentport.Provider
	MaxConcurrent int
	Processes     ProcessControl
	// Redact is an operator supplied known-secret filter, applied before result persistence.
	Redact           func(string) string
	PrepareExecution PrepareExecution
}

type StartSpec struct {
	SessionID           string
	ProjectID           string
	Root                string
	Task                string
	Provider            string
	Model               string
	Thinking            string
	Autonomy            string
	Role                string
	ContinuesRunID      string
	IdempotencyKey      string
	TimeoutSeconds      int
	Deadline            time.Time
	AuthorityDescriptor string `json:"-"`
	// Operator supplied only; never deserialize model-controlled argv/environment.
	Environment []string
	Tools       []string
}

type runState struct {
	run     runtime.Run
	spec    StartSpec
	prepare PrepareExecution
	ctx     context.Context
	stop    context.CancelFunc
	done    chan struct{}
	err     error
}

type Manager struct {
	store     *runtime.Store
	providers map[string]agentport.Provider
	processes ProcessControl
	redact    func(string) string
	prepare   PrepareExecution
	started   bool
	root      context.Context
	stop      context.CancelFunc
	sem       chan struct{}
	mu        sync.Mutex
	active    map[string]*runState
	closed    bool
	failure   error
	wg        sync.WaitGroup
	closeDone chan struct{}
}

// New disposes verified CLI orphans before any request can be admitted. D10:
// initial CLI providers never reattach, even if an adapter declares otherwise.
func New(c Config) (*Manager, error) {
	if c.Store == nil {
		return nil, errors.New("runengine: store required")
	}
	if c.MaxConcurrent <= 0 {
		c.MaxConcurrent = 2
	}
	if c.Processes == nil {
		c.Processes = osProcesses{}
	}
	if c.Redact == nil {
		c.Redact = func(s string) string { return s }
	}
	ctx, stop := context.WithCancel(context.Background())
	m := &Manager{store: c.Store, providers: make(map[string]agentport.Provider, len(c.Providers)), processes: c.Processes,
		redact: c.Redact, prepare: c.PrepareExecution, root: ctx, stop: stop, sem: make(chan struct{}, c.MaxConcurrent), active: make(map[string]*runState), closeDone: make(chan struct{})}
	for id, p := range c.Providers {
		if p != nil {
			m.providers[id] = p
		}
	}
	if err := m.recover(); err != nil {
		stop()
		return nil, err
	}
	return m, nil
}

// SetPrepareExecution configures operator-only authority before admission opens.
func (m *Manager) SetPrepareExecution(fn PrepareExecution) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started || m.closed {
		return ErrClosed
	}
	m.prepare = fn
	return nil
}

// SetRedact installs the daemon's known-secret filter before first admission.
func (m *Manager) SetRedact(fn func(string) string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started || m.closed {
		return ErrClosed
	}
	if fn == nil {
		return errors.New("runengine: redactor required")
	}
	m.redact = fn
	return nil
}

func (m *Manager) recover() error {
	runs, err := m.store.ActiveRuns()
	if err != nil {
		return err
	}
	for _, r := range runs {
		// Start can launch a child before SetRunProcess commits. Without its
		// identity, absence cannot be proved and native ownership must not reopen.
		if r.Status == runtime.RunRunning && r.ProcessPID == 0 {
			return fmt.Errorf("runengine: recovery %s requires process reconciliation: missing durable identity", r.ID)
		}
		identity := agentport.ProcessIdentity{PID: r.ProcessPID, StartedAt: r.ProcessStartedAt, GroupID: r.ProcessGroupID}
		if identity.PID != 0 {
			live, err := m.processes.Inspect(identity)
			if err != nil {
				return fmt.Errorf("runengine: inspect recovery %s: %w", r.ID, err)
			}
			if live {
				// Do not terminalize and release the native binding until disposal succeeds.
				if err := m.processes.Stop(identity); err != nil {
					return fmt.Errorf("runengine: dispose recovery %s: %w", r.ID, err)
				}
				live, err = m.processes.Inspect(identity)
				if err != nil {
					return err
				}
				if live {
					return errors.New("runengine: confirmed orphan remains live")
				}
			}
		}
		if _, err := m.store.FinishRun(r.ID, runtime.RunInterrupted, runtime.RunResult{}, "daemon_restart", time.Now(), true); err != nil {
			return err
		}
	}
	return m.store.PruneRunRaw(time.Now())
}

func randomID(prefix string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b[:]), nil
}

func normalize(spec StartSpec) StartSpec {
	spec.Provider = strings.TrimSpace(spec.Provider)
	if spec.Root != "" {
		spec.Root = filepath.Clean(spec.Root)
	}
	spec.Deadline = spec.Deadline.UTC().Truncate(time.Millisecond)
	return spec
}

func fingerprint(spec StartSpec) string {
	// Stable typed serialization includes every execution-affecting input, but not key.
	spec.IdempotencyKey = ""
	data, _ := json.Marshal(struct {
		Spec      StartSpec
		Authority string
	}{spec, spec.AuthorityDescriptor})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (m *Manager) Validate(spec StartSpec) error {
	spec = normalize(spec)
	isolatedBrowser := spec.Role == "browser_executor" && spec.Autonomy == "browser-only" && spec.Root == ""
	if spec.SessionID == "" || spec.ProjectID == "" || (!isolatedBrowser && !filepath.IsAbs(spec.Root)) || strings.TrimSpace(spec.Task) == "" {
		return errors.New("runengine: session, project, authorized root and task required")
	}
	for _, v := range []struct {
		s string
		n int
	}{{spec.Task, runtime.MaxRunTaskBytes}, {spec.Root, 4096}, {spec.Thinking, 128}, {spec.IdempotencyKey, 256}, {spec.Model, 256}, {spec.Role, 128}, {spec.Autonomy, 128}, {spec.Provider, 128}, {spec.AuthorityDescriptor, runtime.MaxStoredDelegateAuthorityBytes}} {
		if len(v.s) > v.n || !utf8.ValidString(v.s) || strings.ContainsRune(v.s, 0) {
			return errors.New("runengine: invalid or oversized input")
		}
	}
	if spec.AuthorityDescriptor != "" && spec.Role != "browser_executor" {
		return errors.New("runengine: authority descriptor requires browser_executor")
	}
	if spec.Role != "" && spec.Role != "browser_executor" {
		return errors.New("runengine: unknown role")
	}
	if spec.Role == "browser_executor" {
		authority, err := runtime.ParseDelegateAuthority(spec.AuthorityDescriptor)
		if err != nil {
			return fmt.Errorf("%w: browser executor authority: %v", runtime.ErrRunConflict, err)
		}
		if !isolatedBrowser || spec.ContinuesRunID != "" || spec.Deadline.IsZero() || !spec.Deadline.Equal(authority.Deadline) ||
			spec.Provider != authority.Provider || spec.Model != authority.Model || spec.Thinking != authority.Thinking ||
			len(spec.Task) > authority.MaxTaskBytes || spec.TimeoutSeconds > authority.MaxWallSeconds ||
			(spec.TimeoutSeconds > 0 && spec.Deadline.After(authority.AdmittedAt.Add(time.Duration(spec.TimeoutSeconds)*time.Second))) {
			return fmt.Errorf("%w: browser executor snapshot mismatch", runtime.ErrRunConflict)
		}
	}
	if spec.Deadline.Year() < 1 || spec.Deadline.Year() > 9999 {
		return errors.New("runengine: invalid deadline")
	}
	if spec.TimeoutSeconds < 0 || spec.TimeoutSeconds > 365*24*60*60 {
		return errors.New("runengine: invalid timeout")
	}
	p, ok := m.providers[spec.Provider]
	if !ok {
		return errors.New("runengine: unknown provider")
	}
	desc := p.Describe()
	autonomy := false
	for _, mode := range desc.Autonomy {
		if mode.Name == spec.Autonomy {
			autonomy = true
			break
		}
	}
	if !autonomy {
		return errors.New("runengine: unsupported autonomy")
	}
	if len(desc.Models) != 0 && spec.Model != "" {
		found := false
		for _, model := range desc.Models {
			if model == spec.Model {
				found = true
			}
		}
		if !found {
			return errors.New("runengine: unsupported model")
		}
	}
	session, err := m.store.GetSession(spec.SessionID)
	if err != nil {
		return err
	}
	if session.Status != runtime.SessionOpen || session.ProjectID != spec.ProjectID {
		return runtime.ErrRunConflict
	}
	project, err := m.store.GetProject(spec.ProjectID)
	if err != nil {
		return err
	}
	if !isolatedBrowser {
		root, err := filepath.EvalSymlinks(spec.Root)
		if err != nil {
			return fmt.Errorf("runengine: root: %w", err)
		}
		permitted := false
		for _, registered := range project.Roots {
			real, err := filepath.EvalSymlinks(registered.Path)
			if err == nil && filepath.Clean(real) == filepath.Clean(root) {
				permitted = true
				break
			}
		}
		if !permitted {
			return errors.New("runengine: root not registered to project")
		}
	}
	if spec.ContinuesRunID != "" {
		if !desc.Capabilities.Resume {
			return errors.New("runengine: provider cannot resume")
		}
		previous, err := m.store.GetRun(spec.ContinuesRunID)
		if err != nil {
			return err
		}
		if !previous.Status.Terminal() || previous.SessionID != spec.SessionID || previous.ProjectID != spec.ProjectID || previous.Provider != spec.Provider || previous.ProviderSessionID == "" || previous.AuthorityDescriptor != spec.AuthorityDescriptor || (previous.Root != "" && previous.Root != spec.Root) {
			return runtime.ErrRunConflict
		}
		native, err := m.store.GetProviderSession(previous.ProviderSessionID)
		if err != nil {
			return err
		}
		if native.Provider != spec.Provider || native.ProjectID != spec.ProjectID || !native.CanResume || native.NativeID == "" {
			return runtime.ErrRunConflict
		}
	}
	return nil
}

func (m *Manager) ValidateReplay(spec StartSpec, existing runtime.Run) error {
	if existing.SessionID != spec.SessionID || existing.RequestFingerprint != fingerprint(normalize(spec)) {
		return runtime.ErrIdempotencyConflict
	}
	return nil
}

func (m *Manager) Lookup(sessionID, key string) (runtime.Run, error) {
	r, err := m.store.LookupRun(sessionID, key)
	if err != nil {
		return runtime.Run{}, err
	}
	return *r, nil
}

// Start's context gates admission only. Accepted work belongs to the manager.
func (m *Manager) Start(ctx context.Context, spec StartSpec) (runtime.Run, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return runtime.Run{}, err
	}
	spec = normalize(spec)
	spec.Environment = append([]string(nil), spec.Environment...)
	spec.Tools = append([]string(nil), spec.Tools...)
	if spec.IdempotencyKey != "" {
		existing, err := m.Lookup(spec.SessionID, spec.IdempotencyKey)
		if err == nil {
			return existing, m.ValidateReplay(spec, existing)
		}
		if !errors.Is(err, runtime.ErrNotFound) {
			m.fail(err)
			return runtime.Run{}, err
		}
	}
	if err := m.Validate(spec); err != nil {
		return runtime.Run{}, err
	}
	id, err := randomID("run_")
	if err != nil {
		return runtime.Run{}, err
	}
	r := runtime.Run{ID: id, SessionID: spec.SessionID, ProjectID: spec.ProjectID, Kind: runtime.RunAgent, Provider: spec.Provider, Model: spec.Model,
		Autonomy: spec.Autonomy, Role: spec.Role, AuthorityDescriptor: spec.AuthorityDescriptor, ContinuesRunID: spec.ContinuesRunID, Root: spec.Root, Task: spec.Task, Thinking: spec.Thinking,
		Deadline: spec.Deadline, TimeoutSeconds: spec.TimeoutSeconds, RequestFingerprint: fingerprint(spec), IdempotencyKey: spec.IdempotencyKey, Status: runtime.RunQueued, CreatedAt: time.Now()}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return runtime.Run{}, ErrClosed
	}
	if m.failure != nil {
		return runtime.Run{}, fmt.Errorf("%w: %v", ErrUnavailable, m.failure)
	}
	if err := ctx.Err(); err != nil {
		return runtime.Run{}, err
	}
	filteredTask, filterErr := safeRedact(m.redact, r.Task)
	if filterErr != nil {
		m.failLocked(filterErr)
		return runtime.Run{}, filterErr
	}
	r.Task = runtime.BoundRunText(filteredTask, runtime.MaxRunTaskBytes)
	admitted, replay, err := m.store.AdmitRun(r)
	if err != nil {
		if !errors.Is(err, runtime.ErrRunConflict) && !errors.Is(err, runtime.ErrIdempotencyConflict) && !errors.Is(err, runtime.ErrNotFound) {
			m.failLocked(err)
		}
		return runtime.Run{}, err
	}
	if replay {
		return admitted, nil
	}
	life, stop := context.WithCancel(m.root)
	rs := &runState{run: admitted, spec: spec, prepare: m.prepare, ctx: life, stop: stop, done: make(chan struct{})}
	m.active[id] = rs
	m.wg.Add(1)
	m.started = true
	go m.execute(rs)
	return admitted, nil
}

func (m *Manager) Get(id string) (runtime.Run, error) {
	r, err := m.store.GetRun(id)
	if err != nil {
		return runtime.Run{}, err
	}
	return *r, nil
}
func (m *Manager) List(sessionID string, limit int) ([]runtime.Run, error) {
	return m.store.ListRuns(sessionID, limit)
}

// RequestCancel durably requests cancellation before signalling active work. It
// never waits for process or callback cleanup, so lifecycle notifications may use
// it without waiting on the callback that triggered cancellation.
func (m *Manager) RequestCancel(id string) error {
	m.mu.Lock()
	r, err := m.store.RequestRunCancel(id, time.Now())
	if err != nil {
		if !errors.Is(err, runtime.ErrNotFound) {
			m.failLocked(err)
		}
		m.mu.Unlock()
		return err
	}
	rs := m.active[id]
	if r.Status.Terminal() {
		m.mu.Unlock()
		return nil
	}
	if rs == nil {
		m.mu.Unlock()
		return errors.New("runengine: nonterminal run lacks active execution")
	}
	rs.run.CancelRequestedAt = r.CancelRequestedAt
	rs.stop()
	m.mu.Unlock()
	return nil
}

// Cancel acknowledges only after execution and authority cleanup have finished
// and the terminal result commits. Repeated cancellation appends no duplicates.
func (m *Manager) Cancel(id string) error {
	if err := m.RequestCancel(id); err != nil {
		return err
	}
	m.mu.Lock()
	rs := m.active[id]
	m.mu.Unlock()
	if rs == nil {
		return nil
	}
	<-rs.done
	return rs.err
}

func (m *Manager) Wait(ctx context.Context, id string) (runtime.Run, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	rs := m.active[id]
	m.mu.Unlock()
	if rs != nil {
		select {
		case <-rs.done:
			if rs.err != nil {
				return runtime.Run{}, rs.err
			}
		case <-ctx.Done():
			return runtime.Run{}, ctx.Err()
		}
	}
	return m.Get(id)
}

// Close interrupts daemon-owned work and waits for disposal and durable results.
// The shared runtime Store remains owned by the composition root.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		done := m.closeDone
		m.mu.Unlock()
		<-done
		m.mu.Lock()
		err := m.failure
		m.mu.Unlock()
		return err
	}
	m.closed = true
	m.stop()
	m.mu.Unlock()
	m.wg.Wait()
	m.mu.Lock()
	close(m.closeDone)
	err := m.failure
	m.mu.Unlock()
	return err
}

func (m *Manager) fail(err error) { m.mu.Lock(); m.failLocked(err); m.mu.Unlock() }
func (m *Manager) failLocked(err error) {
	if m.failure == nil {
		m.failure = err
	}
	m.stop()
}

func (m *Manager) stopStatus(rs *runState, ctx context.Context) runtime.RunStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !rs.run.CancelRequestedAt.IsZero() {
		return runtime.RunCancelled
	}
	if m.closed || m.failure != nil {
		return runtime.RunInterrupted
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return runtime.RunTimeout
	}
	return runtime.RunCancelled
}

func (m *Manager) queuedStopStatus(rs *runState, ctx context.Context) (runtime.RunStatus, string) {
	status := m.stopStatus(rs, ctx)
	if status == runtime.RunTimeout || (status == runtime.RunCancelled && ctx.Err() == nil && rs.spec.Role == "browser_executor" && !time.Now().Before(rs.spec.Deadline)) {
		// Queued -> timeout is intentionally not part of the durable state machine.
		return runtime.RunCancelled, "deadline_before_execution"
	}
	return status, ""
}

func safeCancel(ex agentport.Execution) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("runengine: provider cancel panic")
		}
	}()
	return ex.Cancel()
}

func safeRedact(fn func(string) string, text string) (out string, err error) {
	defer func() {
		if recover() != nil {
			out = ""
			err = errors.New("runengine: redactor panic")
		}
	}()
	return fn(text), nil
}

func safeProcess(ex agentport.Execution) (identity agentport.ProcessIdentity, err error) {
	// Provider identity reads are untrusted like all other provider calls.
	defer func() {
		if recover() != nil {
			err = errors.New("runengine: provider identity panic")
		}
	}()
	return ex.Process(), nil
}

func safeCleanup(fn func()) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("runengine: execution cleanup panic")
		}
	}()
	fn()
	return nil
}

type waitResult struct {
	outcome agentport.Outcome
	err     error
}

func beginWait(ex agentport.Execution) <-chan waitResult {
	ch := make(chan waitResult, 1)
	go func() {
		result := waitResult{}
		defer func() {
			if recover() != nil {
				result.err = errors.New("runengine: provider wait panic")
			}
			ch <- result
		}()
		result.outcome, result.err = ex.Wait()
	}()
	return ch
}

func (m *Manager) execute(rs *runState) {
	var ex agentport.Execution
	var waited <-chan waitResult
	var waitConsumed bool
	var disposeErr error
	var process agentport.ProcessIdentity
	var cleanup func()
	var execCtx context.Context = rs.ctx
	var result waitResult
	var cause runtime.RunStatus
	var category string
	var acquired bool
	var withholdOutput bool
	defer m.wg.Done()
	defer func() {
		if acquired {
			<-m.sem
		}
	}()
	defer func() {
		if recover() != nil {
			cause, category = runtime.RunFailed, "provider_panic"
			if ex != nil {
				if err := safeCancel(ex); err != nil {
					m.fail(err)
				}
				if waited != nil && !waitConsumed {
					result = <-waited
					waitConsumed = true
				}
			}
		}
		rs.stop()
		if cleanup != nil {
			if err := safeCleanup(cleanup); err != nil {
				disposeErr = err
				m.fail(err)
				cause, category = runtime.RunInterrupted, "authority_cleanup_failed"
			}
		}
		if cause == "" {
			cause = runtime.RunFailed
			category = "runtime_error"
		}
		if withholdOutput {
			result.outcome.Output = ""
		}
		outputBytes := int64(len(result.outcome.Output))
		output, redactErr := safeRedact(m.redact, result.outcome.Output)
		if redactErr != nil {
			m.fail(redactErr)
			cause, category = runtime.RunInterrupted, "redaction_failure"
		}
		output = runtime.BoundRunText(output, runtime.MaxRunOutputBytes)
		if ex != nil && process.PID > 0 {
			live, err := m.processes.Inspect(process)
			if err != nil {
				disposeErr = err
			} else if live {
				if err := m.processes.Stop(process); err != nil {
					disposeErr = err
				}
			}
			if disposeErr != nil {
				m.fail(disposeErr)
			}
		}
		terminal := runtime.RunResult{Output: output, OutputBytes: outputBytes, Truncated: outputBytes > runtime.MaxRunOutputBytes}
		m.mu.Lock()
		// Cancellation requested before the final transaction wins over provider success.
		if !rs.run.CancelRequestedAt.IsZero() {
			cause = runtime.RunCancelled
		}
		var err error
		if disposeErr != nil {
			err = disposeErr
		} else {
			_, err = m.store.FinishRun(rs.run.ID, cause, terminal, category, time.Now(), cause == runtime.RunInterrupted)
		}
		if err != nil {
			m.failLocked(err)
			rs.err = err
		}
		delete(m.active, rs.run.ID)
		close(rs.done)
		m.mu.Unlock()
	}()
	if rs.spec.Role == "browser_executor" {
		var stop context.CancelFunc
		execCtx, stop = context.WithDeadline(rs.ctx, rs.run.Deadline)
		defer stop()
	}
	select {
	case m.sem <- struct{}{}:
		acquired = true
	case <-execCtx.Done():
		cause, category = m.queuedStopStatus(rs, execCtx)
		return
	}
	if execCtx.Err() != nil {
		cause, category = m.queuedStopStatus(rs, execCtx)
		return
	}
	started := time.Now()
	deadline := rs.spec.Deadline
	if rs.spec.Role == "" && rs.spec.TimeoutSeconds > 0 {
		budget := started.Add(time.Duration(rs.spec.TimeoutSeconds) * time.Second)
		if deadline.IsZero() || budget.Before(deadline) {
			deadline = budget
		}
	}
	if rs.spec.Role == "" {
		var stop context.CancelFunc
		if deadline.IsZero() {
			execCtx, stop = context.WithCancel(rs.ctx)
		} else {
			execCtx, stop = context.WithDeadline(rs.ctx, deadline)
		}
		defer stop()
	}
	m.mu.Lock()
	if rs.spec.Role == "browser_executor" && !time.Now().Before(deadline) {
		m.mu.Unlock()
		cause, category = m.queuedStopStatus(rs, execCtx)
		return
	}
	running, err := m.store.BeginRun(rs.run.ID, deadline, started)
	if err == nil {
		// BeginRun includes cancel requests committed outside this Manager.
		rs.run = running
		if !running.CancelRequestedAt.IsZero() {
			rs.stop()
		}
	} else {
		m.failLocked(err)
	}
	m.mu.Unlock()
	if err != nil {
		cause, category = runtime.RunInterrupted, "persistence_failure"
		return
	}
	if execCtx.Err() != nil {
		cause = m.stopStatus(rs, execCtx)
		return
	}
	provider := m.providers[rs.spec.Provider]
	spec := agentport.StartSpec{RunID: rs.run.ID, Root: rs.spec.Root, Task: rs.spec.Task, Model: rs.spec.Model, Role: rs.spec.Role,
		Thinking: rs.spec.Thinking, Autonomy: rs.spec.Autonomy, Environment: rs.spec.Environment, Tools: rs.spec.Tools}
	if rs.run.ProviderSessionID != "" {
		native, err := m.store.GetProviderSession(rs.run.ProviderSessionID)
		if err != nil {
			m.fail(err)
			cause, category = runtime.RunInterrupted, "persistence_failure"
			return
		}
		spec.Session = &agentport.SessionRef{NativeID: native.NativeID, Locator: native.Locator}
	}
	if rs.prepare != nil {
		m.mu.Lock()
		prepareRun := rs.run
		m.mu.Unlock()
		cleanup, err = rs.prepare(prepareRun, &spec)
		if err != nil {
			cause, category = runtime.RunFailed, "authority_prepare_failed"
			if execCtx.Err() != nil {
				cause = m.stopStatus(rs, execCtx)
			}
			return
		}
	}
	if execCtx.Err() != nil {
		cause = m.stopStatus(rs, execCtx)
		return
	}
	ex, err = provider.Start(execCtx, spec)
	if err != nil || ex == nil {
		cause, category = runtime.RunFailed, "provider_start_failed"
		if execCtx.Err() != nil {
			cause = m.stopStatus(rs, execCtx)
		}
		return
	}
	waited = beginWait(ex)
	process, err = safeProcess(ex)
	if err != nil {
		m.fail(err)
		_ = safeCancel(ex)
		result = <-waited
		waitConsumed = true
		cause, category = runtime.RunInterrupted, "process_identity_failed"
		return
	}
	if err := m.store.SetRunProcess(rs.run.ID, process.PID, process.StartedAt, process.GroupID); err != nil {
		m.fail(err)
		_ = safeCancel(ex)
		result = <-waited
		waitConsumed = true
		cause, category = runtime.RunInterrupted, "persistence_failure"
		return
	}
	events := ex.Events()
	stopCh := execCtx.Done()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if err := m.record(rs, provider, event); err != nil {
				withholdOutput = true
				if !errors.Is(err, runtime.ErrRunConflict) {
					m.fail(err)
				}
				cancelErr := safeCancel(ex)
				result = <-waited
				waitConsumed = true
				if cancelErr != nil {
					m.fail(cancelErr)
				}
				cause, category = runtime.RunFailed, "native_binding_conflict"
				if !errors.Is(err, runtime.ErrRunConflict) {
					cause, category = runtime.RunInterrupted, "persistence_failure"
				}
				return
			}
		case result = <-waited:
			waitConsumed = true
			// Wait must close Events after delivery; drain already-normalized final records.
			for events != nil {
				select {
				case event, ok := <-events:
					if !ok {
						events = nil
						break
					}
					if err := m.record(rs, provider, event); err != nil {
						withholdOutput = true
						cause, category = runtime.RunFailed, "native_binding_conflict"
						if !errors.Is(err, runtime.ErrRunConflict) {
							m.fail(err)
							cause, category = runtime.RunInterrupted, "persistence_failure"
						}
						return
					}
				default:
					events = nil
				}
			}
			if execCtx.Err() != nil {
				cause = m.stopStatus(rs, execCtx)
			} else if result.err != nil {
				cause, category = runtime.RunFailed, "provider_failed"
			} else {
				cause, category = outcomeStatus(result.outcome)
			}
			return
		case <-stopCh:
			if err := safeCancel(ex); err != nil {
				m.fail(err)
				// A broken adapter cancel must not leave an identified OS group alive.
				if process.PID > 0 {
					if err := m.processes.Stop(process); err != nil {
						disposeErr = err
					}
				}
			}
			// Context cancellation alone is not an acknowledgement: Wait must reap.
			stopCh = nil
		}
	}
}

func outcomeStatus(out agentport.Outcome) (runtime.RunStatus, string) {
	var status runtime.RunStatus
	switch strings.ToLower(strings.TrimSpace(out.Status)) {
	case "", "completed":
		status = runtime.RunCompleted
	case "failed":
		status = runtime.RunFailed
	case "cancelled", "canceled":
		status = runtime.RunCancelled
	case "timeout":
		status = runtime.RunTimeout
	case "interrupted":
		status = runtime.RunInterrupted
	default:
		return runtime.RunFailed, "invalid_provider_status"
	}
	// Categories are symbols, not provider error messages or arbitrary text.
	category := out.ErrorCategory
	if len(category) > 128 {
		category = "provider_error"
	}
	for _, c := range category {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			category = "provider_error"
			break
		}
	}
	return status, category
}

func (m *Manager) record(rs *runState, p agentport.Provider, event agentport.Event) error {
	if event.Session != nil {
		id, err := randomID("psn_")
		if err != nil {
			return err
		}
		d := p.Describe()
		now := time.Now()
		if err := m.store.BindRunProviderSession(rs.run.ID, runtime.ProviderSession{ID: id, Provider: rs.spec.Provider, NativeID: event.Session.NativeID,
			Locator: event.Session.Locator, ProjectID: rs.spec.ProjectID, CanResume: d.Capabilities.Resume, CanHistory: d.Capabilities.History, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
	}
	kind := event.Kind
	hidden := kind == "thinking" || kind == "reasoning" || kind == "hidden_thinking"
	switch kind {
	case "message", "tool_call", "tool_result", "file_change", "command", "error", "runtime":
	default:
		if !hidden {
			kind = "runtime"
		}
	}
	raw, err := safeLocalMetadata(event.Raw, event.Kind, m.redact)
	if err != nil {
		return err
	}
	turn, err := safeRedact(m.redact, event.TurnRef)
	if err != nil {
		return err
	}
	tool, err := safeRedact(m.redact, event.ToolName)
	if err != nil {
		return err
	}
	return m.store.RecordRunEvent(rs.run.ID, kind, turn, tool, len(event.Text), raw, hidden)
}
