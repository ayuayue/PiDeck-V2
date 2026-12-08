//go:build !js && !android && !ios

package workbench

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type delegationRepairPlanInput struct {
	ID           string `json:"id"`
	FailedTaskID string `json:"failedTaskId"`
}

// Full evidence stays in the durable attempt history, not in the tool response.
type delegationRepairPlan struct {
	SchemaVersion      string   `json:"schemaVersion"`
	RunID              string   `json:"runId"`
	Revision           int64    `json:"revision"`
	Generation         int64    `json:"generation"`
	FailedTaskID       string   `json:"failedTaskId"`
	AffectedNodes      []string `json:"affectedNodes"`
	AdditionalAttempts int      `json:"additionalAttempts"`
}

func (a *app) addWorkflowRepairPlanTool(server *mcp.Server, access orchestrationAccess) {
	mcp.AddTool(server, &mcp.Tool{Name: "orchestration_workflow_repair_plan", Description: "Read a finite repair preflight for an owned implement_review workflow in its still-active original parent turn. Supply the failed review or project-check task ID. Validates original authorization, confirmed stops, candidate-bound failure and complete durable attempt history. Returns workflow_repair_plan.v1 with revision, affected node IDs and additional attempt count; complete evidence remains available through orchestration_attempts. This is not admission or permission to execute: no task, generation, budget or approval is changed and no worker is started, resumed or retried. Unknown, cancelled, expired, already repaired or accepted runs are rejected."}, func(ctx context.Context, _ *mcp.CallToolRequest, in delegationRepairPlanInput) (*mcp.CallToolResult, delegationRepairPlan, error) {
		scope, engine, _, err := access(ctx, true)
		if err != nil {
			return nil, delegationRepairPlan{}, err
		}
		plan, err := engine.PlanWorkflowRepair(ctx, scope.scope, in.ID, in.FailedTaskID)
		if err != nil {
			return nil, delegationRepairPlan{}, err
		}
		return nil, delegationRepairPlan{
			SchemaVersion: "workflow_repair_plan.v1", RunID: plan.Snapshot.Run.ID,
			Revision: plan.Snapshot.Run.Revision, Generation: plan.Snapshot.Run.Generation,
			FailedTaskID: plan.FailedTaskID, AffectedNodes: plan.AffectedNodes, AdditionalAttempts: plan.AdditionalAttempts,
		}, nil
	})
}
