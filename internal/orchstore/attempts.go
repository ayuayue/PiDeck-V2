//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"example.com/pideck/internal/orchestration"
)

func migrateAttempts(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= 5 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE task_attempts (
		id TEXT PRIMARY KEY, task_id TEXT NOT NULL REFERENCES tasks(id), owner TEXT NOT NULL,
		number INTEGER NOT NULL, fence INTEGER NOT NULL, revision INTEGER NOT NULL,
		state TEXT NOT NULL, admitted_at TEXT NOT NULL, body BLOB NOT NULL,
		UNIQUE(task_id,number), UNIQUE(task_id,fence))`); err != nil {
		return err
	}
	// Only existing execution identities can become history. Preserve the exact
	// task bytes, including fields unknown to this version, without minting IDs.
	type snapshot struct {
		task orchestration.Task
		raw  []byte
	}
	var after int64
	for {
		rows, err := tx.QueryContext(ctx, "SELECT rowid,body FROM tasks WHERE rowid>? ORDER BY rowid LIMIT 100", after)
		if err != nil {
			return err
		}
		var snapshots []snapshot
		count := 0
		for rows.Next() {
			var raw []byte
			if err = rows.Scan(&after, &raw); err != nil {
				break
			}
			count++
			task, decodeErr := decode(raw)
			if decodeErr != nil {
				err = decodeErr
				break
			}
			if task.Attempt != nil {
				if !task.Attempt.Valid() {
					err = errors.New("cannot migrate invalid orchestration attempt identity")
					break
				}
				snapshots = append(snapshots, snapshot{task: task, raw: raw})
			}
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		for _, entry := range snapshots {
			// Version 4 did not record attempt admission time. Do not infer it
			// from a task's creation or most recent update.
			if err := insertAttempt(ctx, tx, entry.task, entry.raw, time.Time{}); err != nil {
				return err
			}
		}
	}
}

func insertAttempt(ctx context.Context, tx *sql.Tx, task orchestration.Task, raw []byte, at time.Time) error {
	if task.Attempt == nil {
		return nil
	}
	identity := *task.Attempt
	if !identity.Valid() {
		return orchestration.ErrConflict
	}
	admitted := ""
	if !at.IsZero() {
		admitted = at.UTC().Format(time.RFC3339Nano)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO task_attempts(id,task_id,owner,number,fence,revision,state,admitted_at,body)
		VALUES(?,?,?,?,?,?,?,?,?)`, identity.ID, task.ID, task.Scope.Owner, identity.Number, identity.Fence, task.Revision, task.State, admitted, raw)
	return err
}

func saveAttempt(ctx context.Context, tx *sql.Tx, task orchestration.Task, raw []byte) error {
	if task.Attempt == nil {
		return nil
	}
	identity := *task.Attempt
	result, err := tx.ExecContext(ctx, `UPDATE task_attempts SET revision=?,state=?,body=?
		WHERE id=? AND task_id=? AND owner=? AND number=? AND fence=? AND revision=?
		AND state NOT IN ('completed','failed','cancelled','blocked','outcome_unknown')
		AND json_extract(body,'$.attempt.schemaVersion')=?`, task.Revision, task.State, raw,
		identity.ID, task.ID, task.Scope.Owner, identity.Number, identity.Fence, task.Revision-1, identity.SchemaVersion)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		err = orchestration.ErrConflict
	}
	return err
}

// Attempts reads bounded history without starting or reconciling an execution.
func (s *Store) Attempts(ctx context.Context, owner, taskID string, afterNumber int64, limit int) ([]orchestration.AttemptRecord, error) {
	if afterNumber < 0 || limit < 1 || limit > 100 {
		return nil, errors.New("attempt history requires a nonnegative cursor and a limit of 1 to 100")
	}
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM tasks WHERE owner=? AND id=?", owner, taskID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, orchestration.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT admitted_at,body FROM task_attempts
		WHERE owner=? AND task_id=? AND number>? ORDER BY number LIMIT ?`, owner, taskID, afterNumber, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []orchestration.AttemptRecord{}
	for rows.Next() {
		var admitted string
		var raw []byte
		if err := rows.Scan(&admitted, &raw); err != nil {
			return nil, err
		}
		task, err := decode(raw)
		if err != nil {
			return nil, err
		}
		record := orchestration.AttemptRecord{Task: task}
		if admitted != "" {
			at, err := time.Parse(time.RFC3339Nano, admitted)
			if err != nil {
				return nil, fmt.Errorf("invalid attempt admission time: %w", err)
			}
			record.AdmittedAt = &at
		}
		records = append(records, record)
	}
	return records, rows.Err()
}
