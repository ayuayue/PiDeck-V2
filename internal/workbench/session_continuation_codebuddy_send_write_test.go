//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

func TestSessionContinuationCodeBuddySendBlockedWriteKeepsUnknown(t *testing.T) {
	for _, mode := range []string{"blocked", "partial"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet, _ := continuationCodeBuddySendFixture(t, "receipt")
			reader, pipe := io.Pipe()
			original := run.client.in
			input := &acpBlockedInput{WriteCloser: pipe, started: make(chan struct{})}
			run.client.in = input
			t.Cleanup(func() { _ = original.Close(); _ = reader.Close(); _ = pipe.Close() })
			ctx, cancel := context.WithCancel(context.Background())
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
			select {
			case <-input.started:
			case <-time.After(2 * time.Second):
				t.Fatal("send never reached the blocked write")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationSending {
				t.Fatalf("write preceded sending: %+v, %v", h, err)
			}
			if mode == "partial" {
				if _, err := io.ReadFull(reader, make([]byte, 3)); err != nil {
					t.Fatal(err)
				}
			}
			cancel()
			select {
			case got := <-done:
				if !errors.Is(got.err, context.Canceled) || got.c.Handoff.Phase != continuationDeliveryUnknown || got.c.Handoff.NativeTurnID != "" {
					t.Fatalf("blocked cancellation = %+v, %v", got.c.Handoff, got.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("cancellation stayed blocked on stdin")
			}
			h, err = st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationDeliveryUnknown || input.calls.Load() != 1 {
				t.Fatalf("interrupted write was not saved once: %+v, %v", h, err)
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("blocked write produced complete input: %v", err)
			}
			_ = original.Close()
			select {
			case <-run.client.exited:
			case <-time.After(2 * time.Second):
				t.Fatal("fixture exit was not observed")
			}
		})
	}
}
