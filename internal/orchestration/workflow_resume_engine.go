//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
)

type workflowResumeStore interface {
	ResumeWorkflowRepair(context.Context, Scope, string, WorkflowResumeRequest) (Workflow, bool, error)
}

// ResumeWorkflowRepair grants a staged generation permission to run. The
// durable receipt is committed before the scheduler is started; duplicate
// requests only observe the existing receipt and never start another one.
func (e *Engine) ResumeWorkflowRepair(ctx context.Context, scope Scope, id string, request WorkflowResumeRequest) (WorkflowStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.fault != nil {
		return WorkflowStatus{}, e.fault
	}
	if e.closed || e.lifetime.Err() != nil {
		return WorkflowStatus{}, errors.New("orchestration is closed")
	}
	store, ok := e.store.(workflowResumeStore)
	if !ok {
		return WorkflowStatus{}, errors.New("workflow resume persistence unavailable")
	}
	status, err := e.workflowSnapshot(ctx, scope.Owner, id, false)
	if err != nil {
		return status, err
	}
	// Duplicate receipts remain observable while their new attempts are active.
	// Only the first grant must exclude every old execution registration.
	if status.Run.Resume == nil {
		for _, node := range status.Run.Nodes {
			if _, running := e.running[node.TaskID]; running {
				return status, ErrConflict
			}
		}
	}
	run, created, err := store.ResumeWorkflowRepair(ctx, scope, id, request)
	if err != nil {
		return status, err
	}
	status.Run = run
	if !created {
		return status, nil
	}
	e.startWorkflow(run)
	e.notify()
	return status, nil
}
