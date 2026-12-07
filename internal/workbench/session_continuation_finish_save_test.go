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

func TestSessionContinuationFinishSaveReturnsDurableState(t *testing.T) {
	for _, path := range []string{"cancel", "recover-failed", "terminal"} {
		for _, exhausted := range []bool{true, false} {
			mode := "unchanged"
			if exhausted {
				mode = "revision-exhausted"
			}
			t.Run(path+"/"+mode, func(t *testing.T) {
				ctx := context.Background()
				st, c, segment := continuationSwitchFixture(t)
				c = mustBindContinuationSwitch(t, st, c, segment)
				if path == "recover-failed" {
					sessionID, handoffID := c.Manifest.SessionID, c.Handoff.ID
					var err error
					c, err = st.cancelContinuationSwitch(ctx, c.token(), func(context.Context) error {
						h, err := st.readSessionHandoff(sessionID, handoffID)
						if err != nil {
							return err
						}
						if h.Phase == continuationFailed {
							return errContinuationSourceBusy
						}
						return nil
					})
					if !errors.Is(err, errContinuationSourceBusy) || c.Handoff.Phase != continuationFailed {
						t.Fatalf("interrupted cancellation fixture = %s, %v", c.Handoff.Phase, err)
					}
				} else if path == "terminal" {
					c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
					c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-receipt")
					// Seed only the durable terminal metadata boundary. This
					// fixture does not assert native completion or process exit.
					locked, root, release, err := st.lockContinuationSwitch(ctx, c.token())
					if err != nil {
						t.Fatal(err)
					}
					h := locked.Handoff
					h.Phase = continuationCompleted
					c.Handoff, err = saveContinuationHandoff(root, h)
					release()
					if err != nil {
						t.Fatal(err)
					}
				}
				if exhausted {
					c.Manifest.Revision = ^uint64(0)
					root, err := st.continuationRoot(false)
					if err != nil {
						t.Fatal(err)
					}
					err = writeContinuationRecord(root, filepath.Join(c.Manifest.SessionID, "manifest.json"), c.Manifest)
					closeErr := root.Close()
					if err != nil || closeErr != nil {
						t.Fatalf("seed manifest revision boundary: %v, %v", err, closeErr)
					}
				}
				before := c
				assertContinuationSwitchUnchanged(t, st, before)
				manifestPath := filepath.Join(st.dir, "session-continuations", before.Manifest.SessionID, "manifest.json")
				manifestBytes, err := os.ReadFile(manifestPath)
				if err != nil {
					t.Fatal(err)
				}
				var got continuationSwitch
				var finishErr error
				switch path {
				case "cancel":
					got, finishErr = st.cancelContinuationSwitch(ctx, before.token(), continuationFixtureSenderStopped)
				case "recover-failed":
					got, finishErr = st.recoverInterruptedContinuationSwitch(ctx, before.token(), continuationFixtureSenderStopped)
				case "terminal":
					locked, root, release, err := st.lockContinuationSwitch(ctx, before.token())
					if err != nil {
						t.Fatal(err)
					}
					got, finishErr = finishContinuationSwitch(root, locked)
					release()
				}
				want := before
				if path == "cancel" {
					want.Handoff.Phase = continuationFailed
					want.Handoff.Revision++
				}
				if !exhausted {
					want.Manifest.Revision++
					want.Manifest.PendingHandoffID = ""
					if path != "terminal" {
						want.Manifest.ActiveSegmentID = before.Handoff.SourceSegmentID
					}
					if finishErr != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("normal finalization = %+v, %v", got, finishErr)
					}
					assertContinuationSwitchUnchanged(t, st, got)
					return
				}
				if finishErr == nil || finishErr.Error() != "continuation revision exhausted" {
					t.Fatalf("finalization did not reach its save rejection: %v", finishErr)
				}
				fresh := &store{dir: st.dir}
				assertContinuationSwitchUnchanged(t, fresh, want)
				afterManifest, err := os.ReadFile(manifestPath)
				if err != nil || !bytes.Equal(afterManifest, manifestBytes) {
					t.Fatalf("rejected finalization changed durable manifest bytes: %v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("failed finalization returned an unsaved manifest: pending=%q want=%q active=%s want=%s",
						got.Manifest.PendingHandoffID, want.Manifest.PendingHandoffID, got.Manifest.ActiveSegmentID, want.Manifest.ActiveSegmentID)
				}
				// Only metadata recovery is exercised; the proof is static
				// because this fixture never launches a native sender.
				retried, err := fresh.recoverInterruptedContinuationSwitch(ctx, got.token(), continuationFixtureSenderStopped)
				if path == "terminal" {
					if !errors.Is(err, errContinuationTerminalEvidence) {
						t.Fatalf("generic recovery finalized terminal metadata: %v", err)
					}
				} else if err == nil || err.Error() != "continuation revision exhausted" {
					t.Fatalf("durable finalization token was lost: %v", err)
				}
				if !reflect.DeepEqual(retried, want) {
					t.Fatal("recovery returned a different durable boundary")
				}
				assertContinuationSwitchUnchanged(t, fresh, want)
			})
		}
	}
}
