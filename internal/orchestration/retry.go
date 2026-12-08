//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
)

// RetryRequest identifies a retry of one exact execution. It cannot override
// frozen configuration, extend deadlines or revive a workflow generation.
type RetryRequest struct {
	RequestID string          `json:"requestId"`
	Expected  AttemptIdentity `json:"expected"`
}

func (r RetryRequest) Valid() bool {
	return strings.TrimSpace(r.RequestID) != "" && len(r.RequestID) <= 128 && r.Expected.Valid()
}

// Retry admits and launches one new standalone execution. Duplicate admissions
// are observations only, including after recovery; they never dispatch again.
// The scope is host authorization for the still-active original parent turn.
func (e *Engine) Retry(ctx context.Context, scope Scope, id string, request RetryRequest) (Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.fault != nil {
		return Task{}, e.fault
	}
	if e.closed || e.lifetime.Err() != nil {
		return Task{}, errors.New("orchestration is closed")
	}
	previous, err := e.store.Get(ctx, scope.Owner, id)
	if err != nil {
		return Task{}, err
	}
	if scope.Grant == "" || previous.Scope.Project != scope.Project || previous.Scope.Grant != scope.Grant ||
		!previous.Scope.Deadline.Equal(scope.Deadline) || !scope.Deadline.After(time.Now()) {
		return Task{}, ErrConflict
	}
	if owned, ok := e.running[id]; ok && owned.attempt == request.Expected {
		return Task{}, ErrConflict
	}
	task, created, err := e.store.RetryTask(ctx, scope.Owner, id, request, 4, 32)
	if err != nil || !created {
		return task, err
	}
	runctx, cancel := context.WithDeadline(e.lifetime, task.Deadline)
	e.running[task.ID] = execution{attempt: attemptIdentity(task), cancel: cancel}
	e.wg.Add(1)
	go e.run(runctx, task, attemptIdentity(task))
	e.notify()
	return task, nil
}

// PrepareRetry creates an admission proposal, not authorization to execute it.
// The store must atomically verify current history, capacity and grant budget.
func PrepareRetry(previous Task, request RetryRequest) (Task, error) {
	if !request.Valid() || previous.Attempt == nil || *previous.Attempt != request.Expected ||
		previous.State != Failed || !previous.Stopped || previous.WorkflowID != "" || previous.Role != "" ||
		previous.InputArtifact != nil || previous.Artifact != nil || previous.Verification != nil ||
		previous.Review != nil || previous.Check != nil || previous.CheckApproval != nil || previous.CheckResult != nil ||
		!GitObjectID(previous.BaseCommit) || (previous.InputCommit != "" && previous.InputCommit != previous.BaseCommit) {
		return Task{}, ErrConflict
	}
	if previous.Attempt.Number >= 2 {
		return Task{}, ErrBudget
	}
	if previous.Revision == math.MaxInt64 || previous.Attempt.Fence == math.MaxInt64 {
		return Task{}, errors.New("retry identity counter exhausted")
	}
	identity, err := newAttemptIdentity()
	if err != nil {
		return Task{}, err
	}
	identity.Number, identity.Fence = previous.Attempt.Number+1, previous.Attempt.Fence+1
	previous.Attempt, previous.Retry = identity, &request
	previous.State, previous.Revision, previous.UpdatedAt = Queued, previous.Revision+1, time.Now().UTC()
	previous.Configuration.Effective, previous.Configuration.Confirmed = nil, false
	previous.InputCommit = previous.BaseCommit
	previous.SessionID, previous.Workspace, previous.BaseCommit = "", "", ""
	previous.Output, previous.Error, previous.Stopped = "", "", false
	return previous, nil
}
