//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestRemoteTranscriptPiTargetedUpdates(t *testing.T) {
	a, serve := remoteReadsFixture(t)
	a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
	s := a.makeSession(sessionMeta{ID: "pi-targeted", Title: "Pi"}, target{})
	s.loaded.Set(true)
	history, _ := remoteSnapshotFixture()
	last := len(history) - 1
	// Repeated IDs must still update and navigate to the final occurrence.
	history[last] = turn{ID: history[0].ID, Status: chat.Running, Start: a.cx.Now()}
	s.turns.Set(history)
	old := s.turns.remoteSnapshot(0)
	oldMessages, _, _ := old.messages()
	oldDelegations := old.delegations(nil)
	read := func() {
		t.Helper()
		for _, before := range []int{0, 25} {
			var got remotewire.Transcript
			var err error
			serve(func() { got, err = a.remoteTranscript(s.ID, before) })
			want, cursor, truncated := remoteMessages(s.turns.GetUntracked(), before)
			if err != nil || !reflect.DeepEqual(got.Messages, want) || got.Before != cursor || got.Truncated != truncated ||
				!reflect.DeepEqual(got.Activity.Delegations, remoteDelegations(s.turns.GetUntracked(), nil)) {
				t.Fatalf("Pi update differs from current history at cursor %d: %v", before, err)
			}
		}
		messages, _, _ := old.messages()
		if !reflect.DeepEqual(messages, oldMessages) || !reflect.DeepEqual(old.delegations(nil), oldDelegations) {
			t.Fatal("Pi update changed an in-flight snapshot")
		}
	}
	apply := func(msg piMessage) {
		t.Helper()
		data, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		cache := s.turns.remote
		a.applyEvent(s, piEvent{Type: "message_end", Message: data})
		if s.turns.remote != cache || !s.turns.remoteTailDirty {
			t.Fatal("Pi final-turn write discarded or eagerly rebuilt historical projection")
		}
	}
	read()
	apply(piMessage{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"original prompt"},{"type":"image","mimeType":"image/png","data":"AQID"}]`)})
	current := s.turns.GetUntracked()[last]
	if current.Prompt != "original prompt" || current.sourcePrompt != current.Prompt || len(current.Images) != 1 {
		t.Fatal("backend input lost prompt provenance or image")
	}
	apply(piMessage{Role: "user", Content: json.RawMessage(`"expanded local echo"`)})
	if s.turns.GetUntracked()[last].Prompt != "original prompt" {
		t.Fatal("backend echo replaced the local prompt")
	}
	apply(piMessage{Role: "custom", Content: json.RawMessage("\"[acp_delegate FAILED] runId `worker-3`\"")})
	current = s.turns.GetUntracked()[last]
	if len(current.Steps) != 1 || current.Steps[0].Note == "" || current.Prompt != "original prompt" {
		t.Fatal("active completion notice did not remain a note in the original turn")
	}
	read()

	usage := &piUsage{Input: 7, Output: 3, Total: 10}
	usage.Cost.Total = 0.25
	s.liveTools.Set([]toolRun{{CallID: "known", Name: "Agent", Action: "子代理", Status: chat.Completed, Output: "authoritative result"}})
	s.streamText.Set("temporary text")
	s.streamThinking.Set("temporary thinking")
	apply(piMessage{Role: "assistant", Model: "fixture-model", DurationMs: 12, Usage: usage,
		Content: json.RawMessage(`[{"type":"thinking","thinking":"reason"},{"type":"text","text":"before"},{"type":"toolCall","id":"known","name":"Agent","arguments":{}},{"type":"text","text":"after"},{"type":"toolCall","id":"new","name":"read","arguments":{"path":"fixture.txt"}}]`)})
	current = s.turns.GetUntracked()[last]
	step := current.Steps[len(current.Steps)-1]
	if current.Msgs != 1 || current.Tools != 2 || current.Model != "fixture-model" ||
		current.Usage.Total != 10 || s.usage.GetUntracked().Total != 10 || current.Usage.Cost != 0.25 ||
		step.Thinking != "reason" || step.Text != "before\n\nafter" || step.TextAt != 0 || step.Think != 12*time.Millisecond ||
		len(step.Tools) != 2 || step.Tools[0].CallID != "known" || step.Tools[0].Status != chat.Completed ||
		step.Tools[0].Output != "authoritative result" || step.Tools[1].CallID != "new" || step.Tools[1].Status != chat.Running {
		t.Fatal("assistant commit changed content/tool order, model, usage or duration")
	}
	if s.streamText.GetUntracked() != "" || s.streamThinking.GetUntracked() != "" || len(s.liveTools.GetUntracked()) != 0 {
		t.Fatal("assistant commit did not clear live output")
	}
	read()

	s.liveText.WriteString("streamed final")
	apply(piMessage{Role: "assistant", StopReason: "error", ErrorMsg: "fixture failure"})
	current = s.turns.GetUntracked()[last]
	if current.Final != "streamed final" || current.Msgs != 2 || current.Status != chat.Failed || current.Err != "fixture failure" ||
		s.status.GetUntracked() != statusFailed || current.Usage.Total != 10 {
		t.Fatal("stream fallback or failed assistant state changed")
	}
	read()
}

func TestPiTargetedUpdateEmptyAndAppend(t *testing.T) {
	for _, name := range []string{"empty assistant", "empty input", "completed input", "idle notice"} {
		t.Run(name, func(t *testing.T) {
			a, _ := remoteReadsFixture(t)
			s := a.makeSession(sessionMeta{ID: name}, target{})
			if name == "completed input" || name == "idle notice" {
				s.turns.Set([]turn{{ID: "completed", Prompt: "keep", Status: chat.Completed}})
			}
			old := s.turns.remoteSnapshot(0)
			cache := s.turns.remote
			reads := 0
			memo := core.NewMemo(a.cx, func() int { reads++; return len(s.turns.Get()) })
			switch name {
			case "empty assistant":
				a.commitAssistant(s, piMessage{Role: "assistant", Content: json.RawMessage(`"no turn"`)})
				memo.Get()
				if len(s.turns.GetUntracked()) != 0 || reads != 2 || s.turns.remote != cache {
					t.Fatal("empty assistant created a turn, lost notification or discarded unchanged history")
				}
			case "idle notice":
				a.recordPiInput(s, piMessage{Role: "custom", Content: json.RawMessage("\"[acp_delegate FAILED] runId `worker-3`\"")})
				turns := s.turns.GetUntracked()
				if len(turns) != 2 || !turns[1].System || turns[1].Status != chat.Failed || turns[0].Prompt != "keep" || s.busyNow() {
					t.Fatal("idle notice changed parent state or lost its terminal note")
				}
			default:
				a.recordPiInput(s, piMessage{Role: "user", Content: json.RawMessage(`"new prompt"`)})
				turns := s.turns.GetUntracked()
				if len(turns) != old.turnCount+1 || turns[len(turns)-1].Prompt != "new prompt" || !turns[len(turns)-1].running() {
					t.Fatal("backend input did not append a new running turn")
				}
			}
			if name == "idle notice" && s.turns.remote != nil {
				t.Fatal("system note insertion retained the old history projection")
			}
			if (name == "empty input" || name == "completed input") && s.turns.remote != cache {
				t.Fatal("appended input discarded the immutable history prefix")
			}
			got := s.turns.remoteSnapshot(0)
			messages, cursor, truncated := got.messages()
			want, wantCursor, wantTruncated := remoteMessages(s.turns.GetUntracked(), 0)
			if !reflect.DeepEqual(messages, want) || cursor != wantCursor || truncated != wantTruncated ||
				!reflect.DeepEqual(got.delegations(nil), remoteDelegations(s.turns.GetUntracked(), nil)) {
				t.Fatal("empty or appended history differs from the full projection")
			}
		})
	}
}
