//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSessionContinuationGraphClaimKeepsNativeEvidenceAndDurableGate(t *testing.T) {
	st, c, target := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, target)
	lease := mustContinuationWriter(t, st, c)
	a, s, screen := continuationGraphFixture(t)
	var r *continuationSourceReservation
	onNativeUI(t, screen, a, func() {
		a.st = st
		delete(a.byID, s.ID)
		s.ID = c.Manifest.SessionID
		a.byID[s.ID] = s
		var err error
		r, err = a.reserveContinuationSource(s, c.Handoff.Generation)
		if err != nil {
			t.Fatal(err)
		}
	})
	claim := func(native func(context.Context) (continuationSourceState, error)) error {
		t.Helper()
		done := make(chan error, 1)
		go func() {
			_, err := st.claimContinuationSend(context.Background(), c.token(), lease, func(ctx context.Context) (continuationSourceState, error) {
				return r.inspect(ctx, native)
			})
			done <- err
		}()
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
	if err := claim(nil); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("unknown background claimed sending: %v", err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationTargetReady || h.Revision != c.Handoff.Revision {
		t.Fatalf("refused source changed handoff: %+v, %v", h, err)
	}
	onNativeUI(t, screen, a, func() { s.askPending.Set(1) })
	called := false
	if err := claim(func(ctx context.Context) (continuationSourceState, error) {
		called = true
		return settledContinuationSource(c.Handoff.Generation)(ctx)
	}); !errors.Is(err, errContinuationSourceBusy) || called {
		t.Fatalf("busy graph invoked native inspection: %v, %t", err, called)
	}
	onNativeUI(t, screen, a, func() { s.askPending.Set(0) })
	// The fixture supplies native evidence; this does not query a real Agent.
	if err := claim(settledContinuationSource(c.Handoff.Generation)); err != nil {
		t.Fatal(err)
	}
	h, err = st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationSending {
		t.Fatalf("accepted inspection was not durable: %+v, %v", h, err)
	}
	onNativeUI(t, screen, a, func() { a.releaseContinuationSource(r) })
}
