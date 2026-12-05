//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

// This is a protocol/native-file substitute, not a CLI or model acceptance test.
func continuationCodeBuddyProjectionFixtureRows(id, cwd, mode string) []map[string]any {
	rows := []map[string]any{
		{"type": "reasoning", "id": "reasoning", "rawContent": "complete private reasoning"},
		{"type": "message", "role": "assistant", "id": "prelude", "content": []map[string]any{{"type": "output_text", "text": "before tool"}}},
		{"type": "function_call", "id": "call", "callId": "tool-1", "name": "read", "arguments": `{"path":"test.txt"}`},
		{"type": "function_call_result", "id": "result", "callId": "tool-1", "status": "completed", "output": "whole tool output"},
		{"type": "message", "role": "assistant", "id": "final", "content": []map[string]any{{"type": "output_text", "text": "answer\n"}, {"type": "output_text", "text": "完整回复"}}, "requestModelId": "native-codebuddy-model"},
		{"type": "acp-terminal-state", "id": "terminal", "requestId": "conversation-request", "rootRequestId": "root-request", "stopReason": "end_turn",
			"providerData": map[string]any{"skipRun": true, "acpTerminalState": true}},
	}
	if strings.HasPrefix(mode, "projection-supplement-") {
		var supplement map[string]any
		switch strings.TrimPrefix(mode, "projection-supplement-") {
		case "text":
			supplement = map[string]any{"title": "Read complete", "content": []map[string]any{{"type": "text", "text": "first\n"}, {"type": "text", "text": "完整正文"}}}
		case "duplicate":
			supplement = map[string]any{"content": "whole tool output"}
		case "empty":
			supplement = map[string]any{}
		case "error":
			supplement = map[string]any{"error": "User declined to enter plan mode"}
		case "large":
			supplement = map[string]any{"content": strings.Repeat("完整补充正文\n", 30000)}
		}
		rows[3]["providerData"] = map[string]any{"toolResult": supplement}
	}
	if mode == "projection-large" {
		rows[3]["output"] = strings.Repeat("\n完整工具输出 ", 30000)
	} else if mode == "projection-error" {
		rows[5]["error"] = map[string]any{"code": "native_failure", "message": "native failure"}
	} else if mode == "projection-cancelled" {
		rows[5]["stopReason"] = "cancelled"
	}
	if strings.HasPrefix(mode, "projection-stop-") {
		rows[5]["stopReason"] = strings.TrimPrefix(mode, "projection-stop-")
	}
	parent := "native-user-entry"
	for i, row := range rows {
		row["sessionId"], row["cwd"], row["timestamp"], row["parentId"] = id, cwd, int64(1796428801000+i*100), parent
		parent = row["id"].(string)
	}
	return rows
}

func continuationCodeBuddyProjectionFixture(t *testing.T, mode string) (*store, continuationSwitch, *continuationCodeBuddyRuntime, string) {
	t.Helper()
	st, ready, run, _, commands := continuationCodeBuddySendFixture(t, mode)
	c, err := run.send(context.Background(), ready.token(), settledContinuationSource(ready.Handoff.Generation))
	if err != nil || c.Handoff.Phase != continuationAccepted {
		t.Fatalf("native receipt = %+v, %v", c.Handoff, err)
	}
	return st, c, run, commands
}

func TestSessionContinuationCodeBuddyProjectionCompletesAndRestores(t *testing.T) {
	for _, mode := range []string{"projection-normal", "projection-large", "projection-error", "projection-cancelled", "projection-stop-max_tokens", "projection-stop-max_turn_requests", "projection-stop-refusal"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, commands := continuationCodeBuddyProjectionFixture(t, mode)
			before, _ := os.ReadFile(run.binding.NativePath)
			got, err := run.complete(context.Background(), c.token())
			if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
				t.Fatalf("completion = %+v, %v", got, err)
			}
			reopened := &store{dir: st.dir}
			m, err := reopened.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.Segments[1].FirstTurn != c.Handoff.Request.TurnID || m.Segments[1].LastTurn != c.Handoff.Request.TurnID || m.Segments[1].Model != "native-codebuddy-model" {
				t.Fatalf("native display references = %+v, %v", m, err)
			}
			history, err := reopened.readContinuationHistory(context.Background(), m)
			if err != nil || len(history) != 1 {
				t.Fatalf("ordinary history = %+v, %v", history, err)
			}
			row := history[0]
			want := chat.Completed
			if mode == "projection-error" {
				want = chat.Failed
				if !strings.Contains(row.Err, "native_failure") || !strings.Contains(row.Err, "native failure") {
					t.Fatal("native terminal error lost")
				}
			} else if mode == "projection-cancelled" {
				want = chat.Cancelled
			}
			if row.Status != want || row.Prompt != c.Handoff.Request.Text || !reflect.DeepEqual(row.Images, c.Handoff.Request.Images) || row.sourcePrompt != "" ||
				row.Final != "answer\n完整回复" || len(row.Steps) != 4 || row.Steps[0].Thinking != "complete private reasoning" || row.Steps[1].Text != "before tool" || row.Tools != 1 ||
				row.continuationSource.NativeTurnID != "native-user-entry" || row.continuationSource.TurnID != c.Handoff.Request.TurnID {
				t.Fatalf("original request, full content or attribution lost: %+v", row)
			}
			tool := row.Steps[2].Tools[0]
			output := "whole tool output"
			if mode == "projection-large" {
				output = strings.Repeat("\n完整工具输出 ", 30000)
			}
			if tool.Output != output || tool.Invocation != `{"path":"test.txt"}` || tool.Status != chat.Completed || tool.DurationMs != 100 {
				t.Fatal("full native tool details lost")
			}
			if _, err := run.complete(context.Background(), c.token()); err == nil {
				t.Fatal("stale completion token reused")
			}
			if _, err := run.send(context.Background(), got.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("completed input replayed")
			}
			after, _ := os.ReadFile(run.binding.NativePath)
			if string(before) != string(after) {
				t.Fatal("projection changed native history")
			}
			log, _ := os.ReadFile(commands)
			if strings.Count(string(log), "session/prompt\n") != 1 || strings.Contains(string(log), "session/load") {
				t.Fatal("projection sent native input")
			}
			for _, binding := range []continuationNativeBinding{c.Manifest.Segments[0].Binding, run.binding} {
				if lease, err := reopened.acquireContinuationWriter(context.Background(), c.Manifest.SessionID, []continuationNativeBinding{binding}); err == nil {
					_ = lease.Close()
					t.Fatal("projection released native writer")
				}
			}
			if mode == "projection-large" {
				path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
				data, _ := os.ReadFile(path)
				var saved continuationProjectionRecord
				if json.Unmarshal(data, &saved) != nil || !saved.External {
					t.Fatal("large complete reply was not blob-backed")
				}
			}
		})
	}
}
