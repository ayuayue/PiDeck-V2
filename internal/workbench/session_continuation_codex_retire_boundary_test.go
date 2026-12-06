//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestSessionContinuationCodexRetirementWaitsForTerminalPersistence(t *testing.T) {
	st, ready, run, _ := continuationCodexRetirementFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	type outcome struct {
		c      continuationSwitch
		result codexPromptResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		c, result, err := run.send(ctx, ready.token(), settledContinuationSource(ready.Handoff.Generation))
		done <- outcome{c, result, err}
	}()
	waitContinuationCodexAccepted(t, st, ready)
	m, err := st.readSessionContinuation(ready.Manifest.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	h, err := st.readSessionHandoff(m.SessionID, ready.Handoff.ID)
	if err != nil {
		t.Fatal(err)
	}
	accepted := continuationSwitch{Manifest: m, Handoff: h}
	_, _, release, err := st.lockContinuationSwitch(ctx, accepted.token())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	// A positive completion is already queued, but persistence cannot acquire
	// the metadata lock. Reaping the child must not certify sender drainage.
	if err := run.client.callContext(ctx, "test/finish", nil, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	if err := run.retire(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unfinished terminal persistence = %v", err)
	}
	// Process-tree cleanup can outlast the short retirement deadline. Keep
	// persistence blocked while waiting for actual exit, not a timing guess.
	select {
	case <-run.client.exited:
	case <-ctx.Done():
		t.Fatal("fixture child was not reaped", ctx.Err())
	}
	if err := run.senderStopped(ctx); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("process exit certified unfinished metadata: %v", err)
	}
	if _, _, err := run.send(ctx, accepted.token(), settledContinuationSource(h.Generation)); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("retirement timeout reopened admission: %v", err)
	}
	release()
	release = nil
	select {
	case got := <-done:
		if got.err != nil || !got.result.Terminal || got.c.Handoff.Phase != continuationCompleted || got.c.Manifest.PendingHandoffID != "" {
			t.Fatalf("accepted terminal work did not drain: phase=%s, terminal=%v, err=%v", got.c.Handoff.Phase, got.result.Terminal, got.err)
		}
	case <-ctx.Done():
		t.Fatal("terminal persistence did not drain")
	}
	for range 2 {
		if err := run.retire(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionContinuationCodexRetirementRevokesPreparingAndQueuedWrites(t *testing.T) {
	for _, mode := range []string{"preparing", "queued"} {
		t.Run(mode, func(t *testing.T) {
			client, input, _ := acpPipeClient(t)
			client.writeGate = make(chan struct{}, 1)
			if mode == "queued" {
				client.writeGate <- struct{}{}
			}
			frame := continuationACPDelayedFrame{started: make(chan struct{}), release: make(chan struct{})}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- client.writeContext(ctx, frame) }()
			select {
			case <-frame.started:
			case <-ctx.Done():
				t.Fatal("write did not begin preparation")
			}
			// Revoke without closing stdin to exercise the actual write guard,
			// including the window before asynchronous process stop runs.
			client.continuationCodexRetired.Store(true)
			close(frame.release)
			if mode == "queued" {
				<-client.writeGate
			}
			select {
			case err := <-done:
				if !errors.Is(err, errContinuationSourceBusy) || input.calls.Load() != 0 {
					t.Fatalf("revoked prepared write = %v, writes=%d", err, input.calls.Load())
				}
			case <-ctx.Done():
				t.Fatal("revoked write stayed queued")
			}
			if err := client.writeContext(ctx, map[string]any{"id": 42, "result": map[string]string{"decision": "accept"}}); !errors.Is(err, errContinuationSourceBusy) || input.calls.Load() != 0 {
				t.Fatal("late approval reply bypassed revocation", err)
			}
		})
	}
}

func TestSessionContinuationCodexRetirementFinalWriteFencePreservesUnknown(t *testing.T) {
	st, c, run, packet := continuationCodexRetirementFixture(t)
	inspect := func(ctx context.Context) (continuationSourceState, error) {
		run.client.continuationCodexRetired.Store(true)
		return settledContinuationSource(c.Handoff.Generation)(ctx)
	}
	got, _, err := run.send(context.Background(), c.token(), inspect)
	if !errors.Is(err, errContinuationSourceBusy) || got.Handoff.Phase != continuationDeliveryUnknown {
		t.Fatalf("revocation after claim = %s, %v", got.Handoff.Phase, err)
	}
	if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("revoked write reached native target", err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationDeliveryUnknown || h.NativeTurnID != "" {
		t.Fatal("revoked claimed input lost unknown evidence", err)
	}
}
