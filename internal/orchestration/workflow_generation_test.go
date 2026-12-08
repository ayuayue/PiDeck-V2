//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"reflect"
	"testing"
	"time"
)

type pausedGenerationStore struct {
	Store
	WorkflowStore
	status WorkflowStatus
}

func (s pausedGenerationStore) GetWorkflow(context.Context, string, string) (Workflow, error) {
	return s.status.Run, nil
}
func (s pausedGenerationStore) Get(_ context.Context, _, id string) (Task, error) {
	for _, task := range s.status.Tasks {
		if task.ID == id {
			return task, nil
		}
	}
	return Task{}, ErrNotFound
}

func TestWorkflowGenerationRemainsPausedAndKeepsIndependentEvidence(t *testing.T) {
	status := repairFixture(t)
	record, next, err := PrepareWorkflowGeneration(status.Run.Scope, status, WorkflowRepairRequest{RequestID: "repair", ExpectedRevision: status.Run.Revision, FailedTaskID: "reviewer"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if next.Run.State != RepairPending || next.Run.State.Terminal() || next.Tasks[0].Attempt != nil {
		t.Fatalf("staged generation has launch or terminal semantics: %+v", next)
	}
	// Only reads are implemented: an attempted save/admission/dispatch panics.
	e := &Engine{store: pausedGenerationStore{status: next}}
	progress, done, err := e.advanceWorkflow(context.Background(), context.Background(), status.Run.Scope.Owner, status.Run.ID)
	if err != nil || progress || done {
		t.Fatalf("scheduler advanced paused generation: %v %v %v", progress, done, err)
	}
	next.Tasks[0].Configuration.Resolved.Model = "new projection mutation"
	next.Tasks[0].CodePaths[0] = "different"
	if record.Plan.Snapshot.Tasks[0].Configuration.Resolved.Model == "new projection mutation" || !reflect.DeepEqual(record.Plan.Snapshot, status) {
		t.Fatal("new projection aliased original repair evidence")
	}
	if _, _, err := PrepareWorkflowGeneration(next.Run.Scope, next, record.Request, time.Now()); err == nil {
		t.Fatal("second repair generation accepted")
	}
}
