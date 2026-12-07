//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionTurnsRemoteSnapshotInvalidation(t *testing.T) {
	cx := core.NewRoot(core.RootOptions{CheckCommits: true})
	defer cx.Dispose()
	history, live := remoteSnapshotFixture()
	turns := newSessionTurns(cx, history)
	check := func(before int) remoteTranscriptSnapshot {
		t.Helper()
		snapshot := turns.remoteSnapshot(before)
		messages, cursor, truncated := snapshot.messages()
		want, wantCursor, wantTruncated := remoteMessages(turns.GetUntracked(), before)
		if !reflect.DeepEqual(messages, want) || cursor != wantCursor || truncated != wantTruncated ||
			!reflect.DeepEqual(snapshot.delegations(live), remoteDelegations(turns.GetUntracked(), live)) {
			t.Fatal("reused snapshot differs from full-history projection")
		}
		return snapshot
	}
	old := check(0)
	oldMessages, oldCursor, oldTruncated := old.messages()
	oldDelegations := old.delegations(live)
	cache := turns.remote
	check(25)
	if turns.remote != cache || len(cache.page) != 0 {
		t.Fatal("page navigation rebuilt the history projection or retained a full page")
	}
	// Get remains reactive, and equal-length writes still notify its readers.
	reads := 0
	memo := core.NewMemo(cx, func() int { reads++; return len(turns.Get()) })
	for _, edit := range []struct {
		name string
		fn   func([]turn) []turn
	}{
		{"tool state in place", func(ts []turn) []turn { ts[0].Steps[0].Tools[1].Status = chat.Failed; return ts }},
		{"source ID in place", func(ts []turn) []turn { ts[0].ID = ts[44].ID; return ts }},
		{"completion in place", func(ts []turn) []turn { ts[1].Prompt = "[acp_delegate FAILED] runId `worker-3`"; return ts }},
		{"structured notice in place", func(ts []turn) []turn { ts[30].Steps[1].Subagents[0].Status = "completed"; return ts }},
		{"append", func(ts []turn) []turn { return append(ts, turn{ID: "new", Prompt: "new"}) }},
		{"truncate", func(ts []turn) []turn { return ts[:2] }},
		{"empty", func([]turn) []turn { return nil }},
	} {
		t.Log(edit.name)
		turns.Update(func(ts []turn) []turn {
			if turns.remote != nil {
				t.Fatal("projection not cleared before in-place edit")
			}
			return edit.fn(ts)
		})
		if turns.remote != nil {
			t.Fatal("write retained the previous history projection")
		}
		memo.Get()
		check(0)
		check(1)
	}
	if reads != 8 {
		t.Fatalf("reactive reads = %d, want initial plus seven writes", reads)
	}
	// Set also invalidates when the backing slice and length are unchanged.
	turns.Set(remotePerformanceFixture(45))
	check(0)
	same := turns.GetUntracked()
	same[0].Steps[0].Tools[1].Output = "changed result"
	turns.Set(same)
	if turns.remote != nil {
		t.Fatal("same-slice Set did not invalidate")
	}
	check(0)
	messages, cursor, truncated := old.messages()
	if !reflect.DeepEqual(messages, oldMessages) || cursor != oldCursor || truncated != oldTruncated ||
		!reflect.DeepEqual(old.delegations(live), oldDelegations) {
		t.Fatal("an in-flight snapshot changed after subsequent history writes")
	}
}

func TestRemoteTranscriptRefreshInvalidation(t *testing.T) {
	a, serve := remoteReadsFixture(t)
	a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
	s := a.makeSession(sessionMeta{ID: "refresh", Title: "Refresh"}, target{})
	s.loaded.Set(true)
	history, live := remoteSnapshotFixture()
	s.turns.Set(history)
	read := func(before int) remotewire.Transcript {
		t.Helper()
		var got remotewire.Transcript
		var err error
		serve(func() { got, err = a.remoteTranscript(s.ID, before) })
		want, cursor, truncated := remoteMessages(s.turns.GetUntracked(), before)
		if err != nil || !reflect.DeepEqual(got.Messages, want) || got.Before != cursor || got.Truncated != truncated ||
			!reflect.DeepEqual(got.Activity.Delegations, remoteDelegations(s.turns.GetUntracked(), s.liveTools.GetUntracked())) {
			t.Fatalf("refresh differs from current history: %v", err)
		}
		return got
	}
	read(0)
	cache := s.turns.remote
	read(25)
	s.liveTools.Set(live)
	read(0)
	if s.turns.remote != cache {
		t.Fatal("pagination or live-only update rebuilt history")
	}
	s.turns.Update(func(ts []turn) []turn {
		ts[0].Steps[0].Tools[1].Status = chat.Failed
		return ts
	})
	read(0)
	if s.turns.remote == cache {
		t.Fatal("history edit reused old projection")
	}
	// A removed session and a newly created one with the same ID cannot share
	// the old projection. The cache is owned by the old history container.
	delete(a.byID, s.ID)
	s = a.makeSession(sessionMeta{ID: "refresh", Title: "Replacement"}, target{})
	s.loaded.Set(true)
	s.turns.Set([]turn{{ID: "replacement", Prompt: "replacement"}})
	got := read(0)
	if got.Title != "Replacement" || len(got.Messages) != 1 || got.Messages[0].Text != "replacement" {
		t.Fatal("same-ID replacement exposed old session history")
	}
}

func BenchmarkRemoteTranscriptRefresh(b *testing.B) {
	for _, count := range []int{500, 5_000, 50_000} {
		b.Run(fmt.Sprintf("turns=%d", count), func(b *testing.B) {
			history := remotePerformanceFixture(count)
			for _, stage := range []string{"snapshot", "pipeline"} {
				for _, state := range []string{"rebuild", "unchanged", "invalidated"} {
					b.Run(stage+"/"+state, func(b *testing.B) {
						cx := core.NewRoot(core.RootOptions{CheckCommits: true})
						defer cx.Dispose()
						turns := newSessionTurns(cx, history)
						turns.remoteSnapshot(0)
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							var snapshot remoteTranscriptSnapshot
							if state == "rebuild" {
								snapshot = snapshotRemoteTranscript(history, 0)
							} else {
								if state == "invalidated" {
									turns.Set(history)
								}
								snapshot = turns.remoteSnapshot(0)
							}
							if stage == "snapshot" {
								remotePerformanceSink = snapshot
								continue
							}
							messages, cursor, truncated := snapshot.messages()
							data, err := json.Marshal(remotewire.Transcript{ID: "fixture-v1", Title: "Remote performance fixture v1",
								Activity: &remotewire.SessionActivity{Delegations: snapshot.delegations(nil)},
								Messages: messages, Before: cursor, Truncated: truncated})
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
