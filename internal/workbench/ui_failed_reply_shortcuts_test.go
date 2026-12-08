//go:build !js && !android && !ios

package workbench

import (
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestFailureReplyShortcutsReachable(t *testing.T) {
	a, screen, s := chatDesignFixture(t, 0)
	screen.WaitUntil(5*time.Second, func() bool { return !a.quickReplies.loading.GetUntracked() })
	failed := s.turns.GetUntracked()[0]
	failed.Status, failed.Final, failed.Err = chat.Failed, "", "connection lost"
	setTurn := func(tt turn) {
		t.Helper()
		screen.Post(func() { s.turns.Set([]turn{tt}) })
		screen.Settle()
	}
	setTurn(failed)
	for _, text := range []string{"继续", "重新排查", "检查报错并修复", "重试一次"} {
		screen.Find("id:failure-reply-action-" + text)
	}
	if screen.Exists("id:chat-reply") {
		t.Fatal("fixture should offer failure shortcuts without a reply body")
	}

	failed.Final = "partial reply"
	setTurn(failed)
	screen.Find("id:failure-reply-action-继续")
	failed.Retry.Attempt = 3
	setTurn(failed)
	screen.Find("id:turn-retry-card")
	screen.Find("id:failure-reply-action-继续")

	for _, state := range []struct {
		name string
		edit func()
		undo func()
	}{
		{"retry fork", func() { s.retrying.Set(true) }, func() { s.retrying.Set(false) }},
		{"pending question", func() { s.askPending.Set(1) }, func() { s.askPending.Set(0) }},
		{"image mode", func() { s.agentMode.Set(modeImage) }, func() { s.agentMode.Set(modeNormal) }},
		{"later turn", func() { s.turns.Set([]turn{failed, {ID: "later", Status: chat.Running}}) }, func() { s.turns.Set([]turn{failed}) }},
	} {
		t.Run(state.name, func(t *testing.T) {
			screen.Post(state.edit)
			screen.Settle()
			if screen.Exists("id:failure-reply-actions") {
				t.Fatal("failure shortcuts remain available")
			}
			screen.Post(state.undo)
			screen.Settle()
			screen.Find("id:failure-reply-action-继续")
		})
	}

	for _, status := range []chat.Status{chat.Completed, chat.Cancelled, chat.Waiting, chat.Running} {
		tt := failed
		tt.Status = status
		setTurn(tt)
		if screen.Exists("id:failure-reply-actions") {
			t.Fatalf("failure shortcuts remain for status %v", status)
		}
	}
}

func TestFailureReplyShortcutsSendOwnText(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless submission regression")
	}
	for _, backend := range []string{"pi", "acp"} {
		for _, text := range []string{"继续", "Check again"} {
			t.Run(backend+"/"+text, func(t *testing.T) {
				a, screen, s := chatDesignFixture(t, 0)
				screen.WaitUntil(5*time.Second, func() bool { return !a.quickReplies.loading.GetUntracked() })
				data, err := prepareReplyShortcuts(replyShortcuts{Version: 1, ReplyActions: []replyActionRule{
					{Text: "继续", Triggers: []replyActionTrigger{{Kind: "onFailure"}}},
					{Text: "Check again", Triggers: []replyActionTrigger{{Kind: "onFailure"}}},
				}}, true)
				if err != nil {
					t.Fatal(err)
				}
				screen.Post(func() {
					a.trustProject(a.workspaceFor(s.Target, s.WS))
					a.quickReplies.data.Set(data)
					s.backend = backend
					s.starting = true // Record the prompt without launching a backend.
					s.turns.Set([]turn{{ID: "failed", Status: chat.Failed, Err: "connection lost"}})
					s.draft.Set("keep draft")
					s.images.Set([]remotewire.Image{{MimeType: "image/png", Data: queueTestPNG(t)}})
					s.pasteFiles.Set([]pastedText{{Name: "notes.md", Text: "keep attachment"}})
				})
				screen.Settle()
				if got := len(screen.Query("id:failure-reply-action-继续")); got != 1 {
					t.Fatalf("continue buttons = %d, want one", got)
				}
				screen.Press("id:failure-reply-action-" + text)
				turns := s.turns.GetUntracked()
				if len(turns) != 2 || turns[1].Prompt != text || len(turns[1].Images) != 0 {
					t.Fatalf("shortcut submission = %+v", turns)
				}
				if s.draft.GetUntracked() != "keep draft" || len(s.images.GetUntracked()) != 1 ||
					len(s.pasteFiles.GetUntracked()) != 1 || s.pasteFiles.GetUntracked()[0].Text != "keep attachment" {
					t.Fatal("shortcut consumed the draft or attachments")
				}
				if a.activeID.GetUntracked() != s.ID || len(a.byID) != 1 {
					t.Fatal("shortcut left the current conversation")
				}
				if screen.Exists("id:failure-reply-actions") {
					t.Fatal("old failure shortcuts remained after submission")
				}
			})
		}
	}
}

func TestFailureContinueWithNoReplyRules(t *testing.T) {
	a, screen, s := chatDesignFixture(t, 0)
	screen.WaitUntil(5*time.Second, func() bool { return !a.quickReplies.loading.GetUntracked() })
	screen.Post(func() {
		a.quickReplies.data.Set(replyShortcuts{Version: 1})
		s.turns.Set([]turn{{ID: "failed", Status: chat.Failed, Err: "connection lost"}})
	})
	screen.Settle()
	screen.Find("id:failure-reply-action-继续")
	screen.Post(func() { s.dropPending.Set(1) })
	screen.Settle()
	if screen.Enabled("id:failure-reply-action-继续") {
		t.Fatal("failure shortcut enabled while attachments are loading")
	}
	screen.Post(func() { a.sendShortcut(s, "继续") })
	if len(s.turns.GetUntracked()) != 1 {
		t.Fatal("disabled shortcut submitted a turn")
	}
	screen.Post(func() { s.dropPending.Set(0) })
	screen.Settle()
	if !screen.Enabled("id:failure-reply-action-继续") {
		t.Fatal("failure shortcut did not become available after attachment loading")
	}
}
