//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestRemoteHistorySiblingSlicesStayIsolated(t *testing.T) {
	turns := []turn{
		{ID: "first", Steps: []turnStep{
			{Tools: []toolRun{{CallID: "ordinary", Action: "读取"}}},
			{Tools: []toolRun{{CallID: "one", Name: "Agent", Action: "子代理", Status: chat.Completed}}},
			{Note: "notice", Text: "[acp_delegate completed] runId `worker-1`",
				Tools:     []toolRun{{CallID: "two", Name: "Agent", Action: "工作流"}, {CallID: "three", Action: "子代理"}},
				Subagents: []piSubagentNotice{{RunID: "worker-1", Status: "completed"}}},
		}},
		{ID: "second", Steps: []turnStep{{Tools: []toolRun{{CallID: "four", Name: "Agent", Action: "子代理"}}}}},
		{ID: "last", Steps: []turnStep{{Tools: []toolRun{{CallID: "five", Name: "Agent", Action: "子代理"}}}}},
	}
	snapshot := snapshotRemoteHistory(turns)
	want := remoteDelegations(turns, nil)
	if got := snapshot.delegations(nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("projection = %+v, want %+v", got, want)
	}
	if len(snapshot.delegation[0].Steps) != 2 ||
		snapshotRemoteHistory([]turn{{ID: "empty"}}).delegation[0].Steps != nil ||
		len(snapshot.delegation[0].Steps[1].Tools) != 2 {
		t.Fatal("compact capture retained ordinary steps or lost later mixed content")
	}
	for i := range snapshot.delegation {
		current := &snapshot.delegation[i]
		if cap(current.Steps) != len(current.Steps) {
			t.Fatal("step slice exposes a sibling's storage")
		}
		for j := range current.Steps {
			step := &current.Steps[j]
			if cap(step.Tools) != len(step.Tools) {
				t.Fatal("tool slice exposes a sibling's storage")
			}
			grown := append(step.Tools, toolRun{CallID: "extra"})
			grown[len(step.Tools)].CallID = "changed"
		}
		grown := append(current.Steps, turnStep{Text: "extra"})
		grown[len(current.Steps)].Text = "changed"
	}
	if got := snapshot.delegations(nil); !reflect.DeepEqual(got, want) ||
		snapshot.delegation[0].Steps[1].Text != turns[0].Steps[2].Text {
		t.Fatal("appending to a compact slice changed a neighboring capture")
	}
	turns[0].Steps[2].Tools[0].CallID = "source changed"
	turns[0].Steps[2].Subagents[0].Status = "failed"
	if got := snapshot.delegations(nil); !reflect.DeepEqual(got, want) {
		t.Fatal("source edits changed compact storage")
	}
}
