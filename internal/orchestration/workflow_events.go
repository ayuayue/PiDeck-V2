//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrWorkflowSnapshotRequired rejects a stale or incompatible continuation.
// Discard the cursor; it never grants authority to execute work.
var ErrWorkflowSnapshotRequired = errors.New("workflow snapshot required")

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

type WorkflowEventCursorPage struct {
	WorkflowEventPage
	SchemaVersion     string `json:"schemaVersion"`
	HostID            string `json:"hostId"`
	HistoryGeneration string `json:"historyGeneration"`
	ProjectionVersion int    `json:"projectionVersion"`
	NextCursor        string `json:"nextCursor"`
}

// WorkflowEventStore reads authorization, history identity and events in one
// transaction. Audit pagination does not provide a synchronized run projection.
type WorkflowEventStore interface {
	WorkflowEventsSince(context.Context, string, string, string, string, int) (WorkflowEventCursorPage, error)
}

// WorkflowEventsSince reads committed audit facts without dispatching work or
// acquiring the scheduler lock. The store owns the consistent read transaction.
func (e *Engine) WorkflowEventsSince(ctx context.Context, owner, project, id, cursor string, limit int) (WorkflowEventCursorPage, error) {
	if err := ctx.Err(); err != nil {
		return WorkflowEventCursorPage{}, err
	}
	store, ok := e.store.(WorkflowEventStore)
	if !ok {
		return WorkflowEventCursorPage{}, errors.New("workflow event persistence unavailable")
	}
	return store.WorkflowEventsSince(ctx, owner, project, id, cursor, limit)
}
