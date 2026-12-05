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

func TestSessionContinuationPiRecoveryResumesDurableStorageStages(t *testing.T) {
	for _, stage := range []string{"journal-saved", "manifest-saved", "completed-saved", "changed-row", "partial-journal", "missing-blob"} {
		t.Run(stage, func(t *testing.T) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-user-entry")
			binding := c.Manifest.Segments[1].Binding
			appendContinuationPiProjectionEntries(t, binding.NativePath,
				continuationPiProjectionMessage("native-final", "native-user-entry", "assistant", "stop", map[string]any{"type": "text", "text": "complete reply"}),
				map[string]any{"type": "custom_message", "id": "large-note", "parentId": "native-final", "customType": "notice", "display": true, "content": strings.Repeat("native note\n", 30000)})
			turns, _, err := continuationPiTerminalProjection(context.Background(), binding, c.Handoff)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "changed-row" {
				turns[0].Final = "different saved reply"
			}
			for _, row := range turns {
				if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, row); err != nil {
					t.Fatal(err)
				}
			}
			if stage == "manifest-saved" || stage == "completed-saved" {
				m := c.Manifest
				m.Segments[1].FirstTurn, m.Segments[1].LastTurn = turns[0].ID, turns[1].ID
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
			if stage == "partial-journal" {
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
			if stage == "missing-blob" {
				_, record, err := continuationTurnRecord(c.Manifest.SessionID, c.Handoff.TargetSegmentID, turns[1])
				if err != nil || !record.External {
					t.Fatal("fixture did not create a large snapshot blob")
				}
				if err := os.Remove(filepath.Join(st.dir, "session-continuations", continuationBlobPath(c.Manifest.SessionID, record.Hash))); err != nil {
					t.Fatal(err)
				}
			}
			before := continuationPiProjectionJournal(t, st, c)
			st = &store{dir: st.dir}
			got, err := st.reconcileContinuationPi(context.Background(), c.token(), lease, plan, stoppedContinuationPiFixture)
			if !bytes.Equal(before, continuationPiProjectionJournal(t, st, c)) {
				t.Fatal("offline recovery changed the saved journal")
			}
			bad := stage == "changed-row" || stage == "partial-journal" || stage == "missing-blob"
			if bad {
				if err == nil || got.Handoff.Phase != continuationAccepted || got.Manifest.PendingHandoffID == "" || got.Manifest.Revision != c.Manifest.Revision {
					t.Fatalf("damaged saved evidence = %+v, %v", got, err)
				}
				return
			}
			if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
				t.Fatalf("offline storage resume = %+v, %v", got, err)
			}
			page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 10)
			if err != nil || len(page.Turns) != 2 {
				t.Fatal("offline storage resume duplicated or lost rows")
			}
		})
	}
}
