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

	"github.com/nsgo-dev/nsgo/ui/chat"
)

type continuationCodexOutcome struct {
	c      continuationSwitch
	result codexPromptResult
	err    error
}

func continuationCodexEventFrame(method, thread, turnID string, fields map[string]any) map[string]any {
	params := map[string]any{"threadId": thread, "turnId": turnID}
	for key, value := range fields {
		params[key] = value
	}
	return map[string]any{"method": method, "params": params}
}

func TestSessionContinuationCodexProjectionRestoresAttributedTerminalHistory(t *testing.T) {
	for _, mode := range []string{"completed", "failed", "interrupted", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, client, binding, _ := continuationCodexFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			done := make(chan continuationCodexOutcome, 1)
			go func() {
				updated, result, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation))
				done <- continuationCodexOutcome{updated, result, err}
			}()
			waitContinuationCodexAccepted(t, st, c)
			frame := func(method string, fields map[string]any) map[string]any {
				return continuationCodexEventFrame(method, binding.NativeSessionID, "native-turn", fields)
			}
			large := strings.Repeat("完整工具输出\n", 35000)
			events := []any{
				continuationCodexEventFrame("item/agentMessage/delta", "other-thread", "native-turn", map[string]any{"delta": "foreign thread"}),
				continuationCodexEventFrame("item/agentMessage/delta", binding.NativeSessionID, "old-turn", map[string]any{"delta": "foreign turn"}),
				frame("item/reasoning/textDelta", map[string]any{"delta": "private reasoning"}),
				frame("item/agentMessage/delta", map[string]any{"itemId": "first-text", "delta": "before tool"}),
				frame("item/started", map[string]any{"item": map[string]any{"type": "commandExecution", "id": "shell", "command": "test-command"}}),
				frame("item/completed", map[string]any{"item": map[string]any{"type": "commandExecution", "id": "shell", "command": "test-command", "aggregatedOutput": large, "status": "completed"}}),
				frame("item/agentMessage/delta", map[string]any{"itemId": "last-text", "delta": "final answer"}),
				frame("item/completed", map[string]any{"item": map[string]any{"type": "agentMessage", "id": "last-text", "text": "final answer"}}),
				frame("item/started", map[string]any{"item": map[string]any{"type": "commandExecution", "id": "unfinished", "command": "unknown-outcome"}}),
			}
			if err := client.callContext(ctx, "test/events", map[string]any{"events": events}, nil, 4*time.Second); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("live turn was frozen before native completion: %v", err)
			}
			method := "test/finish"
			if mode == "disconnect" {
				method = "test/disconnect"
			}
			_ = client.callContext(ctx, method, nil, nil, time.Second)
			var got continuationCodexOutcome
			select {
			case got = <-done:
			case <-ctx.Done():
				t.Fatal("projection sender did not finish")
			}
			if mode == "disconnect" {
				if got.err == nil || got.c.Handoff.Phase != continuationAccepted {
					t.Fatalf("disconnect lost acceptance: %+v, %v", got.c.Handoff, got.err)
				}
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("disconnected partial turn was frozen: %v", err)
				}
				return
			}
			if got.c.Handoff.Phase != continuationCompleted || (got.err != nil) != (mode == "failed") {
				t.Fatalf("terminal projection: %+v, %v", got.c.Handoff, got.err)
			}
			if _, _, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("completed projection replayed native input")
			}
			reopened := &store{dir: st.dir}
			m, err := reopened.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.PendingHandoffID != "" || m.Segments[len(m.Segments)-1].FirstTurn != c.Handoff.Request.TurnID || m.Segments[len(m.Segments)-1].LastTurn != c.Handoff.Request.TurnID {
				t.Fatalf("terminal references not durable: %+v, %v", m, err)
			}
			history, err := reopened.readContinuationHistory(ctx, m)
			if err != nil || len(history) == 0 {
				t.Fatalf("ordinary history restore: %v", err)
			}
			restored := history[len(history)-1]
			wantStatus := chat.Completed
			if mode == "failed" {
				wantStatus = chat.Failed
			} else if mode == "interrupted" {
				wantStatus = chat.Cancelled
			}
			if restored.Status != wantStatus || restored.Prompt != c.Handoff.Request.Text || strings.Contains(restored.Prompt, c.Handoff.History) || restored.Final != "final answer" ||
				restored.continuationSource.NativeTurnID != "native-turn" || restored.continuationSource.SegmentID != c.Handoff.TargetSegmentID || restored.Tools != 2 || len(restored.Images) != 1 || string(restored.Images[0].Data) != string(c.Handoff.Request.Images[0].Data) {
				t.Fatalf("restored attribution or original request changed: %+v", restored)
			}
			if len(restored.Steps) != 3 || restored.Steps[0].Text != "before tool" || restored.Steps[0].Thinking != "private reasoning" ||
				restored.Steps[1].TextAt != 1 || restored.Steps[1].Tools[0].Output != large || restored.Steps[1].Tools[0].Status != chat.Completed ||
				restored.Steps[2].Tools[0].Status != chat.Running {
				t.Fatal("ordered text, complete tool output or unknown tool outcome changed")
			}
			page, err := reopened.readContinuationTurns(m.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, continuationPageTurns)
			if err != nil || len(page.Turns) != 1 {
				t.Fatalf("native turn duplicated: %d, %v", len(page.Turns), err)
			}
		})
	}
}

func TestSessionContinuationCodexProjectionHandlesCompletionBeforeAcknowledgement(t *testing.T) {
	st, c, lease, client, binding, _ := continuationCodexFixture(t, "projection-early")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	got, result, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation))
	if err != nil || !result.Terminal || got.Handoff.Phase != continuationCompleted {
		t.Fatalf("early completion: %+v, %v", got, err)
	}
	page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 2)
	if err != nil || len(page.Turns) != 1 || page.Turns[0].Final != "early answer" {
		t.Fatalf("unconfirmed foreign or post-terminal text leaked: %+v, %v", page.Turns, err)
	}
}

func TestSessionContinuationCodexProjectionFailureKeepsAcceptedAndNeverReplays(t *testing.T) {
	st, c, lease, client, binding, _ := continuationCodexFixture(t, "projection-early")
	path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	got, result, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation))
	if err == nil || !result.Terminal || got.Handoff.Phase != continuationAccepted || got.Manifest.PendingHandoffID == "" {
		t.Fatalf("projection failure forgot the consumed request: %+v, %v", got, err)
	}
	if _, _, err := st.sendContinuationCodex(ctx, got.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation)); err == nil {
		t.Fatal("projection failure replayed native input")
	}
}
