//go:build !js && !android && !ios

package workbench

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"example.com/pideck/internal/orchestration"
)

type delegationRetryInput struct {
	ID        string                        `json:"id"`
	RequestID string                        `json:"requestId"`
	Expected  orchestration.AttemptIdentity `json:"expected"`
}

func (a *app) addRetryTool(server *mcp.Server, access orchestrationAccess) {
	mcp.AddTool(server, &mcp.Tool{Name: "orchestration_retry", Description: "Explicitly retry ONE standalone failed task with confirmed execution stop, owned by this parent session and its still-active original turn. Supply a stable requestId and the exact original attempt identity from orchestration_status. At most two attempts total; preserves frozen configuration, original Git input and deadlines, consumes the original grant budget, and uses a fresh session/worktree. Duplicate requests return the existing receipt without dispatch. Unknown, cancelled, workflow and artifact tasks cannot retry. No configuration overrides, automatic retry, merge or cleanup."}, func(ctx context.Context, _ *mcp.CallToolRequest, in delegationRetryInput) (*mcp.CallToolResult, orchestration.Task, error) {
		scope, engine, _, err := access(ctx, true)
		if err != nil {
			return nil, orchestration.Task{}, err
		}
		task, err := engine.Retry(ctx, scope.scope, in.ID, orchestration.RetryRequest{RequestID: in.RequestID, Expected: in.Expected})
		return nil, task, err
	})
}
