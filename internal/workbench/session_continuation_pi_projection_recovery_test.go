//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func continuationPiProjectionJournal(t *testing.T, st *store, c continuationSwitch) []byte {
	t.Helper()
	path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSessionContinuationPiProjectionResumesStorageWithoutNativeReplay(t *testing.T) {
	for _, stage := range []string{"journal-saved", "manifest-saved", "completed-saved", "blob-conflict"} {
		t.Run(stage, func(t *testing.T) {
			st, c, run, commands := continuationPiProjectionFixture(t, "stop")
			if stage == "blob-conflict" {
				appendContinuationPiProjectionEntries(t, run.binding.NativePath,
					map[string]any{"type": "custom_message", "id": "large-note", "parentId": "native-final", "customType": "visible", "display": true, "content": strings.Repeat("complete native note\n", 25000)})
			}
			turns, _, err := continuationPiTerminalProjection(context.Background(), run.binding, c.Handoff)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "blob-conflict" {
				_, record, err := continuationTurnRecord(c.Manifest.SessionID, c.Handoff.TargetSegmentID, turns[1])
				if err != nil || !record.External {
					t.Fatal("fixture did not require an external blob")
				}
				blob := filepath.Join(st.dir, "session-continuations", continuationBlobPath(c.Manifest.SessionID, record.Hash))
				if err := os.MkdirAll(filepath.Dir(blob), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(blob, []byte("conflicting test blob"), 0600); err != nil {
					t.Fatal(err)
				}
				failed, err := run.complete(context.Background(), c.token())
				if err == nil || failed.Handoff.Phase != continuationAccepted || failed.Manifest.Revision != c.Manifest.Revision {
					t.Fatalf("append failure published completion = %+v, %v", failed, err)
				}
				page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 10)
				if err != nil || len(page.Turns) != 1 || page.Turns[0].ID != c.Handoff.Request.TurnID {
					t.Fatalf("durable first row was lost: %+v, %v", page, err)
				}
				// Remove only this test's corrupt artifact; production never
				// deletes or rewrites a conflicting saved blob automatically.
				if err := os.Remove(blob); err != nil {
					t.Fatal(err)
				}
			} else {
				// Simulate an interruption after each durable storage stage.
				for _, turn := range turns {
					if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, turn); err != nil {
						t.Fatal(err)
					}
				}
				if stage != "journal-saved" {
					m := c.Manifest
					m.Segments[1].FirstTurn, m.Segments[1].LastTurn = turns[0].ID, turns[len(turns)-1].ID
					m.Segments[1].Model = turns[0].Model
					c.Manifest, err = st.saveSessionContinuation(m)
					if err != nil {
						t.Fatal(err)
					}
				}
				if stage == "completed-saved" {
					h := c.Handoff
					h.Phase = continuationCompleted
					c.Handoff, err = st.saveSessionHandoff(h)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			before := continuationPiProjectionJournal(t, st, c)
			run.store = &store{dir: st.dir}
			got, err := run.complete(context.Background(), c.token())
			if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
				t.Fatalf("storage retry = %+v, %v", got, err)
			}
			after := continuationPiProjectionJournal(t, st, c)
			if !bytes.HasPrefix(after, before) || (stage != "blob-conflict" && !bytes.Equal(before, after)) {
				t.Fatal("storage retry rewrote the committed journal prefix")
			}
			page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 10)
			if err != nil || len(page.Turns) != len(turns) {
				t.Fatalf("storage retry duplicated/lost rows: %+v, %v", page, err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "prompt\n") != 1 {
				t.Fatal("storage retry replayed native input")
			}
		})
	}
}

func TestSessionContinuationPiProjectionRechecksNativeBeforePublication(t *testing.T) {
	st, c, run, _ := continuationPiProjectionFixture(t, "stop")
	checks := 0
	run.lease.mu.Lock()
	failed, err := st.finishContinuationPiProjection(context.Background(), c.token(), run.lease, run.binding, func() error {
		checks++
		if checks == 2 {
			appendContinuationPiProjectionEntries(t, run.binding.NativePath,
				map[string]any{"type": "custom_message", "id": "late-native-context", "parentId": "native-final", "customType": "late", "display": false, "content": "arrived during save"})
		}
		return nil
	})
	run.lease.mu.Unlock()
	if err == nil || failed.Handoff.Phase != continuationAccepted || failed.Manifest.Revision != c.Manifest.Revision {
		t.Fatalf("native change published completion = %+v, %v", failed, err)
	}
	before := continuationPiProjectionJournal(t, st, c)
	got, err := run.complete(context.Background(), c.token())
	if err != nil || got.Handoff.Phase != continuationCompleted || !bytes.Equal(before, continuationPiProjectionJournal(t, st, got)) {
		t.Fatalf("fresh observation did not finish the same journal = %+v, %v", got, err)
	}
}

func TestSessionContinuationPiProjectionDoesNotRepairDamagedSavedEvidence(t *testing.T) {
	for _, mode := range []string{"changed-row", "partial-journal", "missing-blob"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _ := continuationPiProjectionFixture(t, "stop")
			if mode == "missing-blob" {
				appendContinuationPiProjectionEntries(t, run.binding.NativePath,
					map[string]any{"type": "custom_message", "id": "large", "parentId": "native-final", "customType": "note", "display": true, "content": strings.Repeat("large\n", 60000)})
			}
			turns, _, err := continuationPiTerminalProjection(context.Background(), run.binding, c.Handoff)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "changed-row" {
				turns[0].Final = "conflicting saved final"
			}
			for _, row := range turns {
				if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, row); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "partial-journal" {
				path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
				file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, err = file.WriteString("{")
				_ = file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if mode == "missing-blob" {
				_, record, err := continuationTurnRecord(c.Manifest.SessionID, c.Handoff.TargetSegmentID, turns[1])
				if err != nil || !record.External {
					t.Fatal("fixture did not save an external blob")
				}
				path := filepath.Join(st.dir, "session-continuations", continuationBlobPath(c.Manifest.SessionID, record.Hash))
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			before := continuationPiProjectionJournal(t, st, c)
			if _, err := run.complete(context.Background(), c.token()); err == nil || !bytes.Equal(before, continuationPiProjectionJournal(t, st, c)) {
				t.Fatal("completion repaired/overwrote damaged saved evidence")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted {
				t.Fatal("damaged projection cleared accepted receipt")
			}
		})
	}
}
