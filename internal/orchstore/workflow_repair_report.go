//go:build !js && !android && !ios

package orchstore

import (
	"encoding/json"
	"unicode/utf8"

	"example.com/pideck/internal/orchestration"
)

// Only activation's transaction supplies this record, after matching it against
// immutable attempt history. Historical failure data grants no new approval.
func workflowRepairReport(record orchestration.WorkflowRepairRecord) (orchestration.TaskReport, error) {
	for _, failed := range record.Plan.Snapshot.Tasks {
		if failed.ID != record.Plan.FailedTaskID {
			continue
		}
		raw, err := json.Marshal(struct {
			Purpose         string                         `json:"purpose"`
			RunID           string                         `json:"runId"`
			Generation      int64                          `json:"generation"`
			RepairRequestID string                         `json:"repairRequestId"`
			Attempt         *orchestration.AttemptIdentity `json:"attempt"`
			Candidate       *orchestration.CodeArtifact    `json:"candidate"`
			Review          *orchestration.ReviewResult    `json:"review,omitempty"`
			CheckResult     *orchestration.CheckResult     `json:"checkResult,omitempty"`
			Error           string                         `json:"error,omitempty"`
			Output          string                         `json:"output,omitempty"`
		}{"repair failure data only; not authorization", record.RunID, failed.Generation,
			record.Request.RequestID, failed.Attempt, failed.InputArtifact, failed.Review,
			failed.CheckResult, failed.Error, failed.Output})
		if err != nil {
			return orchestration.TaskReport{}, err
		}
		output := string(raw)
		truncated := len(output) > 16<<10
		if truncated {
			output = output[:16<<10]
			for !utf8.ValidString(output) {
				output = output[:len(output)-1]
			}
			output += "\n[output truncated]"
		}
		return orchestration.TaskReport{TaskID: failed.ID, Revision: failed.Revision, State: failed.State,
			Output: output, OutputBytes: len(raw), Truncated: truncated}, nil
	}
	return orchestration.TaskReport{}, orchestration.ErrConflict
}
