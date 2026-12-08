//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"example.com/pideck/internal/orchestration"
)

// Reservations and ordinary dispatches share the same caller-turn budget.
func admitGrant(ctx context.Context, tx *sql.Tx, task *orchestration.Task, add, maxTasks int) error {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM tasks WHERE owner=? AND grant_id=?) +
		(SELECT COUNT(*) FROM task_attempts a JOIN tasks t ON t.id=a.task_id
		 WHERE t.owner=? AND t.grant_id=? AND a.number>1) +
		(SELECT COALESCE(SUM(MAX(0,r.reserved-(SELECT COUNT(*) FROM task_attempts a JOIN tasks t ON t.id=a.task_id
		 WHERE a.number>1 AND t.owner=r.owner AND json_extract(t.body,'$.workflowId')=r.run_id))),0)
		 FROM workflow_repairs r WHERE r.owner=? AND r.grant_id=?)`,
		task.Scope.Owner, task.Scope.Grant, task.Scope.Owner, task.Scope.Grant, task.Scope.Owner, task.Scope.Grant).Scan(&count); err != nil {
		return err
	}
	if count+add > maxTasks {
		return orchestration.ErrBudget
	}
	if count > 0 {
		var raw []byte
		if err := tx.QueryRowContext(ctx, "SELECT body FROM tasks WHERE owner=? AND grant_id=? ORDER BY rowid LIMIT 1", task.Scope.Owner, task.Scope.Grant).Scan(&raw); err != nil {
			return err
		}
		previous, err := decode(raw)
		if err != nil {
			return err
		}
		if previous.Scope.Project != task.Scope.Project {
			return orchestration.ErrConflict
		}
		task.Scope.Deadline = previous.Scope.Deadline
	}
	if task.Deadline.After(task.Scope.Deadline) {
		task.Deadline = task.Scope.Deadline
	}
	if !task.Deadline.After(time.Now()) {
		return orchestration.ErrBudget
	}
	return nil
}

func executionCapacity(ctx context.Context, tx *sql.Tx, project string, maxActive int) error {
	// Pending steps have no launch intent; unknown executions retain capacity.
	const active = "state NOT IN ('completed','failed','cancelled','blocked','waiting_dependencies')"
	var global, local int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE "+active).Scan(&global); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE "+active+" AND json_extract(body,'$.scope.project')=?", project).Scan(&local); err != nil {
		return err
	}
	if global >= maxActive || local >= 2 {
		return orchestration.ErrCapacity
	}
	return nil
}
func insertTask(ctx context.Context, tx *sql.Tx, task orchestration.Task) error {
	raw, err := json.Marshal(task)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO tasks(id,owner,grant_id,request_id,hash,revision,state,body) VALUES(?,?,?,?,?,?,?,?)", task.ID, task.Scope.Owner, task.Scope.Grant, task.Configuration.Requested.RequestID, task.Hash, task.Revision, task.State, raw)
	if err != nil {
		return err
	}
	return insertAttempt(ctx, tx, task, raw, task.UpdatedAt)
}
