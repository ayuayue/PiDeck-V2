//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func continuationPiUnboundCancelFixture(t *testing.T, mode string) (*store, continuationSwitch, *continuationPiRuntime, string) {
	t.Helper()
	protocol := mode
	if mode == "binding-busy" || mode == "existing-target" {
		protocol = "empty"
	}
	st, c, lease, plan, source, _, commands := continuationPiStartFixture(t, protocol)
	if mode == "existing-target" {
		if err := os.MkdirAll(plan.sessions, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(plan.sessions, "new.jsonl"), []byte("existing native file\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	inspect := settledContinuationSource(c.Handoff.Generation)
	if mode == "binding-busy" {
		calls := 0
		inspect = func(ctx context.Context) (continuationSourceState, error) {
			calls++
			if calls > 1 {
				return continuationSourceState{}, errContinuationSourceBusy
			}
			return settledContinuationSource(c.Handoff.Generation)(ctx)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, got, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, inspect)
	cleanupContinuationPiRuntime(t, run)
	if err == nil || run == nil || got.token() != c.token() {
		t.Fatalf("failed startup = %+v, %v; runtime = %v", got.Handoff, err, run != nil)
	}
	select {
	case <-run.client.exited:
	default:
		t.Fatal("failed startup did not confirm process exit")
	}
	assertContinuationSwitchUnchanged(t, st, c)
	return st, c, run, commands
}

func TestSessionContinuationPiCancelUnboundAfterStartupFailure(t *testing.T) {
	for _, mode := range []string{"wrong-id", "wrong-command", "binding-busy", "existing-target"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, commands := continuationPiUnboundCancelFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			source := c.Manifest.Segments[0].Binding
			sourceBefore, err := os.ReadFile(source.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(run.plan.sessions, "new.jsonl")
			nativeBefore, nativeErr := os.ReadFile(path)
			if nativeErr != nil && !errors.Is(nativeErr, os.ErrNotExist) {
				t.Fatal(nativeErr)
			}
			before, err := os.ReadFile(commands)
			if err != nil || strings.Contains(string(before), "prompt") {
				t.Fatalf("startup input = %q, %v", before, err)
			}
			got, err := run.cancelUnsent(ctx, c.token())
			if err != nil || got.Handoff.Phase != continuationFailed || got.Manifest.PendingHandoffID != "" ||
				got.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID || !reflect.DeepEqual(got.Manifest.Segments, c.Manifest.Segments) || !sameContinuationHandoffPayload(got.Handoff, c.Handoff) {
				t.Fatalf("cancel unbound target = %+v, %v", got, err)
			}
			if err := run.senderStopped(ctx); err != nil {
				t.Fatal("cancellation did not prove retirement", err)
			}
			assertContinuationSwitchUnchanged(t, st, got)
			if _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("cancelled target admitted a send")
			}
			if _, _, err := st.startContinuationPi(ctx, c.token(), run.lease, run.plan, run.source, settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("cancelled startup plan launched again")
			}
			if after, err := os.ReadFile(commands); err != nil || !bytes.Equal(before, after) {
				t.Fatal("cancellation issued native input", err)
			}
			if after, err := os.ReadFile(source.NativePath); err != nil || !bytes.Equal(sourceBefore, after) {
				t.Fatal("cancellation changed source history", err)
			}
			after, readErr := os.ReadFile(path)
			if !bytes.Equal(nativeBefore, after) || (nativeErr == nil && readErr != nil) || (nativeErr != nil && !errors.Is(readErr, os.ErrNotExist)) {
				t.Fatal("cancellation changed target history", readErr)
			}
			for _, binding := range run.lease.bindings {
				if other, err := st.acquireContinuationWriter(ctx, "other-owner", []continuationNativeBinding{binding}); err == nil {
					other.Close()
					t.Fatal("cancellation released writer ownership")
				}
			}
		})
	}
}

func TestSessionContinuationPiCancelUnboundRefusesInvalidOwnership(t *testing.T) {
	for _, mode := range []string{"foreign", "stale", "persisted-ready", "plan-locked", "lease-locked", "activity", "closed-lease", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, commands := continuationPiUnboundCancelFixture(t, "binding-busy")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			before, err := os.ReadFile(commands)
			if err != nil {
				t.Fatal(err)
			}
			token, saved := c.token(), c
			switch mode {
			case "foreign":
				token.HandoffID = "other-handoff"
			case "stale":
				token.ManifestRevision--
			case "persisted-ready":
				saved, err = st.bindContinuationSwitch(ctx, token, continuationSegment{
					ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID, Binding: run.binding,
				}, func() error { return nil })
				if err != nil {
					t.Fatal(err)
				}
			case "plan-locked":
				run.plan.mu.Lock()
				defer run.plan.mu.Unlock()
			case "lease-locked":
				run.lease.mu.Lock()
				defer run.lease.mu.Unlock()
			case "activity":
				end, err := run.beginActivity()
				if err != nil {
					t.Fatal(err)
				}
				defer end()
			case "closed-lease":
				if err := run.lease.Close(); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				cancel()
			}
			if _, err := run.cancelUnsent(ctx, token); err == nil {
				t.Fatal("unowned cancellation succeeded")
			}
			assertContinuationSwitchUnchanged(t, st, saved)
			if err := run.checkNotRetiring(); err != nil || run.input.revoked.Load() {
				t.Fatalf("refused cancellation changed admission: %v", err)
			}
			if after, err := os.ReadFile(commands); err != nil || !bytes.Equal(before, after) {
				t.Fatal("refused cancellation issued native input", err)
			}
		})
	}
}

func TestSessionContinuationPiCancelUnboundCannotUsePreparedTokenAfterBinding(t *testing.T) {
	st, c, lease, plan, source, _, _ := continuationPiStartFixture(t, "empty")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationPiRuntime(t, run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.cancelUnsent(ctx, c.token()); !errors.Is(err, errContinuationConflict) {
		t.Fatal("prepared token cancelled bound target", err)
	}
	assertContinuationSwitchUnchanged(t, st, ready)
	if err := run.checkNotRetiring(); err != nil || run.input.revoked.Load() {
		t.Fatalf("stale startup token revoked bound target: %v", err)
	}
	select {
	case <-run.client.exited:
		t.Fatal("stale startup token stopped bound target")
	default:
	}
}
