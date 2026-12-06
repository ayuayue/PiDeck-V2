//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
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

func TestSessionContinuationKeepsOccupiedAliasReferences(t *testing.T) {
	for _, tc := range []struct {
		name      string
		worker    bool
		onArchive bool
	}{
		{name: "catalog-other-workspace"},
		{name: "archive-other-workspace", onArchive: true},
		{name: "archive-managed-worker", worker: true, onArchive: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, otherProject := t.TempDir(), t.TempDir()
			a, screen := railFixture(t, project, otherProject)
			t.Cleanup(configWrites.Wait)
			screen.WaitUntil(5*time.Second, func() bool { return !a.startupLoading.GetUntracked() })
			onNativeUI(t, screen, a, func() {
				const alias = "occupied-archive-id"
				m := continuationFixture("logical")
				m.Workspace = project
				m.Segments[0].Aliases = []string{alias}
				m.Segments[0].Binding = continuationNativeBinding{Driver: codexNativeID, Preset: codexNativeID,
					Cwd: project, Profile: "codex-home", NativeSessionID: "native-c1"}
				if tc.onArchive {
					a.restoreSessionContinuations([]sessionContinuation{m}, nil, nil, nil)
				}
				ws := a.workspaceOf(otherProject)
				if tc.worker {
					ws = a.workspaceOf(project)
				}
				other := a.blankSession(alias, ws, "Independent conversation")
				if tc.worker {
					other.orchestrationID = "workflow-1"
				}
				other.draft.Set("Keep this draft")
				ws.Sessions.Update(func(ss []*session) []*session { return append(ss, other) })
				a.tabs.Set([]string{alias})
				a.tabPins.Set([]string{alias})
				a.pinned.Set([]string{alias})
				a.pendingTabs, a.pendingActive = []string{alias}, alias
				a.cfg.LastSession, a.cfg.Tabs = alias, []string{alias}
				a.cfg.Archived = []string{alias}
				var restored *session
				var redirected string
				if tc.onArchive {
					restored = a.restoreACPArchive(acpArchive{ID: alias, Cwd: project, Preset: codexNativeID, ACPSessionID: "native-c1"})
				} else {
					redirected = a.restoreSessionContinuations([]sessionContinuation{m}, nil, nil, nil)[alias]
				}
				if got := a.tabs.GetUntracked(); !slices.Equal(got, []string{alias}) {
					t.Fatalf("occupied alias tab was redirected: %v", got)
				}
				for _, refs := range [][]string{a.tabPins.GetUntracked(), a.pinned.GetUntracked(), a.pendingTabs, a.cfg.Tabs, a.cfg.Archived} {
					if !slices.Equal(refs, []string{alias}) {
						t.Fatalf("occupied alias references changed: %v", refs)
					}
				}
				if restored != nil || redirected != "" || a.pendingActive != alias || a.cfg.LastSession != alias {
					t.Fatal("a second owner was published for the occupied alias")
				}
				logical := a.byID[m.SessionID]
				if a.byID[alias] != other || !slices.Contains(ws.Sessions.GetUntracked(), other) || other.draft.GetUntracked() != "Keep this draft" ||
					logical == nil || !logical.nativeHistoryOnly() || logical.draft.GetUntracked() != "" {
					t.Fatal("ordinary restoration changed the existing session or made the logical history unavailable")
				}
			})
		})
	}
}

func TestSessionContinuationStartupKeepsConflictingPiAlias(t *testing.T) {
	for _, tc := range []struct {
		name           string
		otherWorkspace bool
		registered     bool
	}{
		{name: "different-file"},
		{name: "different-workspace", otherWorkspace: true},
		{name: "registered-different-file", registered: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, project, other, sourceFile := startupSessionHome(t)
			cwd := project
			if tc.otherWorkspace {
				cwd = other
			}
			st, err := newStore(home)
			if err != nil {
				t.Fatal(err)
			}
			m := continuationFixture("logical")
			m.Workspace = project
			m.Segments[0].Binding.Cwd = project
			m.Segments[0].Binding.NativePath = sourceFile
			m.Segments[0].Binding.NativeSessionID = "stored"
			if _, err := st.saveSessionContinuation(m); err != nil {
				t.Fatal(err)
			}
			const name = "independent.jsonl"
			writeSession(t, st.sessions, name, searchSession("stored", cwd, "Independent pi", "Independent history"))
			st.edit(func(c *config) {
				c.TabPins = []string{"stored"}
				c.Pinned = []string{"stored"}
			})
			configWrites.Wait()
			var a *app
			var registered *session
			screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a = newApp(cx)
				if tc.registered {
					ws := a.workspaceOf(cwd)
					registered = a.makeSession(sessionMeta{ID: "stored", Cwd: cwd, File: filepath.Join(st.sessions, name), Title: "Independent pi"}, ws.Target)
					registered.draft.Set("Edited while loading")
					ws.Sessions.Set([]*session{registered})
				}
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
				independent, logical := a.byID["stored"], a.byID[m.SessionID]
				if independent == nil || independent.File != filepath.Join(st.sessions, name) || independent.nativeHistoryOnly() || independent.hasAgent() {
					t.Fatal("ordinary pi session from the conflicting file was not restored separately")
				}
				if logical == nil || !logical.nativeHistoryOnly() || logical.hasAgent() || logical.draft.GetUntracked() != "" {
					t.Fatal("logical history was lost or took the independent pi draft")
				}
				if got := a.tabs.GetUntracked(); !slices.Equal(got, []string{"stored", "draft-only"}) || a.active() != independent {
					t.Fatalf("conflicting pi alias lost its saved tabs or selection: %v", got)
				}
				for _, refs := range [][]string{a.tabPins.GetUntracked(), a.pinned.GetUntracked()} {
					if !slices.Equal(refs, []string{"stored"}) {
						t.Fatalf("conflicting pi alias lost its pinned references: %v", refs)
					}
				}
				if registered != nil {
					if independent != registered || independent.draft.GetUntracked() != "Edited while loading" {
						t.Fatal("startup retired or changed the already opened pi session")
					}
				} else if !tc.otherWorkspace && independent.draft.GetUntracked() != "Unsent stored" {
					t.Fatal("independent pi draft did not restore")
				}
			})
		})
	}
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
