//go:build !js && !android && !ios

package orchestration

import (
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

// PrepareRetry creates an admission proposal, not authorization to execute it.
// The store must atomically verify current history, capacity and grant budget.
func PrepareRetry(previous Task, request RetryRequest) (Task, error) {
	if !request.Valid() || previous.Attempt == nil || *previous.Attempt != request.Expected ||
		previous.State != Failed || !previous.Stopped || previous.WorkflowID != "" || previous.Role != "" ||
		previous.InputArtifact != nil || previous.Artifact != nil || previous.Verification != nil ||
		previous.Review != nil || previous.Check != nil || previous.CheckApproval != nil || previous.CheckResult != nil {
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
	previous.SessionID, previous.Workspace, previous.BaseCommit = "", "", ""
	previous.Output, previous.Error, previous.Stopped = "", "", false
	return previous, nil
}
