//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"encoding/json"
	"reflect"
	"time"
)

// WorkflowRepairPlan is a read-only snapshot, not permission to dispatch or
// replace a generation. A future admission must recheck it in one transaction.
type WorkflowRepairPlan struct {
	Snapshot           WorkflowStatus `json:"snapshot"`
	FailedTaskID       string         `json:"failedTaskId"`
	AffectedNodes      []string       `json:"affectedNodes"`
	AdditionalAttempts int            `json:"additionalAttempts"`
}

// PlanWorkflowRepair retains complete failure evidence rather than the bounded
// display projection. It neither saves tasks nor starts a workflow scheduler.
func (e *Engine) PlanWorkflowRepair(ctx context.Context, scope Scope, id, failedTaskID string) (WorkflowRepairPlan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	status, err := e.workflowSnapshot(ctx, scope.Owner, id, false)
	if err != nil {
		return WorkflowRepairPlan{}, err
	}
	return e.planWorkflowRepair(ctx, scope, status, failedTaskID)
}

func (e *Engine) planWorkflowRepair(ctx context.Context, scope Scope, status WorkflowStatus, failedTaskID string) (WorkflowRepairPlan, error) {
	plan, err := PrepareWorkflowRepair(scope, status, failedTaskID, time.Now())
	if err != nil {
		return WorkflowRepairPlan{}, err
	}
	for _, task := range status.Tasks {
		history, err := e.store.Attempts(ctx, scope.Owner, task.ID, 0, 3)
		if err != nil {
			return WorkflowRepairPlan{}, err
		}
		if task.Attempt == nil {
			if len(history) != 0 {
				return WorkflowRepairPlan{}, ErrConflict
			}
		} else if len(history) != 1 || !reflect.DeepEqual(history[0].Task, task) {
			return WorkflowRepairPlan{}, ErrConflict
		}
	}
	return plan, nil
}

// PrepareWorkflowRepair validates complete inputs; the caller must separately
// verify durable history and authorize any mutation in its admission transaction.
func PrepareWorkflowRepair(scope Scope, status WorkflowStatus, failedTaskID string, now time.Time) (WorkflowRepairPlan, error) {
	run := status.Run
	if run.Template != "implement_review" || (run.State != Running && run.State != RepairPending) || run.Acceptance != nil || run.Generation != 0 || run.RepairRequestID != "" ||
		run.Scope.Owner != scope.Owner || run.Scope.Project != scope.Project || run.Scope.Grant != scope.Grant ||
		!run.Scope.Deadline.Equal(scope.Deadline) || scope.Owner == "" || scope.Grant == "" || scope.Project == "" ||
		!scope.Deadline.After(now) || !run.Deadline.After(now) || run.Deadline.After(scope.Deadline) ||
		!GitObjectID(run.BaseCommit) || run.Revision < 1 || len(run.Nodes) < 3 || len(run.Nodes) > 32 || len(run.Nodes) != len(status.Tasks) {
		return WorkflowRepairPlan{}, ErrConflict
	}
	byNode := make(map[string]int, len(run.Nodes))
	taskIDs, attemptIDs := map[string]bool{}, map[string]bool{}
	affected := map[string]bool{}
	plan := WorkflowRepairPlan{Snapshot: status, FailedTaskID: failedTaskID}
	failed := -1
	for i, node := range run.Nodes {
		task := status.Tasks[i]
		if _, exists := byNode[node.ID]; exists || node.ID == "" || node.TaskID == "" || taskIDs[node.TaskID] ||
			task.ID != node.TaskID || task.WorkflowID != run.ID || task.Scope != run.Scope ||
			!task.Deadline.Equal(run.Deadline) || task.Revision < 1 || task.Retry != nil || task.Generation != 0 {
			return WorkflowRepairPlan{}, ErrConflict
		}
		if i == 0 {
			if node.ID != "implement" || task.Role != "implement" || len(node.DependsOn) != 0 {
				return WorkflowRepairPlan{}, ErrConflict
			}
			affected[node.ID] = true
		} else if task.Role != "review" && task.Role != "verify" && task.Role != "summary" {
			return WorkflowRepairPlan{}, ErrConflict
		}
		seen := map[string]bool{}
		for _, dependency := range node.DependsOn {
			if _, exists := byNode[dependency]; !exists || seen[dependency] {
				return WorkflowRepairPlan{}, ErrConflict
			}
			seen[dependency] = true
			affected[node.ID] = affected[node.ID] || affected[dependency]
		}
		if !affected[node.ID] {
			return WorkflowRepairPlan{}, ErrConflict
		}
		byNode[node.ID], taskIDs[node.TaskID] = i, true
		plan.AffectedNodes = append(plan.AffectedNodes, node.ID)
		if task.Attempt == nil {
			if (task.State != Pending && task.State != Blocked) || task.SessionID != "" || task.Workspace != "" ||
				task.BaseCommit != "" || task.Output != "" || task.Configuration.Effective != nil ||
				task.Artifact != nil || task.InputArtifact != nil || task.CheckApproval != nil || task.CheckResult != nil ||
				task.Verification != nil || task.Review != nil || task.Configuration.Confirmed {
				return WorkflowRepairPlan{}, ErrConflict
			}
		} else {
			if !task.Attempt.Valid() || attemptIDs[task.Attempt.ID] || !task.Stopped ||
				(task.State != Completed && task.State != Failed) {
				return WorkflowRepairPlan{}, ErrConflict
			}
			if task.Attempt.Number >= 2 {
				return WorkflowRepairPlan{}, ErrBudget
			}
			attemptIDs[task.Attempt.ID] = true
			plan.AdditionalAttempts++
		}
		if task.ID == failedTaskID {
			failed = i
		}
	}
	writer := status.Tasks[0]
	if writer.State != Completed || writer.InputCommit != run.BaseCommit || writer.BaseCommit != run.BaseCommit ||
		!writer.Configuration.Confirmed || writer.Configuration.Effective == nil || ValidateArtifact(writer, writer.Artifact) != nil || failed < 1 {
		return WorkflowRepairPlan{}, ErrConflict
	}
	if !workflowRepairFailure(status.Tasks[failed], writer.Artifact) {
		return WorkflowRepairPlan{}, ErrConflict
	}
	return plan, nil
}

func workflowRepairFailure(task Task, artifact *CodeArtifact) bool {
	if task.State != Failed || task.Attempt == nil || !reflect.DeepEqual(task.InputArtifact, artifact) ||
		task.InputCommit != artifact.Commit || task.BaseCommit != artifact.Commit || ValidateVerification(artifact, task.Verification) != nil {
		return false
	}
	if task.Role == "review" && task.Configuration.Confirmed && task.Configuration.Effective != nil && task.Review != nil {
		raw, err := json.Marshal(task.Review)
		if err != nil {
			return false
		}
		review, err := ParseReview(string(raw), artifact)
		return review != nil && err != nil
	}
	if task.Role == "verify" && task.CheckResult != nil && task.CheckResult.ExitCode > 0 && !task.CheckResult.Passed {
		// Reuse all schema, candidate, definition and approval checks; only an
		// ordinary nonzero exit is repairable, not a timeout or uncertain stop.
		check := *task.CheckResult
		check.Passed, check.ExitCode, check.Error = true, 0, ""
		return ValidateCheckResult(task, &check) == nil
	}
	return false
}
