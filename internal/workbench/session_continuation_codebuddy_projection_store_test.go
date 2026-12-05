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

func TestSessionContinuationCodeBuddyProjectionRetriesSavedJournal(t *testing.T) {
	st, c, run, commands := continuationCodeBuddyProjectionFixture(t, "projection-large")
	// Inject a failed second native/runtime check after the journal was synced.
	// The manifest and receipt must still describe the last durable accepted state.
	checks := 0
	run.lease.mu.Lock()
	got, err := st.finishContinuationCodeBuddyProjection(context.Background(), c.token(), run.lease, run.binding, run.stopReason, func() error {
		checks++
		if checks == 2 {
			return errors.New("test: interrupted after journal sync")
		}
		return nil
	})
	run.lease.mu.Unlock()
	if err == nil || got.Handoff.Phase != continuationAccepted || checks != 2 {
		t.Fatalf("partial save = %+v, %v, checks=%d", got.Handoff, err, checks)
	}
	path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
	before, err := os.ReadFile(path)
	if err != nil || len(before) == 0 {
		t.Fatal("failed completion did not retain synced snapshot")
	}
	m, err := (&store{dir: st.dir}).readSessionContinuation(c.Manifest.SessionID)
	if err != nil || m.PendingHandoffID != c.Handoff.ID || m.Segments[1].FirstTurn != "" {
		t.Fatal("failed completion cleared pending or invented references")
	}
	done, err := run.complete(context.Background(), got.token())
	if err != nil || done.Manifest.PendingHandoffID != "" || done.Handoff.Phase != continuationCompleted {
		t.Fatalf("saved journal retry = %+v, %v", done, err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("retry rewrote the synced snapshot")
	}
	log, _ := os.ReadFile(commands)
	if bytes.Count(log, []byte("session/prompt\n")) != 1 {
		t.Fatal("storage retry resent input")
	}
}

func TestSessionContinuationCodeBuddyProjectionStorageFailureCanRetry(t *testing.T) {
	st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
	path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := run.complete(context.Background(), c.token()); err == nil {
		t.Fatal("unwritable journal cleared receipt")
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationAccepted {
		t.Fatal("storage failure changed delivery phase")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := run.complete(context.Background(), c.token()); err != nil {
		t.Fatal(err)
	}
}

func TestSessionContinuationCodeBuddyProjectionPreservesDamagedEvidence(t *testing.T) {
	for _, mode := range []string{"changed-row", "extra-row", "partial-journal", "missing-blob"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-large")
			row, _, _, err := continuationCodeBuddyTerminalProjection(context.Background(), run.binding, c.Handoff, run.stopReason)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "changed-row" {
				row.Final = "conflicting content"
			}
			if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, row); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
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
				_ = file.Close()
				if err != nil {
					t.Fatal(err)
				}
			case "missing-blob":
				_, record, err := continuationTurnRecord(c.Manifest.SessionID, c.Handoff.TargetSegmentID, row)
				if err != nil || !record.External {
					t.Fatal("expected a blob-backed fixture")
				}
				if err := os.Remove(filepath.Join(st.dir, "session-continuations", continuationBlobPath(c.Manifest.SessionID, record.Hash))); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(path)
			if _, err := run.complete(context.Background(), c.token()); err == nil {
				t.Fatal("conflicting or incomplete saved evidence was accepted")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("completion overwrote damaged evidence")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted {
				t.Fatal("damaged projection cleared native receipt")
			}
		})
	}
}
