//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestDelegationStructuredNoticesKeepReplayOrder(t *testing.T) {
	for _, count := range []int{0, 1, 64} {
		t.Run(fmt.Sprintf("notices=%d", count), func(t *testing.T) {
			run := toolRun{CallID: "dispatch", Name: "subagent", Action: "子代理", Status: chat.Completed,
				Output: "Async: reviewer [job-1]", Subagent: &piSubagentInfo{AsyncID: "job-1"}}
			turns := []turn{
				{ID: "before", Steps: []turnStep{{Text: "before dispatch", Subagents: []piSubagentNotice{{
					RunID: "job-1", Status: "failed", SessionLabel: "session file", SessionValue: "/fixture/first.jsonl",
				}}}}},
				{ID: "source", Steps: []turnStep{{Tools: []toolRun{run}}}},
			}
			wantState, wantOutput, wantFile := "失败", "before dispatch", "/fixture/first.jsonl"
			for i := 0; i < count; i++ {
				wantState, wantOutput, wantFile = "已完成", fmt.Sprintf("final result %d", i), fmt.Sprintf("/fixture/result-%d.jsonl", i)
				turns = append(turns, turn{ID: fmt.Sprint(i), Steps: []turnStep{
					{Text: "earlier result", Subagents: []piSubagentNotice{{RunID: "job-1", Status: "failed"}}},
					{Text: "ordinary", Tools: []toolRun{{Name: "read", Action: "读取"}}},
					{Text: wantOutput, Subagents: []piSubagentNotice{
						{RunID: "unknown", Status: "failed"},
						{RunID: "job-1", Status: "completed", SessionLabel: "session file", SessionValue: wantFile},
					}},
				}})
			}
			// Structured replay runs after all text notices and stale live receipts.
			turns = append(turns, turn{ID: "text notice", Prompt: "[acp_delegate FAILED] runId `job-1`"})
			entries := delegations(turns, []toolRun{run})
			if len(entries) != 1 {
				t.Fatalf("got %d entries, want 1", len(entries))
			}
			got := entries[0]
			if got.CallID != "dispatch" || got.turnID != "source" || got.state != wantState || got.Output != wantOutput || got.sessionFile != wantFile {
				t.Fatalf("entry = %+v; want source, state %q, output %q, session file %q", got, wantState, wantOutput, wantFile)
			}
		})
	}
}

// Dense structured notices exercise the replay path, separate from the
// unchanged dense-v1 completed/background fixture and its locked hashes.
func BenchmarkStructuredDelegationProjection(b *testing.B) {
	for _, count := range []int{500, 5_000} {
		b.Run(fmt.Sprintf("turns=%d", count), func(b *testing.B) {
			turns := denseDelegationFixture(count, false)
			for i := range turns {
				id := fmt.Sprintf("worker-%06d", i)
				run := &turns[i].Steps[0].Tools[0]
				run.Name, run.Subagent = "subagent", &piSubagentInfo{AsyncID: id}
				turns[i].Steps = append(turns[i].Steps, turnStep{Text: "structured result", Subagents: []piSubagentNotice{{RunID: id, Status: "completed"}}})
			}
			snapshot := snapshotRemoteTranscript(turns, 0)
			entries := snapshot.delegations(nil)
			if len(entries) != count {
				b.Fatalf("got %d tasks, want %d", len(entries), count)
			}
			for i, entry := range entries {
				if entry.Turn != i || entry.State != "completed" || entry.ID != fmt.Sprintf("call-%06d", i) {
					b.Fatalf("task %d = %+v", i, entry)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				remotePerformanceSink = snapshot.delegations(nil)
			}
		})
	}
}
