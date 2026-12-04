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

func appendContinuationPiProjectionEntries(t *testing.T, path string, entries ...map[string]any) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, entry := range entries {
		entry["timestamp"] = "2026-12-05T00:00:02Z"
		if err := json.NewEncoder(file).Encode(entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Sync(); err != nil {
		t.Fatal(err)
	}
}

func continuationPiProjectionMessage(id, parent, role, stop string, content ...map[string]any) map[string]any {
	return map[string]any{"type": "message", "id": id, "parentId": parent,
		"message": map[string]any{"role": role, "stopReason": stop, "model": "pi-native-model", "content": content}}
}

func continuationPiProjectionFixture(t *testing.T, stop string) (*store, continuationSwitch, *continuationPiRuntime, string) {
	t.Helper()
	st, ready, run, _, commands := continuationPiSendFixture(t, "started")
	c, err := run.send(context.Background(), ready.token(), settledContinuationSource(ready.Handoff.Generation))
	if err != nil || c.Handoff.Phase != continuationAccepted {
		t.Fatalf("receipt = %+v, %v", c.Handoff, err)
	}
	if stop != "" {
		appendContinuationPiProjectionEntries(t, run.binding.NativePath,
			continuationPiProjectionMessage("native-final", "native-user-entry", "assistant", stop,
				map[string]any{"type": "text", "text": "final answer"}))
	}
	return st, c, run, commands
}

func TestSessionContinuationPiProjectionCompletesAndRestoresOriginalRequest(t *testing.T) {
	for _, stop := range []string{"stop", "length", "error", "aborted"} {
		t.Run(stop, func(t *testing.T) {
			st, c, run, commands := continuationPiProjectionFixture(t, "")
			large := strings.Repeat("\n完整工具输出 ", 30000)
			tool := continuationPiProjectionMessage("tool-result", "tool-call", "toolResult", "",
				map[string]any{"type": "text", "text": large}, map[string]any{"type": "image", "data": "AAEC", "mimeType": "image/png"})
			tool["message"].(map[string]any)["toolCallId"] = "tool-1"
			tool["message"].(map[string]any)["toolName"] = "read"
			final := continuationPiProjectionMessage("native-final", "tool-result", "assistant", stop,
				map[string]any{"type": "text", "text": "final answer"})
			final["message"].(map[string]any)["errorMessage"] = "native failure"
			appendContinuationPiProjectionEntries(t, run.binding.NativePath,
				continuationPiProjectionMessage("tool-call", "native-user-entry", "assistant", "toolUse",
					map[string]any{"type": "thinking", "thinking": "private reasoning"},
					map[string]any{"type": "text", "text": "before tool"},
					map[string]any{"type": "toolCall", "id": "tool-1", "name": "read", "arguments": map[string]any{"path": "test.txt"}}), tool, final,
				map[string]any{"type": "custom_message", "id": "visible-note", "parentId": "native-final", "customType": "native-notice", "display": true, "content": "visible note"},
				map[string]any{"type": "custom_message", "id": "hidden-note", "parentId": "visible-note", "customType": "native-context", "display": false, "content": "hidden context"})
			nativeBefore, err := os.ReadFile(run.binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			got, err := run.complete(context.Background(), c.token())
			if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
				t.Fatalf("completion = %+v, %v", got, err)
			}
			reopened := &store{dir: st.dir}
			m, err := reopened.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.Segments[1].FirstTurn != c.Handoff.Request.TurnID || m.Segments[1].LastTurn != "visible-note" || m.Segments[1].Model != "pi-native-model" {
				t.Fatalf("durable references = %+v, %v", m, err)
			}
			history, err := reopened.readContinuationHistory(context.Background(), m)
			if err != nil || len(history) != 2 {
				t.Fatalf("ordinary history = %+v, %v", history, err)
			}
			first := history[0]
			want := chat.Completed
			if stop == "error" {
				want = chat.Failed
			} else if stop == "aborted" {
				want = chat.Cancelled
			}
			if first.Status != want || first.Prompt != c.Handoff.Request.Text || first.sourcePrompt != "" ||
				!reflect.DeepEqual(first.Images, c.Handoff.Request.Images) || first.Final != "final answer" ||
				first.continuationSource.TurnID != c.Handoff.Request.TurnID || first.continuationSource.NativeTurnID != "native-user-entry" {
				t.Fatalf("restored request or attribution changed: %+v", first)
			}
			if len(first.Steps) != 1 || first.Steps[0].Thinking != "private reasoning" || first.Steps[0].Text != "before tool" || first.Tools != 1 ||
				first.Steps[0].Tools[0].Output != large || len(first.Steps[0].Tools[0].Images) != 1 || history[1].Steps[0].Text != "visible note" || !history[1].System {
				t.Fatal("complete native content, tools or notes were lost")
			}
			if stop == "error" && first.Err != "native failure" {
				t.Fatal("native failure reason lost")
			}
			if _, err := run.complete(context.Background(), c.token()); err == nil {
				t.Fatal("stale completion token was reused")
			}
			if _, err := run.send(context.Background(), got.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("completed native request was replayed")
			}
			// The same normalization must hold for future native synchronization.
			synced, _, err := reopened.syncContinuationPi(context.Background(), m.SessionID, m.Revision, run.lease)
			if err != nil || synced.Revision != m.Revision {
				t.Fatalf("completed segment no-op sync = %+v, %v", synced, err)
			}
			after, err := os.ReadFile(run.binding.NativePath)
			if err != nil || string(after) != string(nativeBefore) {
				t.Fatal("completion or sync changed native history")
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "prompt\n") != 1 || strings.Contains(string(log), "resume") {
				t.Fatalf("completion sent native input: %s, %v", log, err)
			}
		})
	}
}

func TestSessionContinuationPiProjectionRemainsUsableForNativeContextAndLaterTurns(t *testing.T) {
	st, c, run, _ := continuationPiProjectionFixture(t, "stop")
	got, err := run.complete(context.Background(), c.token())
	if err != nil {
		t.Fatal(err)
	}
	m := got.Manifest
	boundary := &continuationTurnRef{SegmentID: c.Handoff.TargetSegmentID, TurnID: c.Handoff.Request.TurnID, NativeTurnID: c.Handoff.NativeTurnID}
	history, err := st.readContinuationHistory(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := reconcileContinuationPiContext(context.Background(), m.Segments[1], history, boundary, &got.Handoff)
	if err != nil || len(projected) != 2 || !projected[0].allowedByBoundary || !projected[1].allowedByBoundary {
		t.Fatalf("native context after completion = %+v, %v", projected, err)
	}
	appendContinuationPiProjectionEntries(t, run.binding.NativePath,
		continuationPiProjectionMessage("next-user", "native-final", "user", "", map[string]any{"type": "text", "text": "next question"}),
		continuationPiProjectionMessage("next-final", "next-user", "assistant", "stop", map[string]any{"type": "text", "text": "next answer"}))
	m, _, err = st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, run.lease)
	if err != nil || m.Segments[1].LastTurn != "next-user" {
		t.Fatalf("appended native turn sync = %+v, %v", m, err)
	}
	page, err := st.readContinuationTurns(m.SessionID, m.ActiveSegmentID, continuationProjectionCursor{}, 10)
	if err != nil || len(page.Turns) != 2 || page.Turns[0].ID != c.Handoff.Request.TurnID || page.Turns[1].Prompt != "next question" {
		t.Fatalf("mapped history duplicated or changed: %+v, %v", page, err)
	}
	history, err = st.readContinuationHistory(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reconcileContinuationPiContext(context.Background(), m.Segments[1], history, boundary, &got.Handoff); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(m.SessionID, m.ActiveSegmentID))
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
