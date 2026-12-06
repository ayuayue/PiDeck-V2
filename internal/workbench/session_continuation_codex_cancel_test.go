//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestSessionContinuationCodexCancelUnsentRetiresExactTarget(t *testing.T) {
	for _, alreadyRetired := range []bool{false, true} {
		name := "live"
		if alreadyRetired {
			name = "already-retired"
		}
		t.Run(name, func(t *testing.T) {
			st, prepared, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
			nativePath := filepath.Join(plan.home, "cancelled-thread.jsonl")
			plan.command.Env = append(plan.command.Env, "PIDECK_CONTINUATION_CODEX_THREAD_PATH="+nativePath)
			if err := os.MkdirAll(plan.home, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(nativePath, []byte("fixture native history remains untouched\n"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run, c, err := st.startContinuationCodex(ctx, prepared.token(), lease, plan, source, settledContinuationSource(prepared.Handoff.Generation))
			cleanupContinuationCodexRuntime(t, run)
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
				t.Fatalf("store cancellation with a live Codex target = %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, c)
			if alreadyRetired {
				if err := run.retire(ctx); err != nil {
					t.Fatal(err)
				}
			}
			got, err := run.cancelUnsent(ctx, c.token())
			if err != nil || got.Handoff.Phase != continuationFailed || got.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID ||
				got.Manifest.PendingHandoffID != "" || !reflect.DeepEqual(got.Manifest.Segments, c.Manifest.Segments) || !sameContinuationHandoffPayload(got.Handoff, c.Handoff) {
				t.Fatalf("cancel Codex target = %+v, %v", got, err)
			}
			if err := run.senderStopped(ctx); err != nil {
				t.Fatalf("cancel returned before process exit and drainage: %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, got)
			if _, _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation)); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("late send after cancel = %v", err)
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

func TestSessionContinuationCodexCancelUnsentRefusesBeforeStopping(t *testing.T) {
	for _, mode := range []string{"foreign", "stale", "unbound", "binding", "lease-locked", "activity", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet := continuationCodexRetirementFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			token, want := c.token(), errContinuationConflict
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
			}
			if _, err := run.cancelUnsent(ctx, token); !errors.Is(err, want) {
				t.Fatalf("cancel = %v, want %v", err, want)
			}
			assertContinuationSwitchUnchanged(t, st, c)
			if err := run.checkNotRetiring(); err != nil || run.client.continuationCodexRetired.Load() {
				t.Fatalf("refused cancellation fenced the target: %v", err)
			}
			select {
			case <-run.client.exited:
				t.Fatal("refused cancellation stopped the target")
			default:
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("refused cancellation delivered a prompt", err)
			}
		})
	}
}

func TestSessionContinuationCodexCancelUnsentPreservesAdmittedSend(t *testing.T) {
	st, ready, run, packet := continuationCodexRetirementFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	type outcome struct {
		c   continuationSwitch
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		c, _, err := run.send(ctx, ready.token(), settledContinuationSource(ready.Handoff.Generation))
		done <- outcome{c, err}
	}()
	waitContinuationCodexAccepted(t, st, ready)
	accepted := ready
	var err error
	accepted.Manifest, err = st.readSessionContinuation(ready.Manifest.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	accepted.Handoff, err = st.readSessionHandoff(ready.Manifest.SessionID, ready.Handoff.ID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(packet)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.cancelUnsent(ctx, ready.token()); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("cancel while sender owns the writer = %v", err)
	}
	if _, err := run.cancelUnsent(ctx, accepted.token()); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("cancel using accepted token = %v", err)
	}
	assertContinuationSwitchUnchanged(t, st, accepted)
	if err := run.checkNotRetiring(); err != nil || run.client.continuationCodexRetired.Load() {
		t.Fatalf("cancel interrupted admitted send: %v", err)
	}
	if err := run.client.callContext(ctx, "test/finish", nil, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	var completed continuationSwitch
	select {
	case got := <-done:
		if got.err != nil || got.c.Handoff.Phase != continuationCompleted {
			t.Fatalf("admitted send = %s, %v", got.c.Handoff.Phase, got.err)
		}
		completed = got.c
	case <-ctx.Done():
		t.Fatal("admitted send did not finish", ctx.Err())
	}
	for _, token := range []continuationSwitchToken{ready.token(), completed.token()} {
		if _, err := run.cancelUnsent(ctx, token); err == nil {
			t.Fatal("cancelled an already completed send")
		}
	}
	assertContinuationSwitchUnchanged(t, st, completed)
	if run.client.continuationCodexRetired.Load() {
		t.Fatal("refused cancellation revoked completed target")
	}
	select {
	case <-run.client.exited:
		t.Fatal("refused cancellation stopped completed target")
	default:
	}
	if after, err := os.ReadFile(packet); err != nil || !bytes.Equal(before, after) {
		t.Fatal("cancel changed or replayed accepted prompt", err)
	}
}
