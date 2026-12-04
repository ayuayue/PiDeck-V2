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
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestACPArchiveReusesProviderSession(t *testing.T) {
	for _, order := range []string{"archive-first", "native-first", "scan-first"} {
		t.Run(order, func(t *testing.T) {
			project := t.TempDir()
			a, screen := railFixture(t, project)
			t.Cleanup(acpArchiveWrites.Wait)
			t.Cleanup(configWrites.Wait)
			screen.WaitUntil(5*time.Second, func() bool { return !a.startupLoading.GetUntracked() })
			onNativeUI(t, screen, a, func() {
				ws := a.workspaceOf(project)
				row := nativeAgentSession{PresetID: "codebuddy", SessionID: "thread", Cwd: project, resumable: true}
				detailed := acpArchive{ID: "old-acp", Preset: row.PresetID, ACPSessionID: row.SessionID, Cwd: project,
					Updated: time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC),
					Title:   "Detailed conversation", Permissions: map[string]string{"read": "allow_always"},
					Turns: []turn{{ID: "old-turn", Prompt: "question", Final: "answer", Status: chat.Completed,
						Steps: []turnStep{{ID: "analysis", Thinking: "reasoning"}, {ID: "reply", Text: "answer"}}}}}
				preview := detailed
				preview.ID, preview.Permissions = row.appID(), nil
				preview.Updated = detailed.Updated.Add(-time.Hour)
				preview.Turns = []turn{{ID: "preview-turn", Prompt: "question", Final: "answer", Status: chat.Completed,
					Steps: []turnStep{{ID: "preview-reply", Text: "answer"}}}}
				var first *session
				switch order {
				case "archive-first":
					first = a.restoreACPArchive(detailed)
				case "native-first":
					first = a.restoreACPArchive(preview)
				case "scan-first":
					a.publishProjectAgentHistory(ws, []nativeAgentSession{row}, nil, true)
					first = a.byID[row.appID()]
				}
				alias := detailed.ID
				if first.ID == detailed.ID {
					alias = preview.ID
				}
				a.pendingTabs, a.pendingActive = []string{alias}, alias
				a.cfg.Tabs, a.cfg.LastSession = []string{alias}, alias
				a.cfg.Pinned, a.cfg.Archived = []string{alias}, []string{alias}
				a.pinned.Set([]string{alias})
				a.tabPins.Set([]string{alias})
				a.cfg.Titles[alias] = "Custom title"
				if got := a.restoreACPArchive(detailed); got != first {
					t.Error("detailed archive created a second provider session")
				}
				if got := a.restoreACPArchive(preview); got != first {
					t.Error("native archive created a second provider session")
				}
				// Avoid starting an agent while exercising saved-tab restoration.
				first.agentClosed = true
				a.publishProjectAgentHistory(ws, []nativeAgentSession{row}, nil, true)
				count := 0
				for _, s := range ws.Sessions.GetUntracked() {
					if s.backend == "acp" && s.acpPreset == row.PresetID && s.acpSID == row.SessionID {
						count++
					}
				}
				if count != 1 || !slices.Contains(a.all, first) {
					t.Errorf("provider conversation has %d list entries, want 1", count)
				}
				turns := first.turns.GetUntracked()
				if len(turns) != 1 || len(turns[0].Steps) != 2 || turns[0].Steps[0].Thinking != "reasoning" {
					t.Error("deduplication lost the detailed archive")
				}
				if first.acpPerm["read"] != "allow_always" {
					t.Error("deduplication lost remembered permissions")
				}
				if !slices.Equal(a.tabs.GetUntracked(), []string{first.ID}) || a.activeID.GetUntracked() != first.ID ||
					!slices.Contains(a.pinned.GetUntracked(), first.ID) || !slices.Contains(a.tabPins.GetUntracked(), first.ID) ||
					!slices.Contains(a.cfg.Archived, first.ID) || a.cfg.Titles[first.ID] != "Custom title" {
					t.Error("duplicate ID references were not retained on the surviving session")
				}
			})
		})
	}
}

func TestACPArchiveStartupRetainsSavedReferences(t *testing.T) {
	for _, scanFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "archives-first", true: "scan-first"}[scanFirst], func(t *testing.T) {
			home, project, _, _ := startupSessionHome(t)
			st, err := newStore(home)
			if err != nil {
				t.Fatal(err)
			}
			row := nativeAgentSession{PresetID: "codebuddy", SessionID: "thread", Cwd: project, resumable: true}
			originalID, nativeID := "old-acp", row.appID()
			cfg := st.config()
			cfg.Tabs, cfg.LastSession = []string{"stored", originalID, nativeID}, originalID
			cfg.TabPins, cfg.Pinned, cfg.Archived = []string{originalID}, []string{originalID}, []string{originalID}
			cfg.Titles[originalID] = "Custom ACP title"
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			writeNativeSessionFixture(t, filepath.Join(home, "config.json"), string(raw))
			for _, id := range []string{originalID, nativeID} {
				arch := acpArchive{ID: id, Preset: row.PresetID, ACPSessionID: row.SessionID, Cwd: project,
					Title: "Saved conversation", Turns: []turn{{Prompt: "question", Final: "answer", Status: chat.Completed}}}
				raw, err := json.Marshal(arch)
				if err != nil {
					t.Fatal(err)
				}
				writeNativeSessionFixture(t, filepath.Join(home, "acp-sessions", archiveName(id)), string(raw))
			}
			if err := st.saveSessionDraft(storedSessionDraft{ID: originalID, Root: project, Preset: row.PresetID, Text: "Unsent ACP prompt"}, 1); err != nil {
				t.Fatal(err)
			}
			var a *app
			screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a = newApp(cx)
				if scanFirst {
					a.publishProjectAgentHistory(a.workspaceOf(project), []nativeAgentSession{row}, nil, true)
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
			t.Cleanup(acpArchiveWrites.Wait)
			t.Cleanup(a.closeDiag)
			t.Cleanup(closeAllPi)
			screen.WaitFor("text:ready", 5*time.Second)
			onNativeUI(t, screen, a, func() {
				active := a.active()
				if active == nil || active.acpSID != row.SessionID || active.draft.GetUntracked() != "Unsent ACP prompt" ||
					active.title.GetUntracked() != "Custom ACP title" {
					t.Error("startup lost the active provider conversation, its draft or title")
					return
				}
				if !slices.Equal(a.tabs.GetUntracked(), []string{"stored", active.ID}) ||
					!slices.Equal(a.tabPins.GetUntracked(), []string{active.ID}) ||
					!slices.Contains(a.pinned.GetUntracked(), active.ID) || !slices.Contains(a.cfg.Archived, active.ID) {
					t.Error("startup lost tab order, duplicated a tab or lost pinned/archived state")
				}
				for _, s := range a.workspaceOf(project).Sessions.GetUntracked() {
					if s.ID == originalID && s != active {
						t.Error("the duplicate archive's draft recreated a second session")
					}
				}
				stored := a.st.config()
				if stored.Titles[active.ID] != "Custom ACP title" || !slices.Contains(stored.Archived, active.ID) {
					t.Error("redirected preferences were not retained in the store")
				}
			})
			for _, id := range []string{originalID, nativeID} {
				if _, err := os.Stat(filepath.Join(home, "acp-sessions", archiveName(id))); err != nil {
					t.Error("deduplication removed an original archive")
				}
			}
		})
	}
}

func TestMergeACPArchiveTurnsKeepsDetailsAndNewerTail(t *testing.T) {
	detailed := []turn{{ID: "detailed", Prompt: "question", Final: "answer", Steps: []turnStep{{Thinking: "reasoning"}, {Text: "answer"}}}}
	preview := []turn{{ID: "preview", Prompt: "question", Final: "answer", Steps: []turnStep{{Text: "answer"}}},
		{ID: "new", Prompt: "next question", Final: "next answer"}}
	for _, order := range [][2][]turn{{detailed, preview}, {preview, detailed}} {
		merged := mergeACPArchiveTurns(order[0], order[1])
		if len(merged) != 2 || merged[0].ID != "detailed" || merged[1].ID != "new" {
			t.Error("compatible projections lost detail or newer turns")
		}
	}
	conflicting := []turn{{ID: "different", Prompt: "question", Final: "different answer"}}
	if got := mergeACPArchiveTurns(detailed, conflicting); len(got) != 1 || got[0].ID != "detailed" {
		t.Error("conflicting projections overwrote the registered history")
	}
}

func TestACPArchivePermissionSnapshots(t *testing.T) {
	project := t.TempDir()
	a, screen := railFixture(t, project)
	t.Cleanup(configWrites.Wait)
	screen.WaitUntil(5*time.Second, func() bool { return !a.startupLoading.GetUntracked() })
	onNativeUI(t, screen, a, func() {
		at := time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)
		for _, cleared := range []bool{false, true} {
			for _, reverse := range []bool{false, true} {
				id := newSessionID()
				old := acpArchive{ID: id, Preset: "codebuddy", ACPSessionID: id, Cwd: project,
					Updated: at, Permissions: map[string]string{"read": "allow_always"}}
				latest := old
				latest.ID, latest.Updated = id+"-new", at.Add(time.Hour)
				latest.Permissions = map[string]string{"read": "reject_always"}
				if cleared {
					latest.Permissions = nil
				}
				archives := []acpArchive{old, latest}
				if reverse {
					slices.Reverse(archives)
				}
				s := a.restoreACPArchive(archives[0])
				a.restoreACPArchive(archives[1])
				if got := s.acpPerm["read"]; got != latest.Permissions["read"] {
					t.Errorf("permissions depended on read order: cleared=%t reverse=%t got=%q", cleared, reverse, got)
				}
			}
		}
		id := newSessionID()
		tied := acpArchive{ID: id, Preset: "codebuddy", ACPSessionID: id, Cwd: project,
			Permissions: map[string]string{"read": "allow_always"}}
		s := a.restoreACPArchive(tied)
		tied.ID, tied.Permissions = id+"-other", map[string]string{"read": "reject_always"}
		a.restoreACPArchive(tied)
		if s.acpPerm["read"] != "" {
			t.Error("conflicting undated snapshots retained an automatic permission")
		}
	})
}

func TestACPArchiveSameIDHydratesDiscoveredSession(t *testing.T) {
	project := t.TempDir()
	a, screen := railFixture(t, project)
	t.Cleanup(configWrites.Wait)
	t.Cleanup(acpArchiveWrites.Wait)
	screen.WaitUntil(5*time.Second, func() bool { return !a.startupLoading.GetUntracked() })
	onNativeUI(t, screen, a, func() {
		ws := a.workspaceOf(project)
		row := nativeAgentSession{PresetID: "codebuddy", SessionID: "thread", Cwd: project, resumable: true}
		a.publishProjectAgentHistory(ws, []nativeAgentSession{row}, nil, true)
		s := a.byID[row.appID()]
		s.historyLoading, s.historyGeneration = true, 1
		arch := acpArchive{ID: row.appID(), Preset: row.PresetID, ACPSessionID: row.SessionID, Cwd: project,
			Permissions: map[string]string{"read": "allow_always"},
			Turns:       []turn{{ID: "detail", Prompt: "question", Final: "answer", Steps: []turnStep{{Thinking: "reasoning"}, {Text: "answer"}}}}}
		if got := a.restoreACPArchive(arch); got != s || len(s.turns.GetUntracked()) != 1 || s.acpPerm["read"] != "allow_always" {
			t.Error("a discovered ID blocked its own archive restoration")
		}
		if !s.historyLoading || s.historyGeneration != 1 {
			t.Error("archive restoration discarded an in-flight newer preview")
		}
		s.historyLoading = false
		preview := []turn{{Prompt: "question", Final: "answer", Steps: []turnStep{{Text: "answer"}}},
			{ID: "latest", Prompt: "new question", Final: "new answer"}}
		a.publishNativeHistory(s, preview)
		turns := s.turns.GetUntracked()
		if len(turns) != 2 || turns[0].ID != "detail" || turns[1].ID != "latest" {
			t.Error("the preview lost archived details or its newer tail")
		}
		s.pendingPrompt = &pendingTurnPrompt{turnID: "pending"}
		s.turns.Set(append(slices.Clone(turns), turn{ID: "pending", Prompt: "waiting", Status: chat.Running}))
		a.publishNativeHistory(s, preview)
		if history := s.turns.GetUntracked(); len(history) != 3 || history[2].ID != "pending" {
			t.Error("merging a replay duplicated or lost the pending prompt")
		}
		s.pendingPrompt = nil
		s.draft.Set("Keep current draft")
		a.draftsAtStart["old-acp"] = storedSessionDraft{ID: "old-acp", Root: project, Preset: row.PresetID, Text: "Other draft"}
		arch.ID = "old-acp"
		a.restoreACPArchive(arch)
		a.restoreDraftSessions()
		if a.byID["old-acp"] != nil || s.draft.GetUntracked() != "Keep current draft" {
			t.Error("an alias draft recreated a duplicate or overwrote current input")
		}
	})
}

func TestACPArchiveBindingIsolationAndLiveProtection(t *testing.T) {
	project, other := t.TempDir(), t.TempDir()
	a, screen := railFixture(t, project, other)
	t.Cleanup(configWrites.Wait)
	screen.WaitUntil(5*time.Second, func() bool { return !a.startupLoading.GetUntracked() })
	onNativeUI(t, screen, a, func() {
		base := acpArchive{ID: "original", Preset: "codebuddy", ACPSessionID: "thread", Cwd: project,
			Turns: []turn{{ID: "live", Prompt: "live prompt", Status: chat.Running}}}
		original := a.restoreACPArchive(base)
		original.runningSig.Set(true)
		duplicate := base
		duplicate.ID, duplicate.Turns = "duplicate", []turn{{Prompt: "stale prompt"}}
		if got := a.restoreACPArchive(duplicate); got != original || original.turns.GetUntracked()[0].Prompt != "live prompt" {
			t.Error("restoring an archive duplicated or overwrote the running session")
		}
		for _, change := range []string{"preset", "project", "empty-binding"} {
			separate := base
			separate.ID = change
			switch change {
			case "preset":
				separate.Preset = "claude"
			case "project":
				separate.Cwd = other
			case "empty-binding":
				separate.ACPSessionID = ""
			}
			if got := a.restoreACPArchive(separate); got == nil || got == original || got.ID != separate.ID {
				t.Errorf("merged an unrelated %s archive", change)
			}
		}
	})
}
