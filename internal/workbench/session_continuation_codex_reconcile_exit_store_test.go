//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationCodexRecoveryExitProofGuardsDurablePublication(t *testing.T) {
	for _, stopAt := range []int{1, 2, 3, 4} {
		t.Run([]string{"", "before-journal", "after-journal", "after-refs", "before-clear"}[stopAt], func(t *testing.T) {
			st, c, lease, plan, path, packet := continuationCodexRecoveryFixture(t)
			c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "recover-turn")
			snapshot, err := continuationCodexHistoryProjection(c, codexTurn{ID: "recover-turn", Status: "completed",
				Items: []codexItem{{ID: "answer", Type: "agentMessage", Text: "frozen event answer"}}})
			if err != nil {
				t.Fatal(err)
			}
			snapshot.Model = "original-event-model"
			checks := 0
			check := func() error {
				checks++
				if checks == stopAt {
					return errContinuationSourceBusy
				}
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			lease.mu.Lock()
			got, err := st.finishContinuationCodexProjectionWithCheck(ctx, c.token(), lease, snapshot, check)
			lease.mu.Unlock()
			if !errors.Is(err, errContinuationSourceBusy) || got.Manifest.PendingHandoffID == "" {
				t.Fatalf("lost exit proof published completion: phase=%s, err=%v", got.Handoff.Phase, err)
			}
			want := continuationAccepted
			if stopAt == 4 {
				want = continuationCompleted
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != want {
				t.Fatalf("durable phase=%s, want %s, err=%v", h.Phase, want, err)
			}
			manifest, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || manifest.PendingHandoffID != c.Handoff.ID || (manifest.Segments[1].FirstTurn != "") != (stopAt >= 3) {
				t.Fatalf("lost proof changed published refs: manifest=%+v, err=%v", manifest, err)
			}
			journal := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			before, err := os.ReadFile(journal)
			if stopAt == 1 {
				if !os.IsNotExist(err) {
					t.Fatalf("unproven sender wrote journal: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path + ".log"); !os.IsNotExist(err) {
				t.Fatal("saving a snapshot started a native command")
			}
			// A fresh, explicitly proven recovery may repair metadata. If a
			// journal was synced already it must preserve the event snapshot.
			run, repaired, err := st.reconcileContinuationCodex(ctx, got.token(), lease, plan, stoppedContinuationCodexFixture)
			cleanupContinuationCodexRuntime(t, run)
			if err != nil || repaired.Handoff.Phase != continuationCompleted || repaired.Manifest.PendingHandoffID != "" {
				t.Fatalf("proven recovery did not finish metadata: phase=%s, err=%v", repaired.Handoff.Phase, err)
			}
			if stopAt > 1 {
				after, err := os.ReadFile(journal)
				if err != nil || string(after) != string(before) {
					t.Fatal("repair replaced the synced event snapshot")
				}
			}
			history, err := (&store{dir: st.dir}).readContinuationHistory(ctx, repaired.Manifest)
			if err != nil || len(history) == 0 {
				t.Fatalf("ordinary reopen failed: %v", err)
			}
			if stopAt > 1 && (history[len(history)-1].Final != snapshot.Final || history[len(history)-1].Model != snapshot.Model) {
				t.Fatal("ordinary reopen lost the frozen event snapshot")
			}
			log, err := os.ReadFile(path + ".log")
			if err != nil || strings.Contains(string(log), "turn/start") || strings.Contains(string(log), "thread/resume") || strings.Contains(string(log), "thread/start") {
				t.Fatalf("metadata repair sent native input: %s, err=%v", log, err)
			}
			raw, err := os.ReadFile(packet.Thread["path"])
			if err != nil || string(raw) != "native file stays unchanged\n" {
				t.Fatal("metadata repair rewrote native history")
			}
			lease.mu.Lock()
			err = lease.validate(st, repaired)
			lease.mu.Unlock()
			if err != nil {
				t.Fatal("recovery released its writer", err)
			}
		})
	}
}

func TestSessionContinuationCodexRecoveryCompletedPendingRequiresFrozenEvidence(t *testing.T) {
	for _, mode := range []string{"missing-journal", "missing-refs", "unfinished-native"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, path, packet := continuationCodexRecoveryFixture(t)
			c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "recover-turn")
			snapshot, err := continuationCodexHistoryProjection(c, codexTurn{ID: "recover-turn", Status: "completed",
				Items: []codexItem{{ID: "answer", Type: "agentMessage", Text: "frozen answer"}}})
			if err != nil {
				t.Fatal(err)
			}
			checks := 0
			lease.mu.Lock()
			c, err = st.finishContinuationCodexProjectionWithCheck(context.Background(), c.token(), lease, snapshot, func() error {
				checks++
				if checks == 4 {
					return errContinuationSourceBusy
				}
				return nil
			})
			lease.mu.Unlock()
			if !errors.Is(err, errContinuationSourceBusy) || c.Handoff.Phase != continuationCompleted {
				t.Fatalf("could not arrange completed pending fixture: %v", err)
			}
			journal := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			before, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "missing-journal":
				if err := os.Remove(journal); err != nil {
					t.Fatal(err)
				}
			case "missing-refs":
				c.Manifest.Segments[1].FirstTurn, c.Manifest.Segments[1].LastTurn = "", ""
				c.Manifest, err = st.saveSessionContinuation(c.Manifest)
				if err != nil {
					t.Fatal(err)
				}
			case "unfinished-native":
				packet.Pages[1][0]["status"] = "inProgress"
				writeContinuationRecoveryPacket(t, path, packet)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			run, got, err := st.reconcileContinuationCodex(ctx, c.token(), lease, plan, stoppedContinuationCodexFixture)
			cleanupContinuationCodexRuntime(t, run)
			if err == nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != c.Handoff.ID {
				t.Fatalf("unproven completed handoff cleared pending: phase=%s, err=%v", got.Handoff.Phase, err)
			}
			after, err := os.ReadFile(journal)
			if mode == "missing-journal" {
				if !os.IsNotExist(err) {
					t.Fatal("recovery rebuilt a lost completed snapshot")
				}
			} else if err != nil || string(before) != string(after) {
				t.Fatal("rejected recovery replaced its snapshot")
			}
		})
	}
}
