//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestWorkflowGenerationRecoveryNeverReplaysStagedAdmission(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	scope, run, _ := seedWorkflowRepair(t, s)
	before := repairBodies(t, s, "SELECT body FROM task_attempts")
	request := repairAdmissionRequest(run)
	record, created, err := s.StageWorkflowRepair(ctx, scope, run.ID, request, 32)
	if err != nil || !created {
		t.Fatalf("stage: %v %v", created, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	e, err := orchestration.New(ctx, s, testExecutor(func(context.Context, orchestration.Task, func(orchestration.Preparation) error) orchestration.Result {
		calls.Add(1)
		return orchestration.Result{Error: "unexpected dispatch"}
	}))
	if err != nil {
		t.Fatal(err)
	}
	current, err := e.WorkflowStatus(ctx, scope.Owner, run.ID)
	if err != nil || current.Run.State != orchestration.Unknown || current.Run.Generation != 1 {
		t.Fatalf("recovered generation: %+v %v", current.Run, err)
	}
	for _, task := range current.Tasks {
		if task.State != orchestration.Cancelled || !task.Stopped || task.Attempt != nil || task.Generation != 1 {
			t.Fatalf("staged reservation became an execution: %+v", task)
		}
	}
	replayed, created, err := s.StageWorkflowRepair(ctx, scope, run.ID, request, 1)
	if err != nil || created || !reflect.DeepEqual(record, replayed) {
		t.Fatalf("recovery replay changed original receipt: %+v %v %v", replayed, created, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts")) {
		t.Fatal("recovery replaced old generation evidence")
	}
	closeEngine(t, e)
	if calls.Load() != 0 {
		t.Fatal("recovery or duplicate started a worker")
	}
}

func TestWorkflowGenerationAdmissionRejectsStaleAndUnauthorizedInputs(t *testing.T) {
	for _, mode := range []string{"owner", "project", "grant", "extended_deadline", "expired", "revision", "blank_request", "wrong_failure", "terminal"} {
		t.Run(mode, func(t *testing.T) {
			s := testStore(t)
			scope, run, _ := seedWorkflowRepair(t, s)
			request := repairAdmissionRequest(run)
			want := orchestration.ErrConflict
			switch mode {
			case "owner":
				scope.Owner, want = "foreign", orchestration.ErrNotFound
			case "project":
				scope.Project = "foreign"
			case "grant":
				scope.Grant = "new turn"
			case "extended_deadline":
				scope.Deadline = scope.Deadline.Add(time.Minute)
			case "expired":
				scope.Deadline = time.Now().Add(-time.Minute)
			case "revision":
				request.ExpectedRevision++
			case "blank_request":
				request.RequestID = " "
			case "wrong_failure":
				request.FailedTaskID = "writer"
			case "terminal":
				run.State, run.Revision = orchestration.Failed, run.Revision+1
				if err := s.SaveWorkflow(context.Background(), run); err != nil {
					t.Fatal(err)
				}
				request.ExpectedRevision = run.Revision
			}
			before := repairBodies(t, s, allRepairBodies)
			if _, created, err := s.StageWorkflowRepair(context.Background(), scope, run.ID, request, 32); !errors.Is(err, want) || created {
				t.Fatalf("unsafe admission: %v %v", created, err)
			}
			if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
				t.Fatal("rejection changed stored evidence")
			}
		})
	}
}

func TestWorkflowGenerationMigrationPreservesVersionSixEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	seedWorkflowRepair(t, s)
	for _, table := range []string{"tasks", "task_attempts", "workflows"} {
		// Unknown source fields must survive migration byte-for-byte.
		if _, err := s.db.Exec("UPDATE " + table + ` SET body=CAST('{"unknownEvidence":true, ' || substr(CAST(body AS TEXT),2) AS BLOB)`); err != nil {
			t.Fatal(err)
		}
	}
	before := repairBodies(t, s, allRepairBodies)
	removeWorkflowEventFixture(t, s)
	for _, statement := range []string{"DROP TABLE workflow_repairs", "PRAGMA user_version=6"} {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var version, records int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 10 {
		t.Fatalf("generation compatibility gate: %d %v", version, err)
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM workflow_repairs").Scan(&records); err != nil || records != 0 {
		t.Fatalf("migration invented a generation: %d %v", records, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("migration rewrote historical bodies")
	}
}

func TestWorkflowGenerationMigrationFailureDoesNotReplaceDamagedState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	seedWorkflowRepair(t, s)
	before := repairBodies(t, s, "SELECT body FROM tasks UNION ALL SELECT body FROM task_attempts UNION ALL SELECT body FROM workflows")
	for _, statement := range []string{"DROP TABLE workflow_repairs", "CREATE TABLE workflow_repairs(damaged TEXT)", "PRAGMA user_version=6"} {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrateWorkflows(ctx, s.db); err == nil {
		t.Fatal("unexpected existing table was silently adopted")
	}
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 6 {
		t.Fatalf("failed migration advanced version: %d %v", version, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM tasks UNION ALL SELECT body FROM task_attempts UNION ALL SELECT body FROM workflows")) {
		t.Fatal("failed migration replaced history")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if opened, err := Open(ctx, path); err == nil {
		opened.Close()
		t.Fatal("open ignored a failed generation migration")
	}
}
