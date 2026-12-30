package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	shellJobMaxRunning          = 8
	shellJobMaxRetainedFinished = 32
	shellJobPreviewMaxBytes     = 4096
)

var (
	// remoteShellAutoBackgroundThreshold promotes long-running remote MCP bash
	// commands into managed background jobs well before the ~60s tunnel limit.
	// Package-level var so unit tests can exercise promotion in milliseconds.
	remoteShellAutoBackgroundThreshold = 30 * time.Second

	// remoteShellAsyncDefaultTimeout bounds background bash jobs when timeout is omitted.
	remoteShellAsyncDefaultTimeout = 300 * time.Second

	// remoteShellAsyncMaxTimeout caps total wall-clock duration for remote async bash jobs
	// when the caller explicitly passes a longer timeout.
	remoteShellAsyncMaxTimeout = 1800 * time.Second

	// shellJobDefaultWait and shellJobMaxWait bound a single shell_wait call so it
	// stays safely inside the observed ~60s tunnel response deadline.
	shellJobDefaultWait = 25 * time.Second
	shellJobMaxWait     = 25 * time.Second

	// shellJobConsumedRetention retains delivered finished jobs briefly for
	// follow-up inspection before evicting them from memory.
	shellJobConsumedRetention = 5 * time.Minute

	// shellJobUnconsumedRetention evicts uncollected finished jobs after a bounded window.
	shellJobUnconsumedRetention = 5 * time.Minute
)

type managedShellJob struct {
	id              string
	seq             uint64
	gateID          uint64
	callerClass     CallerClass
	principalID     string
	grantID         string
	grantGeneration uint64
	commandPreview  string
	cwd             string
	projectBase     fastProjectBase
	startedAt       time.Time
	timeout         time.Duration
	maxOutputBytes  int
	handle          *runningNativeBash
	cancel          context.CancelFunc
	done            chan struct{}

	// Mutable fields guarded by shellJobManager.mu.
	foreground  bool
	settled     bool
	finishedAt  time.Time
	result      nativeBashOutput
	delivered   bool
	deliveredAt time.Time
}

type shellJobManager struct {
	mu       sync.Mutex
	nextSeq  uint64
	jobs     map[string]*managedShellJob
	notifyCh chan struct{}
}

func newShellJobManager() *shellJobManager {
	return &shellJobManager{
		jobs:     make(map[string]*managedShellJob),
		notifyCh: make(chan struct{}),
	}
}

func (m *shellJobManager) signalLocked() {
	close(m.notifyCh)
	m.notifyCh = make(chan struct{})
}

func (m *shellJobManager) evictExpiredLocked(now time.Time) {
	var retained []*managedShellJob
	for id, j := range m.jobs {
		if j.foreground || !j.settled {
			continue
		}
		if j.delivered && !j.deliveredAt.IsZero() && now.Sub(j.deliveredAt) >= shellJobConsumedRetention {
			delete(m.jobs, id)
			continue
		}
		if !j.delivered && !j.finishedAt.IsZero() && now.Sub(j.finishedAt) >= shellJobUnconsumedRetention {
			delete(m.jobs, id)
			continue
		}
		retained = append(retained, j)
	}
	if len(retained) <= shellJobMaxRetainedFinished {
		return
	}
	// Evict oldest delivered finished jobs first, then oldest undelivered finished jobs.
	sort.Slice(retained, func(i, j int) bool {
		if retained[i].delivered != retained[j].delivered {
			return retained[i].delivered
		}
		ti := retained[i].finishedAt
		if retained[i].delivered && !retained[i].deliveredAt.IsZero() {
			ti = retained[i].deliveredAt
		}
		tj := retained[j].finishedAt
		if retained[j].delivered && !retained[j].deliveredAt.IsZero() {
			tj = retained[j].deliveredAt
		}
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return retained[i].seq < retained[j].seq
	})
	excess := len(retained) - shellJobMaxRetainedFinished
	for i := 0; i < excess; i++ {
		delete(m.jobs, retained[i].id)
	}
}

func (m *shellJobManager) runningBackgroundCountLocked() int {
	n := 0
	for _, j := range m.jobs {
		if !j.foreground && !j.settled {
			n++
		}
	}
	return n
}

func (m *shellJobManager) atCapacity() bool {
	if m == nil {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.evictExpiredLocked(time.Now())
	return m.runningBackgroundCountLocked() >= shellJobMaxRunning
}

func (m *shellJobManager) register(job *managedShellJob, enforceCapacity bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.evictExpiredLocked(time.Now())
	if enforceCapacity && m.runningBackgroundCountLocked() >= shellJobMaxRunning {
		return false
	}
	m.nextSeq++
	job.seq = m.nextSeq
	job.id = fmt.Sprintf("bg_%d", job.seq)
	m.jobs[job.id] = job
	return true
}

func (m *shellJobManager) complete(id string, out nativeBashOutput) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return
	}
	j.settled = true
	j.finishedAt = time.Now()
	j.result = out
	if !j.foreground {
		m.signalLocked()
	}
}

func (m *shellJobManager) releaseForeground(id string) nativeBashOutput {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nativeBashOutput{ExitCode: -1, Error: "shell_job_missing"}
	}
	out := j.result
	delete(m.jobs, id)
	return out
}

// promoteOrRelease atomically transitions a foreground job into a visible
// background job. If the job already finished right as the promotion timer
// fired, it deletes the foreground entry and returns the final output inline.
func (m *shellJobManager) promoteOrRelease(id string) (nativeBashOutput, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nativeBashOutput{ExitCode: -1, Error: "shell_job_missing"}, true
	}
	if j.settled {
		out := j.result
		delete(m.jobs, id)
		return out, true
	}
	j.foreground = false
	m.signalLocked()
	return nativeBashOutput{}, false
}

func (m *shellJobManager) visibleJobsLocked(class CallerClass, principalID string, generation uint64) []*managedShellJob {
	var out []*managedShellJob
	for _, j := range m.jobs {
		if j.foreground {
			continue
		}
		if j.callerClass != class || j.principalID != principalID || j.grantGeneration != generation {
			continue
		}
		out = append(out, j)
	}
	sort.Slice(out, func(i, k int) bool {
		return out[i].seq < out[k].seq
	})
	return out
}

func (m *shellJobManager) visibleJobByIDLocked(id string, class CallerClass, principalID string, generation uint64) *managedShellJob {
	j, ok := m.jobs[id]
	if !ok || j.foreground {
		return nil
	}
	if j.callerClass != class || j.principalID != principalID || j.grantGeneration != generation {
		return nil
	}
	return j
}

func shellJobStatusLocked(j *managedShellJob) string {
	if !j.settled {
		return "running"
	}
	if j.result.Cancelled {
		return "cancelled"
	}
	if j.result.TimedOut {
		return "timed_out"
	}
	if j.result.Error != "" || j.result.ExitCode != 0 {
		return "failed"
	}
	return "completed"
}

func (d *Daemon) redactShellString(s string) string {
	if d.redactor != nil {
		return d.redactor.redact(s)
	}
	return s
}

func (d *Daemon) formatShellOutputBudget(raw string, truncated bool, budget int) (string, bool) {
	redacted := d.redactShellString(raw)
	if budget > 0 && len(redacted) > budget {
		if folded, wasFolded := foldCompactOutput(redacted, budget); wasFolded {
			return folded, true
		}
	}
	return redacted, truncated
}

func (j *managedShellJob) shownCwd() string {
	if j.projectBase.projectScoped {
		return j.projectBase.displayPath(j.cwd)
	}
	return j.cwd
}

func (d *Daemon) snapshotJobLocked(j *managedShellJob, includeOutput bool, outputBudget int) shellJobSnapshot {
	status := shellJobStatusLocked(j)
	snap := shellJobSnapshot{
		JobID:          j.id,
		Status:         status,
		CommandPreview: j.commandPreview,
		Cwd:            d.redactShellString(j.shownCwd()),
		ExitCode:       -1,
		TimeoutSeconds: j.timeout.Seconds(),
		Delivered:      j.delivered,
	}
	if !j.settled {
		snap.WallTimeSeconds = time.Since(j.startedAt).Seconds()
		if includeOutput && j.handle != nil {
			raw, trunc := j.handle.previewSnapshot()
			raw = j.projectBase.sanitizeText(raw)
			previewBudget := outputBudget
			if previewBudget <= 0 {
				previewBudget = shellJobPreviewMaxBytes
			}
			snap.Output, snap.Truncated = d.formatShellOutputBudget(raw, trunc, previewBudget)
		}
		return snap
	}
	snap.ExitCode = j.result.ExitCode
	snap.WallTimeSeconds = j.result.WallTimeSeconds
	snap.TimedOut = j.result.TimedOut
	snap.Cancelled = j.result.Cancelled
	snap.Error = j.result.Error
	if includeOutput {
		snap.Output, snap.Truncated = d.formatShellOutputBudget(j.projectBase.sanitizeText(j.result.Output), j.result.Truncated, outputBudget)
	}
	return snap
}

func (d *Daemon) buildBackgroundBashOutput(j *managedShellJob, jobTimeout time.Duration, timeoutCapped bool) nativeBashOutput {
	rawPreview, trunc := j.handle.previewSnapshot()
	rawPreview = j.projectBase.sanitizeText(rawPreview)
	preview, folded := d.formatShellOutputBudget(rawPreview, trunc, shellJobPreviewMaxBytes)
	timeoutNote := fmt.Sprintf("timeout %s", jobTimeout.Round(time.Second))
	if timeoutCapped {
		timeoutNote = fmt.Sprintf("timeout capped at %s", jobTimeout.Round(time.Second))
	}
	notice := fmt.Sprintf("[codebridge: running in background as %s (%s). Continue other work or call shell_wait to await completion, inspect live output, or cancel.]", j.id, timeoutNote)
	var outText string
	if strings.TrimSpace(preview) != "" {
		outText = strings.TrimRight(preview, "\n") + "\n" + notice
	} else {
		outText = notice
	}
	return nativeBashOutput{
		Output:          outText,
		Truncated:       folded,
		ExitCode:        -1,
		WallTimeSeconds: time.Since(j.startedAt).Seconds(),
		Cwd:             d.redactShellString(j.shownCwd()),
		Status:          "running",
		JobID:           j.id,
		Backgrounded:    true,
	}
}

func autoBackgroundEligible(class CallerClass, timeout time.Duration, jobs *shellJobManager) (time.Duration, bool) {
	if class != CallerRemoteAI || jobs == nil {
		return 0, false
	}
	threshold := remoteShellAutoBackgroundThreshold
	if threshold <= 0 {
		return 0, false
	}
	if remoteShellMaxWallClock > 0 && threshold >= remoteShellMaxWallClock {
		return 0, false
	}
	guard := time.Second
	if half := threshold / 2; half < guard {
		guard = half
	}
	if timeout > 0 && timeout <= threshold+guard {
		return 0, false
	}
	if jobs.atCapacity() {
		return 0, false
	}
	return threshold, true
}

func (d *Daemon) executeNativeBashMaybeAsync(ctx context.Context, class CallerClass, in nativeBashInput) nativeBashOutput {
	failure := func(reason string) nativeBashOutput {
		return nativeBashOutput{ExitCode: -1, Error: reason}
	}
	if len(in.Command) == 0 || len(in.Command) > nativeShellMaxCommand || strings.ContainsRune(in.Command, 0) {
		return failure("invalid_command")
	}
	auditCwd, argErr := validateShellProjectArgs(in.ProjectID, in.Cwd)
	if argErr != "" {
		return failure(argErr)
	}
	timeout, err := nativeShellTimeout(in.Timeout)
	if err != nil {
		return failure(err.Error())
	}

	threshold, autoEligible := time.Duration(0), false
	if !in.Async {
		threshold, autoEligible = autoBackgroundEligible(class, timeout, d.shellJobs)
		if !autoEligible {
			return d.executeNativeBash(ctx, class, in)
		}
	} else if d.shellJobs == nil {
		return failure("async_shell_unavailable")
	}

	gateID, runCtx, runCancel, grant, generation, reason := d.beginNativeShellCallWithParent(ctx, context.Background(), class, auditCwd, in.Command)
	if reason != "" {
		return failure(reason)
	}
	var finishGateOnce sync.Once
	finishGate := func() {
		finishGateOnce.Do(func() {
			d.nativeShell.finish(gateID)
		})
	}
	recordEarlyFailure := func(auditTarget, errReason string) nativeBashOutput {
		ev := NativeShellAudit{
			Operation:     "bash",
			Phase:         "failed",
			CallerClass:   class,
			PrincipalID:   grant.PrincipalID,
			GrantID:       grant.ID,
			Generation:    d.nativeShell.generationValue(),
			Cwd:           auditTarget,
			CommandSHA256: nativeShellCommandDigest(in.Command),
			ExitCode:      -1,
		}
		if auditErr := d.nativeShell.record(context.WithoutCancel(ctx), ev); auditErr != nil {
			finishGate()
			return failure("audit_unavailable")
		}
		finishGate()
		return failure(errReason)
	}

	base, resolveErr := d.resolveShellProjectBase(grant, in.ProjectID, in.Cwd)
	if resolveErr != "" {
		return recordEarlyFailure(auditCwd, resolveErr)
	}
	cwd := base.cwd

	if in.Async && d.shellJobs.atCapacity() {
		return recordEarlyFailure(cwd, "shell_jobs_at_capacity")
	}

	jobTimeout := timeout
	timeoutCapped := false
	if jobTimeout == 0 {
		jobTimeout = remoteShellAsyncDefaultTimeout
	}
	if class == CallerRemoteAI && remoteShellAsyncMaxTimeout > 0 && jobTimeout > remoteShellAsyncMaxTimeout {
		jobTimeout = remoteShellAsyncMaxTimeout
		timeoutCapped = true
	}

	handle, failOut := startNativeBash(in.Command, cwd, jobTimeout, grant)
	if failOut != nil {
		return recordEarlyFailure(cwd, failOut.Error)
	}

	job := &managedShellJob{
		gateID:          gateID,
		callerClass:     class,
		principalID:     grant.PrincipalID,
		grantID:         grant.ID,
		grantGeneration: generation,
		commandPreview:  compactOneLine(d.redactShellString(in.Command), 120),
		cwd:             cwd,
		projectBase:     base,
		startedAt:       handle.started,
		timeout:         jobTimeout,
		maxOutputBytes:  in.MaxOutputBytes,
		handle:          handle,
		cancel:          runCancel,
		done:            make(chan struct{}),
		foreground:      !in.Async,
	}
	if !d.shellJobs.register(job, in.Async) {
		runCancel()
		_ = handle.wait(runCtx)
		return recordEarlyFailure(cwd, "shell_jobs_at_capacity")
	}

	go func() {
		defer finishGate()
		out := handle.wait(runCtx)
		if base.projectScoped {
			if out.Cwd != "" {
				out.Cwd = base.displayPath(out.Cwd)
			}
			out.Output = base.sanitizeText(out.Output)
		}
		if d.redactor != nil {
			out.Output = d.redactor.redact(out.Output)
			out.Cwd = d.redactor.redact(out.Cwd)
		}
		phase := "completed"
		if out.Error != "" {
			phase = "failed"
		}
		ev := NativeShellAudit{
			Operation:     "bash",
			Phase:         phase,
			CallerClass:   class,
			PrincipalID:   grant.PrincipalID,
			GrantID:       grant.ID,
			Generation:    d.nativeShell.generationValue(),
			Cwd:           cwd,
			CommandSHA256: nativeShellCommandDigest(in.Command),
			ExitCode:      out.ExitCode,
			TimedOut:      out.TimedOut,
			Cancelled:     out.Cancelled,
		}
		auditCtx, auditCancel := context.WithTimeout(context.Background(), 2*time.Second)
		auditErr := d.nativeShell.record(auditCtx, ev)
		auditCancel()
		if auditErr != nil {
			out.Error = "execution_completed_audit_failed"
		}
		d.shellJobs.complete(job.id, out)
		finishGate()
		close(job.done)
	}()

	if in.Async {
		return d.buildBackgroundBashOutput(job, jobTimeout, timeoutCapped)
	}

	promoteTimer := time.NewTimer(threshold)
	defer promoteTimer.Stop()
	select {
	case <-job.done:
		return d.shellJobs.releaseForeground(job.id)
	case <-ctx.Done():
		runCancel()
		<-job.done
		return d.shellJobs.releaseForeground(job.id)
	case <-promoteTimer.C:
		if out, finished := d.shellJobs.promoteOrRelease(job.id); finished {
			return out
		}
		return d.buildBackgroundBashOutput(job, jobTimeout, timeoutCapped)
	}
}

// --- shell_wait MCP tool ---

type shellWaitInput struct {
	Action         string  `json:"action,omitempty"`
	JobID          string  `json:"job_id,omitempty"`
	WaitAll        bool    `json:"wait_all,omitempty"`
	MaxWaitSeconds float64 `json:"max_wait_seconds,omitempty"`
	MaxOutputBytes int     `json:"max_output_bytes,omitempty"`
}

type shellJobSnapshot struct {
	JobID           string  `json:"job_id"`
	Status          string  `json:"status"`
	CommandPreview  string  `json:"command_preview,omitempty"`
	Cwd             string  `json:"cwd,omitempty"`
	ExitCode        int     `json:"exit_code"`
	WallTimeSeconds float64 `json:"wall_time_seconds"`
	TimeoutSeconds  float64 `json:"timeout_seconds,omitempty"`
	TimedOut        bool    `json:"timed_out,omitempty"`
	Cancelled       bool    `json:"cancelled,omitempty"`
	Truncated       bool    `json:"truncated,omitempty"`
	Delivered       bool    `json:"delivered,omitempty"`
	Output          string  `json:"output,omitempty"`
	Error           string  `json:"error,omitempty"`
}

type shellWaitOutput struct {
	Action        string             `json:"action"`
	Status        string             `json:"status"`
	RunningCount  int                `json:"running_count"`
	DeliveredJobs []shellJobSnapshot `json:"delivered_jobs,omitempty"`
	RunningJobs   []shellJobSnapshot `json:"running_jobs,omitempty"`
	Jobs          []shellJobSnapshot `json:"jobs,omitempty"`
	Message       string             `json:"message,omitempty"`
	Error         string             `json:"error,omitempty"`
}

func (d *Daemon) verifyNativeShellGrant(ctx context.Context, class CallerClass, operation string, auditDenied bool) (string, uint64, string) {
	if d.nativeShell == nil {
		return "", 0, "native_shell_unavailable"
	}
	g := d.nativeShell
	principalID, _, principalErr := d.resolvePrincipal(ctx, class)
	g.mu.Lock()
	defer g.mu.Unlock()
	deny := func(reason string) (string, uint64, string) {
		if auditDenied {
			ev := NativeShellAudit{
				Operation:   operation,
				Phase:       "denied",
				CallerClass: class,
				PrincipalID: principalID,
				Generation:  g.generation,
			}
			_ = g.record(context.WithoutCancel(ctx), ev)
		}
		return "", 0, reason
	}
	if g.closed || g.revoking || g.trust == nil || principalErr != nil || !nativeFileClass(class) {
		return deny("native_shell_trusted_principal_required")
	}
	grant, err := g.effectiveLiveGrant(class, principalID)
	if err != nil {
		return "", 0, "trust_store_unavailable"
	}
	if grant == nil {
		return deny("native_shell_grant_required")
	}
	return principalID, g.generation, ""
}

func shellWaitErrorResult(action, reason string) *mcp.CallToolResult {
	out := shellWaitOutput{
		Action: action,
		Status: "error",
		Error:  reason,
	}
	data, _ := json.Marshal(out)
	return &mcp.CallToolResult{
		IsError:           true,
		StructuredContent: json.RawMessage(data),
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
	}
}

func formatShellWaitText(out shellWaitOutput) string {
	var b strings.Builder
	switch out.Status {
	case "delivered":
		for i, j := range out.DeliveredJobs {
			if i > 0 {
				b.WriteString("\n\n")
			}
			fmt.Fprintf(&b, "%s [%s, exit=%d, %.2fs] %s", j.JobID, j.Status, j.ExitCode, j.WallTimeSeconds, j.CommandPreview)
			if j.Error != "" {
				fmt.Fprintf(&b, " (error=%s)", j.Error)
			}
			if strings.TrimSpace(j.Output) != "" {
				b.WriteString("\n")
				b.WriteString(strings.TrimRight(j.Output, "\n"))
			}
		}
		if len(out.RunningJobs) > 0 {
			fmt.Fprintf(&b, "\n\nStill running (%d):", len(out.RunningJobs))
			for _, j := range out.RunningJobs {
				fmt.Fprintf(&b, "\n- %s [running, up %.1fs] %s", j.JobID, j.WallTimeSeconds, j.CommandPreview)
			}
		}
	case "running":
		if out.Message != "" {
			b.WriteString(out.Message)
		} else {
			fmt.Fprintf(&b, "%d background shell job(s) still running:", out.RunningCount)
		}
		for _, j := range out.RunningJobs {
			fmt.Fprintf(&b, "\n- %s [running, up %.1fs / timeout %.0fs] %s", j.JobID, j.WallTimeSeconds, j.TimeoutSeconds, j.CommandPreview)
			if strings.TrimSpace(j.Output) != "" {
				b.WriteString("\n  preview:\n  ")
				b.WriteString(strings.ReplaceAll(strings.TrimRight(j.Output, "\n"), "\n", "\n  "))
			}
		}
	case "cancelled":
		for i, j := range out.DeliveredJobs {
			if i > 0 {
				b.WriteString("\n\n")
			}
			fmt.Fprintf(&b, "%s [%s, exit=%d, %.2fs] %s", j.JobID, j.Status, j.ExitCode, j.WallTimeSeconds, j.CommandPreview)
			if strings.TrimSpace(j.Output) != "" {
				b.WriteString("\n")
				b.WriteString(strings.TrimRight(j.Output, "\n"))
			}
		}
		if b.Len() == 0 && out.Message != "" {
			b.WriteString(out.Message)
		}
	case "listed":
		if len(out.Jobs) == 0 {
			b.WriteString("No background shell jobs.")
		} else {
			for i, j := range out.Jobs {
				if i > 0 {
					b.WriteString("\n")
				}
				if j.Status == "running" {
					fmt.Fprintf(&b, "%s [running, up %.1fs / timeout %.0fs] %s", j.JobID, j.WallTimeSeconds, j.TimeoutSeconds, j.CommandPreview)
				} else {
					fmt.Fprintf(&b, "%s [%s, exit=%d, %.2fs, delivered=%v] %s", j.JobID, j.Status, j.ExitCode, j.WallTimeSeconds, j.Delivered, j.CommandPreview)
				}
				if strings.TrimSpace(j.Output) != "" {
					b.WriteString("\n")
					b.WriteString(strings.TrimRight(j.Output, "\n"))
				}
			}
		}
	default:
		if out.Message != "" {
			b.WriteString(out.Message)
		} else {
			fmt.Fprintf(&b, "shell_wait %s (%s)", out.Action, out.Status)
		}
	}
	return b.String()
}

func (d *Daemon) resolveShellWaitBudget(class CallerClass, requested int, jobDefault int, jobCount int) int {
	budget := d.resolveNativeShellOutputBudget(class, requested)
	if requested == 0 && jobDefault > 0 {
		budget = d.resolveNativeShellOutputBudget(class, jobDefault)
	}
	if budget > 0 && jobCount > 1 {
		perJob := budget / jobCount
		if perJob < shellJobPreviewMaxBytes {
			perJob = shellJobPreviewMaxBytes
		}
		return perJob
	}
	return budget
}

func (d *Daemon) callNativeShellWait(ctx context.Context, class CallerClass, in shellWaitInput) *mcp.CallToolResult {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "wait"
	}
	switch action {
	case "wait", "list", "status", "cancel":
	default:
		return shellWaitErrorResult(action, "invalid_action")
	}
	if in.MaxOutputBytes < 0 {
		return shellWaitErrorResult(action, "invalid_max_output_bytes")
	}
	if math.IsNaN(in.MaxWaitSeconds) || math.IsInf(in.MaxWaitSeconds, 0) || in.MaxWaitSeconds < 0 {
		return shellWaitErrorResult(action, "invalid_max_wait_seconds")
	}

	principalID, gen, denyReason := d.verifyNativeShellGrant(ctx, class, "shell_wait", true)
	if denyReason != "" {
		return shellWaitErrorResult(action, denyReason)
	}
	if d.shellJobs == nil {
		return shellWaitErrorResult(action, "async_shell_unavailable")
	}

	jobID := strings.TrimSpace(in.JobID)
	m := d.shellJobs

	switch action {
	case "list":
		m.mu.Lock()
		m.evictExpiredLocked(time.Now())
		visible := m.visibleJobsLocked(class, principalID, gen)
		out := shellWaitOutput{Action: "list", Status: "listed"}
		for _, j := range visible {
			if !j.settled {
				out.RunningCount++
			}
			out.Jobs = append(out.Jobs, d.snapshotJobLocked(j, false, 0))
		}
		m.mu.Unlock()
		return fastToolResult(formatShellWaitText(out), out, false)

	case "status":
		if jobID == "" {
			return d.callNativeShellWait(ctx, class, shellWaitInput{Action: "list", MaxOutputBytes: in.MaxOutputBytes})
		}
		m.mu.Lock()
		m.evictExpiredLocked(time.Now())
		j := m.visibleJobByIDLocked(jobID, class, principalID, gen)
		if j == nil {
			m.mu.Unlock()
			return shellWaitErrorResult("status", "shell_job_not_found")
		}
		budget := d.resolveShellWaitBudget(class, in.MaxOutputBytes, j.maxOutputBytes, 1)
		if !j.settled && in.MaxOutputBytes == 0 {
			budget = shellJobPreviewMaxBytes
		}
		snap := d.snapshotJobLocked(j, true, budget)
		runningCount := 0
		for _, item := range m.visibleJobsLocked(class, principalID, gen) {
			if !item.settled {
				runningCount++
			}
		}
		m.mu.Unlock()
		out := shellWaitOutput{
			Action:       "status",
			Status:       "listed",
			RunningCount: runningCount,
			Jobs:         []shellJobSnapshot{snap},
		}
		return fastToolResult(formatShellWaitText(out), out, false)

	case "cancel":
		if jobID == "" {
			return shellWaitErrorResult("cancel", "job_id_required")
		}
		var targets []*managedShellJob
		m.mu.Lock()
		m.evictExpiredLocked(time.Now())
		if jobID == "all" {
			for _, j := range m.visibleJobsLocked(class, principalID, gen) {
				if !j.settled {
					targets = append(targets, j)
				}
			}
		} else {
			j := m.visibleJobByIDLocked(jobID, class, principalID, gen)
			if j == nil {
				m.mu.Unlock()
				return shellWaitErrorResult("cancel", "shell_job_not_found")
			}
			targets = []*managedShellJob{j}
		}
		for _, j := range targets {
			if !j.settled && j.cancel != nil {
				j.cancel()
			}
		}
		m.mu.Unlock()

		if len(targets) == 0 {
			out := shellWaitOutput{
				Action:  "cancel",
				Status:  "idle",
				Message: "No running background shell jobs to cancel.",
			}
			return fastToolResult(formatShellWaitText(out), out, false)
		}

		// Wait briefly for each cancelled process group to reap.
		reapDeadline := time.Now().Add(3 * time.Second)
		for _, j := range targets {
			rem := time.Until(reapDeadline)
			if rem <= 0 {
				break
			}
			timer := time.NewTimer(rem)
			select {
			case <-j.done:
				timer.Stop()
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
			}
		}

		m.mu.Lock()
		now := time.Now()
		out := shellWaitOutput{Action: "cancel", Status: "cancelled"}
		for _, j := range targets {
			if j.settled && !j.delivered {
				j.delivered = true
				j.deliveredAt = now
			}
			budget := d.resolveShellWaitBudget(class, in.MaxOutputBytes, j.maxOutputBytes, len(targets))
			out.DeliveredJobs = append(out.DeliveredJobs, d.snapshotJobLocked(j, true, budget))
		}
		for _, item := range m.visibleJobsLocked(class, principalID, gen) {
			if !item.settled {
				out.RunningCount++
			}
		}
		m.mu.Unlock()
		return fastToolResult(formatShellWaitText(out), out, false)

	default: // "wait"
		waitDur := shellJobDefaultWait
		if in.MaxWaitSeconds > 0 {
			waitDur = time.Duration(in.MaxWaitSeconds * float64(time.Second))
		}
		if shellJobMaxWait > 0 && waitDur > shellJobMaxWait {
			waitDur = shellJobMaxWait
		}
		startedWait := time.Now()
		deadline := startedWait.Add(waitDur)

		for {
			// Fail closed if shell grant was revoked while waiting.
			if curPrincipal, curGen, errReason := d.verifyNativeShellGrant(ctx, class, "shell_wait", false); errReason != "" || curPrincipal != principalID || curGen != gen {
				if errReason == "" {
					errReason = "native_shell_grant_required"
				}
				return shellWaitErrorResult("wait", errReason)
			}

			m.mu.Lock()
			now := time.Now()
			m.evictExpiredLocked(now)

			if jobID != "" {
				j := m.visibleJobByIDLocked(jobID, class, principalID, gen)
				if j == nil {
					m.mu.Unlock()
					return shellWaitErrorResult("wait", "shell_job_not_found")
				}
				if j.settled {
					j.delivered = true
					j.deliveredAt = now
					budget := d.resolveShellWaitBudget(class, in.MaxOutputBytes, j.maxOutputBytes, 1)
					snap := d.snapshotJobLocked(j, true, budget)
					var running []shellJobSnapshot
					for _, item := range m.visibleJobsLocked(class, principalID, gen) {
						if !item.settled {
							running = append(running, d.snapshotJobLocked(item, false, 0))
						}
					}
					m.mu.Unlock()
					out := shellWaitOutput{
						Action:        "wait",
						Status:        "delivered",
						RunningCount:  len(running),
						DeliveredJobs: []shellJobSnapshot{snap},
						RunningJobs:   running,
					}
					return fastToolResult(formatShellWaitText(out), out, false)
				}
				if !now.Before(deadline) {
					snap := d.snapshotJobLocked(j, true, shellJobPreviewMaxBytes)
					runningCount := 0
					for _, item := range m.visibleJobsLocked(class, principalID, gen) {
						if !item.settled {
							runningCount++
						}
					}
					m.mu.Unlock()
					out := shellWaitOutput{
						Action:       "wait",
						Status:       "running",
						RunningCount: runningCount,
						RunningJobs:  []shellJobSnapshot{snap},
						Message:      fmt.Sprintf("Job %s still running after %.1fs; continue other work, call shell_wait again, or cancel.", j.id, time.Since(startedWait).Seconds()),
					}
					return fastToolResult(formatShellWaitText(out), out, false)
				}
				ch := m.notifyCh
				m.mu.Unlock()

				rem := time.Until(deadline)
				if rem <= 0 {
					continue
				}
				timer := time.NewTimer(rem)
				select {
				case <-ch:
					timer.Stop()
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					out := shellWaitOutput{
						Action:  "wait",
						Status:  "interrupted",
						Message: fmt.Sprintf("Wait interrupted; background job %s continues running. Call shell_wait to resume or cancel.", jobID),
					}
					return fastToolResult(formatShellWaitText(out), out, false)
				}
				continue
			}

			// Wait across all visible jobs for this caller/principal.
			visible := m.visibleJobsLocked(class, principalID, gen)
			var ready []*managedShellJob
			var running []*managedShellJob
			for _, j := range visible {
				if !j.settled {
					running = append(running, j)
				} else if !j.delivered {
					ready = append(ready, j)
				}
			}

			if len(ready) == 0 && len(running) == 0 {
				m.mu.Unlock()
				out := shellWaitOutput{
					Action:       "wait",
					Status:       "idle",
					RunningCount: 0,
					Message:      "No running or undelivered background shell jobs. Do not call shell_wait again until a new background command is started.",
				}
				return fastToolResult(formatShellWaitText(out), out, false)
			}

			shouldDeliver := false
			if !in.WaitAll && len(ready) > 0 {
				shouldDeliver = true
			} else if in.WaitAll && len(running) == 0 && len(ready) > 0 {
				shouldDeliver = true
			} else if !now.Before(deadline) {
				shouldDeliver = true
			}

			if shouldDeliver {
				out := shellWaitOutput{
					Action:       "wait",
					RunningCount: len(running),
				}
				if len(ready) > 0 {
					out.Status = "delivered"
					for _, j := range ready {
						j.delivered = true
						j.deliveredAt = now
						budget := d.resolveShellWaitBudget(class, in.MaxOutputBytes, j.maxOutputBytes, len(ready))
						out.DeliveredJobs = append(out.DeliveredJobs, d.snapshotJobLocked(j, true, budget))
					}
					for _, j := range running {
						out.RunningJobs = append(out.RunningJobs, d.snapshotJobLocked(j, false, 0))
					}
				} else {
					out.Status = "running"
					out.Message = fmt.Sprintf("%d background shell job(s) still running after %.1fs; continue other work, call shell_wait again, or cancel.", len(running), time.Since(startedWait).Seconds())
					for _, j := range running {
						out.RunningJobs = append(out.RunningJobs, d.snapshotJobLocked(j, true, shellJobPreviewMaxBytes))
					}
				}
				m.mu.Unlock()
				return fastToolResult(formatShellWaitText(out), out, false)
			}

			ch := m.notifyCh
			m.mu.Unlock()

			rem := time.Until(deadline)
			if rem <= 0 {
				continue
			}
			timer := time.NewTimer(rem)
			select {
			case <-ch:
				timer.Stop()
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				out := shellWaitOutput{
					Action:  "wait",
					Status:  "interrupted",
					Message: "Wait interrupted; background shell jobs continue running. Call shell_wait to resume or cancel.",
				}
				return fastToolResult(formatShellWaitText(out), out, false)
			}
		}
	}
}

const toolDescShellWait = `Await, inspect, list, or cancel background bash jobs (bg_N) started via bash auto-backgrounding or async=true.

Call with no arguments to return any already-finished undelivered job immediately, or wait event-driven up to 25s for the next running job to complete.
Use action="list" or action="status" (with job_id) to inspect progress without consuming completion delivery, or action="cancel" (with job_id or "all") to terminate running process groups.

Requires live Shell Access. Each wait call is bounded to <=25s to stay safely within the ~60s tunnel deadline; interrupting a wait does not kill background jobs, while Shell Access revocation or daemon shutdown immediately terminates all running background process groups.`

func (d *Daemon) registerNativeShellWaitTool(s *mcp.Server, class CallerClass) {
	if d.nativeShell == nil || d.nativeShell.audit == nil || d.nativeShell.trust == nil {
		return
	}
	tool := &mcp.Tool{
		Name:        "shell_wait",
		Description: toolDescShellWait,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: new(false),
			OpenWorldHint:   new(false),
		},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in shellWaitInput) (*mcp.CallToolResult, any, error) {
		return d.callNativeShellWait(ctx, class, in), nil, nil
	})
}
