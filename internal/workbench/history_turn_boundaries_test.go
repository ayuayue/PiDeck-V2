//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestHistoryTurnBoundariesPreserveProjection(t *testing.T) {
	stamp := time.UnixMilli(1000)
	message := func(role, text string) piMessage {
		raw, err := json.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		return piMessage{Role: role, Timestamp: 1000, Content: raw, CustomType: "note", Summary: text}
	}
	base := func(id string) turn {
		return turn{ID: id, Status: chat.Completed, Start: stamp, End: stamp}
	}
	note, summary, branch := base("h0"), base("h1"), base("h2")
	note.Steps = []turnStep{{ID: "custom", Note: "note", Text: "prefix"}}
	summary.Steps = []turnStep{{ID: "summary", Note: "上下文摘要", Text: "compact"}}
	branch.Steps = []turnStep{{ID: "summary", Note: "上下文摘要", Text: "branch"}}
	answer, question, empty := base("h0"), base("h1"), base("h2")
	answer.Final = "answer"
	answer.Steps = []turnStep{{ID: "h0-custom0", Note: "note", Text: "attached"}, {ID: "h0-sum", Note: "上下文摘要", Text: "compact"}}
	question.Prompt, question.sourcePrompt = "question", "question"
	question.Final = "reply"
	question.Steps = []turnStep{{ID: "h1-sum", Note: "上下文摘要", Text: "branch"}}
	bash, afterBash := base("h0"), base("h1")
	bash.Tools = 1
	bash.Steps = []turnStep{{ID: "h0-bash0", Tools: []toolRun{{CallID: "bash-0", Name: "bash", Action: "运行", Detail: "pwd", Invocation: "pwd", Output: "here", Status: chat.Completed}}}}
	afterBash.Prompt, afterBash.sourcePrompt = "question", "question"
	bashMessage := message("bashExecution", "")
	bashMessage.Command, bashMessage.Output = "pwd", "here\n"
	for _, tc := range []struct {
		name string
		msgs []piMessage
		want []turn
	}{
		{name: "nil"},
		{name: "ignored", msgs: []piMessage{message("toolResult", "orphan"), message("unknown", "ignored")}},
		{name: "standalone-notes", msgs: []piMessage{message("custom", "prefix"), message("compactionSummary", "compact"), message("branchSummary", "branch")}, want: []turn{note, summary, branch}},
		{name: "implicit-and-user-turns", msgs: []piMessage{message("assistant", "answer"), message("custom", "attached"), message("compactionSummary", "compact"), message("user", "question"), message("assistant", "reply"), message("branchSummary", "branch"), message("user", "")}, want: []turn{answer, question, empty}},
		{name: "bash-before-user", msgs: []piMessage{bashMessage, message("user", "question")}, want: []turn{bash, afterBash}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, err := json.Marshal(tc.msgs)
			if err != nil {
				t.Fatal(err)
			}
			got := turnsFromMessages(tc.msgs)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("turn boundaries changed: got=%#v want=%#v", got, tc.want)
			}
			after, err := json.Marshal(tc.msgs)
			if err != nil || string(after) != string(before) {
				t.Fatal("projection changed the input messages")
			}
		})
	}
}
