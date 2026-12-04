//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

const continuationPiTestTime = "2026-12-05T00:00:00Z"

func continuationPiTestEntry(id, parent string, message any) map[string]any {
	var ancestor any
	if parent != "" {
		ancestor = parent
	}
	return map[string]any{"type": "message", "id": id, "parentId": ancestor,
		"timestamp": continuationPiTestTime, "message": message}
}

func continuationPiTestMessage(role, text string) map[string]any {
	return map[string]any{"role": role, "content": []map[string]any{{"type": "text", "text": text}}, "stopReason": "stop", "model": "test-model"}
}

func continuationPiImportFixture(t *testing.T, entries ...map[string]any) (*store, continuationNativeBinding, []byte) {
	t.Helper()
	st := &store{dir: t.TempDir()}
	project := t.TempDir()
	binding := continuationNativeBinding{Driver: "pi", Profile: "pi-test-home", Cwd: project,
		NativeSessionID: "native-pi", NativePath: filepath.Join(project, "native.jsonl")}
	if entries == nil {
		entries = []map[string]any{
			continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "原始任务")),
			continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "原生回复")),
		}
	}
	rows := append([]map[string]any{{"type": "session", "version": 3, "id": binding.NativeSessionID,
		"cwd": project, "timestamp": continuationPiTestTime}}, entries...)
	var raw []byte
	for _, row := range rows {
		line, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, append(line, '\n')...)
	}
	if err := os.WriteFile(binding.NativePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return st, binding, raw
}

func TestSessionContinuationPiAdoptRoundTripAndHandoff(t *testing.T) {
	output := "  \n" + strings.Repeat("完整工具输出\n", 30000) + "\n  "
	request := continuationPiTestMessage("user", "原始任务")
	request["content"] = []map[string]any{{"type": "text", "text": "原始任务"}, {"type": "image", "data": "AAEC", "mimeType": "image/png"}}
	call := continuationPiTestMessage("assistant", "")
	call["content"] = []map[string]any{{"type": "thinking", "thinking": "历史推理"},
		{"type": "toolCall", "id": "call1", "name": "bash", "arguments": map[string]any{"command": "read-only-test"}}}
	result := continuationPiTestMessage("toolResult", output)
	result["toolCallId"], result["toolName"] = "call1", "bash"
	st, binding, original := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", request), continuationPiTestEntry("a1", "u1", call),
		continuationPiTestEntry("r1", "a1", result), continuationPiTestEntry("a2", "r1", continuationPiTestMessage("assistant", "原生回复")))
	lease := continuationPiImportLease(t, st, "native-pi", binding)
	m, source, err := st.adoptContinuationPi(context.Background(), "native-pi", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	if m.Revision != 1 || m.Segments[0].FirstTurn != "u1" || m.Segments[0].LastTurn != "u1" || m.Segments[0].Model != "test-model" {
		t.Fatalf("incorrect first segment: %+v", m)
	}
	if err := source.check(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	reopened := &store{dir: st.dir}
	history, err := reopened.readContinuationHistory(context.Background(), m)
	if err != nil || len(history) != 1 {
		t.Fatalf("reopen: %d turns, %v", len(history), err)
	}
	item := history[0]
	if item.Prompt != "原始任务" || item.Final != "原生回复" || len(item.Images) != 1 ||
		!bytes.Equal(item.Images[0].Data, []byte{0, 1, 2}) || item.sourceEntryID != "u1" || item.sourcePrompt != "" || len(item.Steps) != 1 {
		t.Fatalf("projection lost native history: prompt=%q final=%q source=%q wrapper=%q images=%d steps=%d", item.Prompt, item.Final, item.sourceEntryID, item.sourcePrompt, len(item.Images), len(item.Steps))
	}
	step := item.Steps[0]
	if step.Thinking != "历史推理" || len(step.Tools) != 1 {
		t.Fatalf("native reasoning/tools: thinking=%q tools=%d", step.Thinking, len(step.Tools))
	}
	if step.Tools[0].Output != output {
		t.Fatalf("native tool output changed: got %d bytes, want %d", len(step.Tools[0].Output), len(output))
	}
	draft := continuationHandoff{Version: sessionContinuationVersion, SessionID: m.SessionID, ID: "h1", SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 1,
		Phase: continuationPrepared, Target: continuationBackendSelection{Driver: "codex-native", Profile: "codex-home-scope", Cwd: binding.Cwd},
		Request: continuationRequest{TurnID: "next", Text: "继续原任务"}}
	handoff, err := reopened.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil || len(handoff.Sources) != 1 || handoff.Sources[0].NativeTurnID != "u1" || !strings.Contains(handoff.History, "原始任务") {
		t.Fatalf("first handoff has no verified native context: %v", err)
	}
	after, err := os.ReadFile(binding.NativePath)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatal("conversion modified the native transcript")
	}
	if _, _, err := st.adoptContinuationPi(context.Background(), m.SessionID, "s1", binding, lease); err == nil {
		t.Fatal("conversion overwrote an existing logical session")
	}
	assertContinuationPiStagingEmpty(t, st)
}

func TestSessionContinuationPiAdoptFollowsActiveBranch(t *testing.T) {
	st, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "共同任务")),
		continuationPiTestEntry("old", "u1", continuationPiTestMessage("assistant", "旧分支不得复活")),
		continuationPiTestEntry("new", "u1", continuationPiTestMessage("assistant", "当前分支")))
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	history, err := st.readContinuationHistory(context.Background(), m)
	if err != nil || len(history) != 1 || history[0].Final != "当前分支" || len(m.Segments[0].Aliases) != 1 || m.Segments[0].Aliases[0] != binding.NativeSessionID {
		t.Fatalf("active branch import: %d turns, %v", len(history), err)
	}
}

func TestSessionContinuationPiHistoryPreservesTerminalStatus(t *testing.T) {
	for _, reason := range []string{"error", "aborted"} {
		t.Run(reason, func(t *testing.T) {
			reply := continuationPiTestMessage("assistant", "partial response")
			reply["stopReason"] = reason
			_, binding, _ := continuationPiImportFixture(t,
				continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "任务")), continuationPiTestEntry("a1", "u1", reply))
			history, _, err := readContinuationPiHistory(context.Background(), binding)
			want := chat.Failed
			if reason == "aborted" {
				want = chat.Cancelled
			}
			if err != nil || len(history) != 1 || history[0].Status != want {
				t.Fatalf("native status not preserved: %v", err)
			}
		})
	}
}

func continuationPiImportLease(t *testing.T, st *store, id string, binding continuationNativeBinding) *continuationWriterLease {
	t.Helper()
	lease, err := st.acquireContinuationWriter(context.Background(), id, []continuationNativeBinding{binding})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lease.Close() })
	return lease
}

func assertContinuationPiStagingEmpty(t *testing.T, st *store) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(st.dir, "session-continuation-staging"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("conversion left scratch data")
	}
}
