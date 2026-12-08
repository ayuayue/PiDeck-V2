//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

func TestSessionTurnsTargetedUpdate(t *testing.T) {
	for _, name := range []string{"text", "task", "notification", "structured", "remove task", "duplicate ID", "empty ID", "historical", "renamed", "missing", "empty", "uncached"} {
		t.Run(name, func(t *testing.T) {
			cx := core.NewRoot(core.RootOptions{CheckCommits: true})
			defer cx.Dispose()
			history, live := remoteSnapshotFixture()
			last := len(history) - 1
			if name == "duplicate ID" {
				history[last].ID = history[0].ID
			}
			if name == "empty ID" {
				history[last].ID = ""
			}
			if name == "remove task" {
				history[last].Steps = []turnStep{{Tools: []toolRun{{CallID: "tail-task", Action: "子代理", Status: chat.Running}}}}
			}
			id := history[last].ID
			if name == "historical" {
				id = history[0].ID
			}
			if name == "missing" || name == "empty" {
				id = "absent"
			}
			if name == "empty" {
				history = nil
			}
			turns := newSessionTurns(cx, history)
			var old remoteTranscriptSnapshot
			if name != "uncached" {
				old = turns.remoteSnapshot(0)
			}
			cache := turns.remote
			oldMessages, _, _ := old.messages()
			oldDelegations := old.delegations(live)
			reads := 0
			memo := core.NewMemo(cx, func() int { reads++; return len(turns.Get()) })
			called := false
			turns.UpdateTurn(id, func(current *turn) {
				called = true
				if turns.remote != nil {
					t.Fatal("projection not cleared before targeted mutation")
				}
				switch name {
				case "task", "duplicate ID", "empty ID":
					current.Steps = append(current.Steps, turnStep{Tools: []toolRun{{CallID: "tail-task", Action: "子代理", Detail: "tail", Status: chat.Running}}})
				case "notification":
					current.Prompt = "[acp_delegate FAILED] runId `worker-3`"
				case "structured":
					current.Steps = append(current.Steps, turnStep{Subagents: []piSubagentNotice{{RunID: "worker-2", Status: "completed"}}})
				case "remove task":
					current.Steps = nil
				case "renamed":
					current.ID = "renamed"
				default:
					current.Final = "updated"
				}
			})
			memo.Get()
			if reads != 2 || called != (name != "missing" && name != "empty") {
				t.Fatal("target selection or signal notification changed")
			}
			switch name {
			case "historical", "renamed", "uncached":
				if turns.remote != nil {
					t.Fatal("unsupported mutation retained cached history")
				}
			case "missing", "empty":
				if turns.remote != cache {
					t.Fatal("missing target discarded unchanged projection")
				}
			default:
				if turns.remote != cache || !turns.remoteTailDirty {
					t.Fatal("final turn did not defer incremental projection until read")
				}
			}
			for _, before := range []int{0, 25, 1} {
				snapshot := turns.remoteSnapshot(before)
				messages, cursor, truncated := snapshot.messages()
				want, wantCursor, wantTruncated := remoteMessages(turns.GetUntracked(), before)
				if !reflect.DeepEqual(messages, want) || cursor != wantCursor || truncated != wantTruncated ||
					!reflect.DeepEqual(snapshot.delegations(live), remoteDelegations(turns.GetUntracked(), live)) {
					t.Fatal("targeted update differs from full-history projection")
				}
			}
			messages, _, _ := old.messages()
			if !reflect.DeepEqual(messages, oldMessages) || !reflect.DeepEqual(old.delegations(live), oldDelegations) {
				t.Fatal("targeted update modified an in-flight snapshot")
			}
		})
	}
}

func TestSessionTurnsCoalescesTargetedUpdates(t *testing.T) {
	cx := core.NewRoot(core.RootOptions{CheckCommits: true})
	defer cx.Dispose()
	history, live := remoteSnapshotFixture()
	turns := newSessionTurns(cx, history)
	old := turns.remoteSnapshot(0)
	cache := turns.remote
	oldDelegations := old.delegations(live)
	id := history[len(history)-1].ID
	for i := 0; i < 3; i++ {
		turns.UpdateTurn(id, func(current *turn) {
			current.Steps = append(current.Steps, turnStep{Tools: []toolRun{{CallID: fmt.Sprintf("new-%d", i), Action: "子代理", Status: chat.Running}}})
		})
		turns.UpdateTurn("absent", func(*turn) { t.Fatal("missing target invoked callback") })
		if turns.remote != cache || !turns.remoteTailDirty {
			t.Fatal("writes rebuilt or discarded the pending tail projection")
		}
	}
	got := turns.remoteSnapshot(0)
	if turns.remote == cache || turns.remoteTailDirty ||
		!reflect.DeepEqual(got.delegations(live), remoteDelegations(turns.GetUntracked(), live)) ||
		!reflect.DeepEqual(old.delegations(live), oldDelegations) {
		t.Fatal("coalesced read changed current output or an old snapshot")
	}
	turns.UpdateTurn(id, func(current *turn) { current.Final = "pending" })
	turns.Set(turns.GetUntracked()[:1])
	if turns.remote != nil || turns.remoteTailDirty {
		t.Fatal("generic write retained a pending tail projection")
	}
	got = turns.remoteSnapshot(0)
	if !reflect.DeepEqual(got.delegations(live), remoteDelegations(turns.GetUntracked(), live)) {
		t.Fatal("generic write after pending update reused stale history")
	}
}

func TestRemoteTranscriptACPTargetedUpdates(t *testing.T) {
	a, serve := remoteReadsFixture(t)
	a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
	s := a.makeSession(sessionMeta{ID: "acp-targeted", Title: "ACP"}, target{})
	s.loaded.Set(true)
	history, _ := remoteSnapshotFixture()
	s.turns.Set(history)
	s.acpTurnID = history[len(history)-1].ID
	read := func() {
		t.Helper()
		var got remotewire.Transcript
		var err error
		serve(func() { got, err = a.remoteTranscript(s.ID, 0) })
		want, before, truncated := remoteMessages(s.turns.GetUntracked(), 0)
		if err != nil || !reflect.DeepEqual(got.Messages, want) || got.Before != before || got.Truncated != truncated ||
			!reflect.DeepEqual(got.Activity.Delegations, remoteDelegations(s.turns.GetUntracked(), nil)) {
			t.Fatalf("ACP update differs from current history: %v", err)
		}
	}
	read()
	s.acpText.WriteString("new text")
	s.acpThink.WriteString("new thinking")
	a.flushACP(s)
	if s.turns.remote == nil {
		t.Fatal("ACP final-turn text invalidated all history")
	}
	read()
	a.updateACPTool(s, toolRun{CallID: "new-task", Action: "子代理", Detail: "task", Status: chat.Running}, true)
	a.updateACPTool(s, toolRun{CallID: "new-task", Status: chat.Completed, Output: "done"}, false)
	if s.turns.remote == nil {
		t.Fatal("ACP final-turn tool invalidated all history")
	}
	read()
	s.acpTurnID = history[0].ID
	s.acpText.WriteString("historical text")
	a.flushACP(s)
	if s.turns.remote != nil {
		t.Fatal("ACP historical edit kept a partial projection")
	}
	read()
}

func BenchmarkRemoteTranscriptTurnUpdate(b *testing.B) {
	for _, count := range []int{500, 5_000, 50_000} {
		b.Run(fmt.Sprintf("turns=%d", count), func(b *testing.B) {
			for _, stage := range []string{"snapshot", "pipeline"} {
				for _, mode := range []string{"full", "targeted"} {
					b.Run(stage+"/"+mode, func(b *testing.B) {
						cx := core.NewRoot(core.RootOptions{CheckCommits: true})
						defer cx.Dispose()
						history := remotePerformanceFixture(count)
						turns := newSessionTurns(cx, history)
						turns.remoteSnapshot(0)
						id := history[count-1].ID
						edit := func(t *turn) { t.Steps[0].Text = "updated assistant" }
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							if mode == "targeted" {
								turns.UpdateTurn(id, edit)
							} else {
								turns.Update(func(ts []turn) []turn { edit(&ts[len(ts)-1]); return ts })
							}
							snapshot := turns.remoteSnapshot(0)
							if stage == "snapshot" {
								remotePerformanceSink = snapshot
								continue
							}
							messages, before, truncated := snapshot.messages()
							data, err := json.Marshal(remotewire.Transcript{ID: "fixture-v1", Title: "Remote performance fixture v1",
								Activity: &remotewire.SessionActivity{Delegations: snapshot.delegations(nil)}, Messages: messages, Before: before, Truncated: truncated})
							if err != nil {
								b.Fatal(err)
							}
							remotePerformanceSink = data
						}
					})
				}
			}
		})
	}
}
