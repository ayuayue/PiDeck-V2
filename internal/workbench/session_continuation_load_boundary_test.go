//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSessionContinuationBadManifestReservesArchiveAndDraftIDs(t *testing.T) {
	home, project, _, _ := startupSessionHome(t)
	for _, id := range []string{"archive-only", "draft-only"} {
		path := filepath.Join(home, "session-continuations", id)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "manifest.json"), []byte(`{"version":999}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	arch := acpArchive{ID: "archive-only", Preset: codexNativeID, ACPSessionID: "native-c1", Cwd: project,
		Turns: []turn{continuationProjectionFixture("t1")}}
	raw, err := json.Marshal(arch)
	if err != nil {
		t.Fatal(err)
	}
	writeNativeSessionFixture(t, filepath.Join(home, "acp-sessions", archiveName(arch.ID)), string(raw))
	var a *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newApp(cx)
		return core.Text{ContentFunc: func() string {
			if a.startupLoading.Get() {
				return "pending"
			}
			return "ready"
		}}
	}, nsgotest.Size(640, 360))
	t.Cleanup(sessionDraftWrites.Wait)
	t.Cleanup(configWrites.Wait)
	t.Cleanup(a.closeDiag)
	t.Cleanup(closeAllPi)
	screen.WaitFor("text:ready", 5*time.Second)
	onNativeUI(t, screen, a, func() {
		for _, id := range []string{arch.ID, "draft-only"} {
			s := a.byID[id]
			if s == nil || s.continuationError == nil || !s.nativeHistoryOnly() {
				t.Fatalf("reserved ID %s was restored as a writable old session", id)
			}
			if a.submitTurn(s, "must not send", nil, false) != "" {
				t.Fatalf("reserved ID %s accepted a prompt", id)
			}
		}
	})
}

func TestSessionContinuationRestorationPreservesLiveWorker(t *testing.T) {
	project := t.TempDir()
	a, screen := railFixture(t, project)
	onNativeUI(t, screen, a, func() {
		ws := a.workspaceOf(project)
		worker := a.blankSession("source-worker", ws, "Worker")
		worker.orchestrationID = "workflow-1"
		worker.draft.Set("worker draft")
		ws.Sessions.Set([]*session{worker})
		m := continuationFixture("logical")
		m.Workspace, m.Segments[0].Binding.Cwd = project, project
		m.Segments[0].Aliases = []string{worker.ID}
		a.restoreSessionContinuations([]sessionContinuation{m}, nil, nil, nil)
		if a.byID[worker.ID] != worker || worker.orchestrationID != "workflow-1" || worker.draft.GetUntracked() != "worker draft" {
			t.Fatal("logical restoration retired or changed a host-managed worker")
		}
		logical := a.byID[m.SessionID]
		if logical == nil || logical.continuationError == nil {
			t.Fatal("logical session did not report the active source conflict")
		}
	})
}
