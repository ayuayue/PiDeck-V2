//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

// Build only the session graph, with no discovery, prewarming or native process.
func continuationGraphFixture(t *testing.T) (*app, *session, *nsgotest.App) {
	t.Helper()
	var a *app
	var s *session
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = &app{cx: cx, lifetime: cx.Context(), st: &store{}, byID: map[string]*session{}}
		s = continuationGraphSession(cx, "logical")
		a.byID[s.ID] = s
		return core.Text{Content: "ready"}
	}, nsgotest.Size(320, 100))
	return a, s, screen
}

func continuationGraphSession(cx *core.Scope, id string) *session {
	return &session{ID: id, WS: "workspace", loaded: core.NewSignal(cx, true),
		runningSig: core.NewSignal(cx, false), turns: core.NewSignalFunc(cx, []turn{}, nil),
		draft: core.NewSignal(cx, "preserve draft"), images: core.NewSignalFunc(cx, []remotewire.Image{{Name: "current", Data: []byte{0, 1, 2}}}, nil),
		steering: core.NewSignalFunc(cx, []queuedMessage{}, nil), sending: core.NewSignalFunc(cx, []queuedMessage{}, nil),
		queueBusy: core.NewSignal(cx, false), ask: core.NewSignal[*extensionAsk](cx, nil), askPending: core.NewSignal(cx, 0),
		retrying: core.NewSignal(cx, false), dropPending: core.NewSignal(cx, 0),
		agentMode: core.NewSignal(cx, modeNormal), goalPaused: core.NewSignal(cx, false),
		acpOptionBusy: core.NewSignal(cx, false), uiSeq: core.NewSignal(cx, 0),
		status: core.NewSignal(cx, statusIdle), model: core.NewSignal(cx, modelInfo{}),
		backendOpen: core.NewSignal(cx, false)}
}

func TestSessionContinuationGraphSourceRejectsBusyState(t *testing.T) {
	a, s, screen := continuationGraphFixture(t)
	onNativeUI(t, screen, a, func() {
		cases := []struct {
			name string
			set  func() func()
		}{
			{"unloaded", func() func() { s.loaded.Set(false); return func() { s.loaded.Set(true) } }},
			{"history", func() func() { s.historyLoading = true; return func() { s.historyLoading = false } }},
			{"running", func() func() { s.runningSig.Set(true); return func() { s.runningSig.Set(false) } }},
			{"waiting-turn", func() func() { s.turns.Set([]turn{{Status: chat.Waiting}}); return func() { s.turns.Set(nil) } }},
			{"prompt", func() func() { s.pendingPrompt = &pendingTurnPrompt{}; return func() { s.pendingPrompt = nil } }},
			{"startup", func() func() { s.starting = true; return func() { s.starting = false } }},
			{"queue-rpc", func() func() { s.queueOps = 1; return func() { s.queueOps = 0 } }},
			{"queue-edit", func() func() { s.queueEditing = true; return func() { s.queueEditing = false } }},
			{"followup", func() func() { s.sending.Set([]queuedMessage{{Text: "queued"}}); return func() { s.sending.Set(nil) } }},
			{"steer", func() func() { s.steering.Set([]queuedMessage{{Text: "steer"}}); return func() { s.steering.Set(nil) } }},
			{"ask", func() func() { s.askPending.Set(1); return func() { s.askPending.Set(0) } }},
			{"plan", func() func() { s.planWaiting = true; return func() { s.planWaiting = false } }},
			{"stop", func() func() { s.agentStopping = true; return func() { s.agentStopping = false } }},
			{"delete", func() func() { s.deleting = true; return func() { s.deleting = false } }},
			{"worker", func() func() { s.orchestrationID = "worker"; return func() { s.orchestrationID = "" } }},
			{"retry", func() func() { s.retrying.Set(true); return func() { s.retrying.Set(false) } }},
			{"model", func() func() { s.modelSelection.busy = true; return func() { s.modelSelection.busy = false } }},
			{"attachments", func() func() { s.dropPending.Set(1); return func() { s.dropPending.Set(0) } }},
			{"goal", func() func() {
				s.agentMode.Set(modeGoal)
				s.goalText = "objective"
				return func() { s.agentMode.Set(modeNormal); s.goalText = "" }
			}},
		}
		for _, tc := range cases {
			undo := tc.set()
			_, err := a.reserveContinuationSource(s, 7)
			undo()
			if !errors.Is(err, errContinuationSourceBusy) || s.continuationInputHeld() {
				t.Fatalf("%s acquired busy graph source: %v", tc.name, err)
			}
		}
		state, err := a.continuationSourceState(s, 7)
		if err != nil || state.BackgroundKnown || !errors.Is(state.check(7), errContinuationSourceBusy) {
			t.Fatalf("empty graph was treated as native background evidence: %+v, %v", state, err)
		}
	})
}

func TestSessionContinuationGraphReservationKeepsDraftAndQueues(t *testing.T) {
	a, s, screen := continuationGraphFixture(t)
	onNativeUI(t, screen, a, func() {
		r, err := a.reserveContinuationSource(s, 7)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.reserveContinuationSource(s, 8); !errors.Is(err, errContinuationSourceBusy) {
			t.Fatal("second owner acquired source")
		}
		if !a.composerBlocked(s) {
			t.Fatal("composer did not observe ownership")
		}
		// Actual actions return before consuming drafts, creating turns or processes.
		a.sendDraft(s, "")
		a.runShellDraft(s, "not executed")
		if a.submitTurn(s, "must not send", nil, false) != "" {
			t.Fatal("direct submit bypassed ownership")
		}
		a.steer(s, "must not steer", nil)
		a.enqueueSteer(s, queuedMessage{Text: "must not enqueue"})
		a.editSteering(s, "", queueDelete, nil)
		a.queueFollowUp(s, "must not queue", nil)
		started := false
		a.ensureEngine(s, func() { started = true })
		if a.chooseSessionAgent(s, &acpPreset{ID: "other"}) != nil {
			t.Fatal("agent handoff bypassed ownership")
		}
		a.setBackend(s, "acp", "other")
		a.retry(s, turn{Prompt: "must not retry"})
		a.resendTurn(s, turn{Prompt: "must not resend"})
		s.sending.Set([]queuedMessage{{ID: "q", Text: "queued"}})
		a.flushFollowUps(s)
		a.editQueue(s, "q", deliveryFollowUp, queueRecall, nil)
		if s.draft.GetUntracked() != "preserve draft" || len(s.images.GetUntracked()) != 1 ||
			string(s.images.GetUntracked()[0].Data) != "\x00\x01\x02" || len(s.turns.GetUntracked()) != 0 ||
			len(s.steering.GetUntracked()) != 0 || len(s.sending.GetUntracked()) != 1 || started || s.backend != "" {
			t.Fatal("blocked actions consumed input or changed the runtime")
		}
		s.sending.Set(nil)
		a.releaseContinuationSource(r)
		fresh, err := a.reserveContinuationSource(s, 8)
		if err != nil {
			t.Fatal(err)
		}
		a.releaseContinuationSource(r)
		if s.continuationSource != fresh {
			t.Fatal("stale release removed newer owner")
		}
		a.releaseContinuationSource(fresh)
		if a.composerBlocked(s) {
			t.Fatal("released composer remained blocked")
		}
	})
}

func TestSessionContinuationGraphInspectRechecksNativeAndGeneration(t *testing.T) {
	a, s, screen := continuationGraphFixture(t)
	var r *continuationSourceReservation
	onNativeUI(t, screen, a, func() {
		var err error
		r, err = a.reserveContinuationSource(s, 7)
		if err != nil {
			t.Fatal(err)
		}
	})
	inspect := func(native func(context.Context) (continuationSourceState, error)) error {
		t.Helper()
		done := make(chan error, 1)
		go func() { _, err := r.inspect(context.Background(), native); done <- err }()
		var err error
		screen.WaitUntil(3*time.Second, func() bool {
			select {
			case err = <-done:
				return true
			default:
				return false
			}
		})
		return err
	}
	settled := func(context.Context) (continuationSourceState, error) {
		return continuationSourceState{Generation: 7, Loaded: true, BackgroundKnown: true}, nil
	}
	if err := inspect(nil); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("missing native evidence accepted: %v", err)
	}
	if err := inspect(func(context.Context) (continuationSourceState, error) {
		return continuationSourceState{Generation: 7, Loaded: true}, nil
	}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("unknown native background accepted: %v", err)
	}
	if err := inspect(settled); err != nil {
		t.Fatal(err)
	}
	if err := inspect(func(context.Context) (continuationSourceState, error) {
		return continuationSourceState{Generation: 8, Loaded: true, BackgroundKnown: true}, nil
	}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("stale native generation accepted: %v", err)
	}
	if err := inspect(func(ctx context.Context) (continuationSourceState, error) {
		a.cx.Post(func() { s.sending.Set([]queuedMessage{{Text: "late queue"}}) })
		return settled(ctx)
	}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("queue arrived during native inspection: %v", err)
	}
	onNativeUI(t, screen, a, func() { s.sending.Set(nil) })
	if err := inspect(func(ctx context.Context) (continuationSourceState, error) {
		a.cx.Post(func() { s.piGeneration.Add(1) })
		return settled(ctx)
	}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("runtime change during inspection accepted: %v", err)
	}
	onNativeUI(t, screen, a, func() { a.releaseContinuationSource(r) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.inspect(ctx, settled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled inspection: %v", err)
	}
}
