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
)

func TestSessionContinuationRecoveryChecksProofAtPhaseWrite(t *testing.T) {
	type reconcile func(context.Context, continuationSwitchToken, func(context.Context) error) (continuationSwitch, error)
	fixtures := []struct {
		name string
		open func(*testing.T) (*store, continuationSwitch, reconcile)
	}{
		{"pi", func(t *testing.T) (*store, continuationSwitch, reconcile) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			appendContinuationPiProjectionEntries(t, c.Manifest.Segments[1].Binding.NativePath,
				continuationPiProjectionMessage("native-final", "native-user-entry", "assistant", "stop", map[string]any{"type": "text", "text": "answer"}))
			return st, c, func(ctx context.Context, token continuationSwitchToken, prove func(context.Context) error) (continuationSwitch, error) {
				return st.reconcileContinuationPi(ctx, token, lease, plan, prove)
			}
		}},
		{"codex", func(t *testing.T) (*store, continuationSwitch, reconcile) {
			st, c, lease, plan, _, _ := continuationCodexRecoveryFixture(t)
			return st, c, func(ctx context.Context, token continuationSwitchToken, prove func(context.Context) error) (continuationSwitch, error) {
				run, got, err := st.reconcileContinuationCodex(ctx, token, lease, plan, prove)
				cleanupContinuationCodexRuntime(t, run)
				if token == c.token() && run != nil {
					t.Error("recovery started a reader before marking delivery unknown")
				}
				return got, err
			}
		}},
		{"codebuddy", func(t *testing.T) (*store, continuationSwitch, reconcile) {
			st, c, lease, plan, _ := continuationCodeBuddyRecoveryFixture(t, "projection-normal")
			return st, c, func(ctx context.Context, token continuationSwitchToken, prove func(context.Context) error) (continuationSwitch, error) {
				return st.reconcileContinuationCodeBuddy(ctx, token, lease, plan, prove)
			}
		}},
	}
	for _, fixture := range fixtures {
		for _, phase := range []continuationHandoffPhase{continuationSending, continuationDeliveryUnknown} {
			for _, mode := range []string{"proof-lost", "cancelled"} {
				t.Run(fixture.name+"/"+string(phase)+"/"+mode, func(t *testing.T) {
					st, c, run := fixture.open(t)
					if phase == continuationDeliveryUnknown {
						c = mustAdvanceContinuationSwitch(t, st, c, phase, "")
					}
					root, err := st.continuationRoot(false)
					if err != nil {
						t.Fatal(err)
					}
					defer root.Close()
					nativePath := c.Manifest.Segments[1].Binding.NativePath
					before, err := os.ReadFile(nativePath)
					if err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					want := errContinuationSourceBusy
					if mode == "cancelled" {
						want = context.Canceled
					}
					prove := func(context.Context) error {
						// Fail only at the write of the desired phase, not at a read
						// preflight or later projection check. No mutex is reentered.
						if st.continuationMu.TryLock() {
							st.continuationMu.Unlock()
							return nil
						}
						h, err := readContinuationHandoff(root, c.Manifest.SessionID, c.Handoff.ID)
						if err != nil || h.Phase != phase {
							return err
						}
						if mode == "cancelled" {
							cancel()
							return nil
						}
						return want
					}
					got, err := run(ctx, c.token(), prove)
					if !errors.Is(err, want) || got.token() != c.token() {
						t.Fatalf("recovery with refused write = %s, %v; want unchanged %s and %v", got.Handoff.Phase, err, phase, want)
					}
					saved, err := readContinuationSwitch(root, c.Manifest.SessionID)
					if err != nil || !reflect.DeepEqual(saved, c) {
						t.Fatalf("recovery changed frozen metadata: phase=%s, err=%v", saved.Handoff.Phase, err)
					}
					projection := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
					if _, err := os.Stat(projection); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("recovery published a projection: %v", err)
					}
					after, err := os.ReadFile(nativePath)
					if err != nil || !bytes.Equal(before, after) {
						t.Fatal("recovery changed native history", err)
					}
				})
			}
		}
	}
}
