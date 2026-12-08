//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestDelegationMCPWorkflowEventsContinueAfterHostRestart(t *testing.T) {
	a, screen, parent, _, _ := orchestrationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	engine, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	scope := orchestration.Scope{Owner: parent.ID, Grant: "past-turn", Project: parent.WS, Deadline: time.Now().Add(time.Hour)}
	run := seedRepairPlanHost(t, ctx, store, scope)
	first, err := engine.WorkflowEventsSince(ctx, scope.Owner, scope.Project, run.ID, "", 1)
	if err != nil || !first.HasMore {
		t.Fatalf("initial audit page: %v", err)
	}
	var sessions int
	screen.Post(func() { sessions = len(a.byID) })
	screen.Settle()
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
	current, err := store.GetWorkflow(ctx, scope.Owner, run.ID)
	if err != nil || current.State != orchestration.Unknown {
		t.Fatalf("restart did not preserve unresolved execution: %v", err)
	}
	before := repairStageSnapshot(t, ctx, store, scope.Owner, run)
	want, err := store.WorkflowEventsSince(ctx, scope.Owner, scope.Project, run.ID, first.NextCursor, 200)
	if err != nil {
		t.Fatal(err)
	}
	result := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_events", delegationWorkflowEventsInput{ID: run.ID, Cursor: first.NextCursor, Limit: 200})
	if result.IsError {
		t.Fatalf("restart invalidated a persisted cursor: %+v", result.Content)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var got orchestration.WorkflowEventCursorPage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !workflowEventPagesEqual(t, got, want) || got.HostID != first.HostID || got.HistoryGeneration != first.HistoryGeneration || got.Head <= first.Head || got.Events[0].Seq != first.Next+1 {
		t.Fatal("restart continuation changed identity or omitted recovery events")
	}
	if repairStageSnapshot(t, ctx, store, scope.Owner, run) != before {
		t.Fatal("audit continuation changed recovered evidence")
	}
	screen.Post(func() {
		if len(a.byID) != sessions {
			t.Error("audit continuation replayed a provider")
		}
	})
	screen.Settle()
}
