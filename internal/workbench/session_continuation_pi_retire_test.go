//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationPiRetirementRequiresBothProofs(t *testing.T) {
	for _, mode := range []string{"sender", "process"} {
		t.Run(mode, func(t *testing.T) {
			exited := make(chan struct{})
			run := &continuationPiRuntime{client: &piClient{exited: exited}, retiring: true, drained: make(chan struct{})}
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

func TestSessionContinuationPiRetirementWaitsForMetadataDrainage(t *testing.T) {
	_, c, run, _, commands := continuationPiSendFixture(t, "started")
	end, err := run.beginActivity()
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
		t.Fatalf("unfinished sender = %v", err)
	}
	if !run.input.revoked.Load() || run.senderStopped(context.Background()) == nil {
		t.Fatal("timeout reopened input or certified unfinished metadata")
	}
	if _, err := run.send(context.Background(), c.token(), settledContinuationSource(c.Handoff.Generation)); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("retired send = %v", err)
	}
	if _, err := run.complete(context.Background(), c.token()); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("retired complete = %v", err)
	}
	end()
	end = nil
	for range 2 {
		if err := run.retire(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	log, _ := os.ReadFile(commands)
	if strings.Contains(string(log), "prompt") {
		t.Fatal("retirement sent native input")
	}
}

type continuationPiRetirementInput struct {
	original io.WriteCloser
	blocked  *acpBlockedInput
}

func (in *continuationPiRetirementInput) Write(p []byte) (int, error) {
	var frame struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(p, &frame) == nil && frame.Type == "prompt" {
		return in.blocked.Write(p)
	}
	return in.original.Write(p)
}

func (in *continuationPiRetirementInput) Close() error {
	return errors.Join(in.blocked.Close(), in.original.Close())
}

func TestSessionContinuationPiRetirementInterruptsBlockedSender(t *testing.T) {
	for _, mode := range []string{"blocked", "partial"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _, commands := continuationPiSendFixture(t, "started")
			reader, writer := io.Pipe()
			input := &continuationPiRetirementInput{original: run.client.in, blocked: &acpBlockedInput{WriteCloser: writer, started: make(chan struct{})}}
			run.client.in = input // before any sender or retirement observes stdin
			t.Cleanup(func() { _ = input.Close(); _ = reader.Close() })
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
			case <-input.blocked.started:
			case <-ctx.Done():
				t.Fatal("send did not reach native write")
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
				t.Fatal("sender still blocked")
			}
			if got.err == nil || got.c.Handoff.Phase != continuationDeliveryUnknown {
				t.Fatalf("interrupted send = %+v, %v", got.c.Handoff, got.err)
			}
			if err := run.senderStopped(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := st.reconcileContinuationPi(ctx, got.c.token(), run.lease, run.plan, run.senderStopped); err == nil {
				t.Fatal("missing native receipt invented completion")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationDeliveryUnknown {
				t.Fatal("lost unknown evidence", err)
			}
			for _, b := range []continuationNativeBinding{c.Manifest.Segments[0].Binding, run.binding} {
				if other, err := st.acquireContinuationWriter(ctx, "other", []continuationNativeBinding{b}); err == nil {
					other.Close()
					t.Fatal("retirement released writer")
				}
			}
			log, _ := os.ReadFile(commands)
			if bytes.Contains(log, []byte("prompt")) {
				t.Fatal("partial input was replayed")
			}
		})
	}
}

func TestSessionContinuationPiRetirementCancelledBeforeAdmission(t *testing.T) {
	_, _, run, _, _ := continuationPiSendFixture(t, "started")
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
	if run.input.revoked.Load() || run.senderStopped(context.Background()) == nil {
		t.Fatal("cancelled retirement changed native authority")
	}
	if (*continuationPiRuntime)(nil).retire(context.Background()) == nil {
		t.Fatal("nil runtime certified exit")
	}
}
