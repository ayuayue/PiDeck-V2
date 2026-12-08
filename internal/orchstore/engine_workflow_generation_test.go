//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestEngineStageWorkflowRepairUsesDurableAdmissionWithoutDispatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := testStore(t)
	var calls atomic.Int32
	e, err := orchestration.New(ctx, s, testExecutor(func(context.Context, orchestration.Task, func(orchestration.Preparation) error) orchestration.Result {
		calls.Add(1)
		return orchestration.Result{Error: "staging dispatched work"}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	scope, run, _ := seedWorkflowRepair(t, s)
	before := repairBodies(t, s, "SELECT body FROM task_attempts")
	request := repairAdmissionRequest(run)
	type outcome struct {
		record orchestration.WorkflowRepairRecord
		err    error
	}
	results := make(chan outcome, 8)
	for range 8 {
		go func() {
			record, err := e.StageWorkflowRepair(ctx, scope, run.ID, request)
			results <- outcome{record, err}
		}()
	}
	var first orchestration.WorkflowRepairRecord
	for i := 0; i < 8; i++ {
		select {
		case result := <-results:
			if result.err != nil {
				t.Fatal(result.err)
			}
			if i == 0 {
				first = result.record
			} else if !reflect.DeepEqual(first, result.record) {
				t.Fatal("concurrent duplicate changed generation receipt")
			}
		case <-ctx.Done():
			t.Fatal("concurrent admissions did not finish")
		}
	}
	if first.Generation != 1 || len(first.Plan.Snapshot.Tasks[1].Output) <= 16<<10 {
		t.Fatalf("lost complete original generation: %+v", first)
	}
	status, err := e.WorkflowStatus(ctx, scope.Owner, run.ID)
	if err != nil || status.Run.State != orchestration.RepairPending || status.Run.Generation != 1 {
		t.Fatalf("stage was not visible through engine: %+v %v", status.Run, err)
	}
	for _, task := range status.Tasks {
		if task.State != orchestration.Pending || task.Attempt != nil || task.SessionID != "" || task.Generation != 1 {
			t.Fatalf("stage created execution evidence: %+v", task)
		}
	}
	first.Plan.Snapshot.Tasks[1].Output = "caller mutation"
	replayed, err := e.StageWorkflowRepair(ctx, scope, run.ID, request)
	if err != nil || replayed.Plan.Snapshot.Tasks[1].Output == "caller mutation" {
		t.Fatalf("receipt was aliased or duplicate failed: %v", err)
	}
	status, err = e.CancelWorkflow(ctx, scope.Owner, run.ID)
	if err != nil || status.Run.State != orchestration.Stopping || status.Run.Generation != 1 {
		t.Fatalf("staged generation cannot be cancelled: %+v %v", status.Run, err)
	}
	if _, err := e.StageWorkflowRepair(ctx, scope, run.ID, request); err != nil {
		t.Fatalf("duplicate stopped being observational after cancellation: %v", err)
	}
	var receipts int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM workflow_repairs").Scan(&receipts); err != nil || receipts != 1 {
		t.Fatalf("duplicate receipt count: %d %v", receipts, err)
	}
	if calls.Load() != 0 || !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts")) {
		t.Fatal("engine staging dispatched a worker or changed old attempts")
	}
}

func TestEngineStageWorkflowRepairFailureDoesNotPoisonEngine(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	e, err := orchestration.New(ctx, s, testExecutor(func(context.Context, orchestration.Task, func(orchestration.Preparation) error) orchestration.Result {
		t.Error("staging dispatched work")
		return orchestration.Result{}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	scope, run, _ := seedWorkflowRepair(t, s)
	request := repairAdmissionRequest(run)
	before := repairBodies(t, s, allRepairBodies)
	foreign := scope
	foreign.Owner = "foreign"
	if _, err := e.StageWorkflowRepair(ctx, foreign, run.ID, request); !errors.Is(err, orchestration.ErrNotFound) {
		t.Fatalf("foreign owner: %v", err)
	}
	changed := scope
	changed.Grant = "another turn"
	if _, err := e.StageWorkflowRepair(ctx, changed, run.ID, request); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("foreign grant: %v", err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_generation BEFORE INSERT ON workflow_repairs BEGIN SELECT RAISE(ABORT,'receipt insert blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StageWorkflowRepair(ctx, scope, run.ID, request); err == nil {
		t.Fatal("partial admission returned success")
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("rejected engine admission changed durable evidence")
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_generation"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StageWorkflowRepair(ctx, scope, run.ID, request); err != nil {
		t.Fatalf("failed admission poisoned engine or consumed request: %v", err)
	}
}
