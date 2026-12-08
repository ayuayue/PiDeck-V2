//go:build !js && !android && !ios

package orchestration

import "time"

// WorkflowResumeRequest binds permission to the staged generation and revision.
// A duplicate observes its original receipt; it cannot start another scheduler.
type WorkflowResumeRequest struct {
	RequestID        string `json:"requestId"`
	RepairRequestID  string `json:"repairRequestId"`
	Generation       int64  `json:"generation"`
	ExpectedRevision int64  `json:"expectedRevision"`
}

type WorkflowResumeReceipt struct {
	SchemaVersion string                `json:"schemaVersion"`
	Request       WorkflowResumeRequest `json:"request"`
	ResumedAt     time.Time             `json:"resumedAt"`
}
