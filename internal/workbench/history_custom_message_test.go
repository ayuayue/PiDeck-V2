//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestHistoryCustomMessageProjection(t *testing.T) {
	for _, tc := range []struct {
		name, content, kind, text, note, details string
		notices                                  []piSubagentNotice
	}{
		{name: "legacy", content: `"旧格式\n笔记"`, kind: "fixture-note", text: "旧格式\n笔记", note: "fixture-note"},
		{name: "blocks", content: `[{"type":"text","text":"a"},{"type":"thinking","thinking":"hidden"},{"type":"image","data":"invalid"},{"type":"text","text":"b"}]`, kind: "fixture-note", text: "ab", note: "fixture-note"},
		{name: "empty-string", content: `""`, kind: "fixture-note", note: "fixture-note"},
		{name: "null", content: `null`, kind: "fixture-note", note: "fixture-note"},
		{name: "empty-array", content: `[]`, kind: "fixture-note", note: "fixture-note"},
		{name: "invalid-array", content: `[{"type":"text","text":"partial"},42]`, kind: "fixture-note", note: "fixture-note"},
		{name: "object", content: `{}`, kind: "fixture-note", note: "fixture-note"},
		{name: "completion", content: `"[acp_delegate completed]\nAgent ID: worker1"`, kind: "fixture-note", text: "[acp_delegate completed]\nAgent ID: worker1", note: "子代理与工作流"},
		{name: "failure", content: `[{"type":"text","text":"[acp_delegate FAILED]\nAgent ID: worker1"}]`, kind: "fixture-note", text: "[acp_delegate FAILED]\nAgent ID: worker1", note: "子代理与工作流"},
		{name: "structured", content: `[{"type":"text","text":"background finished"}]`, kind: "subagent-notify", text: "background finished", note: "subagent-notify", details: `{"runs":[{"runId":"worker1","status":"completed"},{"runId":"invalid id","status":"failed"}]}`, notices: []piSubagentNotice{{RunID: "worker1", Status: "completed"}}},
	} {
		for _, attached := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/attached=%t", tc.name, attached), func(t *testing.T) {
				msg := piMessage{Role: "custom", Timestamp: 2000, CustomType: tc.kind, Content: json.RawMessage(tc.content), Details: json.RawMessage(tc.details)}
				content, details := bytes.Clone(msg.Content), bytes.Clone(msg.Details)
				msgs := []piMessage{msg}
				start := time.UnixMilli(2000)
				stepID := "custom"
				prompt := ""
				if attached {
					msgs = append([]piMessage{{Role: "user", Timestamp: 1000, Content: json.RawMessage(`"prompt"`)}}, msgs...)
					start, stepID, prompt = time.UnixMilli(1000), "h0-custom0", "prompt"
				}
				got := turnsFromMessages(msgs)
				want := []turn{{ID: "h0", Prompt: prompt, sourcePrompt: prompt, Start: start, End: time.UnixMilli(2000), Status: chat.Completed,
					Steps: []turnStep{{ID: stepID, Note: tc.note, Text: tc.text, Subagents: tc.notices}}}}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("custom message projection differs: got=%#v want=%#v", got, want)
				}
				if !bytes.Equal(msg.Content, content) || !bytes.Equal(msg.Details, details) {
					t.Fatal("projection changed the source message")
				}
			})
		}
	}
}
