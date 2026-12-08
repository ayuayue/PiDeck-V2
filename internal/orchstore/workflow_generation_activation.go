//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"
	"unicode/utf8"

	"example.com/pideck/internal/orchestration"
)

// Admission allocates counters from immutable history, not the scheduler's
// default first-attempt counters. Random identity is still supplied by Engine.
func activateWorkflowGeneration(ctx context.Context, tx *sql.Tx, task orchestration.Task) (orchestration.Task, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT body FROM workflows WHERE owner=? AND id=?", task.Scope.Owner, task.WorkflowID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = orchestration.ErrConflict
	}
	if err != nil {
		return task, err
	}
	var run orchestration.Workflow
	if err = json.Unmarshal(raw, &run); err != nil {
		return task, err
	}
	now := time.Now().UTC()
	if task.Generation != 1 || run.Generation != task.Generation || run.State != orchestration.Running || run.Resume == nil ||
		run.Resume.SchemaVersion != "workflow_resume.v1" || run.Resume.Request.Generation != run.Generation ||
		run.Resume.Request.RepairRequestID != run.RepairRequestID || !run.Deadline.After(now) || !run.Scope.Deadline.After(now) {
		return task, orchestration.ErrConflict
	}
	record, staged, err := stagedWorkflowGeneration(ctx, tx, run)
	if err != nil {
		return task, err
	}
	// Mutable status cannot silently rebind the original graph, grant or input.
	expectedRun := staged.Run
	expectedRun.Resume, expectedRun.State, expectedRun.Error = run.Resume, run.State, run.Error
	expectedRun.Revision, expectedRun.UpdatedAt = run.Revision, run.UpdatedAt
	if run.Resume.Request.ExpectedRevision != staged.Run.Revision || run.Resume.Request.RequestID == "" ||
		run.Resume.ResumedAt.Before(record.CreatedAt) || !run.Resume.ResumedAt.Before(run.Deadline) ||
		!reflect.DeepEqual(run, expectedRun) {
		return task, orchestration.ErrConflict
	}
	index := -1
	byNode := make(map[string]int, len(run.Nodes))
	for i, node := range run.Nodes {
		byNode[node.ID] = i
		if node.TaskID == task.ID {
			index = i
		}
	}
	if index < 0 || task.Attempt.Number != 1 || task.Attempt.Fence != 1 {
		return task, orchestration.ErrConflict
	}
	var current []byte
	if err = tx.QueryRowContext(ctx, "SELECT body FROM tasks WHERE owner=? AND id=?", run.Scope.Owner, task.ID).Scan(&current); err != nil {
		return task, err
	}
	expected, err := json.Marshal(staged.Tasks[index])
	if err != nil || !bytes.Equal(current, expected) {
		return task, orchestration.ErrConflict
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM task_attempts WHERE owner=? AND task_id=?", run.Scope.Owner, task.ID).Scan(&count); err != nil {
		return task, err
	}
	want := 0
	if record.Plan.Snapshot.Tasks[index].Attempt != nil {
		want = 1
	}
	if count != want {
		return task, orchestration.ErrConflict
	}
	proposal := staged.Tasks[index]
	proposal.Attempt = task.Attempt
	for _, dependency := range run.Nodes[index].DependsOn {
		input, err := generationDependency(ctx, tx, run, staged.Tasks[byNode[dependency]].ID)
		if err != nil {
			return task, err
		}
		if !input.State.Terminal() || !input.Stopped || input.State == orchestration.Unknown ||
			(input.State != orchestration.Completed && !run.Nodes[index].Always) {
			return task, orchestration.ErrConflict
		}
		output := input.Output
		if len(output) > 16<<10 {
			output = output[:16<<10]
			for !utf8.ValidString(output) {
				output = output[:len(output)-1]
			}
			output += "\n[output truncated]"
		}
		proposal.Reports = append(proposal.Reports, orchestration.TaskReport{TaskID: input.ID, Revision: input.Revision, State: input.State, Output: output,
			OutputBytes: len(input.Output), Truncated: len(input.Output) > 16<<10, Error: input.Error})
	}
	if task.Role != "implement" {
		writer, err := generationDependency(ctx, tx, run, staged.Tasks[byNode["implement"]].ID)
		if err != nil {
			return task, err
		}
		if writer.State != orchestration.Completed || !writer.Stopped ||
			writer.InputCommit != run.BaseCommit || writer.BaseCommit != run.BaseCommit ||
			!writer.Configuration.Confirmed || writer.Configuration.Effective == nil || orchestration.ValidateArtifact(writer, writer.Artifact) != nil {
			return task, orchestration.ErrConflict
		}
		proposal.InputArtifact, proposal.InputCommit = writer.Artifact, writer.Artifact.Commit
	}
	if !reflect.DeepEqual(task, proposal) {
		return task, orchestration.ErrConflict
	}
	if task.Role == "implement" {
		// Derive repair input only after rejecting caller-supplied reports.
		// Keep staged projections compatible with records saved before this input
		// existed, and persist it with the new attempt rather than old history.
		report, err := workflowRepairReport(record)
		if err != nil {
			return task, err
		}
		task.Reports = []orchestration.TaskReport{report}
	}
	if len(orchestration.ExecutionPrompt(task)) > 128<<10 {
		return task, orchestration.ErrConflict
	}
	identity := *task.Attempt
	if old := record.Plan.Snapshot.Tasks[index].Attempt; old != nil {
		if identity.ID == old.ID {
			return task, orchestration.ErrConflict
		}
		identity.Number, identity.Fence = old.Number+1, old.Fence+1
	}
	task.Attempt = &identity
	return task, nil
}

// Dependency evidence must come from this generation's admitted attempt, not
// a caller's report, old candidate, or a status row without matching history.
func generationDependency(ctx context.Context, tx *sql.Tx, run orchestration.Workflow, id string) (orchestration.Task, error) {
	var task orchestration.Task
	var raw, history []byte
	if err := tx.QueryRowContext(ctx, "SELECT body FROM tasks WHERE owner=? AND id=?", run.Scope.Owner, id).Scan(&raw); err != nil {
		return task, err
	}
	if err := json.Unmarshal(raw, &task); err != nil {
		return task, err
	}
	if task.WorkflowID != run.ID || task.Generation != run.Generation || task.Attempt == nil || !task.Attempt.Valid() {
		return task, orchestration.ErrConflict
	}
	err := tx.QueryRowContext(ctx, `SELECT body FROM task_attempts WHERE owner=? AND task_id=? AND id=? AND number=? AND fence=? AND revision=? AND state=? AND json_extract(body,'$.generation')=?`,
		run.Scope.Owner, task.ID, task.Attempt.ID, task.Attempt.Number, task.Attempt.Fence, task.Revision, task.State, run.Generation).Scan(&history)
	if errors.Is(err, sql.ErrNoRows) {
		err = orchestration.ErrConflict
	}
	if err == nil && !bytes.Equal(raw, history) {
		err = orchestration.ErrConflict
	}
	return task, err
}
