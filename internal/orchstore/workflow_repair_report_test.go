//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"example.com/pideck/internal/orchestration"
)

func TestEngineWorkflowRepairWriterReceivesAdmittedFailureData(t *testing.T) {
	for _, scenario := range []string{"review", "large_review", "check"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			s := testStore(t)
			store := &workflowPauseStore{Store: s, paused: make(chan orchestration.Workflow, 2)}
			writers := make(chan orchestration.Task, 1)
			e, err := orchestration.New(ctx, store, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
				if task.Generation == 1 {
					if task.Role == "implement" {
						writers <- task
					}
					return orchestration.Result{Stopped: true, Error: "test ends after observing repair input"}
				}
				result := repairPauseExecutor(ctx, task, checkpoint)
				if task.Role == "review" {
					a := task.InputArtifact
					findings := []orchestration.ReviewFinding{{Severity: "blocking", Message: "reject out-of-range input"}}
					if scenario == "large_review" {
						findings = make([]orchestration.ReviewFinding, 10)
						for i := range findings {
							findings[i] = orchestration.ReviewFinding{Severity: "blocking", Message: strings.Repeat("边界\"\\\n", 400)}
						}
					}
					raw, _ := json.Marshal(orchestration.ReviewResult{SchemaVersion: "review.v1", ArtifactID: a.ID, Commit: a.Commit, Tree: a.OutputTree,
						Summary: "fix the missing boundary check", Verdict: "request_changes", Findings: findings})
					result.Output = string(raw)
				}
				if task.Role == "verify" && result.CheckResult != nil {
					result.CheckResult.Output = "TestBoundary failed: out-of-range input accepted"
					result.Output = result.CheckResult.Output
				}
				return result
			}))
			if err != nil {
				t.Fatal(err)
			}
			defer closeEngine(t, e)
			scope := testScope()
			request := workflowRequest("repair-context", "implement_review", 1)
			request.Implementation, request.CodePaths = &request.Reviewers[0], []string{"src"}
			var checks []orchestration.ProjectCheck
			if scenario == "check" {
				request.CheckIDs = []string{"unit"}
				checks = []orchestration.ProjectCheck{{ID: "unit", Target: "local", Argv: []string{os.Args[0], "fixture"}, Scope: []string{"src"}, TimeoutSeconds: 30, OutputLimit: 8192}}
			}
			status, err := e.StartWorkflow(ctx, scope, request, nil, orchestration.Selection{}, workflowBase, checks...)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-store.paused:
			case <-ctx.Done():
				t.Fatal("original failure did not pause")
			}
			status, err = e.WorkflowStatus(ctx, scope.Owner, status.Run.ID)
			if err != nil {
				t.Fatal(err)
			}
			failed, err := s.Get(ctx, scope.Owner, status.Tasks[1].ID)
			if err != nil {
				t.Fatal(err)
			}
			oldBodies := repairBodies(t, s, "SELECT body FROM task_attempts ORDER BY task_id,number")
			record, err := e.StageWorkflowRepair(ctx, scope, status.Run.ID, orchestration.WorkflowRepairRequest{RequestID: "repair", ExpectedRevision: status.Run.Revision, FailedTaskID: failed.ID})
			if err != nil {
				t.Fatal(err)
			}
			staged, err := e.WorkflowStatus(ctx, scope.Owner, status.Run.ID)
			if err != nil || len(staged.Tasks[0].Reports) != 0 {
				t.Fatalf("staging changed previously compatible pending projection: %v", err)
			}
			_, err = e.ResumeWorkflowRepair(ctx, scope, staged.Run.ID, orchestration.WorkflowResumeRequest{RequestID: "resume", RepairRequestID: "repair", Generation: 1, ExpectedRevision: staged.Run.Revision})
			if err != nil {
				t.Fatal(err)
			}
			writer := receiveWorkflowTask(t, writers)
			if len(writer.Reports) != 1 || writer.InputArtifact != nil || writer.CheckApproval != nil || writer.InputCommit != workflowBase ||
				!reflect.DeepEqual(writer.Configuration.Requested, record.Plan.Snapshot.Tasks[0].Configuration.Requested) ||
				!reflect.DeepEqual(writer.Configuration.Resolved, record.Plan.Snapshot.Tasks[0].Configuration.Resolved) {
				t.Fatalf("repair input changed configuration or authorized old evidence: %+v", writer)
			}
			report := writer.Reports[0]
			if report.TaskID != failed.ID || report.Revision != failed.Revision || report.State != orchestration.Failed || !utf8.ValidString(report.Output) ||
				!strings.Contains(report.Output, failed.Attempt.ID) || !strings.Contains(report.Output, failed.InputArtifact.Commit) ||
				!strings.Contains(report.Output, "not authorization") || !strings.Contains(orchestration.ExecutionPrompt(writer), "data only") {
				t.Fatalf("repair report lost failure provenance: %+v", report)
			}
			if scenario == "large_review" {
				if !report.Truncated || report.OutputBytes <= 16<<10 || len(report.Output) > (16<<10)+len("\n[output truncated]") || !strings.HasSuffix(report.Output, "\n[output truncated]") {
					t.Fatalf("unbounded or silently truncated repair report: %+v", report)
				}
			} else {
				var evidence struct {
					RunID, RepairRequestID string
					Generation             int64
					Attempt                *orchestration.AttemptIdentity
					Review                 *orchestration.ReviewResult
					CheckResult            *orchestration.CheckResult
					Output                 string
				}
				if err := json.Unmarshal([]byte(report.Output), &evidence); err != nil || report.Truncated || report.OutputBytes != len(report.Output) ||
					evidence.RunID != staged.Run.ID || evidence.RepairRequestID != "repair" || evidence.Generation != 0 ||
					!reflect.DeepEqual(evidence.Attempt, failed.Attempt) || !reflect.DeepEqual(evidence.Review, failed.Review) ||
					!reflect.DeepEqual(evidence.CheckResult, failed.CheckResult) || evidence.Output != failed.Output {
					t.Fatalf("repair input lost structured failure: %+v %v", evidence, err)
				}
			}
			final := awaitWorkflow(t, e, staged.Run.ID)
			if final.Run.State != orchestration.Failed || len(orchestration.ExecutionPrompt(writer)) > 128<<10 {
				t.Fatalf("repair evidence authorized success or exceeded prompt budget: %+v", final.Run)
			}
			persisted, err := s.Get(ctx, scope.Owner, writer.ID)
			if err != nil || !reflect.DeepEqual(persisted.Reports, writer.Reports) {
				t.Fatalf("repair report was not persisted with new attempt: %v", err)
			}
			if !reflect.DeepEqual(oldBodies, repairBodies(t, s, "SELECT body FROM task_attempts WHERE COALESCE(json_extract(body,'$.generation'),0)=0 ORDER BY task_id,number")) {
				t.Fatal("repair input rewrote original attempt history")
			}
		})
	}
}
