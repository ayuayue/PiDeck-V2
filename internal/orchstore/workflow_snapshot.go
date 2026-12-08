//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"example.com/pideck/internal/orchestration"
)

// WorkflowSnapshot reads the complete summary and its tail checkpoint in one
// transaction. A cursor is published only after the bounded response commits.
func (s *Store) WorkflowSnapshot(ctx context.Context, owner, project, id string) (orchestration.WorkflowSnapshot, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	defer tx.Rollback()
	snapshot, err := workflowSnapshot(ctx, tx, owner, project, id)
	if err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	return snapshot, nil
}

func workflowSnapshot(ctx context.Context, tx *sql.Tx, owner, project, id string) (orchestration.WorkflowSnapshot, error) {
	var snapshot orchestration.WorkflowSnapshot
	// Extract only display facts in SQL, so large frozen inputs, reports and
	// output never enter this read path or the returned synchronization summary.
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(projection AS BLOB))<=262144 THEN projection END FROM (
		SELECT json_object('id',id,'revision',revision,'state',state,
			'generation',COALESCE(json_extract(body,'$.generation'),0),
			'template',json_extract(body,'$.template'),'nodes',json_extract(body,'$.nodes')) AS projection
		FROM workflows WHERE id=? AND owner=? AND json_extract(body,'$.scope.project')=?)`, id, owner, project).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return snapshot, orchestration.ErrNotFound
	}
	if err != nil {
		return snapshot, err
	}
	if len(raw) == 0 {
		return snapshot, errors.New("workflow snapshot exceeds encoded byte limit")
	}
	if err := json.Unmarshal(raw, &snapshot.Run); err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	if len(snapshot.Run.Nodes) == 0 || len(snapshot.Run.Nodes) > 32 {
		return orchestration.WorkflowSnapshot{}, fmt.Errorf("%w: invalid workflow snapshot topology", orchestration.ErrConflict)
	}
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(projection AS BLOB))<=262144 THEN projection END FROM (
		SELECT json_object('id',id,'revision',revision,'state',state,
			'generation',COALESCE(json_extract(body,'$.generation'),0),
			'role',COALESCE(json_extract(body,'$.role'),''),'attempt',json_extract(body,'$.attempt'),
			'configurationConfirmed',json(COALESCE(json_type(body,'$.configuration.confirmed'),'false')),
			'processStopped',json(COALESCE(json_type(body,'$.processStopped'),'false'))) AS projection
		FROM tasks WHERE owner=? AND json_extract(body,'$.scope.project')=? AND json_extract(body,'$.workflowId')=? ORDER BY id LIMIT 33)`, owner, project, id)
	if err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	defer rows.Close()
	projectionBytes := len(raw)
	byID := make(map[string]orchestration.WorkflowTaskProjection)
	for rows.Next() {
		if err := rows.Scan(&raw); err != nil {
			return orchestration.WorkflowSnapshot{}, err
		}
		projectionBytes += len(raw)
		if len(raw) == 0 || projectionBytes > 256<<10 {
			return orchestration.WorkflowSnapshot{}, errors.New("workflow snapshot exceeds encoded byte limit")
		}
		var task orchestration.WorkflowTaskProjection
		if err := json.Unmarshal(raw, &task); err != nil {
			return orchestration.WorkflowSnapshot{}, err
		}
		byID[task.ID] = task
	}
	if err := rows.Err(); err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	if err := rows.Close(); err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	if len(byID) != len(snapshot.Run.Nodes) {
		return orchestration.WorkflowSnapshot{}, fmt.Errorf("%w: incomplete workflow snapshot", orchestration.ErrConflict)
	}
	// A complete projection follows the stable node order, never query order.
	nodeIDs := make(map[string]bool)
	for _, node := range snapshot.Run.Nodes {
		task, found := byID[node.TaskID]
		if !found || node.ID == "" || nodeIDs[node.ID] || task.Generation != snapshot.Run.Generation {
			return orchestration.WorkflowSnapshot{}, fmt.Errorf("%w: inconsistent workflow snapshot", orchestration.ErrConflict)
		}
		nodeIDs[node.ID] = true
		snapshot.Tasks = append(snapshot.Tasks, task)
		delete(byID, node.TaskID)
	}
	var head int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM run_events WHERE owner=? AND run_id=?", owner, id).Scan(&head); err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	cursor, err := newWorkflowEventCursor(ctx, tx, owner, project, id, head, head)
	if err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	raw, err = json.Marshal(cursor)
	if err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	snapshot.SchemaVersion, snapshot.HostID, snapshot.HistoryGeneration = "workflow_snapshot.v1", cursor.Host, cursor.History
	snapshot.ProjectionVersion, snapshot.LastSeq = cursor.Projection, head
	snapshot.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	if len(snapshot.NextCursor) > 2048 {
		return orchestration.WorkflowSnapshot{}, errors.New("workflow snapshot cursor exceeds encoded byte limit")
	}
	raw, err = json.Marshal(snapshot)
	if err != nil {
		return orchestration.WorkflowSnapshot{}, err
	}
	if len(raw) > 256<<10 {
		return orchestration.WorkflowSnapshot{}, errors.New("workflow snapshot exceeds encoded byte limit")
	}
	return snapshot, nil
}
