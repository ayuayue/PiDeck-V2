//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"example.com/pideck/internal/orchestration"
)

func repairedGenerationResult(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
	p := workflowPreparation(task)
	p.SessionID, p.Workspace = task.Attempt.ID, "worktree-"+task.Attempt.ID
	if err := checkpoint(p); err != nil {
		return orchestration.Result{Stopped: true, Error: err.Error()}
	}
	if task.Role == "implement" {
		return orchestration.Result{Stopped: true, Output: strings.Repeat("新候选", 3000), Artifact: &orchestration.CodeArtifact{ID: task.ID, TaskID: task.ID, InputCommit: task.InputCommit, InputTree: workflowBase, Commit: strings.Repeat("d", 40), OutputTree: strings.Repeat("e", 40), Paths: []string{"src/code.go"}, CandidateOnly: true, StopEvidence: orchestration.CandidateStopEvidence}}
	}
	a := task.InputArtifact
	result := orchestration.Result{Stopped: true, Verification: &orchestration.Verification{Check: orchestration.CandidateCheck, DefinitionHash: orchestration.CandidateCheckHash(), ArtifactID: a.ID, Commit: a.Commit, Tree: a.OutputTree, Passed: true}}
	if task.Role == "review" {
		findings := make([]orchestration.ReviewFinding, 10)
		for i := range findings {
			findings[i] = orchestration.ReviewFinding{Severity: "info", Message: strings.Repeat("已修复", 250)}
		}
		raw, _ := json.Marshal(orchestration.ReviewResult{SchemaVersion: "review.v1", ArtifactID: a.ID, Commit: a.Commit, Tree: a.OutputTree, Summary: "fixed", Verdict: "approve", Findings: findings})
		result.Output = string(raw)
	} else {
		result.Output = "repair summary"
	}
	return result
}

func TestEngineWorkflowResumeWakesPausedSchedulerExactlyOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := testStore(t)
	store := &workflowPauseStore{Store: s, paused: make(chan orchestration.Workflow, 2)}
	started := make(chan orchestration.Task, 8)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	e, err := orchestration.New(ctx, store, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
		started <- task
		if task.Generation == 0 {
			return repairPauseExecutor(ctx, task, checkpoint)
		}
		if task.Role == "implement" {
			select {
			case <-release:
			case <-ctx.Done():
				return orchestration.Result{Stopped: true, Error: ctx.Err().Error()}
			}
		}
		return repairedGenerationResult(ctx, task, checkpoint)
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	scope := testScope()
	request := workflowRequest("resume-existing-scheduler", "implement_review", 1)
	request.Implementation, request.CodePaths = &request.Reviewers[0], []string{"src"}
	status, err := e.StartWorkflow(ctx, scope, request, nil, orchestration.Selection{}, workflowBase)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-store.paused:
	case <-ctx.Done():
		t.Fatal("original scheduler did not pause")
	}
	old := []orchestration.Task{receiveWorkflowTask(t, started), receiveWorkflowTask(t, started)}
	status, err = e.WorkflowStatus(ctx, scope.Owner, status.Run.ID)
	if err != nil || status.Run.State != orchestration.RepairPending {
		t.Fatalf("pause status: %v", err)
	}
	before := repairBodies(t, s, "SELECT body FROM task_attempts ORDER BY task_id,number")
	if _, err := e.StageWorkflowRepair(ctx, scope, status.Run.ID, orchestration.WorkflowRepairRequest{RequestID: "explicit-repair", ExpectedRevision: status.Run.Revision, FailedTaskID: status.Tasks[1].ID}); err != nil {
		t.Fatal(err)
	}
	staged, err := e.WorkflowStatus(ctx, scope.Owner, status.Run.ID)
	if err != nil || len(started) != 0 || staged.Tasks[0].Attempt != nil {
		t.Fatalf("staging dispatched work: %+v %v", staged, err)
	}
	resume := orchestration.WorkflowResumeRequest{RequestID: "resume", RepairRequestID: staged.Run.RepairRequestID, Generation: 1, ExpectedRevision: staged.Run.Revision}
	var callers sync.WaitGroup
	for range 8 {
		callers.Go(func() {
			if got, err := e.ResumeWorkflowRepair(ctx, scope, staged.Run.ID, resume); err != nil || got.Run.Resume == nil {
				t.Errorf("resume: %+v %v", got.Run, err)
			}
		})
	}
	callers.Wait()
	writer := receiveWorkflowTask(t, started)
	if len(writer.Reports) != 1 || writer.Reports[0].TaskID != old[1].ID || !strings.Contains(orchestration.ExecutionPrompt(writer), "complete failure evidence") {
		t.Fatal("repair writer did not receive the admitted failure evidence")
	}
	if writer.Generation != 1 || writer.Role != "implement" || writer.Attempt.Number != 2 || writer.Attempt.Fence != 2 || writer.Attempt.ID == old[0].Attempt.ID {
		t.Fatalf("invalid new writer: %+v", writer)
	}
	// A duplicate is observation even while this generation owns a worker.
	if _, err := e.ResumeWorkflowRepair(ctx, scope, staged.Run.ID, resume); err != nil {
		t.Fatal(err)
	}
	releaseOnce.Do(func() { close(release) })
	final := awaitWorkflow(t, e, staged.Run.ID)
	if final.Run.State != orchestration.Completed || final.Run.Generation != 1 || len(started) != 2 {
		t.Fatalf("new generation failed or duplicated execution: state=%s error=%s pending executions=%d tasks=%+v", final.Run.State, final.Run.Error, len(started), final.Tasks)
	}
	for i, task := range final.Tasks {
		want := int64(2)
		if i == 2 {
			want = 1
		}
		if task.Generation != 1 || task.Attempt.Number != want || task.Attempt.Fence != want || task.SessionID != task.Attempt.ID || task.CheckApproval != nil {
			t.Fatalf("new generation reused execution evidence: %+v", task)
		}
		if i > 0 {
			if task.InputArtifact == nil {
				t.Fatalf("resumed task lost candidate input: %+v", task)
			}
			node := final.Run.Nodes[i]
			if len(task.Reports) != len(node.DependsOn) {
				t.Fatalf("dependency report count changed: task=%s reports=%d dependencies=%d", task.ID, len(task.Reports), len(node.DependsOn))
			}
			for reportIndex, dependencyNode := range node.DependsOn {
				dependencyIndex := -1
				for j, candidate := range final.Run.Nodes {
					if candidate.ID == dependencyNode {
						dependencyIndex = j
						break
					}
				}
				if dependencyIndex < 0 {
					t.Fatalf("missing dependency node %q for task %s", dependencyNode, task.ID)
				}
				fullDep, err := s.Get(ctx, scope.Owner, final.Tasks[dependencyIndex].ID)
				if err != nil {
					t.Fatal(err)
				}
				report := task.Reports[reportIndex]
				expectedOutput := fullDep.Output
				if len(expectedOutput) > 16<<10 {
					expectedOutput = expectedOutput[:16<<10]
					for !utf8.ValidString(expectedOutput) {
						expectedOutput = expectedOutput[:len(expectedOutput)-1]
					}
					expectedOutput += "\n[output truncated]"
				}
				if task.InputCommit != strings.Repeat("d", 40) || task.InputArtifact.Commit != final.Tasks[0].Artifact.Commit || report.TaskID != fullDep.ID || report.Revision != fullDep.Revision || report.State != fullDep.State || report.OutputBytes != len(fullDep.Output) || report.Output != expectedOutput || report.Truncated != (len(fullDep.Output) > 16<<10) || !utf8.ValidString(report.Output) {
					t.Fatalf("lost dependency report provenance: task=%s dependency=%s report=%+v dependencyRevision=%d dependencyBytes=%d", task.ID, fullDep.ID, report, fullDep.Revision, len(fullDep.Output))
				}
			}
		}
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts WHERE COALESCE(json_extract(body,'$.generation'),0)=0 ORDER BY task_id,number")) {
		t.Fatal("resumed scheduler rewrote original attempt evidence")
	}
	before = repairBodies(t, s, allRepairBodies)
	if got, err := e.ResumeWorkflowRepair(ctx, scope, staged.Run.ID, resume); err != nil || got.Run.State != orchestration.Completed || !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatalf("completed duplicate was replayed: %+v %v", got.Run, err)
	}
}

func TestEngineWorkflowResumeWithoutSchedulerHonorsRollbackAndRecovery(t *testing.T) {
	for _, scenario := range []string{"rollback_then_run", "recovered_duplicate", "cancelled_before_resume", "wrong_scope"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			var calls atomic.Int32
			e, err := orchestration.New(ctx, s, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
				calls.Add(1)
				return repairedGenerationResult(ctx, task, checkpoint)
			}))
			if err != nil {
				t.Fatal(err)
			}
			defer closeEngine(t, e)
			scope, staged, request := stagedResumeFixture(t, s)
			switch scenario {
			case "rollback_then_run":
				if _, err := s.db.Exec("CREATE TRIGGER reject_resume BEFORE UPDATE ON workflows BEGIN SELECT RAISE(ABORT,'resume failure'); END"); err != nil {
					t.Fatal(err)
				}
			case "recovered_duplicate":
				if _, _, err := s.ResumeWorkflowRepair(ctx, scope, staged.ID, request); err != nil {
					t.Fatal(err)
				}
				if err := s.Recover(ctx); err != nil {
					t.Fatal(err)
				}
			case "cancelled_before_resume":
				if _, err := e.CancelWorkflow(ctx, scope.Owner, staged.ID); err != nil {
					t.Fatal(err)
				}
			case "wrong_scope":
				scope.Grant = "foreign"
			}
			before := repairBodies(t, s, allRepairBodies)
			got, err := e.ResumeWorkflowRepair(ctx, scope, staged.ID, request)
			if scenario == "recovered_duplicate" {
				if err != nil || got.Run.State != orchestration.Unknown || got.Run.Resume == nil {
					t.Fatalf("recovery receipt: %+v %v", got.Run, err)
				}
			} else if err == nil || (scenario != "rollback_then_run" && !errors.Is(err, orchestration.ErrConflict)) {
				t.Fatalf("unsafe resume accepted: %v", err)
			}
			if calls.Load() != 0 || !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
				t.Fatal("failed or duplicate admission dispatched execution or changed evidence")
			}
			if scenario == "rollback_then_run" {
				if _, err := s.db.Exec("DROP TRIGGER reject_resume"); err != nil {
					t.Fatal(err)
				}
				if _, err := e.ResumeWorkflowRepair(ctx, scope, staged.ID, request); err != nil {
					t.Fatal(err)
				}
				final := awaitWorkflow(t, e, staged.ID)
				if final.Run.State != orchestration.Completed || calls.Load() != 3 {
					t.Fatalf("new scheduler did not finish exactly once: %+v calls=%d", final, calls.Load())
				}
			}
		})
	}
}
