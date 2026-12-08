//go:build !js && !android && !ios

package workbench

import (
	"context"
	"time"

	"example.com/pideck/internal/orchestration"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type delegationRepairResumeInput struct {
	ID               string `json:"id" jsonschema:"Owned workflow ID from the repair stage receipt"`
	RequestID        string `json:"requestId" jsonschema:"Stable idempotency key for this explicit resume command"`
	RepairRequestID  string `json:"repairRequestId" jsonschema:"Original repair stage requestId"`
	Generation       int64  `json:"generation" jsonschema:"Generation from the repair stage receipt"`
	ExpectedRevision int64  `json:"expectedRevision" jsonschema:"Revision from the repair stage receipt"`
}

// Describe the durable admission, never the current (possibly recovered) state.
type delegationRepairResumeReceipt struct {
	SchemaVersion string                              `json:"schemaVersion"`
	RunID         string                              `json:"runId"`
	Request       orchestration.WorkflowResumeRequest `json:"request"`
	Revision      int64                               `json:"revision"`
	AdmittedState orchestration.State                 `json:"admittedState"`
	ResumedAt     time.Time                           `json:"resumedAt"`
}

func (a *app) addWorkflowRepairResumeTool(server *mcp.Server, access orchestrationAccess) {
	mcp.AddTool(server, &mcp.Tool{Name: "orchestration_workflow_repair_resume", Description: "Explicitly resume a staged finite repair generation for an owned implement_review workflow in its still-active original parent turn. Pass the workflow ID, generation and revision from orchestration_workflow_repair_stage, its requestId as repairRequestId, and a stable new requestId. Original authorization, frozen inputs, complete evidence and deadline are rechecked before durable permission and dispatch. The exact same request only observes its bounded workflow_repair_resume.v1 admission receipt, including after cancellation or restart; it never replays dispatch. Receipt revision/admittedState describe admission, not current state: query orchestration_workflow_status. New attempts use isolated sessions/worktrees and fresh configuration confirmation; project checks require fresh human approval. Does not accept, merge or publish a candidate."}, func(ctx context.Context, _ *mcp.CallToolRequest, in delegationRepairResumeInput) (*mcp.CallToolResult, delegationRepairResumeReceipt, error) {
		scope, engine, _, err := access(ctx, true)
		if err != nil {
			return nil, delegationRepairResumeReceipt{}, err
		}
		status, err := engine.ResumeWorkflowRepair(ctx, scope.scope, in.ID, orchestration.WorkflowResumeRequest{
			RequestID: in.RequestID, RepairRequestID: in.RepairRequestID, Generation: in.Generation, ExpectedRevision: in.ExpectedRevision,
		})
		if err != nil {
			return nil, delegationRepairResumeReceipt{}, err
		}
		receipt := status.Run.Resume
		if receipt == nil {
			return nil, delegationRepairResumeReceipt{}, orchestration.ErrConflict
		}
		return nil, delegationRepairResumeReceipt{
			SchemaVersion: "workflow_repair_resume.v1", RunID: status.Run.ID, Request: receipt.Request,
			Revision: receipt.Request.ExpectedRevision + 1, AdmittedState: orchestration.Running, ResumedAt: receipt.ResumedAt,
		}, nil
	})
}
