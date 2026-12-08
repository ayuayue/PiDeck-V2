//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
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

func callRepairStageMCP(t *testing.T, a *app, screen *nsgotest.App, ctx context.Context, caller *session, input any) *mcp.CallToolResult {
	t.Helper()
	return callRepairMCP(t, a, screen, ctx, caller, "orchestration_workflow_repair_stage", input)
}

func TestDelegationMCPRepairStageIsExplicitIdempotentAndPaused(t *testing.T) {
	a, screen, parent, _, _ := orchestrationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	_, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	scope := orchestration.Scope{Owner: parent.ID, Grant: "repair-turn", Project: parent.WS, Deadline: start.Add(time.Hour)}
	run := seedRepairPlanHost(t, ctx, store, scope)
	screen.Post(func() { parent.turns.Set([]turn{{ID: scope.Grant, Start: start, Status: chat.Running}}) })
	screen.Settle()
	before, err := store.Attempts(ctx, scope.Owner, "reviewer", 0, 10)
	if err != nil || len(before) != 1 || before[0].Task.Output == "" {
		t.Fatalf("missing original reviewer evidence: %v", err)
	}
	input := delegationRepairStageInput{ID: run.ID, RequestID: "stage-once", ExpectedRevision: run.Revision, FailedTaskID: "reviewer"}
	readSessions := func() int {
		var count int
		screen.Post(func() { count = len(a.byID) })
		screen.Settle()
		return count
	}
	sessions := readSessions()
	for i := 0; i < 2; i++ {
		result := callRepairStageMCP(t, a, screen, ctx, parent, input)
		if result.IsError {
			t.Fatalf("valid stage rejected: %+v", result.Content)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var receipt delegationRepairStageReceipt
		if err := json.Unmarshal(data, &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.SchemaVersion != "workflow_repair_stage.v1" || receipt.RunID != run.ID || receipt.Generation != 1 ||
			receipt.RequestID != input.RequestID || receipt.ExpectedRevision != run.Revision || receipt.Revision != run.Revision+1 ||
			receipt.StagedState != orchestration.RepairPending || receipt.AdditionalAttempts != 2 ||
			!reflect.DeepEqual(receipt.AffectedNodes, []string{"implement", "review-1", "summary"}) || len(data) > 1024 ||
			strings.Contains(string(data), "完整失败证据") || strings.Contains(string(data), "must-not-start") {
			t.Fatalf("invalid stage receipt: %s", data)
		}
	}
	staged, err := store.GetWorkflow(ctx, scope.Owner, run.ID)
	if err != nil || staged.Generation != 1 || staged.State != orchestration.RepairPending || staged.Revision != run.Revision+1 || staged.Resume != nil {
		t.Fatalf("stage started or corrupted a generation: %+v %v", staged, err)
	}
	for _, node := range run.Nodes {
		task, err := store.Get(ctx, scope.Owner, node.TaskID)
		if err != nil || task.Generation != 1 || task.State != orchestration.Pending || task.Attempt != nil || task.SessionID != "" ||
			task.Workspace != "" || task.Artifact != nil || task.InputArtifact != nil || task.Configuration.Effective != nil || task.Configuration.Confirmed {
			t.Fatalf("new generation retained execution evidence: %+v %v", task, err)
		}
	}
	after, err := store.Attempts(ctx, scope.Owner, "reviewer", 0, 10)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("staging overwrote immutable prior attempts")
	}
	otherScope := scope
	otherScope.Grant = "another-turn"
	if _, err := a.orchestration.engine.StageWorkflowRepair(ctx, otherScope, run.ID, orchestration.WorkflowRepairRequest{
		RequestID: input.RequestID, ExpectedRevision: input.ExpectedRevision, FailedTaskID: input.FailedTaskID,
	}); err == nil {
		t.Fatal("duplicate staging escaped original grant binding")
	}
	changed := input
	changed.RequestID = "different-request"
	if result := callRepairStageMCP(t, a, screen, ctx, parent, changed); !result.IsError {
		t.Fatal("a different request was rebound to the admitted generation")
	}
	if got := readSessions(); got != sessions {
		t.Fatalf("staging started a session: before=%d after=%d", sessions, got)
	}
}

func TestDelegationMCPRepairStageRejectsAuthorizationAndInvalidInputs(t *testing.T) {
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
	input := delegationRepairStageInput{ID: run.ID, RequestID: "stage-once", ExpectedRevision: run.Revision, FailedTaskID: "reviewer"}
	before := repairStageSnapshot(t, ctx, store, scope.Owner, run)
	setTurn := func(s *session, id string, at time.Time, status chat.Status) {
		screen.Post(func() { s.turns.Set([]turn{{ID: id, Start: at, Status: status}}) })
		screen.Settle()
	}
	reject := func(s *session, in any) {
		t.Helper()
		if result := callRepairStageMCP(t, a, screen, ctx, s, in); !result.IsError {
			t.Fatalf("unauthorized stage accepted: %+v", result.StructuredContent)
		}
	}
	reject(parent, input)
	setTurn(parent, "new-turn", start, chat.Running)
	reject(parent, input)
	setTurn(parent, scope.Grant, start.Add(time.Minute), chat.Running)
	reject(parent, input)
	setTurn(parent, scope.Grant, start, chat.Running)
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
	setTurn(parent, scope.Grant, start, chat.Running)
	for _, bad := range []delegationRepairStageInput{
		{ID: "missing", RequestID: input.RequestID, ExpectedRevision: input.ExpectedRevision, FailedTaskID: input.FailedTaskID},
		{ID: run.ID, RequestID: input.RequestID, ExpectedRevision: input.ExpectedRevision + 1, FailedTaskID: input.FailedTaskID},
		{ID: run.ID, RequestID: input.RequestID, ExpectedRevision: input.ExpectedRevision, FailedTaskID: "writer"},
		{ID: run.ID, ExpectedRevision: input.ExpectedRevision, FailedTaskID: input.FailedTaskID},
	} {
		reject(parent, bad)
	}
	reject(parent, map[string]any{"id": run.ID, "requestId": input.RequestID, "expectedRevision": input.ExpectedRevision, "failedTaskId": "reviewer", "owner": other.ID})
	setTurn(parent, scope.Grant, start, chat.Completed)
	reject(parent, input)
	setTurn(parent, scope.Grant, start.Add(-2*time.Hour), chat.Running)
	reject(parent, input)
	if repairStageSnapshot(t, ctx, store, scope.Owner, run) != before {
		t.Fatal("rejected staging changed durable state or attempt history")
	}
}

func repairStageSnapshot(t *testing.T, ctx context.Context, store *orchstore.Store, owner string, run orchestration.Workflow) string {
	t.Helper()
	current, err := store.GetWorkflow(ctx, owner, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	values := []any{current}
	for _, node := range run.Nodes {
		task, err := store.Get(ctx, owner, node.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		history, err := store.Attempts(ctx, owner, node.TaskID, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, task, history)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestDelegationMCPRepairStageReplayAfterCancellationAndRestart(t *testing.T) {
	for _, mode := range []string{"cancel", "restart"} {
		t.Run(mode, func(t *testing.T) {
			a, screen, parent, _, _ := orchestrationFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			engine, store, err := a.orchestration.open()
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			scope := orchestration.Scope{Owner: parent.ID, Grant: "repair-turn", Project: parent.WS, Deadline: start.Add(time.Hour)}
			run := seedRepairPlanHost(t, ctx, store, scope)
			screen.Post(func() { parent.turns.Set([]turn{{ID: scope.Grant, Start: start, Status: chat.Running}}) })
			screen.Settle()
			var sessions int
			screen.Post(func() { sessions = len(a.byID) })
			screen.Settle()
			input := delegationRepairStageInput{ID: run.ID, RequestID: "stage-once", ExpectedRevision: run.Revision, FailedTaskID: "reviewer"}
			first := callRepairStageMCP(t, a, screen, ctx, parent, input)
			if first.IsError {
				t.Fatalf("stage failed: %+v", first.Content)
			}
			wantReceipt, err := json.Marshal(first.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			wantState := orchestration.Stopping
			if mode == "cancel" {
				result := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_cancel", delegationID{ID: run.ID})
				if result.IsError {
					t.Fatalf("cancellation failed: %+v", result.Content)
				}
			} else {
				// Close the actual database and construct a new Engine, whose
				// recovery marks the old generation unknown without replay.
				if err := engine.Close(ctx); err != nil {
					t.Fatal(err)
				}
				a.orchestration.mu.Lock()
				a.orchestration.engine, a.orchestration.store = nil, nil
				a.orchestration.mu.Unlock()
				_, store, err = a.orchestration.open()
				if err != nil {
					t.Fatal(err)
				}
				wantState = orchestration.Unknown
			}
			current, err := store.GetWorkflow(ctx, scope.Owner, run.ID)
			if err != nil || current.State != wantState || current.Resume != nil {
				t.Fatalf("unexpected current state: %s %v", current.State, err)
			}
			before := repairStageSnapshot(t, ctx, store, scope.Owner, run)
			for i := 0; i < 2; i++ {
				result := callRepairStageMCP(t, a, screen, ctx, parent, input)
				if result.IsError {
					t.Fatalf("historical receipt rejected: %+v", result.Content)
				}
				got, err := json.Marshal(result.StructuredContent)
				if err != nil || string(got) != string(wantReceipt) {
					t.Fatalf("replay changed the admission receipt: %v", err)
				}
			}
			if repairStageSnapshot(t, ctx, store, scope.Owner, run) != before {
				t.Fatal("historical receipt replay changed current state or attempts")
			}
			screen.Post(func() {
				if len(a.byID) != sessions {
					t.Error("historical receipt replay started a session")
				}
			})
			screen.Settle()
		})
	}
}
