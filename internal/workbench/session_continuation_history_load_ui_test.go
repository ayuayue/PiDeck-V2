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
	"github.com/nsgo-dev/nsgo/ui"
)

func TestSessionContinuationHistoryLoadPublishesPendingValidation(t *testing.T) {
	for _, bad := range []bool{false, true} {
		name := "sending"
		if bad {
			name = "damaged-pending"
		}
		t.Run(name, func(t *testing.T) {
			st, c := continuationLoadSwitchFixture(t, "sending")
			if bad {
				path := filepath.Join(st.dir, "session-continuations", c.Manifest.SessionID, "handoffs", c.Handoff.ID+".json")
				if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := continuationLoadData(t, st, c.Manifest.SessionID)
			var a *app
			var s *session
			screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a = &app{cx: cx, lifetime: cx.Context(), st: &store{dir: st.dir}, byID: map[string]*session{}, toaster: ui.NewToaster(cx)}
				s = continuationGraphSession(cx, c.Manifest.SessionID)
				s.loaded.Set(false)
				s.readySig = core.NewSignal(cx, false)
				s.notice = core.NewSignal(cx, "")
				s.continuation = &c.Manifest
				a.byID[s.ID] = s
				return core.Text{ContentFunc: func() string {
					if !s.loaded.Get() {
						return "pending"
					}
					return "history-ready"
				}}
			}, nsgotest.Size(320, 100))
			onNativeUI(t, screen, a, func() { a.loadContinuationHistory(s) })
			screen.WaitFor("text:history-ready", continuationLoadTestTimeout)
			onNativeUI(t, screen, a, func() {
				rows := s.turns.GetUntracked()
				if s.historyLoading || len(rows) != 1 || rows[0].Prompt != "keep original files" ||
					rows[0].continuationSource == nil || rows[0].continuationSource.TurnID != "source-turn" {
					t.Fatal("ordinary async history did not publish its readable source prefix")
				}
				if bad {
					if s.continuationError == nil || !strings.Contains(s.notice.GetUntracked(), "read pending continuation switch:") {
						t.Fatal("ordinary history load ignored the damaged pending switch")
					}
				} else if s.continuationError != nil || s.notice.GetUntracked() != "" {
					t.Fatalf("valid sending state failed read-only loading: %v", s.continuationError)
				}
				if !s.nativeHistoryOnly() || s.hasAgent() || s.starting ||
					s.draft.GetUntracked() != "preserve draft" || len(s.images.GetUntracked()) != 1 {
					t.Fatal("history load opened execution or consumed the draft")
				}
				a.ensureEngine(s, nil)
				if s.hasAgent() || a.submitTurn(s, "must not send", nil, false) != "" {
					t.Fatal("loaded pending history became writable")
				}
			})
			if after := continuationLoadData(t, st, c.Manifest.SessionID); !reflect.DeepEqual(before, after) {
				t.Fatal("ordinary UI load recovered or modified pending session data")
			}
		})
	}
}
