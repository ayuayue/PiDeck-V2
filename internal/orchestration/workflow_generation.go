//go:build !js && !android && !ios

package orchestration

import (
	"encoding/json"
	"math"
	"strings"
	"time"
)

// RepairPending has no launch permission. Resuming it requires a separate,
// candidate-bound transition; ordinary workflow saves cannot grant that permission.
const RepairPending State = "repair_pending"

type WorkflowRepairRequest struct {
	RequestID        string `json:"requestId"`
	ExpectedRevision int64  `json:"expectedRevision"`
	FailedTaskID     string `json:"failedTaskId"`
}

type WorkflowRepairRecord struct {
	SchemaVersion string                `json:"schemaVersion"`
	RunID         string                `json:"runId"`
	Generation    int64                 `json:"generation"`
	Request       WorkflowRepairRequest `json:"request"`
	CreatedAt     time.Time             `json:"createdAt"`
	Plan          WorkflowRepairPlan    `json:"plan"`
}

// PrepareWorkflowGeneration proposes an independent projection. Admission must
// compare the full persisted inputs and reserve its budget in one transaction.
func PrepareWorkflowGeneration(scope Scope, status WorkflowStatus, request WorkflowRepairRequest, now time.Time) (WorkflowRepairRecord, WorkflowStatus, error) {
	if strings.TrimSpace(request.RequestID) == "" || len(request.RequestID) > 128 ||
		request.ExpectedRevision != status.Run.Revision || status.Run.Revision == math.MaxInt64 {
		return WorkflowRepairRecord{}, WorkflowStatus{}, ErrConflict
	}
	plan, err := PrepareWorkflowRepair(scope, status, request.FailedTaskID, now)
	if err != nil {
		return WorkflowRepairRecord{}, WorkflowStatus{}, err
	}
	// New projection must not erase evidence reachable from the repair record.
	raw, err := json.Marshal(status)
	if err != nil {
		return WorkflowRepairRecord{}, WorkflowStatus{}, err
	}
	var next WorkflowStatus
	if err := json.Unmarshal(raw, &next); err != nil {
		return WorkflowRepairRecord{}, WorkflowStatus{}, err
	}
	next.Run.Generation, next.Run.RepairRequestID = 1, request.RequestID
	next.Run.State, next.Run.Error = RepairPending, "workflow repair admitted; generation dispatch is paused"
	next.Run.Revision++
	next.Run.UpdatedAt = now.UTC()
	for i := range next.Tasks {
		task := &next.Tasks[i]
		if task.Revision == math.MaxInt64 || (task.Attempt != nil && task.Attempt.Fence == math.MaxInt64) {
			return WorkflowRepairRecord{}, WorkflowStatus{}, ErrConflict
		}
		task.Generation, task.State = next.Run.Generation, Pending
		task.Revision++
		task.UpdatedAt = now.UTC()
		task.Attempt, task.Retry = nil, nil
		task.Configuration.Effective, task.Configuration.Confirmed = nil, false
		task.SessionID, task.Workspace, task.BaseCommit = "", "", ""
		task.InputCommit = next.Run.BaseCommit
		task.InputArtifact, task.Artifact, task.Verification, task.Review = nil, nil, nil, nil
		task.CheckApproval, task.CheckResult, task.Reports = nil, nil, nil
		task.Output, task.Error, task.Stopped = "", "", false
	}
	record := WorkflowRepairRecord{SchemaVersion: "workflow_generation.v1", RunID: next.Run.ID,
		Generation: next.Run.Generation, Request: request, CreatedAt: now.UTC(), Plan: plan}
	return record, next, nil
}
