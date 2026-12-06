//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSessionContinuationStartupShowsConfirmedBackend(t *testing.T) {
	for _, tc := range []struct{ phase, preset, nativeID, title string }{
		{"prepared", "codebuddy", "source-native", "Source title"},
		{"bound-prepared", "codebuddy", "source-native", "Source title"},
		{"target_ready", "codebuddy", "source-native", "Source title"},
		{"sending", "codebuddy", "source-native", "Source title"},
		{"delivery_unknown", "codebuddy", "source-native", "Source title"},
		{"accepted", codexNativeID, "target-native", "Target title"},
		{"completed", codexNativeID, "target-native", "Target title"},
		{"failed", "codebuddy", "source-native", "Source title"},
		{"damaged", "", "", "logical"},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			home, project, _, nativeFile := startupSessionHome(t)
			st, err := newStore(home)
			if err != nil {
				t.Fatal(err)
			}
			const sourceAlias = "source-archive"
			st.edit(func(c *config) {
				c.Tabs, c.LastSession = []string{sourceAlias}, sourceAlias
			})
			configWrites.Wait()
			if err := st.saveSessionDraft(storedSessionDraft{ID: sourceAlias, Root: project, Text: "Unsent source"}, 1); err != nil {
				t.Fatal(err)
			}
			m := continuationFixture("logical")
			m.Workspace = project
			m.Segments[0] = continuationSegment{ID: "s1", Title: "Source title", Aliases: []string{sourceAlias},
				Binding: continuationNativeBinding{Driver: "acp", Preset: "codebuddy", Cwd: project, Profile: "source-profile", NativeSessionID: "source-native"}}
			if _, err := st.appendContinuationTurn(m.SessionID, "s1", continuationProjectionFixture("source-turn")); err != nil {
				t.Fatal(err)
			}
			m, err = st.saveSessionContinuation(m)
			if err != nil {
				t.Fatal(err)
			}
			draft := handoffFixture(m.SessionID)
			draft.Target.Preset, draft.Target.Cwd = codexNativeID, project
			draft.History, draft.HistoryBytes, draft.Sources = "", 0, nil
			h, err := st.buildSessionHandoff(t.Context(), m.SessionID, m.Revision, draft, continuationContextBudget{})
			if err != nil {
				t.Fatal(err)
			}
			c, err := st.prepareContinuationSwitch(t.Context(), m.Revision, h)
			if err != nil {
				t.Fatal(err)
			}
			segment := continuationSegment{ID: h.TargetSegmentID, HandoffID: h.ID, Title: "Target title", Aliases: []string{"target-alias"},
				Binding: continuationNativeBinding{Driver: h.Target.Driver, Cwd: project, Preset: h.Target.Preset, Profile: h.Target.Profile, NativeSessionID: "target-native"}}
			if tc.phase == "damaged" {
				c = continuationLoadSwitchInPhase(t, st, c, segment, "target_ready")
				path := filepath.Join(st.dir, "session-continuations", m.SessionID, "handoffs", h.ID+".json")
				if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				c = continuationLoadSwitchInPhase(t, st, c, segment, tc.phase)
			}
			before := continuationLoadData(t, st, m.SessionID)
			nativeBefore, err := os.ReadFile(nativeFile)
			if err != nil {
				t.Fatal(err)
			}
			var a *app
			screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a = newApp(cx)
				return core.Text{ContentFunc: func() string {
					if !a.startupLoading.Get() && a.activeID.Get() == m.SessionID && a.byID[m.SessionID].loaded.Get() {
						return "ready"
					}
					return "loading history"
				}}
			}, nsgotest.Size(640, 360))
			t.Cleanup(sessionDraftWrites.Wait)
			t.Cleanup(configWrites.Wait)
			t.Cleanup(a.closeDiag)
			t.Cleanup(closeAllPi)
			screen.WaitFor("text:ready", continuationLoadTestTimeout)
			onNativeUI(t, screen, a, func() {
				s := a.active()
				if s.acpPreset != tc.preset || s.acpSID != tc.nativeID || s.title.GetUntracked() != tc.title || (s.backend == "acp") != (tc.preset != "") {
					t.Fatalf("startup presented %q/%q/%q (backend %q); want %q/%q/%q", s.acpPreset, s.acpSID, s.title.GetUntracked(), s.backend, tc.preset, tc.nativeID, tc.title)
				}
				if !reflect.DeepEqual(*s.continuation, c.Manifest) || a.byID[sourceAlias] != nil {
					t.Fatalf("startup changed manifest or source alias: manifest match=%t, alias present=%t", reflect.DeepEqual(*s.continuation, c.Manifest), a.byID[sourceAlias] != nil)
				}
				turns := s.turns.GetUntracked()
				if len(turns) != 1 || turns[0].continuationSource == nil || turns[0].continuationSource.SegmentID != "s1" {
					t.Fatalf("startup changed the visible source history: %+v", turns)
				}
				if s.draft.GetUntracked() != "Unsent source" || s.hasAgent() || !s.nativeHistoryOnly() {
					t.Fatalf("startup changed draft or ownership: draft=%q, agent present=%t, read-only=%t", s.draft.GetUntracked(), s.hasAgent(), s.nativeHistoryOnly())
				}
				if tc.phase == "damaged" && !strings.Contains(s.notice.GetUntracked(), "read pending continuation switch:") {
					t.Fatal("damaged pending handoff was not reported")
				}
			})
			if !reflect.DeepEqual(before, continuationLoadData(t, st, m.SessionID)) {
				t.Fatal("ordinary startup rewrote the continuation")
			}
			if after, err := os.ReadFile(nativeFile); err != nil || string(after) != string(nativeBefore) {
				t.Fatalf("ordinary startup changed the native file: %v", err)
			}
		})
	}
}
