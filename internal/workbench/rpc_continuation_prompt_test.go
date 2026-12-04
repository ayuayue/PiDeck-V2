//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

func TestSessionContinuationPiPromptRejectsBeforeDurableClaim(t *testing.T) {
	for _, mode := range []string{"foreign-owner", "serialization", "cancelled", "released", "non-prompt"} {
		t.Run(mode, func(t *testing.T) {
			w := newContinuationPiWire(t)
			r := w.reserve(t)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			command := map[string]any{"type": "prompt", "message": "frozen"}
			switch mode {
			case "foreign-owner":
				r = newContinuationPiWire(t).reserve(t)
			case "serialization":
				command["bad"] = func() {}
			case "cancelled":
				cancel()
			case "released":
				r.release()
			case "non-prompt":
				command["type"] = "steer"
			}
			claims := 0
			err := w.client.promptContinuationPi(ctx, r, command, func() error { claims++; return nil })
			if err == nil || claims != 0 {
				t.Fatalf("invalid command claimed sending: %d, %v", claims, err)
			}
			select {
			case got := <-w.input:
				t.Fatalf("invalid input reached wire: %v", got)
			default:
			}
		})
	}
}

func TestSessionContinuationPiPromptFailedClaimDoesNotWriteOrUnfence(t *testing.T) {
	w := newContinuationPiWire(t)
	r := w.reserve(t)
	claimErr := errors.New("durable sending failed")
	err := w.client.promptContinuationPi(context.Background(), r, map[string]any{"type": "prompt"}, func() error { return claimErr })
	if !errors.Is(err, claimErr) {
		t.Fatal(err)
	}
	if err := w.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("failed claim released the source input: %v", err)
	}
	w.client.mu.Lock()
	canInspect := w.client.checkContinuationCall(r, map[string]any{"type": "get_state"}) == nil
	noPending := len(w.client.pending) == 0
	w.client.mu.Unlock()
	if !canInspect || !noPending {
		t.Fatal("unsent reservation cannot be reinspected")
	}
	select {
	case got := <-w.input:
		t.Fatalf("failed claim reached wire: %v", got)
	default:
	}
}

type continuationPiShortWriter struct {
	io.WriteCloser
	calls int
}

func (w *continuationPiShortWriter) Write(raw []byte) (int, error) {
	w.calls++
	return len(raw) - 1, nil
}

func TestSessionContinuationPiPromptShortWriteConsumesPermission(t *testing.T) {
	w := newContinuationPiWire(t)
	r := w.reserve(t)
	short := &continuationPiShortWriter{WriteCloser: w.client.in}
	w.client.in = short
	err := w.client.promptContinuationPi(context.Background(), r, map[string]any{"type": "prompt"}, func() error { return nil })
	if !errors.Is(err, io.ErrShortWrite) || short.calls != 1 {
		t.Fatalf("short write = %v, writes = %d", err, short.calls)
	}
	r.release()
	if err := w.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("partial write unfenced: %v", err)
	}
	if err := w.client.call(map[string]any{"type": "prompt"}, nil, time.Second); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("partial write called again: %v", err)
	}
	if _, err := w.client.reserveContinuationPi(8, "new-owner", w.path); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("partial write replaced owner: %v", err)
	}
}

type continuationPiBlockingWriter struct {
	io.WriteCloser
	started chan struct{}
}

func (w *continuationPiBlockingWriter) Write(raw []byte) (int, error) {
	close(w.started)
	return w.WriteCloser.Write(raw)
}

func TestSessionContinuationPiPromptCancellationInterruptsBlockedWrite(t *testing.T) {
	w := newContinuationPiWire(t)
	r := w.reserve(t)
	reader, pipe := io.Pipe()
	t.Cleanup(func() { reader.Close(); pipe.Close() })
	blocked := &continuationPiBlockingWriter{WriteCloser: pipe, started: make(chan struct{})}
	w.client.in = blocked
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- w.client.promptContinuationPi(ctx, r, map[string]any{"type": "prompt"}, func() error { return nil })
	}()
	select {
	case <-blocked.started:
	case <-time.After(time.Second):
		t.Fatal("did not enter the blocked pipe write")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("blocked write cancellation = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled prompt stayed blocked on stdin")
	}
	r.release()
	if err := w.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("cancelled write reopened the input fence: %v", err)
	}
}

func TestSessionContinuationPiPromptReleaseDuringDeliveryCannotReopenInput(t *testing.T) {
	w := newContinuationPiWire(t)
	r := w.reserve(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- w.client.promptContinuationPi(ctx, r, map[string]any{"type": "prompt"}, func() error { return nil })
	}()
	cmd := w.request(t)
	r.release()
	w.reply(cmd, map[string]any{"disposition": "started"})
	w.client.dispatch([]byte(`{"type":"agent_end"}`))
	if err := <-done; err == nil {
		t.Fatal("released owner established receipt")
	}
	if err := w.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("late release reopened input: %v", err)
	}
}
