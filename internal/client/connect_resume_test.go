package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMobileResumeReplacesStalledPoll(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	var reads atomic.Int32
	canceled := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 1 {
			select {
			case <-r.Context().Done():
				close(canceled)
				return
			case <-release:
			}
		}
		_ = json.NewEncoder(w).Encode(remotewire.Snapshot{Host: "resumed"})
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	var a *mobileApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newMobileApp(cx)
		return core.View{}
	})
	client, _, err := newRemoteClient(srv.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.close)
	app.Post(func() {
		a.client = client
		a.connected.Set(true)
		a.startPolling()
	})
	app.WaitUntil(5*time.Second, func() bool { return reads.Load() == 1 })
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleBackground})
	app.Advance(3 * time.Second)
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleActive})
	app.WaitUntil(5*time.Second, func() bool { return a.state.GetUntracked().Host == "resumed" })
	waitConnectionRequest(t, canceled)
	if !a.connected.GetUntracked() || a.err.GetUntracked() != "" || a.stateLoading {
		t.Fatalf("resume lost connection or kept stale loading/error: connected=%v loading=%v error=%q", a.connected.GetUntracked(), a.stateLoading, a.err.GetUntracked())
	}
	for range 3 {
		app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleBackground})
		app.Advance(3 * time.Second)
		app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleActive})
		app.WaitUntil(5*time.Second, func() bool { return !a.stateLoading })
		before := reads.Load()
		app.Advance(3 * time.Second)
		app.WaitUntil(5*time.Second, func() bool { return reads.Load() > before })
		app.WaitUntil(5*time.Second, func() bool { return !a.stateLoading })
	}
}

func TestMobileResumeIgnoresQueuedOldPoll(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			a, posts := newConnectionTestApp(t)
			client, started, release := delayedStateServer(t, status, "old")
			a.client = client
			a.connected.Set(true)
			a.state.Set(remotewire.Snapshot{Host: "current"})
			a.refreshState()
			waitConnectionRequest(t, started)
			release()
			var stale func()
			select {
			case stale = <-posts:
			case <-time.After(5 * time.Second):
				t.Fatal("old state response was not posted")
			}
			a.cancelPollReads()
			a.refreshState()
			stale()
			if !a.connected.GetUntracked() || a.client != client || !a.stateLoading || !a.refreshing.GetUntracked() || a.state.GetUntracked().Host != "current" || a.err.GetUntracked() != "" {
				t.Fatal("queued pre-resume response changed the connection or cleared the new read's loading state")
			}
			runConnectionPost(t, posts)
		})
	}
}

func TestMobileResumeKeepsTranscriptDraftAndPendingWrite(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	var reads, writes atomic.Int32
	readCanceled := make(chan struct{})
	writeStarted := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			if writes.Add(1) == 1 {
				close(writeStarted)
			}
			select {
			case <-r.Context().Done():
				return
			case <-release:
			}
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/api/state":
			_ = json.NewEncoder(w).Encode(remotewire.Snapshot{Host: "fixture"})
		case r.URL.Path == "/api/session/session":
			if reads.Add(1) == 1 {
				select {
				case <-r.Context().Done():
					close(readCanceled)
					return
				case <-release:
				}
			}
			_ = json.NewEncoder(w).Encode(remotewire.Transcript{
				ID: "session", Title: "resumed", Running: true,
				Messages: []remotewire.Message{{Role: "user", Text: "kept"}},
			})
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	var a *mobileApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newMobileApp(cx)
		return core.View{}
	})
	client, _, err := newRemoteClient(srv.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.close)
	app.Post(func() {
		a.client = client
		a.active.Set("session")
		a.messages.Set([]remotewire.Message{{Role: "user", Text: "kept"}})
		a.running.Set(true)
		a.draft.Set("unsent draft")
		a.sending.Set(true)
		a.connected.Set(true)
	})
	app.WaitUntil(5*time.Second, func() bool { return reads.Load() == 1 })
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- client.post("/api/sessions/session/prompt", map[string]string{"text": "sent once"}, nil)
	}()
	waitConnectionRequest(t, writeStarted)
	for range 2 {
		app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleBackground})
		app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleActive})
		app.WaitUntil(5*time.Second, func() bool { return a.activeTitle.GetUntracked() == "resumed" && !a.transcriptLoading })
	}
	waitConnectionRequest(t, readCanceled)
	select {
	case err := <-writeDone:
		t.Fatalf("resume interrupted the pending write: %v", err)
	default:
	}
	if a.active.GetUntracked() != "session" || a.draft.GetUntracked() != "unsent draft" || !a.running.GetUntracked() || !a.sending.GetUntracked() || a.transcriptErr.GetUntracked() != "" {
		t.Fatal("resume reset the current session, draft, running operation or transcript")
	}
	if got := a.messages.GetUntracked(); len(got) != 1 || got[0].Text != "kept" {
		t.Fatalf("resume lost transcript: %+v", got)
	}
	release <- struct{}{}
	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatalf("pending write failed after resume: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pending write did not finish")
	}
	if writes.Load() != 1 {
		t.Fatalf("resume resent the write %d times", writes.Load())
	}
}
