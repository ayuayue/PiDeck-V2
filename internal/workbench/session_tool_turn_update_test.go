//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

func TestToolUpdatePreservesSelectionAndProjection(t *testing.T) {
	for _, name := range []string{"tail", "historical duplicate turn ID", "duplicate calls", "live precedence", "missing", "empty history", "empty call ID", "uncached"} {
		t.Run(name, func(t *testing.T) {
			a, _ := remoteReadsFixture(t)
			s := a.makeSession(sessionMeta{ID: name}, target{})
			history := remotePerformanceFixture(45)
			last := len(history) - 1
			callID := "selected"
			if name == "empty call ID" {
				callID = ""
			}
			tool := toolRun{CallID: callID, Name: "Agent", Action: "子代理", Detail: "retained", Status: chat.Running, Output: "before"}
			selectedTurn, selectedStep := last, 0
			history[last].Steps[0].Tools = []toolRun{tool}
			switch name {
			case "historical duplicate turn ID":
				selectedTurn = 0
				history[last].ID = history[0].ID
				history[last].Steps[0].Tools = nil
				history[0].Steps[0].Tools = []toolRun{tool}
			case "duplicate calls":
				history[last].ID = history[0].ID
				history[0].Steps[0].Tools = []toolRun{tool}
				history[last].Steps = append(history[last].Steps, turnStep{Tools: []toolRun{tool, tool}})
				selectedStep = 1
			case "live precedence":
				s.liveTools.Set([]toolRun{tool, tool})
			case "missing":
				callID = "absent"
			case "empty history":
				history = nil
			}
			s.turns.Set(history)
			var old remoteTranscriptSnapshot
			if name != "uncached" {
				old = s.turns.remoteSnapshot(0)
			}
			cache := s.turns.remote
			oldMessages, _, _ := old.messages()
			oldDelegations := old.delegations(nil)
			want := cloneTranscriptTurns(history)
			found := name != "missing" && name != "empty history"
			if found && name != "live precedence" {
				current := &want[selectedTurn].Steps[selectedStep].Tools[0]
				current.Output, current.Status, current.IsError, current.DurationMs = "updated", chat.Failed, true, 17
			}
			reads := 0
			memo := core.NewMemo(a.cx, func() int { reads++; return len(s.turns.Get()) })
			got := a.updateTool(s, toolRun{CallID: callID, Output: "updated", Status: chat.Failed, IsError: true, DurationMs: 17})
			memo.Get()
			wantReads := 2
			if name == "live precedence" {
				wantReads = 1
				live := s.liveTools.GetUntracked()
				if live[0].Output != "updated" || live[0].Status != chat.Failed || live[1].Output != "before" {
					t.Fatal("live lookup did not update only its first matching call")
				}
			}
			if got != found || reads != wantReads || !reflect.DeepEqual(s.turns.GetUntracked(), want) {
				t.Fatalf("selection, merge or notifications changed: found=%v want=%v reads=%d want=%d", got, found, reads, wantReads)
			}
			switch name {
			case "tail", "duplicate calls", "empty call ID":
				if s.turns.remote != cache || !s.turns.remoteTailDirty {
					t.Fatal("tail tool update did not defer incremental capture")
				}
			case "live precedence":
				if s.turns.remote != cache || s.turns.remoteTailDirty {
					t.Fatal("live-only update changed the history projection")
				}
			default:
				if s.turns.remote != nil {
					t.Fatal("historical, missing or uncached update retained a partial history projection")
				}
			}
			for _, before := range []int{0, 25} {
				snapshot := s.turns.remoteSnapshot(before)
				messages, cursor, truncated := snapshot.messages()
				wantMessages, wantCursor, wantTruncated := remoteMessages(want, before)
				if !reflect.DeepEqual(messages, wantMessages) || cursor != wantCursor || truncated != wantTruncated ||
					!reflect.DeepEqual(snapshot.delegations(nil), remoteDelegations(want, nil)) {
					t.Fatal("tool update differs from full-history projection")
				}
			}
			messages, _, _ := old.messages()
			if !reflect.DeepEqual(messages, oldMessages) || !reflect.DeepEqual(old.delegations(nil), oldDelegations) {
				t.Fatal("tool update changed an in-flight snapshot")
			}
		})
	}
}

func TestRemoteTranscriptToolTargetedUpdates(t *testing.T) {
	a, serve := remoteReadsFixture(t)
	a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
	s := a.makeSession(sessionMeta{ID: "tool-targeted"}, target{})
	s.loaded.Set(true)
	history := remotePerformanceFixture(45)
	last := len(history) - 1
	history[last].Steps[0].Tools = []toolRun{{CallID: "task", Name: "Agent", Action: "子代理", Status: chat.Running}}
	s.turns.Set(history)
	read := func() {
		t.Helper()
		for _, before := range []int{0, 25} {
			var got remotewire.Transcript
			var err error
			serve(func() { got, err = a.remoteTranscript(s.ID, before) })
			want, cursor, truncated := remoteMessages(s.turns.GetUntracked(), before)
			if err != nil || !reflect.DeepEqual(got.Messages, want) || got.Before != cursor || got.Truncated != truncated ||
				!reflect.DeepEqual(got.Activity.Delegations, remoteDelegations(s.turns.GetUntracked(), nil)) {
				t.Fatalf("tool event differs from current history at cursor %d: %v", before, err)
			}
		}
	}
	read()
	apply := func(ev piEvent) {
		t.Helper()
		cache := s.turns.remote
		a.applyEvent(s, ev)
		if s.turns.remote != cache || !s.turns.remoteTailDirty {
			t.Fatal("committed tail tool event discarded or eagerly rebuilt historical input")
		}
	}
	apply(piEvent{Type: "tool_execution_start", ToolCallID: "task", ToolName: "Agent", Args: json.RawMessage(`{"description":"fixture task"}`)})
	apply(piEvent{Type: "tool_execution_update", ToolCallID: "task", ToolName: "Agent", PartialResult: &piToolResult{Content: []piContent{{Type: "text", Text: "partial"}}}})
	if s.turns.GetUntracked()[last].Steps[0].Tools[0].Output != "partial" {
		t.Fatal("partial tool output was lost")
	}
	read()
	apply(piEvent{Type: "tool_execution_end", ToolCallID: "task", ToolName: "Agent", IsError: true, DurationMs: 23,
		Result: json.RawMessage(`{"content":[{"type":"text","text":"failed result"}]}`)})
	current := s.turns.GetUntracked()[last].Steps[0].Tools[0]
	if current.Status != chat.Failed || !current.IsError || current.Output != "failed result" || current.DurationMs != 23 || current.Start.IsZero() {
		t.Fatal("final tool result lost status, output or timing")
	}
	read()
	result := toolRun{CallID: "task", Status: chat.Completed, Output: "authoritative message result"}
	apply(piEvent{Type: "message_end", finishedTool: &result})
	if s.turns.GetUntracked()[last].Steps[0].Tools[0].Output != result.Output {
		t.Fatal("authoritative tool message did not update the committed call")
	}
	read()
}
