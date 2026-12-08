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
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestDelegationMCPRepairResumeRejectsAuthorizationAndInvalidInputs(t *testing.T) {
	a, screen, parent, other, untrusted := orchestrationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	engine, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	scope := orchestration.Scope{Owner: parent.ID, Grant: "repair-turn", Project: parent.WS, Deadline: start.Add(time.Hour)}
	run := seedRepairPlanHost(t, ctx, store, scope)
	if _, err := engine.StageWorkflowRepair(ctx, scope, run.ID, orchestration.WorkflowRepairRequest{RequestID: "stage-once", ExpectedRevision: run.Revision, FailedTaskID: "reviewer"}); err != nil {
		t.Fatal(err)
	}
	input := delegationRepairResumeInput{ID: run.ID, RequestID: "resume-once", RepairRequestID: "stage-once", Generation: 1, ExpectedRevision: run.Revision + 1}
	before := repairStageSnapshot(t, ctx, store, scope.Owner, run)
	var sessions int
	screen.Post(func() { sessions = len(a.byID) })
	screen.Settle()
	setTurn := func(s *session, id string, at time.Time, status chat.Status) {
		screen.Post(func() { s.turns.Set([]turn{{ID: id, Start: at, Status: status}}) })
		screen.Settle()
	}
	reject := func(s *session, in any) {
		t.Helper()
		if result := callRepairMCP(t, a, screen, ctx, s, "orchestration_workflow_repair_resume", in); !result.IsError {
			t.Fatalf("unauthorized resume accepted: %+v", result.StructuredContent)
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
	for _, field := range []string{"id", "request", "repair", "generation", "revision"} {
		bad := input
		switch field {
		case "id":
			bad.ID = "missing"
		case "request":
			bad.RequestID = ""
		case "repair":
			bad.RepairRequestID = "another-repair"
		case "generation":
			bad.Generation++
		case "revision":
			bad.ExpectedRevision++
		}
		reject(parent, bad)
	}
	reject(parent, map[string]any{"id": input.ID, "requestId": input.RequestID, "repairRequestId": input.RepairRequestID, "generation": input.Generation, "expectedRevision": input.ExpectedRevision, "owner": other.ID})
	setTurn(parent, scope.Grant, start, chat.Completed)
	reject(parent, input)
	setTurn(parent, scope.Grant, start.Add(-2*time.Hour), chat.Running)
	reject(parent, input)
	if repairStageSnapshot(t, ctx, store, scope.Owner, run) != before {
		t.Fatal("rejected resume changed durable state or attempts")
	}
	screen.Post(func() {
		if len(a.byID) != sessions {
			t.Error("rejected resume created a session")
		}
	})
	screen.Settle()
}

func TestDelegationMCPRepairResumeReplayAfterCancellationAndRestart(t *testing.T) {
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
			if _, err := engine.StageWorkflowRepair(ctx, scope, run.ID, orchestration.WorkflowRepairRequest{RequestID: "stage-once", ExpectedRevision: run.Revision, FailedTaskID: "reviewer"}); err != nil {
				t.Fatal(err)
			}
			request := orchestration.WorkflowResumeRequest{RequestID: "resume-once", RepairRequestID: "stage-once", Generation: 1, ExpectedRevision: run.Revision + 1}
			// Persist permission without dispatch, modelling a crash between
			// the transaction commit and the first scheduler instruction.
			admitted, created, err := store.ResumeWorkflowRepair(ctx, scope, run.ID, request)
			if err != nil || !created || admitted.Resume == nil {
				t.Fatalf("persist resume: %v", err)
			}
			wantState := orchestration.Stopping
			if mode == "cancel" {
				if _, err := engine.CancelWorkflow(ctx, scope.Owner, run.ID); err != nil {
					t.Fatal(err)
				}
			} else {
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
			screen.Post(func() { parent.turns.Set([]turn{{ID: scope.Grant, Start: start, Status: chat.Running}}) })
			screen.Settle()
			current, err := store.GetWorkflow(ctx, scope.Owner, run.ID)
			if err != nil || current.State != wantState {
				t.Fatalf("wrong current state: %s %v", current.State, err)
			}
			before := repairStageSnapshot(t, ctx, store, scope.Owner, run)
			var sessions int
			screen.Post(func() { sessions = len(a.byID) })
			screen.Settle()
			input := delegationRepairResumeInput{ID: run.ID, RequestID: request.RequestID, RepairRequestID: request.RepairRequestID, Generation: request.Generation, ExpectedRevision: request.ExpectedRevision}
			for i := 0; i < 2; i++ {
				result := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_repair_resume", input)
				if result.IsError {
					t.Fatalf("historical resume rejected: %+v", result.Content)
				}
				raw, _ := json.Marshal(result.StructuredContent)
				var receipt delegationRepairResumeReceipt
				if err := json.Unmarshal(raw, &receipt); err != nil || receipt.SchemaVersion != "workflow_repair_resume.v1" || receipt.RunID != run.ID ||
					!reflect.DeepEqual(receipt.Request, request) || receipt.Revision != request.ExpectedRevision+1 || receipt.AdmittedState != orchestration.Running ||
					!receipt.ResumedAt.Equal(admitted.Resume.ResumedAt) || len(raw) > 1024 || strings.Contains(string(raw), "must-not-start") || strings.Contains(string(raw), "完整失败证据") {
					t.Fatalf("invalid resume receipt: %s %v", raw, err)
				}
			}
			input.RequestID = "different-request"
			if result := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_repair_resume", input); !result.IsError {
				t.Fatal("resume permission rebound to another request")
			}
			if repairStageSnapshot(t, ctx, store, scope.Owner, run) != before {
				t.Fatal("receipt replay changed state or attempts")
			}
			screen.Post(func() {
				if len(a.byID) != sessions {
					t.Error("receipt replay started a provider")
				}
			})
			screen.Settle()
		})
	}
}
