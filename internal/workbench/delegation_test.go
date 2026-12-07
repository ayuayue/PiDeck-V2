//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestDelegationNoticeEnvelopeCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, text, id, state string
	}{
		{"ordinary", strings.Repeat("ordinary prompt ", 4096), "", ""},
		{"quoted run", "Review runId `worker-1`", "", ""},
		{"quoted agent", "Example\nAgent ID: worker-1\n", "", ""},
		{"quoted completion", "Example: [acp_delegate completed] runId `worker-1`", "", ""},
		{"dispatch", "Dispatched runId `worker-1`", "", ""},
		{"completed run", "[acp_delegate completed] runId `worker-1`", "worker-1", "已完成"},
		{"failed run", "[acp_delegate FAILED: test error] runId `worker-1`", "worker-1", "失败"},
		{"completed agent", "[acp_delegate completed]\nAgent ID: worker-1\n", "worker-1", "已完成"},
		{"failed agent", "[acp_delegate FAILED]\nAgent ID: worker-1\n", "worker-1", "失败"},
		{"surrounding whitespace", " \n[acp_delegate completed] runId `worker-1`\n\t", "worker-1", "已完成"},
		{"missing ID", "[acp_delegate completed]", "", ""},
		{"invalid ID", "[acp_delegate FAILED] runId `../worker`", "", ""},
		{"unknown status", "[acp_delegate running] runId `worker-1`", "", ""},
		{"XML completion", "<task-notification><task-id>worker-1</task-id><status>completed</status></task-notification>", "worker-1", "已完成"},
		{"XML failure", "<task-notification><task-id>worker-1</task-id><status>failed</status></task-notification>", "worker-1", "失败"},
		{"XML cancellation", "<task-notification><task-id>worker-1</task-id><status>cancelled</status></task-notification>", "worker-1", "已停止"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, state := delegationNotice(tc.text)
			if id != tc.id || state != tc.state {
				t.Fatalf("notice = (%q, %q), want (%q, %q)", id, state, tc.id, tc.state)
			}
		})
	}
}

func TestDelegationProjectionUsesTerminalNotice(t *testing.T) {
	var messages []piMessage
	err := json.Unmarshal([]byte(`[
		{"role":"user","content":"review"},
		{"role":"assistant","content":[
			{"type":"toolCall","id":"worker-1","name":"acp_delegate","arguments":{"agent":"reviewer","task":"Check changes"}},
			{"type":"toolCall","id":"workflow-1","name":"subagent","arguments":{"workflowScriptPath":"review.ts"}},
			{"type":"toolCall","id":"query-1","name":"subagent","arguments":{"action":"list"}}
		]},
		{"role":"toolResult","toolCallId":"worker-1","toolName":"acp_delegate","content":"Dispatched runId \u0060del_1\u0060"},
		{"role":"toolResult","toolCallId":"workflow-1","toolName":"subagent","content":"The async run is detached"},
		{"role":"user","content":"[acp_delegate completed] runId \u0060del_1\u0060"}
	]`), &messages)
	if err != nil {
		t.Fatal(err)
	}
	turns := turnsFromMessages(messages)
	entries := delegations(turns, nil)
	if len(entries) != 2 || entries[0].state != "已完成" || entries[0].turnID != turns[0].ID ||
		entries[1].Action != "工作流" || entries[1].state != "已转入后台" {
		t.Fatalf("delegated runs = %+v", entries)
	}
}

func TestDelegationHistoryShowsOriginalResults(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("driven headless; native runs verify pixels")
	}
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	var a *app
	var s *session
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newApp(cx)
		s = a.makeSession(sessionMeta{ID: "history", Title: "History"}, localTarget)
		var tools []toolRun
		for i := range 400 {
			tools = append(tools, toolRun{CallID: fmt.Sprint(i), Name: "subagent", Action: "子代理", Detail: fmt.Sprintf("Task %d", i), Output: fmt.Sprintf("Original result %d", i), Status: chat.Completed})
		}
		s.turns.Set([]turn{{ID: "one", Steps: []turnStep{{Tools: tools}}}})
		// The overview sits in a box of its own so the pane under it gets the
		// rest of the fixture: a list in no height mounts nothing.
		return core.View{Style: ui.FillRest, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(120)}, Children: []core.Node{a.delegationOverview(s)}},
			a.delegationPane(),
		}}
	}, nsgotest.Size(1100, 760))
	screen.Press("id:delegate-show-all")
	screen.WaitFor("id:delegate-history-list", 5*time.Second)
	screen.Press("id:delegate-history-toggle-399")
	screen.WaitFor("text:Original result 399", 5*time.Second)
	if a.delegationSession.GetUntracked() != s {
		t.Fatal("history opened a different session")
	}
	if len(screen.QueryMounted("role:button")) > 100 {
		t.Fatal("full delegation history was mounted eagerly")
	}
}
