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

func TestSessionContinuationStartupChecksSourceAtBindingWrite(t *testing.T) {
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
					t.Fatalf("no pi target after successful startup preflight: %v", err)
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
					t.Fatalf("no Codex target after successful startup preflight: %v", err)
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
					t.Fatalf("no CodeBuddy target after successful startup preflight: %v", err)
				}
				return run.client.exited, got, err
			}, commands
		}},
	}
	for _, fixture := range fixtures {
		for _, mode := range []string{"became-busy", "cancelled"} {
			t.Run(fixture.name+"/"+mode, func(t *testing.T) {
				st, c, lease, run, log := fixture.open(t)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				calls := 0
				inspect := func(ctx context.Context) (continuationSourceState, error) {
					calls++
					state, _ := settledContinuationSource(c.Handoff.Generation)(ctx)
					if calls == 1 {
						return state, nil
					}
					if st.continuationMu.TryLock() {
						st.continuationMu.Unlock()
						return state, nil
					}
					if mode == "cancelled" {
						cancel()
					} else {
						state.PendingNotices = 1
					}
					return state, nil
				}
				want := errContinuationSourceBusy
				if mode == "cancelled" {
					want = context.Canceled
				}
				exited, got, err := run(ctx, inspect)
				if !errors.Is(err, want) || got.token() != c.token() {
					t.Fatalf("binding with invalidated source = %s, %v; want unchanged prepared and %v", got.Handoff.Phase, err, want)
				}
				select {
				case <-exited:
				default:
					t.Fatal("target exit not confirmed")
				}
				if len(lease.bindings) != 2 || lease.closed {
					t.Fatal("failed startup released the shared writer")
				}
				root, err := st.continuationRoot(false)
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				saved, err := readContinuationSwitch(root, c.Manifest.SessionID)
				if err != nil || !reflect.DeepEqual(saved, c) {
					t.Fatalf("rejected binding modified prepared metadata: %s, %v", saved.Handoff.Phase, err)
				}
				raw, err := os.ReadFile(log)
				if fixture.name == "codex" {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("Codex emitted a prompt packet: %v", err)
					}
				} else if err != nil || strings.Contains(string(raw), "prompt") {
					t.Fatalf("unexpected native input history: %s, %v", raw, err)
				}
			})
		}
	}
}
