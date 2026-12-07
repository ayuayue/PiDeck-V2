//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"time"

	"example.com/pideck/internal/orchestration"
)

// ResumeWorkflowRepair grants durable dispatch permission, not execution. The
// Engine must separately serialize this transition with cancellation and start
// or wake exactly one scheduler; this storage entry point starts no goroutines.
func (s *Store) ResumeWorkflowRepair(ctx context.Context, scope orchestration.Scope, id string, request orchestration.WorkflowResumeRequest) (run orchestration.Workflow, created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return run, false, err
	}
	defer tx.Rollback()
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT body FROM workflows WHERE owner=? AND id=?", scope.Owner, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = orchestration.ErrNotFound
	}
	if err != nil {
		return run, false, err
	}
	if err = json.Unmarshal(raw, &run); err != nil {
		return run, false, err
	}
	now := time.Now().UTC()
	if scope.Grant == "" || run.Scope.Owner != scope.Owner || run.Scope.Project != scope.Project || run.Scope.Grant != scope.Grant ||
		!run.Scope.Deadline.Equal(scope.Deadline) || !scope.Deadline.After(now) || !run.Deadline.After(now) ||
		strings.TrimSpace(request.RequestID) == "" || len(request.RequestID) > 128 || request.Generation != 1 || request.RepairRequestID == "" ||
		run.Generation != request.Generation || run.RepairRequestID != request.RepairRequestID {
		return run, false, orchestration.ErrConflict
	}
	if run.Resume != nil {
		if run.Resume.SchemaVersion != "workflow_resume.v1" || run.Resume.Request != request {
			return run, false, orchestration.ErrConflict
		}
		return run, false, nil
	}
	if run.State != orchestration.RepairPending || run.Revision != request.ExpectedRevision || run.Revision == math.MaxInt64 {
		return run, false, orchestration.ErrConflict
	}
	record, staged, err := stagedWorkflowGeneration(ctx, tx, run)
	if err != nil {
		return run, false, err
	}
	expected, err := json.Marshal(staged.Run)
	if err != nil || !bytes.Equal(raw, expected) {
		return run, false, orchestration.ErrConflict
	}
	for i, task := range staged.Tasks {
		var current []byte
		if err = tx.QueryRowContext(ctx, "SELECT body FROM tasks WHERE owner=? AND id=?", scope.Owner, task.ID).Scan(&current); err != nil {
			return run, false, err
		}
		expected, err = json.Marshal(task)
		if err != nil || !bytes.Equal(current, expected) {
			return run, false, orchestration.ErrConflict
		}
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM task_attempts WHERE owner=? AND task_id=?", scope.Owner, task.ID).Scan(&count); err != nil {
			return run, false, err
		}
		want := 0
		if record.Plan.Snapshot.Tasks[i].Attempt != nil {
			want = 1
		}
		if count != want {
			return run, false, orchestration.ErrConflict
		}
	}
	run.Resume = &orchestration.WorkflowResumeReceipt{SchemaVersion: "workflow_resume.v1", Request: request, ResumedAt: now}
	run.State, run.Error, run.UpdatedAt = orchestration.Running, "", now
	run.Revision++
	next, err := json.Marshal(run)
	if err != nil {
		return run, false, err
	}
	result, err := tx.ExecContext(ctx, "UPDATE workflows SET state=?,revision=?,body=? WHERE owner=? AND id=? AND revision=? AND body=?",
		run.State, run.Revision, next, scope.Owner, id, request.ExpectedRevision, raw)
	if err = changedOne(result, err); err != nil {
		return run, false, err
	}
	// The repair reservation and its immutable old evidence are not rewritten.
	err = tx.Commit()
	return run, err == nil, err
}

// Rebuild the exact admitted projection from its immutable evidence, never from
// a caller's proposed tasks. The check is also used at actual attempt admission.
func stagedWorkflowGeneration(ctx context.Context, tx *sql.Tx, run orchestration.Workflow) (orchestration.WorkflowRepairRecord, orchestration.WorkflowStatus, error) {
	var record orchestration.WorkflowRepairRecord
	var raw []byte
	var grant string
	var reserved int
	err := tx.QueryRowContext(ctx, "SELECT body,grant_id,reserved FROM workflow_repairs WHERE owner=? AND run_id=? AND request_id=?", run.Scope.Owner, run.ID, run.RepairRequestID).Scan(&raw, &grant, &reserved)
	if errors.Is(err, sql.ErrNoRows) {
		err = orchestration.ErrConflict
	}
	if err != nil {
		return record, orchestration.WorkflowStatus{}, err
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return record, orchestration.WorkflowStatus{}, err
	}
	if record.SchemaVersion != "workflow_generation.v1" || record.RunID != run.ID || record.Generation != run.Generation || record.Request.RequestID != run.RepairRequestID ||
		grant != run.Scope.Grant || reserved != record.Plan.AdditionalAttempts {
		return record, orchestration.WorkflowStatus{}, orchestration.ErrConflict
	}
	checked, staged, err := orchestration.PrepareWorkflowGeneration(run.Scope, record.Plan.Snapshot, record.Request, record.CreatedAt)
	if err != nil || !reflect.DeepEqual(checked, record) {
		return record, staged, orchestration.ErrConflict
	}
	for _, old := range record.Plan.Snapshot.Tasks {
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM task_attempts WHERE owner=? AND task_id=? AND COALESCE(json_extract(body,'$.generation'),0)=0", run.Scope.Owner, old.ID).Scan(&count); err != nil {
			return record, staged, err
		}
		want := 0
		if old.Attempt != nil {
			want = 1
			var history []byte
			err = tx.QueryRowContext(ctx, "SELECT body FROM task_attempts WHERE owner=? AND task_id=? AND id=? AND number=? AND fence=? AND revision=? AND state=?",
				run.Scope.Owner, old.ID, old.Attempt.ID, old.Attempt.Number, old.Attempt.Fence, old.Revision, old.State).Scan(&history)
			if errors.Is(err, sql.ErrNoRows) {
				err = orchestration.ErrConflict
			}
			if err != nil {
				return record, staged, err
			}
			expected, marshalErr := json.Marshal(old)
			if marshalErr != nil || !bytes.Equal(history, expected) {
				return record, staged, orchestration.ErrConflict
			}
		}
		if count != want {
			return record, staged, orchestration.ErrConflict
		}
	}
	return record, staged, nil
}
