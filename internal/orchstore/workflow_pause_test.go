//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

type workflowPauseStore struct {
	*Store
	paused chan orchestration.Workflow
}

func (s *workflowPauseStore) SaveWorkflow(ctx context.Context, run orchestration.Workflow) error {
	if err := s.Store.SaveWorkflow(ctx, run); err != nil {
		return err
	}
	if run.State == orchestration.RepairPending {
		s.paused <- run
	}
	return nil
}

func repairPauseExecutor(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
	p := workflowPreparation(task)
	if task.Role == "verify" {
		p.Effective = nil
		if err := checkpoint(p); err != nil {
			return orchestration.Result{Stopped: true, Error: err.Error()}
		}
		p.CheckApproval = &orchestration.CheckApproval{EnvHash: strings.Repeat("d", 64), ApprovedAt: time.Now().UTC()}
		p.CheckApproval.BindingHash = orchestration.CheckApprovalHash(task, p.Workspace, p.CheckApproval.EnvHash)
	}
	if err := checkpoint(p); err != nil {
		return orchestration.Result{Stopped: true, Error: err.Error()}
	}
	result := orchestration.Result{Stopped: true}
	if task.Role == "implement" {
		result.Artifact = &orchestration.CodeArtifact{ID: task.ID, TaskID: task.ID, InputCommit: task.InputCommit, InputTree: workflowBase, Commit: strings.Repeat("b", 40), OutputTree: strings.Repeat("c", 40), Paths: []string{"src/code.go"}, CandidateOnly: true, StopEvidence: orchestration.CandidateStopEvidence}
		return result
	}
	a := task.InputArtifact
	result.Verification = &orchestration.Verification{Check: orchestration.CandidateCheck, DefinitionHash: orchestration.CandidateCheckHash(), ArtifactID: a.ID, Commit: a.Commit, Tree: a.OutputTree, Passed: true}
	if task.Role == "verify" {
		result.CheckResult = &orchestration.CheckResult{CheckID: task.Check.ID, DefinitionHash: task.Check.Hash(), ArtifactID: a.ID, Commit: a.Commit, Tree: a.OutputTree, ApprovalHash: p.CheckApproval.BindingHash, StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(), ExitCode: 1}
	} else if task.Role == "review" {
		findings := make([]orchestration.ReviewFinding, 10)
		for i := range findings {
			findings[i] = orchestration.ReviewFinding{Severity: "blocking", Message: strings.Repeat("complete failure evidence ", 100)}
		}
		raw, _ := json.Marshal(orchestration.ReviewResult{SchemaVersion: "review.v1", ArtifactID: a.ID, Commit: a.Commit, Tree: a.OutputTree, Summary: "fix required", Verdict: "request_changes", Findings: findings})
		result.Output = string(raw)
	}
	return result
}

func TestWorkflowOrdinaryFailurePausesBeforeDispatchingConsumers(t *testing.T) {
	for _, scenario := range []string{"review_cancel", "check_stage", "deadline", "restart"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			s := testStore(t)
			store := &workflowPauseStore{Store: s, paused: make(chan orchestration.Workflow, 2)}
			started := make(chan string, 5)
			e, err := orchestration.New(ctx, store, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
				started <- task.Role
				return repairPauseExecutor(ctx, task, checkpoint)
			}))
			if err != nil {
				t.Fatal(err)
			}
			defer closeEngine(t, e)
			request := workflowRequest("pause", "implement_review", 1)
			request.Implementation, request.CodePaths = &request.Reviewers[0], []string{"src"}
			if scenario == "deadline" {
				request.TimeoutSeconds = 1
			}
			var checks []orchestration.ProjectCheck
			if scenario == "check_stage" {
				request.CheckIDs = []string{"unit"}
				checks = []orchestration.ProjectCheck{{ID: "unit", Target: "local", Argv: []string{os.Args[0], "fixture"}, Scope: []string{"src"}, TimeoutSeconds: 30, OutputLimit: 8192}}
			}
			scope := testScope()
			status, err := e.StartWorkflow(ctx, scope, request, nil, orchestration.Selection{}, workflowBase, checks...)
			if err != nil {
				t.Fatal(err)
			}
			var paused orchestration.Workflow
			select {
			case paused = <-store.paused:
			case <-ctx.Done():
				t.Fatal("ordinary candidate-bound failure did not pause")
			}
			status, err = e.WorkflowStatus(ctx, scope.Owner, status.Run.ID)
			if err != nil || paused.Generation != 0 || paused.State.Terminal() || status.Run.State != orchestration.RepairPending || status.Run.Revision != paused.Revision {
				t.Fatalf("pause lost durable original generation: %+v %v", status.Run, err)
			}
			if len(started) != 2 || status.Tasks[1].State != orchestration.Failed || !status.Tasks[1].Stopped {
				t.Fatalf("pause dispatched a consumer or lost failure: %+v", status)
			}
			for _, task := range status.Tasks[2:] {
				if task.State != orchestration.Pending || task.Attempt != nil || task.SessionID != "" {
					t.Fatalf("pause changed undispatched task: %+v", task)
				}
			}
			before := repairBodies(t, s, "SELECT body FROM task_attempts")
			plan, err := e.PlanWorkflowRepair(ctx, scope, paused.ID, status.Tasks[1].ID)
			if err != nil || plan.Snapshot.Run.State != orchestration.RepairPending || (scenario != "check_stage" && len(plan.Snapshot.Tasks[1].Output) <= 16<<10) {
				t.Fatalf("paused workflow cannot retain complete repair evidence: %v", err)
			}
			attempt := &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: strings.Repeat("e", 32), Number: 1, Fence: 1}
			pending := status.Tasks[len(status.Tasks)-1]
			pending.Attempt = attempt
			for _, workflowID := range []string{pending.WorkflowID, "", "another-run"} {
				pending.WorkflowID = workflowID
				if _, err := s.ActivateTask(ctx, pending, 4); !errors.Is(err, orchestration.ErrConflict) {
					t.Fatalf("storage dispatched paused generation with workflow %q: %v", workflowID, err)
				}
			}
			resumed := paused
			resumed.State, resumed.Revision = orchestration.Running, paused.Revision+1
			if err := s.SaveWorkflow(ctx, resumed); !errors.Is(err, orchestration.ErrConflict) {
				t.Fatalf("ordinary save resumed paused run: %v", err)
			}
			if scenario == "check_stage" {
				record, err := e.StageWorkflowRepair(ctx, scope, paused.ID, orchestration.WorkflowRepairRequest{RequestID: "explicit", ExpectedRevision: paused.Revision, FailedTaskID: status.Tasks[1].ID})
				if err != nil || record.Plan.Snapshot.Run.State != orchestration.RepairPending || record.Generation != 1 {
					t.Fatalf("explicit stage rejected paused original generation: %+v %v", record, err)
				}
			}
			if scenario == "restart" {
				if err := s.Recover(ctx); err != nil {
					t.Fatal(err)
				}
			} else if scenario != "deadline" {
				if _, err := e.CancelWorkflow(ctx, scope.Owner, paused.ID); err != nil {
					t.Fatal(err)
				}
			}
			final := awaitWorkflow(t, e, paused.ID)
			want := orchestration.Cancelled
			if scenario == "restart" {
				want = orchestration.Unknown
			}
			if final.Run.State != want || len(started) != 2 || !reflect.DeepEqual(before, repairBodies(t, s, "SELECT body FROM task_attempts")) {
				t.Fatalf("pause escaped cancellation/deadline/recovery or changed old evidence: %+v", final)
			}
		})
	}
}
