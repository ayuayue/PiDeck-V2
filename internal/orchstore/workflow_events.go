//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"example.com/pideck/internal/orchestration"
)

// WorkflowEvent contains bounded audit facts, never transcripts or credentials.
// Sequence numbers belong to one owner/run stream, not to a global counter.
type WorkflowEvent struct {
	Seq  int64           `json:"seq"`
	Data json.RawMessage `json:"data"`
}

type WorkflowEventPage struct {
	RunID   string          `json:"runId"`
	Head    int64           `json:"head"`
	Next    int64           `json:"next"`
	HasMore bool            `json:"hasMore"`
	Events  []WorkflowEvent `json:"events"`
}

// WorkflowEvents is an internal storage read. The numeric position is not a
// remote cursor: transport history identity and authorization are still required.
func (s *Store) WorkflowEvents(ctx context.Context, owner, project, id string, after int64, limit int) (WorkflowEventPage, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowEventPage{}, err
	}
	defer tx.Rollback()
	page, err := workflowEvents(ctx, tx, owner, project, id, after, limit, 256<<10)
	if err != nil {
		return WorkflowEventPage{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkflowEventPage{}, err
	}
	return page, nil
}

func workflowEvents(ctx context.Context, tx *sql.Tx, owner, project, id string, after int64, limit, byteLimit int) (WorkflowEventPage, error) {
	page := WorkflowEventPage{RunID: id, Next: after, Events: []WorkflowEvent{}}
	if after < 0 || limit < 1 || limit > 200 {
		return page, orchestration.ErrConflict
	}
	var found int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM workflows WHERE id=? AND owner=? AND json_extract(body,'$.scope.project')=?`, id, owner, project).Scan(&found); err != nil {
		return page, err
	}
	if found != 1 {
		return page, orchestration.ErrNotFound
	}
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM run_events WHERE owner=? AND run_id=?", owner, id).Scan(&page.Head); err != nil {
		return page, err
	}
	if after > page.Head {
		return page, orchestration.ErrConflict
	}
	rows, err := tx.QueryContext(ctx, "SELECT seq,body FROM run_events WHERE owner=? AND run_id=? AND seq>? ORDER BY seq LIMIT ?", owner, id, after, limit)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var event WorkflowEvent
		var raw []byte
		if err := rows.Scan(&event.Seq, &raw); err != nil {
			return WorkflowEventPage{}, err
		}
		event.Data = json.RawMessage(raw)
		if event.Seq != page.Next+1 || len(event.Data) > 16<<10 || !json.Valid(event.Data) {
			return WorkflowEventPage{}, fmt.Errorf("%w: invalid or discontinuous workflow event history", ErrWorkflowSnapshotRequired)
		}
		page.Events = append(page.Events, event)
		previous := page.Next
		page.Next = event.Seq
		page.HasMore = event.Seq < page.Head
		encoded, err := json.Marshal(page)
		if err != nil {
			return WorkflowEventPage{}, err
		}
		if len(encoded) > byteLimit {
			page.Events = page.Events[:len(page.Events)-1]
			page.Next = previous
			page.HasMore = true
			break
		}
	}
	if err := rows.Err(); err != nil {
		return WorkflowEventPage{}, err
	}
	if len(page.Events) == 0 && page.Next < page.Head {
		return WorkflowEventPage{}, fmt.Errorf("%w: missing workflow event history", ErrWorkflowSnapshotRequired)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		return WorkflowEventPage{}, err
	}
	if len(encoded) > byteLimit {
		return WorkflowEventPage{}, errors.New("workflow event page exceeds encoded byte limit")
	}
	// Finish the read before releasing the connection; head and page come from
	// the same SQLite snapshot even if a writer commits during pagination.
	if err := rows.Close(); err != nil {
		return WorkflowEventPage{}, err
	}
	return page, nil
}
