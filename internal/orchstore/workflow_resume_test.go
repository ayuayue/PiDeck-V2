//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func stagedResumeFixture(t *testing.T, s *Store) (orchestration.Scope, orchestration.Workflow, orchestration.WorkflowResumeRequest) {
	t.Helper()
	scope, original, _ := seedWorkflowRepair(t, s)
	if _, created, err := s.StageWorkflowRepair(context.Background(), scope, original.ID, repairAdmissionRequest(original), 32); err != nil || !created {
		t.Fatalf("stage: %v", err)
	}
	run, err := s.GetWorkflow(context.Background(), scope.Owner, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	request := orchestration.WorkflowResumeRequest{RequestID: "resume-once", RepairRequestID: run.RepairRequestID, Generation: run.Generation, ExpectedRevision: run.Revision}
	return scope, run, request
}

func nextGenerationTask(t *testing.T, s *Store, scope orchestration.Scope, id string, seed int) orchestration.Task {
	t.Helper()
	task, err := s.Get(context.Background(), scope.Owner, id)
	if err != nil {
		t.Fatal(err)
	}
	task.Attempt = &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: fmt.Sprintf("%032x", seed+100), Number: 1, Fence: 1}
	return task
}

func TestWorkflowResumePermissionAndMonotonicAdmission(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	scope, staged, request := stagedResumeFixture(t, s)
	before := repairBodies(t, s, "SELECT body FROM task_attempts")
	run, created, err := s.ResumeWorkflowRepair(ctx, scope, staged.ID, request)
	if err != nil || !created || run.State != orchestration.Running || run.Revision != staged.Revision+1 || run.Resume == nil || run.Resume.SchemaVersion != "workflow_resume.v1" {
		t.Fatalf("resume: %+v %v %v", run, created, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts")) {
		t.Fatal("resume invented or changed execution evidence")
	}
	// The receipt cannot be granted, cleared or rebound by an ordinary save.
	changed := run
	changed.Resume, changed.Revision = nil, run.Revision+1
	if err := s.SaveWorkflow(ctx, changed); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("ordinary save cleared permission: %v", err)
	}
	writer := nextGenerationTask(t, s, scope, "writer", 1)
	writer, err = s.ActivateTask(ctx, writer, 4)
	if err != nil || writer.Attempt.Number != 2 || writer.Attempt.Fence != 2 || writer.Attempt.ID == "00000000000000000000000000000001" {
		t.Fatalf("new writer identity: %+v %v", writer.Attempt, err)
	}
	// A failed insert must not consume the task revision or identity.
	if _, err := s.ActivateTask(ctx, writer, 4); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("duplicate activation: %v", err)
	}
	writer.State, writer.Stopped = orchestration.Completed, true
	writer.Revision++
	writer.SessionID, writer.Workspace, writer.BaseCommit = "new-session", "new-workspace", workflowBase
	writer.Configuration.Effective, writer.Configuration.Confirmed = &writer.Configuration.Resolved, true
	writer.Artifact = &orchestration.CodeArtifact{ID: "writer", TaskID: "writer", InputCommit: workflowBase, InputTree: workflowBase, Commit: strings.Repeat("d", 40), OutputTree: strings.Repeat("e", 40), Paths: []string{"src/main.go"}, CandidateOnly: true, StopEvidence: orchestration.CandidateStopEvidence}
	if err := s.Save(ctx, writer); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"reviewer", "summary"} {
		task := nextGenerationTask(t, s, scope, id, i+2)
		task.InputArtifact, task.InputCommit = writer.Artifact, writer.Artifact.Commit
		dependency := writer
		if id == "summary" {
			dependency, err = s.Get(ctx, scope.Owner, "reviewer")
			if err != nil {
				t.Fatal(err)
			}
		}
		task.Reports = []orchestration.TaskReport{{TaskID: dependency.ID, Revision: dependency.Revision, State: dependency.State, Output: dependency.Output, OutputBytes: len(dependency.Output), Truncated: len(dependency.Output) > 16<<10, Error: dependency.Error}}
		if id == "reviewer" {
			stale := task
			artifact := *writer.Artifact
			artifact.Commit = strings.Repeat("b", 40)
			stale.InputArtifact, stale.InputCommit = &artifact, artifact.Commit
			if _, err := s.ActivateTask(ctx, stale, 4); !errors.Is(err, orchestration.ErrConflict) {
				t.Fatalf("old candidate authorized consumer: %v", err)
			}
		}
		task, err = s.ActivateTask(ctx, task, 4)
		want := int64(2)
		if id == "summary" {
			want = 1 // The first generation never dispatched its summary.
		}
		if err != nil || task.Attempt.Number != want || task.Attempt.Fence != want {
			t.Fatalf("%s counters: %+v %v", id, task.Attempt, err)
		}
		if id == "reviewer" {
			task.State, task.Stopped, task.Revision = orchestration.Completed, true, task.Revision+1
			if err := s.Save(ctx, task); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts WHERE number=1 AND json_extract(body,'$.generation') IS NULL")) {
		t.Fatal("activation rewrote the prior generation")
	}
	if duplicate, created, err := s.ResumeWorkflowRepair(ctx, scope, run.ID, request); err != nil || created || !reflect.DeepEqual(duplicate.Resume, run.Resume) {
		t.Fatalf("duplicate resume: %+v %v %v", duplicate, created, err)
	}
	old, err := s.Attempts(ctx, scope.Owner, "writer", 0, 10)
	if err != nil || len(old) != 2 {
		t.Fatalf("history: %+v %v", old, err)
	}
	stale := old[0].Task
	stale.Generation, stale.Revision = writer.Generation, writer.Revision+1
	if err := s.Save(ctx, stale); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("old callback crossed identity fence: %v", err)
	}
}

func TestWorkflowResumeRejectsStaleInputsWithoutPartialWrites(t *testing.T) {
	for _, scenario := range []string{"owner", "grant", "deadline", "revision", "generation", "repair", "empty", "task", "history", "receipt", "write_failure"} {
		t.Run(scenario, func(t *testing.T) {
			s := testStore(t)
			scope, run, request := stagedResumeFixture(t, s)
			switch scenario {
			case "owner":
				scope.Owner = "foreign"
			case "grant":
				scope.Grant = "foreign"
			case "deadline":
				scope.Deadline = scope.Deadline.AddDate(0, 0, 1)
			case "revision":
				request.ExpectedRevision++
			case "generation":
				request.Generation++
			case "repair":
				request.RepairRequestID = "other"
			case "empty":
				request.RequestID = " "
			case "task":
				_, _ = s.db.Exec(`UPDATE tasks SET body=json_set(body,'$.configuration.resolved.model','changed') WHERE id='writer'`)
			case "history":
				_, _ = s.db.Exec("DELETE FROM task_attempts WHERE task_id='reviewer'")
			case "receipt":
				_, _ = s.db.Exec(`UPDATE workflow_repairs SET body=json_set(body,'$.plan.additionalAttempts',20)`)
			case "write_failure":
				_, _ = s.db.Exec("CREATE TRIGGER reject_resume BEFORE UPDATE ON workflows BEGIN SELECT RAISE(ABORT,'resume failure'); END")
			}
			before := repairBodies(t, s, allRepairBodies)
			if _, created, err := s.ResumeWorkflowRepair(context.Background(), scope, run.ID, request); err == nil || created {
				t.Fatal("unsafe resume accepted")
			}
			if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
				t.Fatal("failed resume modified persisted evidence")
			}
		})
	}
}

func TestWorkflowResumeConcurrentIdempotencyAndActivationRollback(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	scope, run, request := stagedResumeFixture(t, s)
	var wg sync.WaitGroup
	var created atomic.Int32
	for range 8 {
		wg.Go(func() {
			if _, fresh, err := s.ResumeWorkflowRepair(ctx, scope, run.ID, request); err != nil {
				t.Error(err)
			} else if fresh {
				created.Add(1)
			}
		})
	}
	wg.Wait()
	if created.Load() != 1 {
		t.Fatalf("new resume receipts=%d", created.Load())
	}
	changed := request
	changed.RequestID = "different"
	if _, _, err := s.ResumeWorkflowRepair(ctx, scope, run.ID, changed); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("changed binding accepted: %v", err)
	}
	task := nextGenerationTask(t, s, scope, "writer", 1)
	if _, err := s.db.Exec("CREATE TRIGGER reject_activation BEFORE INSERT ON task_attempts BEGIN SELECT RAISE(ABORT,'activation failure'); END"); err != nil {
		t.Fatal(err)
	}
	before := repairBodies(t, s, allRepairBodies)
	if _, err := s.ActivateTask(ctx, task, 4); err == nil {
		t.Fatal("failed snapshot insert accepted")
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("activation failure consumed revision or counters")
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_activation"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActivateTask(ctx, task, 4); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	unknown, err := s.GetWorkflow(ctx, scope.Owner, run.ID)
	if err != nil || unknown.State != orchestration.Unknown || unknown.Resume == nil {
		t.Fatalf("recovered run: %+v %v", unknown, err)
	}
	before = repairBodies(t, s, allRepairBodies)
	if duplicate, created, err := s.ResumeWorkflowRepair(ctx, scope, run.ID, request); err != nil || created || duplicate.State != orchestration.Unknown {
		t.Fatalf("recovery duplicate: %+v %v %v", duplicate, created, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("duplicate resumed recovered execution")
	}
	pending := nextGenerationTask(t, s, scope, "summary", 2)
	if _, err := s.ActivateTask(ctx, pending, 4); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("recovered run reactivated: %v", err)
	}
	var raw []byte
	if err := s.db.QueryRow("SELECT body FROM workflows WHERE id=?", run.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var persisted orchestration.Workflow
	if err := json.Unmarshal(raw, &persisted); err != nil || persisted.Resume == nil || persisted.Resume.Request != request {
		t.Fatalf("lost recovery receipt: %+v %v", persisted, err)
	}
}
