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

func TestNestedToolUpdatePreservesSelectionAndProjection(t *testing.T) {
	for _, name := range []string{"tail", "recursive", "duplicate parents", "historical duplicate turn ID", "live precedence", "append child", "empty child ID", "missing", "empty history", "empty parent", "uncached"} {
		t.Run(name, func(t *testing.T) {
			a, _ := remoteReadsFixture(t)
			s := a.makeSession(sessionMeta{ID: name}, target{})
			history := remotePerformanceFixture(45)
			last := len(history) - 1
			parentID := "parent"
			child := toolRun{CallID: "child", Name: "read", Action: "读取", Detail: "before", Output: "retained", Status: chat.Running}
			if name == "empty child ID" {
				child.CallID = ""
			}
			parent := toolRun{CallID: parentID, Name: "codemode", Action: "执行", Status: chat.Running, NestedRuns: []toolRun{child, child}}
			history[last].Steps[0].Tools = []toolRun{parent}
			ti, si, ki := last, 0, 0
			var path []int
			switch name {
			case "recursive":
				history[last].Steps[0].Tools[0] = toolRun{CallID: "root", Action: "执行", NestedRuns: cloneTranscriptTools([]toolRun{parent, parent})}
				path = []int{0}
			case "duplicate parents":
				history[0].Steps[0].Tools = cloneTranscriptTools([]toolRun{parent})
				history[last].Steps = append(history[last].Steps, turnStep{Tools: cloneTranscriptTools([]toolRun{parent, parent})})
				si = 1
				// A matching root wins over a same-ID descendant.
				history[last].Steps[si].Tools[0].NestedRuns = append(history[last].Steps[si].Tools[0].NestedRuns, parent)
			case "historical duplicate turn ID":
				ti = 0
				history[last].ID = history[0].ID
				history[0].Steps[0].Tools = cloneTranscriptTools([]toolRun{parent})
				history[last].Steps[0].Tools = nil
			case "live precedence":
				s.liveTools.Set(cloneTranscriptTools([]toolRun{parent, parent}))
			case "missing":
				parentID = "absent"
			case "empty history":
				history = nil
			case "empty parent":
				parentID = ""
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
			found := name != "missing" && name != "empty history" && name != "empty parent"
			run := toolRun{CallID: child.CallID, Action: "编辑", Detail: "after", Status: chat.Failed, IsError: true, DurationMs: 19}
			if name == "append child" {
				run.CallID = "new-child"
			}
			if found && name != "live precedence" {
				target := &want[ti].Steps[si].Tools[ki]
				for _, index := range path {
					target = &target.NestedRuns[index]
				}
				if name == "append child" {
					target.NestedRuns = append(target.NestedRuns, run)
				} else {
					updated := &target.NestedRuns[0]
					updated.Action, updated.Detail, updated.Status, updated.IsError, updated.DurationMs = "编辑", "after", chat.Failed, true, 19
				}
			}
			reads := 0
			memo := core.NewMemo(a.cx, func() int { reads++; return len(s.turns.Get()) })
			got := a.updateNestedTool(s, parentID, run)
			memo.Get()
			wantReads := 2
			if name == "live precedence" || name == "empty parent" {
				wantReads = 1
			}
			if got != found || reads != wantReads || !reflect.DeepEqual(s.turns.GetUntracked(), want) {
				t.Fatalf("nested selection, merge or notifications changed: found=%v want=%v reads=%d want=%d", got, found, reads, wantReads)
			}
			if name == "live precedence" {
				live := s.liveTools.GetUntracked()
				if live[0].NestedRuns[0].Detail != "after" || live[0].NestedRuns[1].Detail != "before" || live[1].NestedRuns[0].Detail != "before" {
					t.Fatal("live lookup changed more than the first matching parent/child")
				}
			}
			switch name {
			case "live precedence", "empty parent":
				if s.turns.remote != cache || s.turns.remoteTailDirty {
					t.Fatal("history-free update changed its projection")
				}
			case "missing", "empty history", "historical duplicate turn ID", "uncached":
				if s.turns.remote != nil {
					t.Fatal("unsupported target retained a partial history projection")
				}
			default:
				if s.turns.remote != cache || !s.turns.remoteTailDirty {
					t.Fatal("nested tail update did not defer incremental capture")
				}
			}
			for _, before := range []int{0, 25} {
				snapshot := s.turns.remoteSnapshot(before)
				messages, cursor, truncated := snapshot.messages()
				wantMessages, wantCursor, wantTruncated := remoteMessages(want, before)
				if !reflect.DeepEqual(messages, wantMessages) || cursor != wantCursor || truncated != wantTruncated ||
					!reflect.DeepEqual(snapshot.delegations(nil), remoteDelegations(want, nil)) {
					t.Fatal("nested update differs from full-history projection")
				}
			}
			messages, _, _ := old.messages()
			if !reflect.DeepEqual(messages, oldMessages) || !reflect.DeepEqual(old.delegations(nil), oldDelegations) {
				t.Fatal("nested update changed an in-flight snapshot")
			}
			if a.updateNestedTool(nil, parentID, run) {
				t.Fatal("nil session accepted a nested update")
			}
		})
	}
}

func TestRemoteTranscriptNestedToolTargetedUpdates(t *testing.T) {
	a, serve := remoteReadsFixture(t)
	a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
	s := a.makeSession(sessionMeta{ID: "nested-targeted"}, target{})
	s.loaded.Set(true)
	history := remotePerformanceFixture(45)
	last := len(history) - 1
	history[last].Steps[0].Tools = []toolRun{{CallID: "parent", Name: "codemode", Action: "执行", Status: chat.Running}}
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
				t.Fatalf("nested event differs from current history at cursor %d: %v", before, err)
			}
		}
	}
	read()
	old := s.turns.remoteSnapshot(0)
	oldMessages, _, _ := old.messages()
	apply := func(ev piEvent) {
		t.Helper()
		cache := s.turns.remote
		a.applyEvent(s, ev)
		if s.turns.remote != cache || !s.turns.remoteTailDirty {
			t.Fatal("nested event discarded or eagerly rebuilt historical input")
		}
	}
	apply(piEvent{Type: "tool_execution_start", ToolCallID: "child", ParentToolCallID: "parent", ToolName: "codemode", Args: json.RawMessage(`{"script":"fixture"}`)})
	apply(piEvent{Type: "tool_execution_start", ToolCallID: "grandchild", ParentToolCallID: "child", ToolName: "read", Args: json.RawMessage(`{"path":"fixture.txt"}`)})
	apply(piEvent{Type: "tool_execution_update", ToolCallID: "grandchild", ParentToolCallID: "child", ToolName: "read", PartialResult: &piToolResult{Content: []piContent{{Type: "text", Text: "partial"}}}})
	read()
	apply(piEvent{Type: "tool_execution_end", ToolCallID: "grandchild", ParentToolCallID: "child", ToolName: "read", IsError: true, DurationMs: 23,
		Result: json.RawMessage(`{"content":[{"type":"text","text":"failed child"}]}`)})
	child := s.turns.GetUntracked()[last].Steps[0].Tools[0].NestedRuns[0].NestedRuns[0]
	if child.Status != chat.Failed || !child.IsError || child.Output != "failed child" || child.DurationMs != 23 || child.Start.IsZero() {
		t.Fatal("recursive result lost status, output or timing")
	}
	if len(s.liveTools.GetUntracked()) != 0 {
		t.Fatal("nested events escaped their committed parent")
	}
	read()
	messages, _, _ := old.messages()
	if !reflect.DeepEqual(messages, oldMessages) {
		t.Fatal("recursive events changed a previous page")
	}
}
