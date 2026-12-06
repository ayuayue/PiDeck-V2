//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationCodeBuddySendUnprovenReceiptStaysUnknown(t *testing.T) {
	for _, mode := range []string{"no-native", "no-user", "rewritten", "two-users", "wrong-session", "wrong-cwd", "missing-id", "duplicate-id", "partial-native", "malformed-native", "missing-image", "wrong-image", "wrong-mime", "missing-blob", "wrong-blob-path", "wrong-clipboard", "missing-clipboard", "unsafe-clipboard", "unknown-block", "disconnect", "hang", "unknown-stop", "permission"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet, commands := continuationCodeBuddySendFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			type outcome struct {
				c   continuationSwitch
				err error
			}
			done := make(chan outcome, 1)
			go func() {
				got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
				done <- outcome{got, err}
			}()
			if mode == "hang" {
				ticker := time.NewTicker(time.Millisecond)
				defer ticker.Stop()
			wait:
				for {
					if _, err := os.Stat(packet); err == nil {
						cancel()
						break wait
					}
					select {
					case <-ticker.C:
					case <-ctx.Done():
						t.Fatal("fixture never received the sending frame")
					}
				}
			}
			got := <-done
			if got.err == nil || got.c.Handoff.Phase != continuationDeliveryUnknown || got.c.Handoff.NativeTurnID != "" {
				t.Fatalf("unproven delivery = %+v, %v", got.c.Handoff, got.err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			run.client.mu.Lock()
			closed := run.client.closed
			run.client.mu.Unlock()
			if err != nil || h.Phase != continuationDeliveryUnknown || h.NativeTurnID != "" || !closed {
				t.Fatalf("unknown not durable/fenced: %+v, %v", h, err)
			}
			if _, err := run.send(context.Background(), got.c.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("unknown request was replayed")
			}
			for _, segment := range got.c.Manifest.Segments {
				owner, err := st.acquireContinuationWriter(context.Background(), "other-owner", []continuationNativeBinding{segment.Binding})
				if owner != nil {
					_ = owner.Close()
				}
				if !errors.Is(err, errContinuationLeaseBusy) {
					t.Fatalf("failed receipt released native writer: %v", err)
				}
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "session/prompt\n") != 1 {
				t.Fatalf("unexpected replay: %q, %v", log, err)
			}
		})
	}
}

func TestSessionContinuationCodeBuddySendAcknowledgementSaveFailureNeverReplays(t *testing.T) {
	st, c, run, _, commands := continuationCodeBuddySendFixture(t, "ack-save-failed")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
	if !errors.Is(err, errContinuationLeaseBusy) || got.Handoff.Phase != continuationSending {
		t.Fatalf("failed acknowledgement save = %+v, %v", got.Handoff, err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationSending || h.NativeTurnID != "" {
		t.Fatalf("failed save invented acknowledgement: %+v, %v", h, err)
	}
	if _, err := run.send(ctx, got.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
		t.Fatal("failed acknowledgement allowed replay")
	}
	if err := run.retire(ctx); err != nil {
		t.Fatal(err)
	}
	if err := run.lease.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := st.recoverInterruptedContinuationSwitch(ctx, got.token(), run.senderStopped)
	if err != nil || recovered.Handoff.Phase != continuationDeliveryUnknown {
		t.Fatalf("stopped sender not recovered conservatively: %+v, %v", recovered.Handoff, err)
	}
	log, err := os.ReadFile(commands)
	if err != nil || strings.Count(string(log), "session/prompt\n") != 1 {
		t.Fatalf("storage failure replayed prompt: %q, %v", log, err)
	}
}
