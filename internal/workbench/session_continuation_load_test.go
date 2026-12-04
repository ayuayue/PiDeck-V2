//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func continuationStartupHome(t *testing.T) (home, project string, m sessionContinuation, row nativeAgentSession) {
	t.Helper()
	home, project, _, file := startupSessionHome(t)
	st, err := newStore(home)
	if err != nil {
		t.Fatal(err)
	}
	m = continuationFixture("logical")
	m.Workspace = project
	m.Segments[0].Binding.Cwd = project
	m.Segments[0].Binding.NativePath = file
	m.Segments[0].Binding.NativeSessionID = "stored"
	row = nativeAgentSession{PresetID: "codex", SessionID: "native-c1", Cwd: project,
		path: filepath.Join(home, "codex-home", "session.jsonl"), resumable: true, launchID: codexNativeID}
	m.Segments = append(m.Segments, continuationSegment{ID: "s2", Aliases: []string{row.appID()},
		Binding: continuationNativeBinding{Driver: codexNativeID, Preset: codexNativeID, Profile: "codex-home",
			Cwd: project, NativeSessionID: row.SessionID, NativePath: row.path}})
	m.ActiveSegmentID = "s2"
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, segment := range m.Segments {
		// Identical provider-local IDs must still become distinct UI rows.
		item := continuationProjectionFixture("same-native-turn")
		item.Prompt, item.Final = "request-"+segment.ID, "reply-"+segment.ID
		if _, err := st.appendContinuationTurn(m.SessionID, segment.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	st.edit(func(c *config) {
		c.Tabs = []string{"stored", row.appID(), "draft-only"}
		c.LastSession = "stored"
		c.TabPins = []string{row.appID()}
		c.Pinned = []string{"stored"}
	})
	configWrites.Wait()
	return
}

func TestSessionContinuationStartupRestoresOneOrdinarySession(t *testing.T) {
	for _, scanFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "startup-first", true: "native-scan-first"}[scanFirst], func(t *testing.T) {
			_, project, m, row := continuationStartupHome(t)
			var a *app
			screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a = newApp(cx)
				if scanFirst {
					ws := a.workspaceOf(project)
					a.publishProjectAgentHistory(ws, []nativeAgentSession{row}, nil, true)
					alias := a.byID[row.appID()]
					alias.draft.Set("native draft")
					a.activeID.Set(alias.ID)
					a.tabs.Set([]string{alias.ID})
				}
				return core.Text{ContentFunc: func() string {
					if a.startupLoading.Get() {
						return "pending"
					}
					s := a.byID[m.SessionID]
					if s != nil && s.loaded.Get() {
						return "ready"
					}
					return "loading history"
				}}
			}, nsgotest.Size(640, 360))
			t.Cleanup(sessionDraftWrites.Wait)
			t.Cleanup(configWrites.Wait)
			t.Cleanup(a.closeDiag)
			t.Cleanup(closeAllPi)
			// In scan-first mode the user's active alias must become the same
			// logical object without letting startup select a different tab.
			screen.WaitFor("text:ready", 5*time.Second)
			onNativeUI(t, screen, a, func() {
				s := a.byID[m.SessionID]
				if s == nil || s.continuation == nil || s.File != "" || a.active() != s || s.hasAgent() {
					t.Fatalf("logical session did not restore without starting a CLI: %+v", s)
				}
				if a.byID["stored"] != nil || a.byID[row.appID()] != nil {
					t.Fatal("native segments were registered as separate sessions")
				}
				for id, registered := range a.byID {
					if registered.ID != id {
						t.Fatalf("byID alias %q points at %q", id, registered.ID)
					}
				}
				if slices.Contains(a.tabs.GetUntracked(), "stored") || slices.Contains(a.tabs.GetUntracked(), row.appID()) {
					t.Fatal("saved tabs were not redirected")
				}
				if !slices.Contains(a.tabPins.GetUntracked(), s.ID) || !slices.Contains(a.pinned.GetUntracked(), s.ID) {
					t.Fatal("pinned references were lost")
				}
				wantDraft := "Unsent stored"
				if scanFirst {
					wantDraft = "native draft"
				}
				if s.draft.GetUntracked() != wantDraft || s.title.GetUntracked() != "Custom title" {
					t.Fatalf("draft/title = %q/%q, want %q/Custom title", s.draft.GetUntracked(), s.title.GetUntracked(), wantDraft)
				}
				history := s.turns.GetUntracked()
				if len(history) != 2 || history[0].Final != "reply-s1" || history[1].Final != "reply-s2" || history[0].ID == history[1].ID {
					t.Fatalf("combined history = %+v", history)
				}
				if history[1].continuationSource == nil || history[1].continuationSource.SegmentID != "s2" {
					t.Fatal("the native source identity was lost")
				}
				if a.submitTurn(s, "must not send", nil, false) != "" {
					t.Fatal("legacy sender accepted a continuation prompt")
				}
				a.ensureEngine(s, nil)
				a.ensureACPSession(s)
				if s.hasAgent() || s.starting {
					t.Fatal("legacy startup was not blocked")
				}
				arch := acpArchive{ID: row.appID(), Preset: codexNativeID, ACPSessionID: row.SessionID, Cwd: project,
					Turns: []turn{continuationProjectionFixture("obsolete")}, Permissions: map[string]string{"all": "allow"}}
				if got := a.restoreACPArchive(arch); got != s || len(s.turns.GetUntracked()) != 2 {
					t.Fatal("old ACP archive replaced the logical timeline")
				}
				a.mergeACPArchive(s, arch)
				a.publishNativeHistory(s, arch.Turns)
				a.loadNativeTranscript(s, row)
				if len(s.turns.GetUntracked()) != 2 || s.historyLoading || len(s.acpPerm) != 0 {
					t.Fatal("single-provider recovery changed the logical timeline or permissions")
				}
				a.setProjectPiSessions(a.workspaceOf(project), []sessionMeta{{ID: "stored", Cwd: project,
					File: m.Segments[0].Binding.NativePath, Title: "old native title"}})
				if a.byID["stored"] != nil || len(a.workspaceOf(project).Pi.GetUntracked()) != 0 || s.title.GetUntracked() != "Custom title" {
					t.Fatal("pi refresh recreated a segment or overwrote the logical title")
				}
				a.publishProjectAgentHistory(a.workspaceOf(project), []nativeAgentSession{row}, nil, true)
				if a.byID[row.appID()] != nil || s.nativeRef != nil || len(s.turns.GetUntracked()) != 2 {
					t.Fatal("native refresh recreated or overwrote a segment")
				}
			})
		})
	}
}

func TestSessionContinuationBadManifestCannotFallBackToPi(t *testing.T) {
	home, _, _, _ := startupSessionHome(t)
	path := filepath.Join(home, "session-continuations", "stored")
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "manifest.json"), []byte(`{"version":999}`), 0o600); err != nil {
		t.Fatal(err)
	}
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
		s := a.byID["stored"]
		if s == nil || s.continuationError == nil || !s.nativeHistoryOnly() || s.notice.GetUntracked() == "" {
			t.Fatal("future manifest silently became a normal writable pi session")
		}
		a.openSessionHistory(s)
		a.ensureEngine(s, nil)
		if s.hasAgent() || s.historyLoading || len(s.turns.GetUntracked()) != 0 || a.submitTurn(s, "must not send", nil, false) != "" {
			t.Fatal("bad manifest fell back to old history or execution")
		}
		if a.byID["draft-only"] == nil {
			t.Fatal("bad manifest hid unrelated draft-only history")
		}
	})
}

func TestSessionContinuationHistoryKeepsReadablePrefix(t *testing.T) {
	st := &store{dir: t.TempDir()}
	m := continuationFixture("logical")
	first := continuationProjectionFixture("t1")
	if _, err := st.appendContinuationTurn(m.SessionID, "s1", first); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(projectionFile(st, m.SessionID, "s1"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.WriteString("{\"version\":1")
	if err := errors.Join(writeErr, file.Close()); err != nil {
		t.Fatal(err)
	}
	history, err := st.readContinuationHistory(context.Background(), m)
	if err == nil || len(history) != 1 || history[0].Final != first.Final {
		t.Fatalf("readable prefix = %d, %v", len(history), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := st.readContinuationHistory(ctx, m); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v", err)
	}
	// An empty pending target may not have a projection yet, but a lost
	// content blob inside an existing projection is never an empty segment.
	missing := continuationFixture("missing")
	missing.Segments[0].FirstTurn, missing.Segments[0].LastTurn = "", ""
	if rows, err := st.readContinuationHistory(context.Background(), missing); err != nil || len(rows) != 0 {
		t.Fatalf("empty target = %d, %v", len(rows), err)
	}
	large := continuationProjectionFixture("large")
	large.Final = string(make([]byte, continuationInlineBytes+1))
	if _, err := st.appendContinuationTurn(missing.SessionID, "s1", large); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(projectionFile(st, missing.SessionID, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	var record continuationProjectionRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(st.dir, "session-continuations", missing.SessionID, "blobs", record.Hash+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.readContinuationHistory(context.Background(), missing); err == nil {
		t.Fatal("missing blob was mistaken for an empty pending segment")
	}
}
