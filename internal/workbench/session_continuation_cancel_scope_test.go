//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionContinuationCancelRechecksDurableEvidence(t *testing.T) {
	for _, stage := range []string{"prepared", "partially-bound", "target-ready"} {
		for _, mode := range []string{"proof-lost", "cancelled", "unchanged"} {
			t.Run(stage+"/"+mode, func(t *testing.T) {
				st, c, segment := continuationSwitchFixture(t)
				nativePath := filepath.Join(t.TempDir(), "target.jsonl")
				segment.Binding.NativePath = nativePath
				if stage != "prepared" {
					if err := os.WriteFile(nativePath, []byte("original native bytes\n"), 0o600); err != nil {
						t.Fatal(err)
					}
					if stage == "target-ready" {
						c = mustBindContinuationSwitch(t, st, c, segment)
					} else {
						var err error
						sessionID := c.Manifest.SessionID
						c, err = st.bindContinuationSwitch(context.Background(), c.token(), segment, func() error {
							m, err := st.readSessionContinuation(sessionID)
							if err != nil {
								return err
							}
							if m.ActiveSegmentID == segment.ID {
								return errContinuationSourceBusy
							}
							return nil
						})
						if !errors.Is(err, errContinuationSourceBusy) {
							t.Fatalf("partial binding fixture = %v", err)
						}
					}
				}
				before := c
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				observed := false
				proof := func(context.Context) error {
					h, err := st.readSessionHandoff(before.Manifest.SessionID, before.Handoff.ID)
					if err != nil {
						return err
					}
					if h.Phase == continuationFailed {
						observed = true
						switch mode {
						case "proof-lost":
							return errContinuationSourceBusy
						case "cancelled":
							cancel()
						}
					}
					return nil
				}
				got, err := st.cancelContinuationSwitch(ctx, before.token(), proof)
				if mode == "unchanged" {
					if err != nil || got.Handoff.Phase != continuationFailed || got.Manifest.PendingHandoffID != "" || got.Manifest.ActiveSegmentID != before.Handoff.SourceSegmentID {
						t.Fatalf("unchanged cancellation = %+v, %v", got, err)
					}
				} else {
					want := errContinuationSourceBusy
					if mode == "cancelled" {
						want = context.Canceled
					}
					if !errors.Is(err, want) || !observed || got.Handoff.Phase != continuationFailed || !reflect.DeepEqual(got.Manifest, before.Manifest) {
						t.Fatalf("cancellation discarded pending without current evidence: phase=%s pending=%q observed=%t err=%v", got.Handoff.Phase, got.Manifest.PendingHandoffID, observed, err)
					}
					assertContinuationSwitchUnchanged(t, st, got)
					other := &store{dir: st.dir}
					if _, err := other.recoverInterruptedContinuationSwitch(context.Background(), before.token(), continuationFixtureSenderStopped); !errors.Is(err, errContinuationConflict) {
						t.Fatalf("old token recovered cancellation: %v", err)
					}
					if _, err := other.recoverInterruptedContinuationSwitch(context.Background(), got.token(), func(context.Context) error { return errContinuationSourceBusy }); !errors.Is(err, errContinuationSourceBusy) {
						t.Fatalf("recovery without current exit proof = %v", err)
					}
					assertContinuationSwitchUnchanged(t, st, got)
					got, err = other.recoverInterruptedContinuationSwitch(context.Background(), got.token(), continuationFixtureSenderStopped)
					if err != nil || got.Manifest.PendingHandoffID != "" || got.Manifest.ActiveSegmentID != before.Handoff.SourceSegmentID {
						t.Fatalf("explicit recovery with fresh proof = %+v, %v", got, err)
					}
				}
				if got.Handoff.Phase != continuationFailed || got.Handoff.Revision != before.Handoff.Revision+1 || got.Handoff.NativeTurnID != "" ||
					!sameContinuationHandoffPayload(got.Handoff, before.Handoff) || !reflect.DeepEqual(got.Manifest.Segments, before.Manifest.Segments) {
					t.Fatalf("cancellation changed frozen request or native bindings: %+v", got)
				}
				m, err := st.readSessionContinuation(got.Manifest.SessionID)
				if err != nil || !reflect.DeepEqual(m, got.Manifest) {
					t.Fatalf("final manifest = %+v, %v", m, err)
				}
				h, err := st.readSessionHandoff(got.Manifest.SessionID, got.Handoff.ID)
				if err != nil || !reflect.DeepEqual(h, got.Handoff) {
					t.Fatalf("final handoff = %+v, %v", h, err)
				}
				raw, err := os.ReadFile(nativePath)
				if stage == "prepared" {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("cancellation created a native target: %v", err)
					}
				} else if err != nil || string(raw) != "original native bytes\n" {
					t.Fatalf("cancellation changed native bytes: %q, %v", raw, err)
				}
			})
		}
	}
}
