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

	"example.com/pideck/internal/orchestration"
	"example.com/pideck/internal/orchstore"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func seedRepairPlanHost(t *testing.T, ctx context.Context, store *orchstore.Store, scope orchestration.Scope) orchestration.Workflow {
	t.Helper()
	base := strings.Repeat("a", 40)
	run := orchestration.Workflow{ID: "repair-run", Revision: 1, Scope: scope, RequestID: "repair-plan", Hash: "frozen",
		State: orchestration.Running, Template: "implement_review", BaseCommit: base, Deadline: scope.Deadline,
		Nodes: []orchestration.WorkflowNode{
			{ID: "implement", TaskID: "writer"},
			{ID: "review-1", TaskID: "reviewer", DependsOn: []string{"implement"}},
			{ID: "summary", TaskID: "summary", DependsOn: []string{"review-1"}, Always: true},
		}}
	var tasks []orchestration.Task
	for i, node := range run.Nodes {
		config, err := orchestration.Resolve(scope, orchestration.Request{RequestID: node.ID, Prompt: "review",
			Selection: orchestration.Selection{Backend: "pi", Provider: "unavailable", Model: "must-not-start"}}, nil, orchestration.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, orchestration.Task{ID: node.TaskID, Revision: 1, Scope: scope, Hash: node.ID, State: orchestration.Pending,
			Configuration: config, WorkflowID: run.ID, Role: []string{"implement", "review", "summary"}[i], CodePaths: []string{"src"},
			InputCommit: base, Deadline: run.Deadline})
	}
	run, created, err := store.CreateWorkflow(ctx, run, tasks, 32)
	if err != nil || !created {
		t.Fatalf("create repair fixture: %v", err)
	}
	artifact := &orchestration.CodeArtifact{ID: "writer", TaskID: "writer", InputCommit: base, InputTree: base,
		Commit: strings.Repeat("b", 40), OutputTree: strings.Repeat("c", 40), Paths: []string{"src/main.go"},
		CandidateOnly: true, StopEvidence: orchestration.CandidateStopEvidence}
	for i := 0; i < 2; i++ {
		task, err := store.Get(ctx, scope.Owner, tasks[i].ID)
		if err != nil {
			t.Fatal(err)
		}
		task.Attempt = &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: fmt.Sprintf("%032x", i+1), Number: 1, Fence: 1}
		task, err = store.ActivateTask(ctx, task, 4)
		if err != nil {
			t.Fatal(err)
		}
		task.State, task.Stopped = orchestration.Completed, true
		task.SessionID, task.Workspace, task.BaseCommit = "session-"+task.ID, "workspace-"+task.ID, base
		task.Configuration.Effective, task.Configuration.Confirmed = &task.Configuration.Resolved, true
		if i == 0 {
			task.Artifact = artifact
		} else {
			task.State, task.Error = orchestration.Failed, "review gate failed"
			task.InputCommit, task.BaseCommit, task.InputArtifact = artifact.Commit, artifact.Commit, artifact
			task.Verification = &orchestration.Verification{Check: orchestration.CandidateCheck, DefinitionHash: orchestration.CandidateCheckHash(),
				ArtifactID: artifact.ID, Commit: artifact.Commit, Tree: artifact.OutputTree, Passed: true}
			task.Review = &orchestration.ReviewResult{SchemaVersion: "review.v1", ArtifactID: artifact.ID, Commit: artifact.Commit,
				Tree: artifact.OutputTree, Summary: "fix required", Verdict: "request_changes", Findings: []orchestration.ReviewFinding{}}
			task.Output = strings.Repeat("完整失败证据\x00", 5000)
		}
		task.Revision++
		if err := store.Save(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	run.State, run.Revision = orchestration.RepairPending, run.Revision+1
	if err := store.SaveWorkflow(ctx, run); err != nil {
		t.Fatal(err)
	}
	return run
}

func callRepairPlanMCP(t *testing.T, a *app, screen *nsgotest.App, ctx context.Context, caller *session, input any) *mcp.CallToolResult {
	t.Helper()
	return callRepairMCP(t, a, screen, ctx, caller, "orchestration_workflow_repair_plan", input)
}

func callRepairMCP(t *testing.T, a *app, screen *nsgotest.App, ctx context.Context, caller *session, toolName string, input any) *mcp.CallToolResult {
	t.Helper()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := a.orchestrationServer(caller).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "repair-plan-test", Version: "1"}, nil).Connect(ctx, ct, nil)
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
		value, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: input})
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
		t.Fatalf("MCP preflight transport failed: %v", result.err)
	}
	return result.value
}

func TestDelegationMCPRepairPlanIsOwnedBoundedAndReadOnly(t *testing.T) {
	a, screen, parent, other, untrusted := orchestrationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	_, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	scope := orchestration.Scope{Owner: parent.ID, Grant: "repair-turn", Project: parent.WS, Deadline: start.Add(time.Hour)}
	run := seedRepairPlanHost(t, ctx, store, scope)
	snapshot := func() string {
		t.Helper()
		durable, err := store.GetWorkflow(ctx, scope.Owner, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		values := []any{durable}
		for _, node := range run.Nodes {
			task, err := store.Get(ctx, scope.Owner, node.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			attempts, err := store.Attempts(ctx, scope.Owner, node.TaskID, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			values = append(values, task, attempts)
		}
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	before := snapshot()
	var sessions int
	screen.Post(func() { sessions = len(a.byID) })
	screen.Settle()
	input := delegationRepairPlanInput{ID: run.ID, FailedTaskID: "reviewer"}
	setTurn := func(s *session, id string, at time.Time, status chat.Status) {
		screen.Post(func() { s.turns.Set([]turn{{ID: id, Start: at, Status: status}}) })
		screen.Settle()
	}
	reject := func(s *session, in any) {
		t.Helper()
		if result := callRepairPlanMCP(t, a, screen, ctx, s, in); !result.IsError {
			t.Fatalf("unauthorized or invalid preflight accepted: %+v", result.StructuredContent)
		}
	}
	reject(parent, input)
	setTurn(parent, "new-turn", start, chat.Running)
	reject(parent, input)
	setTurn(parent, scope.Grant, start.Add(time.Minute), chat.Running)
	reject(parent, input)
	setTurn(parent, scope.Grant, start, chat.Running)
	for i := 0; i < 2; i++ {
		result := callRepairPlanMCP(t, a, screen, ctx, parent, input)
		if result.IsError {
			t.Fatalf("valid preflight rejected: %+v", result.Content)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var plan delegationRepairPlan
		if err := json.Unmarshal(raw, &plan); err != nil {
			t.Fatal(err)
		}
		if plan.SchemaVersion != "workflow_repair_plan.v1" || plan.RunID != run.ID || plan.Revision != run.Revision ||
			plan.Generation != 0 || plan.FailedTaskID != "reviewer" || plan.AdditionalAttempts != 2 ||
			!reflect.DeepEqual(plan.AffectedNodes, []string{"implement", "review-1", "summary"}) ||
			len(raw) > 1024 || strings.Contains(string(raw), "完整失败证据") || strings.Contains(string(raw), "must-not-start") {
			t.Fatalf("unexpected plan summary: %s", raw)
		}
	}
	setTurn(other, scope.Grant, start, chat.Running)
	setTurn(untrusted, scope.Grant, start, chat.Running)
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
		delegationRepairPlanInput{ID: "missing", FailedTaskID: "reviewer"},
		delegationRepairPlanInput{ID: run.ID, FailedTaskID: "writer"},
		delegationRepairPlanInput{ID: run.ID},
		map[string]any{"id": run.ID, "failedTaskId": "reviewer", "owner": other.ID},
		map[string]any{"id": run.ID, "failedTaskId": "reviewer", "selection": map[string]string{"model": "override"}},
	} {
		reject(parent, in)
	}
	setTurn(parent, scope.Grant, start, chat.Completed)
	reject(parent, input)
	setTurn(parent, scope.Grant, start.Add(-2*time.Hour), chat.Running)
	reject(parent, input)
	if snapshot() != before {
		t.Fatal("preflight changed durable workflow or attempt evidence")
	}
	screen.Post(func() {
		if len(a.byID) != sessions {
			t.Error("preflight started a worker session")
		}
	})
	screen.Settle()
}
