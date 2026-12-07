//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
)

type workflowRepairStore interface {
	StageWorkflowRepair(context.Context, Scope, string, WorkflowRepairRequest, int) (WorkflowRepairRecord, bool, error)
}

// StageWorkflowRepair serializes replacement with dispatch, cancellation and
// executor callbacks. Admission remains paused and never starts a scheduler.
func (e *Engine) StageWorkflowRepair(ctx context.Context, scope Scope, id string, request WorkflowRepairRequest) (WorkflowRepairRecord, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.fault != nil {
		return WorkflowRepairRecord{}, e.fault
	}
	if e.closed || e.lifetime.Err() != nil {
		return WorkflowRepairRecord{}, errors.New("orchestration is closed")
	}
	store, ok := e.store.(workflowRepairStore)
	if !ok {
		return WorkflowRepairRecord{}, errors.New("workflow repair persistence unavailable")
	}
	status, err := e.workflowSnapshot(ctx, scope.Owner, id, false)
	if err != nil {
		return WorkflowRepairRecord{}, err
	}
	// A durable terminal projection alone does not end the old executor's
	// ownership. Its callback must also finish before the projection is replaced.
	for _, node := range status.Run.Nodes {
		if _, running := e.running[node.TaskID]; running {
			return WorkflowRepairRecord{}, ErrConflict
		}
	}
	record, created, err := store.StageWorkflowRepair(ctx, scope, id, request, 32)
	if err != nil {
		return record, err
	}
	if created {
		e.notify()
	}
	return record, nil
}
