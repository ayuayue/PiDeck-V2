//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"example.com/pideck/internal/orchestration"
)

func attemptHistoryRecord(number int64, output string) orchestration.AttemptRecord {
	return orchestration.AttemptRecord{Task: orchestration.Task{
		ID: "history-task", Revision: number, State: orchestration.Completed, Stopped: true, Output: output,
		Attempt: &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: fmt.Sprintf("%032x", number), Number: number, Fence: number},
	}}
}

func TestDelegationAttemptPagePreservesEvidenceAndContinuation(t *testing.T) {
	records := []orchestration.AttemptRecord{attemptHistoryRecord(1, "first"), attemptHistoryRecord(3, "third"), attemptHistoryRecord(8, "eighth")}
	page, err := delegationAttemptPage("history-task", 0, 2, records)
	if err != nil || len(page.Attempts) != 2 || !page.HasMore || page.NextAfterNumber != 3 || !reflect.DeepEqual(page.Attempts, records[:2]) {
		t.Fatalf("count pagination lost evidence or continuation: %+v %v", page, err)
	}
	last, err := delegationAttemptPage("history-task", page.NextAfterNumber, 1, records[2:])
	if err != nil || len(last.Attempts) != 1 || last.HasMore || last.NextAfterNumber != 8 || !reflect.DeepEqual(last.Attempts[0], records[2]) {
		t.Fatalf("full final page advertised extra history: %+v %v", last, err)
	}
	empty, err := delegationAttemptPage("history-task", 8, 2, nil)
	if err != nil || empty.Attempts == nil || len(empty.Attempts) != 0 || empty.HasMore || empty.NextAfterNumber != 8 {
		t.Fatalf("empty page changed the cursor: %+v %v", empty, err)
	}
	// JSON escaping, not the raw string length, determines the transport budget.
	large := []orchestration.AttemptRecord{attemptHistoryRecord(1, strings.Repeat("\x00", 24000)), attemptHistoryRecord(3, strings.Repeat("\x00", 24000))}
	bounded, err := delegationAttemptPage("history-task", 0, 2, large)
	encoded, marshalErr := json.Marshal(bounded)
	if err != nil || marshalErr != nil || len(encoded) > delegationAttemptPageBytes || len(bounded.Attempts) != 1 || !bounded.HasMore || bounded.NextAfterNumber != 1 || !reflect.DeepEqual(bounded.Attempts[0], large[0]) {
		t.Fatalf("byte pagination truncated evidence or skipped a record: bytes=%d page=%+v err=%v/%v", len(encoded), bounded, err, marshalErr)
	}
	remaining, err := delegationAttemptPage("history-task", bounded.NextAfterNumber, 2, large[1:])
	if err != nil || len(remaining.Attempts) != 1 || remaining.HasMore || remaining.NextAfterNumber != 3 || remaining.Attempts[0].Task.Output != large[1].Task.Output {
		t.Fatalf("byte-limited continuation lost the next record: %+v %v", remaining, err)
	}
	if _, err := delegationAttemptPage("history-task", 0, 1, []orchestration.AttemptRecord{attemptHistoryRecord(1, strings.Repeat("\x00", 50000))}); err == nil {
		t.Fatal("oversized single evidence silently disappeared or was truncated")
	}
	for name, record := range map[string]orchestration.AttemptRecord{
		"wrong_task": {Task: orchestration.Task{ID: "other"}},
		"legacy":     {Task: orchestration.Task{ID: "history-task"}},
		"old_cursor": records[0],
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := delegationAttemptPage("history-task", 1, 2, []orchestration.AttemptRecord{record}); err == nil {
				t.Fatal("invalid history advanced the cursor")
			}
		})
	}
}

func TestDelegationMCPAttemptHistoryIsOwnedAndReadOnly(t *testing.T) {
	a, screen, parent, other, untrusted := orchestrationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	record := attemptHistoryRecord(1, "durable result")
	record.Task.State, record.Task.Stopped = orchestration.Unknown, false
	record.Task.Scope = orchestration.Scope{Owner: parent.ID, Grant: "past-turn", Project: parent.WS, Deadline: time.Now().Add(time.Hour)}
	record.Task.Deadline = record.Task.Scope.Deadline
	record.Task.Configuration.Requested.RequestID = "attempt-history"
	record.Task.Configuration.Effective = &orchestration.Selection{Backend: "acp", Instance: "missing-provider", Model: "confirmed-model"}
	record.Task.Configuration.Confirmed = true
	record.Task.SessionID, record.Task.Workspace = "never-start-this-session", "retained-workspace"
	if _, _, err := store.Create(ctx, record.Task, 4, 32); err != nil {
		t.Fatal(err)
	}
	legacy := record.Task
	legacy.ID, legacy.Attempt, legacy.Configuration.Requested.RequestID = "legacy-task", nil, "legacy-history"
	legacy.State, legacy.Stopped = orchestration.Completed, true
	if _, _, err := store.Create(ctx, legacy, 4, 32); err != nil {
		t.Fatal(err)
	}
	before, err := store.Attempts(ctx, parent.ID, record.Task.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var sessionCount int
	screen.Post(func() { sessionCount = len(a.byID) })
	screen.Settle()
	call := func(caller *session, input any) *mcp.CallToolResult {
		t.Helper()
		st, ct := mcp.NewInMemoryTransports()
		ss, err := a.orchestrationServer(caller).Connect(ctx, st, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer ss.Close()
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "attempt-history-test", Version: "1"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		type response struct {
			value *mcp.CallToolResult
			err   error
		}
		done := make(chan response, 1)
		go func() {
			value, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "orchestration_attempts", Arguments: input})
			done <- response{value, err}
		}()
		var result response
		screen.WaitUntil(5*time.Second, func() bool {
			select {
			case result = <-done:
				return true
			default:
				return false
			}
		})
		if result.err != nil || result.value == nil {
			t.Fatalf("MCP history call failed: %+v", result)
		}
		return result.value
	}
	decode := func(result *mcp.CallToolResult) delegationAttemptsPage {
		t.Helper()
		if result.IsError {
			t.Fatalf("history rejected: %+v", result)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var page delegationAttemptsPage
		if err = json.Unmarshal(raw, &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	page := decode(call(parent, delegationAttemptsInput{ID: record.Task.ID}))
	if page.SchemaVersion != "attempt_history.v1" || page.TaskID != record.Task.ID || !reflect.DeepEqual(page.Attempts, before) || page.HasMore || page.NextAfterNumber != 1 {
		t.Fatalf("MCP did not expose the exact durable evidence: %+v", page)
	}
	for _, input := range []delegationAttemptsInput{{ID: record.Task.ID, AfterNumber: 1, Limit: 1}, {ID: legacy.ID}} {
		page := decode(call(parent, input))
		if page.Attempts == nil || len(page.Attempts) != 0 || page.HasMore || page.NextAfterNumber != input.AfterNumber {
			t.Fatalf("history read fabricated an attempt: %+v", page)
		}
	}
	for _, input := range []delegationAttemptsInput{{ID: record.Task.ID, AfterNumber: -1}, {ID: record.Task.ID, Limit: -1}, {ID: record.Task.ID, Limit: 21}, {ID: "missing-task"}} {
		if result := call(parent, input); !result.IsError {
			t.Fatalf("invalid history query succeeded: %+v", input)
		}
	}
	for _, caller := range []*session{other, untrusted} {
		if result := call(caller, delegationAttemptsInput{ID: record.Task.ID}); !result.IsError {
			t.Fatal("unauthorized caller read another task's history")
		}
		if result := call(caller, map[string]any{"id": record.Task.ID, "owner": parent.ID}); !result.IsError {
			t.Fatal("caller supplied ownership bypassed history authorization")
		}
	}
	screen.Post(func() { other.orchestrationID = "managed-worker" })
	screen.Settle()
	if result := call(other, delegationAttemptsInput{ID: record.Task.ID}); !result.IsError {
		t.Fatal("managed worker read another task's history")
	}
	after, err := store.Attempts(ctx, parent.ID, record.Task.ID, 0, 10)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("history read mutated durable evidence: %v", err)
	}
	screen.Post(func() {
		if len(a.byID) != sessionCount || a.byID[record.Task.SessionID] != nil || parent.busy() || other.busy() {
			t.Error("history read started or resumed an agent")
		}
	})
	screen.Settle()
}
