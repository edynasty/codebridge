package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

func slice5HoldExit(fake *fakeBrowserEngine) chan error {
	release := make(chan error, 1)
	fake.waitExit = func() error {
		return <-release
	}
	return release
}

func slice5WaitHandoff(t *testing.T, done <-chan struct{}) {
	t.Helper()
	if done == nil {
		t.Fatal("handoff channel missing")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("login handoff did not finish")
	}
}

func slice5Handoff(t *testing.T, d *Daemon, bws string) <-chan struct{} {
	t.Helper()
	d.browser.mu.Lock()
	defer d.browser.mu.Unlock()
	open := d.browser.engines[bws]
	if open == nil || open.handoffDone == nil {
		t.Fatal("handoff channel missing")
	}
	return open.handoffDone
}

func TestSlice5CallerClosedDuringLoginAndStarting(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_s5", "https://login.example:443/callback?code=secret#frag")
	d := fakeLastDaemon(t)
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_s5", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	release := slice5HoldExit(fake)
	if _, cerr = d.openBrowserLogin(context.Background(), bws); cerr != nil {
		t.Fatalf("open login: %v", cerr)
	}
	assertCallerClosed(t, d, bws, page, obs.ObservationID, "login")
	if _, _, serr := d.statusBrowser(bws, "ses_s5"); serr != nil {
		t.Fatalf("status during login: %+v", serr)
	}

	entered := make(chan struct{})
	cont := make(chan struct{})
	d.loginResumeGateForTests = func() {
		close(entered)
		<-cont
	}
	release <- nil
	<-entered
	assertCallerClosed(t, d, bws, page, obs.ObservationID, "starting")
	if _, _, serr := d.statusBrowser(bws, "ses_s5"); serr != nil {
		t.Fatalf("status during starting: %+v", serr)
	}
	close(cont)
	slice5WaitHandoff(t, slice5Handoff(t, d, bws))
	record, gerr := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "active" || record.EngineEpoch == 0 {
		t.Fatalf("resumed record: %v %+v", gerr, record)
	}
}

func assertCallerClosed(t *testing.T, d *Daemon, bws, page, obsID, state string) {
	t.Helper()
	if _, cerr := d.observeBrowser(context.Background(), bws, "ses_s5", page, observationScope{Kind: "page"}, 0, 0); cerr == nil || cerr.Reason != state {
		t.Fatalf("observe during %s: %+v", state, cerr)
	}
	if _, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_s5", PageID: page, ObservationID: obsID,
		Actions: []browserAction{{Kind: "click", Ref: "el_1"}},
	}); cerr == nil || cerr.Reason != state {
		t.Fatalf("act during %s: %+v", state, cerr)
	}
	if _, cerr := d.navigateBrowser(context.Background(), bws, "ses_s5", "https://login.example:443/"); cerr == nil || cerr.Reason != state {
		t.Fatalf("navigate during %s: %+v", state, cerr)
	}
	if _, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_s5", PageID: page, ObservationID: obsID,
		Actions: []browserAction{{Kind: "secure_fill", CredentialID: "sec_1", UsernameRef: "el_1", PasswordRef: "el_2"}},
	}); cerr == nil || cerr.Reason != state {
		t.Fatalf("secure_fill during %s: %+v", state, cerr)
	}
}

func TestSlice5GracefulCloseResumesBlankAndRejectsOldRefs(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_s5g", "https://login.example:443/path?code=abc#frag")
	d := fakeLastDaemon(t)
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_s5g", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	before := obs.EngineEpoch
	release := slice5HoldExit(fake)
	if _, cerr = d.openBrowserLogin(context.Background(), bws); cerr != nil {
		t.Fatalf("open login: %v", cerr)
	}
	fake.mu.Lock()
	headed := fake.headedLaunches
	closes := fake.closes
	fake.mu.Unlock()
	if headed != 1 || closes < 1 {
		t.Fatalf("headed=%d closes=%d", headed, closes)
	}
	release <- nil
	slice5WaitHandoff(t, slice5Handoff(t, d, bws))
	d.browser.mu.Lock()
	open := d.browser.engines[bws]
	url := ""
	if open != nil {
		url = fake.pages[open.session]
	}
	newPage := ""
	if open != nil {
		newPage = open.pageID
	}
	d.browser.mu.Unlock()
	if newPage == "" || newPage == page {
		t.Fatalf("page id was not replaced: %q", newPage)
	}
	if url != "about:blank" {
		t.Fatalf("resume url = %q, want about:blank", url)
	}
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_s5g", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: "el_1"}},
	}); cerr == nil || cerr.Reason != "stale_ref" && cerr.Reason != "unknown_page" {
		t.Fatalf("old ref after resume: %+v", cerr)
	}
	fresh, cerr := d.observeBrowser(context.Background(), bws, "ses_s5g", newPage, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("fresh observe: %v", cerr)
	}
	if fresh.EngineEpoch <= before {
		t.Fatalf("engine epoch did not advance: before %d after %d", before, fresh.EngineEpoch)
	}
}

func TestSlice5ResumeDoesNotBypassPolicy(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, _, _ := slice3Session(t, fake, "ses_s5p", "https://login.example:443/oauth?code=secret&state=abc#frag")
	d := fakeLastDaemon(t)
	release := slice5HoldExit(fake)
	if _, cerr := d.openBrowserLogin(context.Background(), bws); cerr != nil {
		t.Fatalf("open login: %v", cerr)
	}
	release <- nil
	slice5WaitHandoff(t, slice5Handoff(t, d, bws))
	d.browser.mu.Lock()
	open := d.browser.engines[bws]
	admitted := ""
	if open != nil {
		admitted = open.admittedSite
	}
	d.browser.mu.Unlock()
	if admitted != "" {
		t.Fatal("resume exposed the old site before a fresh Policy check")
	}
	if _, cerr := d.navigateBrowser(context.Background(), bws, "ses_s5p", "https://login.example:443/oauth?code=secret"); cerr != nil {
		t.Fatalf("granted resume navigation: %+v", cerr)
	}
	if _, cerr := d.navigateBrowser(context.Background(), bws, "ses_s5p", "https://other.example:443/"); cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("ungranted destination: %+v", cerr)
	}
	events, err := d.cfg.Store.EventsForStream(runtime.StreamBrowser(bws), 0, 0)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	blob := ""
	for _, ev := range events {
		blob += ev.Kind + " " + string(ev.Payload) + "\n"
	}
	for _, forbidden := range []string{"code=secret", "state=abc", "#frag", "cookie", "password"} {
		if strings.Contains(blob, forbidden) {
			t.Fatalf("journal contains %q", forbidden)
		}
	}
	if !strings.Contains(blob, "open_login") || !strings.Contains(blob, "human_window_closed") || !strings.Contains(blob, "headless_resumed") {
		t.Fatalf("missing handoff events: %s", blob)
	}
}

func TestSlice5FailurePathsFailClosed(t *testing.T) {
	t.Run("force_quit", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, _, _ := slice3Session(t, fake, "ses_s5f", "https://login.example:443/")
		d := fakeLastDaemon(t)
		release := slice5HoldExit(fake)
		if _, cerr := d.openBrowserLogin(context.Background(), bws); cerr != nil {
			t.Fatalf("open login: %v", cerr)
		}
		launches := fake.launches
		release <- errors.New("signal: killed")
		slice5WaitHandoff(t, slice5Handoff(t, d, bws))
		record, _ := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
		if record.State != "failed" || !strings.Contains(record.Reason, "headed_force_quit") {
			t.Fatalf("record: %+v", record)
		}
		if fake.launches != launches {
			t.Fatal("force quit resumed headless")
		}
	})
	t.Run("headed_launch", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, _, _ := slice3Session(t, fake, "ses_s5h", "https://login.example:443/")
		d := fakeLastDaemon(t)
		fake.failLaunch = true
		if _, cerr := d.openBrowserLogin(context.Background(), bws); cerr == nil {
			t.Fatal("headed launch failure returned success")
		}
		record, _ := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
		if record.State != "failed" || !strings.Contains(record.Reason, "headed_launch_failed") {
			t.Fatalf("record: %+v", record)
		}
	})
	t.Run("reap", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, _, _ := slice3Session(t, fake, "ses_s5r", "https://login.example:443/")
		d := fakeLastDaemon(t)
		fake.failClose = true
		if _, cerr := d.openBrowserLogin(context.Background(), bws); cerr == nil {
			t.Fatal("reap failure returned success")
		}
		record, _ := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
		if record.State != "failed" || !strings.Contains(record.Reason, "headless_reap_failed") {
			t.Fatalf("record: %+v", record)
		}
		if fake.headedLaunches != 0 {
			t.Fatal("headed launch followed a failed reap")
		}
	})
	t.Run("resume", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, _, _ := slice3Session(t, fake, "ses_s5u", "https://login.example:443/")
		d := fakeLastDaemon(t)
		release := slice5HoldExit(fake)
		if _, cerr := d.openBrowserLogin(context.Background(), bws); cerr != nil {
			t.Fatalf("open login: %v", cerr)
		}
		fake.failLaunch = true
		release <- nil
		slice5WaitHandoff(t, slice5Handoff(t, d, bws))
		record, _ := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
		if record.State != "failed" || !strings.Contains(record.Reason, "headless_reopen_failed") {
			t.Fatalf("record: %+v", record)
		}
	})
}

func TestSlice5RestartDuringLoginDoesNotReopen(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, _, _ := slice3Session(t, fake, "ses_s5d", "https://login.example:443/")
	d := fakeLastDaemon(t)
	release := slice5HoldExit(fake)
	if _, cerr := d.openBrowserLogin(context.Background(), bws); cerr != nil {
		t.Fatalf("open login: %v", cerr)
	}
	before := fake.launches
	d.recoverBrowserSessionsOnStartup()
	record, err := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if err != nil || record.State != "failed" || record.Reason != "daemon_restart" {
		t.Fatalf("recovered: %v %+v", err, record)
	}
	if fake.launches != before || fake.headedLaunches != 1 {
		t.Fatalf("restart launched another engine: launches=%d headed=%d", fake.launches, fake.headedLaunches)
	}
	release <- nil
	slice5WaitHandoff(t, slice5Handoff(t, d, bws))
	record, _ = browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if record.State != "failed" {
		t.Fatalf("watch resumed after restart: %+v", record)
	}
}

func TestSlice5StopDuringLogin(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, _, _ := slice3Session(t, fake, "ses_s5stop", "https://login.example:443/")
	d := fakeLastDaemon(t)
	release := slice5HoldExit(fake)
	if _, cerr := d.openBrowserLogin(context.Background(), bws); cerr != nil {
		t.Fatalf("open login: %v", cerr)
	}
	done := slice5Handoff(t, d, bws)
	if _, cerr := d.stopBrowser(context.Background(), bws, "ses_s5stop"); cerr != nil {
		t.Fatalf("stop during login: %+v", cerr)
	}
	release <- nil
	slice5WaitHandoff(t, done)
	record, _ := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if record.State != "closed" {
		t.Fatalf("stop did not stay closed: %+v", record)
	}
}
