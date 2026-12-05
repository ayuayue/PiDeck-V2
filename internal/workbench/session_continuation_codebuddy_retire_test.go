//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

func TestSessionContinuationCodeBuddyRetirementRequiresBothProofs(t *testing.T) {
	for _, mode := range []string{"sender", "process"} {
		t.Run(mode, func(t *testing.T) {
			exited := make(chan struct{})
			run := &continuationCodeBuddyRuntime{client: &acpClient{exited: exited}, retiring: true, drained: make(chan struct{})}
			if mode == "sender" {
				close(exited)
				run.active = 1
			} else {
				close(run.drained)
			}
			if err := run.senderStopped(context.Background()); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("partial proof accepted: %v", err)
			}
			if mode == "sender" {
				run.active = 0
				close(run.drained)
			} else {
				close(exited)
			}
			if err := run.senderStopped(context.Background()); err != nil {
				t.Fatal(err)
			}
			if end, err := run.beginActivity(); err == nil {
				end()
				t.Fatal("retired runtime admitted work")
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := run.senderStopped(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled proof = %v", err)
			}
		})
	}
}

func TestSessionContinuationCodeBuddyRetirementWaitsForSenderAndCanRetry(t *testing.T) {
	_, c, run, _, commands := continuationCodeBuddySendFixture(t, "receipt")
	end, err := run.beginActivity() // model a sender still finishing its metadata
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if end != nil {
			end()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := run.retire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("active sender retirement = %v", err)
	}
	if err := run.senderStopped(context.Background()); err == nil {
		t.Fatal("timeout invented sender exit")
	}
	if _, err := run.send(context.Background(), c.token(), settledContinuationSource(c.Handoff.Generation)); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("timeout reopened sending: %v", err)
	}
	if _, err := run.complete(context.Background(), c.token()); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("timeout reopened completion: %v", err)
	}
	end()
	end = nil
	if err := run.retire(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := run.retire(context.Background()); err != nil {
		t.Fatal("retirement was not idempotent", err)
	}
	log, _ := os.ReadFile(commands)
	if bytes.Contains(log, []byte("session/prompt")) {
		t.Fatal("retirement sent a prompt")
	}
}

func TestSessionContinuationCodeBuddyRetirementInterruptsBlockedSender(t *testing.T) {
	for _, mode := range []string{"blocked", "partial"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _, commands := continuationCodeBuddySendFixture(t, "receipt")
			reader, writer := io.Pipe()
			original := run.client.in
			input := &acpBlockedInput{WriteCloser: writer, started: make(chan struct{})}
			run.client.in = input // before any sender or retirement observes stdin
			t.Cleanup(func() { _ = original.Close(); _ = reader.Close(); _ = writer.Close() })
			type result struct {
				c   continuationSwitch
				err error
			}
			done := make(chan result, 1)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			go func() {
				got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
				done <- result{got, err}
			}()
			select {
			case <-input.started:
			case <-ctx.Done():
				t.Fatal("send never reached write")
			}
			if mode == "partial" {
				if _, err := io.ReadFull(reader, make([]byte, 3)); err != nil {
					t.Fatal(err)
				}
			}
			if err := run.retire(ctx); err != nil {
				t.Fatal(err)
			}
			var got result
			select {
			case got = <-done:
			case <-ctx.Done():
				t.Fatal("retirement left sender blocked")
			}
			if got.err == nil || got.c.Handoff.Phase != continuationDeliveryUnknown {
				t.Fatalf("interrupted send = %+v, %v", got.c.Handoff, got.err)
			}
			if err := run.senderStopped(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := st.reconcileContinuationCodeBuddy(ctx, got.c.token(), run.lease, run.plan, run.senderStopped); err == nil {
				t.Fatal("missing native receipt invented completion")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationDeliveryUnknown {
				t.Fatal("unknown evidence changed", err)
			}
			for _, b := range []continuationNativeBinding{c.Manifest.Segments[0].Binding, run.binding} {
				if other, err := st.acquireContinuationWriter(ctx, "other-owner", []continuationNativeBinding{b}); err == nil {
					other.Close()
					t.Fatal("retirement released a writer")
				}
			}
			log, _ := os.ReadFile(commands)
			if bytes.Contains(log, []byte("session/prompt")) {
				t.Fatal("retirement replayed partial input")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyRetirementCancelledBeforeAdmission(t *testing.T) {
	_, _, run, _, _ := continuationCodeBuddySendFixture(t, "receipt")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run.retire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	end, err := run.beginActivity()
	if err != nil {
		t.Fatal("cancelled retirement changed admission", err)
	}
	end()
	if err := run.senderStopped(context.Background()); err == nil {
		t.Fatal("live process certified stopped")
	}
	if err := (*continuationCodeBuddyRuntime)(nil).retire(context.Background()); err == nil {
		t.Fatal("nil runtime certified stopped")
	}
}
