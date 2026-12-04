//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"testing"
)

func TestSessionContinuationGraphReservationRejectsChangedIdentity(t *testing.T) {
	a, s, screen := continuationGraphFixture(t)
	onNativeUI(t, screen, a, func() {
		s.continuation = &sessionContinuation{Revision: 3}
		r, err := a.reserveContinuationSource(s, 7)
		if err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name   string
			change func() func()
		}{
			{"store", func() func() { old := a.st; a.st = &store{}; return func() { a.st = old } }},
			{"object", func() func() { delete(a.byID, s.ID); return func() { a.byID[s.ID] = s } }},
			{"pi-client", func() func() { s.engine = &piClient{}; return func() { s.engine = nil } }},
			{"acp-client", func() func() { s.acp = &acpClient{}; return func() { s.acp = nil } }},
			{"pi-generation", func() func() { s.piGeneration.Add(1); return func() { s.piGeneration.Add(^uint64(0)) } }},
			{"acp-generation", func() func() { s.acpGeneration++; return func() { s.acpGeneration-- } }},
			{"history-generation", func() func() { s.historyGeneration++; return func() { s.historyGeneration-- } }},
			{"backend", func() func() { s.backend = "acp"; return func() { s.backend = "" } }},
			{"native-id", func() func() { s.acpSID = "other"; return func() { s.acpSID = "" } }},
			{"scope", func() func() { s.WS = "other"; return func() { s.WS = "workspace" } }},
			{"manifest", func() func() {
				old := s.continuation
				s.continuation = &sessionContinuation{Revision: 3}
				return func() { s.continuation = old }
			}},
			{"revision", func() func() { s.continuation.Revision++; return func() { s.continuation.Revision-- } }},
		}
		for _, tc := range cases {
			undo := tc.change()
			_, err := r.graphState()
			undo()
			if !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("%s did not invalidate source: %v", tc.name, err)
			}
		}
		if _, err := r.graphState(); err != nil {
			t.Fatal(err)
		}
		a.releaseContinuationSource(r)
		if _, err := r.graphState(); !errors.Is(err, errContinuationSourceBusy) {
			t.Fatalf("released inspection: %v", err)
		}
	})
}

func TestSessionContinuationGraphSourceDoesNotOccupySibling(t *testing.T) {
	a, s, screen := continuationGraphFixture(t)
	onNativeUI(t, screen, a, func() {
		brother := continuationGraphSession(a.cx, "brother")
		a.byID[brother.ID] = brother
		r, err := a.reserveContinuationSource(s, 7)
		if err != nil {
			t.Fatal(err)
		}
		other, err := a.reserveContinuationSource(brother, 9)
		if err != nil {
			t.Fatal("source occupied independent sibling:", err)
		}
		brother.runningSig.Set(true)
		if _, err := r.graphState(); err != nil {
			t.Fatal("sibling activity invalidated source:", err)
		}
		a.releaseContinuationSource(r)
		if brother.continuationSource != other {
			t.Fatal("source release removed sibling ownership")
		}
		a.releaseContinuationSource(other)
	})
}

func TestSessionContinuationGraphGoalAndInvalidOwner(t *testing.T) {
	a, s, screen := continuationGraphFixture(t)
	onNativeUI(t, screen, a, func() {
		if _, err := a.reserveContinuationSource(nil, 7); !errors.Is(err, errContinuationSourceBusy) {
			t.Fatal(err)
		}
		if _, err := a.reserveContinuationSource(s, 0); !errors.Is(err, errContinuationSourceBusy) {
			t.Fatal(err)
		}
		s.agentMode.Set(modeGoal)
		s.goalText = "objective"
		s.goalPaused.Set(true)
		r, err := a.reserveContinuationSource(s, 7)
		if err != nil {
			t.Fatal(err)
		}
		a.resumeGoal(s)
		a.submitGoalTurn(s)
		if !s.goalPaused.GetUntracked() || len(s.turns.GetUntracked()) != 0 {
			t.Fatal("goal resumed during ownership")
		}
		foreign := &app{cx: a.cx}
		foreign.releaseContinuationSource(r)
		if s.continuationSource != r {
			t.Fatal("foreign app released owner")
		}
		a.releaseContinuationSource(r)
	})
}

func TestSessionContinuationGraphInspectStopsWithApp(t *testing.T) {
	a, s, screen := continuationGraphFixture(t)
	var r *continuationSourceReservation
	onNativeUI(t, screen, a, func() {
		var err error
		r, err = a.reserveContinuationSource(s, 7)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(a.lifetime)
		cancel()
		a.lifetime = ctx
	})
	called := false
	_, err := r.inspect(context.Background(), func(context.Context) (continuationSourceState, error) {
		called = true
		return continuationSourceState{}, nil
	})
	if !errors.Is(err, context.Canceled) || called {
		t.Fatalf("stopped app ran native inspection: %v, %t", err, called)
	}
	onNativeUI(t, screen, a, func() { a.releaseContinuationSource(r) })
}
