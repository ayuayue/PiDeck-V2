//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestSessionContinuationCancelPartiallyBoundStartup(t *testing.T) {
	type runtime struct {
		binding *continuationNativeBinding
		receipt *continuationSwitchToken
		cancel  func(context.Context, continuationSwitchToken) (continuationSwitch, error)
		begin   func() (func(), error)
		stopped func(context.Context) error
		exited  <-chan struct{}
	}
	type start func(context.Context, func(context.Context) (continuationSourceState, error)) (runtime, continuationSwitch, error)
	fixtures := []struct {
		name string
		open func(*testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string)
	}{
		{"pi", func(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string) {
			st, c, lease, plan, source, _, commands := continuationPiStartFixture(t, "empty")
			return st, c, lease, func(ctx context.Context, inspect func(context.Context) (continuationSourceState, error)) (runtime, continuationSwitch, error) {
				run, got, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, inspect)
				cleanupContinuationPiRuntime(t, run)
				if run == nil {
					t.Fatalf("pi startup did not return its process: %v", err)
				}
				return runtime{&run.binding, &run.boundToken, run.cancelUnsent, run.beginActivity, run.senderStopped, run.client.exited}, got, err
			}, commands
		}},
		{"codex", func(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string) {
			st, c, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
			return st, c, lease, func(ctx context.Context, inspect func(context.Context) (continuationSourceState, error)) (runtime, continuationSwitch, error) {
				run, got, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, inspect)
				cleanupContinuationCodexRuntime(t, run)
				if run == nil {
					t.Fatalf("Codex startup did not return its process: %v", err)
				}
				return runtime{&run.binding, &run.boundToken, run.cancelUnsent, run.beginActivity, run.senderStopped, run.client.exited}, got, err
			}, packet
		}},
		{"codebuddy", func(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string) {
			st, c, lease, plan, source, commands := continuationCodeBuddyStartFixture(t, "empty")
			return st, c, lease, func(ctx context.Context, inspect func(context.Context) (continuationSourceState, error)) (runtime, continuationSwitch, error) {
				run, got, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, inspect)
				cleanupContinuationCodeBuddyRuntime(t, run)
				if run == nil {
					t.Fatalf("CodeBuddy startup did not return its process: %v", err)
				}
				return runtime{&run.binding, &run.boundToken, run.cancelUnsent, run.beginActivity, run.senderStopped, run.client.exited}, got, err
			}, commands
		}},
	}
	for _, fixture := range fixtures {
		for _, mode := range []string{"became-busy", "cancelled"} {
			t.Run(fixture.name+"/"+mode, func(t *testing.T) {
				st, prepared, lease, launch, log := fixture.open(t)
				startCtx, cancelStart := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancelStart()
				observed := false
				run, bound, err := launch(startCtx, func(ctx context.Context) (continuationSourceState, error) {
					state, err := settledContinuationSource(prepared.Handoff.Generation)(ctx)
					if err != nil {
						return state, err
					}
					m, err := st.readSessionContinuation(prepared.Manifest.SessionID)
					if err != nil {
						return state, err
					}
					if m.ActiveSegmentID == prepared.Handoff.TargetSegmentID {
						observed = true
						if mode == "cancelled" {
							cancelStart()
						} else {
							state.PendingNotices = 1
						}
					}
					return state, nil
				})
				want := errContinuationSourceBusy
				if mode == "cancelled" {
					want = context.Canceled
				}
				if !errors.Is(err, want) || !observed || bound.Handoff.Phase != continuationPrepared ||
					bound.Manifest.ActiveSegmentID != prepared.Handoff.TargetSegmentID || bound.token() == prepared.token() {
					t.Fatalf("startup did not retain a partial binding: phase=%s observed=%t err=%v", bound.Handoff.Phase, observed, err)
				}
				select {
				case <-run.exited:
				default:
					t.Fatal("startup returned before target exit")
				}
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				if *run.receipt != bound.token() {
					got, err := run.cancel(ctx, bound.token())
					t.Fatalf("partial binding lost its cancellation receipt: phase=%s err=%v", got.Handoff.Phase, err)
				}
				assertRejected := func(label string, token continuationSwitchToken, want error) {
					t.Helper()
					if _, err := run.cancel(ctx, token); !errors.Is(err, want) {
						t.Fatalf("%s cancellation = %v, want %v", label, err, want)
					}
					assertContinuationSwitchUnchanged(t, st, bound)
				}
				assertRejected("old preparation", prepared.token(), errContinuationConflict)
				foreign := bound.token()
				foreign.HandoffID = "other-handoff"
				assertRejected("foreign handoff", foreign, errContinuationConflict)
				future := bound.token()
				future.ManifestRevision++
				assertRejected("unpublished revision", future, errContinuationConflict)
				receipt := *run.receipt
				*run.receipt = continuationSwitchToken{}
				assertRejected("missing startup receipt", bound.token(), errContinuationConflict)
				*run.receipt = receipt
				binding := *run.binding
				run.binding.NativeSessionID = "other-native-session"
				assertRejected("foreign native binding", bound.token(), errContinuationConflict)
				*run.binding = binding
				lease.mu.Lock()
				_, err = run.cancel(ctx, bound.token())
				lease.mu.Unlock()
				if !errors.Is(err, errContinuationSourceBusy) {
					t.Fatalf("locked writer cancellation = %v", err)
				}
				assertContinuationSwitchUnchanged(t, st, bound)
				end, err := run.begin()
				if err == nil {
					_, err = run.cancel(ctx, bound.token())
					end()
					if !errors.Is(err, errContinuationSourceBusy) {
						t.Fatalf("active target cancellation = %v", err)
					}
				} else if fixture.name != "codex" || !errors.Is(err, errContinuationSourceBusy) {
					t.Fatalf("unexpected startup retirement: %v", err)
				}
				cancelled, cancelNow := context.WithCancel(ctx)
				cancelNow()
				if _, err := run.cancel(cancelled, bound.token()); !errors.Is(err, context.Canceled) {
					t.Fatalf("cancelled cancellation = %v", err)
				}
				assertContinuationSwitchUnchanged(t, st, bound)
				paths := []string{prepared.Manifest.Segments[0].Binding.NativePath, binding.NativePath, log}
				before := make([][]byte, len(paths))
				exists := make([]bool, len(paths))
				for i, path := range paths {
					before[i], err = os.ReadFile(path)
					exists[i] = err == nil
					if err != nil && !errors.Is(err, os.ErrNotExist) {
						t.Fatal(err)
					}
				}
				got, err := run.cancel(ctx, bound.token())
				if err != nil || got.Handoff.Phase != continuationFailed || got.Manifest.ActiveSegmentID != bound.Handoff.SourceSegmentID ||
					got.Manifest.PendingHandoffID != "" || !reflect.DeepEqual(got.Manifest.Segments, bound.Manifest.Segments) ||
					!sameContinuationHandoffPayload(got.Handoff, bound.Handoff) || got.Handoff.NativeTurnID != "" {
					t.Fatalf("cannot cancel exact partial binding: phase=%s pending=%q err=%v", got.Handoff.Phase, got.Manifest.PendingHandoffID, err)
				}
				if err := run.stopped(ctx); err != nil {
					t.Fatalf("cancellation lacked process exit and sender drainage: %v", err)
				}
				if end, err := run.begin(); !errors.Is(err, errContinuationSourceBusy) {
					if end != nil {
						end()
					}
					t.Fatalf("cancelled target admitted new work: %v", err)
				}
				assertContinuationSwitchUnchanged(t, &store{dir: st.dir}, got)
				for i, path := range paths {
					after, err := os.ReadFile(path)
					if exists[i] && (err != nil || !bytes.Equal(before[i], after)) || !exists[i] && !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("cancellation changed native input/history %q: %v", path, err)
					}
				}
				if fixture.name == "codex" && exists[2] || fixture.name != "codex" && bytes.Contains(before[2], []byte("prompt")) {
					t.Fatal("partial binding delivered a prompt")
				}
				for _, native := range []continuationNativeBinding{prepared.Manifest.Segments[0].Binding, binding} {
					other, err := (&store{dir: st.dir}).acquireContinuationWriter(ctx, "other-owner", []continuationNativeBinding{native})
					if other != nil {
						_ = other.Close()
					}
					if !errors.Is(err, errContinuationLeaseBusy) {
						t.Fatalf("cancellation released native writer: %v", err)
					}
				}
			})
		}
	}
}
