//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func repairAdmissionRequest(run orchestration.Workflow) orchestration.WorkflowRepairRequest {
	return orchestration.WorkflowRepairRequest{RequestID: "repair-once", ExpectedRevision: run.Revision, FailedTaskID: "reviewer"}
}

func repairBodies(t *testing.T, s *Store, query string) [][]byte {
	t.Helper()
	rows, err := s.db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var bodies [][]byte
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return bodies
}

const allRepairBodies = "SELECT body FROM tasks UNION ALL SELECT body FROM task_attempts UNION ALL SELECT body FROM workflows UNION ALL SELECT body FROM workflow_repairs"

func TestWorkflowGenerationAdmissionPreservesEvidenceAndInvalidatesProjection(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	scope, run, _ := seedWorkflowRepair(t, s)
	before := repairBodies(t, s, "SELECT body FROM task_attempts")
	record, created, err := s.StageWorkflowRepair(ctx, scope, run.ID, repairAdmissionRequest(run), 32)
	if err != nil || !created || record.SchemaVersion != "workflow_generation.v1" || record.Generation != 1 || record.Plan.AdditionalAttempts != 2 {
		t.Fatalf("admission: %+v %v %v", record, created, err)
	}
	if len(record.Plan.Snapshot.Tasks[1].Output) <= 16<<10 || record.Plan.Snapshot.Tasks[0].Artifact == nil {
		t.Fatal("generation receipt lost full previous evidence")
	}
	current, err := s.GetWorkflow(ctx, scope.Owner, run.ID)
	if err != nil || current.State != orchestration.RepairPending || current.Revision != run.Revision+1 || current.Generation != 1 || current.RepairRequestID != record.Request.RequestID || current.Acceptance != nil {
		t.Fatalf("new generation: %+v %v", current, err)
	}
	for i, old := range record.Plan.Snapshot.Tasks {
		task, err := s.Get(ctx, scope.Owner, old.ID)
		if err != nil || task.Generation != 1 || task.State != orchestration.Pending || task.Revision != old.Revision+1 || task.Attempt != nil || task.Stopped ||
			task.Artifact != nil || task.InputArtifact != nil || task.CheckApproval != nil || task.CheckResult != nil || task.Verification != nil || task.Review != nil ||
			task.Output != "" || task.Error != "" || task.SessionID != "" || task.Workspace != "" || task.BaseCommit != "" || len(task.Reports) != 0 ||
			task.Configuration.Confirmed || task.Configuration.Effective != nil || task.InputCommit != run.BaseCommit ||
			!reflect.DeepEqual(task.Configuration.Resolved, old.Configuration.Resolved) || !reflect.DeepEqual(task.Configuration.Requested, old.Configuration.Requested) ||
			!reflect.DeepEqual(task.CodePaths, old.CodePaths) || !task.Deadline.Equal(old.Deadline) || task.Scope != old.Scope {
			t.Fatalf("task %d retained stale evidence or changed frozen input: %+v %v", i, task, err)
		}
		// Even a caller with the new revision cannot revive the old execution.
		old.Revision = task.Revision + 1
		if err := s.Save(ctx, old); !errors.Is(err, orchestration.ErrConflict) {
			t.Fatalf("old generation callback accepted: %v", err)
		}
		task.Attempt = &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: "cccccccccccccccccccccccccccccccc", Number: 1, Fence: 1}
		if _, err := s.ActivateTask(ctx, task, 4); !errors.Is(err, orchestration.ErrConflict) {
			t.Fatalf("paused generation dispatched: %v", err)
		}
		task.Generation = 0
		if _, err := s.ActivateTask(ctx, task, 4); !errors.Is(err, orchestration.ErrConflict) {
			t.Fatalf("forged legacy activation dispatched: %v", err)
		}
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts")) {
		t.Fatal("admission overwrote or invented execution history")
	}
	for _, next := range []orchestration.Workflow{run, current} {
		next.State, next.Revision = orchestration.Running, current.Revision+1
		if err := s.SaveWorkflow(ctx, next); !errors.Is(err, orchestration.ErrConflict) {
			t.Fatalf("ordinary save resumed paused generation: %v", err)
		}
	}
	current.State, current.Revision = orchestration.Stopping, current.Revision+1
	if err := s.SaveWorkflow(ctx, current); err != nil {
		t.Fatalf("paused generation cannot be cancelled: %v", err)
	}
	current.State, current.Revision = orchestration.Running, current.Revision+1
	if err := s.SaveWorkflow(ctx, current); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("stopping generation was resumed by ordinary save: %v", err)
	}
	for _, node := range run.Nodes {
		task, err := s.Get(ctx, scope.Owner, node.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		task.State, task.Stopped, task.Revision = orchestration.Cancelled, true, task.Revision+1
		if err := s.Save(ctx, task); err != nil {
			t.Fatalf("unlaunched generation cannot be cancelled: %v", err)
		}
	}
	current.State = orchestration.Cancelled
	if err := s.SaveWorkflow(ctx, current); err != nil {
		t.Fatalf("workflow cancellation receipt: %v", err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts")) {
		t.Fatal("cancellation changed old execution history")
	}
	record.Plan.Snapshot.Tasks[0].Artifact.Commit = "caller mutation"
	replay, created, err := s.StageWorkflowRepair(ctx, scope, run.ID, repairAdmissionRequest(run), 1)
	if err != nil || created || replay.Plan.Snapshot.Tasks[0].Artifact.Commit == "caller mutation" {
		t.Fatalf("duplicate replaced evidence or recharged budget: %+v %v %v", replay, created, err)
	}
}

func TestWorkflowGenerationAdmissionIsAtomicAndBudgeted(t *testing.T) {
	for _, mode := range []string{"budget", "missing_history", "mismatched_history", "task_update", "workflow_update", "receipt_insert"} {
		t.Run(mode, func(t *testing.T) {
			s := testStore(t)
			scope, run, _ := seedWorkflowRepair(t, s)
			budget := 32
			var statement string
			switch mode {
			case "budget":
				budget = 4 // Three reserved logical tasks plus two new executions.
			case "missing_history":
				statement = "DELETE FROM task_attempts WHERE task_id='reviewer'"
			case "mismatched_history":
				statement = `UPDATE task_attempts SET body=json_set(body,'$.output','mismatch') WHERE task_id='reviewer'`
			case "task_update":
				statement = `CREATE TRIGGER fail_generation BEFORE UPDATE ON tasks WHEN NEW.id='reviewer' BEGIN SELECT RAISE(ABORT,'task update blocked'); END`
			case "workflow_update":
				statement = `CREATE TRIGGER fail_generation BEFORE UPDATE ON workflows BEGIN SELECT RAISE(ABORT,'workflow update blocked'); END`
			case "receipt_insert":
				statement = `CREATE TRIGGER fail_generation BEFORE INSERT ON workflow_repairs BEGIN SELECT RAISE(ABORT,'receipt insert blocked'); END`
			}
			if statement != "" {
				if _, err := s.db.Exec(statement); err != nil {
					t.Fatal(err)
				}
			}
			before := repairBodies(t, s, allRepairBodies)
			if _, created, err := s.StageWorkflowRepair(context.Background(), scope, run.ID, repairAdmissionRequest(run), budget); err == nil || created {
				t.Fatalf("unsafe/partial admission succeeded: %v %v", created, err)
			}
			if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
				t.Fatal("rejected admission changed durable evidence")
			}
		})
	}
}

func TestWorkflowGenerationConcurrentRequestsAndSharedReservation(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	scope, run, _ := seedWorkflowRepair(t, s)
	var createdCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			record, created, err := s.StageWorkflowRepair(ctx, scope, run.ID, repairAdmissionRequest(run), 5)
			if err != nil || record.Generation != 1 {
				t.Errorf("duplicate admission: %+v %v", record, err)
			}
			if created {
				createdCount.Add(1)
			}
		})
	}
	wg.Wait()
	if createdCount.Load() != 1 {
		t.Fatalf("created %d generations", createdCount.Load())
	}
	request := repairAdmissionRequest(run)
	for _, changed := range []orchestration.WorkflowRepairRequest{
		{RequestID: request.RequestID, ExpectedRevision: run.Revision + 1, FailedTaskID: request.FailedTaskID},
		{RequestID: request.RequestID, ExpectedRevision: run.Revision, FailedTaskID: "writer"},
		{RequestID: "other", ExpectedRevision: run.Revision, FailedTaskID: request.FailedTaskID},
	} {
		if _, created, err := s.StageWorkflowRepair(ctx, scope, run.ID, changed, 32); !errors.Is(err, orchestration.ErrConflict) || created {
			t.Fatalf("request rebound: %v %v", created, err)
		}
	}
	// Pending generation reservations already spend the shared caller budget.
	config, _ := orchestration.Resolve(scope, testRequest("extra"), nil, orchestration.Selection{})
	task := orchestration.Task{ID: "extra", Revision: 1, Scope: scope, Deadline: scope.Deadline, State: orchestration.Queued, Configuration: config}
	if _, _, err := s.Create(ctx, task, 4, 5); !errors.Is(err, orchestration.ErrBudget) {
		t.Fatalf("generation reservations did not share task budget: %v", err)
	}
	// Decoding the stored repair record cannot mutate either current or history.
	var raw []byte
	if err := s.db.QueryRow("SELECT body FROM workflow_repairs").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var record orchestration.WorkflowRepairRecord
	if err := json.Unmarshal(raw, &record); err != nil || len(record.Plan.Snapshot.Tasks) != 3 {
		t.Fatalf("durable receipt: %v", err)
	}
}
