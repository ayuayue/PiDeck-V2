//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionContinuationQueuedPiCallbacksKeepNativeOwner(t *testing.T) {
	a, screen, s, _, _ := orchestrationFixture(t)
	var owner *session
	t.Cleanup(func() {
		screen.Post(func() {
			s.engine = nil
			if owner != nil {
				owner.engine = nil
			}
		})
		screen.Settle()
	})
	var generation uint64
	var before, after piEvent
	if err := json.Unmarshal([]byte(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"before "}}`), &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"after"}}`), &after); err != nil {
		t.Fatal(err)
	}
	screen.Post(func() {
		s.engine = &piClient{}
		s.engine.setHooks(hooks{})
		s.loaded.Set(true)
		s.turns.Set([]turn{{ID: "source", Prompt: "source request", Status: chat.Completed}})
		s.continuationLive = &continuationLiveSession{}
		generation = s.piGeneration.Load()
		status := "source status"
		// These callbacks reach the graph only after the owner transfer below.
		a.onPiUIGeneration(s, generation, uiRequest{Method: "set_editor_text", Text: "source draft"})
		a.onPiUIGeneration(s, generation, uiRequest{Method: "setStatus", StatusKey: "source", StatusText: &status})
		a.onPiEventGeneration(s, generation, piEvent{Type: "agent_start"})
		a.onDeltaGeneration(s, generation, before)
		owner = a.retainContinuationOwner(s, "s1")
		s.turns.Set([]turn{{ID: "target", Prompt: "target request", Status: chat.Running}})
		s.draft.Set("target draft")
		a.onDeltaGeneration(s, generation, after)
	})
	screen.WaitUntil(time.Second, func() bool {
		return owner != nil && owner.streamText.GetUntracked() == "before after" && owner.draft.GetUntracked() == "source draft"
	})
	if owner.extStatus["source"] != "source status" || !owner.busyNow() || s.draft.GetUntracked() != "target draft" || s.streamText.GetUntracked() != "" {
		t.Fatal("source callback updated the new target or lost its original owner")
	}
	screen.Post(func() {
		a.selectSession(owner)
		if a.active() != s {
			t.Error("hidden-owner notification opened a second chat")
		}
		// A close after transfer must still revoke callbacks from both hook sets.
		a.onPiUIGeneration(s, generation, uiRequest{Method: "set_editor_text", Text: "stale draft"})
		owner.piGeneration.Add(1)
		owner.engine = nil // The graph-only fake has no process or pipe to close.
	})
	screen.Settle()
	if owner.draft.GetUntracked() != "source draft" {
		t.Fatal("closed source accepted a queued callback")
	}
	screen.Post(func() {
		a.retireContinuationOwners(s, s.continuationLive)
		s.continuationLive = nil
		if a.byID[owner.ID] != nil || len(s.continuationPiOwners) != 0 {
			t.Error("closed group retained hidden native owners")
		}
	})
	screen.Settle()
}
