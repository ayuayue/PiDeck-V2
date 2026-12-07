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

func TestSessionContinuationRecoverySaveReturnsDurableState(t *testing.T) {
	for _, stage := range []string{"bound-prepared", "sending"} {
		for _, exhausted := range []bool{true, false} {
			name := stage + "/" + map[bool]string{true: "revision-exhausted", false: "unchanged"}[exhausted]
			t.Run(name, func(t *testing.T) {
				st, before, segment := continuationSwitchFixture(t)
				ctx := context.Background()
				if stage == "bound-prepared" {
					var err error
					before, err = st.bindContinuationSwitch(ctx, before.token(), segment, func() error {
						manifest, err := st.readSessionContinuation(before.Manifest.SessionID)
						if err != nil {
							return err
						}
						if manifest.ActiveSegmentID == segment.ID {
							return errContinuationSourceBusy
						}
						return nil
					})
					if !errors.Is(err, errContinuationSourceBusy) || before.Handoff.Phase != continuationPrepared || before.Manifest.ActiveSegmentID != segment.ID {
						t.Fatalf("fixture did not stop after saving the binding: phase=%s err=%v", before.Handoff.Phase, err)
					}
				} else {
					before = mustBindContinuationSwitch(t, st, before, segment)
					before = mustAdvanceContinuationSwitch(t, st, before, continuationSending, "")
				}
				if exhausted {
					// A readable handoff can exhaust its revision before recovery.
					before.Handoff.Revision = ^uint64(0)
					root, err := st.continuationRoot(false)
					if err != nil {
						t.Fatal(err)
					}
					err = writeContinuationRecord(root, filepath.Join(before.Manifest.SessionID, "handoffs", before.Handoff.ID+".json"), before.Handoff)
					closeErr := root.Close()
					if err != nil || closeErr != nil {
						t.Fatalf("seed revision boundary: %v, %v", err, closeErr)
					}
				}
				assertContinuationSwitchUnchanged(t, st, before)
				manifestPath := filepath.Join(st.dir, "session-continuations", before.Manifest.SessionID, "manifest.json")
				handoffPath := filepath.Join(st.dir, "session-continuations", before.Manifest.SessionID, "handoffs", before.Handoff.ID+".json")
				manifestBytes, err := os.ReadFile(manifestPath)
				if err != nil {
					t.Fatal(err)
				}
				handoffBytes, err := os.ReadFile(handoffPath)
				if err != nil {
					t.Fatal(err)
				}
				got, recoveryErr := st.recoverInterruptedContinuationSwitch(ctx, before.token(), continuationFixtureSenderStopped)
				want := before
				if exhausted {
					if recoveryErr == nil || recoveryErr.Error() != "handoff revision exhausted" {
						t.Fatalf("recovery did not reach the save boundary: %v", recoveryErr)
					}
				} else {
					want.Handoff.Phase = continuationTargetReady
					if stage == "sending" {
						want.Handoff.Phase = continuationDeliveryUnknown
					}
					want.Handoff.Revision++
					if recoveryErr != nil {
						t.Fatalf("valid metadata recovery failed: %v", recoveryErr)
					}
				}
				fresh := &store{dir: st.dir}
				assertContinuationSwitchUnchanged(t, fresh, want)
				afterManifest, err := os.ReadFile(manifestPath)
				if err != nil || !bytes.Equal(afterManifest, manifestBytes) {
					t.Fatalf("recovery changed the manifest bytes: %v", err)
				}
				afterHandoff, err := os.ReadFile(handoffPath)
				if err != nil || bytes.Equal(afterHandoff, handoffBytes) != exhausted {
					t.Fatalf("recovery did not preserve its actual handoff write boundary: %v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("recovery returned an unsaved state: phase=%s want=%s revision=%d want=%d err=%v",
						got.Handoff.Phase, want.Handoff.Phase, got.Handoff.Revision, want.Handoff.Revision, recoveryErr)
				}
				if exhausted {
					if _, err := fresh.recoverInterruptedContinuationSwitch(ctx, got.token(), nil); !errors.Is(err, errContinuationSourceBusy) {
						t.Fatalf("failed save bypassed sender proof on reopen: %v", err)
					}
				} else if _, err := fresh.recoverInterruptedContinuationSwitch(ctx, before.token(), continuationFixtureSenderStopped); !errors.Is(err, errContinuationConflict) {
					t.Fatalf("successful recovery accepted the previous token: %v", err)
				}
				// Metadata-only fixtures never launch or resume a native sender.
				again, err := fresh.recoverInterruptedContinuationSwitch(ctx, got.token(), continuationFixtureSenderStopped)
				if !reflect.DeepEqual(again, got) || (exhausted && (err == nil || err.Error() != "handoff revision exhausted")) || (!exhausted && err != nil) {
					t.Fatalf("reopened recovery lost the durable snapshot: phase=%s err=%v", again.Handoff.Phase, err)
				}
				assertContinuationSwitchUnchanged(t, fresh, got)
			})
		}
	}
}
