package remotewire

import "encoding/json"

// WorkflowSnapshot is the bounded, authoritative workflow projection served
// to remote clients. It intentionally excludes execution inputs and outputs.
type WorkflowSnapshot struct {
	SchemaVersion     string         `json:"schemaVersion"`
	HostID            string         `json:"hostId"`
	HistoryGeneration string         `json:"historyGeneration"`
	ProjectionVersion int            `json:"projectionVersion"`
	LastSeq           int64          `json:"lastSeq"`
	NextCursor        string         `json:"nextCursor"`
	Run               WorkflowRun    `json:"run"`
	Tasks             []WorkflowTask `json:"tasks"`
}

type WorkflowRun struct {
	ID         string         `json:"id"`
	Revision   int64          `json:"revision"`
	State      string         `json:"state"`
	Generation int64          `json:"generation"`
	Template   string         `json:"template"`
	Nodes      []WorkflowNode `json:"nodes"`
}

type WorkflowNode struct {
	ID        string   `json:"id"`
	TaskID    string   `json:"taskId"`
	DependsOn []string `json:"dependsOn,omitempty"`
}

type WorkflowTask struct {
	ID                     string          `json:"id"`
	Revision               int64           `json:"revision"`
	State                  string          `json:"state"`
	Generation             int64           `json:"generation"`
	Role                   string          `json:"role"`
	Attempt                json.RawMessage `json:"attempt,omitempty"`
	ConfigurationConfirmed bool            `json:"configurationConfirmed"`
	Stopped                bool            `json:"processStopped"`
}

// WorkflowEventCursorPage carries audit events only; it is not a projection
// delta. Clients must fetch a new snapshot when the server rejects a cursor.
type WorkflowEventCursorPage struct {
	RunID             string          `json:"runId"`
	Head              int64           `json:"head"`
	Next              int64           `json:"next"`
	HasMore           bool            `json:"hasMore"`
	Events            []WorkflowEvent `json:"events"`
	SchemaVersion     string          `json:"schemaVersion"`
	HostID            string          `json:"hostId"`
	HistoryGeneration string          `json:"historyGeneration"`
	ProjectionVersion int             `json:"projectionVersion"`
	NextCursor        string          `json:"nextCursor"`
}

type WorkflowEvent struct {
	Seq  int64           `json:"seq"`
	Data json.RawMessage `json:"data"`
}
