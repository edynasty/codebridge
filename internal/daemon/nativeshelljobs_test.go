package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func decodeShellWaitResult(t *testing.T, res *mcp.CallToolResult) shellWaitOutput {
	t.Helper()
	if res == nil || res.StructuredContent == nil {
		t.Fatalf("missing structured content in shell_wait result: %+v", res)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal shell_wait structured content: %v", err)
	}
	var out shellWaitOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal shell_wait output (%s): %v", string(raw), err)
	}
	return out
}

func TestBashAutoBackgroundsPastThresholdAndDeliversViaShellWait(t *testing.T) {
	prevThresh := remoteShellAutoBackgroundThreshold
	remoteShellAutoBackgroundThreshold = 200 * time.Millisecond
	t.Cleanup(func() { remoteShellAutoBackgroundThreshold = prevThresh })

	_, _, session, root := setupFastToolsTestEnv(t, true, true)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 1. Short command finishes inline synchronously without leaking into shell_wait.
	quickRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"command": "echo quick_sync", "cwd": root},
	})
	if err != nil || quickRes.IsError {
		t.Fatalf("quick bash failed: err=%v res=%+v", err, quickRes)
	}
	quickOut := decodeStructured[nativeBashOutput](t, quickRes)
	if quickOut.Backgrounded || quickOut.JobID != "" || quickOut.ExitCode != 0 || !strings.Contains(quickOut.Output, "quick_sync") {
		t.Fatalf("unexpected quick sync output: %+v", quickOut)
	}

	idleRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "shell_wait", Arguments: map[string]any{}})
	if err != nil || idleRes.IsError {
		t.Fatalf("idle shell_wait failed: err=%v res=%+v", err, idleRes)
	}
	idleOut := decodeShellWaitResult(t, idleRes)
	if idleOut.Status != "idle" || idleOut.RunningCount != 0 {
		t.Fatalf("expected idle shell_wait after sync bash, got %+v", idleOut)
	}

	// 2. Slow command promotes to background at threshold (~200ms) with live preview.
	startSlow := time.Now()
	slowRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"command": "echo phase1; sleep 0.6; echo phase2", "cwd": root},
	})
	elapsedSlow := time.Since(startSlow)
	if err != nil || slowRes.IsError {
		t.Fatalf("auto-background bash failed: err=%v res=%+v", err, slowRes)
	}
	if elapsedSlow > 2*time.Second {
		t.Fatalf("auto-background bash took too long (%v)", elapsedSlow)
	}
	slowOut := decodeStructured[nativeBashOutput](t, slowRes)
	if !slowOut.Backgrounded || slowOut.Status != "running" || !strings.HasPrefix(slowOut.JobID, "bg_") || slowOut.ExitCode != -1 {
		t.Fatalf("expected auto-backgrounded output, got %+v", slowOut)
	}
	if !strings.Contains(slowOut.Output, "phase1") || !strings.Contains(slowOut.Output, slowOut.JobID) {
		t.Fatalf("expected live preview + job notice in auto-bg output, got %q", slowOut.Output)
	}

	// 3. Zero-argument shell_wait wakes event-driven when the command completes.
	waitRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "shell_wait", Arguments: map[string]any{}})
	if err != nil || waitRes.IsError {
		t.Fatalf("shell_wait failed: err=%v res=%+v", err, waitRes)
	}
	waitOut := decodeShellWaitResult(t, waitRes)
	if waitOut.Status != "delivered" || len(waitOut.DeliveredJobs) != 1 || waitOut.RunningCount != 0 {
		t.Fatalf("unexpected shell_wait delivery: %+v", waitOut)
	}
	job := waitOut.DeliveredJobs[0]
	if job.JobID != slowOut.JobID || job.Status != "completed" || job.ExitCode != 0 ||
		!strings.Contains(job.Output, "phase1") || !strings.Contains(job.Output, "phase2") {
		t.Fatalf("unexpected delivered job snapshot: %+v", job)
	}

	// 4. Subsequent zero-arg shell_wait returns idle (no duplicate delivery loop).
	againRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "shell_wait", Arguments: map[string]any{}})
	if err != nil || againRes.IsError {
		t.Fatalf("second shell_wait failed: err=%v res=%+v", err, againRes)
	}
	if againOut := decodeShellWaitResult(t, againRes); againOut.Status != "idle" {
		t.Fatalf("expected idle after delivery consumed, got %+v", againOut)
	}

	// 5. Explicit job_id lookup still works during consumed retention window.
	byIDRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "shell_wait",
		Arguments: map[string]any{"job_id": slowOut.JobID},
	})
	if err != nil || byIDRes.IsError {
		t.Fatalf("explicit job_id wait failed: err=%v res=%+v", err, byIDRes)
	}
	if byIDOut := decodeShellWaitResult(t, byIDRes); byIDOut.Status != "delivered" || len(byIDOut.DeliveredJobs) != 1 || byIDOut.DeliveredJobs[0].JobID != slowOut.JobID {
		t.Fatalf("expected explicit job_id lookup to succeed, got %+v", byIDOut)
	}
}

func TestBashExplicitAsyncParallelWaitListStatusAndCancel(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, true)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Start fast async job.
	fastRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"command": "echo fast_start; sleep 0.25; echo fast_end",
			"cwd":     root,
			"async":   true,
		},
	})
	if err != nil || fastRes.IsError {
		t.Fatalf("fast async bash failed: err=%v res=%+v", err, fastRes)
	}
	fastOut := decodeStructured[nativeBashOutput](t, fastRes)
	if !fastOut.Backgrounded || fastOut.JobID == "" {
		t.Fatalf("expected backgrounded fast job: %+v", fastOut)
	}

	// Start slow async job with child process recording PIDs.
	pidFile := filepath.Join(root, "async_pids.txt")
	slowCmd := "echo slow_live_preview; echo $$ > " + shellQuote(pidFile) + "; sleep 30 & echo $! >> " + shellQuote(pidFile) + "; wait"
	slowRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"command": slowCmd,
			"cwd":     root,
			"async":   true,
		},
	})
	if err != nil || slowRes.IsError {
		t.Fatalf("slow async bash failed: err=%v res=%+v", err, slowRes)
	}
	slowOut := decodeStructured[nativeBashOutput](t, slowRes)
	if !slowOut.Backgrounded || slowOut.JobID == "" {
		t.Fatalf("expected backgrounded slow job: %+v", slowOut)
	}

	// Wait for slow job to emit PIDs.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, err := os.ReadFile(pidFile); err == nil && len(strings.Fields(string(data))) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("slow async job did not record parent+child PIDs")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// list & status do not consume delivery.
	listRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "shell_wait",
		Arguments: map[string]any{"action": "list"},
	})
	if err != nil || listRes.IsError {
		t.Fatalf("shell_wait list failed: err=%v res=%+v", err, listRes)
	}
	listOut := decodeShellWaitResult(t, listRes)
	if listOut.Status != "listed" || len(listOut.Jobs) != 2 {
		t.Fatalf("expected 2 listed jobs, got %+v", listOut)
	}

	statusRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "shell_wait",
		Arguments: map[string]any{"action": "status", "job_id": slowOut.JobID},
	})
	if err != nil || statusRes.IsError {
		t.Fatalf("shell_wait status failed: err=%v res=%+v", err, statusRes)
	}
	statusOut := decodeShellWaitResult(t, statusRes)
	if len(statusOut.Jobs) != 1 || statusOut.Jobs[0].Status != "running" || !strings.Contains(statusOut.Jobs[0].Output, "slow_live_preview") {
		t.Fatalf("expected live preview in status, got %+v", statusOut)
	}

	// wait (any) wakes up as soon as fast job finishes, leaving slow job running.
	waitAnyRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "shell_wait",
		Arguments: map[string]any{},
	})
	if err != nil || waitAnyRes.IsError {
		t.Fatalf("shell_wait any failed: err=%v res=%+v", err, waitAnyRes)
	}
	waitAnyOut := decodeShellWaitResult(t, waitAnyRes)
	if waitAnyOut.Status != "delivered" || len(waitAnyOut.DeliveredJobs) != 1 ||
		waitAnyOut.DeliveredJobs[0].JobID != fastOut.JobID || waitAnyOut.RunningCount != 1 {
		t.Fatalf("unexpected wait(any) result: %+v", waitAnyOut)
	}

	// Bounded long-poll wait returns status="running" (not an error) when job still runs.
	tickRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "shell_wait",
		Arguments: map[string]any{"max_wait_seconds": 0.15},
	})
	if err != nil || tickRes.IsError {
		t.Fatalf("bounded shell_wait failed: err=%v res=%+v", err, tickRes)
	}
	tickOut := decodeShellWaitResult(t, tickRes)
	if tickOut.Status != "running" || tickOut.RunningCount != 1 || len(tickOut.RunningJobs) != 1 || tickOut.RunningJobs[0].JobID != slowOut.JobID {
		t.Fatalf("expected running long-poll tick, got %+v", tickOut)
	}

	// Cancel kills slow job and its child process group cleanly.
	cancelRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "shell_wait",
		Arguments: map[string]any{"action": "cancel", "job_id": slowOut.JobID},
	})
	if err != nil || cancelRes.IsError {
		t.Fatalf("shell_wait cancel failed: err=%v res=%+v", err, cancelRes)
	}
	cancelOut := decodeShellWaitResult(t, cancelRes)
	if cancelOut.Status != "cancelled" || len(cancelOut.DeliveredJobs) != 1 || !cancelOut.DeliveredJobs[0].Cancelled || cancelOut.RunningCount != 0 {
		t.Fatalf("unexpected cancel output: %+v", cancelOut)
	}

	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range strings.Fields(string(pidBytes)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("cancelled async job descendant %d survived: %v", pid, err)
		}
	}
}

func TestAsyncShellJobRevocationKillsBackgroundProcessGroupAndWakesWaiter(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()

	grant, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	pidFile := filepath.Join(root, "revoked_pids.txt")
	cmd := "echo $$ > " + shellQuote(pidFile) + "; sleep 30 & echo $! >> " + shellQuote(pidFile) + "; wait"

	res := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: cmd,
		Cwd:     root,
		Async:   true,
	})
	out := decodeNativeBashResult(t, res.StructuredContent)
	if res.IsError || !out.Backgrounded || out.JobID == "" {
		t.Fatalf("async start failed: isErr=%v out=%+v", res.IsError, out)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, err := os.ReadFile(pidFile); err == nil && len(strings.Fields(string(data))) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background process did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Start a blocking shell_wait in parallel; revocation must wake it and fail closed.
	waitCh := make(chan *mcp.CallToolResult, 1)
	go func() {
		waitCh <- d.callNativeShellWait(context.Background(), CallerRemoteAI, shellWaitInput{MaxWaitSeconds: 10})
	}()
	time.Sleep(80 * time.Millisecond)

	if _, err := d.revokeNativeShellTrust(grant.ID); err != nil {
		t.Fatal(err)
	}

	// Every process in the background process group must already be reaped when revocation returns.
	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range strings.Fields(string(pidBytes)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("background process %d survived shell grant revocation: %v", pid, err)
		}
	}

	// In-flight shell_wait must wake quickly and fail closed.
	select {
	case wres := <-waitCh:
		if !wres.IsError {
			t.Fatalf("expected shell_wait to fail closed after revocation, got %+v", wres)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shell_wait did not wake up after revocation")
	}

	// Re-granting shell access starts a new generation; old pre-revocation jobs must stay invisible.
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	listRes := d.callNativeShellWait(context.Background(), CallerRemoteAI, shellWaitInput{Action: "list"})
	listOut := decodeShellWaitResult(t, listRes)
	if listRes.IsError || len(listOut.Jobs) != 0 {
		t.Fatalf("pre-revocation job leaked across grant generation: %+v", listOut)
	}
}

func TestAsyncShellJobIsolationRedactionShortTimeoutAndRetention(t *testing.T) {
	prevThresh := remoteShellAutoBackgroundThreshold
	prevRetain := shellJobConsumedRetention
	remoteShellAutoBackgroundThreshold = 200 * time.Millisecond
	shellJobConsumedRetention = 60 * time.Millisecond
	t.Cleanup(func() {
		remoteShellAutoBackgroundThreshold = prevThresh
		shellJobConsumedRetention = prevRetain
	})

	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()

	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerLocalMCP, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}

	secret := "cb-async-secret-value-987654"
	d.redactor.register(secret)
	root := t.TempDir()

	// 1. Short explicit timeout <= threshold+guard does NOT auto-background; times out inline.
	shortRes := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: "sleep 5",
		Cwd:     root,
		Timeout: 0.25,
	})
	shortOut := decodeNativeBashResult(t, shortRes.StructuredContent)
	if !shortRes.IsError || !shortOut.TimedOut || shortOut.Backgrounded || shortOut.Error != "command_timed_out" {
		t.Fatalf("short timeout should time out inline without backgrounding: isErr=%v out=%+v", shortRes.IsError, shortOut)
	}

	// 2. Async output and command preview are redacted, and local_mcp cannot see remote_ai jobs.
	asyncRes := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: "echo " + secret + "; sleep 0.2; echo done_" + secret,
		Cwd:     root,
		Async:   true,
	})
	asyncOut := decodeNativeBashResult(t, asyncRes.StructuredContent)
	if asyncRes.IsError || !asyncOut.Backgrounded {
		t.Fatalf("async start failed: %+v", asyncOut)
	}
	if strings.Contains(asyncOut.Output, secret) {
		t.Fatalf("secret leaked in async start output: %q", asyncOut.Output)
	}

	// local_mcp caller must not see remote_ai's job.
	localList := d.callNativeShellWait(context.Background(), CallerLocalMCP, shellWaitInput{Action: "list"})
	localListOut := decodeShellWaitResult(t, localList)
	if len(localListOut.Jobs) != 0 {
		t.Fatalf("caller class isolation violated; local_mcp saw %+v", localListOut.Jobs)
	}
	localStatus := d.callNativeShellWait(context.Background(), CallerLocalMCP, shellWaitInput{Action: "status", JobID: asyncOut.JobID})
	if !localStatus.IsError {
		t.Fatalf("local_mcp should not inspect remote_ai job: %+v", localStatus)
	}

	// remote_ai waits and gets redacted output + redacted command_preview.
	waitRes := d.callNativeShellWait(context.Background(), CallerRemoteAI, shellWaitInput{JobID: asyncOut.JobID})
	waitOut := decodeShellWaitResult(t, waitRes)
	if waitRes.IsError || waitOut.Status != "delivered" || len(waitOut.DeliveredJobs) != 1 {
		t.Fatalf("wait failed: %+v", waitOut)
	}
	delivered := waitOut.DeliveredJobs[0]
	if strings.Contains(delivered.Output, secret) || strings.Contains(delivered.CommandPreview, secret) {
		t.Fatalf("secret leaked in delivered job: %+v", delivered)
	}
	if !strings.Contains(delivered.Output, "[redacted]") {
		t.Fatalf("expected redacted marker in output: %q", delivered.Output)
	}

	// Verify audit target summary helper for shell_wait variants.
	if got := summarizeToolTarget("shell_wait", nil); got != "wait (any)" {
		t.Fatalf("summarizeToolTarget(shell_wait, nil) = %q, want wait (any)", got)
	}
	if got := summarizeToolTarget("shell_wait", map[string]any{"wait_all": true}); got != "wait (all)" {
		t.Fatalf("summarizeToolTarget(shell_wait, wait_all) = %q, want wait (all)", got)
	}
	if got := summarizeToolTarget("shell_wait", map[string]any{"action": "cancel", "job_id": "bg_3"}); got != "cancel bg_3" {
		t.Fatalf("summarizeToolTarget(shell_wait, cancel) = %q, want cancel bg_3", got)
	}

	// 3. Consumed retention evicts job after shellJobConsumedRetention.
	time.Sleep(90 * time.Millisecond)
	afterEvict := d.callNativeShellWait(context.Background(), CallerRemoteAI, shellWaitInput{Action: "list"})
	afterEvictOut := decodeShellWaitResult(t, afterEvict)
	if len(afterEvictOut.Jobs) != 0 {
		t.Fatalf("expected consumed job to be evicted, got %+v", afterEvictOut.Jobs)
	}
}

func TestAsyncShellJobWaitAllCapacityAndCancelAll(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()

	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()

	// 1. wait_all waits for both quick async jobs to settle together.
	for i := 0; i < 2; i++ {
		res := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
			Command: "sleep 0.15; echo job_" + strconv.Itoa(i),
			Cwd:     root,
			Async:   true,
		})
		if res.IsError {
			t.Fatalf("start async job %d failed: %+v", i, res)
		}
	}
	waitAllRes := d.callNativeShellWait(context.Background(), CallerRemoteAI, shellWaitInput{WaitAll: true})
	waitAllOut := decodeShellWaitResult(t, waitAllRes)
	if waitAllRes.IsError || waitAllOut.Status != "delivered" || len(waitAllOut.DeliveredJobs) != 2 || waitAllOut.RunningCount != 0 {
		t.Fatalf("wait_all unexpected output: %+v", waitAllOut)
	}

	// 2. Fill all shellJobMaxRunning slots; next async=true rejects with shell_jobs_at_capacity,
	// while normal sync bash still succeeds (matching omp's capacity fallthrough).
	for i := 0; i < shellJobMaxRunning; i++ {
		res := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
			Command: "sleep 30",
			Cwd:     root,
			Async:   true,
		})
		if res.IsError {
			t.Fatalf("slot %d start failed: %+v", i, res)
		}
	}
	overRes := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: "echo overflow",
		Cwd:     root,
		Async:   true,
	})
	overOut := decodeNativeBashResult(t, overRes.StructuredContent)
	if !overRes.IsError || overOut.Error != "shell_jobs_at_capacity" {
		t.Fatalf("expected shell_jobs_at_capacity, got isErr=%v out=%+v", overRes.IsError, overOut)
	}

	syncRes := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: "echo sync_fallthrough_ok",
		Cwd:     root,
	})
	syncOut := decodeNativeBashResult(t, syncRes.StructuredContent)
	if syncRes.IsError || syncOut.Backgrounded || !strings.Contains(syncOut.Output, "sync_fallthrough_ok") {
		t.Fatalf("expected sync fallthrough while at capacity, got isErr=%v out=%+v", syncRes.IsError, syncOut)
	}

	// 3. cancel all terminates every running slot cleanly.
	cancelAllRes := d.callNativeShellWait(context.Background(), CallerRemoteAI, shellWaitInput{Action: "cancel", JobID: "all"})
	cancelAllOut := decodeShellWaitResult(t, cancelAllRes)
	if cancelAllRes.IsError || cancelAllOut.Status != "cancelled" || len(cancelAllOut.DeliveredJobs) != shellJobMaxRunning || cancelAllOut.RunningCount != 0 {
		t.Fatalf("cancel all unexpected output: %+v", cancelAllOut)
	}
}

func TestAsyncShellJobTimeoutCapAndFinishedRetentionBound(t *testing.T) {
	if remoteShellAsyncDefaultTimeout != 300*time.Second {
		t.Fatalf("remoteShellAsyncDefaultTimeout = %v, want 300s", remoteShellAsyncDefaultTimeout)
	}
	if remoteShellAsyncMaxTimeout != 1800*time.Second {
		t.Fatalf("remoteShellAsyncMaxTimeout = %v, want 1800s", remoteShellAsyncMaxTimeout)
	}
	if shellJobConsumedRetention != 5*time.Minute {
		t.Fatalf("shellJobConsumedRetention = %v, want 5m", shellJobConsumedRetention)
	}

	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()

	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()

	// 1. Explicit timeout of 1200s (20m) is honored without capping.
	res1200 := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: "sleep 30",
		Cwd:     root,
		Timeout: 1200,
		Async:   true,
	})
	out1200 := decodeNativeBashResult(t, res1200.StructuredContent)
	if res1200.IsError || !out1200.Backgrounded || strings.Contains(out1200.Output, "timeout capped") || !strings.Contains(out1200.Output, "timeout 20m0s") {
		t.Fatalf("1200s async start unexpected: isErr=%v out=%+v", res1200.IsError, out1200)
	}

	// 2. Explicit timeout above 1800s is capped at 1800s (30m).
	res3600 := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: "sleep 30",
		Cwd:     root,
		Timeout: 3600,
		Async:   true,
	})
	out3600 := decodeNativeBashResult(t, res3600.StructuredContent)
	if res3600.IsError || !out3600.Backgrounded || !strings.Contains(out3600.Output, "timeout capped at 30m0s") {
		t.Fatalf("3600s async start unexpected: isErr=%v out=%+v", res3600.IsError, out3600)
	}

	// Clean up both running jobs.
	_ = d.callNativeShellWait(context.Background(), CallerRemoteAI, shellWaitInput{Action: "cancel", JobID: "all"})

	// 3. evictExpiredLocked bounds finished jobs to shellJobMaxRetainedFinished,
	// dropping oldest delivered jobs before undelivered ones.
	mgr := newShellJobManager()
	now := time.Now()
	for i := 1; i <= shellJobMaxRetainedFinished+5; i++ {
		id := "bg_" + strconv.Itoa(i)
		delivered := i <= 10
		mgr.jobs[id] = &managedShellJob{
			id:          id,
			seq:         uint64(i),
			settled:     true,
			finishedAt:  now.Add(-time.Duration(100-i) * time.Second),
			delivered:   delivered,
			deliveredAt: now.Add(-time.Duration(100-i) * time.Second),
		}
	}
	mgr.evictExpiredLocked(now)
	if len(mgr.jobs) != shellJobMaxRetainedFinished {
		t.Fatalf("retained finished jobs = %d, want %d", len(mgr.jobs), shellJobMaxRetainedFinished)
	}
	// The 5 oldest delivered jobs (bg_1..bg_5) should be evicted; undelivered jobs stay intact.
	for i := 1; i <= 5; i++ {
		if _, ok := mgr.jobs["bg_"+strconv.Itoa(i)]; ok {
			t.Fatalf("expected oldest delivered job bg_%d to be evicted", i)
		}
	}
	for i := 11; i <= shellJobMaxRetainedFinished+5; i++ {
		if _, ok := mgr.jobs["bg_"+strconv.Itoa(i)]; !ok {
			t.Fatalf("expected undelivered job bg_%d to be retained", i)
		}
	}
}
