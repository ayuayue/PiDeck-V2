//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func remoteSnapshotFixture() ([]turn, []toolRun) {
	turns := remotePerformanceFixture(45)
	background := toolRun{CallID: "background", Name: "Agent", Action: "子代理", Status: chat.Completed,
		Output: "Agent started in background.\nAgent ID: worker-1"}
	subagent := toolRun{CallID: "structured", Name: "subagent", Action: "工作流", Status: chat.Completed,
		Output: "The async run is detached", Subagent: &piSubagentInfo{AsyncID: "worker-2"}}
	turns[0].Steps[0].Tools = append(turns[0].Steps[0].Tools, background, subagent,
		toolRun{CallID: "acp", Name: "acp_delegate", Action: "子代理", Status: chat.Completed, Output: "Dispatched runId `worker-3`"},
		toolRun{CallID: "held", Name: "subagent", Action: "子代理", Subagent: &piSubagentInfo{NotLaunched: true}})
	turns[1].Prompt = " [acp_delegate completed] runId `worker-3` "
	turns[30].Steps = append(turns[30].Steps, turnStep{Text: "structured result", Subagents: []piSubagentNotice{{RunID: "worker-2", Status: "failed"}}})
	turns[35].Steps = append(turns[35].Steps, turnStep{Note: "notification",
		Text: "<task-notification><task-id>worker-1</task-id><status>completed</status></task-notification>"})
	turns[36].Steps = append(turns[36].Steps, turnStep{Note: "ordinary note", Text: "Example\nAgent ID: worker-1\n"})
	turns[40].Images = []remotewire.Image{{Data: []byte{1, 2, 3}}}
	turns[40].Steps[0].Tools[0].Images = []remotewire.Image{{Data: []byte{4, 5, 6}}}
	turns[40].Steps[0].Tools[0].Diff = "-old\n+new"
	turns[40].Steps[0].Tools[0].IsError = true
	return turns, []toolRun{background, subagent, {CallID: "live", Name: "Agent", Action: "子代理", Status: chat.Running}}
}

func TestRemoteTranscriptSnapshotMatchesFullHistory(t *testing.T) {
	rich, live := remoteSnapshotFixture()
	duplicate := append([]turn(nil), rich...)
	duplicate[len(duplicate)-1].ID = duplicate[0].ID
	mixed := cloneTranscriptTurns(rich)
	mixed[0].Steps = append(mixed[0].Steps, turnStep{
		Note: "notification", Text: "[acp_delegate completed] runId `worker-3`",
		Tools: []toolRun{{CallID: "ordinary", Action: "读取"},
			{CallID: "later-step", Name: "Agent", Action: "工作流", Status: chat.Completed, Output: "later task"}},
		Subagents: []piSubagentNotice{{RunID: "worker-1", Status: "failed"}},
	})
	for _, tc := range []struct {
		name  string
		turns []turn
		live  []toolRun
	}{
		{"empty", nil, live},
		{"ordinary", remotePerformanceFixture(45), nil},
		{"delegations and images", rich, live},
		{"duplicate IDs", duplicate, live},
		{"later retained steps", mixed, live},
		{"page budget", []turn{{Prompt: strings.Repeat("x", remotePageBudget/2)}, {Prompt: strings.Repeat("y", remotePageBudget/2)}, {Prompt: "newest"}}, nil},
		{"single huge turn", []turn{{Prompt: strings.Repeat("x", remotePageBudget*2)}}, nil},
	} {
		for _, before := range []int{0, 25, 1, -1, len(tc.turns) + 1} {
			t.Run(fmt.Sprintf("%s/before=%d", tc.name, before), func(t *testing.T) {
				full := cloneTranscriptTurns(tc.turns)
				wantMessages, wantBefore, wantTruncated := remoteMessages(full, before)
				wantDelegations := remoteDelegations(full, tc.live)
				snapshot := snapshotRemoteTranscript(tc.turns, before)
				messages, cursor, truncated := snapshot.messages()
				if !reflect.DeepEqual(messages, wantMessages) || cursor != wantBefore || truncated != wantTruncated {
					t.Fatal("page snapshot changed messages, absolute image references, cursor or truncation")
				}
				if got := snapshot.delegations(tc.live); !reflect.DeepEqual(got, wantDelegations) {
					t.Fatalf("delegations = %+v, want %+v", got, wantDelegations)
				}
				if len(snapshot.page) > 20 || snapshot.turnCount != len(tc.turns) {
					t.Fatalf("snapshot retained %d full turns for %d source turns", len(snapshot.page), snapshot.turnCount)
				}
			})
		}
	}
	// The old ordinary tools and their outputs are not retained as full turns.
	snapshot := snapshotRemoteTranscript(remotePerformanceFixture(500), 0)
	if len(snapshot.delegation) != 2 || len(snapshot.delegation[0].Steps[0].Tools) != 1 ||
		len(snapshot.delegation[1].Steps) != 0 {
		t.Fatal("ordinary off-page steps or tools retained in the delegation projection")
	}
}

func TestRemoteTranscriptSnapshotSparseNavigation(t *testing.T) {
	for _, tc := range []struct {
		name                string
		dispatch, duplicate int
		id                  string
		live                bool
		wantTurn            int
	}{
		{"later ordinary duplicate", 0, 30, "source", true, 30},
		{"earlier ordinary duplicate", 30, 0, "source", true, 30},
		{"empty source ID", 0, 30, "", true, 30},
		{"live shares source ID", 0, 44, "source", true, 44},
		{"live only", -1, -1, "", true, 0},
		{"no tasks", -1, -1, "", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turns := remotePerformanceFixture(45)
			turns[0].Steps[0].Tools = turns[0].Steps[0].Tools[:1]
			run := toolRun{CallID: "dispatch", Name: "Agent", Action: "子代理", Detail: "task", Output: "done", Status: chat.Completed}
			want := make([]remotewire.Delegation, 0, 2)
			var live []toolRun
			if tc.dispatch >= 0 {
				turns[tc.dispatch].ID, turns[tc.duplicate].ID = tc.id, tc.id
				turns[tc.dispatch].Steps[0].Tools = append(turns[tc.dispatch].Steps[0].Tools, run)
				// A repeated live receipt must retain the historical source.
				live = append(live, run)
				want = append(want, remotewire.Delegation{ID: "dispatch", Name: "task", State: "completed", Turn: tc.wantTurn})
			}
			if tc.live {
				live = append(live, toolRun{CallID: "live", Name: "Agent", Action: "子代理", Detail: "live", Status: chat.Running})
				want = append(want, remotewire.Delegation{ID: "live", Name: "live", State: "running", Turn: 44})
			}
			snapshot := snapshotRemoteTranscript(turns, 25)
			if got := snapshot.delegations(live); !reflect.DeepEqual(got, want) {
				t.Fatalf("navigation = %+v, want %+v", got, want)
			}
			if got := snapshot.delegations(live); !reflect.DeepEqual(got, remoteDelegations(turns, live)) {
				t.Fatal("sparse navigation differs from full-history projection")
			}
		})
	}
}

func TestRemoteTranscriptSnapshotLocationsBounded(t *testing.T) {
	for _, count := range []int{1, 500, 50_000} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			turns := make([]turn, count)
			for i := range turns {
				turns[i].ID = fmt.Sprintf("turn-%d", i)
			}
			turns[0].Steps = []turnStep{{Tools: []toolRun{{CallID: "dispatch", Action: "子代理"}}}}
			snapshot := snapshotRemoteTranscript(turns, 0)
			want := map[string]int{turns[0].ID: 0, turns[count-1].ID: count - 1}
			if snapshot.turnCount != count || !reflect.DeepEqual(snapshot.turnIndices, want) {
				t.Fatalf("source locations = %v for %d turns, want %v", snapshot.turnIndices, snapshot.turnCount, want)
			}
			if len(snapshot.page) != min(count, 20) {
				t.Fatalf("page retained %d turns", len(snapshot.page))
			}
		})
	}
}

func TestRemoteTranscriptSnapshotOwnsMutableSlices(t *testing.T) {
	turns, live := remoteSnapshotFixture()
	wantMessages, wantBefore, wantTruncated := remoteMessages(turns, 0)
	wantDelegations := remoteDelegations(turns, live)
	snapshot := snapshotRemoteTranscript(turns, 0)
	// Exercise the in-place edits used by event/tool updates, followed by a
	// history replacement. No UI-owned mutable slice may escape the capture.
	for i := range turns {
		turns[i].ID, turns[i].Prompt = "edited", "edited"
		for j := range turns[i].Steps {
			step := &turns[i].Steps[j]
			step.Text, step.Note = "edited", "edited"
			for k := range step.Tools {
				step.Tools[k].Detail, step.Tools[k].Output = "edited", "edited"
				step.Tools[k].Status = chat.Failed
			}
			for k := range step.Subagents {
				step.Subagents[k].Status = "stopped"
			}
		}
	}
	clear(turns)
	messages, cursor, truncated := snapshot.messages()
	if !reflect.DeepEqual(messages, wantMessages) || cursor != wantBefore || truncated != wantTruncated {
		t.Fatal("page changed after source mutation")
	}
	if got := snapshot.delegations(live); !reflect.DeepEqual(got, wantDelegations) {
		t.Fatalf("delegations changed after source mutation: %+v, want %+v", got, wantDelegations)
	}
}

func TestRemoteTranscriptLoadedPageMatchesFullHistory(t *testing.T) {
	for _, running := range []bool{false, true} {
		for _, before := range []int{0, 25, 1, -1, 46} {
			t.Run(fmt.Sprintf("running=%v/before=%d", running, before), func(t *testing.T) {
				a, serve := remoteReadsFixture(t)
				a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
				s := a.makeSession(sessionMeta{ID: "snapshot", Title: "Snapshot"}, target{})
				turns, live := remoteSnapshotFixture()
				s.loaded.Set(true)
				s.turns.Set(turns)
				s.liveTools.Set(live)
				s.runningSig.Set(running)
				s.streamThinking.Set(" live thinking ")
				s.streamText.Set(" live answer ")
				messages, cursor, truncated := remoteMessages(cloneTranscriptTurns(turns), before)
				if running && before <= 0 {
					messages = append(messages,
						remotewire.Message{Role: "thinking", Text: "live thinking", Turn: 44},
						remotewire.Message{Role: "assistant", Text: "live answer", Turn: 44})
				}
				want := remotewire.Transcript{ID: s.ID, Title: "Snapshot", Messages: messages,
					Before: cursor, Truncated: truncated, Running: running,
					Activity: &remotewire.SessionActivity{Delegations: remoteDelegations(turns, live)}}
				var got remotewire.Transcript
				var err error
				serve(func() { got, err = a.remoteTranscript(s.ID, before) })
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("loaded transcript differs: err=%v messages=%d/%d cursor=%d/%d running=%v/%v", err, len(got.Messages), len(want.Messages), got.Before, want.Before, got.Running, want.Running)
				}
			})
		}
	}
}
