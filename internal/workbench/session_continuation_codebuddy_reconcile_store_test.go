//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionContinuationCodeBuddyRecoveryRechecksRetirementAndNativeObservation(t *testing.T) {
	for _, mode := range []string{"receipt-proof-lost", "pre-save-proof-lost", "post-save-proof-lost", "receipt-file-changed", "post-save-file-changed"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, _ := continuationCodeBuddyRecoveryFixture(t, "projection-large")
			at, want := 2, continuationDeliveryUnknown
			if mode == "pre-save-proof-lost" {
				at, want = 3, continuationAccepted
			} else if mode == "post-save-proof-lost" || mode == "post-save-file-changed" {
				at, want = 4, continuationAccepted
			}
			checks := 0
			proof := func(ctx context.Context) error {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("retirement check has no deadline")
				}
				checks++
				if checks == at {
					if mode == "receipt-file-changed" || mode == "post-save-file-changed" {
						file, err := os.OpenFile(c.Manifest.Segments[1].Binding.NativePath, os.O_WRONLY|os.O_APPEND, 0600)
						if err != nil {
							return err
						}
						_, err = file.WriteString("{}\n")
						return errors.Join(err, file.Close())
					}
					return errContinuationSourceBusy
				}
				return ctx.Err()
			}
			got, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, proof)
			if err == nil || got.Handoff.Phase != want || got.Manifest.PendingHandoffID == "" || checks != at {
				t.Fatalf("changed proof = %+v, %v, checks=%d", got.Handoff, err, checks)
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			before, readErr := os.ReadFile(path)
			if at != 4 {
				if !errors.Is(readErr, os.ErrNotExist) {
					t.Fatal("failed early check published a snapshot")
				}
				return
			}
			if readErr != nil || len(before) == 0 {
				t.Fatal("post-sync failure lost durable journal evidence")
			}
			m, _ := st.readSessionContinuation(c.Manifest.SessionID)
			if m.Segments[1].FirstTurn != "" {
				t.Fatal("post-sync failure published manifest references")
			}
			if mode == "post-save-proof-lost" {
				done, err := st.reconcileContinuationCodeBuddy(context.Background(), got.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
				if err != nil || done.Handoff.Phase != continuationCompleted {
					t.Fatalf("saved journal recovery = %+v, %v", done.Handoff, err)
				}
				after, _ := os.ReadFile(path)
				if !bytes.Equal(before, after) {
					t.Fatal("recovery rewrote or duplicated the synced snapshot")
				}
			}
		})
	}
}

func TestSessionContinuationCodeBuddyRecoveryPreservesSavedEvidence(t *testing.T) {
	for _, mode := range []string{"saved-journal", "changed-row", "extra-row", "partial-journal", "missing-blob", "unwritable-journal", "completed-pending"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, commands := continuationCodeBuddyRecoveryFixture(t, "projection-large")
			c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-user-entry")
			binding := c.Manifest.Segments[1].Binding
			row, _, _, err := continuationCodeBuddyTerminalProjection(context.Background(), binding, c.Handoff, "")
			if err != nil {
				t.Fatal(err)
			}
			if mode == "changed-row" {
				row.Final = "conflicting saved display"
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if mode == "unwritable-journal" {
				if err := os.MkdirAll(path, 0700); err != nil {
					t.Fatal(err)
				}
			} else if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, row); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "extra-row":
				row.ID = "foreign-row"
				if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, row); err != nil {
					t.Fatal(err)
				}
			case "partial-journal":
				file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, err = file.WriteString("{")
				if err := errors.Join(err, file.Close()); err != nil {
					t.Fatal(err)
				}
			case "missing-blob":
				_, record, err := continuationTurnRecord(c.Manifest.SessionID, c.Handoff.TargetSegmentID, row)
				if err != nil || !record.External {
					t.Fatal("fixture did not produce a blob")
				}
				if err := os.Remove(filepath.Join(st.dir, "session-continuations", continuationBlobPath(c.Manifest.SessionID, record.Hash))); err != nil {
					t.Fatal(err)
				}
			case "completed-pending":
				locked, root, release, err := st.lockContinuationSwitch(context.Background(), c.token())
				if err != nil {
					t.Fatal(err)
				}
				locked.Manifest.Segments[1].FirstTurn, locked.Manifest.Segments[1].LastTurn = row.ID, row.ID
				locked.Manifest.Segments[1].Model = row.Model
				c.Manifest, err = saveContinuationManifest(root, locked.Manifest)
				if err == nil {
					locked.Handoff.Phase = continuationCompleted
					c.Handoff, err = saveContinuationHandoff(root, locked.Handoff)
				}
				release()
				if err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(path)
			got, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
			if mode == "saved-journal" || mode == "completed-pending" {
				if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
					t.Fatalf("metadata recovery = %+v, %v", got, err)
				}
			} else if err == nil || got.Handoff.Phase != continuationAccepted || got.Manifest.PendingHandoffID == "" {
				t.Fatalf("damaged evidence = %+v, %v", got, err)
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("recovery overwrote or duplicated saved evidence")
			}
			if mode == "unwritable-journal" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if _, err := st.reconcileContinuationCodeBuddy(context.Background(), got.token(), lease, plan, stoppedContinuationCodeBuddyFixture); err != nil {
					t.Fatal(err)
				}
			}
			if plan.command.Process != nil {
				t.Fatal("storage recovery launched CodeBuddy")
			}
			if _, err := os.Stat(commands); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("storage recovery issued a native command")
			}
		})
	}
}
