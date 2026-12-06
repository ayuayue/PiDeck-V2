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

func continuationCodexUnboundCancelFixture(t *testing.T, mode string) (*store, continuationSwitch, *continuationCodexRuntime, string, string) {
	t.Helper()
	st, c, lease, plan, source, packet, launch := continuationCodexStartFixture(t, mode, acpHooks{})
	path := filepath.Join(plan.home, "unbound-thread.jsonl")
	if mode == "native-path" {
		path = filepath.Join(t.TempDir(), "outside-home.jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("existing native history remains untouched\n"), 0600); err != nil {
		t.Fatal(err)
	}
	plan.command.Env = append(plan.command.Env, "PIDECK_CONTINUATION_CODEX_THREAD_PATH="+path)
	if mode == "native-owned" {
		owner, err := st.acquireContinuationWriter(context.Background(), "other-session", []continuationNativeBinding{{
			Driver: codexNativeID, Profile: plan.selection.Profile, Cwd: plan.selection.Cwd, NativeSessionID: "native-target",
		}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = owner.Close() })
	}
	inspect := settledContinuationSource(c.Handoff.Generation)
	if mode == "source-busy" {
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
	if mode == "initialize-hang" {
		go func() {
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if _, err := os.Stat(launch); err == nil {
						cancel()
						return
					}
				}
			}
		}()
	}
	run, got, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, inspect)
	cleanupContinuationCodexRuntime(t, run)
	if err == nil || run == nil || got.token() != c.token() {
		t.Fatalf("failed startup = %+v, %v; runtime = %v", got.Handoff, err, run != nil)
	}
	select {
	case <-run.client.exited:
	default:
		t.Fatal("failed startup did not confirm process exit")
	}
	if !run.client.continuationCodexRetired.Load() {
		t.Fatal("failed startup did not fence native input")
	}
	assertContinuationSwitchUnchanged(t, st, c)
	return st, c, run, packet, path
}

func TestSessionContinuationCodexCancelUnboundAfterStartupFailure(t *testing.T) {
	for _, mode := range []string{"wrong-cwd", "open-disconnect", "initialize-hang", "native-owned", "native-path", "source-busy"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet, path := continuationCodexUnboundCancelFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			source := c.Manifest.Segments[0].Binding
			sourceBefore, err := os.ReadFile(source.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			nativeBefore, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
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
			if _, _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation)); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatal("cancelled target admitted a send", err)
			}
			if _, _, err := st.startContinuationCodex(ctx, c.token(), run.lease, run.plan, run.source, settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("cancelled startup plan launched again")
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("cancellation delivered a prompt", err)
			}
			if after, err := os.ReadFile(source.NativePath); err != nil || !bytes.Equal(sourceBefore, after) {
				t.Fatal("cancellation changed source history", err)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(nativeBefore, after) {
				t.Fatal("cancellation changed target history", err)
			}
			for _, binding := range run.lease.bindings {
				if other, err := st.acquireContinuationWriter(ctx, "another-owner", []continuationNativeBinding{binding}); !errors.Is(err, errContinuationLeaseBusy) {
					if other != nil {
						_ = other.Close()
					}
					t.Fatal("cancellation lost writer ownership", err)
				}
			}
		})
	}
}

func TestSessionContinuationCodexCancelUnboundRefusesInvalidOwnership(t *testing.T) {
	for _, mode := range []string{"foreign", "stale", "persisted-ready", "plan-locked", "lease-locked", "closed-lease", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet, _ := continuationCodexUnboundCancelFixture(t, "source-busy")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run.activityMu.Lock()
			wasRetiring := run.retiring
			run.activityMu.Unlock()
			wasRevoked := run.client.continuationCodexRetired.Load()
			token, saved := c.token(), c
			switch mode {
			case "foreign":
				token.HandoffID = "other-handoff"
			case "stale":
				token.ManifestRevision--
			case "persisted-ready":
				var err error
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
			run.activityMu.Lock()
			retiring := run.retiring
			run.activityMu.Unlock()
			if retiring != wasRetiring || run.client.continuationCodexRetired.Load() != wasRevoked {
				t.Fatal("refused cancellation changed native input admission")
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("refused cancellation delivered a prompt", err)
			}
		})
	}
}

func TestSessionContinuationCodexCancelUnboundCannotUsePreparedTokenAfterBinding(t *testing.T) {
	st, c, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationCodexRuntime(t, run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.cancelUnsent(ctx, c.token()); !errors.Is(err, errContinuationConflict) {
		t.Fatal("prepared token cancelled bound target", err)
	}
	assertContinuationSwitchUnchanged(t, st, ready)
	if err := run.checkNotRetiring(); err != nil || run.client.continuationCodexRetired.Load() {
		t.Fatalf("stale startup token revoked bound target: %v", err)
	}
	select {
	case <-run.client.exited:
		t.Fatal("stale startup token stopped bound target")
	default:
	}
	if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale startup token delivered a prompt", err)
	}
}
