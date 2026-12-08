//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
	"time"
)

// The scheduler holds e.mu. Only fully stopped, independently recorded failure
// evidence can pause dispatch; it never substitutes a display-only tool state.
func (e *Engine) pauseWorkflowForRepair(ctx context.Context, status WorkflowStatus) (bool, error) {
	run := status.Run
	if run.State != Running || run.Template != "implement_review" || run.Generation != 0 {
		return false, nil
	}
	for _, node := range run.Nodes {
		if _, running := e.running[node.TaskID]; running {
			return false, nil
		}
	}
	for _, task := range status.Tasks {
		if task.State != Failed || (task.Role != "review" && task.Role != "verify") {
			continue
		}
		if _, err := PrepareWorkflowRepair(run.Scope, status, task.ID, time.Now()); err != nil {
			continue
		}
		if _, err := e.planWorkflowRepair(ctx, run.Scope, status, task.ID); err != nil {
			if errors.Is(err, ErrConflict) {
				return false, nil
			}
			return false, err
		}
		run.State = RepairPending
		run.Error = "workflow paused for explicit repair or cancellation"
		return true, e.saveWorkflow(ctx, run)
	}
	return false, nil
}
