//go:build !js && !android && !ios

package workbench

import (
	"context"
	"time"

	"example.com/pideck/internal/orchestration"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type delegationRepairStageInput struct {
	ID               string `json:"id" jsonschema:"Owned workflow ID returned by orchestration_workflow_repair_plan"`
	RequestID        string `json:"requestId" jsonschema:"Stable idempotency key for this explicit staging command"`
	ExpectedRevision int64  `json:"expectedRevision" jsonschema:"Revision returned by the read-only repair plan"`
	FailedTaskID     string `json:"failedTaskId" jsonschema:"Failed review or project-check task ID from the repair plan"`
}

// The durable repair record contains a complete failure snapshot. Expose only
// the bounded admission receipt; callers can inspect evidence via attempts.
type delegationRepairStageReceipt struct {
	SchemaVersion      string              `json:"schemaVersion"`
	RunID              string              `json:"runId"`
	Generation         int64               `json:"generation"`
	RequestID          string              `json:"requestId"`
	ExpectedRevision   int64               `json:"expectedRevision"`
	Revision           int64               `json:"revision"`
	StagedState        orchestration.State `json:"stagedState"`
	CreatedAt          time.Time           `json:"createdAt"`
	AffectedNodes      []string            `json:"affectedNodes"`
	AdditionalAttempts int                 `json:"additionalAttempts"`
}

func (a *app) addWorkflowRepairStageTool(server *mcp.Server, access orchestrationAccess) {
	mcp.AddTool(server, &mcp.Tool{Name: "orchestration_workflow_repair_stage", Description: "Explicitly admit the finite repair plan for an owned implement_review workflow in its still-active original parent turn. Pass the workflow ID, failedTaskId, expectedRevision returned by orchestration_workflow_repair_plan, and a stable requestId. The transaction rechecks original authorization, revision, complete durable evidence and shared budget; the exact same request is idempotent and a different request conflicts. Returns a bounded workflow_repair_stage.v1 admission receipt (stagedState and revision describe admission, not current run state); use orchestration_workflow_status for current state. Staging keeps generation 1 in repair_pending and clears stale current outputs, approvals and effective configuration; it does not start or resume workers, approve project checks, or accept a candidate. Use orchestration_workflow_repair_resume as a separate explicit command to permit execution of this staged generation."}, func(ctx context.Context, _ *mcp.CallToolRequest, in delegationRepairStageInput) (*mcp.CallToolResult, delegationRepairStageReceipt, error) {
		scope, engine, _, err := access(ctx, true)
		if err != nil {
			return nil, delegationRepairStageReceipt{}, err
		}
		record, err := engine.StageWorkflowRepair(ctx, scope.scope, in.ID, orchestration.WorkflowRepairRequest{
			RequestID: in.RequestID, ExpectedRevision: in.ExpectedRevision, FailedTaskID: in.FailedTaskID,
		})
		if err != nil {
			return nil, delegationRepairStageReceipt{}, err
		}
		return nil, delegationRepairStageReceipt{
			SchemaVersion: "workflow_repair_stage.v1", RunID: record.RunID, Generation: record.Generation,
			RequestID: record.Request.RequestID, ExpectedRevision: record.Request.ExpectedRevision,
			Revision: record.Plan.Snapshot.Run.Revision + 1, StagedState: orchestration.RepairPending,
			CreatedAt: record.CreatedAt, AffectedNodes: record.Plan.AffectedNodes,
			AdditionalAttempts: record.Plan.AdditionalAttempts,
		}, nil
	})
}
