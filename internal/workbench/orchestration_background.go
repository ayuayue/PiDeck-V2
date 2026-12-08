//go:build !js && !android && !ios

package workbench

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/orchestration"
)

// Background observations may withhold completion, but presentation text is
// never evidence that detached work finished. Only correlated backend metadata
// can settle the supported pi-subagents receipt.
func delegationBackgroundOutcome(turns []turn, live []toolRun) (bool, string) {
	calls := make(map[string]toolRun)
	for _, t := range turns {
		for _, step := range t.Steps {
			for _, run := range step.Tools {
				calls[run.CallID] = run
			}
		}
	}
	for _, run := range live {
		if _, recorded := calls[run.CallID]; !recorded {
			calls[run.CallID] = run
		}
	}
	notices := make(map[string]string)
	for _, t := range turns {
		for _, step := range t.Steps {
			for _, notice := range step.Subagents {
				previous := notices[notice.RunID]
				// A late completed notification cannot erase a recorded failure.
				if previous != "failed" && previous != "stopped" {
					notices[notice.RunID] = notice.Status
				}
			}
		}
	}
	pending := false
	for _, run := range calls {
		if run.CallID == "" {
			continue
		}
		switch run.Name {
		case "subagent", "Agent", "agent", "delegate", "acp_delegate", "SubagentWorkflow", "task":
		default:
			continue
		}
		if run.Subagent != nil && run.Subagent.NotLaunched {
			continue
		}
		if run.Status == chat.Running || run.Status == chat.Waiting || run.IsError || run.Status == chat.Failed || run.Status == chat.Cancelled {
			pending = true
			continue
		}
		if run.Name == "subagent" && run.Subagent != nil && piSubagentID.MatchString(run.Subagent.AsyncID) {
			switch notices[run.Subagent.AsyncID] {
			case "completed":
			case "failed", "stopped":
				return true, "worker background task did not complete normally"
			default:
				pending = true
			}
			continue
		}
		// Legacy receipts without structured correlation stay unresolved even
		// when a prompt or note quotes a matching completion envelope.
		if run.subagentID() != "" || strings.Contains(run.Output, "The async run is detached") ||
			strings.HasPrefix(run.Output, "Agent started in background.") || run.Name == "SubagentWorkflow" {
			pending = true
		}
	}
	return pending, ""
}

// This watcher belongs to the executor's lifetime, not the visible page. Its
// atomic observation is read only by cleanup, outside the graph goroutine.
func (a *app) watchDelegationCompletion(ctx context.Context, worker *session, turnID string, finished chan<- orchestration.Result, backgroundPending *atomic.Bool) func() {
	a.protocolTools(worker)
	var stop func()
	a.cx.Batch(func() {
		stop = a.cx.Effect(func() {
			// Cancellation cannot be cleared by a late completion notification.
			if ctx.Err() != nil {
				return
			}
			pending, backgroundError := delegationBackgroundOutcome(worker.turns.Get(), worker.liveTools.Get())
			protocolPending := worker.delegationToolsPending()
			pending = pending || protocolPending
			backgroundPending.Store(pending)
			status, why := taskTurnOutcome(worker, turnID)
			if status == "" {
				return
			}
			if status == taskOK {
				if backgroundError != "" {
					why = backgroundError
				} else if pending || worker.busy() {
					return
				}
			} else if why == "" {
				why = "worker did not finish normally"
			}
			stop()
			output := ""
			for _, t := range worker.turns.GetUntracked() {
				if t.ID == turnID {
					output = delegationTurnOutput(t)
					break
				}
			}
			finished <- orchestration.Result{Output: output, Error: why}
		})
	})
	return stop
}
