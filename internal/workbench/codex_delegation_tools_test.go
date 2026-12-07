//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"testing"
)

func TestCodexDelegatedLateToolCompletionRequiresCorrelation(t *testing.T) {
	for _, delegated := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "delegated"}[delegated], func(t *testing.T) {
			x := &codexSession{thread: "thread", active: &codexActiveTurn{id: "turn", textItems: map[string]bool{}}}
			if delegated {
				x.delegatedTools = map[string]bool{}
			}
			var updates []acpUpdate
			c := &acpClient{codex: x}
			c.setHooks(acpHooks{update: func(u acpUpdate) { updates = append(updates, u) }})
			send := func(method, thread, turn, item, status string) {
				t.Helper()
				frame, err := json.Marshal(map[string]any{"method": method, "params": map[string]any{
					"threadId": thread, "turnId": turn, "item": codexItem{ID: item, Type: "commandExecution", Status: status},
				}})
				if err != nil || !x.dispatch(c, frame) {
					t.Fatalf("dispatch failed: %v", err)
				}
			}
			send("item/started", "thread", "turn", "command", "inProgress")
			if len(updates) != 1 {
				t.Fatalf("missing initial tool event: %+v", updates)
			}
			x.active = nil // prompt sender has consumed turn/completed.
			for _, identity := range [][3]string{{"other-thread", "turn", "command"}, {"thread", "old-turn", "command"}, {"thread", "turn", "unknown"}, {"thread", "", "command"}} {
				send("item/completed", identity[0], identity[1], identity[2], "completed")
			}
			if len(updates) != 1 {
				t.Fatalf("uncorrelated late notification was forwarded: %+v", updates)
			}
			send("item/completed", "thread", "turn", "command", "completed")
			if !delegated {
				if len(updates) != 1 {
					t.Fatal("ordinary session changed its late notification behavior")
				}
				return
			}
			if len(updates) != 2 || !updates[1].SuppressContent || updates[1].ToolID != "command" || updates[1].Status != "completed" {
				t.Fatalf("missing correlated evidence-only receipt: %+v", updates)
			}
		})
	}
}

func TestCodexToolNonterminalStatusIsNotCompletion(t *testing.T) {
	for _, status := range []string{"inProgress", "running", "unknown"} {
		u := codexToolUpdate("thread", codexItem{Type: "commandExecution", ID: "command", Status: status}, true)
		if u.Status == "completed" {
			t.Fatalf("nonterminal status %s became completion", status)
		}
	}
}
