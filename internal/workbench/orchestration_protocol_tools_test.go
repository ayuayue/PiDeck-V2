//go:build !js && !android && !ios

package workbench

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/orchestration"
)

func TestDelegationACPRequiresProtocolToolCompletion(t *testing.T) {
	a, screen, _, worker, _ := orchestrationFixture(t)
	finished := make(chan orchestration.Result, 1)
	var pending atomic.Bool
	var stop func()
	screen.Post(func() {
		worker.orchestrationID = "managed-worker"
		worker.acpSID, worker.acpTurnID = "thread", "main"
		worker.turns.Set([]turn{{ID: "main", Status: chat.Running}})
		worker.runningSig.Set(true)
		stop = a.watchDelegationCompletion(context.Background(), worker, "main", finished, &pending)
		a.applyACPUpdate(worker, acpUpdate{SessionID: "thread", Kind: "tool_call", ToolID: "command", ToolName: "commandExecution", Status: "in_progress"})
		a.acpFinish(worker, "main", "end_turn", nil)
	})
	screen.Settle()
	t.Cleanup(func() { screen.Post(func() { stop() }); screen.Settle() })
	select {
	case got := <-finished:
		t.Fatalf("main turn completion replaced the missing tool receipt: %+v", got)
	default:
	}
	if !pending.Load() {
		t.Fatal("unconfirmed protocol tool did not retain execution ownership")
	}
	for _, receipt := range []acpUpdate{
		{SessionID: "other-thread", Kind: "tool_call_update", ToolID: "command", Status: "completed"},
		{Kind: "tool_call_update", ToolID: "command", Status: "completed"},
		{SessionID: "thread", Kind: "tool_call_update", ToolID: "other-command", Status: "completed"},
		{SessionID: "thread", Kind: "tool_call_update", ToolID: "command", Status: "in_progress"},
	} {
		screen.Post(func() { a.applyACPUpdate(worker, receipt) })
		screen.Settle()
		select {
		case got := <-finished:
			t.Fatalf("unrelated or nonterminal receipt settled execution: %+v", got)
		default:
		}
	}
	screen.Post(func() {
		a.applyACPUpdate(worker, acpUpdate{SessionID: "thread", Kind: "tool_call_update", ToolID: "command", Status: "completed", SuppressContent: true})
	})
	screen.Settle()
	select {
	case got := <-finished:
		if got.Error != "" || pending.Load() {
			t.Fatalf("correlated tool completion failed: %+v pending=%v", got, pending.Load())
		}
	default:
		t.Fatal("protocol receipt did not wake the delegated execution after UI turn finish")
	}
}

func TestDelegationProtocolToolLedgerBoundaries(t *testing.T) {
	a, screen, _, worker, _ := orchestrationFixture(t)
	screen.Post(func() {
		worker.acpSID, worker.acpTurnID = "thread", "main"
		start := acpUpdate{SessionID: "thread", Kind: "tool_call", ToolID: "one"}
		a.observeDelegationTool(worker, start)
		if worker.orchestrationTools != nil {
			t.Error("ordinary session acquired delegated execution state")
		}
		worker.orchestrationID = "managed"
		for _, status := range []string{"completed", "failed", "cancelled"} {
			call := start
			call.ToolID = status
			a.observeDelegationTool(worker, call)
			a.observeDelegationTool(worker, acpUpdate{SessionID: "thread", Kind: "tool_call_update", ToolID: call.ToolID, Status: status})
			a.observeDelegationTool(worker, call)
			if worker.delegationToolsPending() {
				t.Errorf("terminal %s receipt was reopened by duplicate start", status)
			}
		}
		a.observeDelegationTool(worker, acpUpdate{SessionID: "thread", Kind: "tool_call"})
		if !worker.delegationToolsPending() {
			t.Error("missing tool identity was accepted as complete")
		}
		worker.orchestrationTools.Set(delegationProtocolTools{})
		for i := range 1025 {
			a.observeDelegationTool(worker, acpUpdate{SessionID: "thread", Kind: "tool_call_update", ToolID: fmt.Sprint(i), Status: "completed"})
		}
		if state := worker.orchestrationTools.GetUntracked(); !worker.delegationToolsPending() || len(state.completed) != 1024 {
			t.Error("tool limit did not retain bounded unknown execution state")
		}
	})
	screen.Settle()
}

func TestDelegationProtocolToolReceiptAfterCancellation(t *testing.T) {
	a, screen, _, worker, _ := orchestrationFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan orchestration.Result, 1)
	var pending atomic.Bool
	var stop func()
	screen.Post(func() {
		worker.orchestrationID = "managed"
		worker.acpSID, worker.acpTurnID = "thread", "main"
		worker.turns.Set([]turn{{ID: "main", Status: chat.Completed, End: time.Now()}})
		a.observeDelegationTool(worker, acpUpdate{SessionID: "thread", Kind: "tool_call", ToolID: "one"})
		stop = a.watchDelegationCompletion(ctx, worker, "main", finished, &pending)
	})
	screen.Settle()
	cancel()
	screen.Post(func() {
		a.applyACPUpdate(worker, acpUpdate{SessionID: "thread", Kind: "tool_call_update", ToolID: "one", Status: "completed"})
	})
	screen.Settle()
	screen.Post(func() { stop() })
	screen.Settle()
	if !pending.Load() || len(finished) != 0 {
		t.Fatal("late terminal tool receipt cleared cancelled execution ownership")
	}
}
