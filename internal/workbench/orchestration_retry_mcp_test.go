//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/orchestration"
)

func callRetryMCP(t *testing.T, a *app, screen *nsgotest.App, ctx context.Context, caller *session, input any) *mcp.CallToolResult {
	t.Helper()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := a.orchestrationServer(caller).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "retry-test", Version: "1"}, nil).Connect(ctx, ct, nil)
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
		value, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "orchestration_retry", Arguments: input})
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
		t.Fatalf("MCP retry call failed: %+v", result)
	}
	return result.value
}

func decodeRetryTask(t *testing.T, result *mcp.CallToolResult) orchestration.Task {
	t.Helper()
	if result.IsError {
		t.Fatalf("retry rejected: %+v", result)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var task orchestration.Task
	if err := json.Unmarshal(raw, &task); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestDelegationMCPRetryRejectsUnauthorizedOrUnsafeRequests(t *testing.T) {
	a, screen, parent, other, untrusted := orchestrationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	scope := orchestration.Scope{Owner: parent.ID, Grant: "retry-grant", Project: parent.WS, Deadline: start.Add(time.Hour)}
	config, err := orchestration.Resolve(scope, orchestration.Request{RequestID: "retry-original", Prompt: "review", Selection: orchestration.Selection{Backend: "pi", Provider: "unavailable", Model: "must-not-start"}}, nil, orchestration.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	previous := orchestration.Task{ID: fmt.Sprintf("%032x", 1), Revision: 1, Scope: scope, Configuration: config, State: orchestration.Failed, Stopped: true,
		Attempt:  &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: fmt.Sprintf("%032x", 101), Number: 1, Fence: 1},
		Deadline: scope.Deadline, BaseCommit: "0123456789abcdef0123456789abcdef01234567", Error: "old failure"}
	if _, _, err := store.Create(ctx, previous, 4, 32); err != nil {
		t.Fatal(err)
	}
	input := delegationRetryInput{ID: previous.ID, RequestID: "explicit-retry", Expected: *previous.Attempt}
	before, err := store.Attempts(ctx, parent.ID, previous.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	setTurn := func(caller *session, id string, at time.Time) {
		screen.Post(func() { caller.turns.Set([]turn{{ID: id, Start: at, Status: chat.Running}}) })
		screen.Settle()
	}
	reject := func(caller *session, in any) {
		t.Helper()
		if result := callRetryMCP(t, a, screen, ctx, caller, in); !result.IsError {
			t.Fatalf("unauthorized retry accepted: %+v", result)
		}
	}
	reject(parent, input) // No active turn.
	setTurn(parent, "new-grant", start)
	reject(parent, input) // Same parent, different turn.
	setTurn(parent, scope.Grant, start.Add(time.Minute))
	reject(parent, input) // Matching ID cannot extend the original deadline.
	setTurn(parent, scope.Grant, start)
	setTurn(other, scope.Grant, start)
	setTurn(untrusted, scope.Grant, start)
	reject(other, input)
	reject(untrusted, input)
	screen.Post(func() { other.orchestrationID = "managed-task" })
	screen.Settle()
	reject(other, input)
	screen.Post(func() { parent.Target = target{Kind: targetSSH, Host: "example"} })
	screen.Settle()
	reject(parent, input)
	screen.Post(func() { parent.Target = localTarget })
	screen.Settle()
	for _, in := range []any{
		delegationRetryInput{ID: previous.ID, RequestID: "", Expected: input.Expected},
		delegationRetryInput{ID: previous.ID, RequestID: "retry", Expected: orchestration.AttemptIdentity{}},
		delegationRetryInput{ID: "missing", RequestID: "retry", Expected: input.Expected},
		map[string]any{"id": previous.ID, "requestId": "retry", "expected": input.Expected, "owner": other.ID},
		map[string]any{"id": previous.ID, "requestId": "retry", "expected": input.Expected, "selection": map[string]string{"model": "override"}},
	} {
		reject(parent, in)
	}
	changed := input
	changed.Expected.Fence++
	reject(parent, changed)
	after, err := store.Attempts(ctx, parent.ID, previous.ID, 0, 10)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("rejected authorization changed evidence: %+v %v", after, err)
	}
	for i, test := range []struct {
		name   string
		mutate func(*orchestration.Task)
	}{
		{"cancelled", func(task *orchestration.Task) { task.State = orchestration.Cancelled }},
		{"workflow", func(task *orchestration.Task) { task.WorkflowID = "workflow" }},
		{"artifact", func(task *orchestration.Task) { task.Artifact = &orchestration.CodeArtifact{} }},
		{"legacy", func(task *orchestration.Task) { task.Attempt = nil }},
		{"unstopped", func(task *orchestration.Task) { task.Stopped = false }},
		{"unknown", func(task *orchestration.Task) { task.State, task.Stopped = orchestration.Unknown, false }},
	} {
		task := previous
		task.ID, task.Configuration.Requested.RequestID = fmt.Sprintf("%032x", i+2), test.name
		task.Attempt = &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: fmt.Sprintf("%032x", i+102), Number: 1, Fence: 1}
		expected := *task.Attempt
		test.mutate(&task)
		if _, _, err := store.Create(ctx, task, 4, 32); err != nil {
			t.Fatal(err)
		}
		beforeTask, err := store.Get(ctx, parent.ID, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		reject(parent, delegationRetryInput{ID: task.ID, RequestID: "retry-" + test.name, Expected: expected})
		if afterTask, err := store.Get(ctx, parent.ID, task.ID); err != nil || !reflect.DeepEqual(beforeTask, afterTask) {
			t.Fatalf("unsafe %s source changed: %+v %v", test.name, afterTask, err)
		}
	}
	screen.Post(func() {
		if len(a.byID) != 3 {
			t.Error("rejected MCP retry created a worker")
		}
	})
	screen.Settle()
}
