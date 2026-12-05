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

func TestSessionContinuationCodexBlockedWriteCancellationPreservesUnknown(t *testing.T) {
	for _, mode := range []string{"blocked", "partial"} {
		t.Run(mode, func(t *testing.T) {
			st, ready, lease, client, binding, packet := continuationCodexFixture(t, "completed")
			reader, pipe := io.Pipe()
			original := client.in
			input := &acpBlockedInput{WriteCloser: pipe, started: make(chan struct{})}
			client.in = input
			t.Cleanup(func() { original.Close(); reader.Close(); pipe.Close() })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			type outcome struct {
				c      continuationSwitch
				result codexPromptResult
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				c, result, err := st.sendContinuationCodex(ctx, ready.token(), lease, client, binding, settledContinuationSource(ready.Handoff.Generation))
				done <- outcome{c, result, err}
			}()
			select {
			case <-input.started:
			case <-time.After(2 * time.Second):
				t.Fatal("continuation did not reach its blocked write")
			}
			h, err := st.readSessionHandoff(ready.Manifest.SessionID, ready.Handoff.ID)
			if err != nil || h.Phase != continuationSending {
				t.Fatalf("stdin write preceded durable sending: %+v, %v", h, err)
			}
			if mode == "partial" {
				prefix := make([]byte, 3)
				if _, err := io.ReadFull(reader, prefix); err != nil {
					t.Fatal(err)
				}
			}
			cancel()
			select {
			case got := <-done:
				if !errors.Is(got.err, context.Canceled) || got.c.Handoff.Phase != continuationDeliveryUnknown ||
					got.result.TurnID != "" || got.result.Terminal || !client.isClosed() {
					t.Fatalf("interrupted write = %+v, %+v, %v", got.c.Handoff, got.result, got.err)
				}
				if _, _, err := st.sendContinuationCodex(context.Background(), got.c.token(), lease, client, binding,
					settledContinuationSource(ready.Handoff.Generation)); err == nil {
					t.Fatal("unknown request was replayed")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("continuation cancellation stayed blocked on stdin")
			}
			h, err = st.readSessionHandoff(ready.Manifest.SessionID, ready.Handoff.ID)
			if err != nil || h.Phase != continuationDeliveryUnknown || h.NativeTurnID != "" || input.calls.Load() != 1 {
				t.Fatalf("unknown was not durable or input replayed: %+v, %v, writes = %d", h, err, input.calls.Load())
			}
			for _, native := range []continuationNativeBinding{ready.Manifest.Segments[0].Binding, binding} {
				other, err := st.acquireContinuationWriter(context.Background(), "another-owner", []continuationNativeBinding{native})
				if err == nil {
					other.Close()
					t.Fatal("interrupted write released native writer")
				}
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("blocked test wrote a complete native request: %v", err)
			}
			// Transport retirement is distinct from observed native process exit.
			original.Close()
			select {
			case <-client.exited:
			case <-time.After(2 * time.Second):
				t.Fatal("fixture process exit was not observed")
			}
		})
	}
}
