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

func continuationCodexRetirementFixture(t *testing.T) (*store, continuationSwitch, *continuationCodexRuntime, string) {
	t.Helper()
	st, c, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, c, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationCodexRuntime(t, run)
	if err != nil {
		t.Fatal(err)
	}
	return st, c, run, packet
}

func TestSessionContinuationCodexRetirementRequiresBothProofs(t *testing.T) {
	for _, mode := range []string{"sender", "process"} {
		t.Run(mode, func(t *testing.T) {
			exited := make(chan struct{})
			run := &continuationCodexRuntime{client: &acpClient{exited: exited}, retiring: true, drained: make(chan struct{})}
			if mode == "sender" {
				close(exited)
				run.active = 1
			} else {
				close(run.drained)
			}
			if err := run.senderStopped(context.Background()); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("partial exit proof = %v", err)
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
		})
	}
}

func TestSessionContinuationCodexRetirementInterruptsBlockedSender(t *testing.T) {
	for _, mode := range []string{"blocked", "partial"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet := continuationCodexRetirementFixture(t)
			reader, pipe := io.Pipe()
			original := run.client.in
			input := &acpBlockedInput{WriteCloser: pipe, started: make(chan struct{})}
			run.client.in = &continuationCodexRetirementInput{original: original, blocked: input}
			t.Cleanup(func() { original.Close(); reader.Close(); pipe.Close() })
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			type outcome struct {
				c   continuationSwitch
				err error
			}
			done := make(chan outcome, 1)
			go func() {
				got, _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
				done <- outcome{got, err}
			}()
			select {
			case <-input.started:
			case <-ctx.Done():
				t.Fatal("sender did not reach native write")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationSending {
				t.Fatal("write preceded durable sending", err)
			}
			if mode == "partial" {
				if _, err := io.ReadFull(reader, make([]byte, 3)); err != nil {
					t.Fatal(err)
				}
			}
			if err := run.retire(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-done:
				if got.err == nil || got.c.Handoff.Phase != continuationDeliveryUnknown || input.calls.Load() != 1 {
					t.Fatalf("interrupted send = %s, %v, writes=%d", got.c.Handoff.Phase, got.err, input.calls.Load())
				}
			case <-ctx.Done():
				t.Fatal("retirement left sender blocked")
			}
			if err := run.senderStopped(ctx); err != nil {
				t.Fatal(err)
			}
			if _, _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation)); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("retired sender accepted replay: %v", err)
			}
			for _, b := range []continuationNativeBinding{c.Manifest.Segments[0].Binding, run.binding} {
				if other, err := st.acquireContinuationWriter(ctx, "other", []continuationNativeBinding{b}); err == nil {
					other.Close()
					t.Fatal("retirement released native writer")
				}
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("partial input reached fixture or was replayed", err)
			}
		})
	}
}

// Close both pipes: the blocked test input and the actual child's stdin. The
// replacement is installed before either send or retirement can observe it.
type continuationCodexRetirementInput struct {
	original io.WriteCloser
	blocked  io.WriteCloser
}

func (in *continuationCodexRetirementInput) Write(p []byte) (int, error) { return in.blocked.Write(p) }
func (in *continuationCodexRetirementInput) Close() error {
	return errors.Join(in.blocked.Close(), in.original.Close())
}

func TestSessionContinuationCodexRetirementCancelledBeforeAdmission(t *testing.T) {
	_, _, run, _ := continuationCodexRetirementFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run.retire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	end, err := run.beginActivity()
	if err != nil {
		t.Fatal("cancelled retirement closed admission", err)
	}
	end()
	if run.client.continuationCodexRetired.Load() || run.senderStopped(context.Background()) == nil {
		t.Fatal("cancelled retirement changed write authority or exit evidence")
	}
	if (*continuationCodexRuntime)(nil).retire(context.Background()) == nil || (*continuationCodexRuntime)(nil).senderStopped(context.Background()) == nil {
		t.Fatal("missing handle certified exit")
	}
}
