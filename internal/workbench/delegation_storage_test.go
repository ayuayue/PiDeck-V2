//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestDelegationDistinctCallsPreserveOrderAndReceipts(t *testing.T) {
	first := toolRun{CallID: "first", Name: "Agent", Action: "子代理", Output: "first result", Status: chat.Completed}
	second := toolRun{CallID: "second", Name: "workflow", Action: "工作流", Output: "workflow result", Status: chat.Completed}
	receipt := toolRun{CallID: "background", Name: "Agent", Action: "子代理",
		Output: "Agent started in background.\nAgent ID: worker-1\n", Status: chat.Completed}
	updated := first
	updated.Output = "latest result"
	held := toolRun{CallID: "held", Name: "subagent", Action: "子代理", Subagent: &piSubagentInfo{NotLaunched: true}}
	for _, tc := range []struct {
		name  string
		turns []turn
		live  []toolRun
		want  []delegation
	}{
		{"no history ignores live", nil, []toolRun{first}, nil},
		{"no recognized calls", []turn{{ID: "source", Steps: []turnStep{{Tools: []toolRun{
			held, {CallID: "ordinary", Name: "read", Action: "读取"}, {Name: "Agent", Action: "子代理"},
		}}}}}, nil, nil},
		{"live-only calls", []turn{{ID: "live source"}}, []toolRun{first, second, updated}, []delegation{
			{toolRun: updated, turnID: "live source", state: "已完成"},
			{toolRun: second, turnID: "live source", state: "已完成"},
		}},
		{"duplicates retain first order and source", []turn{
			{ID: "original", Steps: []turnStep{{Tools: []toolRun{first, held, second}}}},
			{ID: "later", Steps: []turnStep{{Tools: []toolRun{second, updated}}}},
		}, []toolRun{updated}, []delegation{
			{toolRun: updated, turnID: "original", state: "已完成"},
			{toolRun: second, turnID: "original", state: "已完成"},
		}},
		{"notice before receipt", []turn{
			{ID: "notice", Prompt: "[acp_delegate completed] runId `worker-1`"},
			{ID: "original", Steps: []turnStep{{Tools: []toolRun{receipt}}}},
		}, []toolRun{receipt}, []delegation{{toolRun: receipt, turnID: "original", state: "已完成"}}},
		{"duplicate live does not undo settlement", []turn{
			{ID: "original", Steps: []turnStep{{Tools: []toolRun{receipt}}}},
			{ID: "notice", Prompt: "[acp_delegate FAILED] runId `worker-1`"},
		}, []toolRun{receipt}, []delegation{{toolRun: receipt, turnID: "original", state: "失败"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := delegations(tc.turns, tc.live)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("projection = %+v, want %+v", got, tc.want)
			}
		})
	}
}
