//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionContinuationCodexRecoveryRejectsUnprovenHistory(t *testing.T) {
	for _, mode := range []string{"missing", "request", "image", "duplicate-match", "duplicate-id", "cursor-loop", "summary", "cwd", "thread", "path", "disconnect", "unknown-item", "unknown-tool", "unfinished-tool", "unknown-status", "ack-mismatch", "cancelled", "stale", "closed-writer", "wrong-profile"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, path, packet := continuationCodexRecoveryFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			native := packet.Pages[1][0]
			token := c.token()
			switch mode {
			case "missing":
				packet.Pages = nil
			case "request":
				native["items"] = []any{map[string]any{"type": "userMessage", "content": []any{map[string]string{"type": "text", "text": "unrelated"}}}}
			case "image":
				items := native["items"].([]any)
				content := items[0].(map[string]any)["content"].([]map[string]any)
				content[1]["url"] = "data:image/png;base64,DIFFERENT"
			case "duplicate-match":
				second := map[string]any{}
				for k, v := range native {
					second[k] = v
				}
				second["id"] = "second-native-turn"
				packet.Pages = append(packet.Pages, []map[string]any{second})
			case "duplicate-id":
				packet.Pages = append(packet.Pages, []map[string]any{native})
			case "cursor-loop", "disconnect":
				packet.Mode = mode
			case "summary":
				native["itemsView"] = "summary"
			case "cwd":
				packet.Thread["cwd"] = t.TempDir()
			case "thread":
				packet.Thread["id"] = "another-thread"
			case "path":
				packet.Thread["path"] = filepath.Join(plan.home, "another.jsonl")
			case "unknown-item":
				native["items"] = append(native["items"].([]any), map[string]string{"id": "future", "type": "futureTool"})
			case "unknown-tool", "unfinished-tool":
				status := "futureStatus"
				if mode == "unfinished-tool" {
					status = "inProgress"
				}
				native["items"].([]any)[2].(map[string]any)["status"] = status
			case "unknown-status":
				native["status"] = "futureStatus"
			case "ack-mismatch":
				c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "other-confirmed-turn")
				token = c.token()
			case "cancelled":
				cancel()
			case "stale":
				token.ManifestRevision++
			case "closed-writer":
				lease.Close()
			case "wrong-profile":
				plan.selection.Profile += "different"
			}
			writeContinuationRecoveryPacket(t, path, packet)
			run, _, err := st.reconcileContinuationCodex(ctx, token, lease, plan, stoppedContinuationCodexFixture)
			cleanupContinuationCodexRuntime(t, run)
			if err == nil {
				t.Fatal("unproven recovery was accepted")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := continuationDeliveryUnknown
			switch mode {
			case "unknown-item", "unknown-tool", "unfinished-tool", "ack-mismatch":
				want = continuationAccepted
			case "cancelled", "stale", "closed-writer", "wrong-profile":
				want = continuationSending
			}
			if h.Phase != want {
				t.Fatalf("phase=%s, want %s", h.Phase, want)
			}
			if _, err := os.Stat(filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))); !os.IsNotExist(err) {
				t.Fatalf("unproven history wrote a projection: %v", err)
			}
		})
	}
}

func TestSessionContinuationCodexRecoveryRepairsFrozenSnapshotWithoutChangingIt(t *testing.T) {
	for _, savedRefs := range []bool{false, true} {
		t.Run(map[bool]string{false: "after-journal", true: "after-manifest"}[savedRefs], func(t *testing.T) {
			st, c, lease, plan, _, packet := continuationCodexRecoveryFixture(t)
			c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "recover-turn")
			native := codexTurn{ID: "recover-turn", Status: "completed", Items: []codexItem{{ID: "reply", Type: "agentMessage", Text: "original streaming answer"}}}
			snapshot, err := continuationCodexHistoryProjection(c, native)
			if err != nil {
				t.Fatal(err)
			}
			snapshot.Model = "model-known-by-original-event-owner"
			if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, snapshot); err != nil {
				t.Fatal(err)
			}
			if savedRefs {
				c.Manifest.Segments[1].FirstTurn, c.Manifest.Segments[1].LastTurn = snapshot.ID, snapshot.ID
				c.Manifest, err = st.saveSessionContinuation(c.Manifest)
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			run, got, err := st.reconcileContinuationCodex(ctx, c.token(), lease, plan, stoppedContinuationCodexFixture)
			cleanupContinuationCodexRuntime(t, run)
			if err != nil || got.Handoff.Phase != continuationCompleted {
				t.Fatalf("recovery phase=%s, %v", got.Handoff.Phase, err)
			}
			page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 2)
			if err != nil || len(page.Turns) != 1 || page.Turns[0].Model != snapshot.Model || page.Turns[0].Final != snapshot.Final {
				t.Fatal("recovery replaced a frozen event snapshot")
			}
			if _, err := os.Stat(packet.Thread["path"]); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSessionContinuationCodexRecoveryProjectionWriteFailureRetainsAcceptance(t *testing.T) {
	st, c, lease, plan, _, _ := continuationCodexRecoveryFixture(t)
	path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run, got, err := st.reconcileContinuationCodex(ctx, c.token(), lease, plan, stoppedContinuationCodexFixture)
	cleanupContinuationCodexRuntime(t, run)
	if err == nil || got.Handoff.Phase != continuationAccepted || got.Handoff.NativeTurnID != "recover-turn" || got.Manifest.PendingHandoffID == "" {
		t.Fatalf("lost acceptance after projection failure: phase=%s, %v", got.Handoff.Phase, err)
	}
}
