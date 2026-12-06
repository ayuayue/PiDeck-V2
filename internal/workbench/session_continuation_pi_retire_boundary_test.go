//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionContinuationPiRecoveryRequiresRetirementEvidence(t *testing.T) {
	for _, mode := range []string{"missing", "live"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			var proof func(context.Context) error
			if mode == "live" {
				proof = func(context.Context) error { return errContinuationSourceBusy }
			}
			if _, err := st.reconcileContinuationPi(context.Background(), c.token(), lease, plan, proof); err == nil {
				t.Fatal("recovery accepted missing retirement evidence")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			m, manifestErr := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || manifestErr != nil || h.Revision != c.Handoff.Revision || m.Revision != c.Manifest.Revision {
				t.Fatal("unproven retirement changed durable state")
			}
		})
	}
}

func TestSessionContinuationPiRecoveryRechecksRetirementDuringStorage(t *testing.T) {
	for _, at := range []int{2, 3, 4} {
		t.Run(map[int]string{2: "receipt", 3: "pre-sync", 4: "post-sync"}[at], func(t *testing.T) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			binding := c.Manifest.Segments[1].Binding
			appendContinuationPiProjectionEntries(t, binding.NativePath, continuationPiProjectionMessage("final", "native-user-entry", "assistant", "stop", map[string]any{"type": "text", "text": "complete reply"}))
			nativeBefore, _ := os.ReadFile(binding.NativePath)
			checks := 0
			proof := func(ctx context.Context) error {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("proof has no deadline")
				}
				checks++
				if checks == at {
					return errContinuationSourceBusy
				}
				return ctx.Err()
			}
			got, err := st.reconcileContinuationPi(context.Background(), c.token(), lease, plan, proof)
			want := continuationAccepted
			if at == 2 {
				want = continuationDeliveryUnknown
			}
			if err == nil || got.Handoff.Phase != want || checks != at || got.Manifest.PendingHandoffID == "" {
				t.Fatalf("lost proof = %+v, %v (%d checks)", got.Handoff, err, checks)
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			journal, readErr := os.ReadFile(path)
			if at < 4 {
				if !errors.Is(readErr, os.ErrNotExist) {
					t.Fatal("early proof loss wrote journal", readErr)
				}
			} else {
				if readErr != nil || len(journal) == 0 {
					t.Fatal("post-sync failure lost journal", readErr)
				}
				m, err := st.readSessionContinuation(c.Manifest.SessionID)
				if err != nil || m.Segments[1].FirstTurn != "" {
					t.Fatal("proof loss published manifest references", err)
				}
				done, err := st.reconcileContinuationPi(context.Background(), got.token(), lease, plan, stoppedContinuationPiFixture)
				if err != nil || done.Handoff.Phase != continuationCompleted {
					t.Fatal("could not resume storage", err)
				}
				after, _ := os.ReadFile(path)
				if !bytes.Equal(journal, after) {
					t.Fatal("recovery duplicated or rewrote synced journal")
				}
			}
			nativeAfter, _ := os.ReadFile(binding.NativePath)
			if !bytes.Equal(nativeBefore, nativeAfter) {
				t.Fatal("offline check modified native history")
			}
		})
	}
}

func TestSessionContinuationPiCancelUnsentRequiresRetiredTarget(t *testing.T) {
	st, c, run, packet, commands := continuationPiSendFixture(t, "started")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	before, err := os.ReadFile(commands)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.cancelContinuationSwitch(ctx, c.token(), run.senderStopped); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("cancel with a live pi target = %v", err)
	}
	assertContinuationSwitchUnchanged(t, st, c)
	if err := run.retire(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := st.cancelContinuationSwitch(ctx, c.token(), run.senderStopped)
	if err != nil || got.Handoff.Phase != continuationFailed || got.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID ||
		got.Manifest.PendingHandoffID != "" || len(got.Manifest.Segments) != len(c.Manifest.Segments) || !sameContinuationHandoffPayload(got.Handoff, c.Handoff) {
		t.Fatalf("cancel with a retired pi target = %+v, %v", got, err)
	}
	assertContinuationSwitchUnchanged(t, st, got)
	if after, err := os.ReadFile(commands); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("cancel sent a native command: %q, %v", after, err)
	}
	if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancel delivered a prompt", err)
	}
}

func TestSessionContinuationPiRetirementRevokesActualWrite(t *testing.T) {
	_, c, run, packet, commands := continuationPiSendFixture(t, "started")
	inspect := func(ctx context.Context) (continuationSourceState, error) {
		// The claim callback runs before the private prompt's final write guard.
		run.input.revoked.Store(true)
		return settledContinuationSource(c.Handoff.Generation)(ctx)
	}
	got, err := run.send(context.Background(), c.token(), inspect)
	if err == nil || got.Handoff.Phase != continuationDeliveryUnknown {
		t.Fatalf("revoked write = %+v, %v", got.Handoff, err)
	}
	if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("revoked prompt reached child")
	}
	log, _ := os.ReadFile(commands)
	if bytes.Contains(log, []byte("prompt")) {
		t.Fatal("revoked prompt was written")
	}
	if _, err := run.input.inspect(context.Background()); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatal("revoked source accepted inspection", err)
	}
}
