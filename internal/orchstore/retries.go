//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"example.com/pideck/internal/orchestration"
)

func migrateRetries(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= 6 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `CREATE UNIQUE INDEX task_attempts_retry_request
		ON task_attempts(owner,task_id,json_extract(body,'$.retry.requestId'))
		WHERE json_extract(body,'$.retry.requestId') IS NOT NULL`)
	return err
}

// RetryTask admits only standalone retries. The caller must launch only when
// created is true, and only after this transaction has committed.
func (s *Store) RetryTask(ctx context.Context, owner, id string, request orchestration.RetryRequest, maxActive, maxTasks int) (task orchestration.Task, created bool, err error) {
	if !request.Valid() {
		return task, false, orchestration.ErrConflict
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return task, false, err
	}
	defer tx.Rollback()
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT body FROM tasks WHERE owner=? AND id=?", owner, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = orchestration.ErrNotFound
	}
	if err != nil {
		return task, false, err
	}
	// Replay the original admission, including after a crash or later outcome;
	// never repeat dispatch or spend another unit of budget for the same request.
	var admitted []byte
	err = tx.QueryRowContext(ctx, `SELECT body FROM task_attempts WHERE owner=? AND task_id=?
		AND json_extract(body,'$.retry.requestId')=?`, owner, id, request.RequestID).Scan(&admitted)
	if err == nil {
		task, err = decode(admitted)
		if err == nil && (task.Retry == nil || *task.Retry != request) {
			err = orchestration.ErrConflict
		}
		return task, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return task, false, err
	}
	previous, err := decode(raw)
	if err != nil {
		return task, false, err
	}
	task, err = orchestration.PrepareRetry(previous, request)
	if err != nil {
		return task, false, err
	}
	var history []byte
	err = tx.QueryRowContext(ctx, `SELECT body FROM task_attempts WHERE id=? AND task_id=? AND owner=?
		AND number=? AND fence=? AND revision=? AND state='failed'`, previous.Attempt.ID, id, owner,
		previous.Attempt.Number, previous.Attempt.Fence, previous.Revision).Scan(&history)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !bytes.Equal(history, raw)) {
		err = orchestration.ErrConflict
	}
	if err != nil {
		return task, false, err
	}
	if err = admitGrant(ctx, tx, &task, 1, maxTasks); err != nil {
		return task, false, err
	}
	if err = executionCapacity(ctx, tx, task.Scope.Project, maxActive); err != nil {
		return task, false, err
	}
	admitted, err = json.Marshal(task)
	if err != nil {
		return task, false, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET state=?,revision=?,body=?
		WHERE owner=? AND id=? AND revision=? AND state='failed' AND body=?`, task.State, task.Revision, admitted,
		owner, id, previous.Revision, raw)
	if err != nil {
		return task, false, err
	}
	if n, countErr := result.RowsAffected(); countErr != nil {
		return task, false, countErr
	} else if n != 1 {
		return task, false, orchestration.ErrConflict
	}
	if err = insertAttempt(ctx, tx, task, admitted, task.UpdatedAt); err != nil {
		return task, false, err
	}
	err = tx.Commit()
	return task, err == nil, err
}
