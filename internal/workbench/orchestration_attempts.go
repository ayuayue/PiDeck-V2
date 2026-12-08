//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"example.com/pideck/internal/orchestration"
)

const delegationAttemptPageBytes = 256 << 10

type delegationAttemptsInput struct {
	ID          string `json:"id" jsonschema:"Delegation task ID owned by the parent session"`
	AfterNumber int64  `json:"afterNumber,omitempty" jsonschema:"Exclusive attempt number cursor; defaults to zero"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Page size from 1 to 20; defaults to 10"`
}

type delegationAttemptsPage struct {
	SchemaVersion   string                        `json:"schemaVersion"`
	TaskID          string                        `json:"taskId"`
	Attempts        []orchestration.AttemptRecord `json:"attempts"`
	NextAfterNumber int64                         `json:"nextAfterNumber"`
	HasMore         bool                          `json:"hasMore"`
}

func (a *app) addAttemptHistoryTool(server *mcp.Server, access orchestrationAccess) {
	mcp.AddTool(server, &mcp.Tool{Name: "orchestration_attempts", Description: "Read durable attempt snapshots for a task owned by this parent session. No agent is started, resumed or retried. afterNumber is exclusive; pass nextAfterNumber while hasMore is true. Default 10, maximum 20 records and 256 KiB of encoded page JSON; oversized single records fail explicitly without advancing the cursor. Legacy tasks without attempts return an empty page; unknown admission times remain absent."}, func(ctx context.Context, _ *mcp.CallToolRequest, in delegationAttemptsInput) (*mcp.CallToolResult, delegationAttemptsPage, error) {
		limit := in.Limit
		if limit == 0 {
			limit = 10
		}
		if in.AfterNumber < 0 || limit < 1 || limit > 20 {
			return nil, delegationAttemptsPage{}, errors.New("attempt history requires a nonnegative afterNumber and a limit of 1 to 20")
		}
		scope, engine, _, err := access(ctx, false)
		if err != nil {
			return nil, delegationAttemptsPage{}, err
		}
		// One lookahead distinguishes a full final page from a continuation.
		records, err := engine.Attempts(ctx, scope.scope.Owner, in.ID, in.AfterNumber, limit+1)
		if err != nil {
			return nil, delegationAttemptsPage{}, err
		}
		page, err := delegationAttemptPage(in.ID, in.AfterNumber, limit, records)
		return nil, page, err
	})
}

func delegationAttemptPage(taskID string, afterNumber int64, limit int, records []orchestration.AttemptRecord) (delegationAttemptsPage, error) {
	page := delegationAttemptsPage{SchemaVersion: "attempt_history.v1", TaskID: taskID, Attempts: []orchestration.AttemptRecord{}, NextAfterNumber: afterNumber}
	for i, record := range records {
		if i == limit {
			page.HasMore = true
			break
		}
		identity := record.Task.Attempt
		if record.Task.ID != taskID || identity == nil || !identity.Valid() || identity.Number <= page.NextAfterNumber {
			return delegationAttemptsPage{}, errors.New("invalid attempt history identity or order")
		}
		previous := page.NextAfterNumber
		page.Attempts = append(page.Attempts, record)
		page.NextAfterNumber = identity.Number
		page.HasMore = i+1 < len(records)
		raw, err := json.Marshal(page)
		if err != nil {
			return delegationAttemptsPage{}, err
		}
		if len(raw) > delegationAttemptPageBytes {
			if len(page.Attempts) == 1 {
				return delegationAttemptsPage{}, errors.New("attempt record exceeds the 256 KiB encoded history page limit")
			}
			page.Attempts = page.Attempts[:len(page.Attempts)-1]
			page.NextAfterNumber = previous
			page.HasMore = true
			break
		}
	}
	return page, nil
}
