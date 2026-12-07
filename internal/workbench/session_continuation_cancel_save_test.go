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

func TestSessionContinuationCancelSaveReturnsDurableState(t *testing.T) {
	for _, stage := range []string{"prepared", "partially-bound", "target-ready"} {
		for _, exhausted := range []bool{true, false} {
			name := stage + "/" + map[bool]string{true: "revision-exhausted", false: "unchanged"}[exhausted]
			t.Run(name, func(t *testing.T) {
				st, before, segment := continuationSwitchFixture(t)
				ctx := context.Background()
				switch stage {
				case "partially-bound":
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
				case "target-ready":
					before = mustBindContinuationSwitch(t, st, before, segment)
				}
				if exhausted {
					// Seed a readable record; cancellation must encounter the real save guard.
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
				got, cancelErr := st.cancelContinuationSwitch(ctx, before.token(), continuationFixtureSenderStopped)
				want := before
				if exhausted {
					if cancelErr == nil || cancelErr.Error() != "handoff revision exhausted" {
						t.Fatalf("cancellation did not reach the save boundary: %v", cancelErr)
					}
				} else {
					want.Handoff.Phase = continuationFailed
					want.Handoff.Revision++
					want.Manifest.ActiveSegmentID = before.Handoff.SourceSegmentID
					want.Manifest.PendingHandoffID = ""
					want.Manifest.Revision++
					if cancelErr != nil {
						t.Fatalf("valid metadata cancellation failed: %v", cancelErr)
					}
				}
				fresh := &store{dir: st.dir}
				assertContinuationSwitchUnchanged(t, fresh, want)
				afterManifest, err := os.ReadFile(manifestPath)
				if err != nil || bytes.Equal(afterManifest, manifestBytes) != exhausted {
					t.Fatalf("cancellation lost the manifest write boundary: %v", err)
				}
				afterHandoff, err := os.ReadFile(handoffPath)
				if err != nil || bytes.Equal(afterHandoff, handoffBytes) != exhausted {
					t.Fatalf("cancellation lost the handoff write boundary: %v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("cancellation returned an unsaved state: phase=%s want=%s pending=%q err=%v",
						got.Handoff.Phase, want.Handoff.Phase, got.Manifest.PendingHandoffID, cancelErr)
				}
				if exhausted {
					if _, err := fresh.cancelContinuationSwitch(ctx, got.token(), nil); !errors.Is(err, errContinuationSourceBusy) {
						t.Fatalf("failed save bypassed target exit proof on reopen: %v", err)
					}
					// A returned token remains tied to the unsent, durable transaction.
					again, err := fresh.cancelContinuationSwitch(ctx, got.token(), continuationFixtureSenderStopped)
					if err == nil || err.Error() != "handoff revision exhausted" || !reflect.DeepEqual(again, got) {
						t.Fatalf("reopened cancellation lost the durable snapshot: phase=%s err=%v", again.Handoff.Phase, err)
					}
					assertContinuationSwitchUnchanged(t, fresh, got)
				}
			})
		}
	}
}
