//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationStartupRechecksSourceAfterBinding(t *testing.T) {
	type start func(context.Context, func(context.Context) (continuationSourceState, error)) (<-chan struct{}, continuationSwitch, error)
	fixtures := []struct {
		name string
		open func(*testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string)
	}{
		{"pi", func(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string) {
			st, c, lease, plan, source, _, commands := continuationPiStartFixture(t, "empty")
			return st, c, lease, func(ctx context.Context, inspect func(context.Context) (continuationSourceState, error)) (<-chan struct{}, continuationSwitch, error) {
				run, got, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, inspect)
				cleanupContinuationPiRuntime(t, run)
				if run == nil {
					t.Fatalf("pi startup did not reach native binding: %v", err)
				}
				return run.client.exited, got, err
			}, commands
		}},
		{"codex", func(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string) {
			st, c, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
			return st, c, lease, func(ctx context.Context, inspect func(context.Context) (continuationSourceState, error)) (<-chan struct{}, continuationSwitch, error) {
				run, got, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, inspect)
				cleanupContinuationCodexRuntime(t, run)
				if run == nil {
					t.Fatalf("Codex startup did not reach native binding: %v", err)
				}
				return run.client.exited, got, err
			}, packet
		}},
		{"codebuddy", func(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, start, string) {
			st, c, lease, plan, source, commands := continuationCodeBuddyStartFixture(t, "empty")
			return st, c, lease, func(ctx context.Context, inspect func(context.Context) (continuationSourceState, error)) (<-chan struct{}, continuationSwitch, error) {
				run, got, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, inspect)
				cleanupContinuationCodeBuddyRuntime(t, run)
				if run == nil {
					t.Fatalf("CodeBuddy startup did not reach native binding: %v", err)
				}
				return run.client.exited, got, err
			}, commands
		}},
	}
	for _, fixture := range fixtures {
		for _, mode := range []string{"became-busy", "cancelled", "unchanged"} {
			t.Run(fixture.name+"/"+mode, func(t *testing.T) {
				st, prepared, lease, launch, log := fixture.open(t)
				sourcePath := prepared.Manifest.Segments[0].Binding.NativePath
				sourceBytes, err := os.ReadFile(sourcePath)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				observed := false
				inspect := func(ctx context.Context) (continuationSourceState, error) {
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
						switch mode {
						case "became-busy":
							state.PendingNotices = 1
						case "cancelled":
							cancel()
						}
					}
					return state, nil
				}
				exited, got, err := launch(ctx, inspect)
				if mode == "unchanged" {
					if err != nil || got.Handoff.Phase != continuationTargetReady {
						t.Fatalf("unchanged binding = %s, %v", got.Handoff.Phase, err)
					}
				} else {
					want := errContinuationSourceBusy
					if mode == "cancelled" {
						want = context.Canceled
					}
					if !errors.Is(err, want) || got.Handoff.Phase != continuationPrepared || !observed {
						t.Fatalf("binding published without current evidence: phase=%s observed=%t err=%v", got.Handoff.Phase, observed, err)
					}
					select {
					case <-exited:
					default:
						t.Fatal("rejected startup did not confirm target exit")
					}
				}
				if got.Manifest.Revision != prepared.Manifest.Revision+1 || len(got.Manifest.Segments) != len(prepared.Manifest.Segments)+1 ||
					got.Manifest.ActiveSegmentID != prepared.Handoff.TargetSegmentID || got.Manifest.PendingHandoffID != prepared.Handoff.ID ||
					!reflect.DeepEqual(got.Manifest.Segments[:len(prepared.Manifest.Segments)], prepared.Manifest.Segments) ||
					!sameContinuationHandoffPayload(got.Handoff, prepared.Handoff) || got.Handoff.NativeTurnID != "" {
					t.Fatalf("binding did not retain the durable target and frozen request: %+v", got)
				}
				target := got.Manifest.Segments[len(got.Manifest.Segments)-1]
				if target.ID != prepared.Handoff.TargetSegmentID || target.HandoffID != prepared.Handoff.ID || target.Binding.NativeSessionID == "" || target.FirstTurn != "" || target.LastTurn != "" {
					t.Fatalf("invalid saved native binding: %+v", target)
				}
				if mode != "unchanged" && !reflect.DeepEqual(got.Handoff, prepared.Handoff) {
					t.Fatal("rejected readiness advanced the handoff")
				}
				assertContinuationSwitchUnchanged(t, st, got)
				if _, err := st.bindContinuationSwitch(context.Background(), prepared.token(), target, context.Background().Err); !errors.Is(err, errContinuationConflict) {
					t.Fatalf("old binding callback was not fenced: %v", err)
				}
				if mode != "unchanged" {
					if _, err := st.claimContinuationSend(context.Background(), got.token(), lease, settledContinuationSource(prepared.Handoff.Generation)); err == nil {
						t.Fatal("bound prepared metadata granted send permission")
					}
				}
				if len(lease.bindings) != 2 || lease.closed {
					t.Fatal("binding released the shared writer")
				}
				other := &store{dir: st.dir}
				for _, binding := range []continuationNativeBinding{got.Manifest.Segments[0].Binding, target.Binding} {
					writer, err := other.acquireContinuationWriter(context.Background(), "other-session", []continuationNativeBinding{binding})
					if writer != nil {
						_ = writer.Close()
					}
					if !errors.Is(err, errContinuationLeaseBusy) {
						t.Fatalf("native writer ownership was lost: %v", err)
					}
				}
				after, err := os.ReadFile(sourcePath)
				if err != nil || string(after) != string(sourceBytes) {
					t.Fatalf("startup changed native source bytes: %v", err)
				}
				raw, err := os.ReadFile(log)
				if fixture.name == "codex" {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("startup sent a Codex prompt packet: %v", err)
					}
				} else if err != nil || strings.Contains(string(raw), "prompt") {
					t.Fatalf("startup sent native input: %s, %v", raw, err)
				}
				assertContinuationSwitchUnchanged(t, st, got)
			})
		}
	}
}

func TestSessionContinuationBindingRechecksCancellationAfterProof(t *testing.T) {
	st, prepared, segment := continuationSwitchFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	observed := false
	got, err := st.bindContinuationSwitch(ctx, prepared.token(), segment, func() error {
		m, err := st.readSessionContinuation(prepared.Manifest.SessionID)
		if err != nil {
			return err
		}
		if m.ActiveSegmentID == segment.ID {
			observed = true
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || !observed || got.Handoff.Phase != continuationPrepared ||
		got.Manifest.ActiveSegmentID != segment.ID || got.Manifest.PendingHandoffID != prepared.Handoff.ID || !reflect.DeepEqual(got.Handoff, prepared.Handoff) {
		t.Fatalf("cancelled proof published readiness: phase=%s observed=%t err=%v", got.Handoff.Phase, observed, err)
	}
	assertContinuationSwitchUnchanged(t, st, got)
}
