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

func TestSessionTurnsAppendProjection(t *testing.T) {
	for _, name := range []string{"ordinary", "dirty tail", "duplicate source", "duplicate new task", "empty IDs", "empty cached", "uncached", "multiple appends", "update after append", "historical edit", "reset after append"} {
		t.Run(name, func(t *testing.T) {
			cx := core.NewRoot(core.RootOptions{CheckCommits: true})
			defer cx.Dispose()
			history, live := remoteSnapshotFixture()
			if name == "empty IDs" {
				history[0].ID = ""
			}
			if name == "empty cached" {
				history = nil
			}
			turns := newSessionTurns(cx, history)
			var old remoteTranscriptSnapshot
			if name != "uncached" {
				old = turns.remoteSnapshot(0)
			}
			oldMessages, _, _ := old.messages()
			oldDelegations := old.delegations(live)
			cache := turns.remote
			if name == "dirty tail" {
				id := history[len(history)-1].ID
				turns.UpdateTurn(id, func(current *turn) {
					current.Steps = append(current.Steps, turnStep{Tools: []toolRun{{CallID: "tail-task", Name: "Agent", Action: "子代理", Status: chat.Running}}})
				})
			}
			reads := 0
			memo := core.NewMemo(cx, func() int { reads++; return len(turns.Get()) })
			next := turn{ID: "next", Prompt: "new prompt", Status: chat.Running}
			switch name {
			case "duplicate source":
				next.ID = history[0].ID
			case "duplicate new task":
				next.ID = history[len(history)-1].ID
				next.Steps = []turnStep{{Tools: []toolRun{{CallID: "new-task", Name: "Agent", Action: "子代理", Status: chat.Running}}}}
			case "empty IDs":
				next.ID = ""
			}
			turns.Append(next)
			memo.Get()
			if reads != 2 || turns.remote != cache || len(turns.GetUntracked()) != len(history)+1 {
				t.Fatal("append changed notification, prefix reuse or history length")
			}
			switch name {
			case "multiple appends":
				turns.Append(turn{ID: "notice", Prompt: "[acp_delegate FAILED] runId `worker-3`"})
				turns.Append(turn{ID: history[0].ID, Prompt: "later duplicate"})
			case "update after append":
				turns.UpdateTurn("next", func(current *turn) {
					current.Steps = []turnStep{{Tools: []toolRun{{CallID: "new-task", Name: "Agent", Action: "子代理", Status: chat.Running}}}}
				})
			case "historical edit":
				turns.UpdateTurn(history[0].ID, func(current *turn) { current.Prompt = "changed history" })
				if turns.remote != nil {
					t.Fatal("historical write retained an append projection")
				}
			case "reset after append":
				turns.Set([]turn{{ID: "replacement", Prompt: "replacement"}})
				if turns.remote != nil || turns.remoteTailDirty {
					t.Fatal("reset retained pending append input")
				}
			}
			for _, before := range []int{0, 25, 1} {
				got := turns.remoteSnapshot(before)
				current := turns.GetUntracked()
				want := snapshotRemoteTranscript(current, before)
				messages, cursor, truncated := got.messages()
				wantMessages, wantCursor, wantTruncated := want.messages()
				if !reflect.DeepEqual(messages, wantMessages) || cursor != wantCursor || truncated != wantTruncated ||
					got.turnCount != len(current) || !reflect.DeepEqual(got.turnIndices, want.turnIndices) ||
					!reflect.DeepEqual(got.delegations(live), remoteDelegations(current, live)) {
					t.Fatalf("append differs from full history at cursor %d: indices=%v want=%v", before, got.turnIndices, want.turnIndices)
				}
			}
			messages, _, _ := old.messages()
			if !reflect.DeepEqual(messages, oldMessages) || !reflect.DeepEqual(old.delegations(live), oldDelegations) {
				t.Fatal("append or suffix recapture changed a previous request")
			}
		})
	}
}

func TestSessionTurnsRepeatedAppendKeepsSparseProjection(t *testing.T) {
	cx := core.NewRoot(core.RootOptions{CheckCommits: true})
	defer cx.Dispose()
	turns := newSessionTurns(cx, []turn{{ID: "task", Steps: []turnStep{{Tools: []toolRun{{CallID: "task", Action: "子代理"}}}}}})
	turns.remoteSnapshot(0)
	for i := 0; i < 100; i++ {
		turns.Append(turn{ID: fmt.Sprintf("ordinary-%d", i)})
		snapshot := turns.remoteSnapshot(0)
		if len(snapshot.turnIndices) != 2 || len(snapshot.delegation) != 2 || snapshot.turnIndices["task"] != 0 {
			t.Fatalf("ordinary append retained stale live-only sources: indices=%v compact=%d", snapshot.turnIndices, len(snapshot.delegation))
		}
	}
}

func TestRemoteTranscriptPiAppendProjection(t *testing.T) {
	a, serve := remoteReadsFixture(t)
	a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
	s := a.makeSession(sessionMeta{ID: "pi-append"}, target{})
	s.loaded.Set(true)
	history, live := remoteSnapshotFixture()
	history[len(history)-1].Status = chat.Completed
	s.turns.Set(history)
	old := s.turns.remoteSnapshot(0)
	oldMessages, _, _ := old.messages()
	cache := s.turns.remote
	a.ensureTurn(s)
	if s.turns.remote != cache || len(s.turns.GetUntracked()) != len(history)+1 {
		t.Fatal("ensureTurn discarded its immutable prefix or failed to append")
	}
	count := len(s.turns.GetUntracked())
	a.ensureTurn(s)
	if len(s.turns.GetUntracked()) != count {
		t.Fatal("ensureTurn appended over a running turn")
	}
	id := s.turns.GetUntracked()[count-1].ID
	s.turns.UpdateTurn(id, func(current *turn) { current.Prompt = "appended prompt" })
	s.liveTools.Set(live)
	for _, before := range []int{0, 25} {
		var got remotewire.Transcript
		var err error
		serve(func() { got, err = a.remoteTranscript(s.ID, before) })
		want, cursor, truncated := remoteMessages(s.turns.GetUntracked(), before)
		if err != nil || !reflect.DeepEqual(got.Messages, want) || got.Before != cursor || got.Truncated != truncated ||
			!reflect.DeepEqual(got.Activity.Delegations, remoteDelegations(s.turns.GetUntracked(), live)) {
			t.Fatalf("Pi append differs from current history: %v", err)
		}
	}
	messages, _, _ := old.messages()
	if !reflect.DeepEqual(messages, oldMessages) {
		t.Fatal("new Pi turn changed a prior page")
	}
}

func BenchmarkRemoteTranscriptAppend(b *testing.B) {
	for _, count := range []int{500, 5_000, 50_000} {
		for _, stage := range []string{"snapshot", "pipeline"} {
			for _, mode := range []string{"full", "append"} {
				b.Run(fmt.Sprintf("turns=%d/%s/%s", count, stage, mode), func(b *testing.B) {
					cx := core.NewRoot(core.RootOptions{CheckCommits: true})
					defer cx.Dispose()
					history := make([]turn, count, count+1)
					copy(history, remotePerformanceFixture(count))
					turns := newSessionTurns(cx, history)
					turns.remoteSnapshot(0)
					prefix := turns.remote
					next := turn{ID: "appended", Prompt: "appended prompt", Status: chat.Running}
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						// Restore the same immutable prefix in both modes so the
						// benchmark measures one append, not growing histories.
						turns.Set(history)
						turns.remote = prefix
						if mode == "append" {
							turns.Append(next)
						} else {
							turns.Update(func(ts []turn) []turn { return append(ts, next) })
						}
						snapshot := turns.remoteSnapshot(0)
						if stage == "snapshot" {
							remotePerformanceSink = snapshot
							continue
						}
						messages, cursor, truncated := snapshot.messages()
						data, err := json.Marshal(remotewire.Transcript{ID: "fixture-v1", Title: "Remote performance fixture v1",
							Activity: &remotewire.SessionActivity{Delegations: snapshot.delegations(nil)}, Messages: messages, Before: cursor, Truncated: truncated})
						if err != nil {
							b.Fatal(err)
						}
						remotePerformanceSink = data
					}
				})
			}
		}
	}
}
