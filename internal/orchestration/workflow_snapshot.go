//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
)

// WorkflowSnapshot is a complete bounded summary at LastSeq, not a dump of
// execution inputs or transcripts. The cursor continues audit facts only;
// audit events must not be applied as if they were projection deltas.
type WorkflowSnapshot struct {
	SchemaVersion     string                   `json:"schemaVersion"`
	HostID            string                   `json:"hostId"`
	HistoryGeneration string                   `json:"historyGeneration"`
	ProjectionVersion int                      `json:"projectionVersion"`
	LastSeq           int64                    `json:"lastSeq"`
	NextCursor        string                   `json:"nextCursor"`
	Run               WorkflowRunProjection    `json:"run"`
	Tasks             []WorkflowTaskProjection `json:"tasks"`
}

type WorkflowRunProjection struct {
	ID         string         `json:"id"`
	Revision   int64          `json:"revision"`
	State      State          `json:"state"`
	Generation int64          `json:"generation"`
	Template   string         `json:"template"`
	Nodes      []WorkflowNode `json:"nodes"`
}

type WorkflowTaskProjection struct {
	ID                     string           `json:"id"`
	Revision               int64            `json:"revision"`
	State                  State            `json:"state"`
	Generation             int64            `json:"generation"`
	Role                   string           `json:"role"`
	Attempt                *AttemptIdentity `json:"attempt,omitempty"`
	ConfigurationConfirmed bool             `json:"configurationConfirmed"`
	Stopped                bool             `json:"processStopped"`
}

// WorkflowSnapshotStore owns the single read transaction, including scope,
// projection and history checkpoint. Reading never acquires an execution grant.
type WorkflowSnapshotStore interface {
	WorkflowSnapshot(context.Context, string, string, string) (WorkflowSnapshot, error)
}

func (e *Engine) WorkflowSnapshot(ctx context.Context, owner, project, id string) (WorkflowSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return WorkflowSnapshot{}, err
	}
	store, ok := e.store.(WorkflowSnapshotStore)
	if !ok {
		return WorkflowSnapshot{}, errors.New("workflow snapshot persistence unavailable")
	}
	return store.WorkflowSnapshot(ctx, owner, project, id)
}
