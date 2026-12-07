//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestTranscriptNestedToolsSnapshotIsolation(t *testing.T) {
	fixture := func() []turn {
		return []turn{{ID: "nested", Steps: []turnStep{{Tools: []toolRun{{
			CallID: "parent", Name: "codemode", Action: "执行", Status: chat.Running,
			NestedRuns: []toolRun{{CallID: "child", Name: "codemode", Action: "执行", Detail: "original child",
				NestedRuns: []toolRun{{CallID: "grandchild", Name: "read", Action: "读取", Detail: "original file"}}},
				{CallID: "empty", NestedRuns: []toolRun{}}},
		}}}}}}
	}
	for _, capture := range []string{"clone", "remote cold", "remote cached"} {
		for _, mutation := range []string{"nested update", "recursive update", "top-level merge"} {
			t.Run(capture+"/"+mutation, func(t *testing.T) {
				a, _ := remoteReadsFixture(t)
				s := a.makeSession(sessionMeta{ID: "nested-isolation"}, target{})
				s.turns.Set(fixture())
				var frozen []turn
				switch capture {
				case "clone":
					frozen = cloneTranscriptTurns(s.turns.GetUntracked())
				case "remote cold":
					frozen = snapshotRemoteTranscript(s.turns.GetUntracked(), 0).page
				case "remote cached":
					frozen = s.turns.remoteSnapshot(0).page
				}
				want := fixture()
				messages, cursor, truncated := remoteMessages(frozen, 0)
				var found bool
				switch mutation {
				case "nested update":
					found = a.updateNestedTool(s, "parent", toolRun{CallID: "child", Action: "编辑", Detail: "changed child"})
				case "recursive update":
					found = a.updateNestedTool(s, "child", toolRun{CallID: "grandchild", Action: "编辑", Detail: "changed file"})
				case "top-level merge":
					found = a.updateTool(s, toolRun{CallID: "parent", NestedRuns: []toolRun{{CallID: "child", Action: "编辑", Detail: "changed child"}}})
				}
				if !found || reflect.DeepEqual(s.turns.GetUntracked(), want) {
					t.Fatal("normal tool entry did not update the source transcript")
				}
				if !reflect.DeepEqual(frozen, want) {
					t.Fatal("nested tool update changed a captured transcript")
				}
				after, afterCursor, afterTruncated := remoteMessages(frozen, 0)
				if !reflect.DeepEqual(after, messages) || cursor != afterCursor || truncated != afterTruncated {
					t.Fatal("nested tool update changed an in-flight page")
				}
				current := s.turns.remoteSnapshot(0)
				got, gotCursor, gotTruncated := current.messages()
				wantMessages, wantCursor, wantTruncated := remoteMessages(s.turns.GetUntracked(), 0)
				if !reflect.DeepEqual(got, wantMessages) || gotCursor != wantCursor || gotTruncated != wantTruncated {
					t.Fatal("new page failed to reflect the current nested tool state")
				}
				// Snapshot consumers must not be able to mutate the UI source either.
				source := s.turns.GetUntracked()[0].Steps[0].Tools[0].NestedRuns[0].NestedRuns[0].Detail
				frozen[0].Steps[0].Tools[0].NestedRuns[0].NestedRuns[0].Detail = "snapshot-only edit"
				if got := s.turns.GetUntracked()[0].Steps[0].Tools[0].NestedRuns[0].NestedRuns[0].Detail; got != source {
					t.Fatal("snapshot consumer changed the source nested tool")
				}
			})
		}
	}
}
