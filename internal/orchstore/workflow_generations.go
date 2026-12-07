//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"example.com/pideck/internal/orchestration"
)

func migrateWorkflowGenerations(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= 7 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `CREATE TABLE workflow_repairs (
		run_id TEXT PRIMARY KEY REFERENCES workflows(id), owner TEXT NOT NULL,
		grant_id TEXT NOT NULL, request_id TEXT NOT NULL, reserved INTEGER NOT NULL CHECK(reserved>0),
		body BLOB NOT NULL, UNIQUE(owner,run_id,request_id))`)
	return err
}

// StageWorkflowRepair replaces only the current projection. Prior attempt bodies
// and the full failed generation remain immutable. It never authorizes dispatch.
func (s *Store) StageWorkflowRepair(ctx context.Context, scope orchestration.Scope, id string, request orchestration.WorkflowRepairRequest, maxTasks int) (record orchestration.WorkflowRepairRecord, created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return record, false, err
	}
	defer tx.Rollback()
	var runRaw []byte
	err = tx.QueryRowContext(ctx, "SELECT body FROM workflows WHERE owner=? AND id=?", scope.Owner, id).Scan(&runRaw)
	if errors.Is(err, sql.ErrNoRows) {
		err = orchestration.ErrNotFound
	}
	if err != nil {
		return record, false, err
	}
	var status orchestration.WorkflowStatus
	if err = json.Unmarshal(runRaw, &status.Run); err != nil {
		return record, false, err
	}
	now := time.Now().UTC()
	if status.Run.Scope.Owner != scope.Owner || status.Run.Scope.Project != scope.Project || status.Run.Scope.Grant != scope.Grant ||
		!status.Run.Scope.Deadline.Equal(scope.Deadline) || scope.Grant == "" || !scope.Deadline.After(now) {
		return record, false, orchestration.ErrConflict
	}
	var previous []byte
	err = tx.QueryRowContext(ctx, "SELECT body FROM workflow_repairs WHERE owner=? AND run_id=?", scope.Owner, id).Scan(&previous)
	if err == nil {
		err = json.Unmarshal(previous, &record)
		if err == nil && (record.SchemaVersion != "workflow_generation.v1" || record.RunID != id || record.Request != request ||
			record.Generation != status.Run.Generation || status.Run.RepairRequestID != request.RequestID) {
			err = orchestration.ErrConflict
		}
		return record, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return record, false, err
	}
	var taskRaws [][]byte
	for _, node := range status.Run.Nodes {
		var raw []byte
		if err = tx.QueryRowContext(ctx, "SELECT body FROM tasks WHERE owner=? AND id=?", scope.Owner, node.TaskID).Scan(&raw); err != nil {
			return record, false, err
		}
		task, decodeErr := decode(raw)
		if decodeErr != nil {
			return record, false, decodeErr
		}
		// Exact bytes bind history, including fields this version does not know.
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM task_attempts WHERE owner=? AND task_id=?", scope.Owner, task.ID).Scan(&count); err != nil {
			return record, false, err
		}
		if task.Attempt == nil {
			if count != 0 {
				return record, false, orchestration.ErrConflict
			}
		} else {
			var history []byte
			err = tx.QueryRowContext(ctx, `SELECT body FROM task_attempts WHERE owner=? AND task_id=? AND id=?
				AND number=? AND fence=? AND revision=? AND state=?`, scope.Owner, task.ID, task.Attempt.ID,
				task.Attempt.Number, task.Attempt.Fence, task.Revision, task.State).Scan(&history)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && (count != 1 || !bytes.Equal(raw, history))) {
				err = orchestration.ErrConflict
			}
			if err != nil {
				return record, false, err
			}
		}
		taskRaws = append(taskRaws, raw)
		status.Tasks = append(status.Tasks, task)
	}
	var next orchestration.WorkflowStatus
	record, next, err = orchestration.PrepareWorkflowGeneration(scope, status, request, now)
	if err != nil {
		return record, false, err
	}
	reservation := status.Tasks[0]
	if err = admitGrant(ctx, tx, &reservation, record.Plan.AdditionalAttempts, maxTasks); err != nil {
		return record, false, err
	}
	if reservation.Scope.Owner != scope.Owner || reservation.Scope.Project != scope.Project || reservation.Scope.Grant != scope.Grant ||
		!reservation.Scope.Deadline.Equal(scope.Deadline) || !reservation.Deadline.Equal(status.Run.Deadline) {
		return record, false, orchestration.ErrConflict
	}
	for i, task := range next.Tasks {
		raw, marshalErr := json.Marshal(task)
		if marshalErr != nil {
			return record, false, marshalErr
		}
		result, updateErr := tx.ExecContext(ctx, `UPDATE tasks SET state=?,revision=?,body=? WHERE owner=? AND id=? AND revision=? AND body=?`,
			task.State, task.Revision, raw, scope.Owner, task.ID, status.Tasks[i].Revision, taskRaws[i])
		if err = changedOne(result, updateErr); err != nil {
			return record, false, err
		}
	}
	raw, err := json.Marshal(next.Run)
	if err != nil {
		return record, false, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE workflows SET state=?,revision=?,body=? WHERE owner=? AND id=? AND revision=? AND body=?`,
		next.Run.State, next.Run.Revision, raw, scope.Owner, id, status.Run.Revision, runRaw)
	if err = changedOne(result, err); err != nil {
		return record, false, err
	}
	raw, err = json.Marshal(record)
	if err != nil {
		return record, false, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO workflow_repairs(run_id,owner,grant_id,request_id,reserved,body) VALUES(?,?,?,?,?,?)",
		id, scope.Owner, scope.Grant, request.RequestID, record.Plan.AdditionalAttempts, raw); err != nil {
		return record, false, err
	}
	err = tx.Commit()
	return record, err == nil, err
}

func changedOne(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		err = orchestration.ErrConflict
	}
	return err
}
