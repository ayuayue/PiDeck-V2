//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"

	"example.com/pideck/internal/orchestration"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type delegationWorkflowEventsInput struct {
	ID     string `json:"id" jsonschema:"Workflow ID owned by this parent session"`
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque nextCursor from this workflow's previous audit page; omit to start"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Page size from 1 to 200; defaults to 50"`
}

func (a *app) addWorkflowEventsTool(server *mcp.Server, access orchestrationAccess) {
	mcp.AddTool(server, &mcp.Tool{Name: "orchestration_workflow_events", OutputSchema: workflowEventsOutputSchema(), Description: "Read committed audit events for a workflow owned by this trusted local parent session, including after its turn ends. Never starts or resumes work. Pass nextCursor to continue; default 50, maximum 200 whole events and 256 KiB of encoded page JSON. Cursors bind host, owner, project, run and persisted history; workflow snapshot required means discard the cursor and reread authoritative status, then restart audit pagination. Audit pages are not synchronized workflow projection snapshots. Errors return no new cursor; no event is truncated or skipped."}, func(ctx context.Context, _ *mcp.CallToolRequest, in delegationWorkflowEventsInput) (*mcp.CallToolResult, orchestration.WorkflowEventCursorPage, error) {
		limit := in.Limit
		if limit == 0 {
			limit = 50
		}
		if limit < 1 || limit > 200 {
			return nil, orchestration.WorkflowEventCursorPage{}, errors.New("workflow events limit must be between 1 and 200")
		}
		scope, engine, _, err := access(ctx, false)
		if err != nil {
			return nil, orchestration.WorkflowEventCursorPage{}, err
		}
		page, err := engine.WorkflowEventsSince(ctx, scope.scope.Owner, scope.scope.Project, in.ID, in.Cursor, limit)
		return nil, page, err
	})
}

// The SDK infers Go JSON v2 RawMessage as a byte array. Declare the event
// object's schema here while returning the original stored JSON unchanged.
func workflowEventsOutputSchema() map[string]any {
	properties := map[string]any{
		"hasMore": map[string]any{"type": "boolean"},
		"events": map[string]any{"type": "array", "maxItems": 200, "items": map[string]any{
			"type": "object", "required": []string{"seq", "data"}, "additionalProperties": false,
			"properties": map[string]any{
				"seq":  map[string]any{"type": "integer", "minimum": 1},
				"data": map[string]any{"type": "object"},
			},
		}},
	}
	for _, key := range []string{"runId", "schemaVersion", "hostId", "historyGeneration", "nextCursor"} {
		properties[key] = map[string]any{"type": "string"}
	}
	for _, key := range []string{"head", "next", "projectionVersion"} {
		properties[key] = map[string]any{"type": "integer", "minimum": 0}
	}
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false,
		"required": []string{"runId", "schemaVersion", "hostId", "historyGeneration", "projectionVersion", "nextCursor", "head", "next", "hasMore", "events"}}
}
