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

func TestSessionContinuationCodeBuddyCancelUnsentRetiresExactTarget(t *testing.T) {
	for _, alreadyRetired := range []bool{false, true} {
		name := "live"
		if alreadyRetired {
			name = "already-retired"
		}
		t.Run(name, func(t *testing.T) {
			st, c, run, packet, commands := continuationCodeBuddySendFixture(t, "receipt")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			before, err := os.ReadFile(commands)
			if err != nil {
				t.Fatal(err)
			}
			bindings := []continuationNativeBinding{c.Manifest.Segments[0].Binding, run.binding}
			nativeBefore := make([][]byte, len(bindings))
			for i, binding := range bindings {
				nativeBefore[i], err = os.ReadFile(binding.NativePath)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := st.cancelContinuationSwitch(ctx, c.token(), run.senderStopped); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("store cancellation with a live CodeBuddy target = %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, c)
			if alreadyRetired {
				if err := run.retire(ctx); err != nil {
					t.Fatal(err)
				}
			}
			got, err := run.cancelUnsent(ctx, c.token())
			if err != nil || got.Handoff.Phase != continuationFailed || got.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID ||
				got.Manifest.PendingHandoffID != "" || len(got.Manifest.Segments) != len(c.Manifest.Segments) || !sameContinuationHandoffPayload(got.Handoff, c.Handoff) {
				t.Fatalf("cancel CodeBuddy target = %+v, %v", got, err)
			}
			if err := run.senderStopped(ctx); err != nil {
				t.Fatalf("cancel returned before process exit and drainage: %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, got)
			if _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation)); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("late send after cancel = %v", err)
			}
			if _, err := run.complete(ctx, c.token()); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("late completion after cancel = %v", err)
			}
			if after, err := os.ReadFile(commands); err != nil || !bytes.Equal(before, after) {
				t.Fatalf("cancel sent a native command: %q, %v", after, err)
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("cancel delivered a prompt", err)
			}
			for i, binding := range bindings {
				if after, err := os.ReadFile(binding.NativePath); err != nil || !bytes.Equal(nativeBefore[i], after) {
					t.Fatal("cancel changed native history", err)
				}
				if other, err := st.acquireContinuationWriter(ctx, "other-owner", []continuationNativeBinding{binding}); err == nil {
					other.Close()
					t.Fatal("cancel released a writer")
				}
			}
		})
	}
}

func TestSessionContinuationCodeBuddyCancelUnsentRefusesBeforeStopping(t *testing.T) {
	for _, mode := range []string{"foreign", "stale", "unbound", "binding", "lease-locked", "activity", "cancelled", "already-sent"} {
		t.Run(mode, func(t *testing.T) {
			st, ready, run, _, commands := continuationCodeBuddySendFixture(t, "receipt")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			c, token, want := ready, ready.token(), errContinuationConflict
			switch mode {
			case "foreign":
				token.HandoffID = "other-handoff"
			case "stale":
				token.ManifestRevision--
			case "unbound":
				run.readyToken = continuationSwitchToken{}
			case "binding":
				run.binding.NativeSessionID = "other-native-session"
			case "lease-locked":
				run.lease.mu.Lock()
				defer run.lease.mu.Unlock()
				want = errContinuationSourceBusy
			case "activity":
				end, err := run.beginActivity()
				if err != nil {
					t.Fatal(err)
				}
				defer end()
				want = errContinuationSourceBusy
			case "cancelled":
				cancel()
				want = context.Canceled
			case "already-sent":
				var err error
				c, err = run.send(ctx, token, settledContinuationSource(c.Handoff.Generation))
				if err != nil || c.Handoff.Phase != continuationAccepted {
					t.Fatalf("send before cancel = %+v, %v", c.Handoff, err)
				}
				if _, err := run.cancelUnsent(ctx, c.token()); !errors.Is(err, want) {
					t.Fatalf("cancel using current accepted token = %v, want %v", err, want)
				}
			}
			before, err := os.ReadFile(commands)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := run.cancelUnsent(ctx, token); !errors.Is(err, want) {
				t.Fatalf("cancel = %v, want %v", err, want)
			}
			assertContinuationSwitchUnchanged(t, st, c)
			if err := run.checkNotRetiring(); err != nil || run.input.revoked.Load() {
				t.Fatalf("refused cancellation fenced the target: %v", err)
			}
			select {
			case <-run.client.exited:
				t.Fatal("refused cancellation stopped the target")
			default:
			}
			if after, err := os.ReadFile(commands); err != nil || !bytes.Equal(before, after) {
				t.Fatalf("refused cancellation sent a native command: %q, %v", after, err)
			}
		})
	}
}
