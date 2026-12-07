//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func seedWorkflowRepair(t *testing.T, s *Store) (orchestration.Scope, orchestration.Workflow, time.Time) {
	t.Helper()
	ctx := context.Background()
	scope := testScope()
	now := time.Now().UTC()
	run := orchestration.Workflow{ID: "run", Revision: 1, Scope: scope, RequestID: "repair", Hash: "frozen", State: orchestration.Running, Template: "implement_review", BaseCommit: workflowBase, CreatedAt: now, UpdatedAt: now, Deadline: scope.Deadline,
		Nodes: []orchestration.WorkflowNode{{ID: "implement", TaskID: "writer"}, {ID: "review-1", TaskID: "reviewer", DependsOn: []string{"implement"}}, {ID: "summary", TaskID: "summary", DependsOn: []string{"review-1"}, Always: true}}}
	var tasks []orchestration.Task
	for i, node := range run.Nodes {
		role := []string{"implement", "review", "summary"}[i]
		config, err := orchestration.Resolve(scope, testRequest(node.ID), nil, orchestration.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, orchestration.Task{ID: node.TaskID, Revision: 1, Scope: scope, Hash: node.ID, State: orchestration.Pending, Configuration: config, WorkflowID: run.ID, Role: role, CodePaths: []string{"src"}, InputCommit: workflowBase, CreatedAt: now, UpdatedAt: now, Deadline: run.Deadline})
	}
	run, created, err := s.CreateWorkflow(ctx, run, tasks, 32)
	if err != nil || !created {
		t.Fatalf("create fixture: %v", err)
	}
	artifact := &orchestration.CodeArtifact{ID: "writer", TaskID: "writer", InputCommit: workflowBase, InputTree: workflowBase, Commit: strings.Repeat("b", 40), OutputTree: strings.Repeat("c", 40), Paths: []string{"src/main.go"}, CandidateOnly: true, StopEvidence: orchestration.CandidateStopEvidence}
	for i := 0; i < 2; i++ {
		task, err := s.Get(ctx, scope.Owner, tasks[i].ID)
		if err != nil {
			t.Fatal(err)
		}
		task.Attempt = &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: fmt.Sprintf("%032x", i+1), Number: 1, Fence: 1}
		task, err = s.ActivateTask(ctx, task, 4)
		if err != nil {
			t.Fatal(err)
		}
		task.State, task.Stopped = orchestration.Completed, true
		task.SessionID, task.Workspace = "session-"+task.ID, "workspace-"+task.ID
		task.Configuration.Effective = &task.Configuration.Resolved
		task.Configuration.Confirmed = true
		task.BaseCommit = workflowBase
		if i == 0 {
			task.Artifact = artifact
		} else {
			task.State, task.Error = orchestration.Failed, "review gate failed"
			task.InputCommit, task.BaseCommit = artifact.Commit, artifact.Commit
			task.InputArtifact = artifact
			task.Verification = &orchestration.Verification{Check: orchestration.CandidateCheck, DefinitionHash: orchestration.CandidateCheckHash(), ArtifactID: artifact.ID, Commit: artifact.Commit, Tree: artifact.OutputTree, Passed: true}
			task.Review = &orchestration.ReviewResult{SchemaVersion: "review.v1", ArtifactID: artifact.ID, Commit: artifact.Commit, Tree: artifact.OutputTree, Summary: "fix required", Verdict: "request_changes", Findings: []orchestration.ReviewFinding{}}
			task.Output = strings.Repeat("failure evidence ", 2000)
		}
		task.Revision++
		if err := s.Save(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	return scope, run, now
}

func TestWorkflowRepairPreflightReadsDurableEvidenceWithoutDispatch(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	var calls atomic.Int32
	e, err := orchestration.New(ctx, s, testExecutor(func(context.Context, orchestration.Task, func(orchestration.Preparation) error) orchestration.Result {
		calls.Add(1)
		return orchestration.Result{Error: "preflight dispatched a worker"}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	scope, run, now := seedWorkflowRepair(t, s)
	readBodies := func() [][]byte {
		t.Helper()
		rows, err := s.db.QueryContext(ctx, "SELECT body FROM tasks UNION ALL SELECT body FROM task_attempts UNION ALL SELECT body FROM workflows")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var bodies [][]byte
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				t.Fatal(err)
			}
			bodies = append(bodies, raw)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return bodies
	}
	before := readBodies()
	plan, err := e.PlanWorkflowRepair(ctx, scope, run.ID, "reviewer")
	if err != nil || len(plan.AffectedNodes) != 3 || plan.AdditionalAttempts != 2 || len(plan.Snapshot.Tasks[1].Output) <= 16<<10 {
		t.Fatalf("lost durable/full repair snapshot: %+v %v", plan, err)
	}
	plan.Snapshot.Tasks[0].Configuration.Resolved.Model = "caller mutation"
	if _, err := e.PlanWorkflowRepair(ctx, scope, run.ID, "reviewer"); err != nil {
		t.Fatal(err)
	}
	foreign := scope
	foreign.Owner = "other"
	if _, err := e.PlanWorkflowRepair(ctx, foreign, run.ID, "reviewer"); !errors.Is(err, orchestration.ErrNotFound) {
		t.Fatalf("owner isolation: %v", err)
	}
	changed := scope
	changed.Grant = "other"
	if _, err := e.PlanWorkflowRepair(ctx, changed, run.ID, "reviewer"); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("grant isolation: %v", err)
	}
	if calls.Load() != 0 || !reflect.DeepEqual(before, readBodies()) {
		t.Fatal("preflight changed durable evidence or launched execution")
	}
	var raw []byte
	if err := s.db.QueryRowContext(ctx, "SELECT body FROM task_attempts WHERE task_id='reviewer'").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var corrupted orchestration.Task
	if err := json.Unmarshal(raw, &corrupted); err != nil {
		t.Fatal(err)
	}
	corrupted.Output = "inconsistent history"
	bad, _ := json.Marshal(corrupted)
	if _, err := s.db.ExecContext(ctx, "UPDATE task_attempts SET body=? WHERE task_id='reviewer'", bad); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PlanWorkflowRepair(ctx, scope, run.ID, "reviewer"); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("inconsistent history accepted: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE task_attempts SET body=? WHERE task_id='reviewer'", raw); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM task_attempts WHERE task_id='reviewer'"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PlanWorkflowRepair(ctx, scope, run.ID, "reviewer"); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("missing attempt history accepted: %v", err)
	}
	var saved orchestration.Task
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := insertAttempt(ctx, tx, saved, raw, now); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	recovered := readBodies()
	if _, err := e.PlanWorkflowRepair(ctx, scope, run.ID, "reviewer"); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("recovered run accepted: %v", err)
	}
	if calls.Load() != 0 || !reflect.DeepEqual(recovered, readBodies()) {
		t.Fatal("recovery preflight changed evidence or replayed execution")
	}
}
