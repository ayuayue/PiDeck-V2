//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSubagentResultRecognitionAndReplay(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  piMessage
		want string
	}{
		{"agent", piMessage{Role: "custom", Content: json.RawMessage(`"<task-notification><task-id>job-1</task-id><status>failed</status><result>Child conclusion</result></task-notification>"`)}, "失败"},
		{"acp", piMessage{Role: "custom", Content: json.RawMessage("\"[acp_delegate completed] runId `job-1`\\nChild conclusion\"")}, "已完成"},
		{"pi-subagents", piMessage{Role: "custom", CustomType: "subagent-notify", Content: json.RawMessage(`"Child conclusion"`), Details: json.RawMessage(`{"runs":[{"runId":"job-1","status":"stopped"}]}`)}, "已停止"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turns := turnsFromMessages([]piMessage{
				{Role: "user", Content: json.RawMessage(`"Parent task"`)},
				{Role: "assistant", Content: json.RawMessage(`"Parent final answer"`)},
				tc.msg,
			})
			if len(turns) != 1 || turns[0].Final != "Parent final answer" {
				t.Fatalf("late notice changed parent answer: %+v", turns)
			}
			results := delegationResults(turns[0].Steps[0])
			if len(results) != 1 || results[0].id != "job-1" || results[0].state != tc.want {
				t.Fatalf("replayed results = %+v", results)
			}
			if tc.name == "agent" && delegationResultText(turns[0].Steps[0]) != "Child conclusion" {
				t.Fatal("notification metadata leaked into the child conclusion")
			}
		})
	}
	for _, step := range []turnStep{
		{Text: "<task-notification><task-id>job-1</task-id><status>completed</status></task-notification>"},
		{Note: "ordinary", Text: "Example: <task-notification><task-id>job-1</task-id><status>completed</status></task-notification>"},
		{Note: "subagent-notify", Text: "Malformed notice"},
	} {
		if got := delegationResults(step); len(got) != 0 {
			t.Fatalf("ordinary prose became child output: %+v", got)
		}
	}
}

func TestSubagentResultDoesNotDuplicateMirroredFinal(t *testing.T) {
	answer := "Parent final answer"
	tr := turn{Final: answer, Steps: []turnStep{
		{ID: "answer", Text: answer},
		{ID: "notice", Note: "subagent-notify", Text: "Child conclusion", Subagents: []piSubagentNotice{{RunID: "job-1", Status: "completed"}}},
	}}
	if exportFinal(tr) != "" || mirroredFinalStep(tr) != 0 {
		t.Fatal("late result duplicated the already rendered parent final answer")
	}
	if got := renderSessionMarkdown(exportData{Turns: []turn{tr}}); strings.Count(got, answer) != 1 {
		t.Fatalf("raw export repeated the final answer: %s", got)
	}
}

func TestSubagentResultDisclosureIsIndependentOfParent(t *testing.T) {
	a, screen, s := startNativeSurfaceApp(t)
	screen.SetEnvironment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop})
	notice := "<task-notification><task-id>job-1</task-id><status>failed</status><result>Child conclusion</result></task-notification>"
	onNativeUI(t, screen, a, func() {
		s.turns.Set([]turn{{ID: "parent", Prompt: "Parent task", Final: "Parent final answer", Status: chat.Completed, Tools: 1, Steps: []turnStep{
			{ID: "dispatch", Tools: []toolRun{{CallID: "dispatch", Name: "Agent", Action: "子代理", Detail: "Review changes", Status: chat.Completed,
				Output: "Agent started in background.\nAgent ID: job-1"}}},
			{ID: "answer", Text: "Parent final answer"},
		}}})
		s.runningSig.Set(false)
		content, err := json.Marshal(notice)
		if err != nil {
			t.Error(err)
			return
		}
		raw, err := json.Marshal(piMessage{Role: "custom", Content: content})
		if err != nil {
			t.Fatal(err)
		}
		a.messageEnded(s, piEvent{Message: raw})
	})
	var noteID string
	onNativeUI(t, screen, a, func() {
		turns := s.turns.GetUntracked()
		if len(turns) != 2 || turns[0].Final != "Parent final answer" || turns[0].Status != chat.Completed || s.busyNow() {
			t.Fatalf("late result changed parent state: %+v", turns)
		}
		noteID = turns[1].Steps[0].ID
	})
	toggle := "id:subagent-result-toggle-" + noteID
	screen.WaitFor(toggle+" >> text:子代理结果", 5*time.Second)
	screen.WaitFor(toggle+" >> text:Review changes · 失败", 5*time.Second)
	if screen.Exists("text:Child conclusion") || screen.Exists("id:subagent-result-body-"+noteID) {
		t.Fatal("late child conclusion was expanded by default")
	}
	if screen.Exists("text:这一轮没有完成，可以重试。") {
		t.Fatal("child failure was presented as a failed parent turn")
	}
	if len(screen.Query("text:Parent final answer")) != 1 || len(screen.Query("id:chat-reply-header")) != 1 {
		t.Fatal("child result duplicated the parent reply or its identity")
	}
	screen.Press(toggle)
	screen.WaitFor("text:Child conclusion", 5*time.Second)
	if screen.Exists("text:job-1failedChild conclusion") {
		t.Fatal("notification envelope was mixed into the result body")
	}
	shot(screen, "subagents/late-result-expanded")
	// Rebuilding and another result must preserve this disclosure only.
	onNativeUI(t, screen, a, func() {
		a.addNote(s, "delegation-job-2", "子代理与工作流", "[acp_delegate completed] runId `job-2`\nSecond child conclusion", chat.Completed)
	})
	screen.WaitFor("text:Child conclusion", 5*time.Second)
	if screen.Exists("text:Second child conclusion") {
		t.Fatal("new child result inherited another result's disclosure")
	}
	screen.Press(toggle)
	screen.WaitForGone("text:Child conclusion", 5*time.Second)
	screen.Focus(toggle)
	screen.Key("enter")
	screen.WaitFor("text:Child conclusion", 5*time.Second)
	screen.Press(toggle)
	screen.Resize(1000, 760)
	shot(screen, "subagents/late-result-collapsed")

	// Replay attaches the result to the original turn: it still remains
	// discoverable when that turn's process is folded.
	onNativeUI(t, screen, a, func() {
		turns := s.turns.GetUntracked()
		turns[0].Steps = append(turns[0].Steps, turns[1].Steps[0])
		s.turns.Set(turns[:1])
	})
	screen.WaitFor(toggle, 5*time.Second)
	if screen.Exists("text:Child conclusion") || len(screen.Query("text:Parent final answer")) != 1 {
		t.Fatal("folded replay hid the result header or duplicated the answer")
	}
}
